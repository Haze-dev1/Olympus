package eval

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/encode"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

func TestCopiedSkillsPruned(t *testing.T) {
	in := realInputs(t)
	root := t.TempDir()
	skillRoot := filepath.Join(root, "skills")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(skillRoot, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(wantError bool) {
		t.Helper()
		g, err := Build(in)
		if err != nil {
			t.Fatal(err)
		}
		var c Compose
		doc, err := encode.Unmarshal("yaml", g.Files["compose.yaml"])
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &c); err != nil {
			t.Fatal(err)
		}
		init, ok := c.Services["hermes-init"]
		if !ok {
			t.Fatal("missing init with no selected skills")
		}
		script := strings.ReplaceAll(init.Entrypoint[2], "$$", "$")
		script = strings.ReplaceAll(script, "/opt/data/skills", skillRoot)
		for _, m := range init.Volumes {
			if m.Type != "bind" {
				continue
			}
			rel := strings.TrimPrefix(m.Source, "/var/lib/olympus/")
			source := filepath.Join(root, strings.TrimPrefix(m.Target, "/"))
			if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, g.Files[rel], 0600); err != nil {
				t.Fatal(err)
			}
			script = strings.ReplaceAll(script, m.Target, source)
		}
		// Confine the writable config copy to the same disposable filesystem.
		script = strings.ReplaceAll(script, "/opt/data/", root+"/")
		script = strings.ReplaceAll(script, "'/opt/data'", "'"+root+"'")
		out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput()
		if (err != nil) != wantError {
			t.Fatalf("init: %v %s", err, out)
		}
	}
	write("personal/SKILL.md", "keep")
	run(false)
	copied := "deploy-checklist/SKILL.md"
	if _, err := os.Stat(filepath.Join(skillRoot, copied)); err != nil {
		t.Fatal(err)
	}
	write("deploy-checklist/custom.md", "keep")
	// Remove a file from a retained skill before removing the entire selection.
	for key := range in.Skills {
		in.Skills[key]["obsolete.md"] = []byte("old")
	}
	run(false)
	for key := range in.Skills {
		delete(in.Skills[key], "obsolete.md")
	}
	run(false)
	if _, err := os.Stat(filepath.Join(skillRoot, "deploy-checklist/obsolete.md")); !os.IsNotExist(err) {
		t.Fatalf("obsolete file survived: %v", err)
	}
	entry := in.Stack.Agents["hermes"]
	entry.Skills = nil
	in.Stack.Agents["hermes"] = entry
	run(false)
	run(false)
	if _, err := os.Stat(filepath.Join(skillRoot, copied)); !os.IsNotExist(err) {
		t.Fatalf("removed skill survived: %v", err)
	}
	for _, rel := range []string{"personal/SKILL.md", "deploy-checklist/custom.md"} {
		b, err := os.ReadFile(filepath.Join(skillRoot, rel))
		if err != nil || string(b) != "keep" {
			t.Fatalf("unowned file changed: %s %v", rel, err)
		}
	}
	entry.Skills = "all"
	in.Stack.Agents["hermes"] = entry
	run(false)
	if _, err := os.Stat(filepath.Join(skillRoot, copied)); err != nil {
		t.Fatal("rollback did not restore skill", err)
	}
	// A writable ledger cannot authorize traversal or symlink escapes.
	outside := filepath.Join(root, "outside")
	if err := os.WriteFile(outside, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../outside\n", "/outside\n", "personal/SKILL.md\n../outside\n", "personal/./SKILL.md\n"} {
		write(skillLedger, bad)
		run(true)
	}
	if err := os.Symlink(root, filepath.Join(skillRoot, "escape")); err != nil {
		t.Fatal(err)
	}
	write(skillLedger, "escape/outside\n")
	run(true)
	if b, err := os.ReadFile(filepath.Join(skillRoot, "personal/SKILL.md")); err != nil || string(b) != "keep" {
		t.Fatal("invalid ledger caused partial pruning")
	}
	b, err := os.ReadFile(outside)
	if err != nil || string(b) != "safe" {
		t.Fatal("pruning escaped skill directory")
	}
}

func TestInitStopsOnFirstCopyFailure(t *testing.T) {
	const name = "oh-my-pi"
	dir := "../../testdata/oh-my-pi"
	s, diagnostics := stack.Load(filepath.Join(dir, "stack.yaml"))
	if len(diagnostics.Errors) > 0 {
		t.Fatal(diagnostics.Errors)
	}
	in, errs := Load(s, "../../recipes", dir)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	in.Images = map[string]string{name: in.Recipes[name].Image + "@sha256:" + strings.Repeat("d", 64)}
	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := encode.Unmarshal("yaml", g.Files["compose.yaml"])
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var compose Compose
	if err := json.Unmarshal(data, &compose); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	staging := filepath.Join(root, "staging")
	if err := os.Mkdir(staging, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "1"), []byte("enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	script := strings.NewReplacer("/root", root, "/olympus-init", staging, "$$", "$").Replace(compose.Services[name+"-init"].Entrypoint[2])
	if out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", script).CombinedOutput(); err == nil {
		t.Fatalf("expected init to fail with first staging file missing, got %s", out)
	}
	if _, err := os.Stat(filepath.Join(root, ".omp", "agent")); err != nil {
		t.Fatalf("expected check_path to pass and mkdir to create target directory before cp failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".omp", "agent", "config.yml")); !os.IsNotExist(err) {
		t.Fatalf("expected second copy to be skipped, got %v", err)
	}
}

func TestCheckPath(t *testing.T) {
	tmp := t.TempDir()
	realRoot := filepath.Join(tmp, "private-var", "run")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(filepath.Join(realRoot, "tool", "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "tool", "sub", "config.yaml"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	symAncestor := filepath.Join(tmp, "var-run")
	if err := os.Symlink(realRoot, symAncestor); err != nil {
		t.Fatal(err)
	}
	vol := filepath.Join(symAncestor, "tool")
	if err := os.Symlink(outside, filepath.Join(realRoot, "tool", "linkdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(realRoot, "tool", "sub", "linkfile")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "missing"), filepath.Join(realRoot, "tool", "sub", "dangling")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		base    string
		target  string
		wantErr bool
	}{
		{"valid file under symlinked ancestor", vol, vol + "/sub/config.yaml", false},
		{"valid new file under symlinked ancestor", vol, vol + "/newdir/config.yaml", false},
		{"symlink directory inside volume", vol, vol + "/linkdir/secret", true},
		{"symlink file inside volume", vol, vol + "/sub/linkfile", true},
		{"dangling symlink inside volume", vol, vol + "/sub/dangling", true},
		{"target equals volume root", vol, vol, true},
		{"target has trailing slash", vol, vol + "/sub/", true},
		{"empty path component", vol, vol + "/sub//config.yaml", true},
		{"dotdot traversal", vol, vol + "/sub/../outside", true},
		{"dot component", vol, vol + "/./config.yaml", true},
		{"sibling prefix outside volume", vol, vol + "2/config.yaml", true},
		{"path outside volume", vol, outside + "/secret", true},
		{"root as base", "/", "/etc/passwd", true},
		{"trailing slash on base", vol + "/", vol + "/sub/config.yaml", true},
		{"relative base", "relative", "relative/config.yaml", true},
	}

	script := "set -eu\n" + checkPathScript + "check_path \"$1\" \"$2\"\n"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script, "sh", tc.base, tc.target)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantErr {
				t.Fatalf("check_path(%q, %q) err = %v (wantErr %v), out = %s", tc.base, tc.target, err, tc.wantErr, out)
			}
		})
	}
}

func TestCopiedSkillsPrunedUnderSymlinkedAncestor(t *testing.T) {
	in := realInputs(t)
	tmp := t.TempDir()
	realBase := filepath.Join(tmp, "private-var")
	realVol := filepath.Join(realBase, "vol")
	if err := os.MkdirAll(realVol, 0700); err != nil {
		t.Fatal(err)
	}
	symBase := filepath.Join(tmp, "var")
	if err := os.Symlink(realBase, symBase); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(symBase, "vol")
	skillRoot := filepath.Join(root, "skills")

	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	var c Compose
	doc, err := encode.Unmarshal("yaml", g.Files["compose.yaml"])
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	init := c.Services["hermes-init"]
	runInit := func() ([]byte, error) {
		t.Helper()
		script := strings.ReplaceAll(init.Entrypoint[2], "$$", "$")
		script = strings.ReplaceAll(script, "/opt/data/skills", skillRoot)
		for _, m := range init.Volumes {
			if m.Type != "bind" {
				continue
			}
			rel := strings.TrimPrefix(m.Source, "/var/lib/olympus/")
			source := filepath.Join(root, strings.TrimPrefix(m.Target, "/"))
			if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, g.Files[rel], 0600); err != nil {
				t.Fatal(err)
			}
			script = strings.ReplaceAll(script, m.Target, source)
		}
		script = strings.ReplaceAll(script, "/opt/data/", root+"/")
		script = strings.ReplaceAll(script, "'/opt/data'", "'"+root+"'")
		return exec.CommandContext(t.Context(), "/bin/sh", "-c", script).CombinedOutput()
	}

	if out, err := runInit(); err != nil {
		t.Fatalf("init under symlinked ancestor failed: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(realVol, "skills", "deploy-checklist", "SKILL.md")); err != nil {
		t.Fatalf("expected skill file under symlinked ancestor: %v", err)
	}

	// Replacing the skills directory inside the volume with a symlink must still be rejected.
	outside := filepath.Join(tmp, "outside")
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(realVol, "skills")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(realVol, "skills")); err != nil {
		t.Fatal(err)
	}
	if out, err := runInit(); err == nil {
		t.Fatalf("expected symlinked skills directory inside volume to fail, got %s", out)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("init wrote into symlinked target outside volume: %v %v", entries, err)
	}
}

func TestInitAtomicCopyReplacesLiveFileAndRejectsHazards(t *testing.T) {
	t.Run("atomic replacement preserves open fd and leaves no temp file", func(t *testing.T) {
		tmp := t.TempDir()
		vol := filepath.Join(tmp, "vol")
		src := filepath.Join(tmp, "staging")
		dst := filepath.Join(vol, "sub", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte("old-live-content\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(src, []byte("new-upgraded-content\n"), 0600); err != nil {
			t.Fatal(err)
		}
		// Hold an open file descriptor like a running container reading the old file.
		openOld, err := os.Open(dst)
		if err != nil {
			t.Fatal(err)
		}
		defer openOld.Close()

		script := "set -eu\n" + checkPathScript + atomicCopyScript + "atomic_copy \"$1\" \"$2\" \"$3\"\n"
		out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", script, "sh", vol, src, dst).CombinedOutput()
		if err != nil {
			t.Fatalf("atomic_copy failed: %v %s", err, out)
		}
		// New path has new content.
		gotNew, err := os.ReadFile(dst)
		if err != nil || string(gotNew) != "new-upgraded-content\n" {
			t.Fatalf("dst = %q (%v), want new-upgraded-content", gotNew, err)
		}
		// Existing open fd still reads old inode content (rename replaced directory entry).
		gotOld := make([]byte, 64)
		n, err := openOld.Read(gotOld)
		if err != nil || string(gotOld[:n]) != "old-live-content\n" {
			t.Fatalf("open fd read %q (%v), want old-live-content (non-atomic overwrite)", gotOld[:n], err)
		}
		// No stray temp files left behind.
		entries, err := os.ReadDir(filepath.Dir(dst))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "config.yaml" {
			t.Fatalf("unexpected files in target dir: %v", entries)
		}
	})

	t.Run("rejects symlink temp, directory targets, and cleans up on copy failure", func(t *testing.T) {
		script := "set -eu\n" + checkPathScript + atomicCopyScript + "atomic_copy \"$1\" \"$2\" \"$3\"\n"
		cases := []struct {
			name  string
			setup func(t *testing.T, vol, src, dst, outside string)
		}{
			{
				name: "pre-planted symlink at temp path",
				setup: func(t *testing.T, vol, src, dst, outside string) {
					if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
						t.Fatal(err)
					}
					tmpSibling := filepath.Join(filepath.Dir(dst), ".olympus-tmp-"+filepath.Base(dst))
					if err := os.Symlink(outside, tmpSibling); err != nil {
						t.Fatal(err)
					}
				},
			},
			{
				name: "target is existing directory",
				setup: func(t *testing.T, vol, src, dst, outside string) {
					if err := os.MkdirAll(dst, 0700); err != nil {
						t.Fatal(err)
					}
				},
			},
			{
				name: "temp path is existing directory",
				setup: func(t *testing.T, vol, src, dst, outside string) {
					tmpSibling := filepath.Join(filepath.Dir(dst), ".olympus-tmp-"+filepath.Base(dst))
					if err := os.MkdirAll(tmpSibling, 0700); err != nil {
						t.Fatal(err)
					}
				},
			},
			{
				name: "missing staging file leaves no temp artifact",
				setup: func(t *testing.T, vol, src, dst, outside string) {
					_ = os.Remove(src)
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tmp := t.TempDir()
				vol := filepath.Join(tmp, "vol")
				src := filepath.Join(tmp, "staging")
				dst := filepath.Join(vol, "config.yaml")
				outside := filepath.Join(tmp, "outside")
				if err := os.MkdirAll(vol, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(src, []byte("new"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(outside, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
				tc.setup(t, vol, src, dst, outside)
				if out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", script, "sh", vol, src, dst).CombinedOutput(); err == nil {
					t.Fatalf("expected atomic_copy to fail, got %s", out)
				}
				if b, err := os.ReadFile(outside); err != nil || string(b) != "keep" {
					t.Fatalf("outside file modified: %q %v", b, err)
				}
			})
		}
	})
}
