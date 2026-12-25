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

	"github.com/Haze-dev1/Olympus/internal/stack"
)

type imagePruner interface {
	PruneImages(ctx context.Context, keep map[string]bool) ([]string, error)
}

// GCResult reports what a collection removed.
type GCResult struct {
	Generations []int    `json:"generations"` // numbers whose links were removed
	Entries     []string `json:"entries"`     // store, secret, log, binary and built-image entries that were removed
	Freed       int64    `json:"freed_bytes"` // bytes freed
}

// GC keeps the newest keep generations plus the current one and deletes only
// unreferenced store entries, removed-tool secret directories, old activator
// logs, old activator binaries, and unused Olympus-built images (TRD 8.6, A11).
// Volumes are never touched.
func (a *Activator) GC(ctx context.Context, keep int) (GCResult, error) {
	// Non-nil slices, so JSON readers get [] rather than null.
	result := GCResult{Generations: []int{}, Entries: []string{}}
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

	// Everything the kept generations still need: their own store entry,
	// every store path their Compose file points at, their tool secrets,
	// activator binary, and any locally built Olympus images.
	referenced := make(map[string]bool)
	binaries := map[string]bool{}
	keptTools := map[string]bool{}
	keptImages := map[string]bool{}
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
		for toolName, tool := range t.manifest.Tools {
			if !idPattern.MatchString(tool.Hash) {
				return result, fmt.Errorf("activate: invalid tool hash, refusing to collect")
			}
			keptTools[toolName] = true
			if len(tool.Files) > 0 {
				referenced[tool.Hash] = true
			}
			if builtImagePattern.MatchString(tool.Image) {
				keptImages[tool.Image] = true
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
	retiredTools := map[string]bool{}
	for _, n := range numbers {
		if kept[n] {
			continue
		}
		t, ok, err := a.number(n)
		if err != nil || !ok {
			continue // unreadable old generations fall back to the grace period
		}
		retired["gen-"+t.id] = true
		for toolName, tool := range t.manifest.Tools {
			retired[tool.Hash] = true
			retiredTools[toolName] = true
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
			for toolName, tool := range t.manifest.Tools {
				referenced[tool.Hash] = true
				keptTools[toolName] = true
				if builtImagePattern.MatchString(tool.Image) {
					keptImages[tool.Image] = true
				}
			}
		}
	}
	a.sweepPayloads()

	// Unlink retired generation symlinks before deleting store entries so a
	// crash midway never leaves a dangling generations/<n> link.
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

	if err := a.pruneSecrets(ctx, keptTools, retiredTools, &result); err != nil {
		return result, err
	}
	if err := a.pruneLogs(ctx, &result); err != nil {
		return result, err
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

	if pruner, ok := a.Runner.(imagePruner); ok {
		removed, err := pruner.PruneImages(ctx, keptImages)
		if err != nil {
			a.logf("pruning unused built images failed: %v", err)
		}
		for _, ref := range removed {
			a.logf("deleted image %s", ref)
			result.Entries = append(result.Entries, "image/"+ref)
		}
	}

	sort.Ints(result.Generations)
	sort.Strings(result.Entries)
	return result, nil
}

// pruneSecrets removes secret directories for tools no longer referenced by any
// kept generation (A11: strictly confined to <root>/secrets/<tool>).
func (a *Activator) pruneSecrets(ctx context.Context, keptTools, retiredTools map[string]bool, result *GCResult) error {
	secretsRoot := filepath.Join(a.root(), "secrets")
	entries, err := os.ReadDir(secretsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("activate: read secrets: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		// ReadDir uses Lstat, so entry.IsDir() is false for symlinks.
		if !entry.IsDir() || !stack.ValidName(name) || keptTools[name] {
			continue
		}
		p := filepath.Join(secretsRoot, name)
		if !retiredTools[name] && a.recent(p) {
			continue
		}
		size := dirSize(p)
		if err := os.RemoveAll(p); err != nil {
			return fmt.Errorf("activate: delete secrets/%s: %w", name, err)
		}
		a.logf("deleted secrets/%s (%d bytes)", name, size)
		result.Entries = append(result.Entries, "secrets/"+name)
		result.Freed += size
	}
	return nil
}

const (
	// maxKeptLogs caps the number of historical activator logs retained under <root>/log/.
	maxKeptLogs = 50
	// logRetention caps how long historical activator logs are retained.
	logRetention = 30 * 24 * time.Hour
)

// pruneLogs removes old activator logs under <root>/log/ while always keeping
// the active log, recent logs, and up to maxKeptLogs within logRetention.
func (a *Activator) pruneLogs(ctx context.Context, result *GCResult) error {
	logDir := filepath.Join(a.root(), "log")
	entries, err := os.ReadDir(logDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("activate: read log: %w", err)
	}
	active := a.currentLogName()
	var logs []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".log") || name == active {
			continue
		}
		logs = append(logs, name)
	}
	// Timestamp-prefixed names sort newest first in reverse order.
	sort.Sort(sort.Reverse(sort.StringSlice(logs)))
	now := a.clock().Now()
	for i, name := range logs {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := filepath.Join(logDir, name)
		if a.recent(p) {
			continue
		}
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if i < maxKeptLogs && now.Sub(info.ModTime()) <= logRetention {
			continue
		}
		if err := os.Remove(p); err != nil {
			return fmt.Errorf("activate: delete log/%s: %w", name, err)
		}
		a.logf("deleted log/%s (%d bytes)", name, info.Size())
		result.Entries = append(result.Entries, "log/"+name)
		result.Freed += info.Size()
	}
	return nil
}

// uploadGrace is how long an upload may sit before the lock is taken.
// clockSkewGrace tolerates a small backward clock step (for example NTP) so
// brand-new uploads are not treated as stale, while still bounding far-future mtimes.
const (
	uploadGrace    = time.Hour
	clockSkewGrace = 15 * time.Minute
)

func (a *Activator) recent(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	age := a.clock().Now().Sub(info.ModTime())
	return age >= -clockSkewGrace && age < uploadGrace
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
