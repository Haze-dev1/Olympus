package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/eval"
)

func TestServerDispatch(t *testing.T) {
	for _, args := range [][]string{{"activate"}, {"confirm", "id"}, {"version", "extra"}} {
		var out, err bytes.Buffer
		if Run(args, &out, &err) != 1 {
			t.Fatal(args)
		}
	}
	var out, err bytes.Buffer
	if Run([]string{"version"}, &out, &err) != 0 || out.String() != eval.Version+"\n" {
		t.Fatalf("version: %s %s", &out, &err)
	}
}

func TestBuildDiagnosticsDoNotLeak(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "docker")
	file := filepath.Join(dir, "compose.yaml")
	if e := os.WriteFile(bin, []byte("#!/bin/sh\necho OLYM_SENTINEL_build_output >&2\nexit 1\n"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(file, []byte("services:\n  codex:\n    image: olympus/codex:hash\n    build: {context: /store/codex}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	err := (activate.Compose{Bin: bin}).Build(context.Background(), file)
	if err == nil || strings.Contains(err.Error(), "OLYM_SENTINEL_") {
		t.Fatalf("unsafe build diagnostic: %v", err)
	}
}

func TestDiskFullReachesTheOperator(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		err          func(error) error
		want         int
	}{
		{"rolled back", "write /x: no space left on device OLYM_SENTINEL_output", func(e error) error { return &activate.RolledBackError{Cause: e} }, 7},
		{"another failure", "OLYM_SENTINEL_output", func(e error) error { return &activate.RolledBackError{Cause: e} }, 3},
		{"rollback failed too", "write /x: no space left on device OLYM_SENTINEL_output", func(e error) error {
			return &activate.RollbackFailedError{Activation: e, Rollback: e}
		}, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "docker")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '"+tc.output+"' >&2\nexit 1\n"), 0700); err != nil {
				t.Fatal(err)
			}
			err := (activate.Compose{Bin: bin}).Pull(context.Background(), "compose.yaml")
			if err == nil || strings.Contains(err.Error(), "OLYM_SENTINEL_") {
				t.Fatalf("got %v, want an error without Docker output", err)
			}
			full := strings.Contains(err.Error(), "no space left on device")
			if full != strings.Contains(tc.output, "no space left on device") {
				t.Fatalf("got %v, want the disk reason kept only when Docker gave it", err)
			}
			if full {
				err = fmt.Errorf("%w: %w", activate.ErrDiskFull, err) // as the activator marks it
			}
			var stderr bytes.Buffer
			if got := serverExit(tc.err(err), &stderr); got != tc.want {
				t.Errorf("exit code %d, want %d", got, tc.want)
			}
			if got := strings.Contains(stderr.String(), "free disk space"); got != (tc.want == 7) {
				t.Errorf("stderr %q, want disk advice only with exit 7", stderr.String())
			}
		})
	}
}

func TestServerExitStaleBaseline(t *testing.T) {
	var stderr bytes.Buffer
	if got := serverExit(activate.ErrBaselineChanged, &stderr); got != 9 || !strings.Contains(stderr.String(), "olym plan") {
		t.Errorf("got %d, %q, want internal exit 9 with replan guidance", got, &stderr)
	}
}
