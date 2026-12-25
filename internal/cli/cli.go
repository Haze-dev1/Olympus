// Package cli implements stack validation, catalog updates and local builds.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Haze-dev1/Olympus/internal/catalog"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/lock"
	"github.com/Haze-dev1/Olympus/internal/schema"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

// Run executes a CLI command and returns its exit code.
func Run(args []string, out, stderr io.Writer) int {
	return run(args, out, stderr, catalog.Fetcher{Token: os.Getenv("GITHUB_TOKEN")}, lock.Resolver{})
}

func run(args []string, out, stderr io.Writer, fetch catalog.Fetcher, resolver lock.Resolver) int {
	if len(args) > 1 && (args[0] == "rollback" || args[0] == "gc" || args[0] == "destroy" || args[0] == "status" || args[0] == "read-config") && args[1] == "--server" {
		return server(args, out, stderr)
	}
	if len(args) > 0 && (args[0] == "activate" || args[0] == "confirm" || args[0] == "version") {
		return server(args, out, stderr)
	}
	if len(args) == 0 {
		printHelp(stderr)
		return 1
	}
	if args[0] == "help" {
		switch len(args) {
		case 1:
			printHelp(out)
			return 0
		case 2:
			args = []string{args[1], "--help"}
		default:
			printHelp(stderr)
			return 1
		}
	}
	if args[0] == "--help" || args[0] == "-h" {
		printHelp(out)
		return 0
	}
	command := args[0]
	switch command {
	case "check", "build", "update", "plan", "apply", "status", "rollback", "gc", "destroy":
	default:
		fmt.Fprintln(stderr, "Unknown command. Run olym --help for available commands.")
		return 1
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("f", "stack.yaml", "stack file")
	var recipes, output, known, activator, planOut string
	var yes, deleteData, jsonOutput, detailed, unsafeDevActivator bool
	var keep int
	switch command {
	case "check", "build", "update", "plan", "apply":
		flags.StringVar(&recipes, "recipes", "", "local recipe directory override")
	}
	if command == "build" {
		flags.StringVar(&output, "o", ".olympus/build", "build directory")
	}
	switch command {
	case "plan", "apply", "status", "rollback", "gc", "destroy":
		flags.StringVar(&known, "known-hosts", "", "SSH known_hosts file")
		flags.StringVar(&activator, "activator", "", "Linux activator binary")
		flags.BoolVar(&unsafeDevActivator, "unsafe-dev-activator", false, "allow an unsigned development activator")
	}
	switch command {
	case "plan":
		flags.StringVar(&planOut, "out", "", "save plan for olym apply <file>")
		flags.BoolVar(&detailed, "detailed-exitcode", false, "exit 2 when plan finds changes")
	case "apply":
		flags.BoolVar(&yes, "yes", false, "skip the local apply prompt; server confirmation remains mandatory")
	case "gc":
		flags.IntVar(&keep, "keep", 0, "generations to keep; 0 uses server.keep, then 5")
	case "destroy":
		flags.BoolVar(&deleteData, "delete-data", false, "also delete project volumes and server data")
	case "status":
		flags.BoolVar(&jsonOutput, "json", false, "print status as JSON")
	}
	flags.Usage = func() {
		positional := ""
		if command == "apply" {
			positional = " [plan-file]"
		}
		fmt.Fprintf(flags.Output(), "Usage: olym %s%s [options]\n\n", command, positional)
		flags.PrintDefaults()
	}
	parseArgs := interspersedArgs(flags, args[1:])
	if err := flags.Parse(parseArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(out)
			flags.Usage()
			return 0
		}
		// Flag errors can contain arbitrary input values. Never echo them.
		fmt.Fprintf(stderr, "Invalid options for olym %s. Run olym %s --help for supported options and values.\n", command, command)
		return 1
	}
	if flags.NArg() != 0 && (command != "apply" || flags.NArg() != 1) {
		fmt.Fprintf(stderr, "Unexpected arguments. Run olym %s --help for usage.\n", command)
		return 1
	}
	if keep < 0 {
		fmt.Fprintln(stderr, "-keep must be zero or greater; 0 uses server.keep, then 5.")
		return 1
	}
	s, d := stack.Load(*file)
	if args[0] == "check" || args[0] == "build" || args[0] == "apply" || args[0] == "plan" {
		stack.CheckEnv(d, *file)
	}
	for _, e := range d.Errors {
		fmt.Fprintln(stderr, e.Error())
	}
	if len(d.Errors) > 0 {
		return 1
	}
	if args[0] == "status" || args[0] == "rollback" || args[0] == "gc" || args[0] == "destroy" {
		return serverCommand(args[0], s, known, activator, keep, deleteData, jsonOutput, unsafeDevActivator, out, stderr)
	}
	inputs, err := prepare(context.Background(), s, *file, recipes, args[0], out, fetch, resolver)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if args[0] == "update" {
		fmt.Fprintln(out, "Updated stack.lock.")
		return 0
	}
	if args[0] == "check" {
		if _, err := eval.Build(inputs); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintln(out, "Stack is valid.")
		return 0
	}

	g, err := eval.Build(inputs)
	if err != nil {
		fmt.Fprintf(stderr, "%s:1:1: %s\n", *file, err)
		return 1
	}
	for _, warning := range g.Warnings {
		fmt.Fprintln(stderr, "warning:", warning)
	}
	if args[0] == "plan" || args[0] == "apply" {
		return manageGeneration(args[0], inputs, g, *file, known, activator, flags.Arg(0), planOut, yes, detailed, unsafeDevActivator, out, stderr)
	}
	if err = g.Write(output); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(out, "Built", g.Manifest.ID)
	return 0
}

func prepare(ctx context.Context, s *stack.Stack, file, local, command string, out io.Writer, fetch catalog.Fetcher, resolver lock.Resolver) (eval.Inputs, error) {
	var empty eval.Inputs
	lockPath := filepath.Join(filepath.Dir(file), "stack.lock")
	var pinned *lock.File
	refresh := command == "update"
	if !refresh {
		var err error
		pinned, err = lock.Read(lockPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return empty, err
		}
		if errors.Is(err, os.ErrNotExist) && local == "" {
			if command != "check" {
				return empty, fmt.Errorf("stack.lock is missing; run olym check or olym update")
			}
			refresh = true
		}
	}
	if pinned != nil {
		for _, name := range schema.Keys(s.Tools()) {
			if _, ok := pinned.Tools[name]; !ok {
				return empty, fmt.Errorf("stack.lock lacks tool %s; run olym update", name)
			}
			if pinned.Tools[name].ImageTag != s.Tools()[name].ImageTag {
				return empty, fmt.Errorf("%s: image_tag differs from stack.lock; run olym update", name)
			}
		}
	}
	source := s.Inputs.Recipes
	if source == "" {
		source = "github:Haze-dev1/Olympus/recipes"
	}
	root, revision := local, ""
	var input lock.Input
	if local != "" {
		fmt.Fprintln(out, "Local -recipes override: skipping the lock's catalog pin.")
		if refresh {
			return empty, fmt.Errorf("olym update requires a GitHub catalog; omit -recipes")
		}
	} else {
		src, err := catalog.ParseSource(source)
		if err != nil {
			return empty, err
		}
		if refresh {
			revision, err = fetch.Latest(ctx, src)
			if err != nil {
				return empty, err
			}
			var hash string
			root, hash, err = fetch.Fetch(ctx, src, revision, "")
			input = lock.Input{URL: source, Rev: revision, Hash: hash}
		} else {
			var ok bool
			input, ok = pinned.Inputs["recipes"]
			if !ok || input.URL != source {
				return empty, fmt.Errorf("stack.lock catalog input differs from stack; run olym update")
			}
			revision = input.Rev
			root, _, err = fetch.Fetch(ctx, src, revision, input.Hash)
		}
		if err != nil {
			return empty, err
		}
	}

	inputs, diagnostics := eval.Load(s, root, filepath.Dir(file))
	if len(diagnostics) > 0 {
		var sb strings.Builder
		for _, d := range diagnostics {
			sb.WriteString(d.Error())
			sb.WriteByte('\n')
		}
		return empty, errors.New(sb.String())
	}
	inputs.Revision = revision
	if pinned != nil && !refresh {
		for _, name := range schema.Keys(s.Tools()) {
			tool := s.Tools()[name]
			ref, err := eval.Image(inputs.Recipes[tool.Recipe].Image, tool.ImageTag)
			if err != nil {
				return empty, fmt.Errorf("%s: %w", name, err)
			}
			if !pinned.Tools[name].Matches(ref) {
				return empty, fmt.Errorf("%s: recipe image differs from stack.lock; run olym update", name)
			}
		}
	}
	if refresh {
		pinned = &lock.File{Version: 1, Inputs: map[string]lock.Input{"recipes": input}, Tools: map[string]lock.Tool{}}
		var refs []string
		for _, name := range schema.Keys(s.Tools()) {
			tool := s.Tools()[name]
			ref, err := eval.Image(inputs.Recipes[tool.Recipe].Image, tool.ImageTag)
			if err != nil {
				return empty, fmt.Errorf("%s: %w", name, err)
			}
			refs = append(refs, ref)
			pinned.Tools[name] = lock.Tool{Ref: ref, ImageTag: tool.ImageTag}
		}
		images, err := resolver.ResolveAll(ctx, refs)
		if err != nil {
			return empty, err
		}
		for name, tool := range pinned.Tools {
			tool.Image, tool.Platforms = images[tool.Ref].Pinned, images[tool.Ref].Platforms
			pinned.Tools[name] = tool
		}
		if command == "check" {
			inputs.Images = map[string]string{}
			for name, tool := range pinned.Tools {
				inputs.Images[name] = tool.Image
			}
			if _, err := eval.Build(inputs); err != nil {
				return empty, err
			}
		}
		if err := lock.Write(lockPath, pinned); err != nil {
			return empty, err
		}
	}
	if pinned != nil {
		inputs.Images = map[string]string{}
		inputs.Platforms = map[string][]string{}
		for name, tool := range pinned.Tools {
			inputs.Images[name] = tool.Image
			inputs.Platforms[name] = tool.Platforms
		}
	}
	return inputs, nil
}

// flag.FlagSet stops at the first positional argument. Preserve flag/value
// pairs while allowing the documented `apply plan.json --yes` syntax.
func interspersedArgs(flags *flag.FlagSet, args []string) []string {
	var options, positionals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			positionals = append(positionals, a)
			continue
		}
		options = append(options, a)
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f := flags.Lookup(name)
		if f == nil || hasValue {
			continue
		}
		b, ok := f.Value.(interface{ IsBoolFlag() bool })
		if ok && b.IsBoolFlag() {
			continue
		}
		if i+1 == len(args) {
			// Leave the missing value for flag.Parse to reject. A separator
			// here would become the value and hide the error.
			return options
		}
		i++
		options = append(options, args[i])
	}
	if len(positionals) == 0 {
		return options
	}
	return append(append(options, "--"), positionals...)
}

func printHelp(out io.Writer) {
	fmt.Fprint(out, `Usage: olym <command> [options]

Commands:
  check     Validate the stack; create stack.lock if missing
  build     Render a generation locally
  update    Refresh catalog and image pins in stack.lock
  plan      Connect to the server and preview changes without applying
  apply     Preview and deploy changes, optionally from a saved plan
  status    Show deployed tools and health
  rollback  Restore the previous generation
  gc        Remove old generations and unused store entries
  destroy   Remove Olympus containers; keep data unless --delete-data

First run: create stack.yaml and an adjacent .env for referenced variables.
Run olym check, olym plan, then olym apply. Check may fetch catalog and image pins.
Run olym <command> --help for command options. Use -f <file> for another stack.
`)
}
