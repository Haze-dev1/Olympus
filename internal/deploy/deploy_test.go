package deploy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/generation"
)

type fakeConn struct {
	run    func([]string, io.Reader) ([]byte, []byte, error)
	calls  [][]string
	closed bool
}

func (f *fakeConn) Run(_ context.Context, a []string, r io.Reader) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string{}, a...))
	return f.run(a, r)
}
func (f *fakeConn) Close() error                { f.closed = true; return nil }
func okOutput(s string) ([]byte, []byte, error) { return []byte(s), nil, nil }
func testGeneration(t *testing.T) *generation.Generation {
	t.Helper()
	g := &generation.Generation{Manifest: generation.Manifest{Version: 1, Olym: "test", Inputs: map[string]string{}, Tools: map[string]generation.Tool{}}, Files: map[string][]byte{"compose.yaml": []byte("services: {}\n")}}
	if err := g.Finish(); err != nil {
		t.Fatal(err)
	}
	return g
}
func TestPrepareServer(t *testing.T) {
	for _, tc := range []struct {
		name, os, uid string
		sudo, docker  bool
		wantErr       string
	}{
		{"unsupported", "ID=fedora\nVERSION_ID=40", "0", true, true, "unsupported OS"},
		{"no sudo", "ID=ubuntu\nVERSION_ID=24.04", "1000", false, true, "sudo -n true"},
		{"root installed", "ID=debian\nVERSION_ID=12", "0", true, true, ""},
		{"sudo install", "ID=ubuntu\nVERSION_ID=24.04", "1000", true, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeConn{}
			f.run = func(a []string, _ io.Reader) ([]byte, []byte, error) {
				if a[0] == "sudo" {
					if !tc.sudo {
						return nil, nil, errors.New("denied")
					}
					a = a[2:]
				}
				switch a[0] {
				case "cat":
					return okOutput(tc.os)
				case "id":
					return okOutput(tc.uid)
				case "dpkg":
					return okOutput("amd64\n")
				case "docker":
					if !tc.docker {
						return nil, nil, errors.New("missing")
					}
				}
				return okOutput("")
			}
			c := Client{Conn: f}
			err := c.PrepareServer(context.Background())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v", err)
				}
				for _, a := range f.calls {
					if strings.Contains(strings.Join(a, " "), "install") {
						t.Fatal("mutated before refusal")
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			installed := false
			for _, a := range f.calls {
				if tc.uid != "0" && a[0] != "cat" && a[0] != "id" && a[0] != "sudo" {
					t.Fatalf("missing sudo: %v", a)
				}
				if strings.Contains(strings.Join(a, " "), "docker-compose-plugin") {
					installed = true
				}
			}
			if installed == tc.docker {
				t.Fatal("incorrect Docker installation decision")
			}
		})
	}
}

// filesystemConn runs the transfer argv against a temporary fake server root.
func filesystemConn(t *testing.T, corrupt bool) (*fakeConn, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "store/.incoming"), 0700); err != nil {
		t.Fatal(err)
	}
	f := &fakeConn{}
	f.run = func(a []string, in io.Reader) ([]byte, []byte, error) {
		mapped := append([]string{}, a...)
		for i, v := range mapped {
			if strings.HasPrefix(v, root) {
				mapped[i] = dir + strings.TrimPrefix(v, root)
			}
		}
		if corrupt && a[0] == "sha256sum" {
			return okOutput(strings.Repeat("0", 64) + "  file\n")
		}
		if runtime.GOOS == "darwin" {
			// Stand in for the GNU options that BSD tools lack.
			switch a[0] {
			case "mv":
				from, to := mapped[len(mapped)-2], mapped[len(mapped)-1]
				if _, e := os.Lstat(to); e == nil {
					return okOutput("")
				}
				return []byte("renamed '" + from + "' -> '" + to + "'\n"), nil, os.Rename(from, to)
			case "chmod":
				mapped = slices.DeleteFunc(mapped, func(v string) bool { return v == "--" })
			}
		}
		cmd := exec.Command(mapped[0], mapped[1:]...)
		cmd.Stdin = in
		b, e := cmd.Output()
		return bytes.ReplaceAll(b, []byte(dir), []byte(root)), nil, e
	}
	return f, dir
}
func TestUploadGeneration(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprint(corrupt), func(t *testing.T) {
			f, dir := filesystemConn(t, corrupt)
			c := Client{Conn: f, Version: "test"}
			g := testGeneration(t)
			err := c.UploadGeneration(context.Background(), g)
			if corrupt {
				if err == nil {
					t.Fatal("accepted mismatch")
				}
				entries, _ := os.ReadDir(filepath.Join(dir, "store"))
				if len(entries) != 1 {
					t.Fatal("half-written store entry")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if err = c.UploadGeneration(context.Background(), g); err != nil {
					t.Fatal(err)
				}
				count := 0
				for _, a := range f.calls {
					if a[0] == "tar" {
						count++
					}
				}
				if count != 1 {
					t.Fatal("verified entry reuploaded")
				}
			}
			entries, _ := os.ReadDir(filepath.Join(dir, "store/.incoming"))
			if len(entries) != 0 {
				t.Fatal("staging not cleaned")
			}
		})
	}
}
func TestUploadGenerationRejectsChangedManifestFile(t *testing.T) {
	g := testGeneration(t)
	g.Files["manifest.json"] = []byte(`{}`)
	c := Client{Version: "test"}
	if c.UploadGeneration(context.Background(), g) == nil {
		t.Fatal("accepted changed manifest")
	}
}

func TestSendSecretsNeverUsesArgumentsOrOutput(t *testing.T) {
	sentinel := "OLYM_SENTINEL_never_print_me"
	var payload []byte
	f := &fakeConn{run: func(a []string, in io.Reader) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(a, " "), sentinel) {
			t.Fatal("secret in argv")
		}
		payload, _ = io.ReadAll(in)
		return []byte(sentinel), []byte(sentinel), errors.New(sentinel)
	}}
	c := Client{Conn: f}
	m := generation.Manifest{Tools: map[string]generation.Tool{"tool": {Secrets: []string{"credential"}}}}
	err := c.SendSecrets(context.Background(), m, map[string]ToolSecrets{"tool": {Secrets: map[string]string{"credential": sentinel}}})
	if err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("unsafe error: %v", err)
	}
	if !bytes.Contains(payload, []byte(sentinel)) {
		t.Fatal("missing stdin secret")
	}
	if !strings.Contains(strings.Join(f.calls[0], " "), "0600") {
		t.Fatal("missing mode")
	}
	var decoded map[string]any
	if json.Unmarshal(payload, &decoded) != nil || decoded["version"] != float64(1) {
		t.Fatal("invalid payload")
	}
}
func TestActivatorMismatchNeverRuns(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
		if a[0] == "uname" {
			return okOutput("x86_64")
		}
		if a[0] == "sha256sum" {
			return okOutput(strings.Repeat("0", 64))
		}
		return okOutput("")
	}}
	c := Client{Conn: f, Version: "test"}
	if c.UploadActivator(context.Background(), binary) == nil {
		t.Fatal("accepted mismatch")
	}
	for _, a := range f.calls {
		if strings.HasPrefix(a[0], root) || a[0] == "mv" || a[0] == "ln" {
			t.Fatalf("ran/published unverified binary: %v", a)
		}
	}
}
func TestActivateFreshConnectionAndExitCodes(t *testing.T) {
	for _, code := range []int{0, 1, 3, 4, 7} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			g := testGeneration(t)
			poll := 0
			freshCalls := 0
			request := ""
			fresh := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
				freshCalls++
				if a[1] != "confirm" || a[2] != g.Manifest.ID || a[3] != "nonce" {
					t.Fatal(a)
				}
				return okOutput("")
			}}
			f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
				switch a[0] {
				case "sha256sum":
					return okOutput("digest  binary")
				case "systemd-run":
					for i, v := range a {
						if v == "-request" {
							request = a[i+1]
						}
					}
				case "systemctl":
					poll++
					if poll == 1 {
						return okOutput("ActiveState=active\nExecMainStatus=0\nExecMainCode=0")
					}
					return okOutput(fmt.Sprintf("ActiveState=inactive\nExecMainStatus=%d\nExecMainCode=1", code))
				case "cat":
					if poll == 0 {
						return nil, nil, errors.New("no state")
					}
					b, _ := json.Marshal(activate.State{Request: request, Version: 1, ID: g.Manifest.ID, Status: activate.StatusAwaiting, Nonce: "nonce", Deadline: time.Now().Add(time.Minute)})
					return b, nil, nil
				}
				return okOutput("test")
			}}
			c := Client{Conn: f, Version: "test", binary: root + "/bin/olym-test", checksum: "digest", PollInterval: time.Nanosecond, Reconnect: func() (Connection, error) { return fresh, nil }}
			got, err := c.Activate(context.Background(), g.Manifest.ID)
			want := code
			if code == 7 {
				want = 3 // a full disk is an ordinary rollback to scripts
			}
			if got != want || (err == nil) != (code == 0) || errors.Is(err, activate.ErrDiskFull) != (code == 7) {
				t.Fatalf("%d %v", got, err)
			}
			if freshCalls != 1 || !fresh.closed {
				t.Fatal("did not confirm on fresh connection")
			}
		})
	}
}
func TestActivateRechecksBinary(t *testing.T) {
	f := &fakeConn{run: func([]string, io.Reader) ([]byte, []byte, error) { return okOutput("wrong") }}
	c := Client{Conn: f, Version: "test", binary: root + "/bin/olym-test", checksum: fmt.Sprintf("%x", sha256.Sum256(nil)), Reconnect: func() (Connection, error) { t.Fatal("unexpected reconnect"); return nil, nil }}
	code, err := c.Activate(context.Background(), testGeneration(t).Manifest.ID)
	if code != 1 || err == nil || len(f.calls) != 1 {
		t.Fatal("ran mismatched activator")
	}
}

func TestActivateVanishedUnitReturnsPromptly(t *testing.T) {
	for _, state := range []string{"LoadState=not-found\nActiveState=inactive\nSubState=dead", "LoadState=loaded\nActiveState=inactive\nSubState=dead"} {
		t.Run(strings.ReplaceAll(strings.Split(state, "\n")[0], "=", "-"), func(t *testing.T) {
			f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
				switch a[0] {
				case "sha256sum":
					return okOutput("digest  binary")
				case "systemctl":
					return okOutput(state + "\nExecMainCode=0")
				default:
					return okOutput("test")
				}
			}}
			c := Client{Conn: f, Version: "test", binary: root + "/bin/olym-test", checksum: "digest", PollInterval: time.Hour, Reconnect: func() (Connection, error) { t.Fatal("unexpected reconnect"); return nil, nil }}
			started := time.Now()
			code, err := c.Activate(context.Background(), testGeneration(t).Manifest.ID)
			if code != 1 || err == nil || !strings.Contains(err.Error(), "unit vanished") {
				t.Fatalf("got (%d, %v), want vanished-unit error", code, err)
			}
			if time.Since(started) >= time.Second {
				t.Fatal("vanished unit did not return promptly")
			}
		})
	}
}

func TestActivateRetriesTransientConfirmFailures(t *testing.T) {
	for _, failAt := range []string{"reconnect", "confirm"} {
		t.Run(failAt, func(t *testing.T) {
			g := testGeneration(t)
			polls, reconnects, confirms := 0, 0, 0
			confirmed := false
			request := ""
			fresh := &fakeConn{run: func([]string, io.Reader) ([]byte, []byte, error) {
				confirms++
				if failAt == "confirm" && confirms == 1 {
					return nil, nil, errors.New("temporary reset")
				}
				confirmed = true
				return okOutput("test")
			}}
			f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
				switch a[0] {
				case "sha256sum":
					return okOutput("digest  binary")
				case "systemd-run":
					for i, v := range a {
						if v == "-request" {
							request = a[i+1]
						}
					}
				case "systemctl":
					polls++
					if confirmed {
						return okOutput("ActiveState=inactive\nSubState=exited\nExecMainStatus=0\nExecMainCode=1")
					}
					return okOutput("LoadState=loaded\nActiveState=active\nSubState=running\nExecMainStatus=0\nExecMainCode=0")
				case "cat":
					if polls == 0 {
						return nil, nil, errors.New("no state")
					}
					state := activate.State{Request: request, Version: 1, ID: g.Manifest.ID, Status: activate.StatusAwaiting, Nonce: "nonce", Deadline: time.Now().Add(time.Minute)}
					b, _ := json.Marshal(state)
					return b, nil, nil
				}
				return okOutput("test")
			}}
			c := Client{Conn: f, Version: "test", binary: root + "/bin/olym-test", checksum: "digest", PollInterval: time.Millisecond, Reconnect: func() (Connection, error) {
				reconnects++
				if failAt == "reconnect" && reconnects == 1 {
					return nil, errors.New("temporary reset")
				}
				return fresh, nil
			}}
			code, err := c.Activate(context.Background(), g.Manifest.ID)
			if code != 0 || err != nil || reconnects < 2 || confirms < 1 || !fresh.closed || polls < 2 {
				t.Fatalf("got (%d, %v), reconnects=%d confirms=%d polls=%d closed=%t", code, err, reconnects, confirms, polls, fresh.closed)
			}
		})
	}
}

func TestUploadActivatorVersionAndPublication(t *testing.T) {
	data := dummyELF64x86()
	binary := filepath.Join(t.TempDir(), "olym")
	if err := os.WriteFile(binary, data, 0o755); err != nil {
		t.Fatal(err)
	}
	// A non-development version needs its release checksum (rule A12).
	sums := map[string]string{"x86_64": fmt.Sprintf("%x", sha256.Sum256(data))}
	for _, version := range []string{"test", "wrong"} {
		t.Run(version, func(t *testing.T) {
			var uploaded []byte
			f := &fakeConn{run: func(a []string, in io.Reader) ([]byte, []byte, error) {
				switch a[0] {
				case "uname":
					return okOutput("x86_64")
				case "install":
					uploaded, _ = io.ReadAll(in)
				case "sha256sum":
					return okOutput(fmt.Sprintf("%x  binary", sha256.Sum256(uploaded)))
				}
				if strings.HasPrefix(a[0], root) {
					return okOutput(version)
				}
				return okOutput("")
			}}
			c := Client{Conn: f, Version: "test", ReleaseChecksums: sums}
			err := c.UploadActivator(context.Background(), binary)
			if (err == nil) != (version == "test") {
				t.Fatal(err)
			}
			published := false
			for _, a := range f.calls {
				if a[0] == "ln" {
					published = true
				}
			}
			if published != (version == "test") {
				t.Fatal("incorrect publication")
			}
		})
	}
}

func TestSendSecretsRejectsUndeclared(t *testing.T) {
	c := Client{}
	m := generation.Manifest{Tools: map[string]generation.Tool{"tool": {}}}
	for _, tools := range []map[string]ToolSecrets{{"unknown": {}}, {"tool": {Secrets: map[string]string{"unknown": "value"}}}} {
		if c.SendSecrets(context.Background(), m, tools) == nil {
			t.Fatal("accepted undeclared secret")
		}
	}
}

func TestToolEntryReuseAndVerification(t *testing.T) {
	f, dir := filesystemConn(t, false)
	c := Client{Conn: f, Version: "test"}
	g := testGeneration(t)
	data := []byte("config")
	hash := generation.Hash([]byte("tool"))
	g.Manifest.Tools["demo"] = generation.Tool{Hash: hash, Files: map[string]string{"/config": generation.Hash(data)}}
	g.Files["store/"+hash+"/files/config"] = data
	if err := g.Finish(); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadGeneration(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		mode os.FileMode
	}{
		{"store/" + hash, 0755},
		{"store/" + hash + "/files", 0755},
		{"store/" + hash + "/files/config", 0644},
		{"store/gen-" + g.Manifest.ID + "/manifest.json", 0600},
	} {
		info, err := os.Stat(filepath.Join(dir, tc.path))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != tc.mode {
			t.Errorf("%s mode = %04o, want %04o", tc.path, got, tc.mode)
		}
	}
	g.Manifest.Inputs["recipes"] = "different"
	if err := g.Finish(); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadGeneration(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, a := range f.calls {
		if a[0] == "tar" {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("want one tool and two generations uploaded, got %d", count)
	}
	if err := os.WriteFile(filepath.Join(dir, "store", hash, "files/config"), []byte("drift"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadGeneration(context.Background(), g); err == nil {
		t.Fatal("reused corrupt tool entry")
	}
}

func TestPrepareAfterUseServerKeepsSudo(t *testing.T) {
	f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
		sudo := a[0] == "sudo"
		if sudo {
			a = a[2:]
		}
		switch a[0] {
		case "id":
			if sudo {
				return okOutput("0")
			}
			return okOutput("1000")
		case "cat":
			return okOutput("ID=ubuntu\nVERSION_ID=24.04")
		}
		if !sudo {
			return nil, nil, errors.New("requires sudo")
		}
		return okOutput("")
	}}
	c := Client{Conn: f}
	if err := c.UseServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.PrepareServer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !c.sudo {
		t.Fatal("lost sudo after repeated privilege detection")
	}
}

type commandExit int

func (e commandExit) ExitStatus() int { return int(e) }
func (e commandExit) Error() string   { return "sensitive server diagnostic" }
func TestRemoteExitStatusWithoutDiagnostics(t *testing.T) {
	for _, code := range []int{1, 3, 4, 5} {
		f := &fakeConn{run: func([]string, io.Reader) ([]byte, []byte, error) { return nil, nil, commandExit(code) }}
		c := Client{Conn: f}
		_, err := c.GC(context.Background(), 2)
		if ExitCode(err) != code || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("%d: %v", code, err)
		}
	}
}

func TestSudoCommandError(t *testing.T) {
	for _, args := range [][]string{{"tar"}, {"install"}, {"apt-get"}, {"env", "DEBIAN_FRONTEND=noninteractive", "apt-get"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			c := Client{sudo: true, Conn: &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
				if a[0] != "sudo" {
					t.Fatal(a)
				}
				return nil, nil, errors.New("private output")
			}}}
			_, err := c.run(t.Context(), args, nil)
			got, ok := errors.AsType[*CommandError](err)
			if !ok || got.Operation != args[len(args)-1] || strings.Contains(err.Error(), "private") {
				t.Fatalf("got %v, want failed %q", err, args[len(args)-1])
			}
		})
	}
}

func TestPrepareStoppedDocker(t *testing.T) {
	for _, state := range []string{"started", "still stopped", "enable failed"} {
		t.Run(state, func(t *testing.T) {
			enabled, dirs := false, false
			f := &fakeConn{run: func(a []string, _ io.Reader) ([]byte, []byte, error) {
				switch strings.Join(a, " ") {
				case "cat /etc/os-release":
					return okOutput("ID=debian\nVERSION_ID=12")
				case "id -u":
					return okOutput("0")
				case "docker info":
					if !enabled || state == "still stopped" {
						return nil, nil, errors.New("stopped")
					}
				case "docker compose version":
				case "systemctl enable --now docker":
					enabled = true
					if state == "enable failed" {
						return nil, nil, errors.New("failed")
					}
				default:
					if a[0] != "install" || a[1] != "-d" || a[len(a)-1] != root+"/bin" {
						t.Fatalf("unexpected command %q", a)
					}
					dirs = true
				}
				return okOutput("")
			}}
			err := (&Client{Conn: f}).PrepareServer(t.Context())
			if !enabled || (err == nil) != (state == "started") || dirs != (state == "started") {
				t.Fatalf("enabled=%v dirs=%v err=%v", enabled, dirs, err)
			}
		})
	}
}

func TestDestroyReturnsKeptVolumes(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		data, fail   bool
		want         []string
	}{
		{name: "volumes", output: "[\"olympus_one_data\"]\n", want: []string{"olympus_one_data"}},
		{name: "none", output: "[]\n", want: []string{}},
		{name: "unknown", output: "null\n"},
		{name: "data deleted", data: true},
		{name: "failure", output: "[\"olympus_one_data\"]", fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeConn{run: func([]string, io.Reader) ([]byte, []byte, error) {
				if tc.fail {
					return []byte(tc.output), nil, errors.New("sensitive")
				}
				return okOutput(tc.output)
			}}
			c := Client{Conn: f, binary: root + "/bin/olym-test"}
			got, err := c.Destroy(t.Context(), tc.data)
			if (err != nil) != tc.fail || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, error %v; want %#v, failure %t", got, err, tc.want, tc.fail)
			}
			if sent := slices.Contains(f.calls[0], "--delete-data"); sent != tc.data {
				t.Errorf("--delete-data sent = %t, want %t", sent, tc.data)
			}
		})
	}
}

func TestCheckRollback(t *testing.T) {
	missing := &activate.MissingStoreError{Generation: "sha256-old", Entries: []string{"store/sha256-one (one)"}}
	encoded, err := json.Marshal(missing)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, output string
		fail         bool
		want         error
	}{
		{name: "missing entries", output: string(encoded), want: missing},
		{name: "unsafe OpenCode", output: "\"unsafe_opencode\"\n", want: activate.ErrUnsafeOpenCode},
		{name: "nothing missing"},
		{name: "unusable output", output: "not json"},
		{name: "command fails", output: string(encoded), fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeConn{run: func([]string, io.Reader) ([]byte, []byte, error) {
				if tc.fail {
					return []byte(tc.output), nil, errors.New("sensitive")
				}
				return okOutput(tc.output)
			}}
			c := Client{Conn: f, binary: root + "/bin/olym-test"}
			if got := c.CheckRollback(t.Context()); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestActivateStaleBaseline(t *testing.T) {
	id := testGeneration(t).Manifest.ID
	baseline := generation.Hash([]byte("{}"))
	conn := &fakeConn{run: func(args []string, _ io.Reader) ([]byte, []byte, error) {
		switch args[0] {
		case "sha256sum":
			return okOutput("digest  binary")
		case "systemd-run":
			if !slices.Equal(args[len(args)-3:], []string{"-expected-baseline", baseline, id}) {
				t.Fatal("activation did not pass the expected baseline digest")
			}
		case "systemctl":
			return okOutput("ActiveState=failed\nExecMainStatus=9\nExecMainCode=1")
		}
		return okOutput("test")
	}}
	c := Client{Conn: conn, Version: "test", binary: root + "/bin/olym-test", checksum: "digest",
		Reconnect: func() (Connection, error) { return conn, nil }, ExpectedBaseline: baseline}
	if code, err := c.Activate(t.Context(), id); code != 1 || !errors.Is(err, activate.ErrBaselineChanged) {
		t.Fatalf("got %d, %v, want 1 and stale plan error", code, err)
	}
}
