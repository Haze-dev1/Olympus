package activate

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// GCResult reports what a collection removed.
type GCResult struct {
	Generations []int    // numbers whose links were removed
	Entries     []string // store entries that were removed
	Freed       int64    // bytes freed
}

// GC keeps the newest keep generations plus the current one and deletes only
// the store entries no kept generation references (TRD 8.6). Volumes and
// secrets are never touched.
func (a *Activator) GC(ctx context.Context, keep int) (GCResult, error) {
	var result GCResult
	if keep < 1 {
		return result, fmt.Errorf("activate: keep must be at least 1, got %d", keep)
	}
	if err := a.ensureRoot(); err != nil {
		return result, err
	}
	lock, err := a.lock(fmt.Sprintf("gc %d", keep))
	if err != nil {
		return result, err
	}
	defer lock.Close()
	endLog, err := a.beginLog("gc")
	if err != nil {
		return result, err
	}
	defer endLog()
	if err := a.recoverInterrupted(ctx); err != nil {
		return result, err
	}

	numbers, err := a.generations()
	if err != nil {
		return result, err
	}
	_, current, haveCurrent, err := a.current()
	if err != nil {
		return result, err
	}
	kept := map[int]bool{}
	for i, n := range numbers {
		if i < keep || (haveCurrent && n == current) {
			kept[n] = true
		}
	}

	// Everything the kept generations still need: their own store entry and
	// every store path their Compose file points at.
	referenced := make(map[string]bool)
	binaries := map[string]bool{}
	for _, n := range numbers {
		if !kept[n] {
			continue
		}
		dst, err := filepath.EvalSymlinks(filepath.Join(a.generationsDir(), strconv.Itoa(n)))
		if err != nil {
			// Deleting a store entry this generation needs would break it:
			// collect nothing rather than guess.
			return result, fmt.Errorf("activate: cannot resolve generations/%d, refusing to collect: %w", n, err)
		}
		referenced[filepath.Base(dst)] = true
		t, _, err := a.number(n)
		if err != nil {
			return result, fmt.Errorf("activate: invalid kept generation, refusing to collect: %w", err)
		}
		binaries["olym-"+t.manifest.Olym] = true
		for _, tool := range t.manifest.Tools {
			if !idPattern.MatchString(tool.Hash) {
				return result, fmt.Errorf("activate: invalid tool hash, refusing to collect")
			}
			if len(tool.Files) > 0 {
				referenced[tool.Hash] = true
			}
		}
		compose, err := os.ReadFile(filepath.Join(dst, "compose.yaml"))
		if err != nil {
			return result, fmt.Errorf("activate: cannot read the compose file of generations/%d, refusing to collect: %w", n, err)
		}
		for _, entry := range storeRefs(compose) {
			referenced[entry] = true
		}
	}

	// Entries that a generation being collected used are safe to delete. Any
	// other unreferenced entry may belong to an apply that has uploaded but not
	// yet taken the lock, so it gets a grace period.
	retired := map[string]bool{}
	for _, n := range numbers {
		if kept[n] {
			continue
		}
		t, ok, err := a.number(n)
		if err != nil || !ok {
			continue // unreadable old generations fall back to the grace period
		}
		retired["gen-"+t.id] = true
		for _, tool := range t.manifest.Tools {
			retired[tool.Hash] = true
		}
	}
	// A generation uploaded within the grace period may reuse a retired
	// entry; its apply has not taken the lock yet.
	for _, entry := range func() []os.DirEntry { e, _ := os.ReadDir(filepath.Join(a.root(), "store")); return e }() {
		id, ok := strings.CutPrefix(entry.Name(), "gen-")
		if !ok || referenced[entry.Name()] || !a.recent(filepath.Join(a.root(), "store", entry.Name())) {
			continue
		}
		if t, err := a.load(id); err == nil {
			referenced[entry.Name()] = true
			for _, tool := range t.manifest.Tools {
				referenced[tool.Hash] = true
			}
		}
	}
	a.sweepPayloads()

	entries, err := os.ReadDir(filepath.Join(a.root(), "store"))
	if err != nil {
		return result, fmt.Errorf("activate: read store: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		// In-progress uploads live in dot directories and are never collected.
		if strings.HasPrefix(entry.Name(), ".") || referenced[entry.Name()] {
			continue
		}
		path := filepath.Join(a.root(), "store", entry.Name())
		if !retired[entry.Name()] && a.recent(path) {
			continue
		}
		size := dirSize(path)
		if err := os.RemoveAll(path); err != nil {
			return result, fmt.Errorf("activate: delete store entry %s: %w", entry.Name(), err)
		}
		a.logf("deleted store entry %s (%d bytes)", entry.Name(), size)
		result.Entries = append(result.Entries, entry.Name())
		result.Freed += size
	}
	for _, n := range numbers {
		if kept[n] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if err := os.Remove(filepath.Join(a.generationsDir(), strconv.Itoa(n))); err != nil {
			return result, fmt.Errorf("activate: delete generations/%d: %w", n, err)
		}
		a.logf("deleted generations/%d", n)
		result.Generations = append(result.Generations, n)
	}
	binDir := filepath.Join(a.root(), "bin")
	bins, e := os.ReadDir(binDir)
	if e != nil && !os.IsNotExist(e) {
		return result, e
	}
	for _, entry := range bins {
		if !strings.HasPrefix(entry.Name(), "olym-") || binaries[entry.Name()] || !entry.Type().IsRegular() {
			continue
		}
		// Keep the CLI-selected binary even when no generation has been applied.
		current, _ := os.Readlink(filepath.Join(binDir, "olym"))
		if current == entry.Name() {
			continue
		}
		p := filepath.Join(binDir, entry.Name())
		if a.recent(p) {
			continue // another CLI version may have just uploaded and verified it
		}
		size := dirSize(p)
		if err := os.Remove(p); err != nil {
			return result, err
		}
		result.Entries = append(result.Entries, "bin/"+entry.Name())
		result.Freed += size
	}
	sort.Ints(result.Generations)
	sort.Strings(result.Entries)
	return result, nil
}

// uploadGrace is how long an upload may sit before the lock is taken.
const uploadGrace = time.Hour

func (a *Activator) recent(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	age := a.clock().Now().Sub(info.ModTime())
	return age >= 0 && age < uploadGrace
}

// sweepPayloads removes secret payloads abandoned by a dropped connection.
func (a *Activator) sweepPayloads() {
	paths, err := filepath.Glob(filepath.Join(a.root(), "secrets-*.incoming"))
	if err != nil {
		return
	}
	for _, p := range paths {
		if !a.recent(p) {
			if err := os.Remove(p); err != nil {
				a.logf("removing an abandoned secrets payload failed: %v", err)
			}
		}
	}
}

// storeRefPattern matches the store entries a generated Compose file mounts.
var storeRefPattern = regexp.MustCompile(`store/([^/'"\\\s]+)/`)

// storeRefs collects the store entries a Compose file references.
func storeRefs(compose []byte) []string {
	matches := storeRefPattern.FindAllSubmatch(compose, -1)
	if len(matches) == 0 {
		return nil
	}
	entries := make([]string, 0, len(matches))
	for _, match := range matches {
		entries = append(entries, string(match[1]))
	}
	return entries
}

// dirSize is the number of regular-file bytes under path.
func dirSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}
