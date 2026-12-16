package cli

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Haze-dev1/Olympus/internal/deploy"
	"github.com/Haze-dev1/Olympus/internal/eval"
	"github.com/Haze-dev1/Olympus/internal/schema"
	"github.com/Haze-dev1/Olympus/internal/stack"
)

// Read values only at the command boundary, never during evaluation. Errors
// deliberately omit dotenv lines and values. There is no process-env fallback.
func toolSecrets(in eval.Inputs, file string) (map[string]deploy.ToolSecrets, error) {
	result := map[string]deploy.ToolSecrets{}
	needed := map[string]bool{}
	for _, t := range in.Stack.Tools() {
		for _, ref := range t.Secrets {
			for _, v := range schema.Variables(ref) {
				needed[v] = true
			}
		}
	}
	values, line, err := stack.ReadEnv(filepath.Join(filepath.Dir(file), ".env"), needed)
	if err != nil {
		return nil, fmt.Errorf(".env line %d: %w", line, err)
	}
	for name, t := range in.Stack.Tools() {
		ts := deploy.ToolSecrets{Secrets: map[string]string{}, Environment: map[string]string{}}
		for secret, ref := range t.Secrets {
			if secret == "environment" || secret == "fingerprints.json" {
				return nil, errors.New("reserved secret name")
			}
			decl, ok := in.Recipes[t.Recipe].Secrets[secret]
			if !ok {
				return nil, errors.New("undeclared recipe secret")
			}
			vars := schema.Variables(ref)
			if len(vars) != 1 {
				return nil, errors.New("invalid secret reference")
			}
			v, ok := values[vars[0]]
			if !ok {
				return nil, errors.New("missing .env variable " + vars[0])
			}
			ts.Secrets[secret] = v
			if decl.Env != "" {
				if previous, ok := ts.Environment[decl.Env]; ok && previous != v {
					return nil, errors.New("conflicting secret environment mapping")
				}
				ts.Environment[decl.Env] = v
			}
		}
		result[name] = ts
	}
	return result, nil
}
