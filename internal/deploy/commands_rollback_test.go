package deploy

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/activate"
)

func TestRollbackTarget(t *testing.T) {
	for _, tc := range []struct {
		name, link, list string
		fail             string
		sudo             bool
		current, target  int
	}{
		{name: "newest below current", link: "generations/10\n", list: "1\n10\n11\n2\n9\n", current: 10, target: 9},
		{name: "gap after gc", link: "generations/7\n", list: "3\n7\n", current: 7, target: 3},
		{name: "no previous", link: "generations/1\n", list: "1\n2\n"},
		{name: "malformed link", link: "elsewhere\n", list: "1\n"},
		{name: "list failed", link: "generations/7", fail: "ls"},
		{name: "sudo", link: "generations/7", list: "6\n7", sudo: true, current: 7, target: 6},
		{name: "dangling target", link: "generations/7", list: "3\n6\n7", fail: "test"},
		{name: "nothing deployed", fail: "readlink"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{sudo: tc.sudo, Conn: &fakeConn{run: func(args []string, _ io.Reader) ([]byte, []byte, error) {
				if tc.sudo {
					if !slices.Equal(args[:2], []string{"sudo", "-n"}) {
						t.Fatalf("got %q, want sudo -n", args)
					}
					args = args[2:]
				}
				if args[0] == tc.fail {
					return nil, nil, errors.New("exit 1")
				}
				if args[0] == "readlink" {
					return okOutput(tc.link)
				}
				return okOutput(tc.list)
			}}}
			current, target := c.RollbackTarget(t.Context())
			if current != tc.current || target != tc.target {
				t.Errorf("got %d to %d, want %d to %d", current, target, tc.current, tc.target)
			}
		})
	}
}

func TestRollbackApproval(t *testing.T) {
	pair := activate.RollbackPair{Current: 10, Target: 9}
	for _, tc := range []struct {
		name     string
		approved activate.RollbackPair
		status   string
		wantCode int
	}{
		{"approved", pair, "0", 0},
		{"changed", pair, "8", 1},
		{"unattended or unknown", activate.RollbackPair{}, "0", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var launch []string
			conn := &fakeConn{run: func(args []string, _ io.Reader) ([]byte, []byte, error) {
				switch args[0] {
				case "sha256sum":
					return okOutput("digest  binary")
				case "systemd-run":
					launch = args
				case "systemctl":
					return okOutput("ActiveState=inactive\nExecMainCode=1\nExecMainStatus=" + tc.status)
				}
				return okOutput("test")
			}}
			c := Client{Conn: conn, Version: "test", binary: root + "/bin/olym-test", checksum: "digest",
				Reconnect: func() (Connection, error) { return conn, nil }, ExpectedRollback: tc.approved}
			code, err := c.Rollback(t.Context())
			if code != tc.wantCode || (err != nil) != (tc.wantCode != 0) {
				t.Fatalf("got %d, %v, want exit %d", code, err, tc.wantCode)
			}
			if tc.wantCode != 0 && (!errors.Is(err, activate.ErrRollbackChanged) || !strings.Contains(err.Error(), "olym rollback")) {
				t.Errorf("got %v, want actionable drift error", err)
			}
			if !strings.Contains(strings.Join(launch, " "), "rollback --server") {
				t.Fatalf("got %q, want rollback --server", launch)
			}
			if tc.approved.Current == 0 {
				if slices.Contains(launch, "-expected-current-gen") || slices.Contains(launch, "-expected-target-gen") {
					t.Errorf("got %q, want no approval flags", launch)
				}
			} else if want := []string{"-expected-current-gen", "10", "-expected-target-gen", "9"}; !slices.Equal(launch[len(launch)-4:], want) {
				t.Errorf("got %q, want suffix %q", launch, want)
			}
		})
	}
}
