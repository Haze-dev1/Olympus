// Package lock reads and writes stack.lock and resolves image tags to index
// digests through the container registry API.
package lock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// File is the contents of stack.lock. Map keys are written in sorted order by
// encoding/json.
type File struct {
	Version int              `json:"version"`
	Inputs  map[string]Input `json:"inputs"`
	Tools   map[string]Tool  `json:"tools"`
}

// Input pins one catalog input by revision and content hash.
type Input struct {
	URL  string `json:"url"`
	Rev  string `json:"rev"`
	Hash string `json:"hash"`
}

// Tool pins one tool's image by index digest. Platforms lists the
// "os/architecture" pairs the resolved index contains, so the apply preflight
// can compare them with the server without contacting a registry again.
type Tool struct {
	Image string `json:"image"`
	// Ref is the unresolved reference the pin was made from. A recipe that now
	// asks for a different image must not silently reuse the old digest.
	Ref       string   `json:"ref,omitempty"`
	ImageTag  string   `json:"image_tag,omitempty"`
	Platforms []string `json:"platforms,omitempty"`
}

var (
	revRE   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hashRE  = regexp.MustCompile(`^sha256-[0-9a-f]{64}$`)
	imageRE = regexp.MustCompile(`^[^\s@]+@sha256:[0-9a-f]{64}$`)
)

// Validate checks the parts of the format the CLI depends on: one known
// version, full revisions, sha256 content hashes and digest-pinned images.
func (f *File) Validate() error {
	if f == nil {
		return errors.New("lock: nil file")
	}
	if f.Version != 1 {
		return fmt.Errorf("lock: unsupported version %d", f.Version)
	}
	if len(f.Inputs) == 0 {
		return errors.New("lock: no inputs")
	}
	for name, in := range f.Inputs {
		if name == "" || in.URL == "" {
			return fmt.Errorf("lock: input %q has an empty url", name)
		}
		if !revRE.MatchString(in.Rev) {
			return fmt.Errorf("lock: input %q has an invalid rev %q", name, in.Rev)
		}
		if !hashRE.MatchString(in.Hash) {
			return fmt.Errorf("lock: input %q has an invalid hash %q", name, in.Hash)
		}
	}
	for name, tool := range f.Tools {
		if name == "" || !imageRE.MatchString(tool.Image) {
			return fmt.Errorf("lock: tool %q is not pinned to a digest: %q", name, tool.Image)
		}
		for _, platform := range tool.Platforms {
			if !validPlatform(platform) {
				return fmt.Errorf("lock: tool %q has an invalid image platform %q", name, platform)
			}
		}
	}
	return nil
}

var platformRE = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+$`)

// validPlatform bounds registry-supplied text that is written to the lock and
// later printed in a plan message.
func validPlatform(p string) bool {
	return len(p) <= 64 && platformRE.MatchString(p)
}

// canonicalPlatforms sorts and de-duplicates without mutating the input.
func canonicalPlatforms(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, p := range in {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Read parses a lock file, rejecting unknown fields and trailing data.
func Read(path string) (*File, error) {
	data, err := readLimited(path)
	if err != nil {
		return nil, fmt.Errorf("lock: read: %w", err)
	}
	if err := rejectDuplicateKeys(json.NewDecoder(bytes.NewReader(data))); err != nil {
		return nil, fmt.Errorf("lock: parse %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("lock: parse %s: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("lock: parse %s: trailing data", path)
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("lock: %s: %w", path, err)
	}
	return &f, nil
}

// Marshal returns the canonical encoding: two-space indent, sorted keys and
// one trailing newline.
func Marshal(f *File) ([]byte, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	c := *f
	if c.Inputs == nil {
		c.Inputs = map[string]Input{}
	}
	if c.Tools == nil {
		c.Tools = map[string]Tool{}
	} else {
		tools := make(map[string]Tool, len(c.Tools))
		for name, tool := range c.Tools {
			tool.Platforms = canonicalPlatforms(tool.Platforms)
			tools[name] = tool
		}
		c.Tools = tools
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("lock: encode: %w", err)
	}
	return append(data, '\n'), nil
}

// Write atomically replaces path with the canonical encoding.
func Write(path string, f *File) error {
	data, err := Marshal(f)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".stack.lock-*")
	if err != nil {
		return fmt.Errorf("lock: create temporary file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("lock: write: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("lock: set mode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("lock: close: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("lock: replace %s: %w", path, err)
	}
	return nil
}

// Matches reports whether the pin was made for the image ref now asked for.
// Locks written before Ref existed can only be compared by repository.
func (t Tool) Matches(ref string) bool {
	if t.Ref != "" {
		return t.Ref == ref
	}
	return repository(t.Image) == repository(ref)
}

func repository(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return ref
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if err == nil && len(data) > 4<<20 {
		err = errors.New("file exceeds 4 MiB")
	}
	return data, err
}

// rejectDuplicateKeys consumes one JSON value. encoding/json keeps the last of
// two equal keys, which would accept a badly merged lock.
func rejectDuplicateKeys(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for dec.More() {
		if delim == '{' {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name, _ := key.(string)
			if seen[strings.ToLower(name)] {
				return fmt.Errorf("duplicate key %q", name)
			}
			seen[strings.ToLower(name)] = true
		}
		if err := rejectDuplicateKeys(dec); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}
