// Package eval builds generations from validated inputs. It reads no environment,
// network, clock, randomness, or secret values.
package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/Haze-dev1/Olympus/internal/encode"
	"github.com/Haze-dev1/Olympus/internal/generation"
	"github.com/Haze-dev1/Olympus/internal/recipe"
	"github.com/Haze-dev1/Olympus/internal/schema"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

// DevelopmentVersion is the default version string assigned to unversioned local builds.
const DevelopmentVersion = "0.1.0-dev"

// Version is the Olympus CLI version, populated via linker flags (-ldflags -X) during release builds.
// Package-level mutable state is permitted here as an exception for linker injection.
var Version = DevelopmentVersion

// Service describes a Docker Compose service definition generated for a tool.
type Service struct {
	Image       string             `json:"image"`
	User        string             `json:"user,omitempty"`
	Restart     string             `json:"restart"`
	Command     []string           `json:"command,omitempty"`
	Entrypoint  []string           `json:"entrypoint,omitempty"`
	Ports       []string           `json:"ports,omitempty"`
	Volumes     []Mount            `json:"volumes,omitempty"`
	Environment map[string]string  `json:"environment,omitempty"`
	EnvFile     []string           `json:"env_file,omitempty"`
	Build       *ServiceBuild      `json:"build,omitempty"`
	DependsOn   map[string]Depends `json:"depends_on,omitempty"`
	ShmSize     string             `json:"shm_size,omitempty"`
	StopGrace   string             `json:"stop_grace_period,omitempty"`
	SecurityOpt []string           `json:"security_opt,omitempty"`
	Networks    []string           `json:"networks,omitempty"`
	Labels      map[string]string  `json:"labels"`
}

// ServiceBuild describes container build options for a Docker Compose service.
type ServiceBuild struct {
	Context    string            `json:"context"`
	Dockerfile string            `json:"dockerfile"`
	Args       map[string]string `json:"args,omitempty"`
}

// Depends describes a service dependency relationship in Docker Compose.
type Depends struct {
	Condition string `json:"condition"`
}

// Mount describes a volume mount for a Docker Compose service.
type Mount struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// Compose describes the generated Docker Compose project specification.
type Compose struct {
	Name     string                       `json:"name"`
	Services map[string]Service           `json:"services"`
	Volumes  map[string]map[string]string `json:"volumes,omitempty"`
	Networks map[string]map[string]string `json:"networks,omitempty"`
}

// Inputs are collected before evaluation. Keeping file IO outside Build makes
// the evaluator pure and lets tests supply exactly the same bytes twice.
type Inputs struct {
	Revision string
	Images   map[string]string
	// Platforms are the locked image-index platforms per tool. They are not
	// build inputs; the apply preflight compares them with the server.
	Platforms map[string][]string
	Stack     *stack.Stack
	Recipes   map[string]*recipe.Recipe
	Templates map[string]map[string][]byte
	Skills    map[string]map[string][]byte
}

// Load collects stack recipes, templates, and shared skills into pure evaluation inputs.
func Load(s *stack.Stack, root, stackDir string) (Inputs, []schema.Diagnostic) {
	in := Inputs{Stack: s, Recipes: map[string]*recipe.Recipe{}, Templates: map[string]map[string][]byte{}, Skills: map[string]map[string][]byte{}}
	var errors []schema.Diagnostic
	for _, name := range schema.Keys(s.Tools()) {
		t := s.Tools()[name]
		if in.Recipes[t.Recipe] != nil {
			continue
		}
		r, d := recipe.Load(root, t.Recipe)
		if len(d.Errors) > 0 {
			for _, diag := range d.Errors {
				if strings.HasPrefix(diag.Message, "recipe ") {
					diag.File = name
				}
				errors = append(errors, diag)
			}
			continue
		}
		in.Recipes[t.Recipe] = r
		in.Templates[t.Recipe] = map[string][]byte{}
		for _, tpl := range r.Templates {
			b, e := recipe.ReadFile(r.Dir, tpl.Src)
			if e != nil {
				d.Add("/templates", "cannot read confined template source")
			} else {
				in.Templates[t.Recipe][tpl.Src] = b
			}
		}
		if r.Build != nil {
			b, e := recipe.ReadFile(r.Dir, r.Build.Src)
			if e != nil {
				d.Add("/build/src", "cannot read confined build source")
			} else {
				in.Templates[t.Recipe][r.Build.Src] = b
			}
			for i, f := range r.Build.Files {
				b, e := recipe.ReadFile(r.Dir, f)
				if e != nil {
					d.Add(fmt.Sprintf("/build/files/%d", i), "cannot read confined build file")
				} else {
					in.Templates[t.Recipe][f] = b
				}
			}
		}
		if rt := r.RuntimeOptions(); rt.Seccomp != "" {
			b, e := recipe.ReadFile(r.Dir, rt.Seccomp)
			if e != nil {
				d.Add("/runtime/seccomp", "cannot read confined seccomp profile")
			} else {
				in.Templates[t.Recipe][rt.Seccomp] = b
			}
		}
		errors = append(errors, d.Errors...)
	}
	for _, skill := range s.Skills {
		if !recipe.SafeRelative(skill) {
			errors = append(errors, schema.Diagnostic{File: "stack.yaml", Message: "skill must be a confined relative path"})
			continue
		}
		files := map[string][]byte{}
		rootDir := filepath.Join(stackDir, skill)
		e := filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			rel, e := filepath.Rel(stackDir, p)
			if e != nil {
				return e
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("symlink in skill")
			}
			if d.IsDir() {
				return nil
			}
			b, e := recipe.ReadFile(stackDir, rel)
			if e != nil {
				return e
			}
			dest, e := filepath.Rel(rootDir, p)
			if e != nil {
				return e
			}
			files[filepath.ToSlash(dest)] = b
			return nil
		})
		if e != nil || files["SKILL.md"] == nil {
			errors = append(errors, schema.Diagnostic{File: "stack.yaml", Message: "cannot load confined skill with SKILL.md"})
		} else {
			in.Skills[skill] = files
		}
	}
	return in, errors
}

// Build evaluates inputs into a complete generation artifact containing Compose definitions and files.
func Build(in Inputs) (*generation.Generation, error) {
	g := &generation.Generation{Files: map[string][]byte{}, Manifest: generation.Manifest{Version: 1, Olym: Version, Inputs: map[string]string{}, Tools: map[string]generation.Tool{}}}
	compose := Compose{Name: "olympus", Services: map[string]Service{}, Volumes: map[string]map[string]string{}, Networks: map[string]map[string]string{}}
	hostPorts := map[int]string{}
	catalog := map[string]any{}
	for _, key := range schema.Keys(in.Recipes) {
		catalog[key] = struct {
			Recipe    *recipe.Recipe
			Templates map[string][]byte
		}{in.Recipes[key], in.Templates[key]}
	}
	b, err := encode.Canonical(catalog)
	if err != nil {
		return nil, err
	}
	g.Manifest.Inputs["recipes"] = generation.Hash(b)
	if in.Revision != "" {
		g.Manifest.Inputs["recipes"] = in.Revision
	}
	for _, name := range schema.Keys(in.Stack.Tools()) {
		entry := in.Stack.Tools()[name]
		r := in.Recipes[entry.Recipe]
		if r == nil {
			return nil, fmt.Errorf("%s: recipe was not loaded", name)
		}
		environment := map[string]string{}
		maps.Copy(environment, r.Env)
		opts := r.RuntimeOptions()
		service := Service{Image: r.Image, User: r.User, Restart: "unless-stopped", Command: r.Command, Environment: environment, Networks: []string{name}, Labels: map[string]string{"org.olympus.tool": name}, ShmSize: opts.ShmSize, StopGrace: opts.StopGracePeriod}
		if opts.NoNewPrivileges {
			service.SecurityOpt = append(service.SecurityOpt, "no-new-privileges:true")
		}
		if in.Images != nil {
			pinned, ok := in.Images[name]
			if !ok {
				return nil, fmt.Errorf("lock lacks tool %s; run olym update", name)
			}
			service.Image = pinned
		} else {
			image, err := Image(r.Image, entry.ImageTag)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			service.Image = image
		}
		baseRef := service.Image
		compose.Networks[name] = map[string]string{}

		for _, port := range r.Ports {
			if other, taken := hostPorts[port]; taken {
				return nil, fmt.Errorf("%s and %s both publish host port %d; deploy only one of them", other, name, port)
			}
			hostPorts[port] = name
			service.Ports = append(service.Ports, fmt.Sprintf("127.0.0.1:%d:%d", port, port))
		}
		for _, p := range entry.Ports.Public {
			found := false
			for _, port := range r.Ports {
				if p == port {
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("%s: public port is not declared by recipe", name)
			}
		}
		// This slice always binds localhost, even if public ports were requested.
		if len(entry.Ports.Public) > 0 {
			return nil, fmt.Errorf("%s: public port builds are outside the offline slice", name)
		}
		for _, volume := range schema.Keys(r.Volumes) {
			source := name + "_" + volume
			compose.Volumes[source] = map[string]string{"name": "olympus_" + name + "_" + volume}
			service.Volumes = append(service.Volumes, Mount{Type: "volume", Source: source, Target: r.Volumes[volume]})
		}
		effectiveSecrets, err := EffectiveSecrets(name, entry, r)
		if err != nil {
			return nil, err
		}
		secretNames := []string{}
		secretEnvs := map[string]string{}
		runtimeVars := map[string]string{}
		for _, secret := range schema.Keys(effectiveSecrets) {
			decl, ok := r.Secrets[secret]
			if !ok {
				return nil, fmt.Errorf("%s: secret %q is not declared by recipe %q", name, secret, entry.Recipe)
			}
			vars := schema.Variables(effectiveSecrets[secret])
			if len(vars) != 1 {
				return nil, fmt.Errorf("%s: invalid secret reference", name)
			}
			if existing, ok := runtimeVars[vars[0]]; ok && existing != decl.Env {
				return nil, fmt.Errorf("%s: ambiguous secret environment mapping", name)
			}
			runtimeVars[vars[0]] = decl.Env
			secretNames = append(secretNames, secret)
			if decl.Env != "" {
				secretEnvs[secret] = decl.Env
			}
		}
		if len(secretNames) > 0 {
			service.EnvFile = []string{"/var/lib/olympus/secrets/" + name + "/environment"}
		}
		mcps := map[string]any{}
		mcpNames := entry.MCPs
		if r.Supports.MCPs == nil {
			mcpNames = nil
		}
		for _, mcpName := range mcpNames {
			m, ok := in.Stack.MCPs[mcpName]
			if !ok {
				return nil, fmt.Errorf("%s: undefined MCP reference", name)
			}
			var missingKey, missingVar string
			m.Env, missingKey, missingVar, err = runtimeReferences(m.Env, runtimeVars)
			if err != nil {
				return nil, mcpSecretError(name, mcpName, missingKey, missingVar, r)
			}
			m.Headers, missingKey, missingVar, err = runtimeReferences(m.Headers, runtimeVars)
			if err != nil {
				return nil, mcpSecretError(name, mcpName, missingKey, missingVar, r)
			}
			b, err := encode.Canonical(m)
			if err != nil {
				return nil, err
			}
			var obj map[string]any
			if err = json.Unmarshal(b, &obj); err != nil {
				return nil, err
			}
			translated, err := translateMCP(obj, r.Supports.MCPs.Style, r.Supports.MCPs.SSE == nil || *r.Supports.MCPs.SSE)
			if err != nil {
				return nil, fmt.Errorf("%s: MCP %s: %w", name, mcpName, err)
			}
			mcps[mcpName] = translated
		}
		files := map[string][]byte{}
		// Templates receive only non-secret settings and translated MCP references.
		data := struct {
			Name   string
			Recipe string
			MCPs   map[string]any
			Skills any
		}{name, entry.Recipe, mcps, entry.Skills}
		for _, tpl := range r.Templates {
			if !r.Confined(tpl.Dst) || !recipe.SafeRelative(tpl.Src) {
				return nil, fmt.Errorf("%s: unsafe template path", name)
			}
			source, ok := in.Templates[entry.Recipe][tpl.Src]
			if !ok {
				return nil, fmt.Errorf("%s: missing template source", name)
			}
			t, e := template.New(tpl.Src).Option("missingkey=error").Parse(string(source))
			if e != nil {
				return nil, fmt.Errorf("%s: invalid template", name)
			}
			var buf bytes.Buffer
			if e = t.Execute(&buf, data); e != nil {
				return nil, fmt.Errorf("%s: template execution failed", name)
			}
			files[tpl.Dst] = buf.Bytes()
		}
		var buildDst, buildBase string
		if r.Build != nil {
			source, ok := in.Templates[entry.Recipe][r.Build.Src]
			if !ok {
				return nil, fmt.Errorf("%s: missing build source", name)
			}
			if !r.Confined(r.Build.Dst) || files[r.Build.Dst] != nil {
				return nil, fmt.Errorf("%s: unsafe or colliding build destination", name)
			}
			files[r.Build.Dst] = source
			// Build files share the Dockerfile's directory, which is the build
			// context, and feed the image tag so a changed lockfile rebuilds.
			hashed := source
			for _, f := range r.Build.Files {
				content, ok := in.Templates[entry.Recipe][f]
				dst := path.Join(path.Dir(r.Build.Dst), path.Base(f))
				if !ok || files[dst] != nil {
					return nil, fmt.Errorf("%s: missing or colliding build file", name)
				}
				files[dst] = content
				hashed = bytes.Join([][]byte{hashed, []byte(path.Base(f)), content}, []byte{0})
			}
			service.Image = builtImage(name, hashed, baseRef)
			buildDst, buildBase = r.Build.Dst, baseRef
		}
		managed := map[string]map[string]any{}
		formats := map[string]string{}
		set := func(m recipe.Managed, value any) error {
			if !r.Confined(m.File) {
				return fmt.Errorf("%s: unsafe managed file path", name)
			}
			if previous := formats[m.File]; previous != "" && previous != m.Format {
				return fmt.Errorf("%s: conflicting config formats", name)
			}
			formats[m.File] = m.Format
			doc, ok := managed[m.File]
			if !ok {
				doc = map[string]any{}
				if seed, ok := files[m.File]; ok {
					var e error
					doc, e = encode.Unmarshal(m.Format, seed)
					if e != nil {
						return fmt.Errorf("%s: invalid structured template", name)
					}
					if doc == nil {
						doc = map[string]any{}
					}
				}
				managed[m.File] = doc
			}
			return setKey(doc, m.Key, value)
		}
		if r.Supports.MCPs != nil {
			if err = set(*r.Supports.MCPs, mcps); err != nil {
				return nil, err
			}
			// Without $schema, OpenCode rewrites this file with expanded secrets.
			// Guard here too, because a locked catalog may have the old template.
			if r.Supports.MCPs.Style == "opencode" {
				doc := managed[r.Supports.MCPs.File]
				if doc["$schema"] == nil {
					doc["$schema"] = "https://opencode.ai/config.json"
				} else if value, ok := doc["$schema"].(string); !ok || strings.TrimSpace(value) == "" {
					return nil, fmt.Errorf("%s: OpenCode $schema must be a non-empty string", name)
				}
			}
		} else if len(entry.MCPs) > 0 {
			g.Warnings = append(g.Warnings, name+": recipe does not support MCP servers; skipped")
		}
		for _, channel := range schema.Keys(entry.Channels) {
			c := entry.Channels[channel]
			if len(c.Allow) == 0 {
				return nil, fmt.Errorf("%s: channel requires a non-empty allow-list", name)
			}
			support, ok := r.Supports.Channels[channel]
			if !ok {
				return nil, fmt.Errorf("%s: channel not supported by recipe", name)
			}
			tokenEnv := support.Env["token"]
			secretName := ""
			for _, sn := range schema.Keys(r.Secrets) {
				if r.Secrets[sn].Env == tokenEnv {
					secretName = sn
				}
			}
			if secretName == "" {
				return nil, fmt.Errorf("%s: channel token environment variable is not a declared secret", name)
			}
			provided, ok := effectiveSecrets[secretName]
			if !ok {
				return nil, fmt.Errorf("%s: channel token secret %q is not provided by the stack", name, secretName)
			}
			if schema.Variables(provided)[0] != schema.Variables(c.Token)[0] {
				return nil, fmt.Errorf("%s: channel token does not match secret %q", name, secretName)
			}
			allowEnv := support.Env["allow"]
			if allowEnv == "" {
				return nil, fmt.Errorf("%s: channel requires an allow environment variable", name)
			}
			for _, id := range append(slices.Clone(c.Allow), c.Roles...) {
				if id == "" || id == "*" || strings.ContainsAny(id, ", \t\r\n") {
					return nil, fmt.Errorf("%s: channel %s: each allow and role entry must name one user or role", name, channel)
				}
			}
			if channel == "telegram" {
				for _, id := range c.Allow {
					if !stack.ValidTelegramUserID(id) {
						return nil, fmt.Errorf("%s: channel telegram: allow entry must be a numeric user ID", name)
					}
				}
			}
			service.Environment[allowEnv] = strings.Join(c.Allow, ",")
			if len(c.Roles) > 0 {
				rolesEnv := support.Env["roles"]
				if rolesEnv == "" {
					return nil, fmt.Errorf("%s: channel %q does not support roles", name, channel)
				}
				service.Environment[rolesEnv] = strings.Join(c.Roles, ",")
			}
		}
		// A bot token passed only under secrets would start the bot without
		// its allow-list (A10).
		for _, channel := range schema.Keys(r.Supports.Channels) {
			if _, configured := entry.Channels[channel]; configured {
				continue
			}
			for _, sn := range schema.Keys(entry.Secrets) {
				if r.Secrets[sn].Env == r.Supports.Channels[channel].Env["token"] {
					return nil, fmt.Errorf("%s: secret %q is a bot token; configure channels.%s with an allow-list", name, sn, channel)
				}
			}
		}
		var skillCopies []string
		selected := in.Stack.Skills
		if a, ok := entry.Skills.([]any); ok {
			selected = nil
			for _, v := range a {
				selected = append(selected, v.(string))
			}
		} else if entry.Skills == nil {
			selected = nil
		}
		if len(selected) > 0 && r.Supports.Skills == nil {
			g.Warnings = append(g.Warnings, name+": recipe does not support skills; skipped")
		} else if r.Supports.Skills != nil {
			for _, skill := range selected {
				skillFiles, ok := in.Skills[skill]
				if !ok {
					return nil, fmt.Errorf("%s: skill was not loaded", name)
				}
				for _, rel := range schema.Keys(skillFiles) {
					target := path.Join(r.Supports.Skills.Dir, path.Base(skill), rel)
					if !r.Confined(target) || files[target] != nil {
						return nil, fmt.Errorf("%s: unsafe or colliding skill destination", name)
					}
					files[target] = skillFiles[rel]
					if r.Supports.Skills.Mode == "copy" {
						if !recipe.ShellSafe(target) {
							return nil, fmt.Errorf("%s: skill destination is not shell-safe", name)
						}
						skillCopies = append(skillCopies, target)
					}
				}
			}
		}
		prune := ""
		if support := r.Supports.Skills; support != nil && support.Mode == "copy" {
			volRoot, ok := r.VolumeRoot(support.Dir)
			if !ok {
				return nil, fmt.Errorf("%s: skill directory is outside tool volume", name)
			}
			prune, err = pruneSkills(volRoot, support.Dir)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			ledger := path.Join(support.Dir, skillLedger)
			if files[ledger] != nil || managed[ledger] != nil {
				return nil, fmt.Errorf("%s: skill ledger collides with generated file", name)
			}
			var owned strings.Builder
			for _, dst := range skillCopies {
				rel := strings.TrimPrefix(dst, support.Dir+"/")
				if strings.HasPrefix(strings.Split(rel, "/")[0], skillLedger) {
					return nil, fmt.Errorf("%s: skill name is reserved", name)
				}
				fmt.Fprintln(&owned, rel)
			}
			files[ledger] = []byte(owned.String())
			skillCopies = append(skillCopies, ledger)
		}
		// The seccomp profile is a generated file like any other, so it is
		// hashed, uploaded under the tool entry and shown by plan. Its read-only
		// bind also gives Compose the host path the daemon needs.
		seccompDst := ""
		if opts.Seccomp != "" {
			if len(r.Volumes) == 0 {
				return nil, fmt.Errorf("%s: seccomp profile requires a tool volume", name)
			}
			seccompDst = path.Join(r.Volumes[schema.Keys(r.Volumes)[0]], ".olympus/seccomp.json")
			profile, ok := in.Templates[entry.Recipe][opts.Seccomp]
			if !ok {
				return nil, fmt.Errorf("%s: missing seccomp profile", name)
			}
			if slices.Contains(r.Writable, seccompDst) {
				return nil, fmt.Errorf("%s: seccomp profile cannot be writable", name)
			}
			if files[seccompDst] != nil || managed[seccompDst] != nil {
				return nil, fmt.Errorf("%s: seccomp profile collides with a generated file", name)
			}
			files[seccompDst] = profile
		}
		for _, p := range schema.Keys(managed) {
			files[p], err = encode.Marshal(formats[p], managed[p])
			if err != nil {
				return nil, fmt.Errorf("%s: cannot encode structured config", name)
			}
		}
		tool := generation.Tool{Image: service.Image, Files: map[string]string{}, Secrets: secretNames, PostInstall: r.Hooks.PostInstall}
		if len(secretEnvs) > 0 {
			tool.SecretEnvs = secretEnvs
		}
		if r.Health.HTTP != nil || len(r.Health.Command) > 0 {
			tool.Health = &generation.Health{Command: r.Health.Command, Timeout: r.Health.Timeout}
			if r.Health.HTTP != nil {
				tool.Health.HTTP = &generation.HTTPCheck{Port: r.Health.HTTP.Port, Path: r.Health.HTTP.Path}
			}
		}
		for _, p := range schema.Keys(files) {
			if !r.Confined(p) {
				return nil, fmt.Errorf("%s: unsafe generated path", name)
			}
			tool.Files[p] = generation.Hash(files[p])
		}
		copies := append(append([]string(nil), r.Writable...), skillCopies...)
		const copyFailure = " || exit 1"
		var identity any = service
		if len(files) > 0 {
			// Publish a new store entry instead of reusing a legacy 0600 entry.
			// The same identity also versions the managed-file init policy.
			identity = struct {
				Service     Service
				Copies      []string
				Failure     string
				StorePolicy string
			}{service, copies, copyFailure, "readable-tool-files"}
		}
		tool.Hash, err = generation.ToolHash(files, identity)
		if err != nil {
			return nil, err
		}
		for _, p := range schema.Keys(files) {
			rel := path.Join("store", tool.Hash, "files", strings.TrimPrefix(p, "/"))
			g.Files[rel] = files[p]
			service.Volumes = append(service.Volumes, Mount{Type: "bind", Source: "/var/lib/olympus/" + rel, Target: p, ReadOnly: true})
		}
		if seccompDst != "" {
			found := false
			for _, m := range service.Volumes {
				if m.Target == seccompDst {
					service.SecurityOpt = append(service.SecurityOpt, "seccomp="+m.Source)
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("%s: seccomp profile was not mounted", name)
			}
		}
		// Compose build derives its context from the bind mount just created for
		// the Dockerfile, so it follows the store layout without depending on it.
		if buildDst != "" {
			context, dockerfile := "", ""
			for _, m := range service.Volumes {
				if m.Target == buildDst {
					context, dockerfile = path.Dir(m.Source), path.Base(m.Source)
				}
			}
			if context == "" {
				return nil, fmt.Errorf("%s: build file was not mounted", name)
			}
			service.Build = &ServiceBuild{Context: context, Dockerfile: dockerfile, Args: map[string]string{"BASE_IMAGE": buildBase}}
		}
		// Writable managed files and copied skills are delivered by a one-shot
		// init service: Compose cannot copy, so the init container mounts the
		// rendered file read-only and copies it into the tool volume first.
		if len(copies) > 0 {
			initName := name + "-init"
			if _, exists := in.Stack.Tools()[initName]; exists {
				return nil, fmt.Errorf("%s: setup service name collides with tool %s; rename one", name, initName)
			}
			init := Service{
				Image:       service.Image,
				Build:       service.Build,
				User:        r.User,
				Restart:     "no",
				SecurityOpt: service.SecurityOpt,
				Networks:    service.Networks,
				Labels:      map[string]string{"org.olympus.tool": name, "org.olympus.role": "init"},
			}
			for _, m := range service.Volumes {
				if m.Type == "volume" {
					init.Volumes = append(init.Volumes, m)
				}
			}
			var script strings.Builder
			script.WriteString("set -eu\n" + checkPathScript + atomicCopyScript + prune)
			for i, dst := range copies {
				source := ""
				for j := 0; j < len(service.Volumes); j++ {
					if m := service.Volumes[j]; m.Type == "bind" && m.Target == dst {
						source = m.Source
						service.Volumes = append(service.Volumes[:j], service.Volumes[j+1:]...)
						break
					}
				}
				if source == "" {
					return nil, fmt.Errorf("%s: writable path is not a generated file", name)
				}
				staging := fmt.Sprintf("/olympus-init/%d", i)
				init.Volumes = append(init.Volumes, Mount{Type: "bind", Source: source, Target: staging, ReadOnly: true})
				volRoot, ok := r.VolumeRoot(dst)
				if !ok || !recipe.ShellSafe(volRoot) {
					return nil, fmt.Errorf("%s: writable path volume root is unsafe", name)
				}
				if !recipe.ShellSafe(dst) {
					return nil, fmt.Errorf("%s: writable path is not shell-safe", name)
				}
				fmt.Fprintf(&script, "atomic_copy '%s' '%s' '%s'\n", volRoot, staging, dst)
			}
			init.Entrypoint = []string{"/bin/sh", "-c", script.String()}
			compose.Services[initName] = init
			service.DependsOn = map[string]Depends{initName: {Condition: "service_completed_successfully"}}
		}
		g.Manifest.Tools[name] = tool
		compose.Services[name] = service
	}
	g.Files["compose.yaml"], err = marshalCompose(compose)
	if err != nil {
		return nil, err
	}
	if err = g.Finish(); err != nil {
		return nil, err
	}
	return g, nil
}

// marshalCompose is the only place the model becomes Compose input. Compose
// interpolates "$" in every string, so all values are escaped here: what was
// validated and hashed is then exactly what Compose uses.
func marshalCompose(c Compose) ([]byte, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var model any
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err = decoder.Decode(&model); err != nil {
		return nil, err
	}
	return encode.Marshal("yaml", escapeInterpolation(model))
}

func escapeInterpolation(v any) any {
	switch v := v.(type) {
	case string:
		return strings.ReplaceAll(v, "$", "$$")
	case []any:
		for i := range v {
			v[i] = escapeInterpolation(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = escapeInterpolation(v[k])
		}
	}
	return v
}

// EffectiveSecrets returns the tool's declared secrets merged with channel
// token references whose recipe secret was not repeated under secrets (A5).
func EffectiveSecrets(name string, entry stack.Tool, r *recipe.Recipe) (map[string]string, error) {
	out := maps.Clone(entry.Secrets)
	if out == nil {
		out = map[string]string{}
	}
	if r == nil {
		return out, nil
	}
	for _, channel := range schema.Keys(entry.Channels) {
		support, ok := r.Supports.Channels[channel]
		if !ok {
			continue
		}
		tokenEnv := support.Env["token"]
		secretName := ""
		for _, sn := range schema.Keys(r.Secrets) {
			if r.Secrets[sn].Env == tokenEnv {
				secretName = sn
			}
		}
		if secretName == "" {
			continue
		}
		c := entry.Channels[channel]
		if existing, ok := out[secretName]; ok {
			ev, cv := schema.Variables(existing), schema.Variables(c.Token)
			if len(ev) == 1 && len(cv) == 1 && ev[0] != cv[0] {
				return nil, fmt.Errorf("%s: channel token does not match secret %q", name, secretName)
			}
			continue
		}
		out[secretName] = c.Token
	}
	return out, nil
}

func mcpSecretError(toolName, mcpName, key, varName string, r *recipe.Recipe) error {
	for _, sn := range schema.Keys(r.Secrets) {
		if r.Secrets[sn].Env == key {
			return fmt.Errorf("%s: MCP %q needs ${%s} for %s; add \"%s: ${%s}\" under %s.secrets", toolName, mcpName, varName, key, sn, varName, toolName)
		}
	}
	avail := schema.Keys(r.Secrets)
	if len(avail) > 0 {
		return fmt.Errorf("%s: MCP %q references ${%s} (in %s), which is not mapped under %s.secrets (recipe secrets: %s)", toolName, mcpName, varName, key, toolName, strings.Join(avail, ", "))
	}
	return fmt.Errorf("%s: MCP %q references ${%s}, but recipe %q declares no secrets", toolName, mcpName, varName, r.Name)
}

func runtimeReferences(values map[string]string, names map[string]string) (map[string]string, string, string, error) {
	out := map[string]string{}
	for _, key := range schema.Keys(values) {
		var replacements []string
		for _, name := range schema.Variables(values[key]) {
			env, ok := names[name]
			if !ok {
				return nil, key, name, fmt.Errorf("undeclared runtime secret")
			}
			replacements = append(replacements, "${"+name+"}", "${"+env+"}")
		}
		out[key] = strings.NewReplacer(replacements...).Replace(values[key])
	}
	return out, "", "", nil
}

// translateMCP rewrites the generic stack MCP entry into the tool's own config
// shape. Secret values are never written: they become the tool's runtime
// reference syntax (Hermes ${VAR}, OpenCode {env:VAR}) or an environment
// variable name (Codex). A recipe that declares sse: false rejects remote
// servers with transport sse instead of emitting a config its tool cannot use.
func translateMCP(obj map[string]any, style string, supportsSSE bool) (map[string]any, error) {
	command, hasCommand := obj["command"]
	url, hasURL := obj["url"]
	if !supportsSSE && hasURL && mcpTransport(obj) == "sse" {
		return nil, fmt.Errorf("transport sse is not supported by this tool (Streamable HTTP only)")
	}
	switch style {
	case "hermes", "claude-code", "gemini-cli":
		out := map[string]any{}
		for _, key := range []string{"command", "args", "env", "url", "headers"} {
			if v, ok := obj[key]; ok {
				out[key] = v
			}
		}
		if !hasURL {
			return out, nil
		}
		if style == "claude-code" {
			out["type"] = mcpTransport(obj)
		}
		// Hermes defaults to Streamable HTTP; only an explicit sse selects its SSE client.
		if style == "hermes" && mcpTransport(obj) == "sse" {
			out["transport"] = "sse"
		}
		if style == "gemini-cli" && mcpTransport(obj) == "http" {
			out["httpUrl"] = url
			delete(out, "url")
		}
		return out, nil
	case "codex":
		if hasURL && mcpTransport(obj) == "sse" {
			// Codex 0.116.0 has only stdio and Streamable HTTP transports.
			return nil, fmt.Errorf("transport sse is not supported by Codex (Streamable HTTP only)")
		}
		if hasURL {
			out := map[string]any{"url": url}
			headers, _ := obj["headers"].(map[string]any)
			static := map[string]any{}
			envHeaders := map[string]any{}
			bearerVar := ""
			for _, k := range schema.Keys(headers) {
				s, ok := headers[k].(string)
				if !ok {
					return nil, fmt.Errorf("MCP header %s is not a string", k)
				}
				if name, ok := bearerReference(s); ok && strings.EqualFold(k, "Authorization") {
					if bearerVar != "" {
						return nil, fmt.Errorf("duplicate Authorization header %s", k)
					}
					bearerVar = name
					continue
				}
				if name, ok := bareReference(s); ok {
					envHeaders[k] = name
					continue
				}
				if len(schema.Variables(s)) > 0 || strings.Contains(s, "${") {
					return nil, fmt.Errorf("header %s uses an unsupported variable expression (Codex supports only bare ${VAR} or Authorization: Bearer ${VAR})", k)
				}
				static[k] = s
			}
			if bearerVar != "" {
				for _, k := range schema.Keys(static) {
					if strings.EqualFold(k, "Authorization") {
						return nil, fmt.Errorf("conflicting Authorization header %s", k)
					}
				}
				for _, k := range schema.Keys(envHeaders) {
					if strings.EqualFold(k, "Authorization") {
						return nil, fmt.Errorf("conflicting Authorization header %s", k)
					}
				}
				out["bearer_token_env_var"] = bearerVar
			}
			if len(static) > 0 {
				out["http_headers"] = static
			}
			if len(envHeaders) > 0 {
				out["env_http_headers"] = envHeaders
			}
			return out, nil
		}
		if !hasCommand {
			return nil, fmt.Errorf("MCP has neither command nor url")
		}
		out := map[string]any{"command": command}
		if args, ok := obj["args"]; ok {
			out["args"] = args
		}
		literal := map[string]any{}
		var names []any
		env, _ := obj["env"].(map[string]any)
		for _, k := range schema.Keys(env) {
			s, ok := env[k].(string)
			if !ok {
				return nil, fmt.Errorf("MCP environment value %s is not a string", k)
			}
			if name, ok := bareReference(s); ok {
				if name != k {
					return nil, fmt.Errorf("environment %s cannot forward ${%s} under a different name (Codex env_vars only forwards matching variable names)", k, name)
				}
				names = append(names, name)
				continue
			}
			if len(schema.Variables(s)) > 0 || strings.Contains(s, "${") {
				return nil, fmt.Errorf("environment %s uses an unsupported variable expression (Codex supports only bare ${VAR} matching the key name)", k)
			}
			literal[k] = s
		}
		if len(names) > 0 {
			out["env_vars"] = names
		}
		if len(literal) > 0 {
			out["env"] = literal
		}
		return out, nil
	case "opencode":
		// OpenCode tries Streamable HTTP, then SSE, for every remote entry, so transport needs no key.
		if hasURL {
			out := map[string]any{"type": "remote", "url": url}
			headers, _ := obj["headers"].(map[string]any)
			if len(headers) > 0 {
				h := map[string]any{}
				for _, k := range schema.Keys(headers) {
					s, ok := headers[k].(string)
					if !ok {
						return nil, fmt.Errorf("MCP header %s is not a string", k)
					}
					v, err := opencodeValue(s)
					if err != nil {
						return nil, fmt.Errorf("header %s %w", k, err)
					}
					h[k] = v
				}
				out["headers"] = h
			}
			return out, nil
		}
		if !hasCommand {
			return nil, fmt.Errorf("MCP has neither command nor url")
		}
		list := []any{command}
		if args, ok := obj["args"].([]any); ok {
			list = append(list, args...)
		}
		out := map[string]any{"type": "local", "command": list}
		env, _ := obj["env"].(map[string]any)
		if len(env) > 0 {
			e := map[string]any{}
			for _, k := range schema.Keys(env) {
				s, ok := env[k].(string)
				if !ok {
					return nil, fmt.Errorf("MCP environment value %s is not a string", k)
				}
				v, err := opencodeValue(s)
				if err != nil {
					return nil, fmt.Errorf("environment %s %w", k, err)
				}
				e[k] = v
			}
			out["environment"] = e
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown MCP style %q", style)
}

// mcpTransport returns the declared remote transport, defaulting to http.
func mcpTransport(obj map[string]any) string {
	if transport, ok := obj["transport"].(string); ok && transport != "" {
		return transport
	}
	return "http"
}

// bareReference returns VAR when s is exactly "${VAR}".
func bareReference(s string) (string, bool) {
	vars := schema.Variables(s)
	if len(vars) != 1 || s != "${"+vars[0]+"}" {
		return "", false
	}
	return vars[0], true
}

// bearerReference returns VAR when s is exactly "Bearer ${VAR}".
func bearerReference(s string) (string, bool) {
	rest, ok := strings.CutPrefix(s, "Bearer ")
	if !ok {
		return "", false
	}
	return bareReference(rest)
}

// opencodeValue rewrites ${VAR} references to OpenCode's {env:VAR} syntax.
// OpenCode substitutes {env:VAR} anywhere in opencode.json before parsing, so
// prefixes and multiple references are preserved; any unexpanded "${" fails closed.
func opencodeValue(s string) (string, error) {
	vars := schema.Variables(s)
	if len(vars) > 0 {
		replacements := make([]string, 0, len(vars)*2)
		for _, name := range vars {
			replacements = append(replacements, "${"+name+"}", "{env:"+name+"}")
		}
		s = strings.NewReplacer(replacements...).Replace(s)
	}
	if strings.Contains(s, "${") {
		return "", fmt.Errorf("contains an unsupported variable expression")
	}
	return s, nil
}

// builtImage names a locally built image by its Dockerfile bytes and base
// reference, so a changed base digest changes the tool and generation hashes.
func builtImage(name string, source []byte, base string) string {
	full := generation.Hash(bytes.Join([][]byte{source, []byte(base)}, []byte{0}))
	return "olympus/" + name + ":sha256-" + full[len("sha256-"):len("sha256-")+12]
}

func setKey(doc map[string]any, key string, value any) error {
	parts := strings.Split(key, ".")
	for _, part := range parts[:len(parts)-1] {
		if part == "" {
			return fmt.Errorf("invalid managed key")
		}
		next, ok := doc[part]
		if !ok {
			child := map[string]any{}
			doc[part] = child
			doc = child
			continue
		}
		child, ok := next.(map[string]any)
		if !ok {
			return fmt.Errorf("managed key crosses a scalar")
		}
		doc = child
	}
	if parts[len(parts)-1] == "" {
		return fmt.Errorf("empty managed key")
	}
	doc[parts[len(parts)-1]] = value
	return nil
}

// Image applies the stack's optional tag override before lock resolution.
func Image(base, tag string) (string, error) {
	if tag == "" {
		return base, nil
	}
	if !stack.ValidImageTag(tag) {
		return "", fmt.Errorf("invalid image_tag %q", tag)
	}
	if strings.Contains(base, "@") {
		return "", fmt.Errorf("cannot override tag of digest image")
	}
	if colon := strings.LastIndex(base, ":"); colon > strings.LastIndex(base, "/") {
		base = base[:colon]
	}
	return base + ":" + tag, nil
}
