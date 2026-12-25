package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseOSRelease(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    OS
		wantErr bool
	}{
		{
			name: "ubuntu 22.04",
			data: "NAME=\"Ubuntu\"\nID=ubuntu\nVERSION_ID=\"22.04\"\n",
			want: OS{ID: "ubuntu", VersionID: "22.04"},
		},
		{
			name: "ubuntu 24.04 unquoted",
			data: "ID=ubuntu\nVERSION_ID=24.04\n",
			want: OS{ID: "ubuntu", VersionID: "24.04"},
		},
		{
			name: "debian 12",
			data: "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\nVERSION_ID=\"12\"\n",
			want: OS{ID: "debian", VersionID: "12"},
		},
		{
			name: "comments and blank lines",
			data: "# comment\n\nID=ubuntu\nVERSION_ID=\"22.04\"\n",
			want: OS{ID: "ubuntu", VersionID: "22.04"},
		},
		{name: "older ubuntu", data: "ID=ubuntu\nVERSION_ID=\"20.04\"\n", wantErr: true},
		{name: "debian 13", data: "ID=debian\nVERSION_ID=\"13\"\n", wantErr: true},
		{name: "fedora", data: "ID=fedora\nVERSION_ID=\"40\"\n", wantErr: true},
		{name: "missing version", data: "ID=ubuntu\n", wantErr: true},
		{name: "empty", data: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseOSRelease([]byte(tt.data))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseOSRelease(%q) = %+v, want an error", tt.data, got)
				}
				if !strings.Contains(err.Error(), "Ubuntu 22.04") {
					t.Errorf("error %q does not name the supported systems", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseOSRelease(%q): %v", tt.data, err)
			}
			if got != tt.want {
				t.Errorf("ParseOSRelease(%q) = %+v, want %+v", tt.data, got, tt.want)
			}
		})
	}
}

func TestDockerInstallSteps(t *testing.T) {
	steps := DockerInstallSteps(OS{ID: "ubuntu", VersionID: "24.04"}, "arm64")
	if len(steps) == 0 {
		t.Fatal("DockerInstallSteps returned no steps")
	}
	var repo string
	installsCompose := false
	aptNonInteractive := 0
	for i, step := range steps {
		if len(step.Args) == 0 {
			t.Fatalf("step %d has no arguments", i)
		}
		if step.Args[0] == "apt-get" {
			t.Errorf("step %q runs apt-get without DEBIAN_FRONTEND", step.Args)
		}
		if len(step.Args) >= 3 && step.Args[0] == "env" && step.Args[1] == "DEBIAN_FRONTEND=noninteractive" && step.Args[2] == "apt-get" {
			aptNonInteractive++
			if !strings.Contains(strings.Join(step.Args, " "), "-o DPkg::Lock::Timeout=120") {
				t.Errorf("missing lock timeout in %q", step.Args)
			}
		}
		if step.Args[0] == "tee" {
			repo = string(step.Stdin)
		}
		for _, arg := range step.Args {
			if arg == "docker-compose-plugin" {
				installsCompose = true
			}
		}
	}
	if aptNonInteractive != 4 {
		t.Errorf("apt steps with DEBIAN_FRONTEND=noninteractive = %d, want 4", aptNonInteractive)
	}
	if !strings.Contains(repo, "arch=arm64 ") || !strings.Contains(repo, "download.docker.com/linux/ubuntu") || !strings.Contains(repo, "noble") {
		t.Errorf("repository line = %q, want the ubuntu repository at codename noble", repo)
	}
	if !installsCompose {
		t.Error("no step installs docker-compose-plugin")
	}
}

func TestDockerInstallStepsUnknownOS(t *testing.T) {
	if steps := DockerInstallSteps(OS{ID: "centos", VersionID: "9"}, "amd64"); steps != nil {
		t.Errorf("DockerInstallSteps(centos) = %v, want nil", steps)
	}
}

func TestDockerInstallStepsVerifiesGPGFingerprint(t *testing.T) {
	steps := DockerInstallSteps(OS{ID: "debian", VersionID: "12"}, "amd64")
	var downloadIdx, verifyIdx, publishIdx, gnupgIdx = -1, -1, -1, -1
	var verifyArgs []string
	for i, step := range steps {
		if slices.Contains(step.Args, "gnupg") {
			gnupgIdx = i
		}
		if len(step.Args) > 0 && step.Args[0] == "curl" && slices.Contains(step.Args, "/etc/apt/keyrings/docker.asc.tmp") {
			downloadIdx = i
		}
		if len(step.Args) >= 6 && step.Args[0] == "sh" && step.Args[5] == DockerGPGFingerprint {
			verifyIdx = i
			verifyArgs = step.Args
		}
		if len(step.Args) == 4 && step.Args[0] == "mv" && step.Args[2] == "/etc/apt/keyrings/docker.asc.tmp" && step.Args[3] == "/etc/apt/keyrings/docker.asc" {
			publishIdx = i
		}
	}
	if gnupgIdx < 0 || downloadIdx < 0 || verifyIdx < 0 || publishIdx < 0 {
		t.Fatalf("missing expected GPG steps: gnupg=%d download=%d verify=%d publish=%d", gnupgIdx, downloadIdx, verifyIdx, publishIdx)
	}
	if !(gnupgIdx < downloadIdx && downloadIdx < verifyIdx && verifyIdx < publishIdx) {
		t.Fatalf("unexpected step order: gnupg=%d download=%d verify=%d publish=%d", gnupgIdx, downloadIdx, verifyIdx, publishIdx)
	}

	cases := []struct {
		name      string
		gpgScript string
		wantErr   bool
	}{
		{
			name: "valid docker key with subkey",
			gpgScript: "#!/bin/sh\nprintf '%s\\n' " +
				"'pub:-:4096:1:7EA0A9C3F273FCD8:1487792089:::-:::scESC::::::23::0:' " +
				"'fpr:::::::::" + DockerGPGFingerprint + ":' " +
				"'uid:-::::1487792089::::Docker Release (CE deb) <docker@docker.com>::::::::::0:' " +
				"'sub:-:4096:1:0000000000000000:1487792089::::::e::::::23:' " +
				"'fpr:::::::::AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA:'\n",
			wantErr: false,
		},
		{
			name: "wrong primary key fingerprint",
			gpgScript: "#!/bin/sh\nprintf '%s\\n' " +
				"'pub:-:4096:1:0000000000000000:1487792089:::-:::scESC::::::23::0:' " +
				"'fpr:::::::::DEADBEEFDEADBEEFDEADBEEFDEADBEEFDEADBEEF:'\n",
			wantErr: true,
		},
		{
			name: "docker key bundled with rogue second primary key",
			gpgScript: "#!/bin/sh\nprintf '%s\\n' " +
				"'pub:-:4096:1:7EA0A9C3F273FCD8:1487792089:::-:::scESC::::::23::0:' " +
				"'fpr:::::::::" + DockerGPGFingerprint + ":' " +
				"'pub:-:4096:1:1111111111111111:1487792089:::-:::scESC::::::23::0:' " +
				"'fpr:::::::::DEADBEEFDEADBEEFDEADBEEFDEADBEEFDEADBEEF:'\n",
			wantErr: true,
		},
		{
			name:      "gpg exits non-zero on corrupt key",
			gpgScript: "#!/bin/sh\nexit 2\n",
			wantErr:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fakeBin := filepath.Join(dir, "bin")
			if err := os.MkdirAll(fakeBin, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fakeBin, "gpg"), []byte(tc.gpgScript), 0o700); err != nil {
				t.Fatal(err)
			}
			tmpKey := filepath.Join(dir, "docker.asc.tmp")
			if err := os.WriteFile(tmpKey, []byte("key-bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := slices.Clone(verifyArgs)
			args[4] = tmpKey
			cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
			cmd.Env = append(os.Environ(), "PATH="+fakeBin+":"+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantErr {
				t.Fatalf("verify err = %v (wantErr %v), out = %s", err, tc.wantErr, out)
			}
			_, statErr := os.Stat(tmpKey)
			if tc.wantErr && !os.IsNotExist(statErr) {
				t.Fatalf("failed verification left unverified temp key on disk")
			}
			if !tc.wantErr && statErr != nil {
				t.Fatalf("successful verification removed temp key: %v", statErr)
			}
		})
	}
}
