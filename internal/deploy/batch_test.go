package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/eval"
)

// countCalls returns how often the connection ran a command, ignoring sudo.
func countCalls(f *fakeConn, command string) int {
	n := 0
	for _, a := range f.calls {
		line := strings.TrimPrefix(strings.Join(a, " "), "sudo -n ")
		if line == command || strings.HasPrefix(line, command+" ") {
			n++
		}
	}
	return n
}

func TestUploadActivatorSkipsMatchingBinary(t *testing.T) {
	data := dummyELF64x86()
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	local := filepath.Join(t.TempDir(), "olym-activator")
	if err := os.WriteFile(local, data, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := strings.Repeat("0", 64)
	release := map[string]string{"x86_64": sum}
	for _, tc := range []struct {
		name          string
		version       string
		release       map[string]string
		unsafeDev     bool
		local         string
		remoteSum     string // digest of the binary already on the server; empty means absent
		remoteVersion string
		uploads       int
		wantErr       bool
	}{
		{name: "release match needs no local file", version: "1.0.0", release: release, remoteSum: sum, remoteVersion: "1.0.0"},
		{name: "release absent", version: "1.0.0", release: release, local: local, uploads: 1},
		{name: "release checksum differs", version: "1.0.0", release: release, local: local, remoteSum: stale, remoteVersion: "1.0.0", uploads: 1},
		{name: "release version differs", version: "1.0.0", release: release, local: local, remoteSum: sum, remoteVersion: "0.9.0", uploads: 1},
		{name: "release without checksum", version: "1.0.0", local: local, remoteSum: sum, remoteVersion: "1.0.0", wantErr: true},
		{name: "dev identical", version: eval.DevelopmentVersion, unsafeDev: true, local: local, remoteSum: sum, remoteVersion: eval.DevelopmentVersion},
		{name: "dev rebuilt", version: eval.DevelopmentVersion, unsafeDev: true, local: local, remoteSum: stale, remoteVersion: eval.DevelopmentVersion, uploads: 1},
		{name: "dev without opt-in", version: eval.DevelopmentVersion, local: local, remoteSum: sum, remoteVersion: eval.DevelopmentVersion, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := root + "/bin/olym-" + tc.version
			uploaded := ""
			f := &fakeConn{}
			f.run = func(a []string, in io.Reader) ([]byte, []byte, error) {
				switch {
				case a[0] == "uname":
					return okOutput("x86_64\n")
				case a[0] == "install":
					b, _ := io.ReadAll(in)
					uploaded = fmt.Sprintf("%x", sha256.Sum256(b))
				case a[0] == "sha256sum" && a[2] == dest:
					if tc.remoteSum == "" {
						return nil, nil, commandExit(1)
					}
					return okOutput(tc.remoteSum + "  " + dest)
				case a[0] == "sha256sum":
					return okOutput(uploaded + "  " + a[2])
				case a[0] == dest:
					if tc.remoteSum != sum {
						t.Error("ran an activator whose checksum does not match")
					}
					return okOutput(tc.remoteVersion)
				case strings.HasPrefix(a[0], root+"/bin/.incoming-"):
					return okOutput(tc.version)
				}
				return okOutput("")
			}
			c := Client{Conn: f, Version: tc.version, ReleaseChecksums: tc.release, UnsafeDevActivator: tc.unsafeDev}
			err := c.UploadActivator(t.Context(), tc.local)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got error %v, want error %t", err, tc.wantErr)
			}
			if got := countCalls(f, "install"); got != tc.uploads {
				t.Errorf("got %d uploads, want %d", got, tc.uploads)
			}
			if tc.wantErr {
				if countCalls(f, dest) != 0 || countCalls(f, "ln") != 0 {
					t.Errorf("ran or published a refused activator: %q", f.calls)
				}
				return
			}
			if c.binary != dest || c.checksum != sum {
				t.Errorf("client activator is (%q, %q), want (%q, %q)", c.binary, c.checksum, dest, sum)
			}
			if got := countCalls(f, "ln -sfn -- olym-"+tc.version); got != 1 {
				t.Errorf("updated the olym link %d times, want 1", got)
			}
		})
	}
}

func TestUploadEntryVerifiesInOneBatch(t *testing.T) {
	files := map[string][]byte{"files/a": []byte("a"), "files/b c": []byte("b"), "files/it's": []byte("c")}
	const entry = "sha256-entry"
	t.Run("published once verified", func(t *testing.T) {
		f, dir := filesystemConn(t, false)
		c := Client{Conn: f}
		if err := c.uploadEntry(t.Context(), entry, files); err != nil {
			t.Fatal(err)
		}
		if got := countCalls(f, "sha256sum"); got != 1 {
			t.Errorf("a new entry took %d sha256sum commands, want 1", got)
		}
		if err := c.uploadEntry(t.Context(), entry, files); err != nil {
			t.Fatal(err)
		}
		if got := countCalls(f, "sha256sum"); got != 2 {
			t.Errorf("reusing an entry brought sha256sum commands to %d, want 2", got)
		}
		if err := os.WriteFile(filepath.Join(dir, "store", entry, "files/b c"), []byte("drift"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := c.uploadEntry(t.Context(), entry, files); err == nil || !strings.Contains(err.Error(), "changed on the server") {
			t.Errorf("got %v, want store drift refused", err)
		}
		if err := os.Remove(filepath.Join(dir, "store", entry, "files/a")); err != nil {
			t.Fatal(err)
		}
		if err := c.uploadEntry(t.Context(), entry, files); err == nil {
			t.Error("reused an entry with a missing file")
		}
	})
	// Another run may publish the entry between the existence check and mv -n,
	// which then moves nothing and reports nothing.
	for _, tampered := range []bool{false, true} {
		t.Run(fmt.Sprintf("lost publish race, tampered=%t", tampered), func(t *testing.T) {
			f, _ := filesystemConn(t, false)
			server := f.run
			hashes := 0
			f.run = func(a []string, in io.Reader) ([]byte, []byte, error) {
				if a[0] == "mv" {
					return okOutput("")
				}
				if a[0] == "sha256sum" {
					hashes++
					if hashes == 2 {
						var out strings.Builder
						for _, p := range a[2:] {
							data := files[strings.TrimPrefix(p, root+"/store/"+entry+"/")]
							if tampered {
								data = []byte("tampered")
							}
							fmt.Fprintf(&out, "%x  %s\n", sha256.Sum256(data), p)
						}
						return okOutput(out.String())
					}
				}
				return server(a, in)
			}
			err := (&Client{Conn: f}).uploadEntry(t.Context(), entry, files)
			if (err != nil) != tampered || hashes != 2 {
				t.Errorf("got error %v after %d hash commands, want error %t after 2", err, hashes, tampered)
			}
		})
	}
}

func TestServerFactsAreReadOnce(t *testing.T) {
	data := dummyELF64x86()
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
		if a[0] == "sudo" {
			a = a[2:]
		}
		switch strings.Join(a, " ") {
		case "id -u":
			return okOutput("1000\n")
		case cmdOS:
			return okOutput("ID=ubuntu\nVERSION_ID=24.04\n")
		case cmdUname:
			return okOutput("x86_64\n")
		}
		if a[0] == "sha256sum" {
			return okOutput(sum + "  " + a[2])
		}
		return okOutput("1.0.0")
	}}
	c := Client{Conn: f, Version: "1.0.0", ReleaseChecksums: map[string]string{"x86_64": sum}}
	// The order apply uses.
	for _, step := range []func(context.Context) error{
		c.UseServer,
		func(ctx context.Context) error { _, err := c.Preflight(ctx, PreflightRequest{}); return err },
		func(ctx context.Context) error { return c.VerifyActivator(ctx, "") },
		c.PrepareServer,
		func(ctx context.Context) error { return c.UploadActivator(ctx, "") },
	} {
		if err := step(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, command := range []string{"id -u", "true", cmdOS, cmdUname} {
		if got := countCalls(f, command); got != 1 {
			t.Errorf("%q ran %d times, want 1", command, got)
		}
	}
	if !c.sudo {
		t.Error("lost sudo after reusing the privilege check")
	}
}

func TestActivatePollBackoff(t *testing.T) {
	ms := func(values ...int) []time.Duration {
		var d []time.Duration
		for _, v := range values {
			d = append(d, time.Duration(v)*time.Millisecond)
		}
		return d
	}
	for _, tc := range []struct {
		name           string
		confirmTimeout string
		want           []time.Duration
	}{
		{name: "default", want: ms(200, 400, 800, 1000, 1000, 200, 400)},
		{name: "minute window", confirmTimeout: "60s", want: ms(200, 400, 800, 1000, 1000, 200, 400)},
		{name: "short window", confirmTimeout: "5s", want: ms(200, 400, 500, 500, 500, 200, 400)},
		{name: "tiny window", confirmTimeout: "1s", want: ms(200, 200, 200, 200, 200, 200, 200)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := testGeneration(t)
				const awaitingAt, doneAt = 6, 8
				var polls []time.Time
				request := ""
				f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
					switch a[0] {
					case "sha256sum":
						return okOutput("digest  binary")
					case "systemd-run":
						request = a[slices.Index(a, "-request")+1]
					case "systemctl":
						if a[1] == "show" {
							polls = append(polls, time.Now())
							if len(polls) == doneAt {
								return okOutput("ActiveState=active\nSubState=exited\nExecMainStatus=0\nExecMainCode=1")
							}
							return okOutput("ActiveState=active\nSubState=running\nExecMainStatus=0\nExecMainCode=0")
						}
					case "cat":
						if len(polls) == 0 {
							return nil, nil, errors.New("no state")
						}
						state := activate.State{Request: request, Version: 1, ID: g.Manifest.ID, Status: activate.StatusActivating}
						if len(polls) >= awaitingAt {
							state.Status, state.Nonce, state.Deadline = activate.StatusAwaiting, "nonce", time.Now().Add(time.Minute)
						}
						b, _ := json.Marshal(state)
						return b, nil, nil
					}
					return okOutput("test")
				}}
				fresh := &fakeConn{run: func([]string, io.Reader) ([]byte, []byte, error) { return okOutput("") }}
				c := Client{Conn: f, Version: "test", binary: root + "/bin/olym-test", checksum: "digest", ConfirmTimeout: tc.confirmTimeout, Reconnect: func() (Connection, error) { return fresh, nil }}
				if code, err := c.Activate(t.Context(), g.Manifest.ID); code != 0 || err != nil {
					t.Fatalf("got (%d, %v), want success", code, err)
				}
				var got []time.Duration
				for i := 1; i < len(polls); i++ {
					got = append(got, polls[i].Sub(polls[i-1]))
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("poll delays are %v, want %v", got, tc.want)
				}
				if len(fresh.calls) != 1 {
					t.Errorf("confirmed %d times, want 1", len(fresh.calls))
				}
			})
		})
	}
}
