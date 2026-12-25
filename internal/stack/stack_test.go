package stack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const valid = "server:\n  host: example.test\nagents:\n  assistant:\n    recipe: observatory\n"

func TestValidation(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"valid", valid, ""},
		{"unknown root", valid + "surprise: true\n", "unknown field"},
		{"unknown nested", strings.Replace(valid, "host: example.test", "host: example.test\n  wrong: 1", 1), "unknown field"},
		{"name", strings.Replace(valid, "assistant:", "Bad_Name:", 1), "tool name"},
		{"duplicate name", valid + "apps:\n  assistant: {recipe: observatory}\n", "already used"},
		{"missing recipe", strings.Replace(valid, "recipe: observatory", "mcps: []", 1), "missing required field recipe"},
		{"empty tools", "server: {host: example.test}\n", "at least one tool"},
		{"type trap integer", "server: {host: 08}\nagents: {a: {recipe: observatory}}", "expected string"},
		{"type trap bool", "server: {host: false}\nagents: {a: {recipe: observatory}}", "expected string"},
		{"type trap on", "server: {host: example.test, port: on}\nagents: {a: {recipe: observatory}}", "expected integer"},
		{"type trap no", "server: {host: example.test, port: no}\nagents: {a: {recipe: observatory}}", "expected integer"},
		{"out of range", strings.Replace(valid, "host: example.test", "host: example.test\n  port: 65536", 1), "above maximum"},
		{"unknown MCP", strings.Replace(valid, "recipe: observatory", "recipe: observatory\n    mcps: [missing]", 1), "not defined"},
		{"bad interpolation", strings.Replace(valid, "example.test", "${HOST}", 1), "secret-capable"},
		{"interpolated key", valid + "${BAD}: value\n", "forbidden in keys"},
		{"malformed variable", valid + "mcps:\n  github: {command: mcp, env: {AUTH: '${bad-name}'}}", "invalid variable"},
		{"inline secret", valid + "    secrets: {login: inline-forbidden}\n", "single ${NAME}"},
		{"empty allow", valid + "    channels: {telegram: {token: '${TG}', allow: []}}\n", "list must not be empty"},
		{"both transports", valid + "mcps:\n  docs: {command: run, url: https://example.test}\n", "exactly one"},
		{"no transport", valid + "mcps:\n  docs: {args: [stdio]}\n", "exactly one"},
		{"url", valid + "mcps:\n  docs: {url: 'file:///etc/passwd'}\n", "HTTP(S)"},
		{"remote transport", valid + "mcps:\n  docs: {url: https://example.test, transport: sse}\n", ""},
		{"repeated MCP args", valid + "mcps:\n  docs: {command: cp, args: [-a, /x, /x]}\n", ""},
		{"unknown transport", valid + "mcps:\n  docs: {url: https://example.test, transport: ws}\n", "allowed choice"},
		{"stdio transport", valid + "mcps:\n  docs: {command: run, transport: http}\n", "stdio MCP cannot have transport"},
		{"alias", valid + "mcps: &shared {}\napps: *shared\n", "unsupported YAML node"},
		{"tag", valid + "mcps: !!python/object {}\n", "unsupported YAML node"},
		{"multiple documents", valid + "---\nserver: {}\n", "one YAML document"},
		{"duplicate key", valid + "server: {host: duplicate}\n", "invalid YAML"},
		{"syntax", "server: [\n", "invalid YAML"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, d := Parse("stack.yaml", []byte(tc.body))
			messages := []string{}
			for _, e := range d.Errors {
				if e.Line < 1 || e.Column < 1 || e.File != "stack.yaml" {
					t.Fatalf("missing position: %#v", e)
				}
				messages = append(messages, e.Message)
			}
			joined := strings.Join(messages, "\n")
			if tc.want == "" {
				if joined != "" {
					t.Fatal(joined)
				}
			} else if !strings.Contains(joined, tc.want) {
				t.Fatalf("want %q, got %q", tc.want, joined)
			}
		})
	}
}
func TestAllErrorsHaveExactPositions(t *testing.T) {
	_, d := Parse("stack.yaml", []byte("server:\n  host: 123\n  port: bad\nagents:\n  a: {recipe: observatory}\n"))
	if len(d.Errors) != 2 {
		t.Fatalf("got %v", d.Errors)
	}
	if d.Errors[0].Line != 2 || d.Errors[0].Column != 9 || d.Errors[1].Line != 3 || d.Errors[1].Column != 9 {
		t.Fatalf("wrong locations: %v", d.Errors)
	}
}
func TestEnvNamesOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "stack.yaml")
	input := valid + "    secrets: {one: '${AUTH}', two: '${AUTH}'}\n"
	_, d := Parse(file, []byte(input))
	CheckEnv(d, file)
	if len(d.Errors) != 2 {
		t.Fatalf("missing every use: %v", d.Errors)
	}
	for _, e := range d.Errors {
		if !strings.Contains(e.Message, filepath.Join(dir, ".env")) || !strings.Contains(e.Message, "AUTH") {
			t.Fatal(e)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("# names only\nAUTH=OLYM_SENTINEL_private_${NOT_EXPANDED}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, d = Parse(file, []byte(input))
	CheckEnv(d, file)
	if len(d.Errors) != 0 {
		t.Fatal(d.Errors)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("bad name=OLYM_SENTINEL_private\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, d = Parse(file, []byte(input))
	CheckEnv(d, file)
	if len(d.Errors) != 3 {
		t.Fatal(d.Errors)
	}
	for _, e := range d.Errors {
		if strings.Contains(e.Error(), "OLYM_SENTINEL") {
			t.Fatal("secret leaked")
		}
	}
}

func TestReadEnv(t *testing.T) {
	cases := []struct {
		name  string
		file  bool
		value string
		want  string
	}{
		{name: "process environment only"},
		{name: "null byte", file: true, value: "AUTH=before\x00after\n", want: "not supported"},
		{name: "carriage return", file: true, value: "AUTH=before\rinside\n", want: "not supported"},
		{name: "line feed", file: true, value: "AUTH=\"before\nafter\"\n", want: "invalid quoted value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AUTH", "process-only-secret")
			file := filepath.Join(t.TempDir(), ".env")
			if tc.file {
				if err := os.WriteFile(file, []byte(tc.value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			values, _, err := ReadEnv(file, map[string]bool{"AUTH": true})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if _, ok := values["AUTH"]; ok {
					t.Fatal("read process environment value without .env assignment")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got error %v, want error containing %q", err, tc.want)
			}
		})
	}
}

func TestLargeIntegerValidationAndDecode(t *testing.T) {
	body := "server: {host: offline.test, port: 8642, keep: 9007199254740993}\nagents: {demo: {recipe: observatory}}\n"
	s, d := Parse("stack.yaml", []byte(body))
	if len(d.Errors) > 0 {
		t.Fatal(d.Errors)
	}
	if s.Server.Port != 8642 || int64(s.Server.Keep) != 9007199254740993 {
		t.Fatalf("typed integers changed: %#v", s.Server)
	}
}

func TestBoundaryInputValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"valid ipv4 host", "server: {host: 203.0.113.10, user: ubuntu}\nagents: {a: {recipe: observatory, image_tag: v1.2.3-rc_1}}\n", ""},
		{"valid ipv6 host", "server: {host: '2001:db8::1', user: root}\nagents: {a: {recipe: observatory}}\n", ""},
		{"valid ipv6 loopback", "server: {host: '::1', user: ops_user}\nagents: {a: {recipe: observatory}}\n", ""},
		{"valid fqdn trailing dot", "server: {host: srv-01.example.test., user: deploy.1}\nagents: {a: {recipe: observatory}}\n", ""},
		{"valid telegram numeric allow", valid + "    channels: {telegram: {token: '${TG}', allow: ['123456789', '987654321']}}\n", ""},
		{"valid discord allow", valid + "    channels: {discord: {token: '${DC}', allow: ['123456789', 'alice']}}\n", ""},
		{"host leading dash option injection", "server: {host: '-oProxyCommand=id'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"host whitespace", "server: {host: 'example.test bad'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"host control char", "server: {host: \"example.test\\nbad\"}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"host with user", "server: {host: 'root@example.test'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"host with path", "server: {host: 'example.test/path'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"host with port", "server: {host: 'example.test:22'}\nagents: {a: {recipe: observatory}}\n", "valid hostname"},
		{"host bracketed ipv6", "server: {host: '[::1]'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"host invalid ipv4", "server: {host: '999.999.999.999'}\nagents: {a: {recipe: observatory}}\n", "valid hostname"},
		{"host double dot", "server: {host: 'a..example.test'}\nagents: {a: {recipe: observatory}}\n", "valid hostname"},
		{"user leading dash", "server: {host: example.test, user: '-oStrictHostKeyChecking=no'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"user path traversal", "server: {host: example.test, user: '../root'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"user whitespace", "server: {host: example.test, user: 'root user'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"user too long", "server: {host: example.test, user: '" + strings.Repeat("a", 33) + "'}\nagents: {a: {recipe: observatory}}\n", "pattern"},
		{"image_tag leading dash", "server: {host: example.test}\nagents: {a: {recipe: observatory, image_tag: '-bad'}}\n", "pattern"},
		{"image_tag path traversal", "server: {host: example.test}\nagents: {a: {recipe: observatory, image_tag: '../etc'}}\n", "pattern"},
		{"image_tag digest injection", "server: {host: example.test}\nagents: {a: {recipe: observatory, image_tag: '1.0@sha256:abcd'}}\n", "pattern"},
		{"image_tag whitespace", "server: {host: example.test}\nagents: {a: {recipe: observatory, image_tag: '1.0 2.0'}}\n", "pattern"},
		{"image_tag too long", "server: {host: example.test}\nagents: {a: {recipe: observatory, image_tag: '" + strings.Repeat("a", 129) + "'}}\n", "pattern"},
		{"telegram username rejected", valid + "    channels: {telegram: {token: '${TG}', allow: ['@alice']}}\n", "numeric user ID"},
		{"telegram plain name rejected", valid + "    channels: {telegram: {token: '${TG}', allow: ['alice']}}\n", "numeric user ID"},
		{"telegram zero rejected", valid + "    channels: {telegram: {token: '${TG}', allow: ['0']}}\n", "numeric user ID"},
		{"telegram negative rejected", valid + "    channels: {telegram: {token: '${TG}', allow: ['-12345']}}\n", "numeric user ID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, d := Parse("stack.yaml", []byte(tc.body))
			var msgs []string
			for _, e := range d.Errors {
				msgs = append(msgs, e.Message)
			}
			joined := strings.Join(msgs, "\n")
			if tc.want == "" {
				if joined != "" {
					t.Fatalf("unexpected errors: %s", joined)
				}
				return
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("got %q, want substring %q", joined, tc.want)
			}
		})
	}
}
