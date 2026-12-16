package eval

import (
	"strings"
	"testing"
)

// Compose interpolates "$" in every string, so a validated path or value must
// reach it escaped, or Compose resolves something that was never checked.
func TestComposeValuesAreNotInterpolated(t *testing.T) {
	b, err := marshalCompose(Compose{Name: "olympus", Services: map[string]Service{"a": {
		Volumes:     []Mount{{Type: "bind", Source: "/store/${X:-..}/etc", Target: "/v/${X:-..}"}},
		Environment: map[string]string{"K": "$HOME"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	if strings.Count(out, "$$") != 3 || strings.Count(strings.ReplaceAll(out, "$$", ""), "$") != 0 {
		t.Fatalf("unescaped value:\n%s", out)
	}
}

func TestToolsDoNotShareANetwork(t *testing.T) {
	in := sample(t)
	other := *in.Recipes["observatory"]
	other.Ports = []int{9999}
	in.Recipes["other"], in.Templates["other"] = &other, in.Templates["observatory"]
	second := in.Stack.Agents["research"]
	second.Recipe = "other"
	in.Stack.Agents["second"] = second
	g, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	compose := string(g.Files["compose.yaml"])
	for _, want := range []string{"networks:\n    - research\n", "networks:\n    - second\n"} {
		if !strings.Contains(compose, want) {
			t.Fatalf("missing %q in:\n%s", want, compose)
		}
	}
}
