package activate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ToolStatus describes a tool in the confirmed generation.
type ToolStatus struct {
	Name       string `json:"name"`
	State      string `json:"state"`
	Health     string `json:"health"`
	Image      string `json:"image"`
	Generation int    `json:"generation"`
}

// StatusResult reports either the current tools or an interrupted activation.
type StatusResult struct {
	Tools            []ToolStatus           `json:"tools"`
	Interrupted      *InterruptedActivation `json:"interrupted_activation,omitempty"`
	RecoveryRequired bool                   `json:"recovery_required,omitempty"`
}

// InterruptedActivation describes an unconfirmed journal that needs recovery.
type InterruptedActivation struct {
	Phase   string `json:"phase"`
	Message string `json:"message"`
}

// Status inspects the activation journal and current tools without recovering or writing state.
func (a *Activator) Status(ctx context.Context) (StatusResult, error) {
	result := StatusResult{Tools: []ToolStatus{}}
	state, err := a.readState()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	t, n, current, err := a.current()
	if err != nil {
		return result, err
	}
	if state.unfinished() && !state.committed(current, n) {
		result.RecoveryRequired = true
		expired := !state.Deadline.IsZero() && !a.clock().Now().Before(state.Deadline)
		held, err := a.activationLockHeld()
		if err != nil {
			return result, err
		}
		if expired || !held {
			// The running containers may belong to the candidate, not current.
			result.Interrupted = &InterruptedActivation{
				Phase: state.Status,
				Message: "Activation interrupted before confirmation (" + state.Status + "). " +
					"The next server write command (for example, olym gc) will revert it if it is still unfinished.",
			}
			return result, nil
		}
	}
	if !current {
		return result, nil
	}
	result.Tools, err = a.toolStatus(ctx, t, n)
	return result, err
}

func (a *Activator) toolStatus(ctx context.Context, t target, n int) ([]ToolStatus, error) {
	//nolint:gosec // G204: arguments are fixed strings and sanitized paths, no shell interpolation (A2)
	cmd := exec.CommandContext(ctx, "docker", "compose", "-p", Project, "-f", t.composeFile(), "ps", "--all", "--format", "json")
	b, err := cmd.Output()
	if err != nil {
		return nil, errors.New("status: cannot read Compose state")
	}
	type row struct{ Service, State, Health, Image string }
	var rows []row
	if len(bytes.TrimSpace(b)) > 0 && bytes.TrimSpace(b)[0] == '[' {
		err = json.Unmarshal(b, &rows)
	} else {
		d := json.NewDecoder(bytes.NewReader(b))
		for {
			var r row
			e := d.Decode(&r)
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				err = e
				break
			}
			rows = append(rows, r)
		}
	}
	if err != nil {
		return nil, errors.New("status: invalid Compose state")
	}
	names := []string{}
	for name := range t.manifest.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	result := []ToolStatus{}
	var running []int
	for _, name := range names {
		s := ToolStatus{Name: name, State: "missing", Health: "none", Image: t.manifest.Tools[name].Image, Generation: n}
		for _, r := range rows {
			if r.Service == name {
				s.State = r.State
				if r.Health != "" {
					s.Health = r.Health
				}
				s.Image = r.Image
			}
		}
		if s.State == "running" {
			running = append(running, len(result))
		}
		result = append(result, s)
	}
	if len(running) == 0 || a.Health == nil || a.Checker == nil {
		return result, nil
	}
	checks, err := a.Health.Health(t.id)
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	for _, i := range running {
		s := &result[i]
		check, ok := checks[s.Name]
		if !ok {
			continue
		}
		wg.Go(func() {
			healthCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			s.Health = "healthy"
			if a.Checker.Check(healthCtx, t.composeFile(), s.Name, check) != nil {
				s.Health = "unhealthy"
			}
		})
	}
	wg.Wait()
	return result, nil
}

// ProjectVolumes lists the project's volumes by name, including those of tools
// removed in older generations (A11). It is empty, not nil, when there are none.
func ProjectVolumes(ctx context.Context) ([]string, error) {
	b, err := exec.CommandContext(ctx, "docker", "volume", "ls", "--filter", "label=com.docker.compose.project="+Project, "--format", "{{.Name}}").Output()
	if err != nil {
		return nil, errors.New("destroy: cannot list project volumes")
	}
	names := strings.Fields(string(b))
	sort.Strings(names)
	return names, nil
}

// Destroy takes the same lock as activation and limits Docker deletion to the project.
func (a *Activator) Destroy(ctx context.Context, data bool) error {
	if err := a.ensureRoot(); err != nil {
		return err
	}
	lock, err := a.lock("destroy")
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := a.recoverInterrupted(ctx); err != nil {
		// An unreadable current generation can block journal recovery. Only
		// explicit data deletion may abandon it and its pending secret backup.
		if _, _, _, currentErr := a.current(); !data || currentErr == nil {
			return err
		}
	}
	if err := a.destroyProject(ctx, data); err != nil {
		return err
	}
	if data {
		if filepath.Clean(a.root()) == "/" {
			return fmt.Errorf("destroy: invalid root")
		}
		// The lock file stays: removing it would let another run lock a new one
		// while this one is still deleting.
		entries, err := os.ReadDir(a.root())
		if err != nil {
			return fmt.Errorf("destroy: %w", err)
		}
		for _, entry := range entries {
			if entry.Name() == "lock" {
				continue
			}
			if err := os.RemoveAll(filepath.Join(a.root(), entry.Name())); err != nil {
				return fmt.Errorf("destroy: %w", err)
			}
		}
		return nil
	}
	// Nothing is deployed now, so the next apply must start it all again.
	// Numbered generations and the store stay.
	if err := os.Remove(a.currentLink()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("destroy: %w", err)
	}
	return nil
}

// destroyProject removes Docker resources before any local state is deleted.
func (a *Activator) destroyProject(ctx context.Context, data bool) error {
	t, _, ok, err := a.current()
	if err != nil || !ok {
		down, supported := a.Runner.(interface{ DownProject(context.Context) error })
		if !supported {
			return errors.New("destroy: project cleanup unavailable")
		}
		if downErr := down.DownProject(ctx); downErr != nil {
			// A newly provisioned host may never have had Docker installed.
			// Never ignore a daemon failure or skip cleanup of a known deployment.
			if err == nil && errors.Is(downErr, exec.ErrNotFound) {
				_, stateErr := os.Lstat(a.statePath())
				numbers, listErr := a.generations()
				if errors.Is(stateErr, os.ErrNotExist) && listErr == nil && len(numbers) == 0 {
					return nil
				}
			}
			return downErr
		}
	} else if data {
		//nolint:gosec // G204: arguments are fixed strings and sanitized paths, no shell interpolation (A2)
		cmd := exec.CommandContext(ctx, "docker", "compose", "-p", Project, "-f", t.composeFile(), "down", "--volumes", "--remove-orphans")
		if cmd.Run() != nil {
			return errors.New("destroy: Compose down failed")
		}
	} else {
		return a.Runner.Down(ctx, t.composeFile())
	}
	if data {
		// Include volumes of tools removed in older generations, but never touch
		// volumes outside the Olympus project.
		names, err := ProjectVolumes(ctx)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			args := append([]string{"volume", "rm", "--"}, names...)
			if exec.CommandContext(ctx, "docker", args...).Run() != nil {
				return errors.New("destroy: cannot delete project volumes")
			}
		}
	}
	return nil
}
