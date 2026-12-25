package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/deploy"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/plan"
	"github.com/Haze-dev1/Olympus/internal/schema"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

type savedPlan struct {
	Version      int                          `json:"version"`
	Generation   string                       `json:"generation"`
	Current      string                       `json:"current"`
	Server       string                       `json:"server"`
	Fingerprints map[string]map[string]string `json:"fingerprints"`
	// Baseline is what the server held when the plan was approved.
	Baseline map[string]map[string]string `json:"baseline"`
}

func ask(prompt string, stderr io.Writer) bool {
	fmt.Fprint(stderr, prompt+" [y/N] ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return err == nil && strings.EqualFold(strings.TrimSpace(line), "y")
}

// warnDevActivator warns the operator when running a development build without
// embedded checksums unless the -unsafe-dev-activator flag was already supplied.
func warnDevActivator(stderr io.Writer, unsafeDevActivator bool) {
	if eval.Version == eval.DevelopmentVersion && !unsafeDevActivator && (deploy.ExpectedChecksum("amd64") == "" || deploy.ExpectedChecksum("arm64") == "") {
		fmt.Fprintln(stderr, "Warning: development build; unsigned activators require -unsafe-dev-activator")
	}
}

func recoveryRequired(statusJSON []byte) (bool, error) {
	var status activate.StatusResult
	if len(statusJSON) > 0 && json.Unmarshal(statusJSON, &status) != nil {
		return false, errors.New("invalid server status")
	}
	return status.RecoveryRequired, nil
}

func manageGeneration(command string, in eval.Inputs, g *generation.Generation, file, known, activator, saved, output string, yes, detailed, unsafeDevActivator bool, out, stderr io.Writer) int {
	if err := deploy.CheckReleaseBuild(eval.Version); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	warnDevActivator(stderr, unsafeDevActivator)
	secrets, err := toolSecrets(in, file)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	cfg, err := connectionConfig(in.Stack, known, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	c, err := deploy.Dial(cfg, eval.Version)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer c.Conn.Close()
	c.UnsafeDevActivator = unsafeDevActivator
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if err = c.UseServer(ctx); err != nil {
		return fail(err)
	}
	preflight, err := c.Preflight(ctx, preflightRequest(in))
	if err != nil {
		return fail(err)
	}
	current, actual, err := plan.ReadCurrent(ctx, c.Conn, cfg.User == "root")
	if err != nil {
		return fail(err)
	}
	names := schema.Keys(secrets)
	key, previous, err := c.SecretState(ctx, names, current.ID != "")
	if err != nil {
		return fail(err)
	}
	fingerprints := map[string]map[string]string{}
	changed := map[string]bool{}
	for name, ts := range secrets {
		if len(key) == 0 {
			// A first-server plan must not persist a publicly keyed secret hash.
			// The initial apply reads current values; there is no old secret to compare.
			fingerprints[name] = nil
			changed[name] = len(ts.Secrets) > 0 || len(ts.Environment) > 0
			continue
		}
		fp := activate.Fingerprints(key, ts.Secrets, ts.Environment)
		fingerprints[name] = fp
		changed[name] = !reflect.DeepEqual(fp, previous[name]) && (len(fp) > 0 || len(previous[name]) > 0)
	}
	snapshot := savedPlan{Version: 1, Generation: g.Manifest.ID, Current: current.ID, Server: cfg.User + "@" + cfg.Host, Fingerprints: fingerprints, Baseline: previous}
	if saved != "" {
		b, e := stack.ReadLimited(saved)
		if e != nil {
			return fail(errors.New("cannot read saved plan"))
		}
		var expected savedPlan
		if json.Unmarshal(b, &expected) != nil || !reflect.DeepEqual(expected, snapshot) {
			return fail(errors.New("saved plan is stale: generation, server current or secrets changed; run olym plan"))
		}
	}
	// Semantic reads are optional. Compare still reports every changed path.
	changedFiles := plan.ChangedFiles(g.Manifest, current)
	var curFiles map[string]map[string][]byte
	if len(changedFiles) > 0 && c.VerifyActivator(ctx, activator) == nil {
		curFiles = plan.ReadCurrentFiles(ctx, c.ReadConfig, current, changedFiles)
	}
	wantFiles := plan.ToolFiles(g)
	diff := plan.Compare(g.Manifest, current, actual, plan.FileContents{Want: wantFiles, Current: curFiles})
	diff.SecretChanges(changed)
	fmt.Fprintf(out, "Plan: stack %q → %s\n", file, snapshot.Server)
	diff.Print(out)
	for _, warning := range append(preflight.Warnings, loginWarnings(in)...) {
		fmt.Fprintln(out, "Warning:", warning)
	}
	if command == "plan" {
		if output != "" {
			b, e := json.MarshalIndent(snapshot, "", "  ")
			if e != nil {
				return fail(e)
			}
			if e = os.WriteFile(output, append(b, '\n'), 0600); e != nil {
				return fail(errors.New("cannot write saved plan"))
			}
			fmt.Fprintln(out, "Saved plan to", output)
		}
		if detailed && len(diff.Changes) > 0 {
			return 2
		}
		return 0
	}
	// A new CLI version has to install its activator even when no tool changes.
	if len(diff.Changes) == 0 && current.Olym == g.Manifest.Olym {
		b, e := c.Status(ctx, activator)
		needsRecovery, statusErr := recoveryRequired(b)
		if e == nil && statusErr == nil && !needsRecovery {
			fmt.Fprintln(out, "No changes.")
			return 0
		}
	}
	if !yes && !ask("Apply these changes?", stderr) {
		fmt.Fprintln(out, "Cancelled.")
		return 1
	}
	for name := range g.Manifest.Tools {
		if !strings.Contains(in.Images[name], "@sha256:") {
			return fail(errors.New("apply requires digest-pinned images; run olym check or olym update"))
		}
	}
	if err = c.PrepareServer(ctx); err != nil {
		return fail(err)
	}
	if err = c.UploadGeneration(ctx, g); err != nil {
		return fail(err)
	}
	if err = c.UploadActivator(ctx, activator); err != nil {
		return fail(err)
	}
	if err = c.SendSecrets(ctx, g.Manifest, secrets); err != nil {
		return fail(err)
	}
	c.ExpectedCurrent = &snapshot.Current
	c.ConfirmTimeout = in.Stack.Server.ConfirmTimeout
	code, err := c.Activate(ctx, g.Manifest.ID)
	if err != nil {
		fmt.Fprintln(stderr, err)
	} else {
		fmt.Fprintln(out, "Applied", g.Manifest.ID)
	}
	return code
}

func serverCommand(command string, s *stack.Stack, known, activator string, keep int, data, jsonOutput, unsafeDevActivator bool, out, stderr io.Writer) int {
	if err := deploy.CheckReleaseBuild(eval.Version); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	warnDevActivator(stderr, unsafeDevActivator)
	prompt := "Destroy Olympus containers? Project volumes and server data will be kept."
	if data {
		prompt = "Destroy Olympus containers and permanently delete all project volumes and server data?"
	}
	if command == "destroy" && !ask(prompt, stderr) {
		fmt.Fprintln(out, "Cancelled.")
		return 1
	}
	cfg, err := connectionConfig(s, known, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	c, err := deploy.Dial(cfg, eval.Version)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer c.Conn.Close()
	c.UnsafeDevActivator = unsafeDevActivator
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	fail := func(e error) int { fmt.Fprintln(stderr, e); return deploy.ExitCode(e) }
	if err = c.UseServer(ctx); err != nil {
		return fail(err)
	}
	if command == "status" {
		b, e := c.Status(ctx, activator)
		if e != nil {
			return fail(e)
		}
		result := activate.StatusResult{Tools: []activate.ToolStatus{}}
		if b != nil && json.Unmarshal(b, &result) != nil {
			return fail(errors.New("invalid server status"))
		}
		if jsonOutput {
			if err := json.NewEncoder(out).Encode(result); err != nil {
				return fail(err)
			}
		} else if result.Interrupted != nil {
			fmt.Fprintln(out, result.Interrupted.Message)
		} else if len(result.Tools) == 0 {
			fmt.Fprintln(out, "No tools deployed.")
		} else {
			for _, r := range result.Tools {
				fmt.Fprintf(out, "%s\t%s\t%s\t%s\tgeneration %d\n", r.Name, r.State, r.Health, r.Image, r.Generation)
			}
		}
		return 0
	}
	if err = c.EnsureDirs(ctx); err != nil {
		return fail(err)
	}
	if err = c.UploadActivator(ctx, activator); err != nil {
		return fail(err)
	}
	c.ConfirmTimeout = s.Server.ConfirmTimeout
	switch command {
	case "rollback":
		code, e := c.Rollback(ctx)
		if code == 1 {
			// The detached activator returns only an exit code.
			if missing := c.CheckRollback(ctx); missing != nil {
				e = missing
			}
		}
		if e != nil {
			fmt.Fprintln(stderr, e)
		} else {
			fmt.Fprintln(out, "Rolled back.")
		}
		return code
	case "gc":
		if keep == 0 {
			keep = s.Server.Keep
		}
		if keep == 0 {
			keep = activate.DefaultKeep
		}
		b, e := c.GC(ctx, keep)
		if e != nil {
			return fail(e)
		}
		if _, err = out.Write(b); err != nil {
			return fail(err)
		}
	case "destroy":
		volumes, e := c.Destroy(ctx, data)
		if e != nil {
			return fail(e)
		}
		fmt.Fprintln(out, destroyedMessage(data, volumes))
	}
	return 0
}

// destroyedMessage says what destroy removed and names the volumes it kept.
func destroyedMessage(data bool, volumes []string) string {
	switch {
	case data:
		return "Destroyed Olympus, including project volumes and server data."
	case volumes == nil:
		return "Destroyed Olympus containers. Project volumes and /var/lib/olympus were kept, but the volumes could not be listed."
	case len(volumes) == 0:
		return "Destroyed Olympus containers. /var/lib/olympus was kept; there are no project volumes."
	}
	return "Destroyed Olympus containers. /var/lib/olympus and these project volumes were kept:\n  " + strings.Join(volumes, "\n  ")
}
