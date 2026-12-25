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
	if len(args) > 0 && (args[0] == "activate" || args[0] == "confirm" || args[0] == "version" || args[0] == "--version" || args[0] == "-version" || args[0] == "-v") {
		if args[0] == "--version" || args[0] == "-version" || args[0] == "-v" {
			args = append([]string{"version"}, args[1:]...)
		}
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
	case "rollback":
		flags.BoolVar(&yes, "yes", false, "skip the local rollback confirmation prompt")
	case "gc":
		flags.IntVar(&keep, "keep", 0, "generations to keep; 0 uses server.keep, then 5")
		flags.BoolVar(&jsonOutput, "json", false, "print GC summary as JSON")
	case "destroy":
		flags.BoolVar(&deleteData, "delete-data", false, "also delete project volumes and server data")
		flags.BoolVar(&yes, "yes", false, "skip the local destroy confirmation prompt")
	case "status":
		flags.BoolVar(&jsonOutput, "json", false, "print status as JSON")
	}
	flags.Usage = func() {
		printCommandUsage(flags.Output(), command, flags)
	}
	parseArgs := interspersedArgs(flags, args[1:])
	if err := flags.Parse(parseArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(out)
			flags.Usage()
			return 0
		}
		// Flag errors can contain arbitrary input values. Never echo unknown
		// flags or flag values (rule A1).
		fmt.Fprintln(stderr, safeFlagError(command, flags, parseArgs))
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
		return serverCommand(args[0], s, known, activator, keep, yes, deleteData, jsonOutput, unsafeDevActivator, out, stderr)
	}
	inputs, err := prepare(context.Background(), s, *file, recipes, args[0], out, stderr, fetch, resolver)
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
		fmt.Fprintln(out, "Next: run olym plan.")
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

func prepare(ctx context.Context, s *stack.Stack, file, local, command string, out, stderr io.Writer, fetch catalog.Fetcher, resolver lock.Resolver) (eval.Inputs, error) {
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
			fmt.Fprintln(stderr, "Fetching recipe catalog...")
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
		return empty, errors.New(strings.TrimSuffix(sb.String(), "\n"))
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
		fmt.Fprintln(stderr, "Resolving image digests...")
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
		if command == "check" {
			fmt.Fprintln(stderr, "Wrote stack.lock.")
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
  status    Show deployed tools, health, uptime, and connection info
  rollback  Restore the previous generation
  gc        Remove old generations and unused store entries
  destroy   Remove Olympus containers; keep data unless --delete-data
  version   Print the olym version (also --version, -v)

First run: create stack.yaml and an adjacent .env for referenced variables.
Run olym check, olym plan, then olym apply. Check may fetch catalog and image pins.
Run olym <command> --help for command options. Use -f <file> for another stack.
`)
}

// knownFlags lists every flag name Olympus recognizes on any command so
// safeFlagError can name misplaced flags without ever echoing arbitrary input.
var knownFlags = map[string]bool{
	"f":                    true,
	"recipes":              true,
	"o":                    true,
	"known-hosts":          true,
	"activator":            true,
	"unsafe-dev-activator": true,
	"out":                  true,
	"detailed-exitcode":    true,
	"yes":                  true,
	"keep":                 true,
	"delete-data":          true,
	"json":                 true,
	"version":              true,
}

func safeFlagError(command string, flags *flag.FlagSet, args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		f := flags.Lookup(name)
		if f == nil {
			if knownFlags[name] {
				return fmt.Sprintf("Option -%s is not supported by olym %s. Run olym %s --help for supported options.", name, command, command)
			}
			return fmt.Sprintf("Unknown option for olym %s. Run olym %s --help for supported options.", command, command)
		}
		b, ok := f.Value.(interface{ IsBoolFlag() bool })
		if ok && b.IsBoolFlag() {
			if hasValue {
				_, val, _ := strings.Cut(a, "=")
				if err := f.Value.Set(val); err != nil {
					return fmt.Sprintf("Invalid value for -%s in olym %s. Run olym %s --help for supported options.", name, command, command)
				}
			}
			continue
		}
		if !hasValue {
			if i+1 == len(args) {
				return fmt.Sprintf("Missing value for -%s in olym %s. Run olym %s --help for supported options.", name, command, command)
			}
			i++
		}
		// Check whether this flag's value caused the parse failure by testing
		// an isolated clone of the value parser? FlagSet stopped at the first
		// failing flag, so if parsing failed after seeing this flag, report it
		// without echoing its value.
		val := args[i]
		if hasValue {
			_, val, _ = strings.Cut(a, "=")
		}
		if err := f.Value.Set(val); err != nil {
			return fmt.Sprintf("Invalid value for -%s in olym %s. Run olym %s --help for supported options.", name, command, command)
		}
	}
	return fmt.Sprintf("Invalid options for olym %s. Run olym %s --help for supported options and values.", command, command)
}

var commandSummaries = map[string]string{
	"check":    "Validate stack.yaml and .env references; create stack.lock if missing.",
	"build":    "Render a deterministic generation directory locally without connecting to a server.",
	"update":   "Refresh the recipe catalog revision and container image digests in stack.lock.",
	"plan":     "Connect to the server, run preflight checks, and preview changes without applying.",
	"apply":    "Preview and deploy changes to the server, optionally from a saved plan file.",
	"status":   "Show deployed tools, health, uptime, bound ports, and connection commands.",
	"rollback": "Restore the previous generation. Secret values are not versioned per generation.",
	"gc":       "Remove old generations, unused store entries, old logs, and unused built images.",
	"destroy":  "Stop and remove Olympus containers; keep volumes and /var/lib/olympus unless --delete-data.",
}

func printCommandUsage(w io.Writer, command string, flags *flag.FlagSet) {
	positional := ""
	if command == "apply" {
		positional = " [plan-file]"
	}
	fmt.Fprintf(w, "Usage: olym %s%s [options]\n", command, positional)
	if summary := commandSummaries[command]; summary != "" {
		fmt.Fprintf(w, "\n%s\n", summary)
	}
	fmt.Fprintln(w, "\nOptions:")
	hideDev := isSignedReleaseBuild()
	flags.VisitAll(func(f *flag.Flag) {
		if hideDev && f.Name == "unsafe-dev-activator" {
			return
		}
		name, usage := flag.UnquoteUsage(f)
		line := "  -" + f.Name
		if name != "" {
			line += " " + name
		}
		if len(line) <= 4 {
			line += "\t"
		} else {
			line += "\n    \t"
		}
		line += strings.ReplaceAll(usage, "\n", "\n    \t")
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" {
			line += fmt.Sprintf(" (default %q)", f.DefValue)
		}
		fmt.Fprintln(w, line)
	})
}
