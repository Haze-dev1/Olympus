package eval

import (
	"bytes"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/encode"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/recipe"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

var updateGolden = flag.Bool("update", false, "regenerate committed expected generation")

func sample(t *testing.T) Inputs {
	t.Helper()
	file := "../../testdata/sample/stack.yaml"
	s, d := stack.Load(file)
	if len(d.Errors) > 0 {
		t.Fatal(d.Errors)
	}
	in, errors := Load(s, "../../testdata/sample/recipes", "../../testdata/sample")
	if len(errors) > 0 {
		t.Fatal(errors)
	}
	return in
}
func TestGoldenAndPurity(t *testing.T) {
	in := sample(t)
	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, second) {
		t.Fatal("builds differ")
	}
	if *updateGolden {
		if e := os.RemoveAll("../../testdata/golden"); e != nil {
			t.Fatal(e)
		}
		for p, b := range g.Files {
			target := filepath.Join("../../testdata/golden", p)
			if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(target, b, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	count := 0
	err = filepath.WalkDir("../../testdata/golden", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		rel, e := filepath.Rel("../../testdata/golden", p)
		if e != nil {
			return e
		}
		expected, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		if !bytes.Equal(expected, g.Files[filepath.ToSlash(rel)]) {
			t.Errorf("golden differs: %s", rel)
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != len(g.Files) {
		t.Fatalf("golden has %d files, build has %d", count, len(g.Files))
	}
	shuffled := []byte("agents:\n  research:\n    secrets: {github-token: '${GH_TOKEN}'}\n    mcps: [github]\n    recipe: observatory\nmcps:\n  github:\n    env: {GITHUB_TOKEN: '${GH_TOKEN}'}\n    args: [stdio]\n    command: github-mcp\nserver: {host: offline.example.test}\n")
	s, d := stack.Parse("stack.yaml", shuffled)
	if len(d.Errors) > 0 {
		t.Fatal(d.Errors)
	}
	in.Stack = s
	reordered, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(g, reordered) {
		t.Fatal("reordering stack keys changes generation")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "stack.yaml")
	for _, value := range []string{"OLYM_SENTINEL_first_private_value", "OLYM_SENTINEL_second_private_value"} {
		if e := os.WriteFile(filepath.Join(dir, ".env"), []byte("GH_TOKEN="+value+"\n"), 0600); e != nil {
			t.Fatal(e)
		}
		_, d := stack.Parse(file, shuffled)
		stack.CheckEnv(d, file)
		if len(d.Errors) > 0 {
			t.Fatal(d.Errors)
		}
		built, e := Build(in)
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(g, built) {
			t.Fatal("secret value changes build")
		}
		for p, b := range built.Files {
			if bytes.Contains(b, []byte(value)) || bytes.Contains(b, []byte("OLYM_SENTINEL_")) {
				t.Fatalf("secret appears in %s", p)
			}
		}
	}
	config := g.Files["store/"+g.Manifest.Tools["research"].Hash+"/files/opt/observatory/config.yaml"]
	if !bytes.Contains(config, []byte("${GITHUB_TOKEN}")) {
		t.Fatal("MCP runtime variable reference missing")
	}
	compose := g.Files["compose.yaml"]
	if !bytes.Contains(compose, []byte("127.0.0.1:8642:8642")) || !bytes.Contains(compose, []byte("/var/lib/olympus/secrets/research/environment")) {
		t.Fatal("private port or env_file missing")
	}
}
func openbot(t *testing.T) *generation.Generation {
	t.Helper()
	file := "../../testdata/openbot/stack.yaml"
	s, d := stack.Load(file)
	if len(d.Errors) > 0 {
		t.Fatal(d.Errors)
	}
	in, errors := Load(s, "../../recipes", "../../testdata/openbot")
	if len(errors) > 0 {
		t.Fatal(errors)
	}
	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestOpenBotGolden(t *testing.T) {
	g := openbot(t)
	if *updateGolden {
		if e := os.RemoveAll("../../testdata/golden-openbot"); e != nil {
			t.Fatal(e)
		}
		for p, b := range g.Files {
			target := filepath.Join("../../testdata/golden-openbot", p)
			if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(target, b, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	count := 0
	err := filepath.WalkDir("../../testdata/golden-openbot", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		rel, e := filepath.Rel("../../testdata/golden-openbot", p)
		if e != nil {
			return e
		}
		expected, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		if !bytes.Equal(expected, g.Files[filepath.ToSlash(rel)]) {
			t.Errorf("golden differs: %s", rel)
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != len(g.Files) {
		t.Fatalf("golden has %d files, build has %d", count, len(g.Files))
	}
	tool := g.Manifest.Tools["openbot"]
	if tool.Image != "ghcr.io/nightly-labs/openbot:0.62.0" {
		t.Fatalf("unexpected image %q", tool.Image)
	}
	compose := string(g.Files["compose.yaml"])
	for _, want := range []string{
		"shm_size: 1g",
		"stop_grace_period: 60s",
		"no-new-privileges:true",
		"seccomp=/var/lib/olympus/store/" + tool.Hash + "/files/data/.olympus/seccomp.json",
		"source: openbot_data",
		"name: olympus_openbot_data",
		"target: /data",
	} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose lacks %q:\n%s", want, compose)
		}
	}
	if strings.Contains(compose, "ports:") {
		t.Fatal("openbot publishes a port")
	}
	health := g.Manifest.Tools["openbot"].Health.Command
	if strings.Join(health, " ") != "openbot status" {
		t.Fatalf("unexpected health command %v", health)
	}
}

func TestManagedFormatsPreserveBase(t *testing.T) {
	for _, format := range []string{"yaml", "json", "toml"} {
		t.Run(format, func(t *testing.T) {
			in := sample(t)
			r := in.Recipes["observatory"]
			r.Supports.MCPs.Format = format
			r.Supports.MCPs.File = "/opt/observatory/config." + format
			r.Templates[0].Dst = r.Supports.MCPs.File
			seed, e := encode.Marshal(format, map[string]any{"model": "local-test-model", "mcp_servers": map[string]any{"stale": "gone"}})
			if e != nil {
				t.Fatal(e)
			}
			in.Templates["observatory"][r.Templates[0].Src] = seed
			g, e := Build(in)
			if e != nil {
				t.Fatal(e)
			}
			b := g.Files["store/"+g.Manifest.Tools["research"].Hash+"/files/opt/observatory/config."+format]
			doc, e := encode.Unmarshal(format, b)
			if e != nil {
				t.Fatal(e)
			}
			if doc["model"] != "local-test-model" {
				t.Fatal("base config lost")
			}
			servers := doc["mcp_servers"].(map[string]any)
			if _, ok := servers["stale"]; ok {
				t.Fatal("managed key not replaced")
			}
			if servers["github"] == nil {
				t.Fatal("missing MCP entry")
			}
		})
	}
}
func TestBuildRejectsUnsafeDestination(t *testing.T) {
	in := sample(t)
	in.Recipes["observatory"].Templates[0].Dst = "/opt/observatory/../escape"
	if _, err := Build(in); err == nil {
		t.Fatal("builder trusted unsafe destination")
	}
}
func TestRenderingFailuresAndWarnings(t *testing.T) {
	cases := []struct {
		name   string
		change func(Inputs)
		want   string
	}{
		{"unsupported MCP", func(in Inputs) { in.Recipes["observatory"].Supports.MCPs = nil }, "warning"},
		{"undeclared secret", func(in Inputs) { in.Recipes["observatory"].Secrets = map[string]recipe.Secret{} }, "not declared"},
		{"missing MCP secret mapping", func(in Inputs) { v := in.Stack.Agents["research"]; v.Secrets = nil; in.Stack.Agents["research"] = v }, `add "github-token: ${GH_TOKEN}" under research.secrets`},
		{"template error", func(in Inputs) { in.Templates["observatory"]["SOUL.md.tmpl"] = []byte("{{.Secrets.login}}") }, "template execution failed"},
		{"empty channel allow", func(in Inputs) {
			v := in.Stack.Agents["research"]
			v.Channels = map[string]stack.Channel{"telegram": {Token: "${TG}"}}
			in.Stack.Agents["research"] = v
		}, "allow-list"},
		{"unsupported channel", func(in Inputs) {
			v := in.Stack.Agents["research"]
			v.Channels = map[string]stack.Channel{"telegram": {Token: "${TG}", Allow: []string{"123456789"}}}
			in.Stack.Agents["research"] = v
		}, "not supported"},
		{"missing channel allow mapping", func(in Inputs) {
			in.Recipes["observatory"].Supports.Channels = map[string]recipe.Channel{"telegram": {Env: map[string]string{"token": "TELEGRAM_TOKEN"}}}
			in.Recipes["observatory"].Secrets["tg"] = recipe.Secret{Env: "TELEGRAM_TOKEN"}
			v := in.Stack.Agents["research"]
			v.Secrets["tg"] = "${TG}"
			v.Channels = map[string]stack.Channel{"telegram": {Token: "${TG}", Allow: []string{"123456789"}}}
			in.Stack.Agents["research"] = v
		}, "allow environment variable"},
		{"non-numeric telegram allow", func(in Inputs) {
			in.Recipes["observatory"].Supports.Channels = map[string]recipe.Channel{
				"telegram": {Env: map[string]string{"token": "TELEGRAM_TOKEN", "allow": "TELEGRAM_ALLOW"}},
			}
			in.Recipes["observatory"].Secrets["tg"] = recipe.Secret{Env: "TELEGRAM_TOKEN"}
			v := in.Stack.Agents["research"]
			v.Secrets["tg"] = "${TG}"
			v.Channels = map[string]stack.Channel{"telegram": {Token: "${TG}", Allow: []string{"@alice"}}}
			in.Stack.Agents["research"] = v
		}, "numeric user ID"},
		{"unsupported channel roles", func(in Inputs) {
			in.Recipes["observatory"].Supports.Channels = map[string]recipe.Channel{
				"telegram": {Env: map[string]string{"token": "TELEGRAM_TOKEN", "allow": "TELEGRAM_ALLOW"}},
			}
			in.Recipes["observatory"].Secrets["tg"] = recipe.Secret{Env: "TELEGRAM_TOKEN"}
			v := in.Stack.Agents["research"]
			v.Secrets["tg"] = "${TG}"
			v.Channels = map[string]stack.Channel{"telegram": {Token: "${TG}", Allow: []string{"123456789"}, Roles: []string{"admin"}}}
			in.Stack.Agents["research"] = v
		}, "does not support roles"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			tc.change(in)
			g, e := Build(in)
			if tc.want == "warning" {
				if e != nil || len(g.Warnings) != 1 {
					t.Fatalf("%v %v", g, e)
				}
				return
			}
			if e == nil || !strings.Contains(e.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, e)
			}
		})
	}
}
func TestDiagnosticsLoadedRecipe(t *testing.T) {
	s := sample(t).Stack
	_, errors := Load(s, t.TempDir(), ".")
	if len(errors) == 0 {
		t.Fatal("missing recipe accepted")
	}
	for _, e := range errors {
		if got, want := e.Error(), `research: recipe "observatory" not found`; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestConfinedSkillsAndUnsupportedWarning(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "skills", "research")
	if e := os.MkdirAll(skillDir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Research\nCite sources.\n"), 0600); e != nil {
		t.Fatal(e)
	}
	in := sample(t)
	in.Stack.Skills = []string{"./skills/research"}
	tool := in.Stack.Agents["research"]
	tool.Skills = "all"
	in.Stack.Agents["research"] = tool
	loaded, diagnostics := Load(in.Stack, "../../testdata/sample/recipes", dir)
	if len(diagnostics) > 0 {
		t.Fatal(diagnostics)
	}
	g, e := Build(loaded)
	if e != nil || len(g.Warnings) != 1 {
		t.Fatalf("missing unsupported skills warning: %v %v", g, e)
	}
	loaded.Recipes["observatory"].Supports.Skills = &recipe.Skills{Dir: "/opt/observatory/skills", Mode: "mount"}
	g, e = Build(loaded)
	if e != nil {
		t.Fatal(e)
	}
	if len(g.Files["store/"+g.Manifest.Tools["research"].Hash+"/files/opt/observatory/skills/research/SKILL.md"]) == 0 {
		t.Fatal("missing skill")
	}
	if e := os.Symlink(filepath.Join(skillDir, "SKILL.md"), filepath.Join(skillDir, "link")); e != nil {
		t.Fatal(e)
	}
	_, diagnostics = Load(in.Stack, "../../testdata/sample/recipes", dir)
	if len(diagnostics) == 0 {
		t.Fatal("skill symlink accepted")
	}
}

func TestVolumeNamesCannotCollideAcrossTools(t *testing.T) {
	in := sample(t)
	r := in.Recipes["observatory"]
	r.Volumes = map[string]string{"c": "/opt/observatory"}
	r.Ports = nil
	other := *r
	other.Name = "alternate"
	other.Volumes = map[string]string{"b-c": "/opt/observatory"}
	in.Recipes["alternate"] = &other
	in.Templates["alternate"] = in.Templates["observatory"]
	tool := in.Stack.Agents["research"]
	otherTool := tool
	otherTool.Recipe = "alternate"
	in.Stack.Agents = map[string]stack.Tool{"a-b": tool, "a": otherTool}
	g, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	compose, e := encode.Unmarshal("yaml", g.Files["compose.yaml"])
	if e != nil {
		t.Fatal(e)
	}
	volumes := compose["volumes"].(map[string]any)
	if len(volumes) != 2 || volumes["a-b_c"] == nil || volumes["a_b-c"] == nil {
		t.Fatal("volume identity collided across tools")
	}
}

func TestTOMLSeedRetainsInteger(t *testing.T) {
	in := sample(t)
	r := in.Recipes["observatory"]
	r.Supports.MCPs.Format = "toml"
	r.Supports.MCPs.File = "/opt/observatory/config.toml"
	r.Templates[0].Dst = r.Supports.MCPs.File
	in.Templates["observatory"][r.Templates[0].Src] = []byte("port = 8642\nlarge = 9007199254740993\n")
	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	output := g.Files["store/"+g.Manifest.Tools["research"].Hash+"/files/opt/observatory/config.toml"]
	if !bytes.Contains(output, []byte("port = 8642\n")) || !bytes.Contains(output, []byte("large = 9007199254740993\n")) {
		t.Fatalf("seed integers changed: %s", output)
	}
}

func TestUnchangedToolKeepsMountSource(t *testing.T) {
	in := sample(t)
	// A second instance needs its own host port.
	other := *in.Recipes["observatory"]
	other.Ports = []int{9999}
	in.Recipes["other"], in.Templates["other"] = &other, in.Templates["observatory"]
	extra := in.Stack.Agents["research"]
	extra.Recipe = "other"
	in.Stack.Agents["second"] = extra
	first, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	delete(in.Stack.Agents, "second")
	second, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if first.Manifest.ID == second.Manifest.ID {
		t.Fatal("generation did not change")
	}
	if first.Manifest.Tools["research"].Hash != second.Manifest.Tools["research"].Hash {
		t.Fatal("unchanged tool hash changed")
	}
	a, _ := encode.Unmarshal("yaml", first.Files["compose.yaml"])
	b, _ := encode.Unmarshal("yaml", second.Files["compose.yaml"])
	if !reflect.DeepEqual(a["services"].(map[string]any)["research"], b["services"].(map[string]any)["research"]) {
		t.Fatal("unchanged service changed")
	}
	hash := first.Manifest.Tools["research"].Hash
	if !bytes.Contains(first.Files["compose.yaml"], []byte("/var/lib/olympus/store/"+hash+"/files/")) {
		t.Fatal("mount is not content addressed")
	}
}

func TestRuntimeOptions(t *testing.T) {
	in := sample(t)
	r := in.Recipes["observatory"]
	r.Writable = []string{"/opt/observatory/config.yaml"}
	r.Runtime = &recipe.Runtime{ShmSize: "1g", StopGracePeriod: "60s", NoNewPrivileges: true, Seccomp: "profile.json"}
	in.Templates["observatory"][r.Runtime.Seccomp] = []byte(`{"defaultAction":"SCMP_ACT_ERRNO"}`)
	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	tool := g.Manifest.Tools["research"]
	target := "/opt/observatory/.olympus/seccomp.json"
	if tool.Files[target] != generation.Hash(in.Templates["observatory"][r.Runtime.Seccomp]) {
		t.Fatal("seccomp profile is not a hashed tool file")
	}
	store := "store/" + tool.Hash + "/files" + target
	if !bytes.Equal(g.Files[store], in.Templates["observatory"][r.Runtime.Seccomp]) {
		t.Fatal("seccomp profile is not in the content-addressed store")
	}
	compose := string(g.Files["compose.yaml"])
	for _, want := range []string{"shm_size: 1g", "stop_grace_period: 60s", "no-new-privileges:true", "seccomp=/var/lib/olympus/" + store} {
		if !strings.Contains(compose, want) {
			t.Fatalf("compose lacks %q:\n%s", want, compose)
		}
	}

	doc, err := encode.Unmarshal("yaml", g.Files["compose.yaml"])
	if err != nil {
		t.Fatal(err)
	}
	services := object(t, object(t, doc, "compose")["services"], "services")
	main := object(t, services["research"], "research")
	init := object(t, services["research-init"], "research-init")
	if got, want := init["security_opt"], main["security_opt"]; !reflect.DeepEqual(got, want) {
		t.Errorf("init security_opt = %v, want %v", got, want)
	}
	if script := init["entrypoint"].([]any)[2].(string); strings.Contains(script, "cp -a ") {
		t.Error("init copy preserves the store owner's metadata")
	}

	in.Templates["observatory"][r.Runtime.Seccomp] = []byte(`{"defaultAction":"SCMP_ACT_ALLOW"}`)
	changed, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Manifest.Tools["research"].Hash == tool.Hash {
		t.Fatal("changed seccomp profile did not change the tool hash")
	}
}

func TestPostInstallManifest(t *testing.T) {
	g, err := Build(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Tools map[string]struct {
			PostInstall []string `json:"post_install"`
		}
	}
	if err := json.Unmarshal(g.Files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	got := manifest.Tools["research"].PostInstall
	if want := []string{"observatory", "initialize"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("post-install args got %q, want %q", got, want)
	}
}

func TestImageTagValidation(t *testing.T) {
	cases := []struct {
		name    string
		base    string
		tag     string
		want    string
		wantErr bool
	}{
		{name: "empty preserves base", base: "repo/tool:1.0", tag: "", want: "repo/tool:1.0"},
		{name: "valid semver tag", base: "repo/tool:1.0", tag: "v2.3.4-alpine", want: "repo/tool:v2.3.4-alpine"},
		{name: "digest base rejected", base: "repo/tool@sha256:abc", tag: "1.0", wantErr: true},
		{name: "leading dash", base: "repo/tool:1.0", tag: "-flag", wantErr: true},
		{name: "leading dot", base: "repo/tool:1.0", tag: ".hidden", wantErr: true},
		{name: "path traversal", base: "repo/tool:1.0", tag: "../escape", wantErr: true},
		{name: "digest injection", base: "repo/tool:1.0", tag: "1.0@sha256:deadbeef", wantErr: true},
		{name: "colon injection", base: "repo/tool:1.0", tag: "1.0:extra", wantErr: true},
		{name: "whitespace", base: "repo/tool:1.0", tag: "1.0 latest", wantErr: true},
		{name: "control char", base: "repo/tool:1.0", tag: "1.0\nlatest", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Image(tc.base, tc.tag)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Image(%q, %q) = %q, want error", tc.base, tc.tag, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Image(%q, %q) unexpected error: %v", tc.base, tc.tag, err)
			}
			if got != tc.want {
				t.Fatalf("Image(%q, %q) = %q, want %q", tc.base, tc.tag, got, tc.want)
			}
		})
	}
}
