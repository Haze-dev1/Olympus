package activate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuildDeduplicatesImagesAndReusesExisting(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "docker")
	file := filepath.Join(dir, "compose.yaml")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + calls + "'\ncase \"$*\" in\n'image inspect existing') exit 0;;\n'image inspect missing'|'image inspect absent') exit 1;;\nesac\n"
	if e := os.WriteFile(bin, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	data := "services:\n  a:\n    image: missing\n    build: {context: /store/a}\n  a-init:\n    image: missing\n    build: {context: /store/a}\n  b:\n    image: existing\n    build: {context: /store/b}\n  c:\n    image: registry/image@sha256:abc\n  d:\n    image: absent\n    build: {context: /store/d}\n"
	if e := os.WriteFile(file, []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
	if e := (Compose{Bin: bin}).Build(context.Background(), file); e != nil {
		t.Fatal(e)
	}
	got, e := os.ReadFile(calls)
	if e != nil {
		t.Fatal(e)
	}
	want := "image inspect missing\nimage inspect existing\nimage inspect absent\ncompose -p olympus -f " + file + " build --build-arg SOURCE_DATE_EPOCH=0 a d\n"
	if string(got) != want {
		t.Fatalf("commands: %s", got)
	}

	// With nothing missing, a bare "build" would rebuild every service.
	if e := os.WriteFile(file, []byte("services:\n  b:\n    image: existing\n    build: {context: /store/b}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(calls); e != nil {
		t.Fatal(e)
	}
	if e := (Compose{Bin: bin}).Build(context.Background(), file); e != nil {
		t.Fatal(e)
	}
	if got, _ := os.ReadFile(calls); string(got) != "image inspect existing\n" {
		t.Fatalf("commands with every image present: %s", got)
	}
}

func TestComposeLifecycleArguments(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(Compose) error
		want []string
	}{
		{
			name: "recreate includes init dependencies and removes orphans",
			run:  func(c Compose) error { return c.Recreate(context.Background(), "generation.yaml", []string{"one"}) },
			want: []string{"up", "-d", "--no-build", "--pull", "never", "--force-recreate", "--remove-orphans", "one"},
		},
		{
			name: "down includes orphans without removing volumes",
			run:  func(c Compose) error { return c.Down(context.Background(), "generation.yaml") },
			want: []string{"down", "--remove-orphans"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output strings.Builder
			if err := tc.run(Compose{Bin: "/bin/echo", Log: &output}); err != nil {
				t.Fatal(err)
			}
			got := strings.Fields(output.String())
			want := append([]string{"compose", "-p", "olympus", "-f", "generation.yaml"}, tc.want...)
			if !slices.Equal(got, want) {
				t.Errorf("Compose argv = %q, want %q", got, want)
			}
		})
	}
}

func TestDestroyProjectFallback(t *testing.T) {
	for _, state := range []string{"fresh", "kept", "damaged", "interrupted", "no docker", "network error"} {
		t.Run(state, func(t *testing.T) {
			f := newFixture(t)
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			calls := filepath.Join(dir, "calls")
			t.Setenv("CALLS", calls)
			t.Setenv("STATE", state)
			script := `#!/bin/sh
echo "$*" >> "$CALLS"
case "$1 $2" in
  "container ls") echo abc ;;
  "network ls") echo def ;;
  "network rm") if [ "$STATE" = "network error" ]; then exit 1; fi ;;
  "volume ls") echo data ;;
esac
`
			if state != "no docker" {
				if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if state == "kept" || state == "damaged" || state == "interrupted" {
				id := f.addGeneration(t, "first", nil, "services: {}\n")
				f.activate(t, id)
				if state == "interrupted" {
					if err := f.begin(id); err != nil {
						t.Fatal(err)
					}
				}
				if state == "kept" {
					if err := f.Destroy(t.Context(), false); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(filepath.Join(f.Root, "store", "gen-"+id, "manifest.json"), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			f.Runner = Compose{}
			err := f.Destroy(t.Context(), true)
			if state == "network error" {
				if err == nil {
					t.Fatal("ignored network error")
				}
				if _, e := os.Stat(filepath.Join(f.Root, "store")); e != nil {
					t.Fatal(e)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(f.Root)
			if err != nil || len(entries) != 1 || entries[0].Name() != "lock" {
				t.Fatalf("remaining files %v, err %v", entries, err)
			}
			if state == "no docker" {
				return
			}
			got, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			want := `container ls --quiet --filter label=com.docker.compose.project=olympus --no-trunc --all
container rm -f -- abc
network ls --quiet --filter label=com.docker.compose.project=olympus --no-trunc
network rm -- def
volume ls --filter label=com.docker.compose.project=olympus --format {{.Name}}
volume rm -- data
`
			if string(got) != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
}

func TestComposeFailureLog(t *testing.T) {
	for _, verb := range []string{"pull", "build", "up", "down", "exec", "post_install"} {
		t.Run(verb, func(t *testing.T) {
			f := newFixture(t)
			dir := t.TempDir()
			bin := filepath.Join(dir, "docker")
			script := `#!/bin/sh
echo private-stdout
echo 'error: no space left on device private-stderr' >&2
exit 1
`
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "compose.yaml")
			if err := os.WriteFile(file, []byte("services:\n  demo:\n    image: missing\n    build: {context: .}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			c := Compose{Bin: bin}
			if err := f.ensureRoot(); err != nil {
				t.Fatal(err)
			}
			closeLog, err := f.beginLog("activate")
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			switch verb {
			case "pull":
				err = c.Pull(ctx, file)
			case "build":
				err = c.Build(ctx, file)
			case "up":
				err = c.Up(ctx, file)
			case "down":
				err = c.Down(ctx, file)
			case "exec":
				err = c.Exec(ctx, file, "demo", nil)
			case "post_install":
				err = c.PostInstall(ctx, file, "demo", nil)
			}
			f.logf("failure: %v", err)
			closeLog()
			if err == nil {
				t.Fatal("expected failure")
			}
			files, err := os.ReadDir(filepath.Join(f.Root, "log"))
			if err != nil || len(files) != 1 {
				t.Fatal(err)
			}
			info, err := files[0].Info()
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("expected private log")
			}
			b, err := os.ReadFile(filepath.Join(f.Root, "log", files[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			wantReason := verb != "exec" && verb != "post_install"
			if strings.Contains(string(b), "private") || strings.Contains(string(b), "no space left on device") != wantReason {
				t.Fatalf("unexpected log %q", b)
			}
		})
	}
}

func TestComposePruneImages(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "docker")
	script := `#!/bin/sh
printf '%s\n' "$*" >> '` + calls + `'
if [ "$1" = "images" ]; then
  printf '%s\n' \
    'olympus/codex:sha256-aaaaaaaaaaaa' \
    'olympus/codex:sha256-bbbbbbbbbbbb' \
    'olympus/codex:sha256-bbbbbbbbbbbb' \
    'olympus/custom:latest' \
    'ghcr.io/anomalyco/opencode:1.0.196'
  exit 0
fi
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	keep := map[string]bool{"olympus/codex:sha256-aaaaaaaaaaaa": true}
	removed, err := (Compose{Bin: bin}).PruneImages(context.Background(), keep)
	if err != nil {
		t.Fatal(err)
	}
	wantRemoved := []string{"olympus/codex:sha256-bbbbbbbbbbbb"}
	if !slices.Equal(removed, wantRemoved) {
		t.Fatalf("removed = %q, want %q", removed, wantRemoved)
	}
	raw, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	gotCalls := string(raw)
	if !strings.Contains(gotCalls, "image rm -- olympus/codex:sha256-bbbbbbbbbbbb") {
		t.Fatalf("missing image rm call in:\n%s", gotCalls)
	}
	for _, untouched := range []string{"sha256-aaaaaaaaaaaa", "olympus/custom:latest", "opencode"} {
		if strings.Contains(gotCalls, untouched) {
			t.Fatalf("touched protected/non-Olympus image %q in:\n%s", untouched, gotCalls)
		}
	}
}
