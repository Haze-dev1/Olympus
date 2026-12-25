package cli

import (
	"bytes"
	"flag"
	"reflect"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/deploy"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/plan"
	"github.com/Haze-dev1/Olympus/internal/recipe"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

func TestApplySavedPlanFlags(t *testing.T) {
	f := flag.NewFlagSet("apply", flag.ContinueOnError)
	f.String("f", "", "file")
	f.Bool("yes", false, "yes")
	f.Bool("unsafe-dev-activator", false, "allow an unsigned development activator")
	f.String("activator", "", "binary")
	args := interspersedArgs(f, []string{"-f", "stack.yaml", "plan.json", "--yes", "-unsafe-dev-activator", "-activator", "binary"})
	if err := f.Parse(args); err != nil || !reflect.DeepEqual(f.Args(), []string{"plan.json"}) || f.Lookup("yes").Value.String() != "true" || f.Lookup("unsafe-dev-activator").Value.String() != "true" {
		t.Fatalf("%v %v", args, err)
	}
}

func TestWarnDevActivator(t *testing.T) {
	origVersion := eval.Version
	origAmd64 := deploy.ReleaseChecksumLinuxAmd64
	origArm64 := deploy.ReleaseChecksumLinuxArm64
	defer func() {
		eval.Version = origVersion
		deploy.ReleaseChecksumLinuxAmd64 = origAmd64
		deploy.ReleaseChecksumLinuxArm64 = origArm64
	}()

	tests := []struct {
		name               string
		version            string
		amd64Checksum      string
		arm64Checksum      string
		unsafeDevActivator bool
		wantWarning        bool
	}{
		{
			name:               "dev build without checksums and without flag warns",
			version:            eval.DevelopmentVersion,
			amd64Checksum:      "",
			arm64Checksum:      "",
			unsafeDevActivator: false,
			wantWarning:        true,
		},
		{
			name:               "dev build without checksums with flag suppresses warning",
			version:            eval.DevelopmentVersion,
			amd64Checksum:      "",
			arm64Checksum:      "",
			unsafeDevActivator: true,
			wantWarning:        false,
		},
		{
			name:               "dev build with embedded checksums suppresses warning",
			version:            eval.DevelopmentVersion,
			amd64Checksum:      "hash-amd64",
			arm64Checksum:      "hash-arm64",
			unsafeDevActivator: false,
			wantWarning:        false,
		},
		{
			name:               "untagged release script build suppresses warning",
			version:            "0.1.0-dev+6378475",
			amd64Checksum:      "hash-amd64",
			arm64Checksum:      "hash-arm64",
			unsafeDevActivator: false,
			wantWarning:        false,
		},
		{
			name:               "tagged release build suppresses warning",
			version:            "1.0.0",
			amd64Checksum:      "hash-amd64",
			arm64Checksum:      "hash-arm64",
			unsafeDevActivator: false,
			wantWarning:        false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			eval.Version = tc.version
			deploy.ReleaseChecksumLinuxAmd64 = tc.amd64Checksum
			deploy.ReleaseChecksumLinuxArm64 = tc.arm64Checksum

			var buf bytes.Buffer
			warnDevActivator(&buf, tc.unsafeDevActivator)
			hasWarning := strings.Contains(buf.String(), "Warning: development build; unsigned activators require -unsafe-dev-activator")
			if hasWarning != tc.wantWarning {
				t.Fatalf("warnDevActivator() warning=%v, want %v (output: %q)", hasWarning, tc.wantWarning, buf.String())
			}
		})
	}
}

func TestInterspersedArgsTerminator(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []string
		yes  bool
	}{
		{"flag after plan", []string{"plan.json", "--yes"}, []string{"plan.json"}, true},
		{"literal flag filename", []string{"--", "--yes"}, []string{"--yes"}, false},
		{"terminator after plan", []string{"plan.json", "--", "--yes"}, []string{"plan.json", "--yes"}, false},
		{"literal dash", []string{"--", "-"}, []string{"-"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := flag.NewFlagSet("apply", flag.ContinueOnError)
			yes := f.Bool("yes", false, "skip prompt")
			if err := f.Parse(interspersedArgs(f, tc.args)); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Args(), tc.want) || *yes != tc.yes {
				t.Fatalf("got args %q, yes %v; want args %q, yes %v", f.Args(), *yes, tc.want, tc.yes)
			}
		})
	}
}

func TestCommandHelpAndInvalidOptions(t *testing.T) {
	t.Chdir(t.TempDir()) // Help and option failures must work without a stack.
	for _, command := range []string{"check", "build", "update", "plan", "apply", "status", "rollback", "gc", "destroy"} {
		t.Run(command, func(t *testing.T) {
			var out, stderr bytes.Buffer
			if code := Run([]string{command, "--help"}, &out, &stderr); code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "Usage: olym "+command) || !strings.Contains(out.String(), "-f ") {
				t.Fatalf("help got code %d, stdout %q, stderr %q", code, out.String(), stderr.String())
			}
		})
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"root help", []string{"--help"}, "First run:"},
		{"root help lists version", []string{"--help"}, "version"},
		{"short help", []string{"-h"}, "First run:"},
		{"help alias", []string{"help"}, "First run:"},
		{"command help alias", []string{"help", "apply"}, "[plan-file]"},
		{"rollback help mentions yes", []string{"rollback", "--help"}, "-yes"},
		{"destroy help mentions yes", []string{"destroy", "--help"}, "-yes"},
		{"gc help mentions json", []string{"gc", "--help"}, "-json"},
		{"version flag", []string{"--version"}, eval.Version},
		{"short version flag", []string{"-v"}, eval.Version},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			if code := Run(tc.args, &out, &stderr); code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("got code %d, stdout %q, stderr %q; want output containing %q", code, out.String(), stderr.String(), tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"wrong command flag", []string{"check", "--delete-data"}, "Option -delete-data is not supported by olym check"},
		{"plan flag on destroy", []string{"destroy", "--out", "plan.json"}, "Option -out is not supported by olym destroy"},
		{"missing value", []string{"build", "-o"}, "Missing value for -o in olym build"},
		{"missing value after plan", []string{"apply", "plan.json", "-f"}, "Missing value for -f in olym apply"},
		{"invalid integer", []string{"gc", "-keep", "OLYM_SENTINEL_bad_value"}, "Invalid value for -keep in olym gc"},
		{"invalid boolean", []string{"apply", "--yes=OLYM_SENTINEL_bad_value"}, "Invalid value for -yes in olym apply"},
		{"unknown flag", []string{"status", "--OLYM_SENTINEL_bad_value"}, "Unknown option for olym status"},
		{"negative keep", []string{"gc", "-keep", "-1"}, "-keep must be zero or greater"},
		{"unexpected positional", []string{"check", "OLYM_SENTINEL_bad_value"}, "Unexpected arguments"},
		{"terminator preserves positional", []string{"check", "--", "--help"}, "Unexpected arguments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Run(tc.args, &out, &stderr)
			if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), tc.want) || strings.Contains(stderr.String(), "OLYM_SENTINEL_bad_value") || strings.Contains(stderr.String(), "cannot read stack") {
				t.Fatalf("got code %d, stdout %q, stderr %q; want safe option failure containing %q", code, out.String(), stderr.String(), tc.want)
			}
		})
	}
}

func TestHelpHidesUnsafeDevActivatorOnSignedRelease(t *testing.T) {
	origVersion := eval.Version
	origAmd64 := deploy.ReleaseChecksumLinuxAmd64
	origArm64 := deploy.ReleaseChecksumLinuxArm64
	defer func() {
		eval.Version = origVersion
		deploy.ReleaseChecksumLinuxAmd64 = origAmd64
		deploy.ReleaseChecksumLinuxArm64 = origArm64
	}()

	eval.Version = "0.1.0"
	deploy.ReleaseChecksumLinuxAmd64 = strings.Repeat("a", 64)
	deploy.ReleaseChecksumLinuxArm64 = strings.Repeat("b", 64)

	var out, stderr bytes.Buffer
	if code := Run([]string{"plan", "--help"}, &out, &stderr); code != 0 {
		t.Fatalf("plan --help exited %d: %s", code, stderr.String())
	}
	if strings.Contains(out.String(), "unsafe-dev-activator") {
		t.Fatalf("signed release build should hide -unsafe-dev-activator from --help, got:\n%s", out.String())
	}
}

func TestFormatGCResult(t *testing.T) {
	for _, tc := range []struct {
		name string
		res  activate.GCResult
		keep int
		want string
	}{
		{"nothing to clean", activate.GCResult{}, 5, "Nothing to clean up (keeping up to 5 generations)."},
		{"singular", activate.GCResult{Generations: []int{1}, Entries: []string{"sha256-a"}, Freed: 512}, 3, "Removed 1 generation and 1 unused entry (512 B freed)."},
		{"plural megabytes", activate.GCResult{Generations: []int{1, 2}, Entries: []string{"a", "b", "c"}, Freed: 15 * (1 << 20)}, 2, "Removed 2 generations and 3 unused entries (15.0 MB freed)."},
		{"entries only", activate.GCResult{Entries: []string{"log1", "log2"}, Freed: 2048}, 5, "Removed 2 unused entries (2.0 KB freed)."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatGCResult(tc.res, tc.keep); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrintStatusResult(t *testing.T) {
	s := &stack.Stack{}
	s.Server.Host = "10.0.0.5"
	s.Server.User = "olympus"
	s.Server.Port = 2222
	s.Server.SSHKey = "~/.ssh/id_olympus"

	t.Run("in progress before first deploy", func(t *testing.T) {
		var buf bytes.Buffer
		printStatusResult(&buf, activate.StatusResult{InProgress: "Activation in progress (pulling)."}, s, "")
		got := buf.String()
		if !strings.Contains(got, "Activation in progress (pulling).") || strings.Contains(got, "No tools deployed.") {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("running tools with ports and connect footer", func(t *testing.T) {
		var buf bytes.Buffer
		printStatusResult(&buf, activate.StatusResult{
			Tools: []activate.ToolStatus{
				{Name: "hermes", State: "running", Health: "healthy", Uptime: "Up 2 minutes", Generation: 1},
				{Name: "opencode", State: "running", Health: "healthy", Uptime: "Up 2 minutes", Ports: []string{"127.0.0.1:4096"}, Generation: 1},
			},
		}, s, "")
		got := buf.String()
		for _, want := range []string{
			"TOOL", "STATE", "HEALTH", "UPTIME", "PORTS", "GEN",
			"127.0.0.1:4096",
			"Connect:",
			"ssh -p 2222 -i '~/.ssh/id_olympus' -L 4096:127.0.0.1:4096 olympus@10.0.0.5",
			"http://127.0.0.1:4096",
			"Inspect:",
			"sudo docker compose -p olympus -f /var/lib/olympus/current/compose.yaml logs -f hermes",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("status output missing %q:\n%s", want, got)
			}
		}
	})
}

func TestEnrichPlanDetails(t *testing.T) {
	in := eval.Inputs{
		Stack: &stack.Stack{
			Skills: []string{"./a", "./b"},
			Agents: map[string]stack.Tool{
				"opencode": {
					Recipe: "opencode",
					MCPs:   []string{"github"},
					Skills: "all",
					Channels: map[string]stack.Channel{
						"telegram": {Token: "${TG}", Allow: []string{"123"}},
					},
				},
			},
		},
		Recipes: map[string]*recipe.Recipe{
			"opencode": {Ports: []int{4096}},
		},
	}
	desired := generation.Manifest{Tools: map[string]generation.Tool{"opencode": {}}}
	diff := plan.Compare(desired, generation.Manifest{}, nil)
	enrichPlanDetails(&diff, in)
	var out bytes.Buffer
	diff.Print(&out)
	want := "  + opencode         new tool (127.0.0.1:4096, 1 MCP, 2 skills, telegram)\n"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("got %q, want it to contain %q", out.String(), want)
	}
}

func TestRecoveryRequired(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want bool
		bad  bool
	}{
		{name: "no journal", json: `{"tools":[]}`},
		{name: "interrupted activation", json: `{"tools":[],"interrupted_activation":{"phase":"activating"},"recovery_required":true}`, want: true},
		{name: "rollback failed", json: `{"tools":[],"recovery_required":true}`, want: true},
		{name: "invalid response", json: `{`, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := recoveryRequired([]byte(tc.json))
			if (err != nil) != tc.bad {
				t.Fatalf("recoveryRequired error = %v, want bad=%t", err, tc.bad)
			}
			if err == nil && got != tc.want {
				t.Errorf("recoveryRequired = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestDestroyedMessage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		data    bool
		volumes []string
		want    string
	}{
		{"names kept volumes", false, []string{"olympus_one_data", "olympus_two_data"}, "were kept:\n  olympus_one_data\n  olympus_two_data"},
		{"no volumes", false, []string{}, "there are no project volumes"},
		{"names unknown", false, nil, "could not be listed"},
		{"data deleted", true, nil, "including project volumes and server data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := destroyedMessage(tc.data, tc.volumes); !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

func TestRollbackPrompt(t *testing.T) {
	const note = " (Secret values are not versioned and stay unchanged.)"
	for _, tc := range []struct {
		name            string
		current, target int
		want            string
	}{
		{"known", 3, 2, "Roll back from generation 3 to generation 2?" + note},
		{"unknown", 0, 0, "Roll back to the previous generation?" + note},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rollbackPrompt(tc.current, tc.target); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrintGCResult(t *testing.T) {
	const populated = `{"generations":[1,3],"entries":["sha256-abc","log/old"],"freed_bytes":2048}`
	for _, tc := range []struct{ name, data, human string }{
		{"populated", populated, "Removed 2 generations and 2 unused entries (2.0 KB freed)."},
		{"empty response", "", ""},
		{"mixed logs", "OLYM_SENTINEL\n" + populated, ""},
		{"truncated", `{"generations":[1]`, ""},
		{"wrong type", `{"generations":[],"entries":1,"freed_bytes":0}`, ""},
		{"missing count", `{"generations":[],"entries":[]}`, ""},
		{"null", "null", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, asJSON := range []bool{false, true} {
				var buf bytes.Buffer
				err := printGCResult(&buf, []byte(tc.data), 5, asJSON)
				if tc.human == "" {
					if err == nil || err.Error() != "invalid server GC result" || buf.Len() != 0 {
						t.Errorf("json=%t: got %v, stdout %q, want safe error and empty stdout", asJSON, err, &buf)
					}
					continue
				}
				want := tc.human
				if asJSON {
					want = tc.data
				}
				if err != nil || buf.String() != want+"\n" {
					t.Errorf("json=%t: got %v, stdout %q, want %q", asJSON, err, &buf, want+"\n")
				}
			}
		})
	}
}

func TestStatusSSHCommands(t *testing.T) {
	for _, tc := range []struct {
		name, user, key, known     string
		port                       int
		options, destination, sudo string
	}{
		{name: "defaults", options: "ssh", destination: "root@host"},
		{name: "root with space", user: "root", port: 22, key: "~/my keys/id", options: "ssh -i '~/my keys/id'", destination: "root@host"},
		{name: "sudo with quotes and custom hosts", user: "ops", port: 2222, key: `a'b;$(x)"`, known: `ops' known "hosts"`,
			options: `ssh -p 2222 -i 'a'\''b;$(x)"' -o UserKnownHostsFile='"ops'\'' known \"hosts\""'`, destination: "ops@host", sudo: "sudo "},
		{name: "custom hosts only", known: "hosts%h", options: `ssh -o UserKnownHostsFile='"hosts%%h"'`, destination: "root@host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &stack.Stack{Server: stack.Server{Host: "host", User: tc.user, SSHKey: tc.key, Port: tc.port}}
			var buf bytes.Buffer
			printStatusTable(&buf, []activate.ToolStatus{{Name: "one", Ports: []string{"127.0.0.1:4096"}}}, s, tc.known)
			compose := tc.sudo + "docker compose -p olympus -f /var/lib/olympus/current/compose.yaml "
			for _, want := range []string{
				tc.options + " -L 4096:127.0.0.1:4096 " + tc.destination,
				tc.options + " " + tc.destination + " '" + compose + "logs -f one'",
				tc.options + " -t " + tc.destination + " '" + compose + "exec one sh'",
			} {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("got %q, want command %q", &buf, want)
				}
			}
		})
	}
}

func TestRollbackChangedExit(t *testing.T) {
	var stderr bytes.Buffer
	if code := serverExit(activate.ErrRollbackChanged, &stderr); code != 8 || !strings.Contains(stderr.String(), "olym rollback") {
		t.Errorf("got %d, %q, want internal exit 8 with retry advice", code, &stderr)
	}
}
