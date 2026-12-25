package recipe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const base = "name: demo\nkind: harness\nimage: example/demo:1\nvolumes: {data: /opt/demo}\n"

func TestRecipeValidation(t *testing.T) {
	cases := []struct{ name, input, want string }{
		{"valid", base, ""},
		{"channel missing allow mapping", base + "supports: {channels: {telegram: {env: {token: TG}}}}\n", "allow environment variable"},
		{"channel empty allow mapping", base + "supports: {channels: {telegram: {env: {token: TG, allow: ''}}}}\n", "string must not be empty"},
		{"unknown", base + "unknown: true\n", "unknown field"},
		{"kind", strings.Replace(base, "harness", "root-shell", 1), "allowed choice"},
		{"hook string", base + "hooks: {post_install: 'sh -c evil'}\n", "expected array"},
		{"hook args", base + "hooks: {post_install: [demo, setup]}\n", ""},
		{"repeated hook args", base + "hooks: {post_install: [cp, -a, /x, /x]}\n", ""},
		{"repeated command args", base + "command: [cp, -a, /x, /x]\n", ""},
		{"repeated health command args", base + "health: {command: [cp, -a, /x, /x]}\n", ""},
		{"traversal", base + "templates: [{src: hi.tmpl, dst: /opt/demo/../outside}]\n", "inside a tool volume"},
		{"outside", base + "supports: {mcps: {file: /etc/config.yaml, format: yaml, style: hermes, key: servers}}\n", "inside a tool volume"},
		{"mcp sse unsupported", base + "supports: {mcps: {file: /opt/demo/mcp.yaml, format: yaml, style: hermes, key: servers, sse: false}}\n", ""},
		{"mcp sse supported", base + "supports: {mcps: {file: /opt/demo/mcp.yaml, format: yaml, style: hermes, key: servers, sse: true}}\n", ""},
		{"prefix", base + "templates: [{src: hi.tmpl, dst: /opt/demo-other/config}]\n", "inside a tool volume"},
		{"source traversal", base + "templates: [{src: ../hi.tmpl, dst: /opt/demo/hi}]\n", "confined relative"},
		{"volume root", strings.Replace(base, "/opt/demo", "/", 1), "invalid volume"},
		{"volume traversal", strings.Replace(base, "/opt/demo", "/opt/../demo", 1), "invalid volume"},
		{"overlap", strings.Replace(base, "{data: /opt/demo}", "{data: /opt/demo, sub: /opt/demo/sub}", 1), "must not overlap"},
		{"variable in image", strings.Replace(base, "example/demo:1", "${IMAGE}", 1), "secret-capable"},
		{"valid min ram", base + "resources: {min_ram: 4GB}\n", ""},
		{"bad min ram", base + "resources: {min_ram: lots}\n", "expected a size"},
		{"valid runtime", base + "runtime: {shm_size: 1g, stop_grace_period: 60s, no_new_privileges: true, seccomp: profile.json}\n", ""},
		{"bad shm size", base + "runtime: {shm_size: 1 litre}\n", "positive size"},
		{"zero shm size", base + "runtime: {shm_size: '0'}\n", "positive size"},
		{"bad grace", base + "runtime: {stop_grace_period: soon}\n", "positive duration"},
		{"negative grace", base + "runtime: {stop_grace_period: -1s}\n", "positive duration"},
		{"bad bool", base + "runtime: {no_new_privileges: maybe}\n", "expected boolean"},
		{"seccomp url", base + "runtime: {seccomp: 'https://example.test/profile.json'}\n", "not a URL"},
		{"seccomp absolute", base + "runtime: {seccomp: /etc/profile.json}\n", "confined relative"},
		{"seccomp traversal", base + "runtime: {seccomp: ../profile.json}\n", "confined relative"},
		{"build files", base + "build: {src: Dockerfile, dst: /opt/demo/b/Dockerfile, files: [package.json, lock/package-lock.json]}\n", ""},
		{"build file traversal", base + "build: {src: Dockerfile, dst: /opt/demo/b/Dockerfile, files: [../package.json]}\n", "confined relative"},
		{"build file shadows dockerfile", base + "build: {src: Dockerfile, dst: /opt/demo/b/Dockerfile, files: [other/Dockerfile]}\n", "duplicate build file name"},
		{"build file duplicate name", base + "build: {src: Dockerfile, dst: /opt/demo/b/Dockerfile, files: [a/x.json, b/x.json]}\n", "duplicate build file name"},
		{"seccomp no volume", "name: demo\nkind: harness\nimage: example/demo:1\nruntime: {seccomp: profile.json}\n", "requires a tool volume"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, d := Parse("recipe.yaml", []byte(tc.input))
			var messages []string
			for _, e := range d.Errors {
				if e.Line < 1 || e.Column < 1 {
					t.Fatal(e)
				}
				messages = append(messages, e.Message)
			}
			got := strings.Join(messages, "\n")
			if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("want %q, got %q", tc.want, got)
			}
		})
	}
}
func TestConfinement(t *testing.T) {
	r := &Recipe{Volumes: map[string]string{"data": "/opt/demo"}}
	for _, p := range []string{"../escape", "/opt/demo/../escape", "/etc/passwd", "/opt/demo-other/file", "/opt/demo", "/opt/demo/sub/../../escape", "/opt/demo/\\escape"} {
		if r.Confined(p) {
			t.Fatalf("accepted %q", p)
		}
	}
	if !r.Confined("/opt/demo/config.yaml") {
		t.Fatal("valid destination rejected")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if e := os.WriteFile(outside, []byte("do not copy"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(outside, filepath.Join(root, "link")); e != nil {
		t.Fatal(e)
	}
	if _, e := ReadFile(root, "link"); e == nil {
		t.Fatal("read symlink outside recipe")
	}
	if _, e := ReadFile(root, "../outside"); e == nil {
		t.Fatal("read traversal")
	}
}
func TestMissingRecipeSuggestion(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "observatory"), 0700); err != nil {
		t.Fatal(err)
	}
	_, d := Load(root, "observatry")
	if len(d.Errors) != 1 || !strings.Contains(d.Errors[0].Message, "closest recipe: observatory") {
		t.Fatal(d.Errors)
	}
	if strings.Contains(d.Errors[0].Error(), ":1:1") {
		t.Errorf("got %q, want no position for a missing file", d.Errors[0].Error())
	}
}
