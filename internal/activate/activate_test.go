package activate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Haze-dev1/Olympus/internal/generation"
)

// fakeClock advances only when the test asks, so no test waits on real time.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []*fakeTimer
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{at: c.now.Add(d), ch: make(chan time.Time, 1)}
	c.waiters = append(c.waiters, t)
	return t.ch
}

// advance moves time forward and wakes every waiter that is now due.
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	kept := c.waiters[:0]
	for _, t := range c.waiters {
		if !t.at.After(c.now) {
			t.ch <- c.now
			continue
		}
		kept = append(kept, t)
	}
	c.waiters = kept
}

// fakeRunner records Compose calls and fails the verbs a test names. hooks run
// after a call is recorded, so a test can change the world between two calls.
type fakeRunner struct {
	mu        sync.Mutex
	log       []string
	fail      map[string]error
	hooks     map[string]func()
	execs     []string
	recreates [][]string
}

func (r *fakeRunner) record(call string) error {
	verb := strings.Fields(call)[0]
	r.mu.Lock()
	r.log = append(r.log, call)
	hook := r.hooks[verb]
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fail[verb]
}

func (r *fakeRunner) Pull(_ context.Context, file string) error  { return r.record("pull " + file) }
func (r *fakeRunner) Build(_ context.Context, file string) error { return r.record("build " + file) }
func (r *fakeRunner) Up(_ context.Context, file string) error    { return r.record("up " + file) }
func (r *fakeRunner) Down(_ context.Context, file string) error  { return r.record("down " + file) }

func (r *fakeRunner) Recreate(_ context.Context, file string, tools []string) error {
	r.mu.Lock()
	r.recreates = append(r.recreates, append([]string(nil), tools...))
	r.mu.Unlock()
	return r.record("recreate " + file)
}

// recreated lists the tool sets every Recreate call was given, oldest first.
func (r *fakeRunner) recreated() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]string(nil), r.recreates...)
}

func (r *fakeRunner) Exec(_ context.Context, file, tool string, args []string) error {
	r.mu.Lock()
	r.execs = append(r.execs, tool+" "+strings.Join(args, " "))
	r.mu.Unlock()
	return r.record("exec " + file)
}

func (r *fakeRunner) PostInstall(ctx context.Context, file, tool string, args []string) error {
	return r.Exec(ctx, file, tool, args)
}

func (r *fakeRunner) calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.log...)
}

func (r *fakeRunner) count(verb string) int {
	n := 0
	for _, call := range r.calls() {
		if strings.HasPrefix(call, verb+" ") {
			n++
		}
	}
	return n
}

// fakeChecker fails a tool while its compose file contains contains. A negative
// count fails forever; a positive one fails that many times.
type fakeChecker struct {
	mu       sync.Mutex
	contains string
	fail     map[string]int
	calls    []string
}

func (c *fakeChecker) Check(_ context.Context, file, tool string, _ Health) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, tool)
	if c.contains != "" && !strings.Contains(file, c.contains) {
		return nil
	}
	n := c.fail[tool]
	if n == 0 {
		return nil
	}
	if n > 0 {
		c.fail[tool] = n - 1
	}
	return fmt.Errorf("%s is not healthy", tool)
}

func (c *fakeChecker) count(tool string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, name := range c.calls {
		if name == tool {
			n++
		}
	}
	return n
}

// fakeHealth answers HealthSource from a test map.
type fakeHealth map[string]map[string]Health

func (h fakeHealth) Health(id string) (map[string]Health, error) { return h[id], nil }

// safeBuffer is a writer the log goroutines and the test can share.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fixture is one activator over a temporary root with offline fakes.
type fixture struct {
	*Activator
	clock   *fakeClock
	runner  *fakeRunner
	checker *fakeChecker
	health  fakeHealth
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	clock := newFakeClock()
	f := &fixture{
		clock:   clock,
		runner:  &fakeRunner{fail: map[string]error{}, hooks: map[string]func(){}},
		checker: &fakeChecker{fail: map[string]int{}},
		health:  fakeHealth{},
	}
	f.Activator = &Activator{
		Root:    t.TempDir(),
		Clock:   clock,
		Log:     io.Discard,
		Runner:  f.runner,
		Checker: f.checker,
		Health:  f.health,
	}
	return f
}

// addGeneration writes one store entry as the CLI would have uploaded it.
func (f *fixture) addGeneration(t *testing.T, seed string, tools map[string]generation.Tool, compose string) string {
	t.Helper()
	id := generation.Hash([]byte(seed))
	dir := filepath.Join(f.Root, "store", "gen-"+id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := generation.Manifest{
		Version: 1,
		ID:      id,
		Inputs:  map[string]string{"recipes": generation.Hash([]byte("recipes-" + seed))},
		Tools:   tools,
		Olym:    "0.1.0-dev",
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	return id
}

// tool is one manifest tool entry.
func tool(secrets ...string) generation.Tool {
	return generation.Tool{
		Hash:    generation.Hash([]byte("tool")),
		Image:   "busybox@sha256:" + strings.Repeat("0", 64),
		Files:   map[string]string{},
		Secrets: secrets,
	}
}

// wait returns the operation's result, advancing the clock so polling loops
// make progress.
func (f *fixture) wait(t *testing.T, result <-chan error) error {
	t.Helper()
	for i := 0; i < 20000; i++ {
		select {
		case err := <-result:
			return err
		default:
		}
		f.clock.advance(time.Second)
		time.Sleep(100 * time.Microsecond)
	}
	t.Fatal("operation did not finish")
	return nil
}

// waitAwaiting returns state.json once the activation is waiting for a
// confirmation.
func (f *fixture) waitAwaiting(t *testing.T) State {
	t.Helper()
	for i := 0; i < 20000; i++ {
		if state, err := f.readState(); err == nil && state.Status == StatusAwaiting {
			return state
		}
		f.clock.advance(100 * time.Millisecond)
		time.Sleep(100 * time.Microsecond)
	}
	t.Fatal("activation never reached awaiting-confirm")
	return State{}
}

// activate runs one activation that is confirmed as soon as it is waiting.
func (f *fixture) activate(t *testing.T, id string) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- f.Activate(context.Background(), id) }()
	state := f.waitAwaiting(t)
	if err := f.Confirm(id, state.Nonce); err != nil {
		t.Fatalf("confirm %s: %v", id, err)
	}
	if err := f.wait(t, result); err != nil {
		t.Fatalf("activate %s: %v", id, err)
	}
}

func (f *fixture) mustState(t *testing.T) State {
	t.Helper()
	state, err := f.readState()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func readlink(t *testing.T, path string) string {
	t.Helper()
	dst, err := os.Readlink(path)
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestActivateConfirmedBecomesCurrent(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.health[id] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/healthz"}}}

	f.activate(t, id)

	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current points at %q, want generations/1", got)
	}
	if got, want := readlink(t, filepath.Join(f.Root, "generations", "1")), filepath.Join("..", "store", "gen-"+id); got != want {
		t.Errorf("generations/1 points at %q, want %q", got, want)
	}
	state := f.mustState(t)
	if state.Status != StatusConfirmed || state.ID != id {
		t.Errorf("state is %+v, want confirmed %s", state, id)
	}
	if state.Nonce != "" {
		t.Error("the nonce outlived the confirmation")
	}
	if f.runner.count("pull") != 1 || f.runner.count("up") != 1 {
		t.Errorf("compose calls are %v", f.runner.calls())
	}
	if exists(filepath.Join(f.Root, "confirm")) {
		t.Error("the confirmation file outlived the activation")
	}
}

func TestActivateRollsBackIfClearConfirmFails(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	id := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.health[id] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/healthz"}}}

	var calls int
	f.removeConfirm = func() error {
		calls++
		if calls > 1 {
			return errors.New("simulated disk error removing confirm")
		}
		return nil
	}

	result := make(chan error, 1)
	go func() { result <- f.Activate(context.Background(), id) }()
	state := f.waitAwaiting(t)
	if err := f.Confirm(id, state.Nonce); err != nil {
		t.Fatalf("confirm %s: %v", id, err)
	}
	err := f.wait(t, result)
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current = %q, want generations/1", got)
	}
}

func TestRollbackRollsBackIfClearConfirmFails(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	f.activate(t, second)

	var calls int
	f.removeConfirm = func() error {
		calls++
		if calls > 1 {
			return errors.New("simulated disk error removing confirm during rollback")
		}
		return nil
	}

	result := make(chan error, 1)
	go func() { result <- f.Rollback(context.Background()) }()
	state := f.waitAwaiting(t)
	if err := f.Confirm(first, state.Nonce); err != nil {
		t.Fatal(err)
	}
	err := f.wait(t, result)
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/2" {
		t.Errorf("current = %q, want generations/2", got)
	}
}

func TestActivateDeadlineRollsBack(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")

	result := make(chan error, 1)
	go func() { result <- f.Activate(context.Background(), id) }()
	state := f.waitAwaiting(t)
	if state.Nonce == "" {
		t.Fatal("no nonce was written")
	}

	err := f.wait(t, result)
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if !strings.Contains(err.Error(), "confirmation") {
		t.Errorf("error does not mention the missing confirmation: %v", err)
	}
	if exists(filepath.Join(f.Root, "current")) {
		t.Error("the first generation became current after a timeout")
	}
	if f.runner.count("down") != 1 {
		t.Errorf("the project was not taken down: %v", f.runner.calls())
	}
	if got := f.mustState(t).Status; got != StatusRolledBack {
		t.Errorf("state is %q, want %q", got, StatusRolledBack)
	}
}

func TestActivateHealthFailureRollsBack(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.checker.contains = "gen-" + second
	f.checker.fail["observatory"] = -1
	f.health[second] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/healthz"}}}

	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), second) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if !strings.Contains(err.Error(), "observatory") {
		t.Errorf("error does not name the failed tool: %v", err)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current is %q, want generations/1", got)
	}
	if f.runner.count("up") != 3 { // first activation, the new generation, the re-activation
		t.Errorf("compose calls are %v", f.runner.calls())
	}
	if got := f.mustState(t).Status; got != StatusRolledBack {
		t.Errorf("state is %q, want %q", got, StatusRolledBack)
	}
}

func TestHealthCheckRetriesUntilItPasses(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.checker.fail["observatory"] = 2
	f.health[id] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/"}}}

	f.activate(t, id)

	if n := f.checker.count("observatory"); n != 3 {
		t.Errorf("checked %d times, want 3", n)
	}
}

func TestFirstGenerationFailureLeavesNoCurrent(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.checker.fail["observatory"] = -1
	f.health[id] = map[string]Health{"observatory": {Command: []string{"true"}}}

	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), id) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if f.runner.count("down") != 1 {
		t.Errorf("the project was not taken down: %v", f.runner.calls())
	}
	if exists(filepath.Join(f.Root, "current")) {
		t.Error("a current generation was left behind")
	}
	if exists(filepath.Join(f.Root, "generations", "1")) {
		t.Error("a generation link was left behind")
	}
	if got := f.mustState(t).Status; got != StatusRolledBack {
		t.Errorf("state is %q, want %q", got, StatusRolledBack)
	}
}

func TestSecondActivationFailsWithLockHolder(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")

	result := make(chan error, 1)
	go func() { result <- f.Activate(context.Background(), first) }()
	state := f.waitAwaiting(t)

	err := f.Activate(context.Background(), second)
	var locked *LockedError
	if !errors.As(err, &locked) {
		t.Fatalf("want a LockedError, got %v", err)
	}
	if locked.Info.PID != os.Getpid() {
		t.Errorf("holder pid is %d, want %d", locked.Info.PID, os.Getpid())
	}
	if !strings.Contains(locked.Info.Command, first) {
		t.Errorf("holder command is %q, want the running activation", locked.Info.Command)
	}
	if !strings.Contains(err.Error(), "held by") || !strings.Contains(err.Error(), first) {
		t.Errorf("error does not name the holder: %v", err)
	}

	if err := f.Confirm(first, state.Nonce); err != nil {
		t.Fatal(err)
	}
	if err := f.wait(t, result); err != nil {
		t.Fatal(err)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current is %q", got)
	}
}

func TestConfirmRejectsStaleOrWrongNonce(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")

	if err := f.Confirm(id, "nothing-is-waiting"); err == nil || !strings.Contains(err.Error(), "already rolled back") {
		t.Errorf("confirm with no activation: %v", err)
	}

	result := make(chan error, 1)
	go func() { result <- f.Activate(context.Background(), id) }()
	state := f.waitAwaiting(t)

	if err := f.Confirm(id, "not-the-nonce"); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Errorf("confirm with a wrong nonce: %v", err)
	}
	if err := f.Confirm(generation.Hash([]byte("other")), state.Nonce); err == nil {
		t.Error("confirm for the wrong generation was accepted")
	}
	if exists(filepath.Join(f.Root, "confirm")) {
		t.Error("a rejected confirmation was written")
	}

	if err := f.Confirm(id, state.Nonce); err != nil {
		t.Fatal(err)
	}
	if err := f.wait(t, result); err != nil {
		t.Fatal(err)
	}
	if err := f.Confirm(id, state.Nonce); err == nil {
		t.Error("a spent confirmation was accepted again")
	}
}

func TestRollbackWithoutPreviousGeneration(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, id)

	err := f.Rollback(context.Background())
	if !errors.Is(err, ErrNoPrevious) {
		t.Fatalf("want ErrNoPrevious, got %v", err)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current moved to %q", got)
	}
}

func TestRollbackConfirmedSwitchesCurrent(t *testing.T) {
	f := newFixture(t)
	f.ExpectedRollback = RollbackPair{Current: 2, Target: 1}
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	f.activate(t, second)
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/2" {
		t.Fatalf("current is %q, want generations/2", got)
	}
	f.health[first] = map[string]Health{"observatory": {Command: []string{"true"}}}

	result := make(chan error, 1)
	go func() { result <- f.Rollback(context.Background()) }()
	state := f.waitAwaiting(t)
	if state.ID != first {
		t.Fatalf("rollback is waiting for %s, want %s", state.ID, first)
	}
	if err := f.Confirm(first, state.Nonce); err != nil {
		t.Fatal(err)
	}
	if err := f.wait(t, result); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current is %q, want generations/1", got)
	}
	if got := f.mustState(t).Status; got != StatusConfirmed {
		t.Errorf("state is %q", got)
	}
}

func TestGCKeepsReferencedEntries(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()},
		"services:\n  a:\n    volumes:\n      - "+f.Root+"/store/legacy/files:/opt/legacy:ro\n")
	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	third := f.addGeneration(t, "gen3", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	f.activate(t, second)
	f.activate(t, third)

	// An entry nothing references, and an upload in progress.
	for _, dir := range []string{
		filepath.Join(f.Root, "store", "orphan"),
		filepath.Join(f.Root, "store", "legacy", "files"),
		filepath.Join(f.Root, "store", ".incoming", "abc"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "data"), []byte("0123456789"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	result, err := f.GC(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"gen-" + first, "legacy", "orphan"}
	sort.Strings(want)
	if strings.Join(result.Entries, ",") != strings.Join(want, ",") {
		t.Errorf("deleted %v, want %v", result.Entries, want)
	}
	if len(result.Generations) != 1 || result.Generations[0] != 1 {
		t.Errorf("deleted generations %v, want [1]", result.Generations)
	}
	if result.Freed <= 0 {
		t.Errorf("reported %d bytes freed", result.Freed)
	}

	for _, entry := range []string{"gen-" + second, "gen-" + third, ".incoming"} {
		if !exists(filepath.Join(f.Root, "store", entry)) {
			t.Errorf("store/%s was deleted", entry)
		}
	}
	for _, entry := range []string{"gen-" + first, "legacy", "orphan"} {
		if exists(filepath.Join(f.Root, "store", entry)) {
			t.Errorf("store/%s survived", entry)
		}
	}
	if exists(filepath.Join(f.Root, "generations", "1")) {
		t.Error("generations/1 survived")
	}
	if !exists(filepath.Join(f.Root, "generations", "2")) || !exists(filepath.Join(f.Root, "generations", "3")) {
		t.Error("a kept generation link was deleted")
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/3" {
		t.Errorf("current is %q", got)
	}
}

func writePayload(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSecretsAreWrittenAndPayloadDeleted(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"value-123"},"environment":{"MODEL_KEY":"value-123","OTHER":"x"}}}}`)

	f.activate(t, id)

	if exists(f.PayloadPath()) {
		t.Error("the payload survived the activation")
	}
	secret := filepath.Join(f.Root, "secrets", "observatory", "model_key")
	data, err := os.ReadFile(secret)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "value-123" {
		t.Errorf("secret is %q", data)
	}
	env, err := os.ReadFile(filepath.Join(f.Root, "secrets", "observatory", "environment"))
	if err != nil {
		t.Fatal(err)
	}
	if string(env) != "MODEL_KEY=value-123\nOTHER=x\n" {
		t.Errorf("environment is %q", env)
	}
	for _, path := range []string{secret, filepath.Join(f.Root, "secrets", "observatory", "environment")} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("%s is mode %o, want 600", path, perm)
		}
	}
}

func TestPayloadRejectsUndeclaredSecret(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"telegram_token":"x"}}}}`)

	err := f.Activate(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "does not declare") {
		t.Fatalf("want a declared-secret error, got %v", err)
	}
	if calls := f.runner.calls(); len(calls) != 0 {
		t.Errorf("compose ran before the payload was rejected: %v", calls)
	}
	if exists(f.PayloadPath()) {
		t.Error("the rejected payload survived")
	}
	if exists(filepath.Join(f.Root, "current")) {
		t.Error("a current generation was left behind")
	}
}

func TestNoSecretValueInLogsOrState(t *testing.T) {
	f := newFixture(t)
	const value = "sentinel-5f1c2b7a"
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"`+value+`"},"environment":{"MODEL_KEY":"`+value+`"}}}}`)

	f.activate(t, id)

	secrets := filepath.Join(f.Root, "secrets") + string(filepath.Separator)
	err := filepath.WalkDir(f.Root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 || strings.HasPrefix(path, secrets) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(value)) {
			t.Errorf("%s contains the secret value", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestComposeCommandsAreScopedAndListed(t *testing.T) {
	var out safeBuffer
	c := Compose{Bin: "/bin/echo", Log: &out}
	ctx := context.Background()
	if err := c.Pull(ctx, "/srv/compose.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := c.Up(ctx, "/srv/compose.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := c.Recreate(ctx, "/srv/compose.yaml", []string{"observatory", "notes"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Down(ctx, "/srv/compose.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := c.Exec(ctx, "/srv/compose.yaml", "observatory", []string{"curl", "-fsS", "http://127.0.0.1:8080/healthz"}); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	if strings.Contains(got, "exec -T") {
		t.Fatal("exec output reached the lifecycle log")
	}
	for _, want := range []string{
		"compose -p olympus -f /srv/compose.yaml pull",
		"compose -p olympus -f /srv/compose.yaml up -d --no-build --pull never --remove-orphans",
		"compose -p olympus -f /srv/compose.yaml up -d --no-build --pull never --force-recreate --remove-orphans observatory notes",
		"compose -p olympus -f /srv/compose.yaml down --remove-orphans",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "sh -c") {
		t.Errorf("a shell was used: %q", got)
	}
}

func TestInvalidGenerationID(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"", "gen1", "../../etc", "sha256-xyz"} {
		if err := f.Activate(context.Background(), id); err == nil || !strings.Contains(err.Error(), "invalid generation id") {
			t.Errorf("Activate(%q) = %v", id, err)
		}
	}
}

func TestManifestRejectsAnUnsafeSecretName(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("../escape")}, "services: {}\n")

	err := f.Activate(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "declares the secret name") {
		t.Fatalf("Activate = %v", err)
	}
	if exists(filepath.Join(f.Root, "current")) {
		t.Error("current appeared")
	}
}

func TestEnvironmentRejectsAnUnsafeName(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"environment":{"BAD-NAME":"x"}}}}`)

	err := f.Activate(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "tool observatory") {
		t.Fatalf("Activate = %v", err)
	}
	if got := f.runner.count("up"); got != 0 {
		t.Errorf("started the generation %d times", got)
	}
}

func TestEnvironmentRejectsANewline(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"environment":{"OK":"line1\nline2"}}}}`)

	err := f.Activate(context.Background(), id)
	if err == nil || !strings.Contains(err.Error(), "tool observatory") {
		t.Fatalf("Activate = %v", err)
	}
	if exists(filepath.Join(f.Root, "secrets", "observatory", "environment")) {
		t.Error("the environment file was written")
	}
}

func TestGCNeverDeletesWhenAKeptGenerationIsUnreadable(t *testing.T) {
	f := newFixture(t)
	var ids []string
	for _, seed := range []string{"gen1", "gen2", "gen3"} {
		id := f.addGeneration(t, seed, map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
		f.activate(t, id)
		ids = append(ids, id)
	}
	if err := os.Remove(filepath.Join(f.Root, "store", "gen-"+ids[1], "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.Root, "store", "orphan"), 0o700); err != nil {
		t.Fatal(err)
	}

	_, err := f.GC(context.Background(), 2)
	if err == nil || !strings.Contains(err.Error(), "refusing to collect") {
		t.Fatalf("GC = %v, want a refusal", err)
	}
	for _, entry := range []string{"gen-" + ids[0], "gen-" + ids[1], "gen-" + ids[2], "orphan"} {
		if !exists(filepath.Join(f.Root, "store", entry)) {
			t.Errorf("store/%s was deleted", entry)
		}
	}
}

func TestRevertReportsWhenRollbackItselfFails(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.health[first] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/"}}}
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.health[second] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/"}}}
	// Every tool is unhealthy from here on, so the re-activation fails too.
	f.checker.fail["observatory"] = -1

	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), second) }()
		return result
	}())
	var failed *RollbackFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("want a RollbackFailedError, got %v", err)
	}
	var rolled *RolledBackError
	if errors.As(err, &rolled) {
		t.Errorf("a failed rollback was reported as a clean rollback: %v", err)
	}
	if failed.Activation == nil || failed.Rollback == nil {
		t.Errorf("both causes must be kept: %v", err)
	}
	if got := f.mustState(t).Status; got != StatusRollbackFailed {
		t.Errorf("state is %q, want %q", got, StatusRollbackFailed)
	}
}

func TestPublishRemovesGenerationWhenCurrentCannotBePointed(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	if err := f.ensureRoot(); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(f.Root, ".current.tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "keep"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish(State{Version: 1, ID: id, Status: StatusAwaiting, Journal: true}); err == nil {
		t.Fatal("publish succeeded with an invalid temporary current path")
	}
	if exists(filepath.Join(f.Root, "generations", "1")) {
		t.Fatal("unconfirmed generation link survived failed publish")
	}
}

func TestFailedTeardownKeepsRollbackJournalOpen(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	if err := f.ensureRoot(); err != nil {
		t.Fatal(err)
	}
	if err := f.writeState(State{Version: 1, ID: id, Status: StatusActivating, Journal: true}); err != nil {
		t.Fatal(err)
	}
	f.runner.fail["down"] = errors.New("down failed")
	err := f.revertDown(context.Background(), target{id: id, dir: filepath.Join(f.Root, "store", "gen-"+id)}, errors.New("activation failed"))
	var failed *RollbackFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("revertDown = %v, want RollbackFailedError", err)
	}
	if got := f.mustState(t).Status; got != StatusActivating {
		t.Errorf("journal status = %q, want open activating journal", got)
	}
}

func TestFailedReactivationTakesDownAndRemovesCurrent(t *testing.T) {
	f := newFixture(t)
	prevID := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, prevID)
	candidateID := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	prev, _, ok, err := f.current()
	if err != nil || !ok {
		t.Fatalf("current = %v, %t, %v", prev, ok, err)
	}
	f.runner.fail["up"] = errors.New("up failed")
	if err := f.writeState(State{Version: 1, ID: candidateID, Status: StatusActivating, Journal: true, Base: 1}); err != nil {
		t.Fatal(err)
	}
	err = f.revertOrDown(context.Background(), target{id: candidateID, dir: filepath.Join(f.Root, "store", "gen-"+candidateID)}, errors.New("activation failed"), nil)
	var failed *RollbackFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("revertOrDown = %v, want RollbackFailedError", err)
	}
	if exists(f.currentLink()) {
		t.Fatal("current survived successful teardown")
	}
	if got := f.runner.count("down"); got != 1 {
		t.Errorf("down calls = %d, want 1", got)
	}
	if got := f.mustState(t); got.Status != StatusRollbackFailed || !got.Journal || got.Base != 1 {
		t.Fatalf("got %+v, want failed rollback with base 1", got)
	}
	if err := f.recoverInterrupted(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, err := f.generations(); err != nil || !slices.Equal(got, []int{1}) {
		t.Fatalf("generations = %v, %v, want retained generation 1", got, err)
	}
}

func TestInterruptedRecoveryPreservesHistory(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		destroy, legacy, failed bool
	}{
		{name: "after rollback"},
		{name: "retry failed rollback", failed: true},
		{name: "after destroy", destroy: true},
		{name: "legacy journal", legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tools := map[string]generation.Tool{"observatory": tool()}
			for i := range 5 {
				f.activate(t, f.addGeneration(t, fmt.Sprint(i), tools, "services: {}\n"))
			}
			if err := f.pointCurrent(3); err != nil {
				t.Fatal(err)
			}
			if tc.destroy {
				if err := f.Destroy(t.Context(), false); err != nil {
					t.Fatal(err)
				}
			}
			// A secret-only activation can even reuse a confirmed manifest ID.
			id := generation.Hash([]byte("4"))
			if err := f.begin(id); err != nil {
				t.Fatal(err)
			}
			if !tc.legacy {
				// Reconstruct the crash between creating link 6 and moving current.
				if _, err := f.publish(f.mustState(t)); err != nil {
					t.Fatal(err)
				}
				if tc.destroy {
					if err := f.removeCurrent(); err != nil {
						t.Fatal(err)
					}
				} else if err := f.pointCurrent(3); err != nil {
					t.Fatal(err)
				}
			}
			if tc.failed {
				f.finish(id, StatusRollbackFailed)
				if got := f.mustState(t); !got.Journal || got.Base != 3 || got.PendingGeneration != 6 {
					t.Fatalf("rollback failed journal = %+v, want base 3 and pending 6", got)
				}
			}
			if err := f.recoverInterrupted(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got, err := f.generations(); err != nil || !slices.Equal(got, []int{5, 4, 3, 2, 1}) {
				t.Fatalf("generations = %v, %v, want 5 through 1", got, err)
			}
			if tc.destroy {
				if exists(f.currentLink()) {
					t.Fatal("recovery restored current after destroy")
				}
			} else if got := readlink(t, f.currentLink()); got != "generations/3" {
				t.Fatalf("current = %q, want generations/3", got)
			}
		})
	}
}

func TestFailedActivationRestoresThePreviousSecrets(t *testing.T) {
	f := newFixture(t)
	tools := map[string]generation.Tool{"observatory": tool("model_key")}
	first := f.addGeneration(t, "gen1", tools, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"old"},"environment":{"MODEL_KEY":"old"}}}}`)
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", tools, "services: {}\n")
	f.checker.contains = "gen-" + second
	f.checker.fail["observatory"] = -1
	f.health[second] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/"}}}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"new"},"environment":{"MODEL_KEY":"new"}}}}`)

	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), second) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	secret, err := os.ReadFile(filepath.Join(f.Root, "secrets", "observatory", "model_key"))
	if err != nil {
		t.Fatal(err)
	}
	if string(secret) != "old" {
		t.Errorf("secret is %q after the revert, want the previous value", secret)
	}
	env, err := os.ReadFile(filepath.Join(f.Root, "secrets", "observatory", "environment"))
	if err != nil {
		t.Fatal(err)
	}
	if string(env) != "MODEL_KEY=old\n" {
		t.Errorf("environment is %q after the revert", env)
	}
	if exists(filepath.Join(f.Root, "secrets", "observatory.previous")) {
		t.Error("the copy survived the revert")
	}
}

func TestConfirmedActivationKeepsOnlyTheNewSecrets(t *testing.T) {
	f := newFixture(t)
	tools := map[string]generation.Tool{"observatory": tool("model_key")}
	first := f.addGeneration(t, "gen1", tools, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"old"}}}}`)
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", tools, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"new"}}}}`)
	f.activate(t, second)

	secret, err := os.ReadFile(filepath.Join(f.Root, "secrets", "observatory", "model_key"))
	if err != nil {
		t.Fatal(err)
	}
	if string(secret) != "new" {
		t.Errorf("secret is %q, want the new value", secret)
	}
	if exists(filepath.Join(f.Root, "secrets", "observatory.previous")) {
		t.Error("a copy outlived the confirmation")
	}
}

func TestSecretRotationRecreatesOnlyTheChangedTool(t *testing.T) {
	f := newFixture(t)
	tools := map[string]generation.Tool{"one": tool("credential"), "two": tool("credential")}
	id := f.addGeneration(t, "gen1", tools, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"one":{"secrets":{"credential":"a"},"environment":{"CREDENTIAL":"a"}},"two":{"secrets":{"credential":"b"},"environment":{"CREDENTIAL":"b"}}}}`)
	f.activate(t, id)

	before := len(f.runner.recreated())
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"one":{"secrets":{"credential":"rotated"},"environment":{"CREDENTIAL":"rotated"}},"two":{"secrets":{"credential":"b"},"environment":{"CREDENTIAL":"b"}}}}`)
	f.activate(t, id)

	calls := f.runner.recreated()
	if len(calls) != before+1 {
		t.Fatalf("recreate calls are %v, want one more for the rotated tool: %v", calls, f.runner.calls())
	}
	if got := strings.Join(calls[before], ","); got != "one" {
		t.Errorf("recreated %q, want only the tool whose secret changed", got)
	}
}

func TestRevertRecreatesTheRestoredTools(t *testing.T) {
	f := newFixture(t)
	tools := map[string]generation.Tool{"observatory": tool("model_key")}
	first := f.addGeneration(t, "gen1", tools, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"old"}}}}`)
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", tools, "services: {}\n")
	f.checker.contains = "gen-" + second
	f.checker.fail["observatory"] = -1
	f.health[second] = map[string]Health{"observatory": {HTTP: &HTTPCheck{Port: 8080, Path: "/"}}}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"new"}}}}`)

	before := len(f.runner.recreated())
	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), second) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}

	calls := f.runner.recreated()
	if len(calls) != before+2 {
		t.Fatalf("recreate calls are %v, want the failed generation and the revert: %v", calls, f.runner.calls())
	}
	if got := strings.Join(calls[len(calls)-1], ","); got != "observatory" {
		t.Errorf("the revert recreated %q, want the tool whose secrets were restored", got)
	}
}

func TestRevertSkipsToolsThePreviousGenerationDoesNotDeclare(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"one": tool("credential")}, "services: {}\n")
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"one": tool("credential"), "added": tool("credential")}, "services: {}\n")
	f.checker.contains = "gen-" + second
	f.checker.fail["one"] = -1
	f.health[second] = map[string]Health{"one": {Command: []string{"true"}}}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"one":{"secrets":{"credential":"a"}},"added":{"secrets":{"credential":"b"}}}}`)

	before := len(f.runner.recreated())
	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), second) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}

	calls := f.runner.recreated()
	if len(calls) != before+2 {
		t.Fatalf("recreate calls are %v, want the failed generation and the revert: %v", calls, f.runner.calls())
	}
	if got := strings.Join(calls[len(calls)-1], ","); got != "one" {
		t.Errorf("the revert recreated %q, want only the previous generation's tools", got)
	}
}

func TestFirstActivationTakesTheProjectDownWhenSecretRestoreFails(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	if err := f.ensureRoot(); err != nil {
		t.Fatal(err)
	}
	dir := f.secretsDir("observatory")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model_key"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"new"}}}}`)
	// Break the secrets directory once Compose has started, so restoring the
	// previous value fails after the new one is live.
	f.runner.hooks["up"] = func() {
		os.RemoveAll(dir)
		os.WriteFile(dir, []byte("not a directory"), 0o600)
	}
	f.runner.fail["up"] = errors.New("up failed")

	err := f.Activate(context.Background(), id)
	var failed *RollbackFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("want a RollbackFailedError, got %v", err)
	}
	if failed.Activation == nil || failed.Rollback == nil {
		t.Errorf("both causes must be kept: %v", err)
	}
	if got := f.runner.count("down"); got != 1 {
		t.Errorf("the project was taken down %d times, want 1: %v", got, f.runner.calls())
	}
	if exists(filepath.Join(f.Root, "current")) {
		t.Error("a current generation was left behind")
	}
	if got := f.mustState(t).Status; got != StatusRollbackFailed {
		t.Errorf("state is %q, want %q", got, StatusRollbackFailed)
	}
}

func TestFailedFirstActivationLeavesARetryableState(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool("model_key")}, "services: {}\n")
	f.checker.fail["observatory"] = -1
	f.health[id] = map[string]Health{"observatory": {Command: []string{"true"}}}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"a"}}}}`)

	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Activate(context.Background(), id) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if got := f.runner.count("down"); got != 1 {
		t.Errorf("the project was taken down %d times, want 1: %v", got, f.runner.calls())
	}
	if exists(filepath.Join(f.Root, "current")) {
		t.Error("a current generation was left behind")
	}
	if exists(filepath.Join(f.Root, "generations", "1")) {
		t.Error("a generation link was left behind")
	}
	if got := f.mustState(t).Status; got != StatusRolledBack {
		t.Errorf("state is %q, want %q", got, StatusRolledBack)
	}
	if exists(f.secretsDir("observatory")) || exists(f.previousSecretsDir("observatory")) {
		t.Error("the failed activation left secret files behind")
	}

	// A retry with a fresh payload reaches the same clean state as any first
	// activation: nothing from the failure blocks it.
	f.checker.fail["observatory"] = 0
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"observatory":{"secrets":{"model_key":"a"}}}}`)
	f.activate(t, id)
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
		t.Errorf("current is %q after the retry, want generations/1", got)
	}
	if got := f.mustState(t).Status; got != StatusConfirmed {
		t.Errorf("state is %q after the retry, want %q", got, StatusConfirmed)
	}
}

func TestRollbackRecordsTheGenerationItTriedToActivate(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, second)

	err := f.wait(t, func() <-chan error {
		result := make(chan error, 1)
		go func() { result <- f.Rollback(context.Background()) }()
		return result
	}())
	var rolled *RolledBackError
	if !errors.As(err, &rolled) {
		t.Fatalf("want a RolledBackError, got %v", err)
	}
	if got := f.mustState(t).ID; got != first {
		t.Errorf("state records %s, want the generation rollback tried to activate", got)
	}
	if got := f.mustState(t).Status; got != StatusRolledBack {
		t.Errorf("state is %q", got)
	}
	if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/2" {
		t.Errorf("current is %q, want generations/2", got)
	}
}

func TestGCKeepsManifestToolEntries(t *testing.T) {
	f := newFixture(t)
	entry := tool()
	entry.Files["/config"] = generation.Hash([]byte("config"))
	id := f.addGeneration(t, "kept", map[string]generation.Tool{"demo": entry}, "services: {}\n")
	dir := filepath.Join(f.Root, "store", entry.Hash)
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", "config"), []byte("config"), 0600); err != nil {
		t.Fatal(err)
	}
	f.activate(t, id)
	if _, err := f.GC(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if !exists(dir) {
		t.Fatal("deleted referenced tool entry")
	}
}

func TestInstallSecretsRestoresEarlierToolsOnIOFailure(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "io-failure", map[string]generation.Tool{"alpha": tool("credential"), "beta": tool("credential")}, "services: {}\n")
	if err := f.ensureRoot(); err != nil {
		t.Fatal(err)
	}
	dir := f.secretsDir("alpha")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "credential"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	// Fingerprint validation succeeds, then backing up beta hits a real I/O
	// error after alpha has already been replaced. A dangling source works
	// even when tests run as root; chmod-only failures would not.
	if err := os.MkdirAll(f.secretsDir("beta"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing-credential", filepath.Join(f.secretsDir("beta"), "credential")); err != nil {
		t.Fatal(err)
	}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"alpha":{"secrets":{"credential":"new"}},"beta":{"secrets":{"credential":"new"}}}}`)
	if err := f.Activate(context.Background(), id); err == nil || !strings.Contains(err.Error(), "keep the secret beta/credential") {
		t.Fatalf("did not reach the second backup I/O failure: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "credential"))
	if err != nil || string(b) != "old" {
		t.Fatal("earlier tool secrets were not restored")
	}
	if f.runner.count("up") != 0 {
		t.Fatal("started Compose after secret install failed")
	}
	if exists(filepath.Join(dir, "fingerprints.json")) {
		t.Fatal("new fingerprint survived failed installation")
	}
}

func TestFingerprintsBindServerKeyNameAndValue(t *testing.T) {
	base := Fingerprints([]byte("server one"), map[string]string{"a": "sentinel"}, nil)
	for _, fp := range []map[string]string{Fingerprints([]byte("server two"), map[string]string{"a": "sentinel"}, nil), Fingerprints([]byte("server one"), map[string]string{"b": "sentinel"}, nil), Fingerprints([]byte("server one"), map[string]string{"a": "changed"}, nil)} {
		if fmt.Sprint(fp) == fmt.Sprint(base) {
			t.Fatal("fingerprint did not change")
		}
	}
}

func TestBuildFailureTakesFirstGenerationDown(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "build-failure", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.runner.fail["build"] = errors.New("build failed")
	err := f.Activate(context.Background(), id)
	var rolled *RolledBackError
	if !errors.As(err, &rolled) || f.runner.count("up") != 0 || f.runner.count("down") != 1 {
		t.Fatalf("build failure did not stop activation: %v %v", err, f.runner.calls())
	}
}

func TestPostInstall(t *testing.T) {
	for _, name := range []string{"first activation", "reapply and re-add", "failure rolls back"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			plain := f.addGeneration(t, "plain", map[string]generation.Tool{"other": tool()}, "services: {}\n")
			hooked := tool()
			hooked.PostInstall = []string{"setup", "literal ; arg"}
			id := f.addGeneration(t, "hook", map[string]generation.Tool{"demo": hooked}, "services: {}\n")
			f.health[id] = map[string]Health{"demo": {Command: []string{"ready"}}}

			switch name {
			case "first activation":
				f.runner.hooks["exec"] = func() {
					if f.checker.count("demo") != 1 {
						t.Error("post-install ran before the health check")
					}
				}
				f.activate(t, id)
				if got := f.runner.execs; len(got) != 1 || got[0] != "demo setup literal ; arg" {
					t.Fatalf("hook calls got %v, want one setup call", got)
				}
			case "reapply and re-add":
				f.activate(t, id)
				f.activate(t, id)
				f.activate(t, plain)
				result := make(chan error, 1)
				go func() { result <- f.Rollback(context.Background()) }()
				state := f.waitAwaiting(t)
				if err := f.Confirm(id, state.Nonce); err != nil {
					t.Fatal(err)
				}
				if err := f.wait(t, result); err != nil {
					t.Fatal(err)
				}
				f.activate(t, plain)
				f.activate(t, id)
				if got := f.runner.count("exec"); got != 1 {
					t.Fatalf("hook count got %d, want 1", got)
				}
			case "failure rolls back":
				f.activate(t, plain)
				f.runner.fail["exec"] = errors.New("hook failed")
				result := make(chan error, 1)
				go func() { result <- f.Activate(context.Background(), id) }()
				var rolled *RolledBackError
				if err := f.wait(t, result); !errors.As(err, &rolled) || !strings.Contains(err.Error(), "post-install") {
					t.Fatalf("activation got %v, want post-install rollback", err)
				}
				if got := readlink(t, filepath.Join(f.Root, "current")); got != "generations/1" {
					t.Fatalf("current got %q, want generations/1", got)
				}
				delete(f.runner.fail, "exec")
				f.activate(t, id)
				if got := f.runner.count("exec"); got != 2 {
					t.Fatalf("hook count got %d, want 2", got)
				}
			}
		})
	}
}

type fakeImagePrunerRunner struct {
	*fakeRunner
	pruned []string
	kept   map[string]bool
}

func (r *fakeImagePrunerRunner) PruneImages(_ context.Context, keep map[string]bool) ([]string, error) {
	r.kept = map[string]bool{}
	for k, v := range keep {
		r.kept[k] = v
	}
	return r.pruned, nil
}

func TestGCUnlinksGenerationsBeforeDeletingStore(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	second := f.addGeneration(t, "gen2", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	f.activate(t, second)

	var logBuf safeBuffer
	f.Log = &logBuf

	if _, err := f.GC(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	out := logBuf.String()
	genIdx := strings.Index(out, "deleted generations/1")
	storeIdx := strings.Index(out, "deleted store entry gen-"+first)
	if genIdx < 0 || storeIdx < 0 {
		t.Fatalf("missing expected GC log entries in:\n%s", out)
	}
	if genIdx > storeIdx {
		t.Fatalf("GC deleted store entry before unlinking generations/1:\n%s", out)
	}
}

func TestGCRecentToleratesBackwardClockSkew(t *testing.T) {
	f := newFixture(t)
	now := f.clock.Now()
	cases := []struct {
		name   string
		offset time.Duration // ModTime = now + offset
		want   bool
	}{
		{name: "five minutes old", offset: -5 * time.Minute, want: true},
		{name: "five minutes ahead (backward NTP step)", offset: 5 * time.Minute, want: true},
		{name: "fourteen minutes ahead", offset: 14 * time.Minute, want: true},
		{name: "two hours ahead (beyond skew window)", offset: 2 * time.Hour, want: false},
		{name: "two hours old (past upload grace)", offset: -2 * time.Hour, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "entry")
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			mt := now.Add(tc.offset)
			if err := os.Chtimes(p, mt, mt); err != nil {
				t.Fatal(err)
			}
			if got := f.recent(p); got != tc.want {
				t.Fatalf("recent(offset=%s) = %v, want %v", tc.offset, got, tc.want)
			}
		})
	}

	// End-to-end: a newly arrived secrets payload and uploaded store entry
	// stamped 5 minutes ahead of a stepped-back clock survive GC.
	first := f.addGeneration(t, "gen1", map[string]generation.Tool{"observatory": tool()}, "services: {}\n")
	f.activate(t, first)
	payloadFile := filepath.Join(f.Root, "secrets-0123456789abcdef0123456789abcdef.incoming")
	if err := os.WriteFile(payloadFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	incoming := filepath.Join(f.Root, "store", "fresh-upload")
	if err := os.MkdirAll(incoming, 0o700); err != nil {
		t.Fatal(err)
	}
	future := now.Add(5 * time.Minute)
	for _, p := range []string{payloadFile, incoming} {
		if err := os.Chtimes(p, future, future); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.GC(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if !exists(payloadFile) {
		t.Fatal("GC deleted an in-flight secrets payload during backward clock skew")
	}
	if !exists(incoming) {
		t.Fatal("GC deleted a fresh upload during backward clock skew")
	}
}

func TestGCPrunesRemovedToolSecretsOldLogsAndUnusedImages(t *testing.T) {
	f := newFixture(t)
	pruner := &fakeImagePrunerRunner{
		fakeRunner: f.runner,
		pruned:     []string{"olympus/oldtool:sha256-000000000000"},
	}
	f.Runner = pruner

	oldTool := tool("old_key")
	oldTool.Image = "olympus/oldtool:sha256-000000000000"
	keptTool := tool("kept_key")
	keptTool.Image = "olympus/kepttool:sha256-111111111111"

	first := f.addGeneration(t, "gen1", map[string]generation.Tool{
		"oldtool":  oldTool,
		"kepttool": keptTool,
	}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"oldtool":{"secrets":{"old_key":"v1"}},"kepttool":{"secrets":{"kept_key":"v2"}}}}`)
	f.activate(t, first)

	second := f.addGeneration(t, "gen2", map[string]generation.Tool{
		"kepttool": keptTool,
	}, "services: {}\n")
	f.activate(t, second)

	// Create one old log (>30 days) and a symlink under secrets/ that must not be followed.
	oldLog := filepath.Join(f.Root, "log", "20260101T000000Z-activate.log")
	if err := os.WriteFile(oldLog, []byte("old-log-bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ancient := f.clock.Now().Add(-45 * 24 * time.Hour)
	if err := os.Chtimes(oldLog, ancient, ancient); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.Root, "secrets", "linktool")); err != nil {
		t.Fatal(err)
	}

	// Create 55 logs older than uploadGrace so count-based pruning removes the oldest beyond 50.
	twoHoursAgo := f.clock.Now().Add(-2 * time.Hour)
	for i := range 55 {
		p := filepath.Join(f.Root, "log", fmt.Sprintf("20261019T00%02d00Z-activate.log", i))
		if err := os.WriteFile(p, []byte("log\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, twoHoursAgo, twoHoursAgo); err != nil {
			t.Fatal(err)
		}
	}

	result, err := f.GC(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}

	if exists(f.secretsDir("oldtool")) {
		t.Error("removed tool secrets directory survived GC")
	}
	if !exists(f.secretsDir("kepttool")) {
		t.Error("kept tool secrets directory was deleted by GC")
	}
	if !exists(outside) {
		t.Error("symlink target outside secrets was deleted")
	}
	if exists(oldLog) {
		t.Error("old log (>30d) survived GC")
	}
	// The active GC log itself must still exist.
	activeLog := filepath.Join(f.Root, "log", f.clock.Now().UTC().Format("20060102T150405Z")+"-gc.log")
	if !exists(activeLog) {
		t.Error("active GC log was deleted")
	}
	if !slices.Contains(result.Entries, "secrets/oldtool") {
		t.Errorf("GC entries missing secrets/oldtool: %v", result.Entries)
	}
	if !slices.Contains(result.Entries, "log/20260101T000000Z-activate.log") {
		t.Errorf("GC entries missing pruned old log: %v", result.Entries)
	}
	if !slices.Contains(result.Entries, "image/olympus/oldtool:sha256-000000000000") {
		t.Errorf("GC entries missing pruned built image: %v", result.Entries)
	}
	if !pruner.kept["olympus/kepttool:sha256-111111111111"] || pruner.kept["olympus/oldtool:sha256-000000000000"] {
		t.Errorf("PruneImages keep set = %v, want only kepttool image", pruner.kept)
	}
}

func TestRollbackSecretEnvCompatibility(t *testing.T) {
	cases := []struct {
		name      string
		first     generation.Tool
		second    generation.Tool
		payload1  string
		payload2  string
		wantAllow bool
	}{
		{
			name: "changed env mapping refuses rollback",
			first: generation.Tool{
				Hash:       generation.Hash([]byte("t1")),
				Image:      "example/tool@sha256:" + strings.Repeat("a", 64),
				Files:      map[string]string{},
				Secrets:    []string{"model-key"},
				SecretEnvs: map[string]string{"model-key": "OLD_API_KEY"},
			},
			second: generation.Tool{
				Hash:       generation.Hash([]byte("t2")),
				Image:      "example/tool@sha256:" + strings.Repeat("b", 64),
				Files:      map[string]string{},
				Secrets:    []string{"model-key"},
				SecretEnvs: map[string]string{"model-key": "NEW_API_KEY"},
			},
			payload1:  `{"version":1,"tools":{"demo":{"secrets":{"model-key":"v1"},"environment":{"OLD_API_KEY":"v1"}}}}`,
			payload2:  `{"version":1,"tools":{"demo":{"secrets":{"model-key":"v1"},"environment":{"NEW_API_KEY":"v1"}}}}`,
			wantAllow: false,
		},
		{
			name: "swapped env mappings refuse rollback",
			first: generation.Tool{
				Hash:       generation.Hash([]byte("s1")),
				Image:      "example/tool@sha256:" + strings.Repeat("a", 64),
				Files:      map[string]string{},
				Secrets:    []string{"a", "b"},
				SecretEnvs: map[string]string{"a": "ENV_X", "b": "ENV_Y"},
			},
			second: generation.Tool{
				Hash:       generation.Hash([]byte("s2")),
				Image:      "example/tool@sha256:" + strings.Repeat("b", 64),
				Files:      map[string]string{},
				Secrets:    []string{"a", "b"},
				SecretEnvs: map[string]string{"a": "ENV_Y", "b": "ENV_X"},
			},
			payload1:  `{"version":1,"tools":{"demo":{"secrets":{"a":"va","b":"vb"},"environment":{"ENV_X":"va","ENV_Y":"vb"}}}}`,
			payload2:  `{"version":1,"tools":{"demo":{"secrets":{"a":"va","b":"vb"},"environment":{"ENV_Y":"va","ENV_X":"vb"}}}}`,
			wantAllow: false,
		},
		{
			name: "matching secret names and env mappings allow rollback",
			first: generation.Tool{
				Hash:       generation.Hash([]byte("m1")),
				Image:      "example/tool@sha256:" + strings.Repeat("a", 64),
				Files:      map[string]string{},
				Secrets:    []string{"model-key"},
				SecretEnvs: map[string]string{"model-key": "API_KEY"},
			},
			second: generation.Tool{
				Hash:       generation.Hash([]byte("m2")),
				Image:      "example/tool@sha256:" + strings.Repeat("b", 64),
				Files:      map[string]string{},
				Secrets:    []string{"model-key"},
				SecretEnvs: map[string]string{"model-key": "API_KEY"},
			},
			payload1:  `{"version":1,"tools":{"demo":{"secrets":{"model-key":"v1"},"environment":{"API_KEY":"v1"}}}}`,
			payload2:  `{"version":1,"tools":{"demo":{"secrets":{"model-key":"v2"},"environment":{"API_KEY":"v2"}}}}`,
			wantAllow: true,
		},
		{
			name: "legacy manifest lacking SecretEnvs remains backwards compatible",
			first: generation.Tool{
				Hash:    generation.Hash([]byte("l1")),
				Image:   "example/tool@sha256:" + strings.Repeat("a", 64),
				Files:   map[string]string{},
				Secrets: []string{"model-key"},
			},
			second: generation.Tool{
				Hash:       generation.Hash([]byte("l2")),
				Image:      "example/tool@sha256:" + strings.Repeat("b", 64),
				Files:      map[string]string{},
				Secrets:    []string{"model-key"},
				SecretEnvs: map[string]string{"model-key": "API_KEY"},
			},
			payload1:  `{"version":1,"tools":{"demo":{"secrets":{"model-key":"v1"},"environment":{"API_KEY":"v1"}}}}`,
			payload2:  `{"version":1,"tools":{"demo":{"secrets":{"model-key":"v2"},"environment":{"API_KEY":"v2"}}}}`,
			wantAllow: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			first := f.addGeneration(t, "first", map[string]generation.Tool{"demo": tc.first}, "services: {}\n")
			writePayload(t, f.PayloadPath(), tc.payload1)
			f.activate(t, first)

			second := f.addGeneration(t, "second", map[string]generation.Tool{"demo": tc.second}, "services: {}\n")
			writePayload(t, f.PayloadPath(), tc.payload2)
			f.activate(t, second)

			if !tc.wantAllow {
				err := f.Rollback(context.Background())
				if !errors.Is(err, ErrNoPrevious) || !strings.Contains(err.Error(), "secret environment mappings") {
					t.Fatalf("Rollback err = %v, want ErrNoPrevious about secret environment mappings", err)
				}
				return
			}
			result := make(chan error, 1)
			go func() { result <- f.Rollback(context.Background()) }()
			state := f.waitAwaiting(t)
			if err := f.Confirm(first, state.Nonce); err != nil {
				t.Fatal(err)
			}
			if err := f.wait(t, result); err != nil {
				t.Fatalf("Rollback unexpectedly failed: %v", err)
			}
		})
	}
}

func TestGCResultJSON(t *testing.T) {
	f := newFixture(t)
	result, err := f.GC(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"generations":[],"entries":[],"freed_bytes":0}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestRollbackRefusesChangedGenerations(t *testing.T) {
	for _, tc := range []struct {
		name     string
		approved RollbackPair
	}{
		{"current changed", RollbackPair{Current: 4, Target: 2}},
		{"target changed", RollbackPair{Current: 3, Target: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			for _, seed := range []string{"first", "second", "third"} {
				f.activate(t, f.addGeneration(t, seed, nil, "services: {}\n"))
			}
			before, calls := f.mustState(t), len(f.runner.calls())
			f.ExpectedRollback = tc.approved
			lock, err := f.lock("activate")
			if err != nil {
				t.Fatal(err)
			}
			err = f.Rollback(t.Context())
			lock.Close()
			if _, ok := errors.AsType[*LockedError](err); !ok {
				t.Fatalf("got %v while locked, want lock contention", err)
			}
			if err := f.Rollback(t.Context()); !errors.Is(err, ErrRollbackChanged) {
				t.Fatalf("got %v, want ErrRollbackChanged", err)
			}
			if got := readlink(t, f.currentLink()); got != "generations/3" {
				t.Errorf("got current %q, want generations/3", got)
			}
			if got := f.mustState(t); got != before || len(f.runner.calls()) != calls {
				t.Errorf("got state %+v and %d Compose calls, want %+v and %d calls", got, len(f.runner.calls()), before, calls)
			}
		})
	}
}

func TestActivateSavedPlanBaseline(t *testing.T) {
	f := newFixture(t)
	id := f.addGeneration(t, "same", map[string]generation.Tool{"demo": tool("model"), "empty": tool(), "missing": tool()}, "services: {}\n")
	f.ExpectedCurrent = new(string)
	f.Payload = "secrets-" + strings.Repeat("a", 32) + ".incoming"
	digest := func(baseline map[string]map[string]string) string {
		t.Helper()
		got, err := BaselineDigest(baseline)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	f.ExpectedBaseline = digest(nil)
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"demo":{"secrets":{"model":"old"}},"empty":{}}}`)
	f.activate(t, id)

	// Both clients approved the same manifest and server fingerprints.
	f.ExpectedCurrent = &id
	fp, err := readFingerprints(filepath.Join(f.secretsDir("demo"), "fingerprints.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.ExpectedBaseline = digest(map[string]map[string]string{"empty": {}, "demo": fp})
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"demo":{"secrets":{"model":"newer"}}}}`)
	f.activate(t, id)

	before, calls := f.mustState(t), len(f.runner.calls())
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"demo":{"secrets":{"model":"stale"}}}}`)
	result := make(chan error, 1)
	go func() { result <- f.Activate(t.Context(), id) }()
	if err := f.wait(t, result); !errors.Is(err, ErrBaselineChanged) {
		t.Fatalf("got %v, want stale baseline refusal", err)
	}
	if got, err := os.ReadFile(filepath.Join(f.secretsDir("demo"), "model")); err != nil || string(got) != "newer" {
		t.Fatal("stale plan overwrote the newer credential")
	}
	if f.mustState(t) != before || readlink(t, f.currentLink()) != "generations/2" || len(f.runner.calls()) != calls {
		t.Fatal("stale plan changed the journal, current or containers")
	}
	if exists(f.PayloadPath()) {
		t.Fatal("stale request payload survived refusal")
	}
}
