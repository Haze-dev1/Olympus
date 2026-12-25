// Package deploy implements the client half of the activation protocol.
package deploy

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/encode"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/remote"
	"github.com/Haze-dev1/Olympus/internal/schema"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

const root = activate.DefaultRoot

var idRE = regexp.MustCompile(`^sha256-[0-9a-f]{64}$`)
var versionRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// Connection is implemented by remote.Client. All commands use quoted argv.
type Connection interface {
	Run(context.Context, []string, io.Reader) ([]byte, []byte, error)
	Close() error
}

// Client owns one deployment connection. Reconnect must open a fresh SSH
// connection using the same verified host-key policy.
type Client struct {
	Conn             Connection
	Reconnect        func() (Connection, error)
	Version          string
	PollInterval     time.Duration
	sudo             bool
	binary           string
	checksum         string
	payload          string
	ExpectedCurrent  *string
	ExpectedBaseline string
	ExpectedRollback activate.RollbackPair
	ConfirmTimeout   string
	ReleaseChecksums map[string]string
	// UnsafeDevActivator is the explicit -unsafe-dev-activator opt-in. A
	// development build without an embedded release checksum refuses to upload
	// or run an activator unless this is set (security finding F3).
	UnsafeDevActivator bool
	// Progress, when set, receives short human-readable stage updates during
	// long operations. Messages never include secret values or remote output.
	Progress func(string)

	// Server facts that cannot change during one connection.
	osInfo         *remote.OS
	machine        string
	privilegeKnown bool
	lastGeneration int
}

// LastGeneration returns the generation number recorded by the last successful
// Activate or Rollback call, or 0 if unavailable.
func (c *Client) LastGeneration() int { return c.lastGeneration }

func (c *Client) report(msg string) {
	if c.Progress != nil && msg != "" {
		c.Progress(msg)
	}
}

// Dial uses remote's host-key verification for both initial and confirm SSH.
func Dial(cfg remote.Config, version string) (*Client, error) {
	conn, err := remote.Dial(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{Conn: conn, Version: version, Reconnect: func() (Connection, error) { return remote.Dial(cfg) }}, nil
}

func (c *Client) run(ctx context.Context, args []string, in io.Reader) ([]byte, error) {
	op := args[0]
	if op == "env" && len(args) > 2 && args[1] == "DEBIAN_FRONTEND=noninteractive" {
		op = args[2]
	}
	if c.sudo {
		args = remote.Sudo(args)
	}
	out, _, err := c.Conn.Run(ctx, args, in)
	// Never expose remote output or input through an error, especially for secrets.
	if err != nil {
		code := 1
		if exit, ok := errors.AsType[interface {
			error
			ExitStatus() int
		}](err); ok {
			code = exit.ExitStatus()
		}
		return nil, &CommandError{Operation: op, Code: code}
	}
	return out, nil
}

// PrepareServer refuses unsupported systems before making changes.
func (c *Client) PrepareServer(ctx context.Context) error {
	c.report("Checking server...")
	osInfo, err := c.serverOS(ctx)
	if err != nil {
		return err
	}
	if err = c.UseServer(ctx); err != nil {
		return errors.New("deploy: passwordless sudo required: sudo -n true")
	}

	_, dockerErr := c.run(ctx, []string{"docker", "info"}, nil)
	_, composeErr := c.run(ctx, []string{"docker", "compose", "version"}, nil)
	if dockerErr != nil && composeErr == nil {
		c.report("Starting Docker daemon...")
		if _, err = c.run(ctx, []string{"systemctl", "enable", "--now", "docker"}, nil); err != nil {
			return err
		}
		if _, err = c.run(ctx, []string{"docker", "info"}, nil); err != nil {
			return err
		}
	}
	if composeErr != nil {
		c.report("Installing Docker and Compose...")
		arch, err := c.run(ctx, []string{"dpkg", "--print-architecture"}, nil)
		if err != nil {
			return err
		}
		steps := remote.DockerInstallSteps(osInfo, strings.TrimSpace(string(arch)))
		if len(steps) == 0 {
			return errors.New("deploy: unsupported Docker architecture")
		}
		for _, step := range steps {
			if _, err = c.run(ctx, step.Args, bytes.NewReader(step.Stdin)); err != nil {
				return err
			}
		}
	}
	return c.EnsureDirs(ctx)
}

// EnsureDirs prepares the private upload directories without installing Docker.
func (c *Client) EnsureDirs(ctx context.Context) error {
	_, err := c.run(ctx, []string{"install", "-d", "-m", "0700", "-o", "root", "-g", "root", root, root + "/store", root + "/store/.incoming", root + "/bin"}, nil)
	return err
}

// serverOS reads and validates the server's operating system once.
func (c *Client) serverOS(ctx context.Context) (remote.OS, error) {
	if c.osInfo != nil {
		return *c.osInfo, nil
	}
	b, err := c.run(ctx, []string{"cat", "/etc/os-release"}, nil)
	if err != nil {
		return remote.OS{}, err
	}
	osInfo, err := remote.ParseOSRelease(b)
	if err != nil {
		return remote.OS{}, err
	}
	c.osInfo = &osInfo
	return osInfo, nil
}

// serverMachine returns the machine name uname reports, asking the server once.
func (c *Client) serverMachine(ctx context.Context) (string, error) {
	if c.machine == "" {
		out, err := c.run(ctx, []string{"uname", "-m"}, nil)
		if err != nil {
			return "", err
		}
		c.machine = strings.TrimSpace(string(out))
	}
	return c.machine, nil
}

func randomName() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

// UploadGeneration stages a regular-file-only tar and publishes only after
// checking every file remotely. A failed transfer never becomes a store entry.
func (c *Client) UploadGeneration(ctx context.Context, g *generation.Generation) (result error) {
	if g == nil || !idRE.MatchString(g.Manifest.ID) || g.Manifest.Version != 1 || g.Manifest.Olym != c.Version {
		return errors.New("deploy: invalid generation or version")
	}
	m := g.Manifest
	m.ID = ""
	canonical, err := encode.Canonical(m)
	if err != nil || generation.Hash(canonical) != g.Manifest.ID {
		return errors.New("deploy: manifest id mismatch")
	}
	var uploaded generation.Manifest
	if json.Unmarshal(g.Files["manifest.json"], &uploaded) != nil {
		return errors.New("deploy: invalid manifest file")
	}
	a, _ := json.Marshal(uploaded)
	b, _ := json.Marshal(g.Manifest)
	if !bytes.Equal(a, b) || len(g.Files["compose.yaml"]) == 0 {
		return errors.New("deploy: generation files disagree with manifest")
	}
	entries := map[string]map[string][]byte{}
	declared := map[string]bool{"compose.yaml": true, "manifest.json": true}
	for name, tool := range g.Manifest.Tools {
		if !stack.ValidName(name) || !idRE.MatchString(tool.Hash) {
			return errors.New("deploy: invalid tool name or hash")
		}
		files := map[string][]byte{}
		for p, hash := range tool.Files {
			if !path.IsAbs(p) || path.Clean(p) != p || p == "/" {
				return errors.New("deploy: invalid container path")
			}
			rel := "store/" + tool.Hash + "/files/" + strings.TrimPrefix(p, "/")
			data, ok := g.Files[rel]
			if !ok || generation.Hash(data) != hash {
				return errors.New("deploy: manifest file hash mismatch")
			}
			declared[rel] = true
			files["files/"+strings.TrimPrefix(p, "/")] = data
		}
		if len(files) > 0 {
			entries[tool.Hash] = files
		}
	}
	for p := range g.Files {
		if !declared[p] {
			return errors.New("deploy: undeclared generation file")
		}
	}
	c.report("Uploading generation...")
	for _, hash := range schema.Keys(entries) {
		if err := c.uploadEntry(ctx, hash, entries[hash]); err != nil {
			return err
		}
	}
	return c.uploadEntry(ctx, "gen-"+g.Manifest.ID, map[string][]byte{"compose.yaml": g.Files["compose.yaml"], "manifest.json": g.Files["manifest.json"]})
}

func (c *Client) uploadEntry(ctx context.Context, entry string, files map[string][]byte) (result error) {
	var err error
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	for _, p := range schema.Keys(files) {
		if p == "." || path.IsAbs(p) || path.Clean(p) != p || strings.HasPrefix(p, "../") || strings.ContainsAny(p, "\n\r\\") {
			return errors.New("deploy: unsafe generation path")
		}
		data := files[p]
		if err = tw.WriteHeader(&tar.Header{Name: p, Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err = tw.Write(data); err != nil {
			return err
		}
	}
	if err = tw.Close(); err != nil {
		return err
	}
	destination := root + "/store/" + entry
	if _, err = c.run(ctx, []string{"test", "-e", destination}, nil); err == nil {
		if c.verifyFiles(ctx, destination, files) != nil {
			// Running containers mount this entry, so it is never rewritten
			// outside the activator's lock.
			return errors.New("deploy: " + destination + " was changed on the server and is in use; Olympus will not overwrite it. Restore or remove it by hand, then apply again")
		}
		return nil
	}
	suffix, err := randomName()
	if err != nil {
		return err
	}
	stage := root + "/store/.incoming/" + suffix
	if _, err = c.run(ctx, []string{"mkdir", "-m", "0700", stage}, nil); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, e := c.run(cleanup, []string{"rm", "-rf", "--", stage}, nil)
		if result == nil {
			result = e
		}
	}()
	if _, err = c.run(ctx, []string{"tar", "-x", "-f", "-", "--no-same-owner", "-C", stage}, &archive); err != nil {
		return err
	}
	// Tool entries contain only rendered files. The store itself is root-only,
	// while files bind-mounted from it must be readable by the container user.
	if !strings.HasPrefix(entry, "gen-") {
		if _, err = c.run(ctx, []string{"chmod", "-R", "u=rwX,go=rX", "--", stage}, nil); err != nil {
			return err
		}
	}
	if err = c.verifyFiles(ctx, stage, files); err != nil {
		return err
	}
	out, err := c.run(ctx, []string{"mv", "-T", "-n", "-v", "--", stage, destination}, nil)
	if err != nil {
		return err
	}
	// A reported rename published the bytes verified above. Anything else means
	// another run created the entry first, so check what is there.
	if strings.HasPrefix(string(out), "renamed ") {
		return nil
	}
	return c.verifyFiles(ctx, destination, files)
}

func (c *Client) verifyFiles(ctx context.Context, dir string, files map[string][]byte) error {
	paths := make([]string, 0, len(files))
	for _, p := range schema.Keys(files) {
		paths = append(paths, dir+"/"+p)
	}
	sums, err := remote.SHA256Sums(ctx, func(ctx context.Context, args []string) ([]byte, error) { return c.run(ctx, args, nil) }, paths)
	if err != nil {
		return errors.New("deploy: uploaded file checksum mismatch")
	}
	for p, data := range files {
		if sums[dir+"/"+p] != fmt.Sprintf("%x", sha256.Sum256(data)) {
			return errors.New("deploy: uploaded file checksum mismatch")
		}
	}
	return nil
}

// Release checksums for the Linux activator (amd64 and arm64), embedded at build time via -ldflags.
// Package-level mutable state is permitted here as an exception for linker injection.
var (
	// ReleaseChecksumLinuxAmd64 is the expected SHA-256 digest of the linux/amd64 activator.
	ReleaseChecksumLinuxAmd64 = ""
	// ReleaseChecksumLinuxArm64 is the expected SHA-256 digest of the linux/arm64 activator.
	ReleaseChecksumLinuxArm64 = ""
)

// ExpectedChecksum returns the package-level expected release checksum for an architecture.
func ExpectedChecksum(arch string) string {
	switch arch {
	case "x86_64", "amd64":
		return ReleaseChecksumLinuxAmd64
	case "aarch64", "arm64":
		return ReleaseChecksumLinuxArm64
	default:
		return ""
	}
}

// ExpectedReleaseChecksum returns the release checksum for the given server architecture.
func (c *Client) ExpectedReleaseChecksum(arch string) string {
	if c.ReleaseChecksums != nil {
		if sum, ok := c.ReleaseChecksums[arch]; ok {
			return sum
		}
	}
	return ExpectedChecksum(arch)
}

// CheckReleaseBuild rejects release clients without their embedded checksums.
func CheckReleaseBuild(version string) error {
	if version != eval.DevelopmentVersion && (ExpectedChecksum("amd64") == "" || ExpectedChecksum("arm64") == "") {
		return errors.New("deploy: release build missing activator checksums")
	}
	return nil
}

// checkReleaseChecksum enforces rule A12 before an activator is uploaded or run.
// A release build must embed the checksum for the server architecture. A
// development build has no release checksum to compare against, so it refuses by
// default and requires the explicit -unsafe-dev-activator opt-in (F3).
func (c *Client) checkReleaseChecksum(arch string) error {
	if c.ExpectedReleaseChecksum(arch) != "" {
		return nil
	}
	if c.Version != eval.DevelopmentVersion {
		return errors.New("deploy: release build missing activator checksum for server architecture")
	}
	if !c.UnsafeDevActivator {
		return errors.New("deploy: development build has no release checksum for the server architecture; pass -unsafe-dev-activator to upload and run it anyway")
	}
	return nil
}

func bundledActivator(arch string) (string, error) {
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	default:
		return "", errors.New("deploy: unsupported server architecture")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), "olym-activator_linux_"+arch), nil
}

// UploadActivator makes this version's activator the server's current one. The
// transfer is skipped when the server already holds the expected bytes: the
// release checksum, or the local build for a development client (rule A12).
func (c *Client) UploadActivator(ctx context.Context, localPath string) error {
	if !versionRE.MatchString(c.Version) {
		return errors.New("deploy: invalid activator version")
	}
	if c.VerifyActivator(ctx, localPath) != nil {
		c.report("Uploading activator...")
		if err := c.installActivator(ctx, localPath); err != nil {
			return err
		}
	}
	_, err := c.run(ctx, []string{"ln", "-sfn", "--", path.Base(c.binary), root + "/bin/olym"}, nil)
	return err
}

// installActivator accepts a local Linux binary, including an explicit development
// build, and verifies it against the release checksum if available (rule A12).
func (c *Client) installActivator(ctx context.Context, localPath string) (result error) {
	arch, err := c.serverMachine(ctx)
	if err != nil {
		return err
	}
	if err := c.checkReleaseChecksum(arch); err != nil {
		return err
	}
	if localPath == "" {
		localPath, err = bundledActivator(arch)
		if err != nil {
			return err
		}
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return errors.New("deploy: cannot read activator")
	}
	file, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return errors.New("deploy: activator must be a Linux ELF binary")
	}
	defer file.Close()
	if (arch != "x86_64" || file.Machine != elf.EM_X86_64) && (arch != "aarch64" || file.Machine != elf.EM_AARCH64) {
		return errors.New("deploy: activator architecture mismatch")
	}
	actualChecksum := fmt.Sprintf("%x", sha256.Sum256(data))
	expected := c.ExpectedReleaseChecksum(arch)
	if expected != "" && actualChecksum != expected {
		return errors.New("deploy: activator checksum does not match release build")
	}
	suffix, err := randomName()
	if err != nil {
		return err
	}
	tmp := root + "/bin/.incoming-" + suffix
	dest := root + "/bin/olym-" + c.Version
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, e := c.run(cleanup, []string{"rm", "-f", "--", tmp}, nil)
		if result == nil {
			result = e
		}
	}()
	if _, err = c.run(ctx, []string{"install", "-m", "0755", "/dev/stdin", tmp}, bytes.NewReader(data)); err != nil {
		return err
	}
	if err = c.verifyBinary(ctx, tmp, actualChecksum); err != nil {
		return err
	}
	if _, err = c.run(ctx, []string{"mv", "-T", "--", tmp, dest}, nil); err != nil {
		return err
	}
	c.binary = dest
	c.checksum = actualChecksum
	return nil
}

// ToolSecrets matches the activator's stdin payload format.
type ToolSecrets struct {
	Secrets     map[string]string `json:"secrets,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
}

// SendSecrets writes only the declared tool secrets. Remote output is discarded.
func (c *Client) SendSecrets(ctx context.Context, m generation.Manifest, tools map[string]ToolSecrets) error {
	for tool, values := range tools {
		declared, ok := m.Tools[tool]
		if !ok {
			return errors.New("deploy: undeclared secret tool")
		}
		for name := range values.Secrets {
			found := false
			for _, s := range declared.Secrets {
				if s == name {
					found = true
				}
			}
			if !found {
				return errors.New("deploy: undeclared secret")
			}
		}
	}
	data, err := json.Marshal(struct {
		Version int                    `json:"version"`
		Tools   map[string]ToolSecrets `json:"tools"`
	}{1, tools})
	if err != nil {
		return errors.New("deploy: cannot encode secrets")
	}
	suffix, err := randomName()
	if err != nil {
		return err
	}
	c.report("Uploading secrets...")
	c.payload = "secrets-" + suffix + ".incoming"
	_, err = c.run(ctx, []string{"install", "-m", "0600", "/dev/stdin", root + "/" + c.payload}, bytes.NewReader(data))
	return err
}

// Activate starts a detached transient service and confirms over a fresh SSH
// connection. The returned code follows TRD 10.1, including lock contention.
func (c *Client) Activate(ctx context.Context, id string) (int, error) {
	if !idRE.MatchString(id) {
		return 1, errors.New("deploy: invalid generation id")
	}
	return c.transition(ctx, "activate", id)
}

// Rollback switches the server back to the previous generation via the detached activator.
func (c *Client) Rollback(ctx context.Context) (int, error) { return c.transition(ctx, "rollback", "") }

func (c *Client) transition(ctx context.Context, command, id string) (int, error) {
	if c.binary == "" || c.Reconnect == nil {
		return 1, errors.New("deploy: activator upload and reconnect are required")
	}
	if err := c.verifyBinary(ctx, c.binary, c.checksum); err != nil {
		return 1, err
	}
	var out []byte
	var err error
	// An earlier activation of this same id may still have an awaiting state.
	// Never confirm a nonce that existed before this service was launched.
	var previous activate.State
	if data, e := c.run(ctx, []string{"cat", root + "/state.json"}, nil); e == nil {
		_ = json.Unmarshal(data, &previous)
	}
	suffix, err := randomName()
	if err != nil {
		return 1, err
	}
	unit := "olympus-" + command + "-" + suffix
	args := []string{"systemd-run", "--quiet", "--unit", unit, "--property=Type=exec", "--property=RemainAfterExit=yes", "--property=StandardOutput=null", "--property=StandardError=null", c.binary, command, "--server", "-request", suffix}
	if c.ConfirmTimeout != "" {
		args = append(args, "-confirm-timeout", c.ConfirmTimeout)
	}
	if command == "activate" {
		if c.payload != "" {
			args = append(args, "-payload", c.payload)
		}
		if c.ExpectedCurrent != nil {
			args = append(args, "-expected-current", *c.ExpectedCurrent)
		}
		if c.ExpectedBaseline != "" {
			if !idRE.MatchString(c.ExpectedBaseline) {
				return 1, errors.New("deploy: invalid secret baseline digest")
			}
			args = append(args, "-expected-baseline", c.ExpectedBaseline)
		}
		args = append(args, id)
	}
	if command == "rollback" && c.ExpectedRollback != (activate.RollbackPair{}) {
		args = append(args, "-expected-current-gen", strconv.Itoa(c.ExpectedRollback.Current),
			"-expected-target-gen", strconv.Itoa(c.ExpectedRollback.Target))
	}
	if _, err = c.run(ctx, args, nil); err != nil {
		return 1, err
	}
	c.lastGeneration = 0
	if command == "rollback" {
		c.report("Starting rollback on server...")
	} else {
		c.report("Starting activation on server...")
	}
	confirmed := false
	lastStep := ""
	interval := c.PollInterval
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
	// Pulls and builds take minutes, so polls spread out to five intervals (one
	// second by default) and return to one once the server awaits confirmation.
	maxDelay := 5 * interval
	if timeout, e := time.ParseDuration(c.ConfirmTimeout); e == nil {
		// A slow poll must not use up a short confirmation window.
		maxDelay = max(interval, min(maxDelay, timeout/10))
	}
	delay := interval
	for {
		// systemd is authoritative for completion, including failures before state.json.
		out, err = c.run(ctx, []string{"systemctl", "show", unit, "--property=LoadState", "--property=ActiveState", "--property=SubState", "--property=ExecMainStatus", "--property=ExecMainCode"}, nil)
		if err != nil {
			return 1, err
		}
		props := map[string]string{}
		for line := range strings.SplitSeq(string(out), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if ok {
				props[k] = v
			}
		}
		vanished := props["LoadState"] == "not-found" || props["ActiveState"] == "inactive" && props["SubState"] == "dead"
		if vanished {
			stateBytes, e := c.run(ctx, []string{"cat", root + "/state.json"}, nil)
			var state activate.State
			if e == nil && json.Unmarshal(stateBytes, &state) == nil && state.Version == 1 && state.Request == suffix {
				switch state.Status {
				case activate.StatusConfirmed:
					c.lastGeneration = state.Generation
					return 0, nil
				case activate.StatusRolledBack:
					return 3, errors.New("deploy: activation failed; server rolled back")
				case activate.StatusRollbackFailed:
					return 5, errors.New("deploy: activation failed and the server could not roll back; it may be down")
				}
			}
			return 1, errors.New("deploy: detached activation unit vanished before it finished")
		}
		if props["SubState"] == "exited" || props["ActiveState"] == "failed" || props["ActiveState"] == "inactive" && props["ExecMainCode"] != "0" {
			// Keep the result until it has been read, then release the transient unit.
			_, _ = c.run(ctx, []string{"systemctl", "stop", unit}, nil)
			_, _ = c.run(ctx, []string{"systemctl", "reset-failed", unit}, nil)
			switch props["ExecMainStatus"] {
			case "0":
				if props["ExecMainCode"] == "1" {
					if stateBytes, e := c.run(ctx, []string{"cat", root + "/state.json"}, nil); e == nil {
						var state activate.State
						if json.Unmarshal(stateBytes, &state) == nil && state.Version == 1 && state.Request == suffix {
							c.lastGeneration = state.Generation
						}
					}
					return 0, nil
				}
			case "3":
				return 3, errors.New("deploy: activation failed; server rolled back")
			case "9":
				return 1, activate.ErrBaselineChanged
			case "8":
				return 1, activate.ErrRollbackChanged
			case "7": // the activator's code for 3 caused by a full disk
				return 3, fmt.Errorf("deploy: activation failed; server rolled back: %w", activate.ErrDiskFull)
			case "4":
				return 4, errors.New("deploy: another olym run holds the server lock; try again when it finishes")
			case "6":
				return 1, errors.New("deploy: no previous generation can be restored: none exists, or its secrets differ; apply the older stack file instead")
			case "5":
				return 5, errors.New("deploy: activation failed and the server could not roll back; it may be down")
			}
			return 1, errors.New("deploy: activation failed; inspect server logs")
		}
		if !confirmed {
			stateBytes, e := c.run(ctx, []string{"cat", root + "/state.json"}, nil)
			var state activate.State
			if e == nil && json.Unmarshal(stateBytes, &state) == nil && state.Version == 1 && state.Request == suffix {
				if state.Step != "" && state.Step != lastStep {
					lastStep = state.Step
					if label := stepLabel(state.Step); label != "" {
						c.report(label)
					}
				}
				if (id == "" || state.ID == id) && state.Status == activate.StatusAwaiting && state.Nonce != "" && state.Nonce != previous.Nonce && time.Now().Before(state.Deadline) {
					delay = interval
					fresh, e := c.Reconnect()
					if e == nil {
						args := []string{c.binary, "confirm", state.ID, state.Nonce}
						if c.sudo {
							args = remote.Sudo(args)
						}
						_, _, e = fresh.Run(ctx, args, nil)
						_ = fresh.Close()
						if e == nil {
							confirmed = true
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return 1, ctx.Err()
		case <-time.After(delay):
		}
		delay = min(2*delay, maxDelay)
	}
}

func stepLabel(step string) string {
	switch step {
	case activate.StepPulling:
		return "Pulling container images..."
	case activate.StepBuilding:
		return "Building recipe images..."
	case activate.StepStarting:
		return "Starting containers..."
	case activate.StepHealth:
		return "Waiting for health checks..."
	case activate.StepPostInstall:
		return "Running post-install hooks..."
	case activate.StepConfirm:
		return "Confirming deployment over a fresh SSH connection..."
	default:
		return ""
	}
}

// verifyBinary runs the activator's version command only after its bytes match
// checksum (rule A12).
func (c *Client) verifyBinary(ctx context.Context, binary, checksum string) error {
	out, err := c.run(ctx, []string{"sha256sum", "--", binary}, nil)
	if err != nil || len(strings.Fields(string(out))) == 0 || strings.Fields(string(out))[0] != checksum {
		return errors.New("deploy: activator checksum mismatch")
	}
	out, err = c.run(ctx, []string{binary, "version"}, nil)
	if err != nil || strings.TrimSpace(string(out)) != c.Version {
		return errors.New("deploy: activator version mismatch")
	}
	return nil
}

// CommandError retains only an exit status, never potentially secret stderr.
type CommandError struct {
	Operation string
	Code      int
}

// Error returns the formatted failure description for the failed deploy command.
func (e *CommandError) Error() string {
	if e.Code == 4 {
		return "deploy: another olym run holds the server lock; try again when it finishes"
	}
	return "deploy: " + e.Operation + " failed"
}

// ExitCode extracts the exit code from an error returned by deploy commands, defaulting to 1.
func ExitCode(err error) int {
	var e *CommandError
	if errors.As(err, &e) && (e.Code == 3 || e.Code == 4 || e.Code == 5) {
		return e.Code
	}
	return 1
}
