package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/generation"
)

var generationID = regexp.MustCompile(`^sha256-[0-9a-f]{64}$`)

// storeManifest loads a generation's manifest from the server store, so health
// checks for activation and rollback come from the generation itself (ADR 0028).
func storeManifest(root string) activate.ManifestHealthSource {
	return func(id string) (generation.Manifest, error) {
		var m generation.Manifest
		if !generationID.MatchString(id) {
			return m, errors.New("invalid generation id")
		}
		b, err := os.ReadFile(filepath.Join(root, "store", "gen-"+id, "manifest.json"))
		if err != nil {
			return m, err
		}
		if len(b) > 4<<20 || json.Unmarshal(b, &m) != nil {
			return m, errors.New("invalid generation manifest")
		}
		return m, nil
	}
}

func server(args []string, out, stderr io.Writer) int {
	if args[0] == "version" {
		if len(args) != 1 {
			return 1
		}
		fmt.Fprintln(out, eval.Version)
		return 0
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	_ = flags.Bool("server", false, "internal server command")
	request := flags.String("request", "", "activation request")
	payload := flags.String("payload", "", "secrets payload basename")
	timeout := flags.Duration("confirm-timeout", activate.DefaultConfirmTimeout, "confirmation timeout")
	expected := flags.String("expected-current", "", "expected current id")
	baseline := flags.String("expected-baseline", "", "approved secret fingerprint digest")
	currentGen := flags.Int("expected-current-gen", 0, "approved current generation")
	targetGen := flags.Int("expected-target-gen", 0, "approved rollback target")
	keep := flags.Int("keep", activate.DefaultKeep, "generations to keep")
	data := flags.Bool("delete-data", false, "delete data")
	check := flags.Bool("check", false, "only diagnose rollback refusals")
	_ = flags.Bool("json", false, "JSON output")
	if flags.Parse(args[1:]) != nil || *timeout <= 0 || *timeout > 24*time.Hour {
		return 1
	}
	if *baseline != "" && !generationID.MatchString(*baseline) {
		return 1
	}
	if *payload != "" && !regexp.MustCompile(`^secrets-[0-9a-f]{32}\.incoming$`).MatchString(*payload) {
		return 1
	}
	if *request != "" && !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(*request) {
		return 1
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(stderr, "server commands require root")
		return 1
	}
	runner := activate.Compose{}
	// The CLI parses stdout as the command result, so log lines go to stderr.
	a := activate.Activator{Runner: runner, Checker: activate.Checker{Runner: runner}, Health: storeManifest(activate.DefaultRoot), Log: stderr, Request: *request, Payload: *payload, ConfirmTimeout: *timeout}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "expected-current" {
			a.ExpectedCurrent = expected
		}
	})
	var err error
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour+*timeout) // pulls, health checks and the confirmation window
	defer cancel()
	switch args[0] {
	case "activate":
		if flags.NArg() != 1 {
			return 1
		}
		a.ExpectedBaseline = *baseline
		err = a.Activate(ctx, flags.Arg(0))
	case "confirm":
		if flags.NArg() != 2 {
			return 1
		}
		err = a.Confirm(flags.Arg(0), flags.Arg(1))
	case "rollback":
		if flags.NArg() != 0 {
			return 1
		}
		if *check {
			err = a.CheckRollback()
			if missing, ok := errors.AsType[*activate.MissingStoreError](err); ok {
				err = json.NewEncoder(out).Encode(missing)
			} else if errors.Is(err, activate.ErrUnsafeOpenCode) {
				err = json.NewEncoder(out).Encode("unsafe_opencode")
			}
			break
		}
		if (*currentGen != 0 || *targetGen != 0) && (*targetGen <= 0 || *currentGen <= *targetGen) {
			return 1
		}
		a.ExpectedRollback = activate.RollbackPair{Current: *currentGen, Target: *targetGen}
		err = a.Rollback(ctx)
	case "gc":
		if flags.NArg() != 0 {
			return 1
		}
		var result activate.GCResult
		result, err = a.GC(context.Background(), *keep)
		if err == nil {
			err = json.NewEncoder(out).Encode(result)
		}
	case "destroy":
		if flags.NArg() != 0 {
			return 1
		}
		err = a.Destroy(context.Background(), *data)
		if err == nil && !*data {
			// The containers are gone, so a failed listing is not a failed
			// destroy: it encodes null and the CLI says the names are unknown.
			volumes, _ := activate.ProjectVolumes(ctx)
			err = json.NewEncoder(out).Encode(volumes)
		}
	case "read-config":
		var body []byte
		limit, parseErr := strconv.Atoi(flags.Arg(2))
		if flags.NArg() != 4 || parseErr != nil {
			err = errors.New("invalid read-config arguments")
			break
		}
		body, err = a.ReadConfig(flags.Arg(0), flags.Arg(1), limit, flags.Arg(3))
		if err == nil {
			_, err = out.Write(body)
		}

	case "status":
		if flags.NArg() != 0 {
			return 1
		}
		var result activate.StatusResult
		result, err = a.Status(ctx)
		if err == nil {
			err = json.NewEncoder(out).Encode(result)
		}
	default:
		return 1
	}
	return serverExit(err, stderr)
}

// serverExit maps a server command's error to the exit code the CLI reads.
func serverExit(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	// Errors from payload decoding may include input bytes. Keep the CLI output
	// generic; the activator log contains only validated operational events.
	if errors.Is(err, activate.ErrBaselineChanged) {
		fmt.Fprintln(stderr, activate.ErrBaselineChanged)
		return 9
	}
	if errors.Is(err, activate.ErrRollbackChanged) {
		fmt.Fprintln(stderr, activate.ErrRollbackChanged)
		return 8
	}
	if errors.Is(err, activate.ErrNoPrevious) {
		fmt.Fprintln(stderr, err)
		return 6
	}
	if locked, ok := errors.AsType[*activate.LockedError](err); ok {
		fmt.Fprintln(stderr, locked)
		return 4
	}
	if _, ok := errors.AsType[*activate.RollbackFailedError](err); ok {
		fmt.Fprintln(stderr, "activation failed and the server could not roll back; it may be down")
		return 5
	}
	if _, ok := errors.AsType[*activate.RolledBackError](err); ok {
		if errors.Is(err, activate.ErrDiskFull) {
			fmt.Fprintln(stderr, "activation failed; server rolled back:", activate.ErrDiskFull)
			return 7
		}
		fmt.Fprintln(stderr, "activation failed; server rolled back")
		return 3
	}
	fmt.Fprintln(stderr, "server command failed; inspect the activation state and log")
	return 1
}
