package activate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Haze-dev1/Olympus/internal/generation"
)

// checkFunc adapts a function to HealthChecker.
type checkFunc func(ctx context.Context, tool string) error

func (f checkFunc) Check(ctx context.Context, _, tool string, _ Health) error { return f(ctx, tool) }

func healthTarget(tools ...string) target {
	t := target{id: "generation", dir: "/store", manifest: generation.Manifest{Tools: map[string]generation.Tool{}}}
	for _, name := range tools {
		t.manifest.Tools[name] = tool()
	}
	return t
}

func TestHealthyRejectsInvalidSpecsBeforeChecking(t *testing.T) {
	valid := Health{Command: []string{"ready"}}
	for _, tc := range []struct {
		name string
		last Health
	}{
		{name: "no check", last: Health{}},
		{name: "both checks", last: Health{HTTP: &HTTPCheck{Port: 80}, Command: []string{"ready"}}},
		{name: "negative timeout", last: Health{Command: []string{"ready"}, Timeout: -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.health["generation"] = map[string]Health{"a": valid, "b": valid, "z": tc.last}
			err := f.healthy(t.Context(), healthTarget("a", "b", "z"))
			if err == nil || !strings.Contains(err.Error(), `"z"`) {
				t.Errorf("got %v, want an error naming z", err)
			}
			if len(f.checker.calls) != 0 {
				t.Errorf("checked %v before rejecting the generation", f.checker.calls)
			}
		})
	}
}

func TestHealthyCancelsSiblingsOnFirstFailure(t *testing.T) {
	f := newFixture(t)
	f.health["generation"] = map[string]Health{
		"bad":   {Command: []string{"ready"}, Timeout: time.Millisecond},
		"slow":  {Command: []string{"ready"}, Timeout: time.Hour},
		"slow2": {Command: []string{"ready"}, Timeout: time.Hour},
	}
	var cancelled atomic.Int32
	f.Checker = checkFunc(func(ctx context.Context, tool string) error {
		if tool == "bad" {
			return errors.New("connection refused")
		}
		<-ctx.Done()
		cancelled.Add(1)
		return ctx.Err()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	err := f.healthy(ctx, healthTarget("bad", "slow", "slow2"))
	if err == nil || !strings.Contains(err.Error(), "(bad)") || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("got %v, want the failure of bad", err)
	}
	if ctx.Err() != nil {
		t.Error("siblings ran until the caller's deadline")
	}
	if got := cancelled.Load(); got != 2 {
		t.Errorf("%d siblings had stopped on return, want 2", got)
	}
}

// countingHealth records how often the manifest's checks are loaded.
type countingHealth struct {
	checks map[string]Health
	loads  int
}

func (h *countingHealth) Health(string) (map[string]Health, error) {
	h.loads++
	return h.checks, nil
}

func TestToolStatusProbesConcurrently(t *testing.T) {
	bin := t.TempDir()
	rows := `{"Service":"d","State":"running","Image":"i"}
{"Service":"b","State":"running","Image":"i"}
{"Service":"a","State":"running","Image":"i","RunningFor":"6 seconds ago"}
{"Service":"c","State":"exited","Image":"i"}
{"Service":"e","State":"running","Image":"i"}
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\ncat <<'ROWS'\n"+rows+"ROWS\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	f := newFixture(t)
	check := Health{Command: []string{"ready"}}
	source := &countingHealth{checks: map[string]Health{"a": check, "b": check, "c": check, "d": check}}
	f.Health = source
	// Every probe waits for the other two, so a sequential run times out.
	var started sync.WaitGroup
	started.Add(3)
	f.Checker = checkFunc(func(ctx context.Context, tool string) error {
		started.Done()
		all := make(chan struct{})
		go func() { started.Wait(); close(all) }()
		select {
		case <-all:
		case <-ctx.Done():
			t.Errorf("probe of %s ran alone", tool)
		}
		if tool == "b" {
			return errors.New("not ready")
		}
		return nil
	})
	got, err := f.toolStatus(t.Context(), healthTarget("e", "d", "c", "b", "a"), 7)
	if err != nil {
		t.Fatal(err)
	}
	var summary []string
	for _, s := range got {
		summary = append(summary, s.Name+"="+s.Health)
	}
	if got, want := strings.Join(summary, " "), "a=healthy b=unhealthy c=none d=healthy e=none"; got != want {
		t.Errorf("status is %q, want %q", got, want)
	}
	if got[0].Uptime != "6 seconds" {
		t.Errorf("got uptime %q, want %q", got[0].Uptime, "6 seconds")
	}
	if source.loads != 1 {
		t.Errorf("loaded health checks %d times, want 1", source.loads)
	}
}
