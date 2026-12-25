// Package activate is the server-side activator. It brings one generation up
// under a lock, waits for the operator to confirm the server is still
// reachable, and re-activates the previous generation otherwise. Every Compose
// command is scoped to the "olympus" project (A11) and built from an argument
// list (A2); secret values only ever travel in files (A1).
package activate

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/schema"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

const (
	// Project is the only Docker Compose project the activator touches (A11).
	Project = "olympus"
	// DefaultRoot is where the activator keeps its state on the server.
	DefaultRoot = "/var/lib/olympus"
	// DefaultConfirmTimeout is how long the activator waits for Confirm.
	DefaultConfirmTimeout = 60 * time.Second
	// DefaultPollInterval is how often the activator looks for a confirmation.
	DefaultPollInterval = 100 * time.Millisecond
	// DefaultRetryInterval is how often TRD 8.5 polls a health check.
	DefaultRetryInterval = 2 * time.Second
	// DefaultHealthTimeout is the per-tool health timeout from TRD 8.5.
	DefaultHealthTimeout = 120 * time.Second
	postInstallTimeout   = 120 * time.Second
	revertTimeout        = 15 * time.Minute
	// DefaultKeep is how many generations `gc` keeps by default.
	DefaultKeep = 5
)

// Status values in state.json.
const (
	StatusActivating = "activating" // secrets or containers are being changed
	StatusAwaiting   = "awaiting-confirm"
	StatusConfirmed  = "confirmed"
	StatusRolledBack = "rolled-back"
	// StatusRollbackFailed means the new generation failed and the server
	// could not be returned to the previous one.
	StatusRollbackFailed = "rollback_failed"
)

// Step values recorded in state.json while an activation or rollback runs.
const (
	StepPulling     = "pulling"
	StepBuilding    = "building"
	StepStarting    = "starting"
	StepHealth      = "health-checking"
	StepPostInstall = "post-install"
	StepConfirm     = StatusAwaiting
)

// Clock is the activator's view of time, so tests never wait.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// Runner runs Docker Compose for the "olympus" project. Implementations build
// argument lists, never shell strings (A2).
type Runner interface {
	PostInstall(ctx context.Context, composeFile, tool string, args []string) error
	Pull(ctx context.Context, composeFile string) error
	Build(ctx context.Context, composeFile string) error
	// Recreate starts the named services again with their secret files on
	// disk, without touching the services it was not given. Activation calls
	// it for exactly the tools whose secrets changed, so unrelated tools keep
	// running (TRD 8.1).
	Recreate(ctx context.Context, composeFile string, tools []string) error
	Up(ctx context.Context, composeFile string) error
	Down(ctx context.Context, composeFile string) error
	Exec(ctx context.Context, composeFile, tool string, args []string) error
}

// HealthChecker runs one tool's readiness check.
type HealthChecker interface {
	Check(ctx context.Context, composeFile, tool string, spec Health) error
}

// HealthSource returns the health checks for one generation, keyed by tool
// name. A tool with no entry is not checked.
type HealthSource interface {
	Health(id string) (map[string]Health, error)
}

// Health is one tool's readiness check: an HTTP GET from the host, so images
// need no curl, or a command inside the tool's container (TRD 8.5). Exactly
// one of HTTP and Command is set.
type Health struct {
	HTTP    *HTTPCheck
	Command []string
	// Timeout is how long to keep retrying. Zero means DefaultHealthTimeout.
	Timeout time.Duration
}

// HTTPCheck is a request to 127.0.0.1:<Port><Path> that must answer 2xx.
type HTTPCheck struct {
	Port int
	Path string
}

// validate rejects a check that cannot be run.
func (h Health) validate() error {
	switch {
	case h.HTTP != nil && len(h.Command) > 0:
		return errors.New("health check sets both http and command")
	case h.HTTP != nil:
		if h.HTTP.Port < 1 || h.HTTP.Port > 65535 {
			return fmt.Errorf("health check port %d is out of range", h.HTTP.Port)
		}
		if h.HTTP.Path != "" && !strings.HasPrefix(h.HTTP.Path, "/") {
			return fmt.Errorf("health check path %q does not start with /", h.HTTP.Path)
		}
	case len(h.Command) > 0:
		if slices.Contains(h.Command, "") {
			return errors.New("health check command has an empty argument")
		}
	default:
		return errors.New("health check sets neither http nor command")
	}
	if h.Timeout < 0 {
		return fmt.Errorf("health check timeout %s is negative", h.Timeout)
	}
	return nil
}

// State is state.json: the activation the server is waiting on.
type State struct {
	Request  string    `json:"request,omitempty"`
	Version  int       `json:"version"`
	ID       string    `json:"id"`
	Status   string    `json:"status"`
	Step     string    `json:"step,omitempty"`
	Nonce    string    `json:"nonce,omitempty"`
	Deadline time.Time `json:"deadline,omitzero"`
	// Base is the generation number that was current when the change began.
	// A different current number means the change was committed.
	Base int `json:"base,omitempty"`
	// PendingGeneration is the single link reserved by an unfinished publish.
	PendingGeneration int `json:"pending_generation,omitempty"`
	// Generation is the published generation number once StatusConfirmed is written.
	Generation int `json:"generation,omitempty"`
	// Journal marks a state written by an activator that records Base. An
	// older unfinished state is never taken as committed.
	Journal bool `json:"journal,omitempty"`
}

func (s State) unfinished() bool {
	return s.Status == StatusActivating || s.Status == StatusAwaiting || s.Status == StatusRollbackFailed
}

func (s State) committed(current bool, n int) bool {
	return current && s.Journal && n != s.Base
}

// pending is the confirmation file Confirm writes and Activate waits for.
type pending struct {
	Version int    `json:"version"`
	ID      string `json:"id"`
	Nonce   string `json:"nonce"`
}

// ErrBaselineChanged reports a secret rotation since the saved plan was approved.
var ErrBaselineChanged = errors.New("activate: saved plan is stale because server secret fingerprints changed. Run olym plan again")

// ErrRollbackChanged means the generations shown at the prompt are stale.
var ErrRollbackChanged = errors.New("rollback generations changed while awaiting approval. Run olym rollback again to review them")

// ErrUnsafeOpenCode refuses manual rollback without a verified rewrite guard.
var ErrUnsafeOpenCode = errors.New("activate: cannot verify the OpenCode $schema guard in the previous generation. " +
	"Older configs can write secrets to disk. Fix the config and run olym apply instead. Rotate any previously exposed tokens")

// ErrNoPrevious reports that there is nothing to roll back to (exit code 1).
var ErrNoPrevious = errors.New("activate: no previous generation")

// ErrDiskFull reports that images could not be pulled or built because the
// server has no free disk space.
var ErrDiskFull = errors.New("no space left on device while pulling or building images; " +
	"free disk space on the server, for example with olym gc or docker image prune, then try again")

// diskFull marks an image error caused by a full disk with ErrDiskFull.
func diskFull(err error) error {
	if strings.Contains(strings.ToLower(err.Error()), noSpace) {
		return fmt.Errorf("%w: %w", ErrDiskFull, err)
	}
	return err
}

// MissingStoreError reports store entries a generation needs that are no
// longer on the server. Entries hold store paths and tool names only (A1).
type MissingStoreError struct {
	Generation string   `json:"generation"`
	Entries    []string `json:"entries"`
}

func (e *MissingStoreError) Error() string {
	return fmt.Sprintf("activate: generation %s cannot start; missing on the server: %s; run olym apply with the stack.yaml and stack.lock that produced it",
		e.Generation, strings.Join(e.Entries, ", "))
}

// RolledBackError reports that activation failed after the server was touched
// and is back on the previous generation (exit code 3).
type RolledBackError struct {
	Cause error
}

func (e *RolledBackError) Error() string {
	return "activate: the server rolled back: " + e.Cause.Error()
}

func (e *RolledBackError) Unwrap() error { return e.Cause }

// RollbackFailedError reports that a generation failed and the server could
// not be returned to the previous one: it may be down or only partly up. The
// generation that failed is in state.json with status rollback_failed.
type RollbackFailedError struct {
	Activation error // why the new generation failed
	Rollback   error // why returning to the previous one failed
}

func (e *RollbackFailedError) Error() string {
	return fmt.Sprintf("activate: the server could not roll back, %v; rollback failed: %v", e.Activation, e.Rollback)
}

// Unwrap exposes both causes.
func (e *RollbackFailedError) Unwrap() []error { return []error{e.Activation, e.Rollback} }

// RollbackPair identifies the generations approved at the rollback prompt.
// The zero value leaves selection to the activator under its lock.
type RollbackPair struct {
	Current, Target int
}

// Activator performs one activation, rollback or collection at a time under
// Root. Zero values fall back to the defaults; Runner and Health are required.
type Activator struct {
	Request          string
	Payload          string  // optional unique basename under root; never a secret value
	ExpectedCurrent  *string // optional compare under activation lock
	ExpectedBaseline string  // optional saved-plan fingerprint digest
	ExpectedRollback RollbackPair
	Root             string
	Runner           Runner
	Checker          HealthChecker
	Health           HealthSource
	Clock            Clock
	Log              io.Writer // optional second log sink, for example stderr
	ConfirmTimeout   time.Duration
	PollInterval     time.Duration
	RetryInterval    time.Duration

	removeConfirm func() error // test hook to simulate clearConfirm failure
	mu            sync.Mutex
	lg            *logFile
}

// target is one generation resolved from the store.
type target struct {
	id       string
	dir      string
	manifest generation.Manifest
}

func (t target) composeFile() string { return filepath.Join(t.dir, "compose.yaml") }

var idPattern = regexp.MustCompile(`^sha256-[0-9a-f]{64}$`)

// recoverInterrupted undoes an activation or rollback whose process died,
// from a reboot or a kill, before committing. The caller holds the lock, so an
// unfinished state has no live owner.
func (a *Activator) recoverInterrupted(ctx context.Context) error {
	state, err := a.readState()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !state.unfinished() {
		return nil
	}
	cur, n, ok, err := a.current()
	if err != nil {
		return err
	}
	bk, err := a.pendingBackup()
	if err != nil {
		return err
	}
	if state.committed(ok, n) {
		a.discardSecrets(bk)
		a.finish(cur.id, StatusConfirmed)
		return nil
	}
	a.logf("generation %s was interrupted before it was confirmed; reverting", state.ID)
	failed, err := a.load(state.ID)
	if err != nil {
		if !ok {
			// Nothing to bring back: stop whatever the candidate started, by
			// project label, then put the old secret files back. Until both
			// work the transaction stays open.
			a.logf("generation %s was interrupted and cannot be read: %v", state.ID, err)
			down, ok := a.Runner.(interface{ DownProject(context.Context) error })
			if !ok {
				return fmt.Errorf("activate: cannot take down interrupted generation %s", state.ID)
			}
			if err := down.DownProject(ctx); err != nil {
				return fmt.Errorf("activate: take down interrupted generation %s: %w", state.ID, err)
			}
			if err := a.restoreSecrets(bk); err != nil {
				return err
			}
			if err := a.removeCurrent(); err != nil {
				return err
			}
			if err := a.removePendingGeneration(state); err != nil {
				return err
			}
			a.finish(state.ID, StatusRollbackFailed)
			return nil
		}
		// The candidate is damaged; the base generation is what comes back.
		failed = cur
	}
	if err := a.removePendingGeneration(state); err != nil {
		return err
	}
	err = a.revertOrDown(ctx, failed, errors.New("interrupted"), bk)
	if _, ok := errors.AsType[*RolledBackError](err); ok {
		return nil
	}
	return err
}

// pendingBackup finds the secrets an unfinished activation set aside.
func (a *Activator) pendingBackup() (*secretsBackup, error) {
	entries, err := os.ReadDir(filepath.Join(a.root(), "secrets"))
	if err != nil {
		return nil, fmt.Errorf("activate: read secrets: %w", err)
	}
	bk := &secretsBackup{}
	for _, entry := range entries {
		if tool, ok := strings.CutSuffix(entry.Name(), ".previous"); ok && stack.ValidName(tool) {
			bk.tools = append(bk.tools, tool)
			bk.changed = append(bk.changed, tool)
		}
	}
	return bk, nil
}

// begin records that the server is about to change, before anything does.
func (a *Activator) begin(id string) error {
	_, n, ok, err := a.current()
	if err != nil {
		return err
	}
	if !ok {
		n = 0
	}
	return a.writeState(State{Request: a.Request, Version: 1, ID: id, Status: StatusActivating, Step: "starting", Base: n, Journal: true})
}

func (a *Activator) setStep(id, step string) {
	state, err := a.readState()
	if err != nil || state.Status != StatusActivating || state.ID != id {
		return
	}
	state.Step = step
	_ = a.writeState(state)
}

// Activate brings the generation up and, if it stays healthy, waits for
// Confirm before pointing current at it. Any failure after Compose ran
// re-activates the previous generation and returns a RolledBackError.
func (a *Activator) Activate(ctx context.Context, id string) error {
	if err := a.ensureRoot(); err != nil {
		return err
	}
	// A refused or failed activation must not leave its secrets on disk. The
	// path is unique to this request; a shared default is left to its owner.
	if a.Payload != "" {
		defer os.Remove(a.PayloadPath())
	}
	if a.Runner == nil {
		return errors.New("activate: no Compose runner")
	}
	lock, err := a.lock("activate " + id)
	if err != nil {
		return err
	}
	defer lock.Close()
	endLog, err := a.beginLog("activate")
	if err != nil {
		return err
	}
	defer endLog()
	if err := a.recoverInterrupted(ctx); err != nil {
		return err
	}

	if a.ExpectedCurrent != nil {
		cur, _, ok, e := a.current()
		if e != nil {
			return e
		}
		current := ""
		if ok {
			current = cur.id
		}
		if current != *a.ExpectedCurrent {
			return errors.New("activate: server current changed; run olym plan")
		}
	}
	t, err := a.load(id)
	if err == nil {
		err = a.checkFiles(t)
	}
	if err != nil {
		return err
	}
	if a.ExpectedBaseline != "" {
		if err := a.checkBaseline(t); err != nil {
			return err
		}
	}
	a.logf("activating generation %s", t.id)
	// Drop copies left by a finished run so recovery cannot mistake them.
	if stale, err := a.pendingBackup(); err != nil {
		return err
	} else {
		a.discardSecrets(stale)
	}
	if err := a.begin(t.id); err != nil {
		return err
	}
	// A1/A5: secrets arrive in a root-only file and are gone before Compose runs.
	bk, err := a.installSecrets(t)
	if err != nil {
		if _, ok := errors.AsType[*RollbackFailedError](err); ok {
			a.finish(t.id, StatusRollbackFailed)
		} else {
			a.finish(t.id, StatusRolledBack)
		}
		return err
	}
	var changed []string
	if bk != nil {
		changed = bk.changed
	}
	if err := a.startWithSecrets(ctx, t, changed); err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	a.setStep(t.id, StepPostInstall)
	if err := a.postInstall(ctx, t); err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	// A confirmation left behind by an earlier activation is never reused.
	if err := a.clearConfirm(); err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	nonce, err := newNonce()
	if err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	_, base, _, err := a.current()
	if err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	state := State{Journal: true, Base: base, Request: a.Request, Version: 1, ID: t.id, Status: StatusAwaiting, Step: StatusAwaiting, Nonce: nonce, Deadline: a.clock().Now().Add(a.confirmTimeout())}
	if err := a.writeState(state); err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	a.logf("generation %s is up; waiting for confirmation until %s", t.id, state.Deadline.UTC().Format(time.RFC3339))
	if err := a.waitConfirm(ctx, state); err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	if err := a.clearConfirm(); err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	n, err := a.publish(state)
	if err != nil {
		return a.revertOrDown(ctx, t, err, bk)
	}
	a.finishGeneration(t.id, StatusConfirmed, n)
	a.discardSecrets(bk)
	a.logf("generation %s is live as generations/%d", t.id, n)
	return nil
}

// Confirm records that the operator reached the server over a new connection
// while this activation was waiting. It is a no-op error otherwise.
func (a *Activator) Confirm(id, nonce string) error {
	state, err := a.readState()
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("activate: no activation is waiting for confirmation; the server has already rolled back")
	}
	if err != nil {
		return err
	}
	if state.Status != StatusAwaiting {
		return fmt.Errorf("activate: no activation is waiting for confirmation; %s is %s", state.ID, state.Status)
	}
	if !a.clock().Now().Before(state.Deadline) {
		return errors.New("activate: confirmation deadline expired; server is rolling back")
	}
	if state.ID != id || nonce == "" || state.Nonce != nonce {
		return fmt.Errorf("activate: confirmation does not match the waiting activation %s; the server has already rolled back or this confirmation is stale", state.ID)
	}
	if err := writeJSON(a.pendingPath(), pending{Version: 1, ID: id, Nonce: nonce}, 0o600); err != nil {
		return err
	}
	a.logf("generation %s was confirmed", id)
	return nil
}

// Rollback re-activates the generation before current and points current at
// it, with the same health checks and the same confirm-or-revert protection.
func (a *Activator) Rollback(ctx context.Context) error {
	if err := a.ensureRoot(); err != nil {
		return err
	}
	if a.Runner == nil {
		return errors.New("activate: no Compose runner")
	}
	lock, err := a.lock("rollback")
	if err != nil {
		return err
	}
	defer lock.Close()
	endLog, err := a.beginLog("rollback")
	if err != nil {
		return err
	}
	defer endLog()
	if err := a.recoverInterrupted(ctx); err != nil {
		return err
	}
	// No transaction is open now, so any set-aside secrets are stale and
	// must not be restored by an interrupted rollback.
	bk, err := a.pendingBackup()
	if err == nil && len(bk.tools) > 0 {
		a.discardSecrets(bk)
		bk, err = a.pendingBackup()
		if err == nil && len(bk.tools) > 0 {
			err = errors.New("activate: cannot remove stale secret backups")
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	cur, n, ok, err := a.current()
	if err != nil {
		return err
	}
	if a.ExpectedRollback.Current != 0 && (!ok || n != a.ExpectedRollback.Current) {
		return ErrRollbackChanged
	}
	if !ok {
		return fmt.Errorf("%w: no generation is current", ErrNoPrevious)
	}
	prev, pn, ok, err := a.previous(n)
	if err != nil {
		return err
	}
	if a.ExpectedRollback.Target != 0 && (!ok || pn != a.ExpectedRollback.Target) {
		return ErrRollbackChanged
	}
	if !ok {
		return fmt.Errorf("%w: %s is the first generation", ErrNoPrevious, cur.id)
	}
	if err := a.checkRollbackFiles(prev); err != nil {
		return err
	}
	if err := a.compatibleSecrets(cur, prev); err != nil {
		return err
	}
	a.logf("rolling back from %s to %s", cur.id, prev.id)
	if err := a.begin(prev.id); err != nil {
		return err
	}
	if err := a.start(ctx, prev); err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	// A confirmation left behind by an earlier activation is never reused.
	if err := a.clearConfirm(); err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	nonce, err := newNonce()
	if err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	state := State{Journal: true, Base: n, Request: a.Request, Version: 1, ID: prev.id, Status: StatusAwaiting, Step: StatusAwaiting, Nonce: nonce, Deadline: a.clock().Now().Add(a.confirmTimeout())}
	if err := a.writeState(state); err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	a.logf("generation %s is up; waiting for confirmation until %s", prev.id, state.Deadline.UTC().Format(time.RFC3339))
	if err := a.waitConfirm(ctx, state); err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	if err := a.clearConfirm(); err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	if err := a.pointCurrent(pn); err != nil {
		return a.revertOrDown(ctx, prev, err, nil)
	}
	a.finishGeneration(prev.id, StatusConfirmed, pn)
	a.logf("generation %s is live as generations/%d", prev.id, pn)
	return nil
}

// CheckRollback diagnoses a detached rollback refusal without locking or
// modifying the store. Rollback repeats the same checks under the lock.
func (a *Activator) CheckRollback() error {
	_, n, ok, err := a.current()
	if err != nil || !ok {
		return err
	}
	prev, _, ok, err := a.previous(n)
	if err != nil || !ok {
		return err
	}
	return a.checkRollbackFiles(prev)
}

// checkRollbackFiles also covers immutable generations built before the
// evaluator required $schema. OpenCode may persist expanded credentials on use.
func (a *Activator) checkRollbackFiles(prev target) error {
	if err := a.checkFiles(prev); err != nil {
		return err
	}
	for _, tool := range prev.manifest.Tools {
		for path, digest := range tool.Files {
			if !strings.HasSuffix(path, "/opencode/opencode.json") {
				continue
			}
			body, err := a.ReadConfig(tool.Hash, strings.TrimPrefix(path, "/"), MaxConfigBytes, digest)
			if err != nil || !hasOpenCodeSchema(body) {
				return ErrUnsafeOpenCode
			}
		}
	}
	return nil
}

func hasOpenCodeSchema(body []byte) bool {
	var doc map[string]json.RawMessage
	var value string
	return json.Unmarshal(body, &doc) == nil &&
		json.Unmarshal(doc["$schema"], &value) == nil && strings.TrimSpace(value) != ""
}

// PayloadPath is where the CLI writes the secrets payload (TRD 8.4). The
// activator deletes it as soon as it has read it.
func (a *Activator) PayloadPath() string {
	if a.Payload != "" && regexp.MustCompile(`^secrets-[0-9a-f]{32}\.incoming$`).MatchString(a.Payload) {
		return filepath.Join(a.root(), a.Payload)
	}
	return filepath.Join(a.root(), "secrets.incoming")
}

// start pulls, brings the generation up and health-checks it.
func (a *Activator) start(ctx context.Context, t target) error {
	return a.startWithSecrets(ctx, t, nil)
}
func (a *Activator) startWithSecrets(ctx context.Context, t target, changed []string) error {
	file := t.composeFile()
	a.setStep(t.id, StepPulling)
	if err := a.Runner.Pull(ctx, file); err != nil {
		return fmt.Errorf("pull images for %s: %w", t.id, diskFull(err))
	}
	a.setStep(t.id, StepBuilding)
	if err := a.Runner.Build(ctx, file); err != nil {
		return fmt.Errorf("build images for %s: %w", t.id, diskFull(err))
	}
	a.setStep(t.id, StepStarting)
	if len(changed) > 0 {
		a.logf("recreating %s for changed secrets", strings.Join(changed, ", "))
		if err := a.Runner.Recreate(ctx, file, changed); err != nil {
			return fmt.Errorf("recreate %s: %w", strings.Join(changed, ", "), err)
		}
	}
	if err := a.Runner.Up(ctx, file); err != nil {
		return fmt.Errorf("start %s: %w", t.id, err)
	}
	a.setStep(t.id, StepHealth)
	return a.healthy(ctx, t)
}

// postInstall runs only on forward activation under the activation lock.
func (a *Activator) postInstall(ctx context.Context, t target) error {
	for _, name := range schema.Keys(t.manifest.Tools) {
		args := t.manifest.Tools[name].PostInstall
		if len(args) == 0 {
			continue
		}
		marker := filepath.Join(a.root(), "post-install", name)
		info, err := os.Lstat(marker)
		if err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("invalid post-install completion marker for %s", name)
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check post-install completion for %s: %w", name, err)
		}
		hookCtx, cancel := context.WithTimeout(ctx, postInstallTimeout)
		err = a.Runner.PostInstall(hookCtx, t.composeFile(), name, args)
		cancel()
		if err != nil {
			return fmt.Errorf("post-install hook for %s: %w", name, err)
		}
		if err := writeFile(marker, nil, 0o600); err != nil {
			return fmt.Errorf("record post-install completion for %s: %w", name, err)
		}
	}
	return nil
}

// revertDown takes the project down when no generation was live before.
func (a *Activator) revertDown(ctx context.Context, failed target, cause error) error {
	a.logf("generation %s failed: %v", failed.id, cause)
	a.logf("no previous generation: taking the %s project down", Project)
	if err := a.Runner.Down(ctx, failed.composeFile()); err != nil {
		a.logf("taking the project down failed: %v", err)
		return &RollbackFailedError{Activation: cause, Rollback: fmt.Errorf("taking the project down: %w", err)}
	}
	if err := a.removeCurrent(); err != nil {
		return &RollbackFailedError{Activation: cause, Rollback: err}
	}
	a.finish(failed.id, StatusRolledBack)
	return &RolledBackError{Cause: cause}
}

// revertOrDown restores the previous secrets, re-activates the generation
// current points at, or takes the project down when the failed generation was
// the first one. It reports RolledBackError only when that worked.
func (a *Activator) revertOrDown(ctx context.Context, failed target, cause error, bk *secretsBackup) error {
	// The activation's deadline may be what failed; the revert gets its own.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revertTimeout)
	defer cancel()
	if restoreErr := a.restoreSecrets(bk); restoreErr != nil {
		// The previous values are not back in place, so the failed generation
		// may be running with the new ones. Take the project down rather than
		// leave half a server up, but report that the rollback did not finish.
		a.logf("generation %s failed: %v; restoring the previous secrets failed: %v", failed.id, cause, restoreErr)
		rollback := restoreErr
		downOK := false
		if err := a.Runner.Down(ctx, failed.composeFile()); err != nil {
			a.logf("taking the project down failed: %v", err)
			rollback = errors.Join(restoreErr, fmt.Errorf("taking the project down: %w", err))
		} else {
			downOK = true
		}
		if downOK {
			if err := a.removeCurrent(); err != nil {
				rollback = errors.Join(rollback, err)
			} else {
				a.finish(failed.id, StatusRollbackFailed)
			}
		}
		return &RollbackFailedError{Activation: cause, Rollback: rollback}
	}
	prev, _, ok, err := a.current()
	if err != nil {
		a.logf("reading current failed: %v", err)
		return a.revertDown(ctx, failed, cause)
	}
	if !ok {
		return a.revertDown(ctx, failed, cause)
	}
	if err := a.checkFiles(prev); err != nil {
		a.logf("cannot re-activate %s: %v", prev.id, err)
		// Take the project down and forget current before closing the
		// transaction, so a kill in between leaves it to be recovered.
		rollback := err
		if e := a.Runner.Down(ctx, failed.composeFile()); e != nil {
			rollback = errors.Join(rollback, fmt.Errorf("taking the project down: %w", e))
		} else {
			if e := a.removeCurrent(); e != nil {
				rollback = errors.Join(rollback, e)
				return &RollbackFailedError{Activation: cause, Rollback: rollback}
			}
			// Only a finished cleanup closes the transaction; otherwise the next
			// command retries it.
			a.finish(failed.id, StatusRollbackFailed)
		}
		return &RollbackFailedError{Activation: cause, Rollback: rollback}
	}
	a.logf("generation %s failed: %v; re-activating %s", failed.id, cause, prev.id)
	// The containers of the previous generation still hold the values the
	// failed activation replaced, so recreate exactly those tools once their
	// own secret files are back.
	if err := a.startWithSecrets(ctx, prev, restoredTools(bk, prev)); err != nil {
		a.logf("re-activating %s failed: %v", prev.id, err)
		rollback := err
		if downErr := a.Runner.Down(ctx, failed.composeFile()); downErr != nil {
			rollback = errors.Join(rollback, fmt.Errorf("taking the project down: %w", downErr))
		} else if removeErr := a.removeCurrent(); removeErr != nil {
			rollback = errors.Join(rollback, removeErr)
		} else {
			a.finish(failed.id, StatusRollbackFailed)
		}
		return &RollbackFailedError{Activation: cause, Rollback: rollback}
	}
	a.finish(failed.id, StatusRolledBack)
	return &RolledBackError{Cause: cause}
}

// compatibleSecrets refuses a rollback that would hand an older generation a
// secret or environment variable mapping it never declared, or start it without
// one it needs. Values are not archived, so only an apply of the matching stack
// can change the set or mapping. Older manifests that lack SecretEnvs fall back
// to checking secret names only.
func (a *Activator) compatibleSecrets(cur, prev target) error {
	for _, tool := range schema.Keys(prev.manifest.Tools) {
		var installed []string
		entries, err := os.ReadDir(a.secretsDir(tool))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("activate: read the secrets of %s: %w", tool, err)
		}
		for _, entry := range entries {
			if name := entry.Name(); name != "environment" && name != "fingerprints.json" && !strings.HasPrefix(name, ".") {
				installed = append(installed, name)
			}
		}
		prevTool := prev.manifest.Tools[tool]
		want := slices.Sorted(slices.Values(prevTool.Secrets))
		if !slices.Equal(want, installed) {
			return fmt.Errorf("%w: %s declares different secrets in the previous generation; apply the older stack file instead", ErrNoPrevious, tool)
		}
		if len(prevTool.SecretEnvs) == 0 {
			continue
		}
		if curTool, ok := cur.manifest.Tools[tool]; ok && len(curTool.SecretEnvs) > 0 && !maps.Equal(curTool.SecretEnvs, prevTool.SecretEnvs) {
			return fmt.Errorf("%w: %s declares different secret environment mappings in the previous generation; apply the older stack file instead", ErrNoPrevious, tool)
		}
		installedEnvs, err := readEnvironmentNames(filepath.Join(a.secretsDir(tool), "environment"))
		if err != nil {
			return fmt.Errorf("activate: read the secret environment of %s: %w", tool, err)
		}
		if !slices.Equal(uniqueSortedValues(prevTool.SecretEnvs), installedEnvs) {
			return fmt.Errorf("%w: %s declares different secret environment mappings in the previous generation; apply the older stack file instead", ErrNoPrevious, tool)
		}
	}
	return nil
}

// readEnvironmentNames extracts only the sorted variable names from a tool's
// environment file; values are never retained or logged (A1).
func readEnvironmentNames(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == "" {
			continue
		}
		name, _, ok := strings.Cut(line, "=")
		if !ok || !envNamePattern.MatchString(name) {
			return nil, errors.New("malformed environment file")
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

func uniqueSortedValues(m map[string]string) []string {
	seen := make(map[string]bool, len(m))
	out := make([]string, 0, len(m))
	for _, v := range m {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// restoredTools lists the tools the previous generation declares whose secrets
// an activation replaced. A tool the previous generation does not declare is
// skipped: it is not a service in that Compose file.
func restoredTools(bk *secretsBackup, prev target) []string {
	if bk == nil {
		return nil
	}
	var tools []string
	for _, tool := range bk.changed {
		if _, ok := prev.manifest.Tools[tool]; ok {
			tools = append(tools, tool)
		}
	}
	return tools
}

// healthy runs every declared health check in parallel, each with its own
// timeout. The first failure stops the others and is the one reported.
func (a *Activator) healthy(ctx context.Context, t target) error {
	if a.Health == nil {
		return errors.New("activate: no health source")
	}
	specs, err := a.Health.Health(t.id)
	if err != nil {
		return fmt.Errorf("health checks for %s: %w", t.id, err)
	}
	// Reject every bad check before any goroutine starts.
	var tools []string
	for _, tool := range schema.Keys(t.manifest.Tools) {
		spec, ok := specs[tool]
		if !ok {
			continue
		}
		if err := spec.validate(); err != nil {
			return fmt.Errorf("tool %q: %w", tool, err)
		}
		tools = append(tools, tool)
	}
	if len(tools) > 0 && a.Checker == nil {
		return errors.New("activate: no health checker")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan error, len(tools))
	for _, tool := range tools {
		go func() {
			err := a.waitHealthy(ctx, t, tool, specs[tool])
			if err != nil {
				err = fmt.Errorf("health check failed (%s): %w", tool, err)
			}
			results <- err
		}()
	}
	// Wait for the cancelled checks too, so none outlives this activation step.
	var failure error
	for range tools {
		if err := <-results; err != nil && failure == nil {
			failure = err
			cancel()
		}
	}
	return failure
}

// waitHealthy polls one tool every RetryInterval until it passes or its
// timeout expires.
func (a *Activator) waitHealthy(ctx context.Context, t target, tool string, spec Health) error {
	timeout := spec.Timeout
	if timeout == 0 {
		timeout = DefaultHealthTimeout
	}
	deadline := a.clock().Now().Add(timeout)
	// A probe that hangs must not outlive the timeout and keep the lock.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := a.Checker.Check(ctx, t.composeFile(), tool, spec)
		if err == nil && ctx.Err() == nil && a.clock().Now().Before(deadline) {
			a.logf("tool %s is healthy", tool)
			return nil
		}
		if err == nil {
			err = errors.New("health check returned after its timeout")
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return err
		}
		if ctx.Err() != nil || !a.clock().Now().Before(deadline) {
			return fmt.Errorf("tool %s is not healthy after %s: %w", tool, timeout, err)
		}
		a.logf("tool %s is not healthy yet: %v", tool, err)
		select {
		case <-ctx.Done():
			return err
		case <-a.clock().After(a.retryInterval()):
		}
	}
}

// waitConfirm waits for a confirmation matching state, or gives up at its
// deadline.
func (a *Activator) waitConfirm(ctx context.Context, state State) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Confirm writes the file only before the deadline, so one that exists
		// was in time even if this poll sees it late.
		p, err := a.readPending()
		if err == nil && p.ID == state.ID && p.Nonce == state.Nonce {
			return nil
		}
		if !a.clock().Now().Before(state.Deadline) {
			return fmt.Errorf("no confirmation for %s before the deadline at %s", state.ID, state.Deadline.UTC().Format(time.RFC3339))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-a.clock().After(a.pollInterval()):
		}
	}
}

// load resolves a generation id inside the store. It is the trust boundary for
// values that arrived in a file: nothing may escape the store directory.
func (a *Activator) load(id string) (target, error) {
	if !idPattern.MatchString(id) {
		return target{}, fmt.Errorf("activate: invalid generation id %q", id)
	}
	dir := filepath.Join(a.root(), "store", "gen-"+id)
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return target{}, fmt.Errorf("activate: read manifest of %s: %w", id, err)
	}
	var manifest generation.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return target{}, fmt.Errorf("activate: parse manifest of %s: %w", id, err)
	}
	if manifest.Version != 1 {
		return target{}, fmt.Errorf("activate: manifest of %s has version %d", id, manifest.Version)
	}
	if manifest.ID != id {
		return target{}, fmt.Errorf("activate: manifest of %s calls itself %s", id, manifest.ID)
	}
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err != nil {
		return target{}, fmt.Errorf("activate: generation %s has no compose file: %w", id, err)
	}
	for _, tool := range schema.Keys(manifest.Tools) {
		if !stack.ValidName(tool) {
			return target{}, fmt.Errorf("activate: generation %s names the tool %q", id, tool)
		}
		declared := manifest.Tools[tool]
		for i, arg := range declared.PostInstall {
			if (i == 0 && arg == "") || strings.ContainsRune(arg, 0) {
				return target{}, fmt.Errorf("activate: tool %s has an invalid post-install argument", tool)
			}
		}
		declaredSecrets := make(map[string]bool, len(declared.Secrets))
		for _, name := range declared.Secrets {
			if !safeName(name) {
				return target{}, fmt.Errorf("activate: tool %s declares the secret name %q", tool, name)
			}
			declaredSecrets[name] = true
		}
		for name, env := range declared.SecretEnvs {
			if !declaredSecrets[name] || !envNamePattern.MatchString(env) {
				return target{}, fmt.Errorf("activate: tool %s has an invalid secret environment mapping for %q", tool, name)
			}
		}
	}
	return target{id: id, dir: dir, manifest: manifest}, nil
}

// checkFiles verifies the store holds every file a generation mounts. Only
// starting a generation needs them; teardown and recovery do not.
func (a *Activator) checkFiles(t target) error {
	var missing []string
	for _, tool := range schema.Keys(t.manifest.Tools) {
		entry := t.manifest.Tools[tool]
		for p := range entry.Files {
			_, err := os.Stat(filepath.Join(a.root(), "store", entry.Hash, "files", p))
			if errors.Is(err, os.ErrNotExist) {
				missing = append(missing, fmt.Sprintf("store/%s (%s)", entry.Hash, tool))
				break
			}
			if err != nil {
				return fmt.Errorf("activate: check the files of %s in generation %s: %w", tool, t.id, err)
			}
		}
	}
	if len(missing) > 0 {
		return &MissingStoreError{Generation: t.id, Entries: missing}
	}
	return nil
}

// safeName reports whether a secret name can name a file inside its tool's
// secrets directory.
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 128 &&
		!strings.ContainsAny(name, "/\\\x00")
}

// current resolves what the current link points at, and its number.
func (a *Activator) current() (target, int, bool, error) {
	dst, err := os.Readlink(a.currentLink())
	if errors.Is(err, os.ErrNotExist) {
		return target{}, 0, false, nil
	}
	if err != nil {
		return target{}, 0, false, fmt.Errorf("activate: read current: %w", err)
	}
	n, err := strconv.Atoi(filepath.Base(dst))
	if err != nil {
		return target{}, 0, false, fmt.Errorf("activate: current points at %q", dst)
	}
	t, ok, err := a.number(n)
	return t, n, ok, err
}

// previous resolves the newest generation numbered below n, and its number.
func (a *Activator) previous(n int) (target, int, bool, error) {
	numbers, err := a.generations()
	if err != nil {
		return target{}, 0, false, err
	}
	for _, candidate := range numbers { // newest first
		if candidate >= n {
			continue
		}
		t, ok, err := a.number(candidate)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return target{}, 0, false, err
		}
		if err != nil || !ok {
			// The link outlives its target, so it still names the entry.
			dst, err := os.Readlink(filepath.Join(a.generationsDir(), strconv.Itoa(candidate)))
			if err != nil {
				return target{}, 0, false, fmt.Errorf("activate: read generations/%d: %w", candidate, err)
			}
			entry := filepath.Base(dst)
			return target{}, 0, false, &MissingStoreError{Generation: strings.TrimPrefix(entry, "gen-"), Entries: []string{"store/" + entry}}
		}
		return t, candidate, true, nil
	}
	return target{}, 0, false, nil
}

// number resolves generations/<n> to the generation it links to.
func (a *Activator) number(n int) (target, bool, error) {
	dst, err := filepath.EvalSymlinks(filepath.Join(a.generationsDir(), strconv.Itoa(n)))
	if errors.Is(err, os.ErrNotExist) {
		return target{}, false, nil
	}
	if err != nil {
		return target{}, false, fmt.Errorf("activate: resolve generations/%d: %w", n, err)
	}
	id := strings.TrimPrefix(filepath.Base(dst), "gen-")
	t, err := a.load(id)
	if err != nil {
		return target{}, false, err
	}
	return t, true, nil
}

// generations lists the numbers in the generations directory, newest first.
func (a *Activator) generations() ([]int, error) {
	entries, err := os.ReadDir(a.generationsDir())
	if err != nil {
		return nil, fmt.Errorf("activate: read generations: %w", err)
	}
	var numbers []int
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil {
			numbers = append(numbers, n)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(numbers)))
	return numbers, nil
}

// publish creates generations/<n> for the generation and points current at it.
func (a *Activator) publish(state State) (int, error) {
	numbers, err := a.generations()
	if err != nil {
		return 0, err
	}
	n := 1
	if len(numbers) > 0 {
		n = numbers[0] + 1
	}
	// Base can be below retained history after rollback, or zero after destroy.
	state.PendingGeneration = n
	if err := a.writeState(state); err != nil {
		return 0, err
	}
	if err := os.Symlink(filepath.Join("..", "store", "gen-"+state.ID), filepath.Join(a.generationsDir(), strconv.Itoa(n))); err != nil {
		return 0, fmt.Errorf("activate: link generations/%d: %w", n, err)
	}
	if err := a.pointCurrent(n); err != nil {
		return 0, errors.Join(err, a.removePendingGeneration(state))
	}
	return n, nil
}

func (a *Activator) removeCurrent() error {
	if err := os.Remove(a.currentLink()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("activate: remove current: %w", err)
	}
	return nil
}

// removePendingGeneration leaves legacy journals and unrelated links alone.
func (a *Activator) removePendingGeneration(state State) error {
	n := state.PendingGeneration
	if !state.Journal || n <= 0 || n <= state.Base {
		return nil
	}
	link := filepath.Join(a.generationsDir(), strconv.Itoa(n))
	dst, err := os.Readlink(link)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("activate: read generations/%d: %w", n, err)
	}
	if dst != filepath.Join("..", "store", "gen-"+state.ID) {
		return fmt.Errorf("activate: unexpected target for pending generation %d", n)
	}
	if err := os.Remove(link); err != nil {
		return fmt.Errorf("activate: remove unconfirmed generation %d: %w", n, err)
	}
	return nil
}

// pointCurrent atomically points the current link at generations/<n>.
func (a *Activator) pointCurrent(n int) error {
	tmp := filepath.Join(a.root(), ".current.tmp")
	os.Remove(tmp)
	if err := os.Symlink(filepath.Join("generations", strconv.Itoa(n)), tmp); err != nil {
		return fmt.Errorf("activate: create current link: %w", err)
	}
	if err := os.Rename(tmp, a.currentLink()); err != nil {
		return fmt.Errorf("activate: replace current: %w", err)
	}
	return nil
}

// secretsBackup is the secrets an activation replaced. They live under
// secrets/<tool>.previous until the generation is confirmed.
type secretsBackup struct {
	tools   []string
	changed []string
}

// installSecrets writes the secrets the generation's tools declare. The
// payload is deleted before anything is written, so no secret outlives the
// activation that needed it (A1, A5). The current values are copied aside
// first, so a revert can re-activate the previous generation with its own
// secrets rather than the new ones.
func (a *Activator) installSecrets(t target) (_ *secretsBackup, result error) {
	var backup *secretsBackup
	// Roll back every completed replacement, including errors before Compose starts.
	defer func() {
		if result != nil {
			if e := a.restoreSecrets(backup); e != nil {
				result = &RollbackFailedError{Activation: result, Rollback: e}
			}
		}
	}()
	path := a.PayloadPath()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("activate: read secrets payload: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("activate: delete secrets payload: %w", err)
	}
	var p payload
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("activate: parse secrets payload: %w", err)
	}
	if p.Version != 1 {
		return nil, fmt.Errorf("activate: secrets payload has version %d", p.Version)
	}
	// Validate the whole payload before replacing a single file.
	files := make(map[string]map[string][]byte, len(p.Tools))
	key, err := a.serverKey()
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, tool := range schema.Keys(p.Tools) {
		declaredTool, ok := t.manifest.Tools[tool]
		if !ok {
			return nil, fmt.Errorf("activate: secrets payload names the unknown tool %q", tool)
		}
		declared := make(map[string]bool, len(declaredTool.Secrets))
		for _, name := range declaredTool.Secrets {
			declared[name] = true
		}
		ts := p.Tools[tool]
		content := make(map[string][]byte, len(ts.Secrets)+1)
		for _, name := range schema.Keys(ts.Secrets) {
			if !declared[name] || !safeName(name) || name == "environment" || name == "fingerprints.json" {
				return nil, fmt.Errorf("activate: tool %q does not declare the secret %q", tool, name)
			}
			content[name] = []byte(ts.Secrets[name])
		}
		if len(ts.Environment) > 0 {
			if len(declaredTool.SecretEnvs) > 0 {
				allowedEnvs := make(map[string]bool, len(declaredTool.SecretEnvs))
				for _, envName := range declaredTool.SecretEnvs {
					allowedEnvs[envName] = true
				}
				for _, envName := range schema.Keys(ts.Environment) {
					if !allowedEnvs[envName] {
						return nil, fmt.Errorf("activate: tool %q does not declare the secret environment %q", tool, envName)
					}
				}
			}
			env, err := environmentFile(ts.Environment)
			if err != nil {
				return nil, fmt.Errorf("activate: tool %s: %w", tool, err)
			}
			// The offline Compose file points env_file at this path.
			content["environment"] = env
		}
		fp := Fingerprints(key, ts.Secrets, ts.Environment)
		old, err := readFingerprints(filepath.Join(a.secretsDir(tool), "fingerprints.json"))
		if err != nil {
			return nil, err
		}
		if !maps.Equal(old, fp) {
			changed = append(changed, tool)
		}
		content["fingerprints.json"], err = json.Marshal(fp)
		if err != nil {
			return nil, err
		}
		files[tool] = content
	}
	bk := &secretsBackup{changed: changed}
	backup = bk
	for _, tool := range schema.Keys(files) {
		if err := a.backupSecrets(tool); err != nil {
			return nil, err
		}
		bk.tools = append(bk.tools, tool)
		dir := a.secretsDir(tool)
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
		if err := writeSecretDir(dir); err != nil {
			return nil, err
		}
		for _, name := range schema.Keys(files[tool]) {
			if err := writeFile(filepath.Join(dir, name), files[tool][name], 0o600); err != nil {
				return nil, fmt.Errorf("activate: write secret %s/%s: %w", tool, name, err)
			}
		}
	}
	a.logf("installed secrets for %s", t.id)
	return bk, nil
}

// backupSecrets copies one tool's current secret files aside. An empty copy
// means the tool had no secrets before this activation.
func (a *Activator) backupSecrets(tool string) error {
	final := a.previousSecretsDir(tool)
	// Built aside and renamed, so a crash never leaves a partial copy that
	// recovery would restore from.
	prev := final + ".tmp"
	if err := os.RemoveAll(final); err != nil {
		return fmt.Errorf("activate: clear the previous secrets of %s: %w", tool, err)
	}
	if err := os.RemoveAll(prev); err != nil {
		return fmt.Errorf("activate: clear the previous secrets of %s: %w", tool, err)
	}
	if err := os.MkdirAll(prev, 0o700); err != nil {
		return fmt.Errorf("activate: keep the previous secrets of %s: %w", tool, err)
	}
	dir := a.secretsDir(tool)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(prev, final)
	}
	if err != nil {
		return fmt.Errorf("activate: read the secrets of %s: %w", tool, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !safeName(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return fmt.Errorf("activate: keep the secret %s/%s: %w", tool, entry.Name(), err)
		}
		if err := writeFile(filepath.Join(prev, entry.Name()), data, 0o600); err != nil {
			return fmt.Errorf("activate: keep the secret %s/%s: %w", tool, entry.Name(), err)
		}
	}
	return os.Rename(prev, final)
}

// restoreSecrets puts the values an activation replaced back in place before
// the previous generation is re-activated. A restoration failure is reported
// as rollback_failed rather than claiming the previous state was restored.
func (a *Activator) restoreSecrets(bk *secretsBackup) error {
	if bk == nil {
		return nil
	}
	var result error
	for _, tool := range bk.tools {
		if err := a.restoreToolSecrets(tool); err != nil {
			result = errors.Join(result, fmt.Errorf("restore secrets for %s failed", tool))
		}
	}
	return result
}

func (a *Activator) restoreToolSecrets(tool string) error {
	prev := a.previousSecretsDir(tool)
	entries, err := os.ReadDir(prev)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dir := a.secretsDir(tool)
	kept := make(map[string]bool, len(entries))
	for _, entry := range entries {
		kept[entry.Name()] = true
		data, err := os.ReadFile(filepath.Join(prev, entry.Name()))
		if err != nil {
			return err
		}
		if err := writeSecretDir(dir); err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, entry.Name()), data, 0o600); err != nil {
			return err
		}
	}
	// Drop the files this activation added; the tool did not have them before.
	if current, err := os.ReadDir(dir); err == nil {
		for _, entry := range current {
			if entry.IsDir() || kept[entry.Name()] {
				continue
			}
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	if len(entries) == 0 {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return os.RemoveAll(prev)
}

// discardSecrets drops the copies once the new values are live.
func (a *Activator) discardSecrets(bk *secretsBackup) {
	if bk == nil {
		return
	}
	for _, tool := range bk.tools {
		if err := os.RemoveAll(a.previousSecretsDir(tool)); err != nil {
			a.logf("dropping the previous secrets of %s failed: %v", tool, err)
		}
	}
}

// environmentFile renders VAR=value lines, sorted so the file is stable. A
// value that spans lines would forge another entry, so it is rejected.
func environmentFile(env map[string]string) ([]byte, error) {
	var b bytes.Buffer
	for _, name := range schema.Keys(env) {
		if !envNamePattern.MatchString(name) {
			return nil, fmt.Errorf("invalid environment name %q", name)
		}
		if strings.ContainsAny(env[name], "\r\n\x00") {
			return nil, fmt.Errorf("the value of %s spans lines", name)
		}
		value := env[name]
		if !regexp.MustCompile(`^[A-Za-z0-9_./:+-]*$`).MatchString(value) {
			value = "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$").Replace(value) + "\""
		}
		fmt.Fprintf(&b, "%s=%s\n", name, value)
	}
	return b.Bytes(), nil
}

// envNamePattern is the portable form of an environment variable name.
var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// payload is the file the CLI writes into PayloadPath: only the secrets each
// tool's recipe declares, never a value in an argument list (A1).
type payload struct {
	Version int                   `json:"version"`
	Tools   map[string]toolSecret `json:"tools"`
}

type toolSecret struct {
	Secrets     map[string]string `json:"secrets,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
}

// finish records the end of an activation in state.json.
func (a *Activator) finish(id, status string) {
	a.finishGeneration(id, status, 0)
}

func (a *Activator) finishGeneration(id, status string, generation int) {
	state := State{Request: a.Request, Version: 1, ID: id, Status: status, Generation: generation}
	if status == StatusRollbackFailed {
		// Recovery will retry this transaction, even if current is gone.
		open, err := a.readState()
		if err != nil {
			a.logf("reading the rollback journal failed: %v", err)
			return
		}
		state.Request = open.Request
		state.ID = open.ID
		state.Journal = open.Journal
		state.Base = open.Base
		state.PendingGeneration = open.PendingGeneration
	}
	if err := a.writeState(state); err != nil {
		a.logf("recording status %s failed: %v", status, err)
	}
}

func (a *Activator) writeState(state State) error {
	if err := writeJSON(a.statePath(), state, 0o600); err != nil {
		return fmt.Errorf("activate: write state: %w", err)
	}
	return nil
}

func (a *Activator) readState() (State, error) {
	var state State
	if err := readJSON(a.statePath(), &state); err != nil {
		return State{}, err
	}
	if state.Version != 1 {
		return State{}, fmt.Errorf("activate: state.json has version %d", state.Version)
	}
	return state, nil
}

// clearConfirm discards a confirmation from an earlier activation. It runs
// before state.json announces a new nonce, so a confirmation can only match
// the activation that is actually waiting.
func (a *Activator) clearConfirm() error {
	if a.removeConfirm != nil {
		return a.removeConfirm()
	}
	if err := os.Remove(a.pendingPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("activate: discard stale confirmation: %w", err)
	}
	return nil
}

func (a *Activator) readPending() (pending, error) {
	var p pending
	if err := readJSON(a.pendingPath(), &p); err != nil {
		return pending{}, err
	}
	if p.Version != 1 {
		return pending{}, fmt.Errorf("activate: confirmation has version %d", p.Version)
	}
	return p, nil
}

// ensureRoot creates the layout of TRD 7.1 under the root, mode 0700.
func (a *Activator) ensureRoot() error {
	root := a.root()
	info, err := os.Lstat(root)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(root, 0o700); err != nil {
			return fmt.Errorf("activate: create root: %w", err)
		}
	case err != nil:
		return fmt.Errorf("activate: root: %w", err)
	case info.Mode()&os.ModeSymlink != 0:
		return fmt.Errorf("activate: root %s is a symlink", root)
	case !info.IsDir():
		return fmt.Errorf("activate: root %s is not a directory", root)
	}
	for _, name := range []string{"store", "generations", "secrets", "log", "post-install"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			return fmt.Errorf("activate: %w", err)
		}
	}
	return nil
}

func (a *Activator) root() string {
	if a.Root == "" {
		return DefaultRoot
	}
	return a.Root
}

func (a *Activator) clock() Clock {
	if a.Clock == nil {
		return systemClock{}
	}
	return a.Clock
}

func (a *Activator) confirmTimeout() time.Duration {
	if a.ConfirmTimeout <= 0 {
		return DefaultConfirmTimeout
	}
	return a.ConfirmTimeout
}

func (a *Activator) pollInterval() time.Duration {
	if a.PollInterval <= 0 {
		return DefaultPollInterval
	}
	return a.PollInterval
}

func (a *Activator) retryInterval() time.Duration {
	if a.RetryInterval <= 0 {
		return DefaultRetryInterval
	}
	return a.RetryInterval
}

func (a *Activator) generationsDir() string { return filepath.Join(a.root(), "generations") }
func (a *Activator) currentLink() string    { return filepath.Join(a.root(), "current") }
func (a *Activator) secretsDir(tool string) string {
	return filepath.Join(a.root(), "secrets", tool)
}

// previousSecretsDir holds one tool's secrets as they were before the current
// activation, until that activation is confirmed or reverted.
func (a *Activator) previousSecretsDir(tool string) string {
	return filepath.Join(a.root(), "secrets", tool+".previous")
}
func (a *Activator) statePath() string { return filepath.Join(a.root(), "state.json") }
func (a *Activator) pendingPath() string {
	return filepath.Join(a.root(), "confirm")
}

// newNonce is the random value that ties a confirmation to one activation.
func newNonce() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("activate: random nonce: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// systemClock is the real clock.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// writeSecretDir creates one tool's secrets directory.
func writeSecretDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("activate: create %s: %w", dir, err)
	}
	return nil
}

// writeFile atomically replaces path with data at mode.
func writeFile(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return nil
}

// writeJSON atomically replaces path with the canonical encoding: two-space
// indent, sorted keys and one trailing newline.
func writeJSON(path string, value any, mode os.FileMode) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, append(data, '\n'), mode)
}

// readJSON parses a file, rejecting unknown fields and trailing data.
func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		return fmt.Errorf("activate: parse %s: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("activate: parse %s: trailing data", path)
	}
	return nil
}
