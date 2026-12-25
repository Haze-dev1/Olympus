package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/Haze-dev1/Olympus/internal/activate"
	"github.com/Haze-dev1/Olympus/internal/remote"
)

// UseServer checks privilege without installing anything, for read and cleanup
// commands. A successful check is reused for the rest of the connection.
func (c *Client) UseServer(ctx context.Context) error {
	if c.privilegeKnown {
		return nil
	}
	c.sudo = false
	b, err := c.run(ctx, []string{"id", "-u"}, nil)
	if err != nil {
		return err
	}
	c.sudo = string(b) != "0\n" && string(b) != "0"
	if c.sudo {
		if _, err = c.run(ctx, []string{"true"}, nil); err != nil {
			return errors.New("deploy: passwordless sudo required: sudo -n true")
		}
	}
	c.privilegeKnown = true
	return nil
}

// GC runs the server collector and returns its JSON summary.
func (c *Client) GC(ctx context.Context, keep int) ([]byte, error) {
	if keep < 1 {
		return nil, errors.New("gc: keep must be positive")
	}
	return c.run(ctx, []string{c.binary, "gc", "--server", "-keep", strconv.Itoa(keep)}, nil)
}

// RollbackTarget reads the current generation number and the one a rollback
// would restore. If either is unavailable, the CLI asks a generic question.
func (c *Client) RollbackTarget(ctx context.Context) (current, target int) {
	link, err := c.run(ctx, []string{"readlink", "--", root + "/current"}, nil)
	if err != nil {
		return 0, 0
	}
	list, err := c.run(ctx, []string{"ls", "-1", "--", root + "/generations"}, nil)
	if err != nil {
		return 0, 0
	}
	current, err = strconv.Atoi(path.Base(strings.TrimSpace(string(link))))
	if err != nil {
		return 0, 0
	}
	for name := range strings.FieldsSeq(string(list)) {
		if n, err := strconv.Atoi(name); err == nil && n < current && n > target {
			target = n
		}
	}
	if target == 0 {
		return 0, 0
	}
	// A dangling link must not cause the prompt to suggest an older generation.
	if _, err := c.run(ctx, []string{"test", "-d", path.Join(root, "generations", strconv.Itoa(target))}, nil); err != nil {
		return 0, 0
	}
	return current, target
}

// CheckRollback explains known store and OpenCode rollback refusals.
func (c *Client) CheckRollback(ctx context.Context) error {
	b, err := c.run(ctx, []string{c.binary, "rollback", "--server", "-check"}, nil)
	if err != nil {
		return nil
	}
	if strings.TrimSpace(string(b)) == `"unsafe_opencode"` {
		return activate.ErrUnsafeOpenCode
	}
	var missing activate.MissingStoreError
	if json.Unmarshal(b, &missing) != nil || len(missing.Entries) == 0 {
		return nil
	}
	return &missing
}

// Destroy removes the project's containers and, with data, its volumes and
// server state. Otherwise it returns the names of the volumes it kept, or nil
// when the server could not list them.
func (c *Client) Destroy(ctx context.Context, data bool) ([]string, error) {
	args := []string{c.binary, "destroy", "--server"}
	if data {
		args = append(args, "--delete-data")
	}
	b, err := c.run(ctx, args, nil)
	if err != nil || data {
		return nil, err
	}
	var volumes []string
	if json.Unmarshal(b, &volumes) != nil {
		return nil, nil
	}
	return volumes, nil
}

// SecretState reads only key material and fingerprints over verified SSH.
// Missing metadata is allowed only on a server with no current generation.
func (c *Client) SecretState(ctx context.Context, tools []string, haveCurrent bool) ([]byte, map[string]map[string]string, error) {
	key, err := c.run(ctx, []string{"head", "-c", "33", "--", root + "/key"}, nil)
	if err != nil && !haveCurrent {
		return nil, map[string]map[string]string{}, nil
	}
	if err != nil || len(key) != 32 {
		return nil, nil, errors.New("plan: missing or invalid server fingerprint key")
	}
	fingerprints := map[string]map[string]string{}
	for _, tool := range tools {
		b, e := c.run(ctx, []string{"head", "-c", "1048577", "--", root + "/secrets/" + tool + "/fingerprints.json"}, nil)
		if e != nil {
			continue
		}
		var fp map[string]string
		if len(b) > 1<<20 || json.Unmarshal(b, &fp) != nil {
			return nil, nil, errors.New("plan: invalid secret fingerprints")
		}
		fingerprints[tool] = fp
	}
	return key, fingerprints, nil
}

// Status queries the verified activator, or returns nil on a server with neither a current generation nor a journal.
func (c *Client) Status(ctx context.Context, local string) ([]byte, error) {
	args := []string{"test", "-e", root + "/current", "-o", "-e", root + "/state.json"}
	if c.sudo {
		args = remote.Sudo(args)
	}
	if _, _, err := c.Conn.Run(ctx, args, nil); err != nil {
		var exit interface{ ExitStatus() int }
		if errors.As(err, &exit) && exit.ExitStatus() == 1 {
			return nil, nil
		}
		return nil, errors.New("status: cannot check server state")
	}
	if err := c.VerifyActivator(ctx, local); err != nil {
		return nil, err
	}
	return c.run(ctx, []string{c.binary, "status", "--server", "--json"}, nil)
}

// ReadConfig requests a bounded store file from the verified activator.
func (c *Client) ReadConfig(ctx context.Context, hash, relative string, limit int, digest string) ([]byte, error) {
	return c.run(ctx, []string{c.binary, "read-config", "--server", hash, relative, strconv.Itoa(limit), digest}, nil)
}

// VerifyActivator permits read-only commands without uploading a binary. It
// applies the same checksum and version checks as deployment (rule A12).
func (c *Client) VerifyActivator(ctx context.Context, local string) error {
	arch, err := c.serverMachine(ctx)
	if err != nil {
		return err
	}
	if err := c.checkReleaseChecksum(arch); err != nil {
		return err
	}
	expected := c.ExpectedReleaseChecksum(arch)
	if local == "" {
		if expected != "" {
			c.binary = root + "/bin/olym-" + c.Version
			c.checksum = expected
			return c.verifyBinary(ctx, c.binary, c.checksum)
		}
		local, err = bundledActivator(arch)
		if err != nil {
			return err
		}
	}
	b, err := os.ReadFile(local)
	if err != nil {
		return errors.New("deploy: cannot read activator")
	}
	actual := fmt.Sprintf("%x", sha256.Sum256(b))
	if expected != "" && actual != expected {
		return errors.New("deploy: activator checksum does not match release build")
	}
	c.binary = root + "/bin/olym-" + c.Version
	c.checksum = actual
	return c.verifyBinary(ctx, c.binary, c.checksum)
}
