// Package stack loads inputs without resolving or retaining secret values.
package stack

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Haze-dev1/Olympus/internal/schema"
)

type Server struct {
	Host, User     string
	SSHKey         string `json:"ssh_key"`
	Port, Keep     int
	ConfirmTimeout string `json:"confirm_timeout"`
}
type MCP struct {
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}
type Channel struct {
	Token string
	Allow []string
	Roles []string `json:"roles,omitempty"`
}
type Tool struct {
	Recipe   string
	ImageTag string `json:"image_tag"`
	MCPs     []string
	Skills   any
	Secrets  map[string]string
	Channels map[string]Channel
	Ports    struct{ Public []int }
}
type Stack struct {
	Inputs       struct{ Recipes string }
	Server       Server
	MCPs         map[string]MCP
	Skills       []string
	Agents, Apps map[string]Tool
}

func (s Stack) Tools() map[string]Tool {
	out := map[string]Tool{}
	maps.Copy(out, s.Agents)
	maps.Copy(out, s.Apps)
	return out
}

var (
	namePattern           = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	envName               = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	userPattern           = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]{0,31}$`)
	imageTagPattern       = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	hostLabelPattern      = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	allDigitsPattern      = regexp.MustCompile(`^[0-9]+$`)
	zonePattern           = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	telegramUserIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
)

// ValidName reports whether s is a valid Olympus tool or recipe identifier.
func ValidName(s string) bool { return namePattern.MatchString(s) }

// ValidHost reports whether s is a valid IP literal or RFC 1123 hostname
// without ports, brackets, whitespace, control characters, or leading dashes.
func ValidHost(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		if z := addr.Zone(); z != "" && !zonePattern.MatchString(z) {
			return false
		}
		return true
	}
	h := strings.TrimSuffix(s, ".")
	if h == "" || len(h) > 253 {
		return false
	}
	var last string
	for label := range strings.SplitSeq(h, ".") {
		if len(label) == 0 || len(label) > 63 || !hostLabelPattern.MatchString(label) {
			return false
		}
		last = label
	}
	return !allDigitsPattern.MatchString(last)
}

// ValidUser reports whether s is a safe POSIX SSH username.
func ValidUser(s string) bool { return userPattern.MatchString(s) }

// ValidImageTag reports whether s matches the OCI/Docker tag grammar.
func ValidImageTag(s string) bool { return imageTagPattern.MatchString(s) }

// ValidTelegramUserID reports whether s is a positive numeric Telegram user ID.
func ValidTelegramUserID(s string) bool { return telegramUserIDPattern.MatchString(s) }

func Load(file string) (*Stack, *schema.Document) {
	b, err := ReadLimited(file)
	if err != nil {
		d := &schema.Document{File: file}
		if errors.Is(err, os.ErrNotExist) {
			d.Errors = append(d.Errors, schema.Diagnostic{File: file, Message: "file not found; create " + file + " (see README.md or examples/) or pass -f <file>"})
		} else {
			d.Add("", "cannot read stack file")
		}
		return nil, d
	}
	return Parse(file, b)
}
func Parse(file string, b []byte) (*Stack, *schema.Document) {
	d := schema.Parse(file, b, "stack")
	if len(d.Errors) > 0 {
		return nil, d
	}
	var s Stack
	if d.Decode(&s) != nil {
		d.Add("", "cannot decode stack")
		return nil, d
	}
	if len(s.Agents)+len(s.Apps) == 0 {
		d.Add("", "at least one tool is required")
	}
	for _, group := range []string{"agents", "apps"} {
		tools := s.Agents
		if group == "apps" {
			tools = s.Apps
		}
		for _, name := range schema.Keys(tools) {
			p := schema.Child("/"+group, name)
			t := tools[name]
			if !ValidName(name) {
				d.Add(p, "tool name must match ^[a-z][a-z0-9-]{0,30}$")
			}
			if _, exists := s.Agents[name]; group == "apps" && exists {
				d.Add(p, "tool name is already used under agents")
			}
			if t.ImageTag != "" && !ValidImageTag(t.ImageTag) {
				d.Add(p+"/image_tag", "image_tag must match ^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$")
			}
			for i, m := range t.MCPs {
				if _, ok := s.MCPs[m]; !ok {
					d.Add(fmt.Sprintf("%s/mcps/%d", p, i), "MCP reference is not defined under mcps")
				}
			}
			for _, key := range schema.Keys(t.Secrets) {
				if !fullReference(t.Secrets[key]) {
					d.Add(schema.Child(p+"/secrets", key), "secret must be a single ${NAME} reference")
				}
			}
			for _, key := range schema.Keys(t.Channels) {
				chPath := schema.Child(p+"/channels", key)
				if !fullReference(t.Channels[key].Token) {
					d.Add(chPath+"/token", "channel token must be a single ${NAME} reference")
				}
				if key == "telegram" {
					for i, id := range t.Channels[key].Allow {
						if !ValidTelegramUserID(id) {
							d.Add(fmt.Sprintf("%s/allow/%d", chPath, i), "telegram allow entry must be a numeric user ID")
						}
					}
				}
			}
			if skills, ok := t.Skills.([]any); ok {
				for i, v := range skills {
					found := false
					for _, decl := range s.Skills {
						if decl == v {
							found = true
						}
					}
					if !found {
						d.Add(fmt.Sprintf("%s/skills/%d", p, i), "skill is not declared at top level")
					}
				}
			}
		}
	}
	for _, name := range schema.Keys(s.MCPs) {
		p := schema.Child("/mcps", name)
		m := s.MCPs[name]
		if (m.Command == "") == (m.URL == "") {
			d.Add(p, "MCP must specify exactly one of command or url")
		}
		if m.URL != "" {
			u, err := url.Parse(m.URL)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
				d.Add(p+"/url", "expected HTTP(S) URL without credentials")
			}
			if err == nil && u.Scheme == "http" && len(m.Headers) > 0 {
				d.Add(p+"/url", "an MCP server with headers must use https")
			}
			if len(m.Args) > 0 || len(m.Env) > 0 {
				d.Add(p, "HTTP MCP cannot have args or env")
			}
			if m.Transport != "" && m.Transport != "http" && m.Transport != "sse" {
				d.Add(p+"/transport", `must be "http" or "sse"`)
			}
		}
		if m.Command != "" && len(m.Headers) > 0 {
			d.Add(p, "stdio MCP cannot have headers")
		}
		if m.Command != "" && m.Transport != "" {
			d.Add(p, "stdio MCP cannot have transport")
		}
	}
	if !ValidHost(s.Server.Host) {
		d.Add("/server/host", "expected a valid hostname or IP address")
	}
	if s.Server.User != "" && !ValidUser(s.Server.User) {
		d.Add("/server/user", "expected a valid SSH username")
	}
	if s.Server.ConfirmTimeout != "" {
		dur, err := time.ParseDuration(s.Server.ConfirmTimeout)
		if err != nil || dur <= 0 || dur > MaxConfirmTimeout {
			d.Add("/server/confirm_timeout", "expected a positive duration of at most 24h")
		}
	}
	return &s, d
}

// MaxConfirmTimeout bounds how long the activator waits for a confirmation.
const MaxConfirmTimeout = 24 * time.Hour

func fullReference(s string) bool { a := schema.Variables(s); return len(a) == 1 && s == "${"+a[0]+"}" }

// CheckEnv reports missing or malformed variables. Values are discarded here:
// they are never stored or returned to evaluation.
func CheckEnv(d *schema.Document, stackFile string) {
	if len(d.References) == 0 {
		return
	}
	file := filepath.Join(filepath.Dir(stackFile), ".env")
	needed := map[string]bool{}
	for name := range d.References {
		needed[name] = true
	}
	_, statErr := os.Stat(file)
	missingFile := errors.Is(statErr, os.ErrNotExist)
	values, line, err := ReadEnv(file, needed)
	if err != nil {
		d.Errors = append(d.Errors, schema.Diagnostic{File: file, Line: line, Column: 1, Message: err.Error()})
	}
	for _, name := range schema.Keys(d.References) {
		if _, ok := values[name]; !ok {
			msg := "missing variable " + name + " in " + file
			if missingFile {
				msg = "missing variable " + name + " (" + file + " does not exist; create it with mode 0600)"
			}
			for _, p := range d.References[name] {
				d.Add(p, msg)
			}
		}
	}
}

// ReadLimited reads a user-supplied input, stopping just past the 4 MiB document
// limit so an oversized file is rejected without being held in memory.
func ReadLimited(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 4<<20+1))
}
