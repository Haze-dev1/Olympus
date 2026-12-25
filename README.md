# Olympus

[![CI](https://github.com/Haze-dev1/Olympus/actions/workflows/ci.yml/badge.svg)](https://github.com/Haze-dev1/Olympus/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/Haze-dev1/Olympus)](https://github.com/Haze-dev1/Olympus/releases)

Sets up a whole AI system on your own server from one YAML file: personal agents (Hermes, OpenClaw), coding agents (Claude Code, Codex, OpenCode, pi) and workspaces, with MCP servers, skills and chat channels defined once and shared. A lock file makes the setup reproducible, the way Terraform and Nix are. The command-line tool is `olym`.

**Not** a hosting service, an agent framework or an orchestrator. It installs and connects existing tools on a server you control.

## Features

- **One file, whole stack.** Agents, MCP servers, skills and chat channels live in a single `stack.yaml` and are defined once, then shared.
- **Reproducible.** `stack.lock` pins catalog revisions and image digests, so the same file gives the same server.
- **Safe to change.** `plan` shows what will change before `apply`. Apply is health-checked and rolls back unless the CLI reconnects and confirms. `rollback`, `gc` and `destroy` are built in. Secrets stay in a local `.env` and never enter generated files.
- **Verified releases.** Release binaries ship with `SHA256SUMS` and GitHub build provenance. The CLI checks the server-side activator against an embedded checksum before running it.
- **Runs on a server you control.** Linux over SSH with Docker Compose. The CLI runs on macOS or Linux (amd64 and arm64).

### Supported tools

Recipes ship in [`recipes/`](recipes/) for Hermes, OpenClaw, OpenBot, Claude Code, Codex, OpenCode, Gemini CLI, Goose, Aider, pi and oh-my-pi.

## Quickstart

### 1. Install from a Release

Download the tarball matching your operating system and architecture from [GitHub Releases](https://github.com/Haze-dev1/Olympus/releases):

```sh
# Runs in a subshell that stops at the first failure, so nothing is installed
# unless the download is verified. Requires the GitHub CLI, signed in.
(
set -eu
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')"
VERSION="0.1.0" # or desired version
ARCHIVE="olym_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE="https://github.com/Haze-dev1/Olympus/releases/download/v${VERSION}"

cd "$(mktemp -d)"
curl -fsSL -O "${BASE}/${ARCHIVE}"
curl -fsSL -O "${BASE}/SHA256SUMS"

# The provenance check proves the release workflow built this file.
gh attestation verify "${ARCHIVE}" --repo Haze-dev1/Olympus \
  --signer-workflow Haze-dev1/Olympus/.github/workflows/release.yml
if command -v sha256sum >/dev/null 2>&1; then SUM="sha256sum"; else SUM="shasum -a 256"; fi
grep "  ${ARCHIVE}\$" SHA256SUMS | $SUM -c -

tar -xzf "${ARCHIVE}"
sudo install -m 0755 olym olym-activator_linux_amd64 olym-activator_linux_arm64 /usr/local/bin/
)
```

Verify the installation:

```sh
olym version
```

See [docs/install.md](docs/install.md) for full installation and verification details, or build from source with Go 1.26+ via `go build -o /usr/local/bin/olym ./cmd/olym`.

### 2. Write a `stack.yaml`

Define your server, tools, and shared MCP servers in `stack.yaml`:

```yaml
server:
  host: your-server.example.com
  user: root

mcps:
  github:
    command: npx
    args: ["@modelcontextprotocol/server-github"]
    env:
      GITHUB_TOKEN: ${GH_TOKEN}

agents:
  hermes:
    recipe: hermes
    mcps: [github]
    secrets:
      model-key: ${ANTHROPIC_KEY}
      github-token: ${GH_TOKEN}
```

`npx` stdio MCP servers run in recipes whose images include Node (such as Hermes, Codex, Claude Code and pi); OpenCode's image has no `npx`, so give it remote HTTP or SSE MCP servers (`url:`) instead.

Reference all secrets with `${VARIABLE}`. Store secret values in a mode `0600` `.env` file beside `stack.yaml` and never commit it (Olympus reads stack secret values only from this `.env` file, not from the process environment):

```sh
cat > .env <<'EOF'
GH_TOKEN=ghp_your_secret_token
ANTHROPIC_KEY=sk-ant-your_secret_key
EOF
chmod 600 .env
```

### 3. Deploy: Check &rarr; Plan &rarr; Apply

Validate your stack and generate `stack.lock`:

```sh
olym check
```

Inspect planned changes on your remote server without applying:

```sh
olym plan
```

Deploy the generation to your server under health-checked, rollback-protected supervision:

```sh
olym apply
```

### 4. Connect and inspect

After `olym apply`, Olympus prints the deployed status table along with copyable SSH tunnel commands for loopback web UIs (such as OpenCode on `127.0.0.1:4096`) and `docker compose` commands to stream logs or open a shell inside any tool container. Re-check health and endpoints any time with:

```sh
olym status
```

See [docs/usage/commands.md](docs/usage/commands.md) for all command options and [docs/usage/stack-reference.md](docs/usage/stack-reference.md) for the complete configuration reference. A comprehensive sample is available in [examples/full-stack/stack.yaml](examples/full-stack/stack.yaml).

## Build from source

Requires Go 1.26 or newer.

```sh
go build -o olym ./cmd/olym
./olym check -f stack.yaml
```

Commands: `check`, `build`, `update`, `plan`, `apply`, `status`, `rollback`, `gc`, `destroy`, `version`. See [CLI Commands](docs/usage/commands.md). Try any of the [examples](examples/) offline with `olym check -f <example>/stack.yaml -recipes ./recipes`.

## Status

`v0.1.0` is the first release. The full command cycle is tested on a disposable Ubuntu lab VM; see [M1 evidence](docs/tracker/features/core-plan-apply.md) for failures and limits. Expect breaking changes to `stack.yaml` before 1.0. See the [CHANGELOG](CHANGELOG.md).

## Docs

- [CLI Commands](docs/usage/commands.md): command-by-command reference
- [Stack Reference](docs/usage/stack-reference.md): field-by-field `stack.yaml` reference
- [Installation](docs/install.md): precompiled release binaries and building from source
- [Release Pipeline](docs/release.md): cross-compilation and release artifacts
- [PRD](docs/PRD.md): what Olympus is for, who it serves, v1 requirements and release criteria
- [TRD](docs/TRD.md): how it is built: architecture, file formats, activation, security, testing
- [Design doc](docs/architecture/design.md): architecture, example files, security defaults, future ideas
- [Architecture decisions](docs/ADR.md)
- [Landscape research](docs/Sources/landscape.md)

## Contributing

Work happens on branches cut from `development` and lands through pull requests; see [AGENTS.md](AGENTS.md) for the branch policy, code standard and security rules. Report security issues privately through GitHub's security advisories, not public issues.

## License

Olympus is licensed under the [Apache License 2.0](LICENSE). Tools that recipes install keep their own licenses; each recipe README records them.
