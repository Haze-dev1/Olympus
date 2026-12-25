# Hermes Agent recipe

Sources checked 2026-10-19 and recorded in `docs/Sources/recipe-research.md`; image release confirmed 2026-11-05, channel environment chain re-read at tag `v0.22.7` on 2026-11-22:

- Image, tags, ports, state layout, config keys, MCP shape, skills directory and
  Telegram variables: Hermes Agent documentation and source at
  <https://github.com/NousResearch/hermes-agent> (official repo and releases at
  <https://github.com/NousResearch/hermes-agent/releases/tag/v0.22.7>), plus
  Docker Hub `nousresearch/hermes-agent` tags.

## Checked facts

- Image: `nousresearch/hermes-agent:v0.22.7`, release published 2026-11-03 and
  verified 2026-11-05 on Docker Hub (digest
  `sha256:e6d81ae52ebf6a43efa529701405509f20054ba818f179ddd748bed4f8af584c`).
  The recipe pins `v0.22.7`; the lock resolves and pins the digest (A7). The
  `gateway run` command and `/opt/data` state/config layout match upstream `v0.22.7`.
- State: `/opt/data` is the `HERMES_HOME` volume; code lives in `/opt/hermes`.
- Config: `/opt/data/config.yaml` (YAML), key `mcp_servers` for MCP servers.
  `hermes` rewrites this file, so it is listed under `writable`.
- MCP stdio shape: `command`, `args`, `env`; HTTP: `url`, `headers`.
  Secrets expand from the environment as `${VAR}`.
- Skills: one folder per skill with `SKILL.md` under `$HERMES_HOME/skills`.
  Hermes can write its primary skills directory, so the recipe copies skills
  into the volume instead of bind-mounting them (`mode: copy`).
- Telegram: `TELEGRAM_BOT_TOKEN` and `TELEGRAM_ALLOWED_USERS` (comma-separated
  numeric Telegram user IDs). Upstream matches the inbound numeric `user_id`
  against this list and resolves no usernames for Telegram, so an `@handle`
  entry matches nobody and that user is denied. The gateway denies users
  outside the allow-list by default, so an empty allow-list is rejected during
  the build (Rule A10).
- Discord: `DISCORD_BOT_TOKEN`, `DISCORD_ALLOWED_USERS` (comma-separated), and
  optional `DISCORD_ALLOWED_ROLES` (comma-separated role IDs). The gateway fails
  closed and denies users outside the allow-list by default, so an empty
  allow-list is rejected during validation (Rule A10).
- Resources: 2-4 GB recommended; 4 GB is the conservative figure used here.
- **Channel token flow (static check, 2026-11-22).** At tag `v0.22.7` the chain
  is: Compose `env_file` → process environment → `get_env_value` in
  `hermes_cli/config.py` reads `os.environ` before `~/.hermes/.env` →
  `plugins/platforms/telegram/gateway_env.py` and
  `plugins/platforms/discord/gateway_env.py` read the bot tokens →
  `gateway/authz_mixin.py` denies users outside the allow-list by default.
  Paths were confirmed from the tag's Git tree; an earlier note placed the
  platform files under `hermes_cli/`, which was wrong.
  Source: <https://github.com/NousResearch/hermes-agent/tree/v0.22.7>.
- Health: the API server on 8642 is off unless `API_SERVER_ENABLED=true`, so the
  health check runs `sh -c "hermes gateway status | grep -q 'Gateway is running'"`
  to verify the s6-supervised `gateway run` service is alive (rather than only
  checking `hermes --version`). No port is published.
- Runtime: `runtime.no_new_privileges: true` is enabled; the image starts as
  root and drops privileges to `hermes` via `s6-setuidgid` without requiring
  setuid escalation. Live QEMU lab verification of the updated health check and
  `no_new_privileges` is tracked in `docs/tracker/features/recipe-catalog.md`.

## UNVERIFIED

- Gateway operation with valid chat channels (Telegram, Discord), including
  authenticated platform delivery, remains unverified. The token/allow-list
  chain was re-read from source at tag `v0.22.7` on 2026-11-22 (see Checked
  facts), and the 2026-12-22 lab check exercised Telegram startup only with an
  invalid sentinel token; no message was delivered to a live platform.

## Lab observations, 2026-10-20

The real CLI lifecycle passed on the 6144 MiB Ubuntu 24.04 lab VM with Compose
v5.6.0. The image contains `/bin/sh`, `mkdir` and `cp`; init copied both config
and the shared skill successfully. The image's default invocation starts the
interactive chat, so the recipe sets `command: [gateway, run]`, the documented
long-running mode (s6 supervises the gateway). With no chat channel configured
the container stays up and `hermes --version` passes its command health check. The YAML MCP entry retained `${GITHUB_TOKEN}`;
no sentinel value appeared in managed config or the store.

Hermes's own `hermes_cli.config._env_ref_lookup` resolved the injected process
environment without printing values. No secret dotenv provisioning is required
for this default profile. An image-created `/opt/data/.env` exists but contained
no sentinel. Profile-scoped secrets and live provider/chat authentication are
not exercised. With no channel the test proves container and CLI readiness;
it does not claim that a bot or a model session ran.

## Lab observations, 2026-12-22

In an Ubuntu 24.04 QEMU/KVM QA pass on `nousresearch/hermes-agent:v0.22.7`
with a Telegram channel whose `TELEGRAM_BOT_TOKEN` is rejected by Telegram
(invalid or revoked), upstream `hermes_plugins.platforms__telegram.adapter`
and `gateway.run` print the literal `TELEGRAM_BOT_TOKEN` value verbatim to
container stdout/stderr (`docker compose logs hermes`):

```text
ERROR hermes_plugins.platforms__telegram.adapter: [Telegram] Failed to connect to Telegram: The token `<REDACTED>` was rejected by the server.
ERROR gateway.run: ... telegram: Telegram bot token rejected: The token `<REDACTED>` was rejected by the server.
```

Olympus itself leaked zero secrets (no matches across CLI stdout/stderr,
`stack.lock`, saved plans, rendered generations, `/var/lib/olympus/store`,
`/var/lib/olympus/log`, and `/var/lib/olympus/state.json`), and per-tool
secret files remained mode `0600`. Because Docker's default JSON log driver
persists container stderr on disk, treat Hermes container logs as
secret-bearing: restrict host and Docker log access, and redact logs before
shipping or sharing them.
