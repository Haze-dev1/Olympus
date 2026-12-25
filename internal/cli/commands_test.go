package cli

import (
	"bytes"
	"flag"
	"reflect"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/deploy"
	"github.com/Haze-dev1/Olympus/internal/eval"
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
		{"short help", []string{"-h"}, "First run:"},
		{"help alias", []string{"help"}, "First run:"},
		{"command help alias", []string{"help", "apply"}, "[plan-file]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			if code := Run(tc.args, &out, &stderr); code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("got code %d, stdout %q, stderr %q; want help containing %q", code, out.String(), stderr.String(), tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"wrong command flag", []string{"check", "--delete-data"}, "olym check --help"},
		{"apply flag on destroy", []string{"destroy", "--yes"}, "olym destroy --help"},
		{"missing value", []string{"build", "-o"}, "olym build --help"},
		{"missing value after plan", []string{"apply", "plan.json", "-f"}, "olym apply --help"},
		{"invalid integer", []string{"gc", "-keep", "OLYM_SENTINEL_bad_value"}, "olym gc --help"},
		{"invalid boolean", []string{"apply", "--yes=OLYM_SENTINEL_bad_value"}, "olym apply --help"},
		{"unknown flag", []string{"status", "--OLYM_SENTINEL_bad_value"}, "olym status --help"},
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
