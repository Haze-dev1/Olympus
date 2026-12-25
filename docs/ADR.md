# Architecture decision records

Each section records one decision: the context, what was decided, what it costs, and the alternatives that were rejected and why. Read the rejected alternatives before proposing a change.

New ADRs go at the end, take the next number and follow the [template](#template). ADRs are not deleted; a reversed decision gets a new ADR, and the old one is marked "Superseded by".

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](#0001-record-architecture-decisions-as-adrs-in-this-repo) | Record architecture decisions as ADRs in this repo | Accepted |
| [0002](#0002-deploy-and-connect-tools-leave-runtime-orchestration-out) | Deploy and connect tools; leave runtime orchestration out | Accepted |
| [0003](#0003-target-an-existing-server-over-ssh-in-v1) | Target an existing server over SSH in v1 | Accepted |
| [0004](#0004-use-yaml-for-the-stack-file) | Use YAML for the stack file | Accepted |
| [0005](#0005-describe-each-tool-with-a-declarative-yaml-recipe) | Describe each tool with a declarative YAML recipe | Accepted, amended by 0016, 0018 |
| [0006](#0006-keep-official-recipes-in-one-folder-in-this-repo) | Keep official recipes in one folder in this repo | Accepted, source restriction superseded by 0026 |
| [0007](#0007-run-each-tool-in-its-own-docker-container) | Run each tool in its own Docker container | Accepted |
| [0008](#0008-pin-exact-versions-in-stacklock) | Pin exact versions in stack.lock | Accepted, amended by 0016, 0044 |
| [0009](#0009-keep-secrets-in-a-git-ignored-env-referenced-by-name) | Keep secrets in a git-ignored .env, referenced by name | Accepted |
| [0010](#0010-expose-nothing-publicly-by-default) | Expose nothing publicly by default | Accepted |
| [0011](#0011-make-apply-converge-to-the-desired-state-tracked-by-container-labels) | Make apply converge to the desired state, tracked by container labels | Superseded by 0014 |
| [0012](#0012-define-mcp-servers-and-skills-once-and-translate-them-per-tool) | Define MCP servers and skills once and translate them per tool | Accepted |
| [0013](#0013-write-olympus-in-go) | Write Olympus in Go | Accepted |
| [0014](#0014-evaluate-the-stack-locally-into-a-generation-then-activate-it-on-the-server) | Evaluate the stack locally into a generation, then activate it on the server | Accepted, amended by 0017 |
| [0015](#0015-use-one-docker-compose-project-as-the-runtime) | Use one Docker Compose project as the runtime | Accepted |
| [0016](#0016-pin-the-recipe-set-as-a-flake-style-input) | Pin the recipe set as a flake-style input | Accepted, source restriction superseded by 0026 |
| [0017](#0017-activate-on-the-server-and-roll-back-unless-the-cli-confirms) | Activate on the server, and roll back unless the CLI confirms | Accepted |
| [0018](#0018-build-structured-config-as-data-and-publish-json-schemas) | Build structured config as data, and publish JSON Schemas | Accepted |
| [0019](#0019-name-the-project-olympus-with-the-command-olym) | Name the project Olympus, with the command olym | Accepted |
| [0020](#0020-use-goccy-yaml-and-pelletier-toml-for-the-offline-core) | Use goccy YAML and pelletier TOML for the offline core | Accepted |
| [0021](#0021-keep-the-first-generation-contract-offline) | Keep the first generation contract offline | Accepted, output policy superseded by 0022; catalog boundary amended by 0026 |
| [0022](#0022-atomically-replace-owned-local-build-directories) | Atomically replace owned local build directories | Accepted |
| [0023](#0023-hash-the-extracted-catalog-tree-in-a-canonical-form) | Hash the extracted catalog tree in a canonical form | Accepted |
| [0024](#0024-resolve-image-digests-with-the-standard-library) | Resolve image digests with the standard library | Accepted |
| [0025](#0025-test-against-a-local-qemu-vm-from-the-ubuntu-cloud-image) | Test against a local QEMU VM from the Ubuntu cloud image | Accepted, amended by 0053 |
| [0026](#0026-wire-github-catalogs-and-preserve-local-development-overrides) | Wire GitHub catalogs and preserve local development overrides | Accepted |
| [0027](#0027-activate-a-generation-from-the-store-by-manifest-id) | Activate a generation from the store by manifest id | Accepted, amended by 0028, 0032, 0043 and 0052 |
| [0028](#0028-store-health-checks-in-the-generation-manifest) | Store health checks in the generation manifest | Accepted |
| [0029](#0029-verify-deployment-uploads-and-retain-the-activation-result) | Verify deployment uploads and retain the activation result | Accepted |
| [0030](#0030-address-rendered-files-by-tool-hash-across-generations) | Address rendered files by tool hash across generations | Accepted, amended by 0058 |
| [0031](#0031-bind-activation-confirmation-and-saved-plans-to-one-request) | Bind activation confirmation and saved plans to one request | Accepted |
| [0032](#0032-fingerprint-secrets-with-a-server-key-and-restore-partial-installs) | Fingerprint secrets with a server key and restore partial installs | Accepted |
| [0033](#0033-record-image-tag-overrides-in-the-image-lock) | Record image tag overrides in the image lock | Accepted |
| [0035](#0035-build-tools-without-an-official-image-from-a-recipe-supplied-dockerfile) | Build tools without an official image from a recipe-supplied Dockerfile | Accepted |
| [0036](#0036-deliver-writable-managed-config-with-a-compose-init-service) | Deliver writable managed config with a Compose init service | Accepted, amended by 0055 |
| [0037](#0037-encode-mcp-secrets-as-tool-native-environment-references) | Encode MCP secrets as tool-native environment references | Accepted, amended by 0047 |
| [0038](#0038-mount-shared-skills-read-only-where-supported-and-copy-them-where-the-tool-writes) | Mount shared skills read-only where supported, and copy them where the tool writes | Accepted |
| [0039](#0039-configure-hermes-channels-as-environment-variables) | Configure Hermes channels as environment variables | Accepted |

| [0040](#0040-resolve-optional-catalog-refs-to-locked-commits) | Resolve optional catalog refs to locked commits | Accepted |
| [0041](#0041-prepare-content-addressed-built-images-before-starting-services) | Prepare content-addressed built images before starting services | Accepted, amended by 0051 |
| [0042](#0042-track-and-prune-only-previously-copied-skill-files) | Track and prune only previously copied skill files | Accepted |
| [0043](#0043-recreate-only-the-containers-whose-secrets-changed-including-on-revert) | Recreate only the containers whose secrets changed, including on revert | Accepted, amends 0027 and 0032, amended by 0057 |
| [0044](#0044-preflight-the-server-before-plan-and-apply) | Preflight the server before `plan` and `apply` | Accepted, amended by 0061 |
| [0045](#0045-render-recipe-runtime-limits-as-fixed-compose-keys) | Render recipe runtime limits as fixed Compose keys | Accepted |
| [0046](#0046-vendor-openbots-seccomp-profile-and-pin-an-exact-release) | Vendor OpenBot's seccomp profile and pin an exact release | Accepted |
| [0047](#0047-carry-an-explicit-remote-transport-for-mcp-servers) | Carry an explicit remote transport for MCP servers | Accepted, amends 0037, amended by 0050 |
| [0048](#0048-cross-compile-release-binaries-and-verify-activator-checksum-against-release-build) | Cross-compile release binaries and verify activator checksum against release build | Accepted, amends 0029, amended by 0049 |
| [0049](#0049-require-an-explicit-opt-in-for-unsigned-development-activators) | Require an explicit opt-in for unsigned development activators | Accepted, amends 0048 |
| [0050](#0050-honour-or-reject-sse-for-hermes-codex-and-opencode) | Honour or reject SSE for Hermes, Codex and OpenCode | Accepted, amends 0047 |
| [0051](#0051-pin-built-image-inputs-with-committed-lockfiles-and-a-fetch-stage) | Pin built-image inputs with committed lockfiles and a fetch stage | Accepted, amends 0041, amended by 0056 |
| [0052](#0052-record-post-install-completion-by-stack-tool-name) | Record post-install completion by stack tool name | Accepted, amends 0027 |
| [0053](#0053-select-the-test-lab-guest-os-and-architecture) | Select the test lab guest OS and architecture | Accepted, amends 0025 |
| [0054](#0054-bound-and-verify-semantic-plan-reads) | Bound and verify semantic plan reads | Accepted |
| [0055](#0055-bind-managed-init-policy-to-tool-identity) | Bind managed init policy to tool identity | Accepted, amends 0036, amended by 0058 |
| [0056](#0056-keep-npm-lifecycle-scripts-out-of-built-images) | Keep npm lifecycle scripts out of built images | Accepted, amends 0051 |
| [0057](#0057-preserve-init-order-during-secret-rotation) | Preserve init order during secret rotation | Accepted, amends 0043 |
| [0058](#0058-make-tool-store-files-readable-to-the-container-user) | Make tool store files readable to the container user | Accepted, amends 0030 and 0055 |
| [0059](#0059-let-recipes-reject-mcp-transports-they-cannot-use) | Let recipes reject MCP transports they cannot use | Accepted, amends 0047 and 0050 |
| [0060](#0060-allow-repeated-argv-entries) | Allow repeated argv entries | Accepted, amends the recipe and stack schemas |
| [0061](#0061-resolve-platforms-for-digest-pinned-images-on-update) | Resolve platforms for digest-pinned images on update | Accepted, amends 0044 |
| [0062](#0062-validate-cli-options-per-command) | Validate CLI options per command | Accepted |
| [0063](#0063-harden-generation-and-activation-from-the-pre-v1-review) | Harden generation and activation from the pre-v1 review | Accepted, amends 0015, 0017 and 0030 |
| [0064](#0064-expose-pending-activation-recovery-to-status-and-apply) | Expose pending activation recovery to status and apply | Accepted |
| [0065](#0065-treat-api-key-secrets-as-the-provider-login) | Treat API key secrets as the provider login | Accepted |
| [0066](#0066-harden-init-writes-gc-lifecycle-secret-mappings-preflight-and-recipe-defaults) | Harden init writes, GC lifecycle, secret mappings, preflight, and recipe defaults | Accepted, amends 0036, 0044, 0045 and 0063 |
| [0067](#0067-stream-deploy-progress-surface-operational-status-auto-wire-channel-token-secrets-and-unify-cli-ergonomics) | Stream deploy progress, surface operational status, auto-wire channel token secrets, and unify CLI ergonomics | Accepted, amends 0039, 0062 and 0064 |
| [0068](#0068-guard-generation-recovery-rollback-and-saved-plans-under-lock) | Guard generation recovery, rollback and saved plans under lock | Accepted, amends 0031, 0063 and 0067 |

## 0001. Record architecture decisions as ADRs in this repo

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

The project's first decisions were made in a long brainstorming conversation. Several ideas were proposed, cut and re-added there (for example, server provisioning and agent orchestration). Without a record, those questions get reopened every time someone new joins, or every time the author forgets why something was cut.

### Decision

We will record each significant architecture decision as a numbered section in this file, `docs/ADR.md`, using the template at the end. ADRs are never deleted; a reversed decision gets a new ADR, and the old one is marked "Superseded by".

### Consequences

- Rejected options stay visible, with the reason they were rejected.
- Writing an ADR adds a small cost to each decision.
- ADRs can drift from the code if nobody updates their status.

### Alternatives considered

- **Decisions only in the design doc:** the design doc describes the current design, so old reasoning gets overwritten as it changes.
- **Decisions in issue or chat threads:** hard to find later and not versioned with the code.

## 0002. Deploy and connect tools; leave runtime orchestration out

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

Three levels of ambition were considered:

1. **Co-deploy:** install several tools on one server from one file.
2. **Connect:** also wire them together (shared MCP servers and skills, later agent-to-agent calls).
3. **Orchestrate:** also control how agents work together at runtime (who delegates to whom, routing, policies).

Terraform's model is to set things up, not to run them. Orchestration is already the focus of Orloj, kagent, AgentTeams and agent frameworks.

### Decision

We will build levels 1 and 2. Level 3 (orchestration) is out of scope. Orchestrators can be deployed as recipes like any other tool.

### Consequences

- The tool stays a setup tool with a clear boundary: once `apply` finishes, it is not in the request path.
- Users who want manager and worker agents need a separate orchestrator.
- Connecting tools (level 2) still needs per-tool knowledge, which lives in recipes.

### Alternatives considered

- **Co-deploy only:** it is Docker Compose plus provisioning; Dokploy and Coolify templates already do this, so it adds little.
- **Include orchestration:** competes with dedicated frameworks, and puts the tool in every agent's runtime path, which makes it far harder to build and to keep secure.

## 0003. Target an existing server over SSH in v1

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

The tool could either create servers on a cloud provider (like Terraform) or set up a server that already exists. The author's pain is setting up a VPS, not buying one. Home servers also need support, and they have no cloud API.

### Decision

We will take a host address and SSH key, and set up that server. Creating servers is left for later and will run as a step before this one.

### Consequences

- No cloud API tokens, provider plugins or infrastructure state files in v1.
- Works the same for any VPS provider and for home servers.
- Users create the server, firewall and DNS by hand, or with their own Terraform.
- Adding provisioning later means a step that creates a server and passes its address to the existing flow.

### Alternatives considered

- **Provision servers through OpenTofu from day one:** adds cloud accounts, tokens and state handling before the core idea is proven. aideploy took this route and its public CLI supports one provider.
- **Call provider APIs directly (as ClawHost does with Hetzner):** ties the tool to specific providers and still needs state tracking.

## 0004. Use YAML for the stack file

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

The stack file is what users write and commit. It needs to be easy to read and edit, and close to what users already copy from the tools' own READMEs.

### Decision

We will use YAML for `stack.yaml`, with secrets referenced as `${NAME}`.

### Consequences

- Familiar to anyone who has used Docker Compose, which most of these tools ship with.
- Many editors can validate it against a JSON Schema.
- No loops or functions: repeated blocks must be written out, or handled by features such as `count:` later.
- YAML has known traps (indentation, unquoted values like `no` becoming booleans); validation must report them clearly.

### Alternatives considered

- **HCL:** familiar to Terraform users, but uncommon elsewhere and less tooling outside the HashiCorp ecosystem.
- **TypeScript or Python code (Pulumi style):** most flexible, but the config becomes a program to review and run, which is harder for agents and people to edit safely.
- **Nix:** the strongest reproducibility, but most users do not know the language, which defeats the goal of being easy to use.

## 0005. Describe each tool with a declarative YAML recipe

- **Status:** Accepted, amended by [0016](#0016-pin-the-recipe-set-as-a-flake-style-input) (recipes no longer carry their own version); amended by [0018](#0018-build-structured-config-as-data-and-publish-json-schemas) (structured config built as data)
- **Date:** 2026-10-19

### Context

The tool should support every major agent and harness. It can only do that if adding one is cheap and does not require changing the core, the way Terraform has providers and Nix has packages.

### Decision

We will describe each tool as a recipe: `recipes/<tool>/recipe.yaml` plus config templates. A recipe declares the image, resources, volumes, health check, secrets, templates, and a `supports` block saying how MCP servers, skills and channels map into the tool's config. An optional shell hook covers steps that templates cannot express.

### Consequences

- Contributors can add tools without learning the core's language.
- Recipes are easy to review for security: they are data, plus at most one hook.
- The core must implement every feature recipes can declare, so the recipe schema becomes a compatibility contract.
- Some tools will need the shell hook, which is less safe to review than declarative fields.

### Alternatives considered

- **Recipes as code (TypeScript or Python modules):** more flexible, but every recipe becomes code to audit and a dependency of the core's language. Can be added later if templates hit a wall.
- **Hard-code each tool in the core:** fastest for the first two tools, but every new tool and every upstream change needs a core release.

## 0006. Keep official recipes in one folder in this repo

- **Status:** Accepted; catalog/local development boundary amended by [0026](#0026-wire-github-catalogs-and-preserve-local-development-overrides)
- **Date:** 2026-10-19

### Context

Recipes could live in this repo or be fetched from any git URL. Both are git; the question is who controls quality and how users find recipes.

### Decision

We will keep all official recipes in `recipes/` in this repository, as Homebrew core and nixpkgs do. Fetching recipes from other git URLs is deferred.

### Consequences

- One place to review, test and keep recipes consistent.
- Recipe changes ship through this repo's review process.
- Third parties cannot publish a recipe without a pull request here.
- The repo grows with every supported tool.

### Alternatives considered

- **Any git URL (like Terraform modules and Nix flakes):** lets anyone publish, but makes quality and security review impossible to enforce early on. Planned as an addition once the format is stable.
- **A separate recipes repository:** adds version coordination between two repos before there is a reason to split.

## 0007. Run each tool in its own Docker container

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

Tools need different runtimes (Node, Python, Rust binaries) and keep state in their own directories. One compromised or misbehaving tool should not be able to read another's secrets.

### Decision

We will run each tool as its own container on the server, with its own volumes and only its own secrets mounted.

### Consequences

- Isolation between tools, and clean removal with `destroy`.
- Most tools already publish images or Dockerfiles.
- Tools that expect to call each other as local programs (for example, an MCP server started as a subprocess) cannot do so across containers. Agent-to-agent calls (v2) will need HTTP MCP endpoints on a private Docker network.
- Docker must be installed, and Docker group membership is effectively root on the host.

### Alternatives considered

- **One container for everything:** simpler wiring, but no isolation between tools and one tool's crash or upgrade affects all.
- **Native installs with systemd:** no Docker dependency, but tools' runtimes conflict and clean removal is hard.
- **NixOS modules:** reproducible and isolated, but requires NixOS on the server and Nix knowledge from users.

## 0008. Pin exact versions in stack.lock

- **Status:** Accepted, amended by [0016](#0016-pin-the-recipe-set-as-a-flake-style-input) (the lock pins the recipe input revision, not per-recipe versions) and [0044](#0044-preflight-the-server-before-plan-and-apply) (the lock also records the resolved image platforms)
- **Date:** 2026-10-19

### Context

Reproducibility is a core goal. Image tags such as `latest` or `0.22` can point to different builds over time, and recipes change too.

### Decision

We will write `stack.lock` on the first `apply`, recording each tool's image digest and recipe version. Later applies use the locked versions until the user runs `update`. Users commit `stack.lock` next to `stack.yaml`.

### Consequences

- The same two files give the same versions on any server.
- Upgrades are explicit and show up as a diff in git.
- Users must remember to run `update` to get new versions.
- The lock file covers the setup, not data: agent memory, chat history and logins still need backups.

### Alternatives considered

- **Pin versions only in stack.yaml:** a tag can move; only a digest is exact.
- **No lock, always pull latest:** simple, but two servers set up a day apart can differ, which defeats the goal.

## 0009. Keep secrets in a git-ignored .env, referenced by name

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

A stack needs model API keys, chat bot tokens, GitHub tokens and coding-agent login tokens. `stack.yaml` is meant to be committed and shared; secrets must not be.

### Decision

We will reference secrets in `stack.yaml` as `${NAME}` and read their values from a local `.env` file that git ignores. On `apply`, each tool receives only the secrets its recipe declares, written to files readable only by that tool. Secret values never appear in `plan` output, logs or `stack.lock`.

### Consequences

- `stack.yaml` and `stack.lock` are safe to commit and share.
- A future AI-driven mode can edit the stack file without ever seeing secret values.
- The `.env` file must be copied to each machine that runs `apply`, by hand.
- A lost `.env` means re-collecting every token.

### Alternatives considered

- **Secrets inline in stack.yaml:** the file could not be committed or shared.
- **Encrypted secrets in git (sops and age):** the better long-term answer, but adds key management to v1. Planned for later.
- **Password manager integration:** depends on which manager each user has; planned for later.

## 0010. Expose nothing publicly by default

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

Agent gateways and dashboards often ship with weak or no authentication. Exposed OpenClaw gateways with no auth have been found on Shodan. Users of this tool will put API keys and code access behind these services.

### Decision

We will bind every tool's ports to localhost on the server. Users reach web UIs through an SSH tunnel. Opening a port publicly requires an explicit setting in `stack.yaml`. Chat channels require an allow-list of users.

### Consequences

- A fresh stack has only SSH reachable from outside.
- Reaching a web UI needs an SSH tunnel command, which is less convenient than a URL.
- Webhook-based integrations that need inbound traffic will need an explicit setting.

### Alternatives considered

- **Public ports behind each tool's own login:** relies on every tool's auth being correct, which is the failure seen on Shodan.
- **Tailscale from day one:** gives friendlier URLs, but adds an account and auth key to v1. Planned for later.
- **A reverse proxy with HTTPS and a shared login:** needs a domain and certificate handling in v1.

## 0011. Make apply converge to the desired state, tracked by container labels

- **Status:** Superseded by [0014](#0014-evaluate-the-stack-locally-into-a-generation-then-activate-it-on-the-server)
- **Date:** 2026-10-19

### Context

A one-shot installer would be simpler, but users need to add, remove and upgrade tools over time. Terraform tracks what it created in a state file; on a single server, the server itself can hold that record.

### Decision

We will make `apply` compare the file with what is running and change only the differences. Olympus labels every container and volume it creates; those labels are the record of what it manages. `plan` shows the same comparison without changing anything.

### Consequences

- Re-running `apply` is safe and makes no changes when nothing changed.
- No separate state file to lose or keep in sync in v1.
- Containers the user started by hand are left alone, because they lack the labels.
- This does not extend to multiple servers or cloud resources; those will need a real state file.

### Alternatives considered

- **One-shot installer script:** cannot remove or upgrade cleanly, and is not "Terraform-like".
- **Local state file (Terraform style):** needed later for multiple servers, but in v1 it can drift from the server and adds a file to keep safe.

## 0012. Define MCP servers and skills once and translate them per tool

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

Each tool stores MCP servers in a different place and format: Hermes in `config.yaml` under `mcp_servers`, Codex in `config.toml`, Claude Code in `.mcp.json`, OpenCode in `opencode.json`. Skills also live in tool-specific folders. Configuring the same server five times is the main manual work this tool removes.

### Decision

We will define MCP servers under a top-level `mcps:` block and skills under `skills:` in `stack.yaml`. Each agent lists which ones it gets. Each recipe's `supports` block says where and in which format its tool expects them, and the core writes them there.

### Consequences

- One change in `stack.yaml` updates every tool's MCP config.
- Recipes carry the knowledge of each tool's config format, so format changes upstream are fixed in one recipe.
- Tool-specific MCP options that do not map to the shared format need an escape hatch per recipe.
- A tool that does not support MCP or skills produces a warning, so users know it was skipped.

### Alternatives considered

- **Configure MCP servers inside each agent's own block:** repeats the same server per tool, which is the problem being solved.
- **One shared MCP gateway that all tools connect to:** fewer config entries, but adds a running service in the request path; may come later alongside the model gateway idea.

## 0013. Write Olympus in Go

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

The tool is a CLI that runs on developers' machines, talks SSH to servers, parses YAML, renders templates and drives Docker. Terraform, OpenTofu, Docker and Docker Compose are all written in Go. The earlier lean towards TypeScript rested on its MCP SDK, which matters only for the v3 MCP mode.

### Decision

We will write Olympus in Go and ship it as a single static binary, as Terraform does.

### Consequences

- Users install one file; no Node or Python runtime on their machine.
- Mature libraries for what the core needs: `golang.org/x/crypto/ssh`, YAML parsing, `text/template`, and the Docker and Compose ecosystem.
- Cross-compiling for Linux, macOS and Windows is built in.
- Contributors need Go; recipes stay YAML, so recipe authors do not.
- The v3 MCP mode will use a Go MCP SDK, which is less established than the TypeScript one.

### Alternatives considered

- **TypeScript:** the best MCP SDK, but users need a Node runtime or a bundled binary, and its SSH and Docker libraries are less used for this kind of tool.
- **Python:** fast to write, but packaging a CLI with its runtime is fragile across user machines.
- **Rust:** single binary too, but slower to write for one developer and fewer libraries in the Docker and Compose space.

## 0014. Evaluate the stack locally into a generation, then activate it on the server

- **Status:** Accepted, amended by [0017](#0017-activate-on-the-server-and-roll-back-unless-the-cli-confirms) (activation runs on the server with confirm-or-rollback) and [0021](#0021-keep-the-first-generation-contract-offline) (first offline artifact contract)
- **Date:** 2026-10-19
- **Supersedes:** [0011](#0011-make-apply-converge-to-the-desired-state-tracked-by-container-labels)

### Context

The project takes its reproducibility model from Nix flakes and its workflow from Terraform. ADR 0011 used container labels as the only record of what is installed. That gives no rollback, and `plan` cannot show config-file changes without rendering on the server. Terraform's alternative, a local state file, can drift from the server and has to be kept safe.

### Decision

We will split every change into two phases:

1. **Evaluate (local, pure):** read `stack.yaml`, `stack.lock` and the locked recipes, validate, and render everything into a **generation**: a Compose file, each tool's config files and a manifest. Secret values are not read in this phase, only their names. Each tool's rendered output gets a content hash. The same inputs always produce the same generation.
2. **Activate (server):** under a server-side lock, upload tool outputs whose hash the server lacks to `/var/lib/olympus/store/<hash>/`, write `generations/<n>/` pointing at those store paths, write secret files, run Compose, and run health checks. If they pass, `current` points to `<n>`; if not, `current` stays on the previous generation.

`plan` compares the newly built generation's hashes with the server's `current` manifest. The server's generations are the state. New commands follow from this: `build` (evaluate only), `rollback` (point `current` at the previous generation and re-activate) and `gc` (delete store entries no kept generation uses).

### Consequences

- Rollback is one command, like `nixos-rebuild --rollback`.
- `check` and `build` run without a server, so most logic is testable offline.
- `plan` shows file-level diffs and changes made by hand on the server (drift), because both sides are concrete files.
- A tool restarts only when its hash changes.
- The server keeps old generations and store entries, which use disk until `gc` runs.
- State lives on the server: losing the server loses its generation history, though `stack.yaml` and `stack.lock` still rebuild the current setup.

### Alternatives considered

- **Container labels as the only state (ADR 0011):** no rollback, and config-file changes are invisible until applied.
- **Terraform-style local state file:** can drift from the server, must be stored and locked separately, and gives no rollback. Considered and rejected on 2026-10-19.
- **Render on the server:** `plan` would need the server for everything, and evaluation could not be tested offline.

## 0015. Use one Docker Compose project as the runtime

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

ADR 0007 runs each tool in its own container. Something has to create, recreate and remove those containers when a generation changes. Docker Compose already recreates only the services whose configuration changed, removes services that are no longer listed, and labels its containers.

### Decision

We will render each generation as one Compose project (`docker compose -p olympus`). Activation runs `docker compose up -d --remove-orphans` against the generation's Compose file. Recipes describe services that the core turns into Compose service entries.

### Consequences

- We do not write our own container reconciler.
- Users can inspect a running system with ordinary `docker compose` commands.
- The server needs the Docker Compose v2 plugin; the core installs it with Docker.
- Features Compose cannot express (some health and ordering rules) need workarounds in the core or a recipe hook.
- Only containers in the `olympus` Compose project are touched, which keeps rule A11.

### Alternatives considered

- **Call the Docker API directly:** full control, but we would rebuild what Compose already does: diffing, recreate on change, orphan removal.
- **systemd units per tool:** no Docker Compose dependency, but loses Compose's change detection and makes container networking manual.
- **Kubernetes (k3s):** handles everything, but is heavy for one small server and adds a cluster to operate.

## 0016. Pin the recipe set as a flake-style input

- **Status:** Accepted; catalog/local development boundary amended by [0026](#0026-wire-github-catalogs-and-preserve-local-development-overrides)
- **Date:** 2026-10-19
- **Amends:** [0005](#0005-describe-each-tool-with-a-declarative-yaml-recipe), [0008](#0008-pin-exact-versions-in-stacklock)

### Context

ADR 0005 gave each recipe its own semver, and ADR 0008 locked each recipe version separately. Nix flakes instead pin a whole input, such as `nixpkgs`, to one git revision and a content hash, which is simpler and pins every recipe at once.

### Decision

We will add an `inputs:` block to `stack.yaml`. In v1 it has one input, `recipes`, pointing at this repo's `recipes/` folder. `stack.lock` records the input's git revision and content hash, alongside each tool's image digest. `update` moves the input to a newer revision. Recipes no longer carry their own `version` field. Per ADR 0006, v1 accepts only the official repo as the recipes input.

### Consequences

- One revision pins every recipe, so recipes that change together stay consistent.
- Upgrading one tool's recipe upgrades the whole recipe set; users who need to hold one tool back pin its image instead.
- The CLI must fetch a git revision, so evaluation needs network access the first time and a local cache afterwards.
- Allowing other git URLs later (deferred by ADR 0006) only needs more inputs, not a new mechanism.

### Alternatives considered

- **Per-recipe semver (ADR 0005 as first written):** many versions to coordinate and a registry to resolve them.
- **Recipes bundled into the CLI binary:** no fetching, but every recipe fix needs a CLI release.
- **Vendoring recipes into the user's repo:** fully offline, but users stop getting fixes.

## 0017. Activate on the server, and roll back unless the CLI confirms

- **Status:** Accepted
- **Date:** 2026-10-19
- **Amends:** [0014](#0014-evaluate-the-stack-locally-into-a-generation-then-activate-it-on-the-server)

### Context

ADR 0014 left the decision to switch generations or roll back with the CLI on the user's machine. If the SSH connection drops mid-`apply`, or the new generation breaks the user's access to the server, the CLI cannot finish either path and the server is left between generations. [deploy-rs](https://github.com/serokell/deploy-rs) solves the same problem for NixOS with "magic rollback": the server rolls itself back unless the deployer reconnects and confirms in time.

### Decision

We will run activation on the server. `apply` uploads the matching Linux build of the Olympus binary to `/var/lib/olympus/bin/` (if that version is not already there) and starts it as `olym activate <n>`, detached from the SSH session. The activator:

1. takes the server lock, writes secret files, runs `docker compose up` for generation `<n>`, and runs health checks;
2. on a failed health check, re-activates the previous generation and exits;
3. on success, waits for confirmation. The CLI opens a **new** SSH connection and runs `olym confirm <n>`, which proves SSH still works after the change;
4. without confirmation before the timeout (default 60 seconds), re-activates the previous generation;
5. with confirmation, points `current` at `<n>` and releases the lock.

`rollback` uses the same activator. `apply --no-confirm` skips step 3 for unattended runs.

### Consequences

- A dropped connection, a crashed laptop or a change that locks the user out ends in a known state: the previous generation, restored by the server.
- The activator's logic runs in one place, which the future multi-server mode can reuse.
- The server runs a copy of the Olympus binary; releases must ship Linux builds for amd64 and arm64, and its version must match the CLI's.
- Every `apply` takes at least as long as the health checks plus one reconnect.
- Activation logs live on the server (`/var/lib/olympus/log/`); the CLI streams them while connected.

### Alternatives considered

- **CLI-driven activation (ADR 0014 as first written):** leaves the server between generations when the connection drops.
- **A shell script as the activator:** no binary to ship, but the lock, health checks, rollback and timeout logic would exist twice, once in Go and once in shell.
- **A long-running agent daemon on the server:** handles confirmations too, but adds a service that must stay up, be updated and be secured, for something needed only during deploys.

## 0018. Build structured config as data, and publish JSON Schemas

- **Status:** Accepted
- **Date:** 2026-10-19
- **Amends:** [0005](#0005-describe-each-tool-with-a-declarative-yaml-recipe)

### Context

Helm generates Kubernetes YAML by templating text, and its best-known problems come from that: indentation bugs, `nindent` workarounds and quoting errors. Most of what Olympus renders is structured: the Compose file and MCP server entries in YAML, TOML or JSON. Helm's `values.schema.json` also shows the value of a published schema for user input.

### Decision

We will build the Compose file and every config written through a recipe's `supports` block as data structures in Go, then encode them with a YAML, TOML or JSON encoder. Recipe `templates` remain for files that have no structured form; templates never produce YAML, TOML or JSON for keys the core already manages. We will publish JSON Schemas for `stack.yaml` and `recipe.yaml`, use them in `check`, and reference them so editors can validate and autocomplete. The server keeps the last N generations (`keep`, default 5); `gc` removes older ones.

### Consequences

- No indentation or quoting bugs in generated config, and output is byte-stable, which ADR 0014's hashes need.
- The core needs an encoder per format (YAML, TOML, JSON), and recipes must describe structure (`supports`) rather than paste raw config.
- Users get editor validation and autocomplete from the schemas.
- Schemas must be kept in step with the specs; `check` uses them, so drift shows up as failing validation.

### Alternatives considered

- **Text templates for everything (Helm's approach):** flexible, but brings its known bugs and makes outputs less stable.
- **Validation only in Go code, no published schema:** one less artifact, but users get no editor support and recipe authors have no machine-readable contract.

## 0019. Name the project Olympus, with the command olym

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

The project started under the working name "AITerraform". Terraform is a HashiCorp trademark, so a name built on it suggests an affiliation that does not exist. The command name also appears in every user flow, in server paths and in package names, so it had to be settled before code.

### Decision

The project is **Olympus**. The command and binary are **`olym`** (`olym plan`, `olym apply`, `olym rollback`). Server files live in `/var/lib/olympus/`, and the Compose project is named `olympus`. Packages are published as `olym` on Homebrew, through the project's own tap at first, and on the AUR.

### Consequences

- Every path, project name and example in the docs uses the new names; the repository folder name on disk is unchanged and does not matter to users.
- A short command is quick to type in every flow.
- An own Homebrew tap needs no approval but must be maintained; moving to homebrew-core later requires meeting its notability rules.
- The `olym` name still has to be checked as free in Homebrew and the AUR before the first release.

### Alternatives considered

- **Keep "AITerraform":** implies an affiliation with HashiCorp's Terraform and invites trademark trouble.
- **`olympus` as the command:** clear, but long to type in every command.
- **homebrew-core from the first release:** needs a track record the project does not have yet.

## 0020. Use goccy YAML and pelletier TOML for the offline core

- **Status:** Accepted, explicitly approved by the user
- **Date:** 2026-10-19

### Context

Go has no standard YAML or TOML parser. Offline builds need YAML positions for safe diagnostics and deterministic encoders for YAML, TOML and JSON. Dependencies require explicit approval.

### Decision

Pin `github.com/goccy/go-yaml v1.19.2` for YAML syntax trees and encoding, and `github.com/pelletier/go-toml/v2 v2.4.3` for TOML decoding and encoding. Both were approved at these exact versions before installation. Keep JSON, flags, templates, hashing and tests in the standard library.

Maintenance evidence checked on 2026-10-19: [goccy v1.19.2](https://github.com/goccy/go-yaml/releases/tag/v1.19.2) fixes an anchor-reference regression; [pelletier v2.4.3](https://github.com/pelletier/go-toml/releases/tag/v2.4.3), released 2026-07-05, includes correctness fixes and nesting limits. Both modules declare Go 1.21 and no dependencies. Olympus requires Go 1.25 for confined filesystem APIs.

The published input schemas are embedded. A small validator evaluates only their current vocabulary, retaining YAML positions and adding semantic checks in `stack` and `recipe`. It is not a general JSON Schema implementation. New schema keywords require validator support and tests. YAML is decoded as inert data, then validated into typed inputs; aliases, anchors and tags are rejected. Diagnostics do not echo scalar input or parser snippets.

### Consequences

- Only two external modules are needed for this slice.
- Encoded output and hash streams are deterministic and covered by golden tests.
- Schema vocabulary support must evolve with the schemas. A complete schema implementation remains a later dependency decision.

### Alternatives considered

- **Hand-written YAML/TOML parsers:** substantially more code and edge cases than maintained libraries.
- **A third JSON Schema library:** unnecessary for the vocabulary used in this slice and not approved.
- **A CLI framework:** standard `flag` handles two commands.

## 0021. Keep the first generation contract offline

- **Status:** Accepted; catalog/local development boundary amended by [0026](#0026-wire-github-catalogs-and-preserve-local-development-overrides); output preservation policy superseded by [0022](#0022-atomically-replace-owned-local-build-directories)
- **Date:** 2026-10-19
- **Amends:** [0014](#0014-evaluate-the-stack-locally-into-a-generation-then-activate-it-on-the-server), for the first offline slice only

### Context

M1 steps 1–3 must run before catalog fetching, lock files, image resolution or activation exist. The user explicitly scoped this slice to local recipe input and a fictional test recipe. Runtime MCP secret delivery remains open per real tool in TRD section 16.

### Decision

Use local recipes and canonical recipe/template content identity instead of a pinned catalog revision. Emit `compose.yaml`, `manifest.json` and `tools/<tool>/files/<container path>` into `.olympus/build`, or `-o`. File binds are relative to this local directory. Service hashes include canonical service JSON and the TRD 6.3 file stream; generation hashes exclude `id`. Canonical JSON recursively sorts keys. Omit the derived hash label to avoid hashing a label containing itself.

The CLI scans `.env` names without retaining or resolving values; only names enter evaluation. For the test recipe, explicitly supplied secrets map to recipe `env` targets, and MCP config references those target names. Compose references a future per-tool runtime environment file; this slice never creates it. No general MCP secret mechanism or wrapper scripts are introduced. Real-tool delivery stays open.

Keep ports private, reject public requests and channel rendering, and never execute hooks or health checks. Allow identical output directories to be reused; preserve differing existing output and require a fresh directory. This avoids unrequested deletion and stale files. Server artifact assembly, digest enforcement and runtime secret materialization belong to later slices.

### Consequences

- Offline builds are deterministic and testable without credentials, Docker or a server.
- The artifact contains tagged images and future secret-file references. It is not a deployable locked generation.
- Changed builds need a fresh `-o` directory.
- This does not settle per-tool runtime secret syntax or delivery.

### Alternatives considered

- **Implement catalog/lock/activation now:** outside the requested scope.
- **Resolve secrets while rendering:** violates purity and risks leaking values into outputs and hashes.
- **A general wrapper mechanism:** explicitly deferred by the user.
- **Delete the existing output automatically:** risks deleting user files and requires separate confirmation under repository policy.

## 0022. Atomically replace owned local build directories

- **Status:** Accepted, requested in PR #5 review
- **Date:** 2026-10-19
- **Supersedes:** The existing-output preservation policy in [0021](#0021-keep-the-first-generation-contract-offline); all other offline boundaries remain unchanged

### Context

The original offline builder refused changed output at the default path, preventing ordinary build/edit/build use. The user authorized replacement and cleanup of tool-owned build output while requiring preservation of unrelated directories. Ordinary directory rename cannot atomically replace a non-empty destination.

### Decision

Recognize tool-owned output by a regular, non-symlink version-1 Olympus `manifest.json`, with a CLI version, input/tool maps and a generation ID matching canonical manifest contents. Refuse any existing directory without this marker. Stage all files and the manifest in a fresh sibling directory, verify that generation, then atomically exchange it with the owned build directory. Remove the exchanged old directory after publication. Failed staging leaves old output intact, and initial publication is exclusive so it cannot replace a directory created in the meantime.

Use the operating system's native atomic operations through the Go standard library's syscall interface, adding no dependency. Linux amd64/arm64 uses `renameat2` with `RENAME_EXCHANGE` or `RENAME_NOREPLACE`. macOS amd64/arm64 uses `renameatx_np` with `RENAME_SWAP` or `RENAME_EXCL`. Sources: [Linux rename manual](https://man7.org/linux/man-pages/man2/rename.2.html), [XNU syscall definitions](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/syscalls.master), [XNU rename flags](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/sys/stdio.h). Unsupported platforms or filesystem operations fail without a non-atomic fallback. Parent directory descriptors and confined filesystem APIs bound publication and cleanup to the selected local output parent.

### Consequences

- Rebuilding after edits works at the default output path and removes stale artifacts.
- A valid manifest declares the entire build directory tool-owned, including extra files placed there. It is an ownership marker, not authentication against a malicious local user.
- Staged content becomes visible as a complete directory. This promises atomic visibility, not power-loss durability or concurrent-build ordering.
- Linux amd64 is runtime-tested in this run. Other supported targets are cross-compiled; native runtime verification remains outstanding.

### Alternatives considered

- **Require a fresh directory after each edit:** breaks the requested default rebuild workflow.
- **Rename old output away, then rename new output into place:** leaves a window with no build directory.
- **Delete prior output before writing:** risks data loss on failed builds and exposes incomplete output.
- **Add a filesystem dependency:** unnecessary for the native operations needed here; dependency choices remain unchanged.

## 0023. Hash the extracted catalog tree in a canonical form

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

`stack.lock` pins the recipe catalog by commit and by a content hash ([0008](#0008-pin-exact-versions-in-stacklock), [0016](#0016-pin-the-recipe-set-as-a-flake-style-input)). The lock hash decides whether the cached tree is the one that revision produced, and it is the cache's directory name, so it must be reproducible by any Olympus version, on any machine, from the files alone. [TRD 6.4](TRD.md#64-lock-resolution) only said "sorted paths, file modes, contents", like a Nix NAR hash, which leaves the exact byte stream open.

The alternatives each had a problem. Hashing the downloaded tarball depends on gzip headers, entry order and mtimes that GitHub does not guarantee. A git tree hash depends on git's object format and does not hash a subdirectory directly. A NAR is well specified but implements a general serialization (directories, symlinks, executable bits, device nodes) for a use that only has regular files.

### Decision

We will hash the **extracted catalog subdirectory** with SHA-256 over this byte stream:

1. the domain string `olympus-catalog-v1` followed by a NUL byte;
2. for every regular file, sorted by relative path with `/` separators:
   - the relative path, NUL,
   - the permission bits (`0`–`777`) in octal, NUL,
   - the size in decimal, NUL,
   - the file contents,
   - NUL.

The result is `sha256-<hex>`, which is both the lock's `hash` and the cache directory name under `~/.cache/olympus/inputs/`. Directories, empty directories, mtimes, ownership and setuid/setgid/sticky bits are excluded. Symlinks and other non-regular files are rejected before hashing, not hashed.

### Consequences

- The hash can be recomputed from an extracted tree with no git, network or Docker, and cache entries are verified on every use.
- Content or permission changes change the hash; moving files, rewriting them in a different order, or changing mtimes does not.
- The hash is not a commit hash and not a NAR hash. A change to the format needs a new domain string (`olympus-catalog-v2`) so old and new values can never collide.
- Empty directories are not represented; recipes must not rely on them.
- Setuid/setgid/sticky bits are not represented; extraction does not preserve them either.

### Alternatives considered

- **Tarball bytes:** GitHub can regenerate the archive with different compression and metadata, so the same revision would hash differently.
- **Git tree hash:** exact for the repository, but extracting a subdirectory needs git object parsing, and the result would still not cover extracted modes as the cache sees them.
- **Nix NAR serialization:** proven, but far more format than regular files and modes need, and we would own a NAR implementation for one hash.
- **Contents only:** misses the executable bit, which recipe scripts need.
- **A per-file manifest in the lock:** same guarantee with a larger file and more code.

## 0024. Resolve image digests with the standard library

- **Status:** Accepted
- **Date:** 2026-10-19

### Context

The lock stores each tool image as a multi-architecture index digest ([TRD 5.3](TRD.md#53-lock-file-stacklock); security rule A7). Resolution happens by talking to the registry API, because the TRD excludes a local Docker daemon, and it must work for the official public images in v1. The TRD lists `github.com/google/go-containerregistry` as a candidate. That module is maintained (v0.22.1, 2026-09-04), but it brings a dependency tree for auth, transport, platforms and image manipulation that this narrow job does not need.

### Decision

We will resolve tags to index digests in `internal/lock` using `net/http` only:

- `GET /v2/<repository>/manifests/<tag>` with an `Accept` header for the OCI index and Docker manifest list;
- on `401`, follow an anonymous `Bearer` challenge once, then retry;
- reject anything that is not an index/list with at least one manifest;
- compute the SHA-256 of the response body and require the `Docker-Content-Digest` header, when present, to match;
- return `name@sha256:<hex>`. A reference that is already pinned is validated and returned without a network call.

v1 supports public registries with anonymous bearer auth only. Docker credential helpers, private registries, platform selection and fetching a platform manifest are out of scope; the digest is the index digest, as the lock requires.

### Consequences

- One less dependency and supply-chain surface in the binary; tests run against `httptest` with no network.
- We own the registry protocol edge cases: redirects, token challenges, content types and digest checks. They are covered by unit tests, but a real registry is only exercised end to end when `olym update` is wired and tested live.
- Private images fail with a clear registry error until a new ADR adds credentials.
- If private registries or credential helpers become required, adding `go-containerregistry` is the upgrade path, and this decision is superseded rather than patched indefinitely.

### Alternatives considered

- **`github.com/google/go-containerregistry` v0.22.1:** maintained and complete, but a large dependency for one unauthenticated request; not added pending a real need for credentials or platform handling.
- **Shell out to `crane`, `skopeo` or `docker`:** adds an external tool and a version to support, and Docker is explicitly not required.
- **Keep the tag in the lock:** moves on every pull and breaks A7 and reproducible generations.
- **Query the registry's web API or a third-party service:** undocumented, rate-limited, and trusts a third party for a security-relevant value.

## 0025. Test against a local QEMU VM from the Ubuntu cloud image

- **Status:** Accepted
- **Date:** 2026-10-19
- **Amended by:** [0053](#0053-select-the-test-lab-guest-os-and-architecture)

### Context

Everything from `olym plan` onward needs a real server to test against: SSH, sudo, systemd, a Docker install and Compose. The owner wants testing to leave their own machine's configuration untouched. Options were a privileged Docker container with systemd and Docker inside, a local VM, or a paid VPS.

### Decision

We will test against one disposable local VM, started by `lab/lab.sh`. It runs the official Ubuntu 24.04 server cloud image under QEMU with KVM, configured by cloud-init with a lab-only SSH key and a passwordless-sudo user `olympus`. QEMU's user-mode network makes it reachable only at `127.0.0.1:2222`. Its disk is a copy-on-write layer over the downloaded image, so a reset discards all changes in about 15 seconds. Everything the lab creates lives in `.lab/` in the repository; the only host requirement is the QEMU package. Tests pass the lab key, the lab `known_hosts` file and `XDG_CACHE_HOME=.lab/cache` to Olympus explicitly.

### Consequences

- Tests run against the same image cloud providers boot, with a real kernel, systemd and a from-scratch Docker install.
- No host configuration changes: no bridges, firewall rules, services, group changes, or writes to `~/.ssh` or `~/.cache`.
- Olympus needs a way to use a `known_hosts` file other than `~/.ssh/known_hosts` (the remote package already accepts one; the CLI must expose it).
- The lab is amd64 and runs on a developer machine. Port exposure from outside, a change that blocks SSH, and arm64 still need one run on a real VPS before release.
- About 4 GB of RAM while the VM runs, and about 600 MB for the image.

### Alternatives considered

- **Privileged Docker container with systemd and Docker inside:** fastest, but Docker-in-Docker storage, networking and systemd differ from a real server, and it needs a privileged container on the host.
- **The owner's Ubuntu 24.04 desktop ISO:** no download, but needs an installer run and produces a desktop system unlike a VPS.
- **A paid VPS for every test:** most realistic, but costs money, is slower to reset and needs network access for every run. Kept for the pre-release check.
- **libvirt or Incus:** convenient management, but they add system services, network bridges and group membership on the host.

## 0026. Wire GitHub catalogs and preserve local development overrides

- **Status:** Accepted
- **Date:** 2026-10-20
- **Supersedes:** The official-source-only restriction in [0006](#0006-keep-official-recipes-in-one-folder-in-this-repo) and [0016](#0016-pin-the-recipe-set-as-a-flake-style-input), and the catalog/lock deferral in [0021](#0021-keep-the-first-generation-contract-offline)

### Context

The requested M1 wiring selects arbitrary GitHub catalogs through `inputs.recipes` while retaining the existing local recipe development workflow. Official-only source restrictions and the first offline slice no longer describe the implemented CLI.

### Decision

Default to `github:Haze-dev1/Olympus/recipes` and accept `github:<owner>/<repo>[/<path>]`. Resolve the GitHub default-branch HEAD on `update` or the first `check`; pin its revision, canonical tree hash and tool index digests. Require an existing lock for catalog builds. Keep the existing lock format and pure evaluator, passing resolved revisions and image references as inputs.

An explicit local `-recipes` override skips the catalog pin with a visible message. Existing image pins remain enforced. Without a lock, local check/build retains the earlier development behavior and content identity. Refuse local `update`, which cannot produce a GitHub catalog revision. These artifacts remain subject to the existing offline runtime limitations.

Read optional `GITHUB_TOKEN` only at the CLI boundary and use it only on GitHub origins for commit lookups and tarballs. Strip it on redirects elsewhere and omit remote response bodies and transport details from catalog HTTP diagnostics.

### Consequences

- Existing locks give reproducible catalog builds without moving tags or resolving registry images again.
- Other GitHub catalogs are supported, but their recipes remain executable deployment inputs that users must trust.
- Local development can still produce unpinned artifacts without a lock and must not be treated as a deployable locked generation.
- Private registries remain unsupported; GitHub credentials never become registry credentials.

### Alternatives considered

- **Keep official-only sources:** conflicts with the requested source syntax and private repository support.
- **Require a synthetic local catalog pin:** would change the lock format and break the existing development workflow.
- **Forward one authenticated client to all downloads:** risks credential exposure to registries and redirect hosts.

## 0027. Activate a generation from the store by manifest id

- **Status:** Accepted, amended by [0028](#0028-store-health-checks-in-the-generation-manifest), [0032](#0032-fingerprint-secrets-with-a-server-key-and-restore-partial-installs), [0043](#0043-recreate-only-the-containers-whose-secrets-changed-including-on-revert) and [0052](#0052-record-post-install-completion-by-stack-tool-name)
- **Date:** 2026-10-20

### Context

ADR 0017 puts activation on the server: the CLI uploads the generation and starts `olym activate <n>` detached from SSH. TRD 7.1 describes the layout in shorthand (`store/gen-<generation hash>/`, `generations/1 -> ../store/gen-<hash>`, `current -> generations/2`), but it does not say what the activator receives, what it validates, how a confirmation is tied to one activation, or where a rollback gets its health checks. The manifest (TRD 5.4) carries per-tool hashes, image references, file hashes and secret names only; it has no health data, and the server has no recipes.

### Decision

We will activate by manifest id. `internal/activate` takes an id that must match `^sha256-[0-9a-f]{64}$`, reads `store/gen-<id>/manifest.json`, requires manifest version 1 and `manifest.id == id`, requires `compose.yaml` beside it, and validates every tool name with the stack name rule. Nothing in the manifest or the secrets payload may name a path outside the store, the generation or the tool's secrets directory.

The activator realises TRD 7.1 literally: `store/gen-<id>` holds the uploaded generation, `generations/<n>` is a relative symlink to `../store/gen-<id>`, and `current` is a relative symlink to `generations/<n>`. A confirmed activation numbers the generation `max+1`; rollback re-points `current` at an existing lower number instead of creating one.

One exclusive `flock` on `<root>/lock` covers activate, rollback and gc. `lock.json` records pid, user, command and start time, so a second caller fails fast (exit code 4) naming the holder; the kernel drops the lock when the process exits, so it never goes stale.

A confirmation is tied to one activation by a random 256-bit nonce in `state.json`. `Confirm` writes `<root>/confirm` only when the id and nonce match the waiting activation, and the activator deletes any confirmation file before it publishes the nonce, so a stale file can never confirm a later run.

Per-tool health checks come from a `HealthSource` interface keyed by generation id, defined in this package: an HTTP GET to `127.0.0.1:<port><path>` expecting 2xx, or a command run with `docker compose exec` in the tool's container. The manifest cannot supply them yet.

Compose is always `docker compose -p olympus -f <generation>/compose.yaml ...`, built from an argument list, so only the `olympus` project changes (A11) and no shell parses a path (A2).

### Consequences

- The generation is the only input: the activator needs no recipes, no stack lock and no network access of its own.
- A malformed or mismatched id fails before anything is created, and the store and secrets directories are the trust boundary for every uploaded value.
- Health data is a caller responsibility until the manifest carries it, so `olym rollback` on the server has nothing to pass yet. Automatic rollback re-runs the previous generation's Compose services and its health checks only when the caller supplied them. The follow-up below closes this.
- A revert restores the previous secret values: before installing new ones, the activator copies each affected tool's secrets to `secrets/<tool>.previous`, restores them if the new generation fails, and deletes the copy once the new generation is confirmed. If writing the new values fails partway (an I/O error, since the payload is validated first), the copies are not yet restored automatically; that edge is a follow-up.
- Relative symlinks keep the root movable and make `generations/<n>` readable on its own.
- The nonce costs one file and one field, and it is what makes a late `olym confirm` harmless instead of dangerous.

### Alternatives considered

- **Pass the whole manifest on the command line:** puts a generation's content, including secret names, into process arguments and lets a second caller's view diverge from the store.
- **A long-running activation daemon:** rejected in ADR 0017.
- **Health checks from the Compose file's `healthcheck:`:** Docker runs those inside the container and needs curl or a shell in the image; TRD 8.5 checks from the host for that reason.
- **Trust `lock.json` instead of `flock`:** a stale file would block every later run until someone deleted it.
- **A database or one state directory per activation:** more moving parts than one `state.json` and one confirmation file.

Follow-up: add an optional `health` field to `generation.Tool`, filled from `recipe.Health` in `internal/eval`, so `manifest.json` becomes the `HealthSource` and server-side rollback is self-contained. That change amends this decision.

## 0028. Store health checks in the generation manifest

- **Status:** Accepted
- **Date:** 2026-10-20
- **Amends:** [0027](#0027-activate-a-generation-from-the-store-by-manifest-id)

### Context

The activator has no recipes. Rollback needs the previous generation's readiness checks, so a caller-supplied map cannot be the durable source of health data.

### Decision

Each manifest tool may carry `health`, copied from its validated recipe: `http: {port, path}` or an argument-list `command`, and optional `timeout` as a Go duration string. Missing health remains valid for older version-1 manifests. Health changes affect the generation identity. Tool hashes retain their existing file-and-Compose definition.

`activate.ManifestHealthSource` adapts a generation-id manifest loader to `HealthSource`, validates identity/version and readiness checks, and converts timeout strings to activator durations. Loading both the requested and previous manifest makes rollback health self-contained without adding a generation-to-activator import cycle. Wiring that loader into server commands belongs to their implementation.

### Consequences

Generation builds remain pure and secret-free. Version 1 is additive, so old generations have no declared checks. The new field changes golden generation identities. The adapter rejects invalid durations/checks rather than silently ignoring them.

### Alternatives considered

- Fetch recipes on the server: adds network and catalog state to rollback.
- Put health only in Compose: requires container-local HTTP tooling.
- Import activator types into generation: creates an import cycle.
- Persist numeric nanoseconds: harder to inspect than recipe duration strings.

## 0029. Verify deployment uploads and retain the activation result

- **Status:** Accepted, amended by [0030](#0030-address-rendered-files-by-tool-hash-across-generations) and [0031](#0031-bind-activation-confirmation-and-saved-plans-to-one-request)
- **Date:** 2026-10-20
- **Amends:** [0017](#0017-activate-on-the-server-and-roll-back-unless-the-cli-confirms)

### Context

The client must distinguish a detached activation's result even when it fails before writing state, or systemd unloads a successfully completed transient service. Release builds do not yet embed Linux binary checksums. The current manifest has no health data.

### Decision

Upload regular generation files through a tar stream into a random directory under `store/.incoming`, validate manifest identity and declared file hashes locally, verify every uploaded file against the local bytes using server-side SHA256, then rename the directory to `store/gen-<id>`. Reuse an existing destination only after verifying its files. Clean failed staging directories when the SSH connection permits; a broken connection can leave only an unpublished `.incoming` directory.

Upload a local Linux ELF binary matching the server architecture into a temporary file, verify its SHA256 before executing its `version` command, require the CLI version, then publish `bin/olym-<version>` and its stable symlink. Recheck checksum and version before activation. Explicit development paths are supported. Embedded release checksums and release downloads remain deferred, so this trusts the selected local file rather than a release signature.

Start a uniquely named systemd transient service with `Type=exec` and `RemainAfterExit=yes`. Read its exit result before stopping and resetting the unit. This retains successful results that systemd would otherwise unload. Poll state only to obtain a new confirmation nonce; never reuse a nonce present before launch. Confirm through a new SSH connection with the same host-key policy. If confirmation cannot be sent, continue observing the server's automatic rollback when the original connection remains available.

Server commands use the real Compose runner and health checker. Until the separately developed manifest health field lands, an empty health source performs no readiness checks. Suppress container command output in these commands to prevent it entering activation logs. The SSH configuration may explicitly restrict host-key algorithms while still requiring the normal known-host verification; the lab selects its pinned Ed25519 key type.

### Consequences

- Failed uploads do not publish partial store entries. Interrupted connections may leave unpublished staging directories for later cleanup.
- Pre-activation errors return 1, a completed rollback returns 3 and lock contention returns 4. An unavailable monitoring connection reports an error without claiming a verified rollback.
- Successfully observed transient services are cleaned up. A disconnected client can leave a completed unit requiring later cleanup.
- Manifest health wiring, release checksum embedding, secret fingerprints, container-user ownership and secret-change recreation remain separate work. The existing fixed secrets payload path also requires callers to serialize payload submission with activation; the activator lock alone does not protect competing uploads of secrets.

### Alternatives considered

- Read only `state.json`: misses failures before state publication and can read a previous run's state.
- Default transient service lifetime: loses the success result when systemd unloads the unit.
- Execute an uploaded binary to check its version before hashing it: violates the checksum trust boundary.
- New remote shell scripts or dependencies: existing argument-list commands and standard Go tar support suffice.

## 0030. Address rendered files by tool hash across generations

- **Status:** Accepted
- **Amended by:** [0058](#0058-make-tool-store-files-readable-to-the-container-user)
- **Date:** 2026-10-20
- **Amends:** [0021](#0021-keep-the-first-generation-contract-offline), [0029](#0029-verify-deployment-uploads-and-retain-the-activation-result)

### Context

Generation-relative bind sources change whenever any tool changes. Compose then recreates otherwise unchanged services, violating the per-tool convergence requirement.

### Decision

Local builds hold config files at `store/<tool hash>/files/<container path without leading slash>`. Compose bind sources are the corresponding absolute paths under `/var/lib/olympus`. Compute the tool hash from rendered file paths/bytes and the service before adding generated config bind mounts, avoiding a self-referential hash. Existing named volumes remain part of the service hash. The manifest stays version 1; tool hashes and generation identities change.

Upload each declared tool entry separately, verifying its files before atomic publication or reuse. Generation entries contain only Compose and manifest files. Plan verifies current files at their tool hash paths. GC retains each kept manifest's tool entries as well as Compose references. This supersedes the generation-relative config layout; old offline builds must be rebuilt before deployment.

### Consequences

An unchanged tool has identical bind sources across generations. Uploads reuse verified entries. Corrupted existing entries fail closed rather than being overwritten. Generated mount sources are derived from the hash and are not themselves hashed.

### Alternatives considered

- Rewrite Compose during upload: makes deployment differ from the evaluated build.
- Keep generation-relative mounts: recreates unrelated tools.
- Hash the final absolute bind source: creates a circular hash dependency.

## 0031. Bind activation confirmation and saved plans to one request

- **Status:** Accepted
- **Date:** 2026-10-20

### Context

The CLI now exposes apply, rollback and cleanup commands, and may run concurrently with another operator. A fixed secret payload file and an awaiting nonce alone do not identify which operation owns the pending activation.

### Decision

Saved plans are version-1 JSON containing the desired generation id, current server id, SSH user/address and per-tool HMAC fingerprints. Apply rebuilds and rereads the server, refusing any mismatch before preparation. It rechecks the expected current id under the server activation lock. Confirmation remains mandatory even with `--yes`, which skips only the local y/N question.

Each deployment gets a random request id and its own `secrets-<random>.incoming` file under the server root. Detached activate and rollback record the request id in state, so only that operation's new nonce can be confirmed. The CLI reconnects over verified SSH for confirmation. Both paths retain systemd completion results and preserve exit codes 0, 1, 3, 4 and 5. Server commands use an explicit internal `--server` dispatch. Destroy asks before acting, keeps data by default and scopes deletion to the Olympus project and root.

### Consequences

Concurrent losers cannot overwrite the winning run's payload or confirm it. An interrupted client can leave an unused root-only incoming payload or retained transient unit; destroy with delete-data removes server files. Saved plans detect stale inputs but do not reserve the server lock while awaiting local approval. Applying a stale current fails closed at activation.

### Alternatives considered

- One shared payload: allows a contender to replace another run's secrets.
- Confirm any awaiting nonce: can accidentally approve another operation.
- Hold an SSH-owned lock for activation: disconnect would release the protection.

## 0032. Fingerprint secrets with a server key and restore partial installs

- **Status:** Accepted, amended by [0043](#0043-recreate-only-the-containers-whose-secrets-changed-including-on-revert)
- **Date:** 2026-10-20

### Context

Pure generation hashes exclude secret values. The CLI must detect rotations without storing plain hashes, and an installation error must not leave earlier tools holding the new secrets.

### Decision

Use a 32-byte CSPRNG server key at `key`, mode 0600, and HMAC-SHA256 per named secret and environment target, domain-separated by kind and name. Persist fingerprints alongside each tool's root-only secrets, outside generations. Plan reads the key and fingerprints over verified privileged SSH and computes comparisons locally; only HMACs enter a saved plan. Before the first activation there is no server key, so the saved plan omits secret fingerprints and the first apply reads the then-current values; no unkeyed or publicly keyed hash is written. Reads do not create a key; the activator creates it during secret installation.

The CLI reads only the adjacent .env at its command boundary, without process-environment fallback or interpolation, and sends each tool only its declared recipe secrets and environment mapping. Unquoted, single-quoted literal and Go-compatible double-quoted values are accepted; duplicate needed names and multiline/NUL values fail without echoing their content. The server environment file escapes Compose interpolation, quotes and backslashes. The Docker parser contract was checked against https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/ and https://github.com/compose-spec/compose-go/blob/main/dotenv/parser.go.

Back up each tool before replacement and restore every completed replacement on installation I/O failure as well as activation failure. Fingerprints are included in the backup. A failed restoration reports exit 5 rather than a successful rollback. Pull first, then force-recreate only tools with changed fingerprints, bring up the generation and check health. Ordinary rollback retains the currently installed credentials; automatic rollback restores the values the failed transaction replaced. There is no durable historical secret archive.

### Consequences

No secret values enter evaluated artifacts, saved plans, argv or command diagnostics. The key is never printed or persisted locally. Root retains access to every tool's secrets by design. Current recipe secrets use environment delivery, so Docker reads root-owned 0600 environment files; container-user ownership for future file mounts remains a separate recipe contract. Missing or malformed server key metadata fails closed on an existing deployment.

### Alternatives considered

- Plain secret hashes: permit offline guessing and correlation across servers.
- Include secrets in generation hashes: breaks purity and exposes fingerprints globally.
- Ignore installation I/O failures: leaves a mixture of old and new credentials.
- Archive every historical credential with generations: increases plaintext retention beyond rollback of the active transaction.

## 0033. Record image tag overrides in the image lock

- **Status:** Accepted
- **Date:** 2026-10-20

### Context

A locked tool previously recorded only its digest, silently ignoring later image_tag changes in the stack.

### Decision

Add optional `image_tag` to each version-1 lock tool. Omission means no stack override. Update records the requested override alongside the resolved digest. Check, build, plan and apply reject an override that differs from the lock and say `run olym update`. Existing locks without overrides remain readable; an old lock combined with a nonempty override requires update.

### Consequences

The lock format is additive and strict JSON validation remains intact. Digest references continue to be the only deployed images. A tag change becomes an explicit reviewable lock update rather than an implicit registry lookup.

### Alternatives considered

- Silently use the old digest: ignores user intent.
- Resolve and rewrite during apply: makes a saved plan less reproducible and changes the lock during deployment.
- Bump the lock version: unnecessary for an optional field with a defined default.

## 0035. Build tools without an official image from a recipe-supplied Dockerfile

- **Status:** Accepted
- **Date:** 2026-10-20

### Context

Codex ships no official container image, only an installer, an npm package and release binaries. Olympus still needs one service with a pinned image, and the lock resolves registry digests without Docker on the developer's machine. A recipe cannot name an image that does not exist, and the activator pulls the image it deploys.

### Decision

The recipe `image` stays a registry-resolvable base image (`node:22-bookworm-slim` for Codex), so `update` pins its digest in the lock. A new optional `build` block names a Dockerfile in the recipe folder (`src`) and a path inside a volume (`dst`). The evaluator copies the Dockerfile into the generation like any other managed file, gives the service the content-addressed local tag `olympus/<tool>:sha256-<12 hex>` derived from the Dockerfile bytes and the pinned base reference, and emits Compose `build` with the context and Dockerfile derived from the generated bind mount plus `BASE_IMAGE` set to the pinned reference. A changed Dockerfile or base digest changes the tool hash and the generation identity.

The ingredient is pinned by content, not by a registry digest: the Dockerfile is hashed into the tool hash, and the one moving part left is the installer version inside it (`CODEX_VERSION`, currently `latest` and marked unverified). The activator pulls images and does not run `docker compose build`, so built recipes are build-only until activation adds a build step.

### Consequences

- No new registry, no Docker on the CLI machine, and the base image is pinned by digest (A7).
- The server must have network access and build the image; first activation is slower.
- The Codex npm version is not pinned by an upstream digest; it is a recipe argument and must be reviewed when bumped.
- `docker compose build` is required on the server before `up`; the current activator does not do it, so Codex cannot be deployed yet. This is recorded as a limit, not hidden.

### Alternatives considered

- **Fetch a release tarball during the build:** needs network at build time and upstream checksums that are not documented for every release; the Dockerfile already needs network for npm, so it adds no guarantee.
- **Vendor the binary in this repo:** large binary in git, licence and update burden, and architecture-specific copies.
- **Use an unofficial third-party image:** trusts an unverified publisher for an agent that holds credentials.
- **Require an official image:** Codex has none; the tool would be unsupported.

## 0036. Deliver writable managed config with a Compose init service

- **Status:** Accepted, amended by [0055](#0055-bind-managed-init-policy-to-tool-identity)
- **Date:** 2026-10-20

### Context

Hermes, Codex and OpenCode all rewrite parts of their own config at runtime. A read-only bind of the rendered file makes the tool fail or silently lose changes. The activator owns deployment and was out of scope for this round, so the mechanism must work with Compose alone.

### Decision

A recipe lists managed files the tool writes under `writable`. The evaluator removes those files' read-only bind mounts from the tool service and creates a one-shot `<tool>-init` service with the tool's image, user and named volumes. The init service mounts each rendered file read-only under `/olympus-init/<n>` and runs `/bin/sh -c "mkdir -p '<dir>' && cp -a '<staging>' '<dst>'"`. The tool service depends on it with `condition: service_completed_successfully`. The copy source is taken from the bind mount the evaluator produced, so it follows the content-addressed `store/<tool hash>/files/...` layout without hardcoding it. `supports.skills.mode: copy` uses the same service.

Init paths pass `ShellSafe` before they reach the script; the source is generated by Olympus, and the destination is a confined recipe path.

### Consequences

- Config delivery needs no activator change and works with one Compose project.
- Every apply restores the rendered file, so edits a tool made to it are overwritten. The stack file is the source of truth.
- The image must contain `/bin/sh` and `cp`; this is checked for the Debian and Node bases and still unverified for the OpenCode image.
- One extra short-lived container runs per tool start.
- Skills removed from the stack file stay behind in a copied volume.

### Alternatives considered

- **Write the file in the activator:** correct long-term, but out of scope this round and duplicates the evaluator's knowledge.
- **Mount the file read-write:** writes go into the content-addressed store, which is shared across generations and must stay immutable.
- **Bake config into a built image:** config depends on the stack, so every stack would need its own image.
- **Replace the tool command with a wrapper:** changes the tool's entrypoint, hides its real command, and breaks parity with upstream images.

## 0037. Encode MCP secrets as tool-native environment references

- **Status:** Accepted, amended by 0047
- **Date:** 2026-10-20

### Context

A stack defines each MCP server once, but the three tools spell secrets differently. Hermes expands `${VAR}`; OpenCode expands `{env:VAR}`; Codex has no interpolation and only accepts an environment variable name. A secret value must never be written into a config file (A1), and Compose delivers secrets as environment variables through a generated environment file.

### Decision

`supports.mcps.style` declares the tool's syntax. The evaluator rewrites each stack `${NAME}` to the environment variable of the recipe secret that provides it, then translates the generic server into the tool's shape:

- Hermes: `command`/`args`/`env` with `${VAR}`, or `url`/`headers`.
- OpenCode: `{type: local, command: [...], environment: {VAR: "{env:VAR}"}}`, or `{type: remote, url, headers}` with `{env:VAR}`.
- Codex: `command`/`args`/`env_vars` (names) and literal `env`, or `url` with `bearer_token_env_var` / `env_http_headers`.

Codex shapes that cannot be expressed as a variable name fail closed. The actual values reach the tool only through `/var/lib/olympus/secrets/<tool>/environment`.

### Consequences

- No wrapper scripts and no secret values in generations, plan output or logs.
- A recipe must declare a secret for every environment variable its MCP servers reference; the build names the tool when one is missing.
- Codex only supports the shapes its config documents; other cases are rejected rather than approximated.
- The stack stays tool-neutral (ADR 0012).

### Alternatives considered

- **A wrapper that reads `/run/secrets` and substitutes:** new runtime code, per-tool edge cases, and the tool still sees a secret in its process environment.
- **Template the secret value into the config:** violates A1 and makes the generation depend on a secret.
- **Per-tool syntax in the stack file:** breaks define-once and leaks tool knowledge into every stack.

## 0038. Mount shared skills read-only where supported, and copy them where the tool writes

- **Status:** Accepted
- **Date:** 2026-10-20

### Context

Skills are defined once and shared by every tool that accepts them. Codex and OpenCode only read their skills directories. Hermes treats its primary skills directory as agent-writable, so a read-only bind would break skill creation and editing.

### Decision

`supports.skills.mode` chooses per recipe. `mount` leaves the generated skill files as read-only store binds (Codex at `/root/.agents/skills`, OpenCode at `/root/.config/opencode/skills`). `copy` routes them through the init service from ADR 0036 into the volume (Hermes at `/opt/data/skills`).

### Consequences

- Mounted skills cannot drift or be edited by the tool; copied skills can be edited by the agent but are restored from the stack on apply.
- Copied skills add files to the init script. [ADR 0042](#0042-track-and-prune-only-previously-copied-skill-files) amends deletion behavior with an ownership ledger.
- Each recipe states which mode it needs; a new tool does not require core changes.

### Alternatives considered

- **Always copy:** write-protection is lost for read-only tools and every tool pays for an init container.
- **Always mount:** Hermes may fail when it tries to write its skills directory.
- **Merge skill files into the config:** skills are directories with scripts and assets, not a config key.

## 0039. Configure Hermes channels as environment variables

- **Status:** Accepted
- **Date:** 2026-10-20

### Context

Hermes configures Telegram and Discord through environment variables (`TELEGRAM_BOT_TOKEN`, `TELEGRAM_ALLOWED_USERS`), not through `config.yaml`. The previous recipe format could only describe a config-file key, so channel rendering failed explicitly. Chat channels must require a non-empty allow-list (A10), and the bot token is a secret.

### Decision

`supports.channels.<name>.env` maps the stack channel's `token` and `allow` fields to environment variable names. The evaluator requires a non-empty `allow` list, finds the recipe secret whose target is the token variable, requires the stack to provide it with the same source variable, and joins the allow-list into the allow variable in the service environment. The token itself is delivered only through the generated environment file. The offline-slice error is removed for supported channels; unsupported channels still fail.

### Consequences

- Telegram works without writing a `.env` file into the volume, and the allow-list is visible in Compose as user IDs (not secrets).
- A channel token must be a declared secret, so a channel cannot be enabled without secret delivery.
- Discord can be added by a recipe that names the `DISCORD_*` variables; no schema change.
- Channels that need config keys rather than environment variables need a new form.

### Alternatives considered

- **Write tokens into `/opt/data/.env`:** bypasses the secret-delivery path and puts values in a writable volume.
- **Generic map of arbitrary environment variables in the stack:** hides the token/allow semantics and the allow-list requirement.
- **Keep channels unsupported in this slice:** fails the M4 acceptance bar without a technical reason.

## 0040. Resolve optional catalog refs to locked commits

- **Status:** Accepted
- **Date:** 2026-10-20
- **Amends:** [0026](#0026-wire-github-catalogs-and-preserve-local-development-overrides)

### Context

The repository default branch is main; the current recipes live on development.
A catalog needs an explicit branch without weakening immutable lock resolution.

### Decision

Accept one optional `?ref=<URL-encoded branch, tag or revision>` on a GitHub
catalog source. Resolve it with GitHub's commits endpoint, then fetch only the
returned full commit. Without a ref, continue resolving HEAD. Keep the complete
source URL, full commit and tree hash in the existing version-1 lock. Reject
empty, repeated or unknown query parameters and invalid refs. A changed source
requires update. ADR 0026 credential handling is unchanged: GITHUB_TOKEN only
on GitHub origins, never in locks, registry requests or HTTP diagnostics.

### Consequences

`github:Haze-dev1/Olympus/recipes?ref=development` works with the private catalog.
A branch can move while an existing lock continues to select the old commit.
No local git executable or new dependency is needed.

### Alternatives considered

- Change the repository default branch: a repository policy change is unnecessary.
- Resolve branches during apply: would invalidate reproducibility and saved plans.
- Put refs in a new lock field: redundant with the source URL and resolved commit.

## 0041. Prepare content-addressed built images before starting services

- **Status:** Accepted, amended by 0051
- **Date:** 2026-10-20
- **Amends:** [0035](#0035-build-tools-without-an-official-image-from-a-recipe-supplied-dockerfile), [0036](#0036-deliver-writable-managed-config-with-a-compose-init-service)

### Context

Pulling a Codex local tag fails, including when its init service refers to the
same image. Starting services must wait until their built image exists.

### Decision

The tool and its init service carry the same build declaration. Activation pulls
with `--ignore-buildable`, then builds each missing local image once from its
content-addressed context. Existing images are reused by their content tag.
Only then may up run, with `--no-build --pull never`. Rollback uses the same
preparation path and retains built images. Compose output and errors are reduced
to operation names at the production boundary, including build and recreation.
Apply validates locked registry/base digests, allowing a built tool's local tag.

Codex installs exact npm release 0.116.0 on a digest-pinned base, so builds are
reproducible in their inputs: the same generation always names the same
Dockerfile, base digest and package version. Builds are not byte-identical: a
clean rebuild produced a different image ID despite SOURCE_DATE_EPOCH and
normalized install timestamps, because layer contents still carry build-time
metadata. On one server, the content tag guarantees the same generation reuses
the same image, which is what activation and rollback rely on. Recipes must pin
package installs. No credentials are supplied to image builds.

### Consequences

The server needs network on first build; subsequent activations and rollback
reuse the same local image. Deleting local images requires rebuilding. Arbitrary
third-party Dockerfiles remain trusted executable inputs and must themselves pin
all dependencies. There is no automatic Docker image pruning in GC.
Two servers built from the same generation run the same pinned inputs but may
hold different image IDs; byte-identical builds (for example BuildKit
timestamp rewriting and an npm lockfile with integrity hashes) are a follow-up.

### Alternatives considered

- Ignore all pull failures: hides unavailable registry images.
- Pull every local tag: fails for images that only exist on the server.
- Rebuild on every activation: unnecessary work and risks image churn on rollback.
- Publish to a new registry: adds credentials and infrastructure.


## 0042. Track and prune only previously copied skill files

- **Status:** Accepted
- **Date:** 2026-10-22
- **Amends:** [0038](#0038-mount-shared-skills-read-only-where-supported-and-copy-them-where-the-tool-writes)

### Context

OLY-29: removing a copied skill or one of its files leaves stale content in the
project volume. The same directory can contain skills and files created by the
agent, so clearing it recursively would destroy unrelated data.

### Decision

Copy-mode init services persist `.olympus-managed-files` under the recipe's skills
directory. The generated ledger lists relative file paths copied by Olympus and
participates in the tool hash. Every init validates the previous ledger and path
ancestors, removes its recorded files, copies current files, then atomically replaces the
ledger last through a checked `.next` sibling. The init service exists even for an empty selection. It fails on
traversal, unsafe names or symlinks and uses `set -eu`. Shell dollar signs are
escaped for Compose interpolation. Removal runs only inside the project tool
volume, never on the server host.

### Consequences

Removed skills and obsolete files disappear on the next changed-generation init.
Unrecorded files and directories survive, including files an agent added inside
a managed skill. Rollback to a ledger-aware generation restores its selected
files. Older generations without this protocol cannot maintain the ledger.
Pre-upgrade copies without a ledger are left untouched because ownership cannot
be established safely. An interrupted init can leave partially copied data; the
old ledger remains until copying succeeds and reapplying retries the operation.
Changing a recipe's skills directory or switching away from copy mode requires
separate migration of old copies. Concurrent tool writes are not synchronized;
the existing init protocol assumes the tool is not mutating these paths during
initialization. A malicious concurrent writer could race path checks.

### Alternatives considered

- Clear the skills directory: deletes agent-created content.
- Remove entire previously copied skill directories: deletes unrecorded files
  inside them.
- Infer ownership from the current stack: cannot identify removed skills.
- Add host-side Docker volume inspection: expands privileges and duplicates
  the existing container init path.

## 0043. Recreate only the containers whose secrets changed, including on revert

- **Status:** Accepted, amended by [0057](#0057-preserve-init-order-during-secret-rotation)
- **Date:** 2026-11-05
- **Amends:** [0027](#0027-activate-a-generation-from-the-store-by-manifest-id), [0032](#0032-fingerprint-secrets-with-a-server-key-and-restore-partial-installs)

### Context

OLY-30. A secret rotation must restart the container whose values changed and leave every other container running, and a failed first activation must leave a server the operator can retry. Three gaps remained in the implemented path. `Recreate` was an optional method asserted from the activator's `Runner`, so a runner that did not implement it silently skipped rotation instead of failing. The automatic revert called the plain `start`, which never recreated anything, so containers of the previous generation kept the values the failed activation had replaced. And when restoring the previous secret files failed, the revert returned early without taking the project down, leaving the failed generation running with the new values while `state.json` claimed a failed rollback.

### Decision

`Recreate(ctx, composeFile, tools)` becomes part of the `Runner` interface, so every runner must implement selective recreation and a rotation can never be skipped by omission. `Compose.Recreate` runs `up -d --no-build --pull never --no-deps --force-recreate <tools>`, matching `Up`: activation has already pulled and built the images, and rule A7 forbids pulling a moving tag on a deployment whose images are pinned by digest.

The automatic revert recreates the tools whose secret files it restored, filtered to tools the previous generation's manifest declares, before running `Up` for that generation. A tool the previous generation does not declare is not a service in its Compose file and is skipped.

When restoring the previous secret files fails, the activator runs `docker compose down` for the project anyway, records `rollback_failed`, and returns `RollbackFailedError` (exit 5). It does not claim a rollback it could not perform. `rolled-back` (exit 3) therefore still means the server came back and passed its health checks.

### Consequences

A rotation restarts exactly the tools whose fingerprints changed, on both the forward path and a revert. A server whose first activation failed ends with the project down, no `current`, and no leftover secret files or backups, so re-running apply behaves like any first apply. A runner that cannot recreate tools is a compile error rather than a silent no-op.

Taking the project down on a restoration failure is deliberately conservative: data volumes are untouched, but a server that was serving the previous generation becomes unavailable until the operator fixes the secret directory and re-applies. The alternative, leaving the failed generation running with new credentials while reporting a failed rollback, was rejected because it hides which values the containers actually hold.

### Alternatives considered

- **Keep `Recreate` optional:** compatible with the old interface, but a runner that forgot it would silently keep stale credentials, which is the bug this ADR closes.
- **Re-run secret installation during a revert instead of restoring the backup:** reads the payload again, which is deleted by design, and could lose values the CLI no longer has.
- **Recreate every tool of the previous generation on revert:** restarts healthy containers whose values did not change, and makes the automatic path noisier than the forward one.
- **Leave the failed generation running when restoration fails:** keeps a server up on values the operator cannot see and contradicts `rollback_failed`.

## 0044. Preflight the server before plan and apply

- **Status:** Accepted
- **Date:** 2026-11-05
- **Amends:** [0008](#0008-pin-exact-versions-in-stacklock)

### Context

OLY-31: `plan` and `apply` verified SSH and root/passwordless sudo, then read
metadata. Everything else surfaced late or not at all. An image with no build for
the server's architecture failed during the pull, after uploads; a port another
service already held failed inside Compose; low memory and disk failed mid-pull
with a Docker error. The edge-case table requires the first two to fail in
`plan`, naming the tool, image or port, and low memory to warn with confirmation.
`resources.min_ram` was parsed into a struct and never used.

The architecture check needs image platform data. `stack.lock` stores only the
index digest, and ADR 0024 chose not to store platform information or fetch a
platform manifest.

### Decision

The client runs a read-only preflight over SSH before any mutation, from
`plan` and `apply` alike, after SSH and privilege checks and before reading the
current generation:

1. Read `/etc/os-release` and refuse an unsupported OS before anything else.
2. Read `uname -m`; only `x86_64`/`amd64` and `aarch64`/`arm64` are supported.
3. Compare each tool's locked image platforms with `linux/<server arch>`. A
   missing match is a failure naming the tool, image and architecture; a lock
   with no platform record warns and points at `olym update`.
4. Read `MemTotal` from `/proc/meminfo`; warn per tool when the recipe's
   `resources.min_ram` is larger. `apply` continues only after its normal
   confirmation prompt, which shows the warning; `--yes` is that confirmation.
5. Read free space with `df -kP /var/lib`; warn below 5 GiB and fail below 1 GiB.
6. Read listeners with `ss -ltnp` and compare each recipe port with them. Host
   ports published by containers carrying the
   `com.docker.compose.project=olympus` label are ignored, so the current
   generation never conflicts with itself; without a Docker daemon there can be
   no olympus containers to ignore. A conflict fails naming the tool, port and
   process.

Failures exit 1. Every command is an argument list (A2), and remote text parsed
from `ss` is stripped of control characters before it reaches a message (A1).

To make step 3 possible offline, `update` and a lock-creating `check` record the
index's `os/architecture` pairs in a new optional `platforms` array on each lock
tool. The field is canonical (sorted, de-duplicated) and validated as
`os/architecture`. Digest-pinned references originally recorded nothing and
warned; [0061](#0061-resolve-platforms-for-digest-pinned-images-on-update) now
has `update` fetch and verify their index so new locks record platforms.

### Consequences

- Wrong architecture, an occupied port and an unusable disk fail before any
  upload or file write, with the tool named.
- `plan` needs no registry access for the architecture check; a lock remains
  sufficient to explain what will run.
- The lock grows by a few bytes per tool and old locks keep working with a
  warning. Older Olympus binaries reject a lock carrying the new field, which is
  acceptable before a release.
- Every `plan`/`apply` costs five extra read-only SSH commands (`cat`, `uname`,
  `cat`, `df`, `ss`) plus one `docker ps` when ports are declared.
- Missing `ss` or Docker degrades the port check to a warning rather than
  blocking every deployment on a minimal system. The OS, architecture and disk
  checks stay hard failures, and memory stays a warning.
- `min_ram` is compared per tool, not summed across tools, matching the recipe
  field's meaning. The check reads total memory, not currently available memory.
- Public ports are checked, but public-port builds are still rejected by the
  evaluator until that slice lands. A private port conflicts only with loopback
  or wildcard listeners on the same number; a public port conflicts with any
  listener. This avoids failing because another service holds that number on an
  unrelated address, but a loopback bind can still be blocked by a wildcard
  listener, which is what Docker publishes by default.
- The preflight does not verify that an image can be pulled, only that its index
  claims the platform. Pull, digest and registry failures remain activation
  failures.
- A hand-edited lock can claim platforms the index does not have; the platform
  claim is trusted because the digest is the real check at pull time.

### Alternatives considered

- **Query the registry from the client at apply time:** needs network and token
  handling in the apply path, fails when the registry is unreachable although a
  cached image would run, and repeats work `update` already did.
- **Run `docker manifest inspect` on the server:** Docker may not be installed
  yet on a first apply, and it adds a registry dependency to the server.
- **Refuse any index missing amd64 or arm64 at `update`:** hides the per-server
  reason, blocks a valid amd64-only deployment, and still cannot explain an
  older lock.
- **Record ports in the manifest to detect our own:** changes generation hashes
  for data the server already exposes through Docker labels.
- **Hard-fail on low memory:** the edge-case table asks for a warning and
  confirmation; servers are also shared, so the user decides.
- **Inspect `/proc/net/tcp` instead of `ss`:** gives no process name, and the
  edge case requires naming the process.

## 0045. Render recipe runtime limits as fixed Compose keys

- **Status:** Accepted
- **Date:** 2026-11-06

### Context

OLY-55. Some tools need limits Compose can already express: a larger `/dev/shm` than Docker's 64 MiB default (browser automation and in-process models), a longer grace period before SIGKILL, blocking setuid escalation, or a seccomp profile narrower than Docker's default. Recipes had no way to declare any of them, so a tool with those requirements could not be described without hand-editing Compose, which no command does. A generic passthrough of arbitrary Compose keys would make the recipe format unlimited and untestable, and could override the keys the evaluator already owns (image, ports, volumes, environment).

### Decision

Add one optional `runtime` block to the recipe:

| Key | Validation | Compose output |
| --- | --- | --- |
| `shm_size` | `recipe.ParseSize`, greater than zero | `shm_size` |
| `stop_grace_period` | `time.ParseDuration`, greater than zero | `stop_grace_period` |
| `no_new_privileges` | boolean, default `false` | `security_opt: ["no-new-privileges:true"]` |
| `seccomp` | relative regular file inside the recipe folder; no scheme, absolute path or `..` | `security_opt: ["seccomp=/var/lib/olympus/store/<tool hash>/files/<path>"]` |

Only these four keys exist; there is no passthrough. `no_new_privileges` stays opt-in instead of becoming the default for every tool. The seccomp profile is read with `recipe.ReadFile`, becomes a generated tool file at `<first volume>/.olympus/seccomp.json`, and follows the existing rule that every generated file is a read-only store bind. Its bytes are part of the tool hash and its manifest file hash, so a changed profile changes the generation and `plan` prints the path as a config change. Its host copy is `store/<tool hash>/files/…` under `/var/lib/olympus` (A11), and the bind's source gives Compose the host path the Docker daemon needs, with no second path layout.

### Consequences

- A recipe needs one volume for `seccomp`; the destination is fixed and cannot collide with a template, managed file or writable path.
- The profile also appears read-only inside the container at that path. It is policy, not secret, and the alternative (a host-only path outside the tool entry) would need a new upload and verification path in `deploy`.
- Olympus does not validate the profile's JSON or syscall list; Docker rejects a malformed profile when the container starts. The generation records exactly the file the recipe shipped.
- `no_new_privileges` remains off by default because Olympus cannot verify that every shipped image starts without setuid or file capabilities, and enabling it globally would change every tool's service and require a lab run per tool. New recipes should set it to `true` when their image does not need setuid; whether to flip the default is reconsidered after the lab verifies each image.
- Fixed names mean a future Compose key needs a new field and ADR, not a recipe free-for-all.

### Alternatives considered

- **Generic Compose passthrough:** unbounded format, untestable, can override evaluator-owned keys, and bypasses size and duration validation.
- **Wrap the tool in a shell entrypoint that applies limits:** cannot set cgroup or seccomp settings from inside a container.
- **Put the seccomp profile in the image:** a custom image is not available for every tool, and the profile would no longer be visible to `plan`.
- **Store the profile outside the tool's store entry:** would need a new content-addressed upload path, verification and garbage-collection rules in `deploy`.
- **Make `no_new_privileges` the default:** a silent behaviour change for three unverified images and every future recipe, with no evidence the images still start.

## 0046. Vendor OpenBot's seccomp profile and pin an exact release

- **Status:** Accepted
- **Date:** 2026-11-06

### Context

OLY-56 adds the OpenBot recipe. Upstream publishes a container image and three files that must agree: `docker/compose.yaml`, `docker/seccomp.json` and the `docs/docker.md` example. The seccomp profile is not optional: it is Docker's default profile plus one rule that lets `clone` and `unshare` create user, PID and network namespaces, which the Electron sandbox needs. Without it the container stops. Upstream warns that the files can change between releases and asks an operator to diff them before an upgrade.

OpenBot also refuses to open a database that a newer release migrated, so an image-tag rollback of a live volume does not start. A moving tag would therefore turn an ordinary `apply` into a one-way upgrade.

### Decision

We will vendor the profile at `recipes/openbot/seccomp.json`, copied verbatim from `docker/seccomp.json` at release `v0.62.0`, and record its SHA-256 and source in the recipe README. The recipe names the exact image `ghcr.io/nightly-labs/openbot:0.62.0`, never `latest`; the lock file pins the digest (A7). The profile reaches the daemon through the OLY-55 `runtime.seccomp` path: a hashed tool file under the `/data` volume's `.olympus` folder, uploaded under `/var/lib/olympus` and bind-mounted read-only.

The recipe declares no `supports` block. The pinned docs define OpenBot's own local skills library and channel chats inside the app, but no file or folder where Olympus could install shared MCP servers or skills and no channel environment variables.

### Consequences

- The profile is part of the recipe set and therefore part of the recipes hash; a changed profile changes the generation and shows up in `plan`.
- Upgrading OpenBot is a manual recipe update: copy the new `docker/seccomp.json`, update the image tag, the README dates and the SHA-256, and diff `docker/compose.yaml`. There is no automation, matching upstream's own upgrade guidance.
- The vendored file is a derivative of Docker's Apache-2.0 default profile; upstream's notice and the PolyForm Noncommercial 1.0.0 licence of OpenBot itself are recorded in the recipe README, and the README states that commercial use needs a vendor licence.
- The recipe is not lab-verified, because the QEMU lab is unavailable here; the golden test covers rendering only.

### Alternatives considered

- **Fetch the profile from GitHub at `plan` or `apply`:** adds a network dependency and a mutable remote input to an otherwise offline generation, is invisible in `plan`, and enlarges the supply-chain surface (A1, A12).
- **Use `latest` or a floating `<minor>` tag:** OpenBot publishes no floating minor tag, evades review of runtime option changes, and makes an unintended one-way database migration likely.
- **Use Docker's default profile instead of upstream's:** the container stops, because the Electron sandbox cannot create user namespaces.
- **Set `seccomp=unconfined`, `--privileged` or `--no-sandbox`:** upstream explicitly rules these out; each one removes either the sandbox or the syscall filter.
- **Declare `supports` for OpenBot's own skills folder:** the pinned docs document no stable on-disk MCP config or shared-skills folder that Olympus could write, so a guess would break on upgrade.

## 0047. Carry an explicit remote transport for MCP servers

- **Status:** Accepted, amends 0037, amended by 0050
- **Date:** 2026-11-06

### Context

ADR 0037 introduced tool-native MCP styles (`hermes`, `codex`, `opencode`), where remote servers were rendered as `url` + `headers`. However, tool remote MCP formats diverge:
- Claude Code skips any remote server entry that has `url` but lacks `"type": "http"|"sse"|"ws"`.
- Gemini CLI interprets `url` as an SSE endpoint and requires `httpUrl` for streaming HTTP.
- Hermes Agent supports streaming HTTP via `url`.

Stacks previously had no way to declare whether a remote server uses streaming HTTP or SSE.

### Decision

We will:
1. Add an optional `transport: http | sse` field to remote MCP definitions in the stack file (`docs/specs/stack-file.md`), defaulting to `http`. Reject unknown values and reject `transport` on stdio (`command`) servers during schema and parser validation.
2. Add tool-specific MCP styles `claude-code` and `gemini-cli` to `translateMCP` in `internal/eval`:
   - `claude-code`: writes `"type": "http"` (or `"sse"`) alongside `url` and `headers`.
   - `gemini-cli`: writes `httpUrl` + `headers` for `http` transport (omitting `url`), and `url` + `headers` for `sse`.
   - `hermes`, `codex`, and `opencode` remain byte-identical: `hermes` emits `url` + `headers` unchanged, ignoring `transport`.
3. Switch `recipes/claude-code` to `style: claude-code` and `recipes/gemini-cli` to `style: gemini-cli`.

### Consequences

- Stacks can cleanly configure remote MCP servers across both Claude Code and Gemini CLI without custom wrapper scripts.
- Existing hermes, codex, and opencode golden tests remain byte-identical.
- Stacks default to `http` transport without requiring explicit configuration on every server.
- WebSocket remotes (`ws`) remain unsupported in stacks until a recipe or use case requires them (ponytail / YAGNI).

### Alternatives considered

- **Heuristically infer transport from URL path:** Fragile; endpoints do not reliably contain `/sse` or `/http`.
- **Modify `hermes` style to emit `type` or `httpUrl`:** Changes Hermes Agent format and breaks byte-identity for existing configurations.
- **Support `ws` transport now:** No existing tool recipe or test stack requires WebSocket MCP transport; deferred until needed.

## 0048. Cross-compile release binaries and verify activator checksum against release build

- **Status:** Accepted, amends 0029, amended by 0049
- **Date:** 2026-11-06

### Context

ADR 0029 established deployment verification of the activator binary on the server, but deferred release-checksum embedding: in the M1 offline slice, `UploadActivator` and `VerifyActivator` computed the SHA-256 of whatever local binary was selected and verified the server matched that binary, without asserting trust against an official release build.

Rule A12 requires: "Run the activator on the server only after checking its checksum matches the CLI's release build, and never a different version from the CLI." TRD section 13 specifies cross-compiling the CLI and Linux activator for darwin/linux on amd64/arm64 and publishing a `SHA256SUMS` file.

### Decision

We will:
1. Cross-compile Olympus CLI (`darwin/amd64`, `darwin/arm64`, `linux/amd64`, `linux/arm64`) and Linux activator (`linux/amd64`, `linux/arm64`) binaries using standard Go toolchain (`CGO_ENABLED=0`) in a tag-triggered GitHub Actions workflow (`.github/workflows/release.yml`) and `scripts/build-release.sh`.
2. Sequence release builds so Linux activator binaries are compiled first, their SHA-256 digests computed, and then embedded into the CLI binaries via linker flags (`-ldflags "-X ..."`).
3. In `internal/deploy`, check the activator's SHA-256 against the embedded release checksum (`ExpectedReleaseChecksum(arch)`) before uploading to or activating on the remote server. Mismatches fail closed with `deploy: activator checksum does not match release build`.
4. Reject server commands in release builds missing either embedded checksum; development builds retain a visible warning. A development build without a release checksum requires the explicit `-unsafe-dev-activator` opt-in (amended by 0049). Select the matching Linux activator alongside the CLI for uploads, including on macOS.
5. Bundle both Linux activator architectures alongside each CLI in its archive. Package tarball archives (`olym_<version>_<os>_<arch>.tar.gz` and `olym-activator_<version>_linux_<arch>.tar.gz`), emit a `SHA256SUMS` manifest, and publish releases using `gh release create`.
6. Attest each release archive and `SHA256SUMS` using the official GitHub build provenance action pinned to a full commit; users verify artifacts with `gh attestation verify`.

### Consequences

- Rule A12 is enforced cryptographically: release CLI builds will only execute verified release activators on target servers.
- The build pipeline requires zero third-party GitHub Actions or release dependencies, relying exclusively on official `actions/*` and standard Go tooling.
- Developers can continue testing custom Linux activator builds in local dev environments using `--activator` plus the explicit `--unsafe-dev-activator` opt-in (ADR 0049).
- Activator and CLI binaries are decoupled in build order to avoid circular hash embedding.
- GitHub provenance binds artifact digests to the workflow identity; verification depends on GitHub attestation services and does not independently prove that build inputs are safe.

### Alternatives considered

- **GoReleaser or third-party release Action:** Adds external dependencies and non-official actions, which violates the repo guideline to prefer native tools and requires approval.
- **Download and verify activator at runtime over HTTPS:** Introduces runtime network dependencies and external failure modes during deployment. Embedding release digests directly at build time is offline-first, deterministic, and self-contained.
- **Checksums only:** An attacker able to replace both an archive and its checksum could make a substituted artifact pass verification.
- **Single binary without separate activator artifact:** Activator on Linux is the `olym` binary running server commands; building activator artifacts first allows deterministic checksum calculation prior to CLI linking.

## 0049. Require an explicit opt-in for unsigned development activators

- **Status:** Accepted, amends 0048
- **Date:** 2026-11-08

### Context

ADR 0048 embedded release checksums into release CLI builds and failed closed when they were missing. Development builds (`0.1.0-dev`) deliberately skipped the check so contributors could test local activator binaries, and `UploadActivator`/`VerifyActivator` accepted any well-formed Linux ELF whose self-reported version matched. The 2026-11-06 security review recorded this as finding F3 (Medium): a development client and a substituted local activator could execute as root on the server without any release-build digest, and only a warning told the operator.

### Decision

We will:
1. Keep the development-build fallback but make it explicit. When `eval.Version == eval.DevelopmentVersion` and no release checksum is available for the server architecture, `UploadActivator` and `VerifyActivator` refuse unless `deploy.Client.UnsafeDevActivator` is set.
2. Expose that field as the `-unsafe-dev-activator` CLI flag, registered for all commands and passed to the deploy client in `manageGeneration` and `serverCommand`.
3. Keep release builds unchanged: a missing embedded checksum still fails closed, and a checksum mismatch still rejects the activator. The flag has no effect on a release build.
4. Keep development builds that do embed release checksums on the normal verification path, with no opt-in required.
5. Pass the flag in the tagged lab tests (`internal/cli/lab_test.go`, `internal/cli/real_lab_test.go`, `internal/deploy/lab_test.go`) and document it in `README.md`, `docs/usage/commands.md`, `docs/install.md` and `lab/README.md`.

### Consequences

- A development client can no longer upload or run an unsigned activator by accident; the operator must name the flag and the error message points at it.
- The development path is still possible for the lab and for contributors who build their own activator, at the cost of one extra flag on every lab and manual server command.
- The flag is deliberately named unsafe and is documented in `docs/usage/commands.md`, so it cannot be mistaken for normal operation. The static `olym` usage line and per-command help do not list individual flags, so that document remains the flag reference.
- The trust boundary is unchanged for release builds; a compromised root server can still replace the verified binary after the check.

### Alternatives considered

- **Remove the development path entirely:** Blocks the lab and local contributor testing against real servers; the lab would need a separate release-signed activator for every change.
- **Trust any activator whose version string matches:** That is the behaviour F3 reports; a version string is attacker-controlled.
- **Prompt interactively instead of a flag:** Server commands already run unattended in tests and CI; an interactive prompt would need a second bypass for automation and break the non-interactive `--yes` contract.
- **Require a trusted expected digest supplied by the user for development:** Useful for advanced users but does not remove the need for a short local override; left as a future option rather than adding a second input format now.

## 0050. Honour or reject SSE for Hermes, Codex and OpenCode

- **Status:** Accepted, amends 0047
- **Date:** 2026-11-19

### Context

ADR 0047 rendered `transport` only for the `claude-code` and `gemini-cli` styles and left `hermes`, `codex` and `opencode` ignoring it, on the assumption that those tools accept a single remote form. A stack that set `transport: sse` on a server shared with Codex therefore rendered a Streamable HTTP entry that fails at runtime, and `check` said nothing (OLY-58). Checking the pinned upstream source showed the assumption was wrong for two of the three tools:

- Codex `rust-v0.116.0`, `codex-rs/core/src/config/types.rs`: `McpServerTransportConfig` has only `Stdio` and `StreamableHttp`. There is no SSE client.
- Hermes Agent `v0.22.7`, `tools/mcp_tool_transport.py`: a server entry with `transport: sse` selects the SSE client; otherwise it uses Streamable HTTP and may fall back to SSE.
- OpenCode `v1.0.196`, `packages/opencode/src/mcp/index.ts`: every `type: remote` entry tries `StreamableHTTPClientTransport` and then `SSEClientTransport`, with no config key choosing between them.

### Decision

We will:
1. `hermes`: write `transport: sse` next to `url` and `headers` when the stack sets `sse`. Write nothing for `http` or an absent field, so existing output stays byte-identical.
2. `codex`: fail evaluation for a remote server with `transport: sse`. The error names the tool and the server (`<tool>: MCP <server>: transport sse is not supported by Codex …`).
3. `opencode`: render unchanged, because OpenCode's own fallback reaches an SSE server.

### Consequences

- No style drops `transport` silently: each one renders it, reaches SSE through its own fallback, or refuses at `check`/`build`.
- A stack that shares an SSE-only server with Codex must drop that server from Codex or use a Streamable HTTP endpoint.
- `testdata/golden-real` is unchanged, since it sets no `transport`.
- Upstream changes to these transports need a recheck when a recipe's pinned version moves.

### Alternatives considered

- **Warn instead of failing for Codex:** The entry cannot work, so a warning would still deploy a broken connection. Failing closed matches how Codex secret rendering already treats what it cannot express.
- **Write `transport` for OpenCode too:** OpenCode has no such key; an unknown key would be at best ignored and at worst rejected by its config schema.
- **Always write `transport` for Hermes:** Changes every existing Hermes config for no behaviour change.

## 0051. Pin built-image inputs with committed lockfiles and a fetch stage

- **Status:** Accepted, amends 0041, amended by 0056
- **Date:** 2026-11-19

### Context

Security review finding F2 (OLY-62, rule A7): the recipes that build on the server pinned the base image by digest and the top-level package version, but `npm install -g pkg@X` resolved transitive npm dependencies at build time, and Goose's build installed unpinned apt packages into the shipped image. A later rebuild of the same generation could therefore produce different bytes under the same content-addressed tag. The build context was only the Dockerfile, so a recipe had no way to ship a lockfile.

### Decision

We will:
1. Add an optional `build.files` list to the recipe format: recipe-folder files copied as generation files next to `build.dst`, under their base names, so they sit in the Compose build context. Names must be confined relative paths and must not repeat each other or the Dockerfile's name.
2. Feed each build file's name and bytes into the built image tag together with the Dockerfile and base reference, so a changed lockfile changes the tag and is not served by an image reused under ADR 0041. A recipe without `build.files` keeps its previous tag.
3. Give `codex`, `claude-code` and `gemini-cli` a committed `package.json` (exact top-level version) and `package-lock.json` (every package with an integrity hash, including all platform optional packages), and install with `npm ci --omit=dev`, which refuses a lockfile that does not match.
4. Make Goose multi-stage: apt and curl run in a `fetch` stage that verifies the release checksum, and only the verified binary is copied into a fresh base stage.

### Consequences

- Every byte that reaches an npm-built image is named by the lock, the committed lockfile or the Dockerfile; npm verifies integrity hashes on install.
- Moving a pin means editing `package.json` and running `npm install --package-lock-only --ignore-scripts`, then reviewing the lockfile diff.
- Native install scripts (Claude Code's postinstall, Gemini CLI's optional `node-pty` and `keytar`) originally ran at build time with pinned inputs but unverified outputs. [0056](#0056-keep-npm-lifecycle-scripts-out-of-built-images) supersedes that behaviour: lifecycle scripts now stay off.
- The base image still carries whatever packages its digest contains; that remains the lock's job.
- Built-image tags and generation hashes for these four recipes changed once.

### Alternatives considered

- **Record the first built image's digest and refuse a different rebuild:** Docker builds are not byte-reproducible across BuildKit versions and hosts even with fixed inputs, so this would reject legitimate rebuilds; it also detects drift instead of preventing it.
- **Inline the lockfile into the Dockerfile with a heredoc:** No format change, but a several-hundred-line Dockerfile is hard to review and to regenerate.
- **Publish prebuilt images:** Out of scope for OLY-62.
- **Pin apt package versions for Goose:** Debian removes superseded versions from the mirror, so pins break; a fetch stage avoids shipping them at all.

## 0052. Record post-install completion by stack tool name

- **Status:** Accepted, amends [0027](#0027-activate-a-generation-from-the-store-by-manifest-id)
- **Date:** 2026-11-22

### Context

Recipes could declare a one-time container command, but the evaluator dropped it before deployment. Container and generation replacements are routine, so their lifetimes are too short for tracking one-time setup.

### Decision

Carry optional `post_install` arguments in each version 1 manifest tool. On forward activation under the server lock, run pending hooks after readiness checks and before requesting confirmation. Use Compose exec scoped to the named service and discard process output. A successful hook atomically publishes an empty `post-install/<tool>` marker under the server root. An unsuccessful hook fails activation and follows the existing revert path. Both explicit rollback and automatic revert skip hooks.

### Consequences

The marker survives rollback, generation garbage collection, and removal and re-addition under the same name. Full data destruction clears it along with the retained volumes. Old manifests omit the field and behave as before. The first successful hook for a name wins, including if confirmation or another tool later fails. Setup changes in persistent volumes may survive rollback. An interrupted command can leave partial effects, and a crash before recording completion can cause a retry. Recipe authors should make the command idempotent.

### Alternatives considered

- Key completion by generation or hook contents. A routine configuration edit or recipe upgrade could repeat one-time setup on retained data.
- Record completion only when activation is confirmed. A rejected generation could leave durable setup effects that the next apply would repeat.
- Put completion inside each container. Recreating a container would lose it unless every recipe allocated a persistent path for the activator.

## 0053. Select the test lab guest OS and architecture

- **Status:** Accepted
- **Date:** 2026-11-22
- **Amends:** [0025](#0025-test-against-a-local-qemu-vm-from-the-ubuntu-cloud-image)

### Context

OLY-32 needs to exercise the supported server distributions and arm64 before release. The lab previously booted only Ubuntu 24.04 amd64.

### Decision

Select Ubuntu 24.04, Ubuntu 22.04 or Debian 12 and amd64 or arm64 through environment variables. Keep Ubuntu 24.04 amd64 as the default and preserve its existing state directory. Store each additional guest's image and VM state in its own directory under `.lab/`. Verify new official cloud images against the publisher's SHA-256 (Ubuntu) or SHA-512 (Debian) manifest before caching them. Boot arm64 with QEMU TCG and local UEFI firmware.

### Consequences

- Each guest retains its own overlay, SSH identity and known hosts across restarts. The same loopback port pair can be reused after shutdown.
- Arm64 needs a separate QEMU binary and firmware. Emulation takes longer and the deployment test cross-compiles the activator for that guest.
- The real VPS release checks remain required.

### Alternatives considered

- **Reuse one overlay and SSH state for all guests:** switching images could reopen a different guest's disk or collide with a saved host key.
- **Use a VPS for each lab configuration:** suitable for release validation, with additional provisioning and cost for local iteration.

## 0054. Bound and verify semantic plan reads

- **Status:** Accepted
- **Date:** 2026-11-22

### Context

Semantic key diffs consume config bodies over SSH and display keys from those bodies in an operator's terminal. The store paths and manifest hashes already identify the files that can contribute to the diff.

### Decision

Read at most 32 supported YAML, TOML or JSON files and 16 MiB of current config per plan, with a 4 MiB per-file limit. Verify the installed activator checksum and version before invoking its read-only `read-config --server` command. On Linux it resolves store paths with `openat2` beneath the filesystem root and disallows symlinks, reads only regular files, and verifies the manifest digest before returning the bytes. Escape controls in key paths and cap display at 256 bytes per path and 4 KiB per file. Always report the changed file path when a read or display check fails.

### Consequences

Plan and apply still report file changes when the installed activator is missing, cannot be verified, or cannot use the required Linux facilities. Plan uses the installed binary and performs no upload. Only use semantic key diffs for formats whose keys are safe metadata.

### Alternatives considered

- **Check a path then read it by name:** path components can change between the check and the read.
- **Use an inline interpreter for the read:** adds a host runtime dependency and a separate privileged execution path.

## 0055. Bind managed init policy to tool identity

- **Status:** Accepted, amends [0036](#0036-deliver-writable-managed-config-with-a-compose-init-service)
- **Amended by:** [0058](#0058-make-tool-store-files-readable-to-the-container-user)
- **Date:** 2026-11-22

### Context

Tools with the same rendered files and main service formerly shared a store identity even when the managed-copy command changed. Apply could skip the update or find different Compose bytes at an existing generation address.

### Decision

Include the ordered managed-copy destinations and failure policy in tool identity when the tool has an init service. Each failed copy sequence exits init immediately.

### Consequences

The first apply with the new policy replaces affected tools. Prior generations keep their original Compose files for rollback.

### Alternatives considered

- **Change the shell command alone:** existing stacks would not reliably receive the corrected init service.

## 0056. Keep npm lifecycle scripts out of built images

- **Status:** Accepted, amends [0051](#0051-pin-built-image-inputs-with-committed-lockfiles-and-a-fetch-stage)
- **Date:** 2026-11-22

### Context

Security review R5 (2026-11-22) noted that ADR 0051 pinned npm tarballs by integrity hash but left their install scripts enabled in the `claude-code`, `codex` and `gemini-cli` builds. A pinned package can still run arbitrary code at build time, and a script that fetches mutable artifacts would make two builds from the same lock differ. Auditing the lockfiles at their pinned versions found: `codex` has no lifecycle scripts; `gemini-cli` has two optional helpers (a keytar prebuild copy and node-pty's local cleanup) that the CLI does not need; `claude-code` has one postinstall that links the platform binary shipped inside an integrity-pinned optional-dependency tarball over a 500-byte error stub. None of the audited scripts downloads anything.

### Decision

All npm-built recipe Dockerfiles install with `npm ci --omit=dev --ignore-scripts`. `codex` and `gemini-cli` need no further steps. `claude-code` invokes its one audited `install.cjs` explicitly by path after the install; it reads only the pinned optional package already in `node_modules` and writes `bin/claude.exe`, with no network access. A future lockfile revision that adds an install script will not run it without a recipe change and review.

### Consequences

- No package lifecycle script runs implicitly during a build; only the explicitly named, audited Claude Code script executes.
- The Claude Code Dockerfile names one upstream script path, so a release that renames it must be reviewed together with the pin move.
- The Gemini CLI image no longer copies keytar's bundled prebuild or compiles node-pty; both are optional and the helpers are not needed for CLI startup.
- The built-image tags and generation hashes for the three recipes changed once; goldens were regenerated.

### Alternatives considered

- **Leave scripts enabled and document them:** keeps the unpinned execution path in the build and relies on future lockfile reviews to catch new scripts.
- **Add a checksum-verified fetch stage for each native binary:** duplicates npm's integrity-pinned tarballs and adds architecture-specific URLs and hashes for binaries already shipped inside the lock.
- **Replace the Claude Code bin stub in the recipe:** reimplements upstream platform detection and link logic instead of running the audited script.

## 0057. Preserve init order during secret rotation

- **Status:** Accepted, amends [0043](#0043-recreate-only-the-containers-whose-secrets-changed-including-on-revert)
- **Date:** 2026-11-22

### Context

OLY-67. Secret rotation force-recreated selected tools with dependency startup disabled. The later project-wide start could copy writable config after a tool had already read it. Automatic revert used the same sequence. A teardown after a secret restoration failure could also leave containers declared only in the previous generation running.

### Decision

Let Compose follow each selected tool's declared dependencies during forced recreation. The existing completion condition makes Compose wait for its init service before starting the tool. Include orphans whenever the activator takes the Compose project down and preserve its volumes on ordinary teardown.

### Consequences

Forward activation and automatic revert start the selected tools with their generation's writable config. Selective recreation includes their managed init services. A failed restoration shuts down all containers in the Olympus project, including removed tools.

### Alternatives considered

- **Start init services separately:** would duplicate the dependency graph and completion handling already declared in Compose.
- **Take down the project before recreating tools:** would interrupt unrelated tools during ordinary secret rotation.

## 0058. Make tool store files readable to the container user

- **Status:** Accepted, amends [0030](#0030-address-rendered-files-by-tool-hash-across-generations) and [0055](#0055-bind-managed-init-policy-to-tool-identity)
- **Date:** 2026-11-22

### Context

Rendered config and skills were extracted as root-owned 0600 files. A non-root container could not read the resulting bind mounts. The init services that copy managed files also lacked their main service's security options.

### Decision

Stage non-secret tool files as 0644 and their entry directories as 0755 before publishing them. The Olympus root and store directory remain root-owned 0700. Generation metadata and secret files remain 0600, and secret values stay outside the store. Tool identity includes the store policy so the first apply can publish new entries without mutating old ones. Init inherits its tool's security options and copies file contents without preserving store ownership.

### Consequences

The first apply with this policy changes the identity and bind sources of tools with stored files. Rollback to an older generation preserves its original modes and init configuration, including the old non-root readability limitation. A rebuilt stack gets the new behavior. Newly copied files are owned by the effective init user, which matches the tool's user.

### Alternatives considered

- **Chown to the recipe user:** this requires resolving the image's default or named user on the server, and ties the store permissions to an image UID even when a tool can mount the same non-secret data read-only.
- **Update permissions on reuse:** this mutates published entries and can change the behavior of pre-existing generations.

## 0059. Let recipes reject MCP transports they cannot use

- **Status:** Accepted, amends [0047](#0047-carry-an-explicit-remote-transport-for-mcp-servers) and [0050](#0050-honour-or-reject-sse-for-hermes-codex-and-opencode)
- **Date:** 2026-11-22

### Context

Release review finding 2: Pi uses the `hermes` MCP config shape, but Pi rejects legacy SSE endpoints. The shared style writes `transport: sse` for an explicit SSE stack entry, so `check` and `build` passed and the server failed silently in the container. Codex's SSE rejection lived in its style branch, which was not reusable by another recipe with the same limitation.

### Decision

A recipe may set `supports.mcps.sse: false`. Evaluation then rejects a remote MCP entry with `transport: sse` before writing any config, naming the tool and MCP server. Omission or `sse: true` preserves the style's existing behavior. Pi declares the new field; Codex keeps its existing style-level rejection.

### Consequences

- The recipe schema has one optional boolean; old recipes need no change and their content hashes stay the same.
- Pi's recipe content hash and golden manifest changed once, as expected for any recipe edit.
- A stack that shares an SSE-only server with Pi now fails early with a clear error instead of producing a config Pi cannot use.
- The tool-level check covers only SSE; other transport limitations remain style-specific until a recipe needs them.

### Alternatives considered

- **Add a Pi-specific MCP style:** duplicates the Hermes config shape and gives future tools with the same limitation no general answer.
- **Reject SSE in the Hermes style:** breaks Hermes, which selects its SSE client on `transport: sse`.
- **Document the limitation only:** keeps the silent runtime failure the release review found.

## 0060. Allow repeated argv entries

- **Status:** Accepted, amends the recipe and stack schema formats
- **Date:** 2026-11-22

### Context

Release review finding 5: `uniqueItems` on `post_install` rejected legitimate commands such as `[cp, -a, /x, /x]`. The same mistake was present on `command` and `health.command` in recipes and on `mcps.args` in stacks. Repeated flags and paths are ordinary argv values, not duplicate declarations.

### Decision

Drop `uniqueItems` from those four argv lists. Keep it on semantic sets where a duplicate has no meaning: volumes, ports, writable paths, templates, build files, skills, MCP names and channel allow-lists.

### Consequences

- Repeated argv items validate in `check`, `build` and direct schema use; no evaluator or command construction changes.
- Existing stacks and recipes remain valid, and duplicate detection still protects the paths and names that need it.
- No ADR on uniqueness existed to amend; this decision records the boundary for future schema additions.

### Alternatives considered

- **Keep uniqueness and ask users to avoid repeats:** rejects valid invocations with a misleading diagnostic.
- **Drop uniqueness everywhere:** would allow duplicate volumes, ports and managed files with ambiguous results.

## 0061. Resolve platforms for digest-pinned images on update

- **Status:** Accepted, amends [0044](#0044-preflight-the-server-before-plan-and-apply)
- **Date:** 2026-11-22

### Context

Release review finding 7: the apply preflight warns when `stack.lock` has no image platforms and suggests `olym update`, but `update` never fetched an index for an image already pinned by digest, so the warning could not be cleared. ADR 0044 chose to store platforms in the lock precisely so preflight needs no registry access.

### Decision

`update` fetches the OCI index or Docker manifest list for digest-pinned references by digest, verifies the returned bytes hash to that digest, and records the same sorted `os/architecture` list it records for tag references. A pinned digest whose registry bytes differ fails the update. Old locks without platforms still warn; they are not rewritten until update runs.

### Consequences

- `update` makes one registry request per digest-pinned tool; `plan` and `apply` still make none for the platform check.
- A registry serving a single-platform manifest for a pinned digest fails with the existing multi-arch-only error, consistent with tag resolution.
- The lock format is unchanged; only locks produced by this and later versions gain platforms for digest-pinned images.

### Alternatives considered

- **Reword the preflight warning:** leaves users without a way to fill platforms for digest-pinned images.
- **Query the registry during preflight:** needs network and credentials on the apply path, which ADR 0044 rejected.

## 0062. Validate CLI options per command

- **Status:** Accepted
- **Date:** 2026-12-06

### Context

Every client command registered every option, so unrelated options such as `check --delete-data` were silently accepted. Help returned an error and hid defaults. Argument reordering discarded `--`, turning a literal saved-plan filename such as `--yes` into an option.

### Decision

Keep the standard-library flag parser. Register options only for commands that use them, retaining `update -recipes` so its existing explicit rejection remains available. Print successful root and command help before loading a stack. Preserve `--` when reordering arguments for saved plans. Reject invalid options without echoing values and point to the command's help. Destroy's existing y/N prompt states whether data is retained or permanently deleted.

### Consequences

Previously ignored unrelated flags now fail locally. Scripts must pass options to the appropriate command. Help needs no stack or network. No-argument invocation still exits 1. Server operations, host verification and confirmation acceptance remain unchanged.

### Alternatives considered

- Keep accepting unrelated flags and only improve help: retains silent user mistakes.
- Print raw parser errors: can disclose arbitrary supplied values.
- Add a CLI framework: unnecessary dependency for the existing commands.

## 0063. Harden generation and activation from the pre-v1 review

- **Status:** Accepted, amends 0015, 0017 and 0030
- **Date:** 2026-12-16

### Context

The pre-v1 review found that Compose interpolates `$` in values Olympus had already validated (a skill file name could bind any host file), that every tool shared one network (OpenCode serves without authentication), and that a killed or rebooted activator could leave new secrets and containers behind a `current` link naming the old generation.

### Decision

- Escape every `$` as `$$` once, when compose.yaml is written. Nothing in a generation relies on Compose interpolation.
- Give each tool, and its init service, its own Compose network named after the tool.
- Write an `activating` journal (with the base generation) to state.json before changing secrets or containers. The next server write that takes the activation lock first recovers an unfinished transaction. Read-only `status` reports an unconfirmed transaction if its deadline has passed or no writer holds the lock; it does not recover it. No boot-time unit is installed, because A11 keeps Olympus out of `/etc`.
- Refuse rollback when a tool's secret names differ between the two generations; the operator applies the older stack instead.
- `destroy` without `--delete-data` removes `current`, so the next apply redeploys.
- `stack.lock` records each tool's image `ref`; a recipe whose image ref no longer matches requires `olym update`.
- Only a state with `journal: true` and a current number different from `base` counts as committed. An unfinished state from an older activator is always reverted. Recovery and teardown do not need the candidate's files; only starting a generation checks that its store files exist.
- A store entry changed on the server is refused, not repaired: running containers mount it, and rewriting it outside the activator's lock would race them.
- `destroy --delete-data` keeps the root's `lock` file, so a concurrent run cannot hold a lock on an unlinked inode.

The 2026-12-17 status clarification keeps recovery in the existing write path. JSON status uses an object with a `tools` array and optional `interrupted_activation` metadata, rather than a bare array that cannot report a journal when no tools are deployed.

### Consequences

Generation hashes changed for every stack (new network and init script), so the first apply after upgrading recreates every tool. Tools can no longer reach each other by service name. After a crash, recovery waits for the next server write that takes the lock, so containers may run an unconfirmed generation until then. Lock files without `ref` still load, and the next update fills it in.

### Alternatives considered

- **Reject `$` in paths and values:** breaks legitimate values and still leaves every future field to remember the rule.
- **Add authentication to OpenCode:** depends on upstream; isolation also protects other unauthenticated tools.
- **A systemd unit that recovers on boot:** writes outside `/var/lib/olympus` (A11).
- **Roll back across secret changes with retained old values:** keeps rotated secrets on disk.

## 0064. Expose pending activation recovery to status and apply

- **Status:** Accepted
- **Date:** 2026-12-24

### Context

An apply whose desired generation matched `current` could return `No changes.` without reaching the activator, leaving an interrupted journal unrecovered. Status already reports abandoned activations, but the CLI also needs to distinguish an active journal from a clean server when deciding whether the no-op shortcut is safe.

### Decision

Include `recovery_required` in the status JSON whenever an uncommitted activation or rollback journal exists. `apply` checks this field before returning `No changes.` and proceeds through the normal activation path when recovery is required.

### Consequences

- The status JSON object gains an optional boolean field; existing `tools` and `interrupted_activation` fields retain their meaning.
- A no-op apply performs one extra verified status request. A live activation still owns the lock, so the subsequent activation attempt reports the existing lock error.
- Recovery remains in the lock-taking server write path.

### Alternatives considered

- **Report every live journal as interrupted:** misstates an activation that still has a live owner.
- **Skip the no-op shortcut unconditionally:** needlessly uploads and reactivates clean, unchanged stacks.

## 0065. Treat API key secrets as the provider login

- **Status:** Accepted
- **Date:** 2026-12-25

### Context

Claude Code, Codex and similar tools start without a key and wait for an interactive login. `plan` should warn about that, but a recipe does not say which of its secrets logs the tool in. All recipe secrets are optional, and a `github-token` does not log a tool in to its model provider.

### Decision

A recipe secret delivered as an environment variable ending in `_API_KEY` is a provider key. When a recipe declares at least one and the stack gives none of them, `plan` and the `apply` preview warn that the tool will start logged out. The warning never blocks and does not change exit codes. The recipe format does not change.

### Consequences

- The rule covers every shipped recipe that takes a provider key, and names no tool in the code.
- Recipe authors must keep provider keys on `*_API_KEY` variables. A login token under another name gets no warning, and an unrelated `*_API_KEY` secret would cause a wrong one.
- The CLI does not check for a login already saved in the tool's volume, so the warning repeats on later plans and says that a saved login still works.

### Alternatives considered

- **Add a `login` field to recipe secrets:** precise, but the recipe schema rejects unknown keys, so an older CLI could not read a newer catalog. Worth revisiting when a recipe breaks the naming rule.
- **List tool names in the CLI:** every new recipe would need a code change.
- **Warn about every secret not given:** `github-token` is often left out on purpose, so the warning would be noise.

## 0066. Harden init writes, GC lifecycle, secret mappings, preflight, and recipe defaults

- **Status:** Accepted, amends 0036, 0044, 0045 and 0063
- **Date:** 2026-12-25

### Context

Pre-release auditing (issue #89) surfaced operational and security gaps across generation evaluation, garbage collection, secret rollback safety, input validation, server preparation, and recipe defaults:

- `<tool>-init` overwrote writable configs and copied skills in place with `cp` while the prior container could still be reading them.
- `GC` deleted store entries before unlinking retired `generations/<n>` symlinks, treated negative file ages from backward NTP clock steps as stale, and never reclaimed removed-tool secret directories, old activator logs, or unused `olympus/*` built images.
- `compatibleSecrets` checked secret names only, allowing a rollback across renamed or swapped `env` variable mappings.
- `server.host`, `server.user`, `image_tag`, and Telegram `allow` entries lacked strict format validation at `olym check`; preflight checked `min_ram` only per tool rather than summed across tools; `Recreate` omitted `--remove-orphans`.
- `DockerInstallSteps` trusted Docker's apt GPG key via TOFU without verifying its fingerprint; `knownAlgorithms` stopped at the first unparseable `known_hosts` line; 9 of 11 recipes omitted `runtime.no_new_privileges: true`; Hermes's health check ran only `hermes --version`.

### Decision

- `<tool>-init` writes every managed config, copied skill, and skill ledger through `atomic_copy`: `check_path` validates both destination and sibling temp `.olympus-tmp-<base>` inside the tool volume root, rejects directory targets, copies to the sibling temp file, renames atomically with `mv -f`, and removes the temp file on failure.
- `GC` unlinks retired `generations/<n>` symlinks before deleting store entries, tolerates up to 15 minutes of backward clock skew in `recent()`, and prunes unreferenced removed-tool directories under `/var/lib/olympus/secrets/<tool>/`, old logs under `/var/lib/olympus/log/` (keeping the active log, recent logs, and up to 50 logs within 30 days), and unused locally built images matching `^olympus/[a-z][a-z0-9-]{0,30}:sha256-[0-9a-f]{12}$` (A11).
- `generation.Tool` records optional `secret_envs` (secret name → environment variable name) in `manifest.json`. `compatibleSecrets` refuses rollback when `secret_envs` or the on-disk `environment` variable set differs, while staying backwards-compatible with older manifests that omit `secret_envs`. `Compose.Recreate` passes `--remove-orphans`.
- `stack.Parse`, `schemas/stack.schema.json`, and `eval` reject invalid `server.host`, `server.user`, `image_tag`, and non-numeric Telegram `allow` user IDs. `Preflight` additionally warns when the combined `min_ram` of multiple tools exceeds server RAM.
- `DockerInstallSteps` installs `gnupg`, downloads Docker's key to a temp path, and verifies with `gpg --batch --show-keys --with-colons` that the sole primary key fingerprint equals `9DC858229FC7DD38854AE2D88D81803C0EBFCD88` before publishing `/etc/apt/keyrings/docker.asc`. `knownAlgorithms` parses `known_hosts` line-by-line and skips unparseable lines.
- All 11 shipped recipes enable `runtime.no_new_privileges: true`, and `recipes/hermes/recipe.yaml` checks `hermes gateway status` for `Gateway is running`.

### Consequences

- Generation manifests gain `secret_envs` for tools declaring secrets, and the 9 newly hardened recipes change tool hashes (`security_opt` and Hermes's health command). Existing servers without `secret_envs` in prior manifests still roll back cleanly.
- `GC` bounds long-term disk usage across store entries, removed-tool secrets, activator logs, and locally built Olympus images without touching volumes or non-Olympus Docker images.
- `DockerInstallSteps` adds the `gnupg` package on Ubuntu/Debian hosts to verify the apt key cryptographically before apt trusts it.
- Live QEMU lab confirmation of all updated recipes, Hermes's gateway health check, and Docker GPG verification runs in the coordinator's Omarchy lab pass.

### Alternatives considered

- **Verify Docker's GPG key by raw file SHA-256 only:** brittle if upstream re-exports armor metadata or extends subkey expiry on the same signing key, whereas verifying the single primary PGP fingerprint via `gpg --show-keys --with-colons` pins the signing key identity and rejects bundled rogue keys.
- **Allow arbitrary negative ages in `GC.recent()`:** would make a far-future mtime uncollectible forever; bounding backward skew to 15 minutes protects against real NTP steps while keeping collection bounded.

## 0067. Stream deploy progress, surface operational status, auto-wire channel token secrets, and unify CLI ergonomics

- **Status:** Accepted, amends [0039](#0039-configure-hermes-channels-as-environment-variables), [0062](#0062-validate-cli-options-per-command) and [0064](#0064-expose-pending-activation-recovery-to-status-and-apply)
- **Date:** 2026-12-25

### Context

A three-member UX Council (Claude, Codex, and Gemini Neon) walked through the full first-time deployment lifecycle on fresh Ubuntu 24.04 QEMU/KVM VMs and independently surfaced the same structural gaps:

- First `olym apply` on a bare server gave up to four minutes of silence with no stage feedback, and `olym status` in a second terminal reported `No tools deployed.` while Docker was building.
- `olym apply` and `olym status` stopped short of an operational handoff: no uptime, no bound ports, no copyable SSH tunnel command for loopback web UIs (such as OpenCode on `127.0.0.1:4096`), and no `docker compose` logs/shell commands.
- `olym gc` printed raw Go JSON to stdout; `rollback` ran without confirmation and did not report the restored generation number or clarify that secret values are not versioned per generation; `destroy` and `rollback` rejected `--yes`; `olym --version`/`-v` failed; invalid flag diagnostics hid even misplaced known Olympus flags; and channel tokens had to be duplicated in both `channels.<name>.token` and `secrets:`.
- Live testing on `ghcr.io/anomalyco/opencode:1.0.196` caught OpenCode rewriting `/root/.config/opencode/opencode.json` on first request with expanded `{env:VAR}` secret values (mode `0644` inside its volume) when `"$schema"` was absent.

### Decision

- **Activation stage tracking & status fields:** Record optional `step` (`pulling`, `building`, `starting`, `health-checking`, `post-install`, `awaiting-confirm`) and `generation` in `/var/lib/olympus/state.json`. `deploy.Client` reports stage transitions via a `Progress` callback to `stderr` during `apply` and `rollback`, and exposes `LastGeneration()`. `activate.StatusResult` adds optional `in_progress`, and `ToolStatus` adds optional `uptime` and `ports` (parsed from the confirmed generation's `compose.yaml` and `docker compose ps --format json`).
- **Operational handoff:** `olym status` renders an aligned table (`TOOL`, `STATE`, `HEALTH`, `UPTIME`, `PORTS`, `GEN`) followed by copyable `Connect:` (SSH tunnel or public URL) and `Inspect:` (`logs` and `shell`) commands, while `status --json` preserves the full `image` digest and machine-readable fields. `olym apply` prints the deployed generation number, short ID, elapsed time, and the same status/connect summary. Both commands quote SSH paths for the shell and preserve an explicit `-known-hosts` setting. `olym plan` notes when Docker/Compose is missing and enriches `+` tool lines with ports, MCPs, skills, and channels.
- **Channel token secret auto-wiring:** `eval.EffectiveSecrets` automatically wires `channels.<name>.token` to the recipe's declared channel token secret when omitted from `<tool>.secrets`, keeping A5 scoping intact and rejecting mismatches when both are provided.
- **Unified CLI ergonomics:** `rollback` prompts for confirmation unless `-yes` is passed, reports the restored generation number, and explicitly notes that secret values are not versioned per generation. `destroy` accepts `-yes`. `gc` prints a plain-language summary by default and offers validated JSON via `-json`. Activator logs go to stderr so both modes can parse stdout. `olym --version` and `-v` map to `version`, `version` is listed in root help, signed release builds hide `-unsafe-dev-activator` from `--help`, and `safeFlagError` names misplaced known Olympus flags or invalid/missing registered flag values from a static allowlist without ever echoing arbitrary flag names or values (rule A1).
- **Rollback approval** binds a numbered prompt to both generation numbers. The detached activator compares them under the existing lock before starting Compose. A mismatch returns internal exit 8, which the CLI maps to exit 1 with retry advice. With `-yes` or an unavailable lookup, the activator chooses under lock as before.
- **OpenCode `$schema` guard:** `recipes/opencode/opencode.json.tmpl` includes `"$schema": "https://opencode.ai/config.json"` so OpenCode `v1.0.196` does not rewrite the file with expanded secret values. A locked catalog may predate this fix. For every `opencode`-style managed config, even with no MCP servers selected, `eval` fills absent or null values, preserves nonblank strings and rejects other values without echoing them.

### Consequences

- Operators see live progress across catalog fetches, image digest resolution, Docker installation, pulls, builds, health checks, and SSH confirmation, and receive copyable connection and inspection commands right after `apply` and in `status`.
- Scripts parsing `olym gc` stdout as JSON must pass `-json` and read the lowercase `generations`, `entries` and `freed_bytes` keys, and scripts running `olym rollback` non-interactively must pass `-yes` (matching `apply` and `destroy`).
- Existing stacks that declare channel tokens in both `channels.<name>.token` and `secrets:` continue to work unchanged as long as both reference the same `${VAR}`.
- `state.json` and `status --json` remain backwards-compatible via optional `omitempty` fields.

### Alternatives considered

- **Add `olym logs`, `olym exec`, or `olym tunnel` subcommands in v1:** expands the CLI surface and SSH PTY/port-forwarding attack surface beyond v1 scope; printing copyable `ssh` and `docker compose` commands solves the Day-2 handoff immediately with zero new runtime surface.
- Holding the server lock while waiting for an operator would block other deployments indefinitely. Checking the approved numbers after acquiring the lock lets other operations finish and makes stale approvals fail safely.
- **Version secret values per generation on the server for rollback:** would store historical plaintext secrets on disk long after rotation, expanding secret exposure; documenting and stating clearly on rollback that secret values are not versioned preserves rule A1/A5 while eliminating false confidence.

## 0068. Guard generation recovery, rollback and saved plans under lock

- **Status:** Accepted, amends 0031, 0063 and 0067
- **Date:** 2026-12-25

### Context

Rollback can leave confirmed generations above `current`, and destroy can retain them with no `current`. Stored OpenCode configs may predate the evaluator's secret rewrite guard. A competing secret rotation can leave the current manifest ID unchanged.

### Decision

- Journal the exact `pending_generation` before creating its link. Preserve the journal on `rollback_failed`. Before commit, recovery may unlink only that number after checking its target.
- Refuse manual rollback if a stored OpenCode config cannot be verified or lacks a nonblank string `$schema`. Inspect the immutable store under lock and reuse the check for CLI diagnostics.
- For saved plans, recheck a SHA-256 digest of the approved server fingerprint map under the activation lock before installing secrets. Keep the existing manifest ID check.

### Consequences

Legacy journals may leave an orphan link because their ownership is unknown. Operators must reapply older OpenCode configurations with a fixed evaluator and regenerate stale plans. The saved plan format and public exit codes stay unchanged.

### Alternatives considered

A cutoff at `base` discards confirmed history. Patching stored configs breaks their content hashes. A client-only fingerprint check leaves a race before the activator acquires the lock.

## Template

```markdown
## NNNN. <The decision, phrased as a decision>

- **Status:** Proposed | Accepted | Superseded by NNNN
- **Date:** YYYY-MM-DD

### Context

What was true that made this a decision rather than an obvious choice: constraints, goals, existing commitments.

### Decision

We will ...

### Consequences

What becomes easier, and what becomes harder. Include the bad ones.

### Alternatives considered

- **<Alternative>:** the specific reason it was rejected.
```
