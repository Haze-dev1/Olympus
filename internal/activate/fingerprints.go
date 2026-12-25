package activate

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Haze-dev1/Olympus/internal/generation"
)

// Fingerprints bind both declared secret values and their environment delivery
// to a server-specific key. Values and the key never enter a manifest or argv.
func Fingerprints(key []byte, secrets, environment map[string]string) map[string]string {
	result := map[string]string{}
	for kind, values := range map[string]map[string]string{"secret": secrets, "env": environment} {
		for name, value := range values {
			h := hmac.New(sha256.New, key)
			h.Write([]byte(kind + "\x00" + name + "\x00" + value))
			result[kind+":"+name] = hex.EncodeToString(h.Sum(nil))
		}
	}
	return result
}

func (a *Activator) serverKey() ([]byte, error) {
	p := filepath.Join(a.root(), "key")
	b, err := os.ReadFile(p)
	if err == nil {
		if len(b) != 32 {
			return nil, errors.New("activate: invalid server key")
		}
		return b, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("activate: cannot read server key")
	}
	b = make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return nil, err
	}
	// Atomic: a full disk must not leave a short key that breaks every later run.
	if err := writeFile(p, b, 0o600); err != nil {
		return nil, errors.New("activate: cannot write server key")
	}
	return b, nil
}

func readFingerprints(p string) (map[string]string, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var m map[string]string
	if err != nil || json.Unmarshal(b, &m) != nil || m == nil {
		return nil, errors.New("activate: cannot read secret fingerprints")
	}
	return m, nil
}

// BaselineDigest hashes the sorted JSON map of server-side HMAC fingerprints.
func BaselineDigest(baseline map[string]map[string]string) (string, error) {
	if baseline == nil {
		baseline = map[string]map[string]string{}
	}
	data, err := json.Marshal(baseline)
	if err != nil {
		return "", err
	}
	return generation.Hash(data), nil
}

// checkBaseline mirrors deploy.Client.SecretState for the desired tools.
// A missing file is absent from the baseline, while a stored {} is present.
func (a *Activator) checkBaseline(t target) error {
	baseline := make(map[string]map[string]string, len(t.manifest.Tools))
	for name := range t.manifest.Tools {
		fp, err := readFingerprints(filepath.Join(a.secretsDir(name), "fingerprints.json"))
		if err != nil {
			return err
		}
		if fp != nil {
			baseline[name] = fp
		}
	}
	digest, err := BaselineDigest(baseline)
	if err != nil {
		return err
	}
	if digest != a.ExpectedBaseline {
		return ErrBaselineChanged
	}
	return nil
}
