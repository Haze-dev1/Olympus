package activate

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/generation"
)

// A reboot or kill leaves the new secrets and containers in place while current
// still names the old generation. The next command must put them back.
func TestInterruptedActivationIsReverted(t *testing.T) {
	f := newFixture(t)
	tools := map[string]generation.Tool{"demo": tool("key")}
	first := f.addGeneration(t, "first", tools, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"demo":{"secrets":{"key":"old"}}}}`)
	f.activate(t, first)

	second := f.addGeneration(t, "second", tools, "services: {}\n")
	loaded, err := f.load(second)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.begin(second); err != nil {
		t.Fatal(err)
	}
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"demo":{"secrets":{"key":"new"}}}}`)
	if _, err := f.installSecrets(loaded); err != nil {
		t.Fatal(err)
	}
	// The process dies here.

	if _, err := f.GC(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(f.secretsDir("demo"), "key"))
	if err != nil || string(got) != "old" {
		t.Fatalf("secret was not restored: %q %v", got, err)
	}
	if state := f.mustState(t); state.Status != StatusRolledBack {
		t.Fatalf("status %s", state.Status)
	}
}

// destroy keeps data, so the next apply has to see that nothing is deployed.
func TestDestroyForgetsTheCurrentGeneration(t *testing.T) {
	f := newFixture(t)
	f.activate(t, f.addGeneration(t, "first", map[string]generation.Tool{"demo": tool()}, "services: {}\n"))
	if err := f.Destroy(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := f.current(); ok || err != nil {
		t.Fatalf("current survived destroy: %v %v", ok, err)
	}
}

// A rollback must not hand an older generation a secret it never declared.
func TestRollbackRefusesDifferentSecrets(t *testing.T) {
	f := newFixture(t)
	f.activate(t, f.addGeneration(t, "first", map[string]generation.Tool{"demo": tool()}, "services: {}\n"))
	second := f.addGeneration(t, "second", map[string]generation.Tool{"demo": tool("key")}, "services: {}\n")
	writePayload(t, f.PayloadPath(), `{"version":1,"tools":{"demo":{"secrets":{"key":"v"}}}}`)
	f.activate(t, second)
	if err := f.Rollback(context.Background()); err == nil {
		t.Fatal("rolled back across a secret change")
	}
}

// A journal written before Base existed must be reverted, not taken as committed.
func TestLegacyJournalIsReverted(t *testing.T) {
	f := newFixture(t)
	first := f.addGeneration(t, "first", map[string]generation.Tool{"demo": tool()}, "services: {}\n")
	f.activate(t, first)
	second := f.addGeneration(t, "second", map[string]generation.Tool{"demo": tool()}, "services: {}\n")
	if err := f.writeState(State{Version: 1, ID: second, Status: StatusAwaiting}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.GC(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	if state := f.mustState(t); state.Status != StatusRolledBack {
		t.Fatalf("status %s", state.Status)
	}
}

// Recovery and destroy still work when the interrupted candidate is damaged.
func TestRecoveryWithoutCandidateFiles(t *testing.T) {
	f := newFixture(t)
	f.activate(t, f.addGeneration(t, "first", map[string]generation.Tool{"demo": tool()}, "services: {}\n"))
	second := f.addGeneration(t, "second", map[string]generation.Tool{"demo": tool()}, "services: {}\n")
	if err := f.begin(second); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.Root, "store", "gen-"+second, "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := f.Destroy(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}
