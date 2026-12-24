package activate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatusInterruptedActivation(t *testing.T) {
	for _, tc := range []struct {
		name, phase string
		locked      bool
		deadline    time.Duration
		interrupted bool
	}{
		{name: "no journal"},
		{name: "terminal journal", phase: StatusRolledBack},
		{name: "live activation", phase: StatusActivating, locked: true},
		{name: "live confirmation window", phase: StatusAwaiting, locked: true, deadline: time.Minute},
		{name: "expired confirmation window", phase: StatusAwaiting, locked: true, deadline: -time.Second, interrupted: true},
		{name: "abandoned activation", phase: StatusActivating, interrupted: true},
		{name: "rollback failed", phase: StatusRollbackFailed, interrupted: true},
		{name: "abandoned confirmation window", phase: StatusAwaiting, deadline: time.Minute, interrupted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			state := State{Version: 1, Status: tc.phase, Journal: true}
			if tc.deadline != 0 {
				state.Deadline = f.clock.Now().Add(tc.deadline)
			}
			if tc.phase != "" {
				if err := f.writeState(state); err != nil {
					t.Fatal(err)
				}
			}
			if tc.locked {
				l, err := f.lock("activate")
				if err != nil {
					t.Fatal(err)
				}
				defer l.Close()
			}
			result, err := f.Status(t.Context())
			if err != nil || (result.Interrupted != nil) != tc.interrupted {
				t.Fatalf("status got %+v, error %v; want interrupted=%t", result, err, tc.interrupted)
			}
			if result.Interrupted != nil && (result.Interrupted.Phase != tc.phase || !strings.Contains(result.Interrupted.Message, "will revert")) {
				t.Errorf("interruption got %+v, want phase %q and recovery guidance", result.Interrupted, tc.phase)
			}
			wantRecovery := tc.phase == StatusActivating || tc.phase == StatusAwaiting || tc.phase == StatusRollbackFailed
			if result.RecoveryRequired != wantRecovery {
				t.Errorf("recovery_required = %t, want %t", result.RecoveryRequired, wantRecovery)
			}
			if tc.phase != "" && f.mustState(t) != state {
				t.Error("status changed the journal")
			}
			if !tc.locked {
				if _, err := os.Stat(filepath.Join(f.Root, "lock")); !os.IsNotExist(err) {
					t.Errorf("stat lock got %v, want no lock file", err)
				}
			}
		})
	}
}
