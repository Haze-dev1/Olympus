package eval

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/Haze-dev1/Olympus/internal/stack"
)

func TestTranslateMCPRemoteTransport(t *testing.T) {
	cases := []struct {
		name  string
		style string
		in    map[string]any
		want  map[string]any
	}{
		{
			name:  "claude-code stdio stays unchanged",
			style: "claude-code",
			in:    map[string]any{"command": "npx", "args": []any{"-y", "server"}},
			want:  map[string]any{"command": "npx", "args": []any{"-y", "server"}},
		},
		{
			name:  "claude-code defaults to http",
			style: "claude-code",
			in:    map[string]any{"url": "https://mcp.example.test/mcp"},
			want:  map[string]any{"type": "http", "url": "https://mcp.example.test/mcp"},
		},
		{
			name:  "claude-code sse",
			style: "claude-code",
			in:    map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"},
			want:  map[string]any{"type": "sse", "url": "https://mcp.example.test/sse"},
		},
		{
			name:  "gemini-cli stdio stays unchanged",
			style: "gemini-cli",
			in:    map[string]any{"command": "npx", "args": []any{"-y", "server"}},
			want:  map[string]any{"command": "npx", "args": []any{"-y", "server"}},
		},
		{
			name:  "gemini-cli defaults to httpUrl",
			style: "gemini-cli",
			in:    map[string]any{"url": "https://mcp.example.test/mcp"},
			want:  map[string]any{"httpUrl": "https://mcp.example.test/mcp"},
		},
		{
			name:  "gemini-cli sse keeps url",
			style: "gemini-cli",
			in:    map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"},
			want:  map[string]any{"url": "https://mcp.example.test/sse"},
		},
		{
			name:  "hermes http keeps the generic shape",
			style: "hermes",
			in:    map[string]any{"url": "https://mcp.example.test/mcp", "transport": "http"},
			want:  map[string]any{"url": "https://mcp.example.test/mcp"},
		},
		{
			name:  "hermes sse",
			style: "hermes",
			in:    map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"},
			want:  map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"},
		},
		{
			name:  "opencode sse falls back on its own",
			style: "opencode",
			in:    map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"},
			want:  map[string]any{"type": "remote", "url": "https://mcp.example.test/sse"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := translateMCP(tc.in, tc.style, true)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestTranslateMCPCodexRejectsSSE(t *testing.T) {
	_, err := translateMCP(map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"}, "codex", true)
	if err == nil || !strings.Contains(err.Error(), "Codex") {
		t.Fatalf("err = %v, want Codex sse rejection", err)
	}
	if _, err = translateMCP(map[string]any{"url": "https://mcp.example.test/mcp", "transport": "http"}, "codex", true); err != nil {
		t.Fatal(err)
	}
}

func TestTranslateMCPRecipeWithoutSSERejectsIt(t *testing.T) {
	_, err := translateMCP(map[string]any{"url": "https://mcp.example.test/sse", "transport": "sse"}, "hermes", false)
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("err = %v, want recipe sse rejection", err)
	}
	got, err := translateMCP(map[string]any{"url": "https://mcp.example.test/mcp", "transport": "http"}, "hermes", false)
	if err != nil {
		t.Fatal(err)
	}
	if got["transport"] != nil {
		t.Fatalf("http entry gained a transport key: %#v", got)
	}
}

func TestTranslateMCPSecretReferences(t *testing.T) {
	cases := []struct {
		name    string
		style   string
		in      map[string]any
		want    map[string]any
		wantErr string
	}{
		// OpenCode remote headers and stdio env.
		{
			name:  "opencode preserves Bearer prefix on Authorization",
			style: "opencode",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN}"},
			},
			want: map[string]any{
				"type":    "remote",
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer {env:API_TOKEN}"},
			},
		},
		{
			name:  "opencode expands bare, bearer, static, and composite headers",
			style: "opencode",
			in: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Token ${API_KEY}",
					"X-Api-Key":     "${RAW_KEY}",
					"X-Pair":        "${USER_ID}:${API_KEY}",
					"X-Region":      "us-east-1",
				},
			},
			want: map[string]any{
				"type": "remote",
				"url":  "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Token {env:API_KEY}",
					"X-Api-Key":     "{env:RAW_KEY}",
					"X-Pair":        "{env:USER_ID}:{env:API_KEY}",
					"X-Region":      "us-east-1",
				},
			},
		},
		{
			name:  "opencode stdio preserves custom env keys and composite values",
			style: "opencode",
			in: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "server"},
				"env": map[string]any{
					"MY_VAR":  "${GITHUB_TOKEN}",
					"AUTH":    "Bearer ${API_TOKEN}",
					"PAIR":    "${A}:${B}",
					"LITERAL": "plain",
				},
			},
			want: map[string]any{
				"type":    "local",
				"command": []any{"npx", "-y", "server"},
				"environment": map[string]any{
					"MY_VAR":  "{env:GITHUB_TOKEN}",
					"AUTH":    "Bearer {env:API_TOKEN}",
					"PAIR":    "{env:A}:{env:B}",
					"LITERAL": "plain",
				},
			},
		},
		{
			name:  "opencode rejects unexpandable header expression",
			style: "opencode",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN:-fallback}"},
			},
			wantErr: "unsupported variable expression",
		},
		{
			name:  "opencode rejects unexpandable env expression",
			style: "opencode",
			in: map[string]any{
				"command": "npx",
				"env":     map[string]any{"TOKEN": "${BAD-NAME}"},
			},
			wantErr: "unsupported variable expression",
		},
		// Codex remote headers.
		{
			name:  "codex sole Authorization Bearer emits bearer_token_env_var",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN}"},
			},
			want: map[string]any{
				"url":                  "https://mcp.example.test/mcp",
				"bearer_token_env_var": "API_TOKEN",
			},
		},
		{
			name:  "codex Authorization Bearer coexists with static and env headers",
			style: "codex",
			in: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer ${API_TOKEN}",
					"X-Region":      "us-east-1",
					"X-Api-Key":     "${OTHER_KEY}",
				},
			},
			want: map[string]any{
				"url":                  "https://mcp.example.test/mcp",
				"bearer_token_env_var": "API_TOKEN",
				"http_headers":         map[string]any{"X-Region": "us-east-1"},
				"env_http_headers":     map[string]any{"X-Api-Key": "OTHER_KEY"},
			},
		},
		{
			name:  "codex lowercase authorization Bearer emits bearer_token_env_var",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"authorization": "Bearer ${API_TOKEN}"},
			},
			want: map[string]any{
				"url":                  "https://mcp.example.test/mcp",
				"bearer_token_env_var": "API_TOKEN",
			},
		},
		{
			name:  "codex sole Authorization bare reference uses env_http_headers without Bearer",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "${RAW_KEY}"},
			},
			want: map[string]any{
				"url":              "https://mcp.example.test/mcp",
				"env_http_headers": map[string]any{"Authorization": "RAW_KEY"},
			},
		},
		{
			name:  "codex rejects Bearer prefix on non-Authorization header",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"X-Auth": "Bearer ${API_TOKEN}"},
			},
			wantErr: "unsupported variable expression",
		},
		{
			name:  "codex rejects composite prefix header",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Token ${API_KEY}"},
			},
			wantErr: "unsupported variable expression",
		},
		{
			name:  "codex rejects multi-variable header",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"X-Pair": "${A}:${B}"},
			},
			wantErr: "unsupported variable expression",
		},
		{
			name:  "codex rejects Bearer with multiple variables",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${A} ${B}"},
			},
			wantErr: "unsupported variable expression",
		},
		{
			name:  "codex keeps static Bearer header without variables in http_headers",
			style: "codex",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer static-token"},
			},
			want: map[string]any{
				"url":          "https://mcp.example.test/mcp",
				"http_headers": map[string]any{"Authorization": "Bearer static-token"},
			},
		},
		{
			name:  "codex rejects duplicate case-variant Authorization bearer headers",
			style: "codex",
			in: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer ${A}",
					"authorization": "Bearer ${B}",
				},
			},
			wantErr: "duplicate Authorization header",
		},
		{
			name:  "codex rejects conflicting Authorization bearer and env headers",
			style: "codex",
			in: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer ${A}",
					"authorization": "${B}",
				},
			},
			wantErr: "conflicting Authorization header",
		},
		{
			name:  "codex rejects conflicting Authorization bearer and static headers",
			style: "codex",
			in: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer ${A}",
					"authorization": "Basic static",
				},
			},
			wantErr: "conflicting Authorization header",
		},
		// Codex stdio env.
		{
			name:  "codex stdio matching env key forwards via env_vars alongside literals",
			style: "codex",
			in: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "server"},
				"env": map[string]any{
					"GITHUB_TOKEN": "${GITHUB_TOKEN}",
					"LOG_LEVEL":    "info",
				},
			},
			want: map[string]any{
				"command":  "npx",
				"args":     []any{"-y", "server"},
				"env_vars": []any{"GITHUB_TOKEN"},
				"env":      map[string]any{"LOG_LEVEL": "info"},
			},
		},
		{
			name:  "codex stdio rejects renamed env variable",
			style: "codex",
			in: map[string]any{
				"command": "npx",
				"env":     map[string]any{"MY_VAR": "${GITHUB_TOKEN}"},
			},
			wantErr: "cannot forward ${GITHUB_TOKEN} under a different name",
		},
		{
			name:  "codex stdio rejects Bearer value in env",
			style: "codex",
			in: map[string]any{
				"command": "npx",
				"env":     map[string]any{"GITHUB_TOKEN": "Bearer ${GITHUB_TOKEN}"},
			},
			wantErr: "unsupported variable expression",
		},
		{
			name:  "codex stdio rejects composite value in env",
			style: "codex",
			in: map[string]any{
				"command": "npx",
				"env":     map[string]any{"PAIR": "${A}:${B}"},
			},
			wantErr: "unsupported variable expression",
		},
		// Other styles preserve references unchanged.
		{
			name:  "hermes preserves Bearer, composite headers, and custom env keys",
			style: "hermes",
			in: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer ${API_TOKEN}",
					"X-Pair":        "${A}:${B}",
				},
			},
			want: map[string]any{
				"url": "https://mcp.example.test/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer ${API_TOKEN}",
					"X-Pair":        "${A}:${B}",
				},
			},
		},
		{
			name:  "claude-code preserves Bearer headers",
			style: "claude-code",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN}"},
			},
			want: map[string]any{
				"type":    "http",
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN}"},
			},
		},
		{
			name:  "gemini-cli preserves Bearer headers on httpUrl",
			style: "gemini-cli",
			in: map[string]any{
				"url":     "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN}"},
			},
			want: map[string]any{
				"httpUrl": "https://mcp.example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_TOKEN}"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := translateMCP(tc.in, tc.style, true)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestBuildMCPBearerAndEnvTranslation(t *testing.T) {
	t.Run("remote bearer header alongside static header across hermes, codex, and opencode", func(t *testing.T) {
		in := realInputs(t)
		in.Stack.MCPs["docs"] = stack.MCP{
			URL: "https://mcp.example.test/mcp",
			Headers: map[string]string{
				"Authorization": "Bearer ${GH_TOKEN}",
				"X-Region":      "us-east-1",
			},
		}
		for _, tool := range []string{"hermes", "codex", "opencode"} {
			entry := in.Stack.Agents[tool]
			entry.MCPs = append(append([]string(nil), entry.MCPs...), "docs")
			in.Stack.Agents[tool] = entry
		}

		g, err := Build(in)
		if err != nil {
			t.Fatal(err)
		}

		codex := toolFile(t, g, "codex", "/root/.codex/config.toml")
		if bytes.Contains(codex, []byte("${")) {
			t.Fatalf("codex config contains literal variable reference:\n%s", codex)
		}
		codexDoc := object(t, mustUnmarshal(t, "toml", codex), "codex config")
		codexDocs := object(t, object(t, codexDoc["mcp_servers"], "codex mcp_servers")["docs"], "codex docs")
		if got, want := codexDocs["bearer_token_env_var"], "GITHUB_TOKEN"; got != want {
			t.Errorf("codex bearer_token_env_var = %v, want %q", got, want)
		}
		codexHeaders := object(t, codexDocs["http_headers"], "codex http_headers")
		if got, want := codexHeaders["X-Region"], "us-east-1"; got != want {
			t.Errorf("codex http_headers[X-Region] = %v, want %q", got, want)
		}
		if _, ok := codexDocs["env_http_headers"]; ok {
			t.Errorf("codex unexpectedly emitted env_http_headers: %v", codexDocs["env_http_headers"])
		}

		opencode := toolFile(t, g, "opencode", "/root/.config/opencode/opencode.json")
		if bytes.Contains(opencode, []byte("${")) {
			t.Fatalf("opencode config contains literal variable reference:\n%s", opencode)
		}
		opencodeDoc := object(t, mustUnmarshal(t, "json", opencode), "opencode config")
		opencodeDocs := object(t, object(t, opencodeDoc["mcp"], "opencode mcp")["docs"], "opencode docs")
		opencodeHeaders := object(t, opencodeDocs["headers"], "opencode headers")
		if got, want := opencodeHeaders["Authorization"], "Bearer {env:GITHUB_TOKEN}"; got != want {
			t.Errorf("opencode Authorization = %v, want %q", got, want)
		}
		if got, want := opencodeHeaders["X-Region"], "us-east-1"; got != want {
			t.Errorf("opencode X-Region = %v, want %q", got, want)
		}

		hermes := toolFile(t, g, "hermes", "/opt/data/config.yaml")
		hermesDoc := object(t, mustUnmarshal(t, "yaml", hermes), "hermes config")
		hermesDocs := object(t, object(t, hermesDoc["mcp_servers"], "hermes mcp_servers")["docs"], "hermes docs")
		hermesHeaders := object(t, hermesDocs["headers"], "hermes headers")
		if got, want := hermesHeaders["Authorization"], "Bearer ${GITHUB_TOKEN}"; got != want {
			t.Errorf("hermes Authorization = %v, want %q", got, want)
		}
	})

	t.Run("codex fails closed on renamed stdio env variable", func(t *testing.T) {
		in := realInputs(t)
		m := in.Stack.MCPs["github"]
		m.Env = map[string]string{"MY_VAR": "${GH_TOKEN}"}
		in.Stack.MCPs["github"] = m

		_, err := Build(in)
		if err == nil || !strings.Contains(err.Error(), "codex: MCP github:") || !strings.Contains(err.Error(), "MY_VAR") {
			t.Fatalf("err = %v, want codex renamed env error", err)
		}
	})

	t.Run("codex fails closed on composite remote header", func(t *testing.T) {
		in := realInputs(t)
		in.Stack.MCPs["docs"] = stack.MCP{
			URL:     "https://mcp.example.test/mcp",
			Headers: map[string]string{"Authorization": "Token ${GH_TOKEN}"},
		}
		codex := in.Stack.Agents["codex"]
		codex.MCPs = append(append([]string(nil), codex.MCPs...), "docs")
		in.Stack.Agents["codex"] = codex

		_, err := Build(in)
		if err == nil || !strings.Contains(err.Error(), "codex: MCP docs:") || !strings.Contains(err.Error(), "unsupported variable expression") {
			t.Fatalf("err = %v, want codex composite header error", err)
		}
	})
}

// A locked or default catalog can predate the $schema line in the template.
func TestBuildOpenCodeSchema(t *testing.T) {
	const standard = "https://opencode.ai/config.json"
	const invalid = "opencode: OpenCode $schema must be a non-empty string"
	for _, tc := range []struct {
		name, template, want, wantErr string
		noMCPs                        bool
	}{
		{name: "missing", template: "{}", want: standard},
		{name: "null", template: `{"$schema": null}`, want: standard},
		{name: "no MCPs", template: "{}", noMCPs: true, want: standard},
		{name: "recipe value kept", template: `{"$schema": "https://example.test/own.json"}`, want: "https://example.test/own.json"},
		{name: "empty", template: `{"$schema": ""}`, wantErr: invalid},
		{name: "blank", template: `{"$schema": " "}`, wantErr: invalid},
		{name: "boolean", template: `{"$schema": false}`, wantErr: invalid},
		{name: "number", template: `{"$schema": 1}`, wantErr: invalid},
		{name: "array", template: `{"$schema": []}`, wantErr: invalid},
		{name: "object", template: `{"$schema": {"private":"OLYM_SENTINEL"}}`, wantErr: invalid},
		{name: "malformed", template: `{"$schema": OLYM_SENTINEL}`, wantErr: "opencode: invalid structured template"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := realInputs(t)
			if tc.noMCPs {
				tool := in.Stack.Agents["opencode"]
				tool.MCPs = nil
				in.Stack.Agents["opencode"] = tool
			}
			in.Templates["opencode"]["opencode.json.tmpl"] = []byte(tc.template)
			g, err := Build(in)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Errorf("got %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			doc := object(t, mustUnmarshal(t, "json", toolFile(t, g, "opencode", "/root/.config/opencode/opencode.json")), "opencode config")
			if got := doc["$schema"]; got != tc.want {
				t.Errorf("got $schema %v, want %q", got, tc.want)
			}
		})
	}
}
