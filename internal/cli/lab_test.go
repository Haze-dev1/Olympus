//go:build lab

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/lock"
	"github.com/Haze-dev1/Olympus/internal/remote"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

// labNginxImage pins the multi-architecture nginx index used by both lab recipes.
const labNginxImage = "nginx@sha256:65645c7bb6a0661892a8b03b89d0743208a18dd2f3f17a54ef4b76fb8e2f2a10"

// labOriginalCredential is a synthetic value that exercises shell quoting.
const labOriginalCredential = "OLYM_SENTINEL_one_$literal\\end'quote\""

func labArgs(command, file, recipes string) []string {
	args := []string{command, "-f", file}
	switch command {
	case "check", "build", "plan", "apply":
		args = append(args, "-recipes", recipes)
	}
	switch command {
	case "plan", "apply", "status", "rollback", "gc", "destroy":
		args = append(args, "-known-hosts", os.Getenv("OLYMPUS_LAB_KNOWN_HOSTS"), "-unsafe-dev-activator")
	}
	return args
}

// Reset the canonical VM before running. All credentials/cache are explicit lab
// settings; no developer SSH files or real secrets are read.
func TestLabM1(t *testing.T) {
	runLabM1(t, nil)
}

func TestLabSecretRotationInit(t *testing.T) {
	runLabM1(t, func(t *testing.T, recipes string, writeEnv func(string), apply func(int), remote func(...string) []byte) {
		recipe := filepath.Join(recipes, "lab-one", "recipe.yaml")
		original, err := os.ReadFile(recipe)
		if err != nil {
			t.Fatal(err)
		}
		write := func(path string, data []byte) {
			t.Helper()
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		config := "/etc/nginx/conf.d/default.conf"
		execTool := func(args ...string) string {
			return string(remote(append([]string{"docker", "compose", "-p", "olympus", "-f", "/var/lib/olympus/current/compose.yaml", "exec", "-T", "one"}, args...)...))
		}
		current := func() string {
			return string(remote("readlink", "-f", "/var/lib/olympus/current"))
		}
		before := current()
		originalConfig := execTool("cat", config)
		changed := "server { listen 80; location / { return 200 'rotated config'; } }\n"
		write(filepath.Join(recipes, "lab-one", "default.conf.tmpl"), []byte(changed))
		writeEnv("OLYM_SENTINEL_rotated_init")
		// Distinguish a failed readiness check from a failure to start the tool.
		failing := bytes.ReplaceAll(original, []byte("command: [nginx, -t]"), []byte("command: [sh, -c, 'nginx -t && exit 1']"))
		failing = bytes.ReplaceAll(failing, []byte("timeout: 10s"), []byte("timeout: 2s"))
		write(recipe, failing)
		apply(3)
		if current() != before {
			t.Fatal("failed activation changed current")
		}
		if got := execTool("cat", config); got != originalConfig {
			t.Errorf("rolled-back config = %q, want %q", got, originalConfig)
		}
		if got := execTool("wget", "-qO-", "http://127.0.0.1/"); got != "first" {
			t.Errorf("rolled-back nginx serves %q, want first", got)
		}
		if got := execTool("printenv", "LAB_CREDENTIAL"); got != labOriginalCredential+"\n" {
			t.Error("rolled-back nginx did not receive the original credential")
		}
		write(recipe, original)
		apply(0)
		if got := execTool("cat", config); got != changed {
			t.Errorf("forward config = %q, want %q", got, changed)
		}
		if got := execTool("wget", "-qO-", "http://127.0.0.1/"); got != "rotated config" {
			t.Errorf("forward nginx serves %q, want rotated config", got)
		}
		if got := execTool("printenv", "LAB_CREDENTIAL"); got != "OLYM_SENTINEL_rotated_init\n" {
			t.Error("forward nginx did not receive the rotated credential")
		}
	})
}

func runLabM1(t *testing.T, afterFirstApply func(*testing.T, string, func(string), func(int), func(...string) []byte)) {
	t.Helper()
	if os.Getenv("OLYMPUS_LAB") != "1" {
		t.Skip("set OLYMPUS_LAB=1 with lab.sh env on a reset VM")
	}
	for _, key := range []string{"OLYMPUS_LAB_HOST", "OLYMPUS_LAB_PORT", "OLYMPUS_LAB_USER", "OLYMPUS_LAB_SSH_KEY", "OLYMPUS_LAB_KNOWN_HOSTS", "XDG_CACHE_HOME"} {
		if os.Getenv(key) == "" {
			t.Fatalf("%s required", key)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "olym")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/olym")
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	recipes := filepath.Join(dir, "recipes")
	for _, name := range []string{"lab-one", "lab-two"} {
		if err := os.MkdirAll(filepath.Join(recipes, name), 0700); err != nil {
			t.Fatal(err)
		}
		files := []string{"recipe.yaml", "default.conf.tmpl"}
		if name == "lab-one" {
			files = append(files, "settings.yaml.tmpl")
		}
		for _, file := range files {
			b, err := os.ReadFile(filepath.Join("testdata", name, file))
			if err != nil {
				t.Fatal(err)
			}
			if afterFirstApply != nil && name == "lab-one" && file == "recipe.yaml" {
				b = append(b, []byte("\nwritable: [/etc/nginx/conf.d/default.conf]\n")...)
			}
			if err = os.WriteFile(filepath.Join(recipes, name, file), b, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	file := filepath.Join(dir, "stack.yaml")
	body := fmt.Sprintf("server:\n  host: %s\n  port: %s\n  user: %s\n  ssh_key: %s\n  confirm_timeout: 5s\n  keep: 2\napps:\n  one:\n    recipe: lab-one\n    secrets: {credential: '${LAB_ONE}'}\n  two:\n    recipe: lab-two\n    secrets: {credential: '${LAB_TWO}'}\n", os.Getenv("OLYMPUS_LAB_HOST"), os.Getenv("OLYMPUS_LAB_PORT"), os.Getenv("OLYMPUS_LAB_USER"), os.Getenv("OLYMPUS_LAB_SSH_KEY"))
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	writeEnv := func(first string) {
		t.Helper()
		b := fmt.Sprintf("LAB_ONE=%q\nLAB_TWO=OLYM_SENTINEL_two\n", first)
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeEnv(labOriginalCredential)
	s, d := stack.Load(file)
	if len(d.Errors) > 0 {
		t.Fatal(d.Errors)
	}
	cfg, err := connectionConfig(s, os.Getenv("OLYMPUS_LAB_KNOWN_HOSTS"), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := remote.Dial(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	runRemote := func(args ...string) []byte {
		t.Helper()
		b, _, e := c.Run(ctx, remote.Sudo(args), nil)
		if e != nil {
			t.Fatalf("remote %s failed: %v", args[0], e)
		}
		return b
	}
	if _, _, e := c.Run(ctx, remote.Sudo([]string{"docker", "info"}), nil); e == nil {
		t.Fatal("reset the VM first; Docker already installed")
	}
	pinned := &lock.File{Version: 1, Inputs: map[string]lock.Input{"recipes": {URL: "github:lab/recipes", Rev: strings.Repeat("a", 40), Hash: "sha256-" + strings.Repeat("a", 64)}}, Tools: map[string]lock.Tool{"one": {Image: labNginxImage}, "two": {Image: labNginxImage}}}
	if err = lock.Write(filepath.Join(dir, "stack.lock"), pinned); err != nil {
		t.Fatal(err)
	}
	argsFor := func(command string, extra ...string) []string {
		return append(labArgs(command, file, recipes), extra...)
	}
	run := func(command string, want int, extra ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, argsFor(command, extra...)...)
		cmd.Stdin = strings.NewReader("y\n")
		// Keep stderr apart so warnings cannot corrupt --json output on stdout.
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b, e := cmd.Output()
		if bytes.Contains(stderr.Bytes(), []byte("OLYM_SENTINEL_")) {
			t.Fatal("secret leaked in CLI stderr")
		}
		code := 0
		if e != nil {
			if exit, ok := e.(*exec.ExitError); ok {
				code = exit.ExitCode()
			} else {
				t.Fatal(e)
			}
		}
		if bytes.Contains(b, []byte("OLYM_SENTINEL_")) {
			t.Fatal("secret leaked in CLI output")
		}
		if code != want {
			t.Fatalf("%s: exit %d, want %d: %s%s", command, code, want, b, stderr.Bytes())
		}
		if command == "rollback" && !strings.Contains(stderr.String(), "Roll back from generation 2 to generation 1?") {
			t.Fatal("rollback prompt did not name the generations")
		}
		t.Logf("%s: exit %d", command, code)
		return string(b)
	}
	ids := func() string {
		return string(runRemote("docker", "ps", "--filter", "label=com.docker.compose.project=olympus", "--format", "{{.Names}} {{.ID}}"))
	}
	run("check", 0)
	saved := filepath.Join(dir, "plan.json")
	run("plan", 2, "--detailed-exitcode", "-out", saved)
	firstPlan, e := os.ReadFile(saved)
	if e != nil {
		t.Fatal(e)
	}
	var initial savedPlan
	if json.Unmarshal(firstPlan, &initial) != nil {
		t.Fatal("invalid saved plan")
	}
	for _, fp := range initial.Fingerprints {
		if len(fp) != 0 {
			t.Fatal("first-server plan persisted a publicly keyed hash")
		}
	}
	run("apply", 0, saved, "--yes", "-activator", binary)
	if afterFirstApply != nil {
		afterFirstApply(t, recipes, writeEnv, func(want int) {
			run("apply", want, "--yes", "-activator", binary)
		}, runRemote)
		return
	}
	checkHookMarker := func() {
		t.Helper()
		got := runRemote("docker", "compose", "-p", "olympus", "-f", "/var/lib/olympus/current/compose.yaml", "exec", "-T", "one", "cat", "/tmp/olympus-post-install")
		if string(got) != "installed\n" {
			t.Fatalf("in-container post-install marker got %q, want one entry", got)
		}
	}
	checkHookMarker()
	t.Log("post-install marker present inside the first container")
	firstIDs := ids()
	var status activate.StatusResult
	if err = json.Unmarshal([]byte(run("status", 0, "--json", "-activator", binary)), &status); err != nil || status.Interrupted != nil || len(status.Tools) != 2 {
		t.Fatalf("status: %+v, error %v; want two tools and no interruption", status, err)
	}
	for _, row := range status.Tools {
		if row.State != "running" || row.Health != "healthy" || row.Generation != 1 || !strings.Contains(row.Image, "@sha256:") {
			t.Fatalf("status: %+v", row)
		}
	}
	// Check exact delivery without returning the value to test diagnostics.
	delivered := runRemote("docker", "compose", "-p", "olympus", "-f", "/var/lib/olympus/current/compose.yaml", "exec", "-T", "one", "printenv", "LAB_CREDENTIAL")
	if string(delivered) != labOriginalCredential+"\n" {
		t.Fatal("environment delivery changed secret bytes")
	}
	if output := run("apply", 0, "--yes", "-activator", binary); !strings.Contains(output, "No changes.") {
		t.Fatal("re-apply was not a no-op")
	}
	if ids() != firstIDs {
		t.Fatal("no-op apply restarted containers")
	}
	checkHookMarker()
	t.Log("no-op re-apply left the post-install marker unchanged")
	run("apply", 1, saved, "--yes", "-activator", binary)
	config := filepath.Join(recipes, "lab-one", "default.conf.tmpl")
	if err = os.WriteFile(config, []byte("server { listen 80; location / { return 200 'changed'; } }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(recipes, "lab-one", "settings.yaml.tmpl")
	if err := os.WriteFile(settings, []byte("response: changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fallback := run("plan", 2, "--detailed-exitcode")
	if !strings.Contains(fallback, "config: /etc/nginx/conf.d/settings.yaml\n") || strings.Contains(fallback, "response changed") {
		t.Fatalf("expected file-path fallback without a verifiable activator: %s", fallback)
	}
	planText := run("plan", 2, "--detailed-exitcode", "-activator", binary)
	if !strings.Contains(planText, "/etc/nginx/conf.d/settings.yaml (response changed)") {
		t.Fatalf("missing semantic config diff: %s", planText)
	}
	t.Log("plan showed response changed in settings.yaml")
	if !strings.Contains(planText, "1 unchanged. 1 to restart") {
		t.Fatalf("unexpected config diff: %s", planText)
	}
	run("apply", 0, "--yes", "-activator", binary)
	changedIDs := ids()
	idFor := func(all, name string) string {
		for _, line := range strings.Split(all, "\n") {
			if strings.HasPrefix(line, "olympus-"+name+"-") {
				return line
			}
		}
		return ""
	}
	if idFor(firstIDs, "one") == idFor(changedIDs, "one") || idFor(firstIDs, "two") != idFor(changedIDs, "two") {
		t.Fatal("config change restarted wrong tools")
	}
	// The marker is in the replaced container's writable layer.
	checkHookSkipped := func() {
		t.Helper()
		got := runRemote("docker", "compose", "-p", "olympus", "-f", "/var/lib/olympus/current/compose.yaml", "exec", "-T", "one", "sh", "-c", "test ! -e /tmp/olympus-post-install && echo absent")
		if string(got) != "absent\n" {
			t.Fatal("post-install hook reran in the replacement container")
		}
	}
	checkHookSkipped()
	run("rollback", 0, "-activator", binary)
	checkHookSkipped()
	t.Log("post-install hook stayed complete across a container replacement and rollback")
	rollbackIDs := ids()
	if idFor(rollbackIDs, "two") != idFor(firstIDs, "two") {
		t.Fatal("rollback restarted unchanged tool")
	}
	run("apply", 0, "--yes", "-activator", binary)
	writeEnv("OLYM_SENTINEL_rotated")
	planText = run("plan", 2, "--detailed-exitcode")
	if !strings.Contains(planText, "secret changed") || !strings.Contains(planText, "1 unchanged. 1 to restart") {
		t.Fatal("secret-only diff incorrect")
	}
	beforeSecret := ids()
	run("apply", 0, "--yes", "-activator", binary)
	if after := ids(); idFor(after, "one") == idFor(beforeSecret, "one") || idFor(after, "two") != idFor(beforeSecret, "two") {
		t.Fatal("secret change recreated wrong services")
	}
	// A failing readiness check returns exit 3 and restores current.
	failedRecipe := filepath.Join(recipes, "lab-one", "recipe.yaml")
	goodRecipe, e := os.ReadFile(failedRecipe)
	if e != nil {
		t.Fatal(e)
	}
	badRecipe := bytes.ReplaceAll(goodRecipe, []byte("command: [nginx, -t]"), []byte("command: [\"false\"]"))
	badRecipe = bytes.ReplaceAll(badRecipe, []byte("timeout: 10s"), []byte("timeout: 1s"))
	if e = os.WriteFile(failedRecipe, badRecipe, 0600); e != nil {
		t.Fatal(e)
	}
	beforeFailure := string(runRemote("readlink", "-f", "/var/lib/olympus/current"))
	run("apply", 3, "--yes", "-activator", binary)
	if string(runRemote("readlink", "-f", "/var/lib/olympus/current")) != beforeFailure {
		t.Fatal("health failure changed current")
	}
	if e = os.WriteFile(failedRecipe, goodRecipe, 0600); e != nil {
		t.Fatal(e)
	}
	// Only the first managed copy has an unusable destination in the volume.
	runRemote("docker", "compose", "-p", "olympus", "-f", "/var/lib/olympus/current/compose.yaml", "exec", "-T", "one",
		"sh", "-c", "touch /etc/nginx/conf.d/blocked")
	initRecipe := bytes.Replace(goodRecipe, []byte("templates:\n"), []byte(`writable:
  - /etc/nginx/conf.d/blocked/first.yaml
  - /etc/nginx/conf.d/settings.yaml
templates:
  - src: settings.yaml.tmpl
    dst: /etc/nginx/conf.d/blocked/first.yaml
`), 1)
	if e = os.WriteFile(failedRecipe, initRecipe, 0600); e != nil {
		t.Fatal(e)
	}
	run("apply", 3, "--yes", "-activator", binary)
	if string(runRemote("readlink", "-f", "/var/lib/olympus/current")) != beforeFailure {
		t.Fatal("managed copy failure changed current")
	}
	if e = os.WriteFile(failedRecipe, goodRecipe, 0600); e != nil {
		t.Fatal(e)
	}
	t.Log("first managed-file copy failure prevented activation and restored the previous generation")
	// A newly declared failing hook must roll back, even when the service
	// configuration itself is unchanged.
	twoRecipe := filepath.Join(recipes, "lab-two", "recipe.yaml")
	twoBody, e := os.ReadFile(twoRecipe)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(twoRecipe, append(bytes.Clone(twoBody), []byte("\nhooks:\n  post_install: ['false']\n")...), 0600); e != nil {
		t.Fatal(e)
	}
	run("apply", 3, "--yes", "-activator", binary)
	if string(runRemote("readlink", "-f", "/var/lib/olympus/current")) != beforeFailure {
		t.Fatal("post-install failure changed current")
	}
	if e = os.WriteFile(twoRecipe, twoBody, 0600); e != nil {
		t.Fatal(e)
	}
	t.Log("failed post-install hook rolled back to the previous generation")
	// Give the test time to kill the real CLI before confirmation is published.
	recipePath := filepath.Join(recipes, "lab-one", "recipe.yaml")
	recipeBody, err := os.ReadFile(recipePath)
	if err != nil {
		t.Fatal(err)
	}
	recipeBody = bytes.ReplaceAll(recipeBody, []byte("command: [nginx, -t]"), []byte("command: [sh, -c, 'sleep 4; nginx -t']"))
	if err = os.WriteFile(recipePath, recipeBody, 0600); err != nil {
		t.Fatal(err)
	}
	before := string(runRemote("readlink", "-f", "/var/lib/olympus/current"))
	var oldState activate.State
	if json.Unmarshal(runRemote("cat", "/var/lib/olympus/state.json"), &oldState) != nil {
		t.Fatal("invalid prior state")
	}
	cmd := exec.CommandContext(ctx, binary, argsFor("apply", "--yes", "-activator", binary)...)
	var killedOutput bytes.Buffer
	cmd.Stdout = &killedOutput
	cmd.Stderr = &killedOutput
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(45 * time.Second)
	started := false
	for time.Now().Before(deadline) {
		b := runRemote("systemctl", "list-units", "--type=service", "--state=running", "--no-legend", "olympus-activate-*")
		if strings.Contains(string(b), "olympus-activate-") {
			started = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !started {
		cmd.Process.Kill()
		cmd.Wait()
		t.Fatal("activation never started")
	}
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	// A contender must neither consume the first run's payload nor confirm it.
	run("apply", 4, "--yes", "-activator", binary)
	deadline = time.Now().Add(30 * time.Second)
	for {
		var state activate.State
		b := runRemote("cat", "/var/lib/olympus/state.json")
		if json.Unmarshal(b, &state) == nil && state.Status == activate.StatusRolledBack && state.Request != oldState.Request {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not roll back after CLI kill: %s", b)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if string(runRemote("readlink", "-f", "/var/lib/olympus/current")) != before {
		t.Fatal("CLI kill changed current")
	}
	t.Log("killed CLI after detached start; autonomous rollback verified")

	// Repeat with a longer confirmation window and kill the detached activator too.
	if err := os.WriteFile(file, []byte(strings.Replace(body, "confirm_timeout: 5s", "confirm_timeout: 60s", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	cmd = exec.CommandContext(ctx, binary, argsFor("apply", "--yes", "-activator", binary)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	const journal = "/var/lib/olympus/state.json"
	deadline = time.Now().Add(45 * time.Second)
	var orphan activate.State
	for {
		if json.Unmarshal(runRemote("cat", journal), &orphan) == nil && orphan.Status == activate.StatusActivating && orphan.Request != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second activation did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	for {
		if json.Unmarshal(runRemote("cat", journal), &orphan) == nil && orphan.Status == activate.StatusAwaiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second activation did not await confirmation")
		}
		time.Sleep(100 * time.Millisecond)
	}
	unit := "olympus-activate-" + orphan.Request + ".service"
	runRemote("systemctl", "kill", "--kill-whom=main", "--signal=SIGKILL", unit)
	for strings.TrimSpace(string(runRemote("systemctl", "show", "--property=ExecMainStatus", "--value", unit))) != "9" {
		if time.Now().After(deadline) {
			t.Fatal("detached activator did not exit from SIGKILL")
		}
		time.Sleep(100 * time.Millisecond)
	}
	journalBefore := runRemote("cat", journal)
	statusText := run("status", 0, "-activator", binary)
	if !strings.Contains(statusText, "Activation interrupted before confirmation (awaiting-confirm)") || !strings.Contains(statusText, "will revert") {
		t.Fatalf("status did not explain the interruption: %s", statusText)
	}
	status = activate.StatusResult{}
	statusJSON := run("status", 0, "--json", "-activator", binary)
	if err := json.Unmarshal([]byte(statusJSON), &status); err != nil || status.Interrupted == nil || status.Interrupted.Phase != activate.StatusAwaiting || !strings.Contains(status.Interrupted.Message, "will revert") {
		t.Fatalf("status JSON did not explain the interruption: %s", statusJSON)
	}
	if !bytes.Equal(runRemote("cat", journal), journalBefore) || string(runRemote("readlink", "-f", "/var/lib/olympus/current")) != before {
		t.Fatal("status changed the interrupted journal or current")
	}
	// Recovery logs lines, which must stay out of the JSON result.
	var collected activate.GCResult
	if gcJSON := run("gc", 0, "--json", "-keep", "2", "-activator", binary); json.Unmarshal([]byte(gcJSON), &collected) != nil {
		t.Fatalf("gc JSON is mixed with log lines: %s", gcJSON)
	}
	if json.Unmarshal(runRemote("cat", journal), &orphan) != nil || orphan.Status != activate.StatusRolledBack || string(runRemote("readlink", "-f", "/var/lib/olympus/current")) != before {
		t.Fatal("gc did not recover the interrupted activation")
	}
	t.Log("killed detached activator: status reported interruption without writing; gc reverted it")
	grepOut, _, grepErr := c.Run(ctx, remote.Sudo([]string{"grep", "-R", "-l", "OLYM_SENTINEL_", "/var/lib/olympus/store", "/var/lib/olympus/log"}), nil)
	var grepExit interface{ ExitStatus() int }
	if !errors.As(grepErr, &grepExit) || grepExit.ExitStatus() != 1 || len(grepOut) != 0 {
		t.Fatalf("store or activation log scan returned %d stdout bytes and %v, want no output and grep exit 1", len(grepOut), grepErr)
	}

	// No sentinel in durable artifacts, logs, or container logs.
	for _, name := range []string{"one", "two"} {
		b := runRemote("docker", "compose", "-p", "olympus", "-f", "/var/lib/olympus/current/compose.yaml", "logs", "--no-color", name)
		if bytes.Contains(b, []byte("OLYM_SENTINEL_")) {
			t.Fatal("sentinel in container logs")
		}
	}
	mode := string(runRemote("stat", "-c", "%a", "/var/lib/olympus/secrets/one/credential"))
	if strings.TrimSpace(mode) != "600" {
		t.Fatal("wrong secret mode")
	}
	runRemote("docker", "run", "-d", "--name", "olympus-lab-unrelated", labNginxImage)
	runRemote("docker", "volume", "create", "olympus-lab-unrelated")
	// Simulate a container declared only by a former generation.
	orphanCompose := fmt.Sprintf("services:\n  previous-only:\n    image: %s\n", labNginxImage)
	if _, _, err := c.Run(ctx, remote.Sudo([]string{"docker", "compose", "-p", "olympus", "-f", "-", "up", "-d", "--no-build", "--pull", "never", "previous-only"}), strings.NewReader(orphanCompose)); err != nil {
		t.Fatalf("start previous-only fixture: %v", err)
	}
	if out := run("destroy", 0, "-activator", binary); !strings.Contains(out, "\n  olympus_one_data\n") || strings.Contains(out, "olympus-lab-unrelated") {
		t.Fatalf("destroy output %q, want only the kept project volumes", out)
	}
	if strings.TrimSpace(ids()) != "" {
		t.Fatal("destroy left project containers")
	}
	runRemote("docker", "volume", "inspect", "olympus_one_data")
	runRemote("test", "-d", "/var/lib/olympus")
	run("destroy", 0, "--delete-data", "-activator", binary)
	// Only the lock file remains; unlinking it could let two runs hold different locks.
	if out, _, e := c.Run(ctx, remote.Sudo([]string{"find", "/var/lib/olympus", "-mindepth", "1", "-not", "-name", "lock"}), nil); e != nil || len(out) > 0 {
		t.Fatal("delete-data kept server state")
	}
	runRemote("docker", "inspect", "olympus-lab-unrelated")
	runRemote("docker", "volume", "inspect", "olympus-lab-unrelated")
	runRemote("docker", "rm", "-f", "olympus-lab-unrelated")
	runRemote("docker", "volume", "rm", "olympus-lab-unrelated")
	t.Log("full cycle passed with pinned image " + labNginxImage)
}
