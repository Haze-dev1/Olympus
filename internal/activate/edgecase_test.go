package activate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/generation"
)

// A rollback names every store entry it misses, before it changes anything.
func TestRollbackNamesMissingStoreEntries(t *testing.T) {
	hashOne, hashTwo := generation.Hash([]byte("one")), generation.Hash([]byte("two"))
	for _, tc := range []struct {
		name   string
		remove func(first string) []string // store paths to delete
		want   func(first string) []string
	}{
		{
			name:   "one tool entry",
			remove: func(string) []string { return []string{hashOne} },
			want:   func(string) []string { return []string{"store/" + hashOne + " (one)"} },
		},
		{
			name:   "every tool entry",
			remove: func(string) []string { return []string{hashOne, hashTwo} },
			want: func(string) []string {
				return []string{"store/" + hashOne + " (one)", "store/" + hashTwo + " (two)"}
			},
		},
		{
			name:   "one file of an entry",
			remove: func(string) []string { return []string{hashTwo + "/files/etc/two.json"} },
			want:   func(string) []string { return []string{"store/" + hashTwo + " (two)"} },
		},
		{
			name:   "generation entry",
			remove: func(first string) []string { return []string{"gen-" + first} },
			want:   func(first string) []string { return []string{"store/gen-" + first} },
		},
		{
			name:   "generation compose file",
			remove: func(first string) []string { return []string{"gen-" + first + "/compose.yaml"} },
			want:   func(first string) []string { return []string{"store/gen-" + first} },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tools := map[string]generation.Tool{}
			for name, hash := range map[string]string{"one": hashOne, "two": hashTwo} {
				entry := tool("key")
				entry.Hash = hash
				entry.Files = map[string]string{"/etc/" + name + ".json": generation.Hash(nil)}
				tools[name] = entry
				file := filepath.Join(f.Root, "store", hash, "files", "etc", name+".json")
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			first := f.addGeneration(t, "first", tools, "services: {}\n")
			writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"one":{"secrets":{"key":"OLYM_SENTINEL"}},"two":{"secrets":{"key":"OLYM_SENTINEL"}}}}`)
			f.activate(t, first)
			// The second generation needs neither entry.
			f.activate(t, f.addGeneration(t, "second", map[string]generation.Tool{"one": tool("key")}, "services: {}\n"))
			if err := f.CheckRollback(); err != nil {
				t.Fatalf("complete store: got %v, want nil", err)
			}
			for _, path := range tc.remove(first) {
				if err := os.RemoveAll(filepath.Join(f.Root, "store", path)); err != nil {
					t.Fatal(err)
				}
			}
			before, calls := f.mustState(t), len(f.runner.calls())

			for name, err := range map[string]error{"rollback": f.Rollback(t.Context()), "check": f.CheckRollback()} {
				missing, ok := errors.AsType[*MissingStoreError](err)
				if !ok {
					t.Fatalf("%s: got %v, want a MissingStoreError", name, err)
				}
				if want := tc.want(first); !slices.Equal(missing.Entries, want) || missing.Generation != first {
					t.Errorf("%s: got %+v, want generation %s and entries %q", name, missing, first, want)
				}
				for _, want := range append(tc.want(first), first, "olym apply", "stack.lock") {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s: error %q does not mention %q", name, err, want)
					}
				}
				if strings.Contains(err.Error(), "OLYM_SENTINEL") {
					t.Errorf("%s: secret value in error", name)
				}
			}
			if got := f.mustState(t); got != before {
				t.Errorf("state changed: got %+v, want %+v", got, before)
			}
			if got := len(f.runner.calls()); got != calls {
				t.Errorf("rollback ran %d Compose commands, want none", got-calls)
			}
			if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/2" {
				t.Errorf("current is %q, want generations/2", got)
			}
		})
	}
}

func TestCheckRollbackWithoutPrevious(t *testing.T) {
	f := newFixture(t)
	if err := f.CheckRollback(); err != nil {
		t.Errorf("empty server: got %v, want nil", err)
	}
	f.activate(t, f.addGeneration(t, "first", nil, "services: {}\n"))
	if err := f.CheckRollback(); err != nil {
		t.Errorf("first generation: got %v, want nil", err)
	}
}

func TestProjectVolumes(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		want         []string
		fails        bool
	}{
		{name: "sorted", script: "printf 'olympus_two_data\\nolympus_one_data\\n'", want: []string{"olympus_one_data", "olympus_two_data"}},
		{name: "none", script: "exit 0", want: []string{}},
		{name: "docker fails", script: "echo olympus_one_data; exit 1", fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			calls := filepath.Join(dir, "calls")
			t.Setenv("CALLS", calls)
			t.Setenv("PATH", dir)
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\necho \"$*\" >> \"$CALLS\"\n"+tc.script+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			got, err := ProjectVolumes(t.Context())
			if (err != nil) != tc.fails || !slices.Equal(got, tc.want) || (got == nil) != tc.fails {
				t.Fatalf("got %#v, error %v; want %#v, failure %t", got, err, tc.want, tc.fails)
			}
			argv, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			// A11: only volumes labelled for the project are listed.
			if want := "volume ls --filter label=com.docker.compose.project=olympus --format {{.Name}}\n"; string(argv) != want {
				t.Errorf("docker argv got %q, want %q", argv, want)
			}
		})
	}
}

// diskFullRunner runs the real Compose pull and build against a docker that
// reports a full disk, but only for the generation that does not fit.
type diskFullRunner struct {
	*fakeRunner
	compose Compose
	verb    string
	id      string
}

func (r diskFullRunner) Pull(ctx context.Context, file string) error {
	if r.verb == "pull" && strings.Contains(file, r.id) {
		return r.compose.Pull(ctx, file)
	}
	return r.fakeRunner.Pull(ctx, file)
}

func (r diskFullRunner) Build(ctx context.Context, file string) error {
	if r.verb == "build" && strings.Contains(file, r.id) {
		return r.compose.Build(ctx, file)
	}
	return r.fakeRunner.Build(ctx, file)
}

func TestDiskFullKeepsCurrent(t *testing.T) {
	const compose = "services:\n  demo:\n    image: demo\n    build: {context: .}\n"
	// Docker capitalises the reason in some errors, after a long path.
	long := "failed to register layer: write /" + strings.Repeat("x", 300) + ": No space left on device"
	for _, tc := range []struct {
		name, verb, output string
		first              bool
		diskFull           bool
	}{
		{name: "pull on update", verb: "pull", output: "write /data: no space left on device", diskFull: true},
		{name: "build on update", verb: "build", output: "write /data: no space left on device", diskFull: true},
		{name: "capitalised after a long path", verb: "pull", output: long, diskFull: true},
		{name: "pull on first apply", verb: "pull", output: "write /data: no space left on device", first: true, diskFull: true},
		{name: "another failure", verb: "pull", output: "manifest unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if !tc.first {
				f.activate(t, f.addGeneration(t, "first", map[string]generation.Tool{"demo": tool()}, "services: {}\n"))
			}
			second := f.addGeneration(t, "second", map[string]generation.Tool{"demo": tool()}, compose)
			bin := filepath.Join(t.TempDir(), "docker")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '"+tc.output+"' >&2\nexit 1\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			f.Runner = diskFullRunner{fakeRunner: f.runner, compose: Compose{Bin: bin}, verb: tc.verb, id: second}

			err := f.Activate(t.Context(), second)
			if _, ok := errors.AsType[*RolledBackError](err); !ok {
				t.Fatalf("got %v, want a RolledBackError", err)
			}
			if got := errors.Is(err, ErrDiskFull); got != tc.diskFull {
				t.Errorf("errors.Is(ErrDiskFull) = %t, want %t: %v", got, tc.diskFull, err)
			}
			if got := strings.Contains(err.Error(), "free disk space on the server"); got != tc.diskFull {
				t.Errorf("error %q: disk advice present = %t, want %t", err, got, tc.diskFull)
			}
			if got := f.mustState(t).Status; got != StatusRolledBack {
				t.Errorf("state is %q, want %q", got, StatusRolledBack)
			}
			numbers, err := f.generations()
			if err != nil {
				t.Fatal(err)
			}
			if tc.first {
				if exists(f.currentLink()) || len(numbers) != 0 {
					t.Errorf("a failed first apply left current or generations %v", numbers)
				}
				return
			}
			if got := readlink(t, f.currentLink()); got != "generations/1" || !slices.Equal(numbers, []int{1}) {
				t.Errorf("current is %q with generations %v, want generations/1 only", got, numbers)
			}
		})
	}
}

func TestOpenCodeSchema(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"guarded", `{"$schema":"https://opencode.ai/config.json"}`, true},
		{"missing", `{"env":"{env:LAB_CREDENTIAL}"}`, false},
		{"blank", `{"$schema":" "}`, false},
		{"wrong type", `{"$schema":true}`, false},
		{"wrong case", `{"$Schema":"x"}`, false},
		{"invalid JSON", `{"$schema":`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasOpenCodeSchema([]byte(tc.body)); got != tc.ok {
				t.Errorf("schema accepted = %t, want %t", got, tc.ok)
			}
		})
	}
}
