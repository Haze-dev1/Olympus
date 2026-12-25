package remote

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
)

type exitStatus int

func (e exitStatus) Error() string   { return "command failed" }
func (e exitStatus) ExitStatus() int { return int(e) }

func TestSHA256Sums(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name    string
		paths   []string
		out     string
		err     error
		want    map[string]string
		wantErr bool
		calls   int
	}{
		{name: "no files", want: map[string]string{}},
		{name: "one batch", paths: []string{"/x", "/y z"}, out: a + "  /x\n" + b + "  /y z\n", want: map[string]string{"/x": a, "/y z": b}, calls: 1},
		{name: "escaped name", paths: []string{`/x\y`}, out: `\` + a + `  /x\\y` + "\n", want: map[string]string{`/x\y`: a}, calls: 1},
		{name: "unreadable file is left out", paths: []string{"/gone", "/x"}, out: a + "  /x\n", err: fmt.Errorf("run: %w", exitStatus(1)), want: map[string]string{"/x": a}, calls: 1},
		{name: "silent omission", paths: []string{"/x", "/y"}, out: a + "  /x\n", wantErr: true, calls: 1},
		{name: "malformed digest", paths: []string{"/x"}, out: "nonsense  /x\n", wantErr: true, calls: 1},
		{name: "digest for another file", paths: []string{"/x"}, out: a + "  /other\n", wantErr: true, calls: 1},
		{name: "other exit status", paths: []string{"/x"}, out: a + "  /x\n", err: exitStatus(127), wantErr: true, calls: 1},
		{name: "connection failure", paths: []string{"/x"}, err: errors.New("connection lost"), wantErr: true, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := SHA256Sums(t.Context(), func(_ context.Context, args []string) ([]byte, error) {
				calls++
				if want := append([]string{"sha256sum", "--"}, tc.paths...); strings.Join(args, "\x00") != strings.Join(want, "\x00") {
					t.Errorf("got argv %q, want %q", args, want)
				}
				return []byte(tc.out), tc.err
			}, tc.paths)
			if (err != nil) != tc.wantErr || !maps.Equal(got, tc.want) || calls != tc.calls {
				t.Errorf("got (%v, %v) in %d calls, want (%v, error %t) in %d", got, err, calls, tc.want, tc.wantErr, tc.calls)
			}
		})
	}
}

func TestSHA256SumsSplitsLongCommands(t *testing.T) {
	sum := strings.Repeat("a", 64)
	var paths []string
	for i := range 1000 {
		// Quotes grow fourfold when quoted, so the limit must count that.
		paths = append(paths, fmt.Sprintf("/store/%04d/%s", i, strings.Repeat("'", 20)))
	}
	calls := 0
	got, err := SHA256Sums(t.Context(), func(_ context.Context, args []string) ([]byte, error) {
		calls++
		if n := len(joinArgs(args)); n > 32<<10 {
			t.Errorf("command is %d bytes, want at most 32 KiB", n)
		}
		var out strings.Builder
		for _, p := range args[2:] {
			fmt.Fprintf(&out, "%s  %s\n", sum, p)
		}
		return []byte(out.String()), nil
	}, paths)
	if err != nil || len(got) != len(paths) {
		t.Fatalf("got %d sums, error %v; want %d", len(got), err, len(paths))
	}
	if calls < 2 || calls > 5 {
		t.Errorf("got %d commands for %d files, want a few", calls, len(paths))
	}
}
