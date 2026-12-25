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
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/deploy"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/plan"
	"github.com/Haze-dev1/Olympus/internal/remote"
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

// isSignedReleaseBuild reports whether this binary is a release build with
// embedded Linux activator checksums for both supported architectures.
func isSignedReleaseBuild() bool {
	return eval.Version != eval.DevelopmentVersion && deploy.ExpectedChecksum("amd64") != "" && deploy.ExpectedChecksum("arm64") != ""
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
		c.ExpectedBaseline, err = activate.BaselineDigest(snapshot.Baseline)
		if err != nil {
			return fail(err)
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
	enrichPlanDetails(&diff, in)
	fmt.Fprintf(out, "Plan: stack %q → %s\n", file, snapshot.Server)
	diff.Print(out)
	if preflight.DockerMissing {
		fmt.Fprintln(out, "Note: Docker / Compose is not installed on the server; olym apply will install it.")
	}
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
	c.Progress = func(msg string) { fmt.Fprintln(stderr, msg) }
	started := time.Now()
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
		elapsed := formatElapsed(time.Since(started))
		if gen := c.LastGeneration(); gen > 0 {
			fmt.Fprintf(out, "Applied generation %d (%s) in %s.\n", gen, shortID(g.Manifest.ID), elapsed)
		} else {
			fmt.Fprintf(out, "Applied %s in %s.\n", g.Manifest.ID, elapsed)
		}
		if b, e := c.Status(ctx, activator); e == nil && len(b) > 0 {
			var status activate.StatusResult
			if json.Unmarshal(b, &status) == nil && len(status.Tools) > 0 {
				fmt.Fprintln(out)
				printStatusTable(out, status.Tools, in.Stack, known)
			}
		}
	}
	return code
}

func serverCommand(command string, s *stack.Stack, known, activator string, keep int, yes, data, jsonOutput, unsafeDevActivator bool, out, stderr io.Writer) int {
	if err := deploy.CheckReleaseBuild(eval.Version); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	warnDevActivator(stderr, unsafeDevActivator)
	if command == "destroy" {
		prompt := "Destroy Olympus containers? Project volumes and server data will be kept."
		if data {
			prompt = "Destroy Olympus containers and permanently delete all project volumes and server data?"
		}
		if !yes && !ask(prompt, stderr) {
			fmt.Fprintln(out, "Cancelled.")
			return 1
		}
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
		} else {
			printStatusResult(out, result, s, known)
		}
		return 0
	}
	if command == "rollback" {
		if !yes {
			current, target := c.RollbackTarget(ctx)
			if !ask(rollbackPrompt(current, target), stderr) {
				fmt.Fprintln(out, "Cancelled.")
				return 1
			}
			c.ExpectedRollback = activate.RollbackPair{Current: current, Target: target}
		}
		c.Progress = func(msg string) { fmt.Fprintln(stderr, msg) }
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
		if code == 1 && !errors.Is(e, activate.ErrRollbackChanged) {
			// The detached activator returns only an exit code.
			if reason := c.CheckRollback(ctx); reason != nil {
				e = reason
			}
		}
		if e != nil {
			fmt.Fprintln(stderr, e)
		} else {
			if gen := c.LastGeneration(); gen > 0 {
				fmt.Fprintf(out, "Rolled back to generation %d.\n", gen)
			} else {
				fmt.Fprintln(out, "Rolled back.")
			}
			fmt.Fprintln(out, "Note: secret values are not versioned per generation; current secrets remain active (update .env and run olym apply to revert rotated secrets).")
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
		if err := printGCResult(out, b, keep, jsonOutput); err != nil {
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

// rollbackPrompt names both generations when the server reported them.
func rollbackPrompt(current, target int) string {
	question := "Roll back to the previous generation?"
	if target > 0 {
		question = fmt.Sprintf("Roll back from generation %d to generation %d?", current, target)
	}
	return question + " (Secret values are not versioned and stay unchanged.)"
}

// destroyedMessage says what destroy removed and names the volumes it kept.
func destroyedMessage(data bool, volumes []string) string {
	switch {
	case data:
		return "Destroyed Olympus, including project volumes and server data. Pulled Docker images remain in the local Docker cache (run docker image prune on the server to reclaim disk space)."
	case volumes == nil:
		return "Destroyed Olympus containers. Project volumes and /var/lib/olympus were kept, but the volumes could not be listed."
	case len(volumes) == 0:
		return "Destroyed Olympus containers. /var/lib/olympus was kept; there are no project volumes."
	}
	return "Destroyed Olympus containers. /var/lib/olympus and these project volumes were kept:\n  " + strings.Join(volumes, "\n  ")
}

func shortID(id string) string {
	if strings.HasPrefix(id, "sha256-") && len(id) > len("sha256-")+12 {
		return id[:len("sha256-")+12]
	}
	return id
}

func formatElapsed(d time.Duration) string {
	if d < 10*time.Second {
		return d.Round(100 * time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

func enrichPlanDetails(diff *plan.Diff, in eval.Inputs) {
	tools := in.Stack.Tools()
	for i := range diff.Changes {
		ch := &diff.Changes[i]
		if ch.Kind != "+" {
			continue
		}
		tool, ok := tools[ch.Name]
		if !ok {
			continue
		}
		r := in.Recipes[tool.Recipe]
		var parts []string
		if r != nil {
			public := map[int]bool{}
			for _, p := range tool.Ports.Public {
				public[p] = true
			}
			for _, p := range r.Ports {
				if public[p] {
					parts = append(parts, fmt.Sprintf("0.0.0.0:%d public", p))
				} else {
					parts = append(parts, fmt.Sprintf("127.0.0.1:%d", p))
				}
			}
		}
		if n := len(tool.MCPs); n == 1 {
			parts = append(parts, "1 MCP")
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%d MCPs", n))
		}
		skillCount := 0
		switch v := tool.Skills.(type) {
		case string:
			if v == "all" {
				skillCount = len(in.Stack.Skills)
			}
		case []any:
			skillCount = len(v)
		}
		if skillCount == 1 {
			parts = append(parts, "1 skill")
		} else if skillCount > 1 {
			parts = append(parts, fmt.Sprintf("%d skills", skillCount))
		}
		parts = append(parts, schema.Keys(tool.Channels)...)
		ch.Detail = strings.Join(parts, ", ")
	}
}

func printStatusResult(out io.Writer, result activate.StatusResult, s *stack.Stack, known string) {
	if result.InProgress != "" {
		fmt.Fprintln(out, result.InProgress)
		if len(result.Tools) == 0 {
			return
		}
		fmt.Fprintln(out)
	}
	if result.Interrupted != nil {
		fmt.Fprintln(out, result.Interrupted.Message)
		return
	}
	if len(result.Tools) == 0 {
		fmt.Fprintln(out, "No tools deployed.")
		return
	}
	printStatusTable(out, result.Tools, s, known)
}

func printStatusTable(out io.Writer, tools []activate.ToolStatus, s *stack.Stack, known string) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TOOL\tSTATE\tHEALTH\tUPTIME\tPORTS\tGEN")
	for _, r := range tools {
		uptime := r.Uptime
		if uptime == "" {
			uptime = "-"
		}
		ports := "-"
		if len(r.Ports) > 0 {
			ports = strings.Join(r.Ports, ", ")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\n", r.Name, r.State, r.Health, uptime, ports, r.Generation)
	}
	_ = tw.Flush()
	if s == nil || s.Server.Host == "" {
		return
	}
	sshBase, destination := sshBaseCommand(s, known)
	var connects []string
	for _, r := range tools {
		for _, p := range r.Ports {
			host, port, _ := strings.Cut(p, ":")
			hostPort, err := strconv.ParseUint(port, 10, 16)
			if err != nil || hostPort == 0 {
				continue
			}
			switch host {
			case "127.0.0.1":
				connects = append(connects, fmt.Sprintf("  %-10s %s -L %d:127.0.0.1:%d %s  (then open http://127.0.0.1:%d)", r.Name, sshBase, hostPort, hostPort, destination, hostPort))
			case "0.0.0.0":
				connects = append(connects, fmt.Sprintf("  %-10s http://%s:%d (public)", r.Name, s.Server.Host, hostPort))
			}
		}
	}
	if len(connects) > 0 {
		fmt.Fprintln(out, "\nConnect:")
		for _, line := range connects {
			fmt.Fprintln(out, line)
		}
	}
	if len(tools) == 0 || !stack.ValidName(tools[0].Name) {
		return
	}
	sudo := ""
	if s.Server.User != "" && s.Server.User != "root" {
		sudo = "sudo "
	}
	fmt.Fprintln(out, "\nInspect:")
	fmt.Fprintf(out, "  logs   %s %s '%sdocker compose -p olympus -f /var/lib/olympus/current/compose.yaml logs -f %s'\n", sshBase, destination, sudo, tools[0].Name)
	fmt.Fprintf(out, "  shell  %s -t %s '%sdocker compose -p olympus -f /var/lib/olympus/current/compose.yaml exec %s sh'\n", sshBase, destination, sudo, tools[0].Name)
}

func sshBaseCommand(s *stack.Stack, known string) (options, destination string) {
	user := s.Server.User
	if user == "" {
		user = "root"
	}
	parts := []string{"ssh"}
	if s.Server.Port != 0 && s.Server.Port != 22 {
		parts = append(parts, "-p", strconv.Itoa(s.Server.Port))
	}
	if s.Server.SSHKey != "" {
		parts = append(parts, "-i", remote.Quote(s.Server.SSHKey))
	}
	if known != "" {
		// OpenSSH parses -o as a config line after the shell removes its quotes.
		path := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(known)
		parts = append(parts, "-o", "UserKnownHostsFile="+remote.Quote(`"`+path+`"`))
	}
	return strings.Join(parts, " "), user + "@" + s.Server.Host
}

func printGCResult(out io.Writer, b []byte, keep int, jsonOutput bool) error {
	// A missing or null count must not look like a successful empty collection.
	res := activate.GCResult{Freed: -1}
	if json.Unmarshal(b, &res) != nil || res.Generations == nil || res.Entries == nil || res.Freed < 0 {
		return errors.New("invalid server GC result")
	}
	if jsonOutput {
		return json.NewEncoder(out).Encode(res)
	}
	_, err := fmt.Fprintln(out, formatGCResult(res, keep))
	return err
}

func formatGCResult(res activate.GCResult, keep int) string {
	if len(res.Generations) == 0 && len(res.Entries) == 0 && res.Freed == 0 {
		return fmt.Sprintf("Nothing to clean up (keeping up to %d generations).", keep)
	}
	var parts []string
	if n := len(res.Generations); n == 1 {
		parts = append(parts, "1 generation")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d generations", n))
	}
	if n := len(res.Entries); n == 1 {
		parts = append(parts, "1 unused entry")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d unused entries", n))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Cleaned up server state (%s freed).", formatBytes(res.Freed))
	}
	return fmt.Sprintf("Removed %s (%s freed).", strings.Join(parts, " and "), formatBytes(res.Freed))
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
