package activate

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/generation"
)

func TestReadConfig(t *testing.T) {
	a := Activator{Root: t.TempDir()}
	hash := generation.Hash([]byte("tool"))
	body := []byte("{}")
	digest := generation.Hash(body)
	base := filepath.Join(a.Root, "store", hash, "files")
	if err := os.MkdirAll(filepath.Join(base, "real"), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "real", "config.json")
	if err := os.WriteFile(target, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(target), filepath.Join(base, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(base, "link.json")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, hash, digest string
		limit                    int
		ok                       bool
	}{
		{"regular", "real/config.json", hash, digest, len(body), true},
		{"symlinked parent", "linked/config.json", hash, digest, len(body), false},
		{"symlinked leaf", "link.json", hash, digest, len(body), false},
		{"directory", "real", hash, digest, len(body), false},
		{"over limit", "real/config.json", hash, digest, len(body) - 1, false},
		{"digest mismatch", "real/config.json", hash, generation.Hash(nil), len(body), false},
		{"parent path", "real/../real/config.json", hash, digest, len(body), false},
		{"absolute path", target, hash, digest, len(body), false},
		{"invalid hash", "real/config.json", "..", digest, len(body), false},
		{"invalid digest", "real/config.json", hash, "invalid", len(body), false},
		{"invalid limit", "real/config.json", hash, digest, MaxConfigBytes + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := a.ReadConfig(tc.hash, tc.path, tc.limit, tc.digest)
			if tc.ok {
				if err != nil || !bytes.Equal(got, body) {
					t.Fatalf("got %q, %v, want %q", got, err, body)
				}
				return
			}
			if err != errReadConfig || len(got) != 0 {
				t.Fatalf("got %q, %v, want empty body and generic error", got, err)
			}
		})
	}
}

func TestRollbackOpenCodeConfig(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		refuse           bool
	}{
		{"pre-fix", "/root/.config/opencode/opencode.json", `{"auth":"{env:LAB_CREDENTIAL}"}`, true},
		{"blank", "/home/agent/.config/opencode/opencode.json", `{"$schema":" "}`, true},
		{"guarded", "/root/.config/opencode/opencode.json", `{"$schema":"https://opencode.ai/config.json","auth":"{env:LAB_CREDENTIAL}"}`, false},
		{"other tool", "/etc/tool/config.json", `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			entry := tool()
			entry.Files[tc.path] = generation.Hash([]byte(tc.body))
			file := filepath.Join(f.Root, "store", entry.Hash, "files", tc.path)
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			first := f.addGeneration(t, "first", map[string]generation.Tool{"alias": entry}, "services: {}\n")
			f.activate(t, first)
			f.activate(t, f.addGeneration(t, "second", nil, "services: {}\n"))
			before, calls := f.mustState(t), len(f.runner.calls())
			if tc.refuse {
				for _, err := range []error{f.CheckRollback(), f.Rollback(t.Context())} {
					if !errors.Is(err, ErrUnsafeOpenCode) || !strings.Contains(err.Error(), "$schema") ||
						!strings.Contains(err.Error(), "olym apply") || !strings.Contains(err.Error(), "Rotate") {
						t.Fatalf("got %v, want actionable OpenCode refusal", err)
					}
				}
				if f.mustState(t) != before || len(f.runner.calls()) != calls || readlink(t, f.currentLink()) != "generations/2" {
					t.Fatal("refused rollback changed state, containers or current")
				}
			} else {
				if err := f.CheckRollback(); err != nil {
					t.Fatal(err)
				}
				result := make(chan error, 1)
				go func() { result <- f.Rollback(t.Context()) }()
				if err := f.Confirm(first, f.waitAwaiting(t).Nonce); err != nil {
					t.Fatal(err)
				}
				if err := f.wait(t, result); err != nil || readlink(t, f.currentLink()) != "generations/1" {
					t.Fatalf("rollback returned %v, want generation 1", err)
				}
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != tc.body {
				t.Fatal("rollback changed the stored config")
			}
		})
	}
}
