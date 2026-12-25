//go:build lab

package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/lock"
	"github.com/Haze-dev1/Olympus/internal/remote"
)

// The caller starts/resets the canonical VM. This test never manages a VM or
// falls back to the developer's SSH credentials or cache.
func TestLabDeploy(t *testing.T) {
	if os.Getenv("OLYMPUS_LAB") != "1" {
		t.Skip("set OLYMPUS_LAB=1 and pass lab.sh env settings")
	}
	arch := os.Getenv("OLYMPUS_LAB_ARCH")
	timeout := 10 * time.Minute
	switch arch {
	case "", "amd64":
		arch = "amd64"
	case "arm64":
		timeout = 110 * time.Minute
	default:
		t.Fatalf("unsupported OLYMPUS_LAB_ARCH %q", arch)
	}
	for _, name := range []string{"OLYMPUS_LAB_HOST", "OLYMPUS_LAB_PORT", "OLYMPUS_LAB_USER", "OLYMPUS_LAB_SSH_KEY", "OLYMPUS_LAB_KNOWN_HOSTS", "XDG_CACHE_HOME"} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s is required", name)
		}
	}
	cfg := remote.Config{HostKeyAlgorithms: []string{"ssh-ed25519"}, Host: net.JoinHostPort(os.Getenv("OLYMPUS_LAB_HOST"), os.Getenv("OLYMPUS_LAB_PORT")), User: os.Getenv("OLYMPUS_LAB_USER"), KeyFile: os.Getenv("OLYMPUS_LAB_SSH_KEY"), KnownHosts: os.Getenv("OLYMPUS_LAB_KNOWN_HOSTS"), Timeout: 10 * time.Second}
	c, err := Dial(cfg, eval.Version)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Conn.Close()
	// The lab builds a development activator with no embedded release checksum.
	c.UnsafeDevActivator = true
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	if _, _, err = c.Conn.Run(ctx, remote.Sudo([]string{"docker", "info"}), nil); err == nil {
		t.Fatal("reset the lab VM first; Docker already exists")
	}
	if err = c.PrepareServer(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("reset VM: Docker and Compose installed through sudo")
	binary := filepath.Join(t.TempDir(), "olym")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/olym")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	if output, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, output)
	}
	if err = c.UploadActivator(ctx, binary); err != nil {
		t.Fatal(err)
	}
	image, _, err := (lock.Resolver{}).Resolve(ctx, "busybox:1.37.0")
	if err != nil {
		t.Fatal(err)
	}
	makeGeneration := func(marker string) *generation.Generation {
		g := &generation.Generation{Manifest: generation.Manifest{Version: 1, Olym: eval.Version, Inputs: map[string]string{"lab": marker}, Tools: map[string]generation.Tool{"tiny": {Hash: generation.Hash([]byte("tiny")), Image: image, Files: map[string]string{}}}}, Files: map[string][]byte{"compose.yaml": []byte("services:\n  tiny:\n    image: " + image + "\n    command: [sleep, '3600']\n")}}
		// A legacy OpenCode config in the store, never executed by the fixture.
		if marker == "first" {
			const path = "/root/.config/opencode/opencode.json"
			body := []byte(`{"auth":"{env:LAB_CREDENTIAL}"}`)
			tool := g.Manifest.Tools["tiny"]
			tool.Hash = generation.Hash(body)
			tool.Files[path] = generation.Hash(body)
			tool.Secrets = []string{"model"}
			g.Manifest.Tools["tiny"] = tool
			g.Files["store/"+tool.Hash+"/files"+path] = body
		}
		if e := g.Finish(); e != nil {
			t.Fatal(e)
		}
		return g
	}
	first := makeGeneration("first")
	if err = c.UploadGeneration(ctx, first); err != nil {
		t.Fatal(err)
	}
	send := func(value string) {
		t.Helper()
		if err := c.SendSecrets(ctx, first.Manifest, map[string]ToolSecrets{"tiny": {Secrets: map[string]string{"model": value}}}); err != nil {
			t.Fatal(err)
		}
	}
	send("OLYM_SENTINEL_initial")
	if code, e := c.Activate(ctx, first.Manifest.ID); e != nil || code != 0 {
		t.Fatalf("first activation: %d %v", code, e)
	}
	current, e := c.run(ctx, []string{"readlink", "-f", root + "/current"}, nil)
	if e != nil || strings.TrimSpace(string(current)) != root+"/store/gen-"+first.Manifest.ID {
		t.Fatalf("current: %s %v", current, e)
	}
	t.Log("generation uploaded, activated and confirmed; current verified")
	second := makeGeneration("second")
	if err = c.UploadGeneration(ctx, second); err != nil {
		t.Fatal(err)
	}
	reconnect := c.Reconnect
	c.Reconnect = func() (Connection, error) { return nil, errors.New("simulated client disconnect") }
	if code, e := c.Activate(ctx, second.Manifest.ID); code != 3 || e == nil {
		t.Fatalf("unconfirmed activation: %d %v", code, e)
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		b, e := c.run(ctx, []string{"cat", root + "/state.json"}, nil)
		var state activate.State
		if e == nil && json.Unmarshal(b, &state) == nil && state.ID == second.Manifest.ID && state.Status == activate.StatusRolledBack {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not roll back: %s %v", b, e)
		}
		time.Sleep(time.Second)
	}
	current, e = c.run(ctx, []string{"readlink", "-f", root + "/current"}, nil)
	if e != nil || strings.TrimSpace(string(current)) != root+"/store/gen-"+first.Manifest.ID {
		t.Fatal("rollback did not preserve current")
	}
	t.Log("second activation was never confirmed; server rolled back autonomously")
	c.Reconnect = reconnect

	_, baseline, err := c.SecretState(ctx, []string{"tiny"}, true)
	if err != nil {
		t.Fatal(err)
	}
	c.ExpectedCurrent = &first.Manifest.ID
	c.ExpectedBaseline, err = activate.BaselineDigest(baseline)
	if err != nil {
		t.Fatal(err)
	}
	send("OLYM_SENTINEL_rotated")
	if code, err := c.Activate(ctx, first.Manifest.ID); err != nil || code != 0 {
		t.Fatalf("matching saved baseline: %d %v", code, err)
	}
	send("OLYM_SENTINEL_stale")
	if code, err := c.Activate(ctx, first.Manifest.ID); code != 1 || !errors.Is(err, activate.ErrBaselineChanged) {
		t.Fatalf("stale saved baseline: %d %v", code, err)
	}
	c.ExpectedBaseline = ""
	if err := c.SendSecrets(ctx, second.Manifest, map[string]ToolSecrets{}); err != nil {
		t.Fatal(err)
	}
	if code, err := c.Activate(ctx, second.Manifest.ID); err != nil || code != 0 {
		t.Fatalf("confirmed second manifest: %d %v", code, err)
	}
	if code, err := c.Rollback(ctx); code != 1 || err == nil || !errors.Is(c.CheckRollback(ctx), activate.ErrUnsafeOpenCode) {
		t.Fatalf("expected pre-guard OpenCode rollback refusal, got %d %v", code, err)
	}

	// Reproduce a failed transaction after destroy retained all three links.
	if _, err := c.Destroy(ctx, false); err != nil {
		t.Fatal(err)
	}
	journal, err := json.Marshal(activate.State{Version: 1, ID: second.Manifest.ID, Journal: true,
		Status: activate.StatusRollbackFailed, PendingGeneration: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.run(ctx, []string{"install", "-m", "0600", "/dev/stdin", root + "/state.json"}, bytes.NewReader(journal)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.run(ctx, []string{"ln", "-s", "../store/gen-" + second.Manifest.ID, root + "/generations/4"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GC(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if links, err := c.run(ctx, []string{"ls", "-1", root + "/generations"}, nil); err != nil || string(links) != "1\n2\n3\n" {
		t.Fatalf("recovered links = %q, %v, want only 1 through 3", links, err)
	}
}
