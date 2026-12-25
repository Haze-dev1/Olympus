package remote

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyKnownConnects(t *testing.T) {
	hostKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, hostKey, pub)
	known := knownHostsFile(t, knownhosts.Line([]string{addr}, hostKey.PublicKey()))

	confirmCalled := false
	c, err := dialTest(t, Config{
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		Host:              addr,
		User:              "tester",
		KeyFile:           keyFile,
		KnownHosts:        known,
		Confirm:           func(string, string) bool { confirmCalled = true; return true },
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	if confirmCalled {
		t.Fatal("Confirm was called for a known host")
	}
}

func TestHostKeyUnknownPrompts(t *testing.T) {
	hostKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, hostKey, pub)

	var gotHost, gotFingerprint string
	c, err := dialTest(t, Config{
		Host:       addr,
		User:       "tester",
		KeyFile:    keyFile,
		KnownHosts: knownHostsFile(t),
		Confirm: func(host, fingerprint string) bool {
			gotHost, gotFingerprint = host, fingerprint
			return true
		},
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	if gotHost != addr {
		t.Errorf("Confirm host = %q, want %q", gotHost, addr)
	}
	if want := ssh.FingerprintSHA256(hostKey.PublicKey()); gotFingerprint != want {
		t.Errorf("Confirm fingerprint = %q, want %q", gotFingerprint, want)
	}
}

func TestHostKeyUnknownRefused(t *testing.T) {
	hostKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, hostKey, pub)

	_, err := dialTest(t, Config{
		Host:       addr,
		User:       "tester",
		KeyFile:    keyFile,
		KnownHosts: knownHostsFile(t),
	})
	if err == nil {
		t.Fatal("Dial succeeded for an unknown host with no confirm")
	}
	if !strings.Contains(err.Error(), "unknown host key") {
		t.Fatalf("error = %v, want it to mention an unknown host key", err)
	}
}

func TestHostKeyChangedRefused(t *testing.T) {
	hostKey := newSigner(t)
	otherKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, hostKey, pub)
	known := knownHostsFile(t, knownhosts.Line([]string{addr}, otherKey.PublicKey()))

	confirmCalled := false
	_, err := dialTest(t, Config{
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		Host:              addr,
		User:              "tester",
		KeyFile:           keyFile,
		KnownHosts:        known,
		Confirm:           func(string, string) bool { confirmCalled = true; return true },
	})
	if err == nil {
		t.Fatal("Dial succeeded for a changed host key")
	}
	if !strings.Contains(err.Error(), "changed") {
		t.Fatalf("error = %v, want it to mention a changed host key", err)
	}
	if confirmCalled {
		t.Fatal("Confirm was called for a changed host key")
	}
}

func TestConfirmedHostIsSaved(t *testing.T) {
	hostKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, hostKey, pub)
	known := knownHostsFile(t)

	prompts := 0
	cfg := Config{
		Host:       addr,
		User:       "tester",
		KeyFile:    keyFile,
		KnownHosts: known,
		Confirm:    func(string, string) bool { prompts++; return true },
	}
	c, err := dialTest(t, cfg)
	if err != nil {
		t.Fatalf("first Dial: %v", err)
	}
	c.Close()
	if prompts != 1 {
		t.Fatalf("prompts after the first connection = %d, want 1", prompts)
	}

	c, err = dialTest(t, cfg)
	if err != nil {
		t.Fatalf("second Dial: %v", err)
	}
	c.Close()
	if prompts != 1 {
		t.Fatalf("second connection prompted again; prompts = %d", prompts)
	}

	data, err := os.ReadFile(known)
	if err != nil {
		t.Fatalf("read known_hosts: %v", err)
	}
	if n := strings.Count(string(data), knownhosts.Normalize(addr)); n != 1 {
		t.Errorf("known_hosts has %d entries for %s, want 1:\n%s", n, knownhosts.Normalize(addr), data)
	}
	info, err := os.Stat(known)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("known_hosts mode = %o, want 600", perm)
	}
}

func TestSavedHostThenChangedKeyRefused(t *testing.T) {
	hostKey := newSigner(t)
	otherKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr, stop := listenTestServer(t, "127.0.0.1:0", hostKey, pub)
	known := knownHostsFile(t)

	prompts := 0
	cfg := Config{
		Host:       addr,
		User:       "tester",
		KeyFile:    keyFile,
		KnownHosts: known,
		Confirm:    func(string, string) bool { prompts++; return true },
	}
	c, err := dialTest(t, cfg)
	if err != nil {
		t.Fatalf("first Dial: %v", err)
	}
	c.Close()
	stop()

	_, stop = listenTestServer(t, addr, otherKey, pub)
	t.Cleanup(stop)

	_, err = dialTest(t, cfg)
	if err == nil {
		t.Fatal("Dial succeeded after the saved host key changed")
	}
	if !strings.Contains(err.Error(), "changed") {
		t.Fatalf("error = %v, want it to mention a changed host key", err)
	}
	if prompts != 1 {
		t.Fatalf("Confirm called %d times; a changed key must not prompt", prompts)
	}
}

func TestAppendKnownHostNormalizesAndDeduplicates(t *testing.T) {
	path := knownHostsFile(t)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	key := newSigner(t).PublicKey()
	host := "127.0.0.1:2222"
	for i := 0; i < 2; i++ {
		if err := appendKnownHost(path, host, key); err != nil {
			t.Fatalf("appendKnownHost: %v", err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "[127.0.0.1]:2222"); n != 1 {
		t.Errorf("known_hosts has %d entries for the non-22 port, want 1:\n%s", n, data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("known_hosts mode = %o, want 600", perm)
	}
}

func TestRunQuotesArgumentsAndSendsStdin(t *testing.T) {
	hostKey := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, hostKey, pub)
	known := knownHostsFile(t, knownhosts.Line([]string{addr}, hostKey.PublicKey()))
	c, err := Dial(Config{Host: addr, User: "tester", KeyFile: keyFile, KnownHosts: known, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()
	ctx := context.Background()

	hostile := []string{
		"two words",
		`quote'and"double`,
		"$(id)",
		"`id`",
		"line1\nline2",
		"; echo pwned",
		"&& echo pwned",
		"* ? [a-z]",
	}
	for _, in := range hostile {
		out, _, err := c.Run(ctx, []string{"printf", "%s", in}, nil)
		if err != nil {
			t.Fatalf("Run printf %q: %v", in, err)
		}
		if string(out) != in {
			t.Errorf("Run printf %q round-tripped to %q", in, out)
		}
	}

	out, _, err := c.Run(ctx, []string{"printf", "%s|%s", "a b", `c'd$e`}, nil)
	if err != nil {
		t.Fatalf("Run printf multi-arg: %v", err)
	}
	if want := `a b|c'd$e`; string(out) != want {
		t.Errorf("multi-arg round-trip = %q, want %q", out, want)
	}

	out, _, err = c.Run(ctx, []string{"cat"}, strings.NewReader("hunter2 secret"))
	if err != nil {
		t.Fatalf("Run cat: %v", err)
	}
	if string(out) != "hunter2 secret" {
		t.Errorf("stdin round-trip = %q, want the secret", out)
	}

	_, stderr, err := c.Run(ctx, []string{"sh", "-c", "echo boom >&2; exit 7"}, nil)
	if err == nil {
		t.Fatal("Run of a failing command returned no error")
	}
	if !strings.Contains(string(stderr), "boom") {
		t.Errorf("stderr = %q, want it to contain the command's output", stderr)
	}
	if strings.Contains(err.Error(), "boom") {
		t.Errorf("error %q embeds stderr, which may leak a secret", err)
	}
}

func TestRunCancelDuringOutput(t *testing.T) {
	host := newSigner(t)
	keyFile, pub := writeClientKey(t)
	addr := startTestServer(t, host, pub)
	known := knownHostsFile(t, knownhosts.Line([]string{addr}, host.PublicKey()))
	c, err := dialTest(t, Config{Host: addr, User: "tester", KeyFile: keyFile, KnownHosts: known})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in, feed := io.Pipe()
	defer feed.Close()
	done := make(chan struct{})
	var out, stderr []byte
	go func() {
		defer close(done)
		out, stderr, err = c.Run(ctx, []string{"sh", "-c", "printf err >&2; cat"}, in)
	}()

	// Exceed the SSH channel window so cat must be streaming before we
	// cancel. Keep stdin open so the command cannot exit on its own.
	written := make(chan error, 1)
	go func() {
		_, err := feed.Write(make([]byte, 4<<20))
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command did not start streaming")
	}
	cancel()
	select {
	case <-done:
		if !errors.Is(err, context.Canceled) || len(out) == 0 || string(stderr) != "err" {
			t.Fatalf("got %d stdout bytes, stderr %q, error %v, want output on both streams and context.Canceled", len(out), stderr, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled command did not return")
	}
	if _, _, err := c.Run(t.Context(), []string{"true"}, nil); err != nil {
		t.Fatalf("reusing connection after cancellation: %v", err)
	}
}

func TestKnownAlgorithmsSkipsUnparseableLines(t *testing.T) {
	hostKey := newSigner(t)
	addr := "127.0.0.1:2222"
	validLine := knownhosts.Line([]string{addr}, hostKey.PublicKey())
	known := knownHostsFile(t,
		"# comment line",
		"",
		"not a valid known_hosts entry",
		"example.test unsupported-key-type AAAA",
		validLine,
	)

	got := knownAlgorithms(addr, known)
	if len(got) != 1 || got[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("knownAlgorithms = %v, want [%s]", got, ssh.KeyAlgoED25519)
	}
}

// --- test helpers: an in-process SSH server, keys and known_hosts files ---

func dialTest(t *testing.T, cfg Config) (*Client, error) {
	t.Helper()
	cfg.Timeout = 5 * time.Second
	return Dial(cfg)
}

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return signer
}

func writeClientKey(t *testing.T) (string, ssh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	path := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("public key: %v", err)
	}
	return path, sshPub
}

func knownHostsFile(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}
	return path
}

func startTestServer(t *testing.T, hostKey ssh.Signer, clientKey ssh.PublicKey) string {
	t.Helper()
	addr, stop := listenTestServer(t, "127.0.0.1:0", hostKey, clientKey)
	t.Cleanup(stop)
	return addr
}

// listenTestServer starts an in-process SSH server and returns its address and a
// stop function, so a test can rebind the same address with a different host key.
func listenTestServer(t *testing.T, addr string, hostKey ssh.Signer, clientKey ssh.PublicKey) (string, func()) {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), clientKey.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("remote_test: unknown client key")
		},
	}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listen %s: %v", addr, err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveConn(conn, cfg)
		}
	}()
	stop := func() {
		_ = ln.Close()
		<-done
	}
	return ln.Addr().String(), stop
}

func serveConn(conn net.Conn, cfg *ssh.ServerConfig) {
	defer conn.Close()
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "only session channels")
			continue
		}
		ch, sreqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		go serveSession(ch, sreqs)
	}
}

// serveSession runs the exec request's command through the local shell. The
// command string is already the caller's quoted argument list.
func serveSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if err := ssh.Unmarshal(req.Payload, &payload); err != nil {
			_ = req.Reply(false, nil)
			return
		}
		_ = req.Reply(true, nil)
		cmd := exec.Command("/bin/sh", "-c", payload.Command)
		cmd.Stdin = ch
		cmd.Stdout = ch
		cmd.Stderr = ch.Stderr()
		status := 0
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				status = exit.ExitCode()
			} else {
				status = 1
			}
		}
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
		return
	}
}

func TestKeepAlive(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reply    bool
		requests int
	}{
		{"negative reply", true, 2}, {"stalled", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := newSigner(t)
			cfg := &ssh.ServerConfig{NoClientAuth: true}
			cfg.AddHostKey(host)
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			received := make(chan string, 2)
			go func() {
				nc, e := ln.Accept()
				if e != nil {
					return
				}
				defer nc.Close()
				sc, _, requests, e := ssh.NewServerConn(nc, cfg)
				if e != nil {
					return
				}
				defer sc.Close()
				for req := range requests {
					select {
					case received <- req.Type:
					default:
					}
					if tc.reply {
						_ = req.Reply(false, nil)
					}
				}
			}()
			var raw net.Conn
			conn, err := handshake(ln.Addr().String(), time.Second, &raw, &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.FixedHostKey(host.PublicKey())})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			c := Client{conn: conn, stopKeepAlive: cancel}
			defer c.Close()
			done := make(chan struct{})
			go func() { defer close(done); keepAlive(ctx, conn, raw, 100*time.Millisecond) }()
			for range tc.requests {
				select {
				case name := <-received:
					if name != "keepalive@openssh.com" {
						t.Fatal(name)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("no keepalive")
				}
			}
			if tc.reply {
				_ = c.Close()
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("keepalive did not exit")
			}
			if !tc.reply {
				if _, err := conn.NewSession(); err == nil {
					t.Fatal("stalled transport remained open")
				}
			}
		})
	}
}
