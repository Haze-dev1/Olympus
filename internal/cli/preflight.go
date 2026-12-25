package cli

import (
	"fmt"
	"strings"

	"github.com/Haze-dev1/Olympus/internal/deploy"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/recipe"
	"github.com/Haze-dev1/Olympus/internal/schema"
)

// preflightRequest derives the server checks from the same inputs the
// generation was built from. Recipe sizes are already validated at load time;
// an unreadable value is skipped rather than invented.
func preflightRequest(in eval.Inputs) deploy.PreflightRequest {
	req := deploy.PreflightRequest{
		Images:    in.Images,
		Platforms: in.Platforms,
		MinRAM:    map[string]uint64{},
	}
	tools := in.Stack.Tools()
	for _, name := range schema.Keys(tools) {
		tool := tools[name]
		r := in.Recipes[tool.Recipe]
		if r == nil {
			continue
		}
		public := map[int]bool{}
		for _, port := range tool.Ports.Public {
			public[port] = true
		}
		for _, port := range r.Ports {
			req.Ports = append(req.Ports, deploy.Port{Tool: name, Number: port, Public: public[port]})
		}
		if r.Resources.MinRAM != "" {
			if need, err := recipe.ParseSize(r.Resources.MinRAM); err == nil {
				req.MinRAM[name] = need
			}
		}
	}
	return req
}

// loginWarnings names the tools that will start logged out: their recipe takes
// a provider key and the stack gives none. Every recipe secret is optional, so
// this never blocks. A provider key is a secret delivered as *_API_KEY (ADR 0065).
func loginWarnings(in eval.Inputs) []string {
	var warnings []string
	tools := in.Stack.Tools()
	for _, name := range schema.Keys(tools) {
		r := in.Recipes[tools[name].Recipe]
		if r == nil {
			continue
		}
		var keys []string
		given := false
		for _, secret := range schema.Keys(r.Secrets) {
			if !strings.HasSuffix(r.Secrets[secret].Env, "_API_KEY") {
				continue
			}
			keys = append(keys, secret)
			if _, ok := tools[name].Secrets[secret]; ok {
				given = true
			}
		}
		if len(keys) > 0 && !given {
			warnings = append(warnings, fmt.Sprintf("%s has no provider key (%s) and will start logged out until you log in interactively; a login already saved in its volume still works", name, strings.Join(keys, ", ")))
		}
	}
	return warnings
}
