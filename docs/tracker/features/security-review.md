# Security review

## Issue #82 fixed (2026-12-24)

- **Issue #82 fixed (2026-12-24):** registry manifest and token requests now enforce resolved-IP checks in `net.Dialer.Control`, rejecting loopback, private, link-local, unspecified, multicast and CGNAT addresses except the registry's own resolved addresses. HTTPS auth realms reject literal local targets; redirects require HTTPS, reject literal local targets, are checked again at the resolved socket address, and lose `Authorization` when the authority changes. Explicit `Scheme: "http"` remains the local test mode. Docker Hub short names are prefixed with `library/`, and `WWW-Authenticate` parsing now preserves commas and escaped quotes inside quoted values. Sibling scan found no other HTTP clients or redirect policies in `internal/lock`; manifest and token requests both use the shared guarded client. **ADR reviewed; no new decision needed** because this fixes the existing registry resolution behavior without changing its architecture or format. Focused tests cover each blocked address class, private DNS resolution, redirect blocking/header stripping, short-name tags and quoted challenge values. Build, vet, full tests, race-short tests, gofmt, lint (0 issues), docs links and tracker JSON all passed. No QEMU lab run per task instructions.

## Issue #81 fixed (2026-12-24)

Removed `ReadEnv`'s process-environment fallback, restoring the `.env`-only contract shared by `check`, `plan`, and `apply`. Its parser already rejected null bytes, carriage returns, and line feeds; added regression coverage for those values and for a process-only variable, and updated the data-flow note to name all three rejected bytes. `internal/cli/secrets.go` uses `stack.ReadEnv`, so the shared check covers its secret-loading path as well. No sibling secret-loading path bypasses this parser.

ADR review: no ADR needed; this restores the documented source-of-truth behavior and introduces no architecture, file-format, or durable behavior decision.

Verification: focused `go test ./internal/stack/... ./internal/cli/...`, build, `go vet ./...`, `go test ./...`, `go test -race -short ./...`, `gofmt -l .` (empty), `golangci-lint run ./...` (0 issues), `python3 scripts/check-links.py` (72 files), and `python3 -m json.tool docs/tracker/progress.json` all passed. QEMU lab tests were skipped as requested; they are scheduled for the parent coordinator after merge.

- **Status:** In progress — 2026-12-16 pre-v1 review fixed on branch `fix/release-review-findings` (uncommitted); live lab verification pending
- **Updated:** 2026-12-24

OLY-33 records the pre-release source review in [the report](../../security/review-2026-11-06.md). No product fixes were made. ADR reviewed; no decision is introduced by a findings-only review. `govulncheck ./...` found no reachable vulnerabilities and one non-reachable module advisory. Build and vet passed; gofmt was clean; the full suite failed on the three known macOS cases `TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`, and `TestToolEntryReuseAndVerification`. No QEMU lab, live release or server testing was performed. Relative Markdown links and anchors in `docs/` resolved, and tracker JSON parsed successfully.

## F3 fixed (2026-11-08, OLY-61)

Finding F3 (development clients bypass release digest matching, rule A12) is fixed in `internal/deploy`: `checkReleaseChecksum` now refuses when a development build has no release checksum for the server architecture unless `deploy.Client.UnsafeDevActivator` is set, and `UploadActivator` and `VerifyActivator` both call it before uploading or executing anything. The CLI exposes this as `-unsafe-dev-activator`, wired through `manageGeneration` and `serverCommand`. Release builds keep their previous behaviour: a missing embedded checksum fails closed, and a checksum mismatch rejects the activator. ADR 0049 amends ADR 0048.

Verification evidence:

- Red-before: in a detached tree at `fd8743d` with the new tests and only the `UnsafeDevActivator` field added to `Client` (no guard), `go test ./internal/deploy/ -run '^(TestDevelopmentActivatorRequiresExplicitOptIn|TestUploadActivatorReleaseChecksumVerification)$' -v` failed both refusal subtests — `development build uploaded an activator with no release checksum without -unsafe-dev-activator` and `development build ran an activator with no release checksum without -unsafe-dev-activator`. Against `fd8743d` without that field shim the committed test file does not compile (`unknown field UnsafeDevActivator`), because the opt-in API does not exist there.
- Independent red proof (t12): the exact two refusal subtests were copied onto `fd8743d` in a scratch tree, omitting the opt-in-success subtest so the file compiles against the old `Client`; both failed because the old `UploadActivator` and `VerifyActivator` accepted an unsigned development binary, with no unrelated failure. Green was already established by the full suite on `7c497ca`.
- After the fix the same tests pass, including upload and verify with the opt-in. The earlier `empty release checksum allows dev build` case was replaced with a case that expects the opt-in error and then succeeds with the flag. `TestMissingReleaseChecksumFailsClosed` also asserts a release build still refuses a missing checksum with the opt-in set.
- After merging `origin/development` at `e6c495d`, build, `go vet ./...` and `gofmt -l .` (empty) passed. `go test ./...` passed every package except the three known macOS deploy cases `TestUploadGeneration`, `TestUploadActivatorVersionAndPublication` (`activator must be a Linux ELF binary`) and `TestToolEntryReuseAndVerification` (`mv failed`). The tagged lab tests were not run (no QEMU on this host); they still compile, now pass `-unsafe-dev-activator`, and `internal/deploy/lab_test.go` sets the client field directly.
- Independent review of `7c497ca` (t12): build, vet and gofmt passed; the full suite showed only the same three known macOS failures with baseline-identical reasons. Its first run failed for an environment reason, not code: `TMPDIR` pointed at the scratch worktree instead of a separate temp directory; rerunning with a separate temp directory reproduced only the known failures. The review also found the README opt-in gap, the `docs/install.md` overstatement and the ADR help claim, all corrected here.

Remaining limits: a compromised root server can still replace the binary after the check; a development build that embeds release checksums uses normal verification without the flag. F1 live sender checks, F2 build-input pinning and F4 independent artifact authentication remain open.

## F2 fixed offline (2026-11-19, OLY-62)

Finding F2 (built-image recipes did not pin transitive npm or apt inputs, rule A7) is fixed in the recipe format and the four affected recipes ([ADR 0051](../../ADR.md#0051-pin-built-image-inputs-with-committed-lockfiles-and-a-fetch-stage)). `build.files` delivers a committed `package.json` and `package-lock.json` into the build context for `codex`, `claude-code` and `gemini-cli`, which install with `npm ci --omit=dev`; Goose moves apt and curl into a `fetch` stage and ships only its checksum-verified binary. Build files feed the image tag, so ADR 0041 reuse cannot serve an image built from an older lockfile.

Verification evidence:

- `TestBuildFilesFeedImageTag` fails with the hash change reverted (`image tag olympus/codex:sha256-4ddcab8723f4 did not change with the lockfile`) and passes with it. New `TestRecipeValidation` cases reject a traversing build file and duplicate or Dockerfile-shadowing names.
- Each lockfile is v3, and every `resolved` entry has an `integrity` hash (codex 7, claude-code 9, gemini-cli 12 packages, including linux x64/arm64 optional packages). `npm ci --omit=dev --ignore-scripts` succeeded against each committed pair on macOS, left the lockfile unchanged and produced the `codex`, `claude` and `gemini` binaries the health checks call.
- Goldens regenerated; `TestRealStackGolden` and `TestRecipeGoldens` pass. Build, vet and gofmt pass. With `TMPDIR` on a path without a symlinked ancestor, `go test ./...` fails only the three known macOS deploy cases (`TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`, `TestToolEntryReuseAndVerification`). The default macOS `TMPDIR` under `/var` (a symlink) adds six `unsafe build directory ancestor` failures, identically on untouched `origin/development`.

- 2026-11-19 image build on Docker 29.9.2 (`linux/arm64`, base `node:22-bookworm-slim`, `BASE_IMAGE` passed as the generation does): all four recipe Dockerfiles built, and the health commands printed `codex-cli 0.116.0`, `2.1.318 (Claude Code)`, `0.67.0` (Gemini CLI) and `1.57.0` (Goose). The Goose final image has no `curl`, confirming apt stays in the fetch stage.

Remaining limits: `linux/amd64` builds and a full lab apply were not run (no QEMU); native install scripts still run at build time. OLY-66 later removed those scripts (R5 below), so this limit applies only to the 2026-11-19 evidence.

## R5 resolved (2026-11-22, OLY-66)

Finding R5 of [the 2026-11-22 review](../../security/review-2026-11-22.md) — enabled npm lifecycle scripts could add unpinned build inputs — is resolved for `claude-code`, `codex` and `gemini-cli`. All three Dockerfiles install with `npm ci --omit=dev --ignore-scripts`. The install scripts at the pinned tarball versions were read as data: Codex has none; Gemini CLI's keytar prebuild copy and node-pty cleanup are optional helpers the CLI does not need; Claude Code's postinstall only links the platform binary shipped inside an integrity-pinned optional-dependency tarball. Claude Code invokes that single audited script explicitly by path because its `bin` remains an error stub otherwise. [ADR 0056](../../ADR.md#0056-keep-npm-lifecycle-scripts-out-of-built-images) amends 0051.

`TestRecipeNpmInstallScriptsDisabled` failed on all three Dockerfiles before the edit and passes after. Fresh single-tool lab applies with sentinel secrets passed for all three recipes: status `running healthy`, 0 restarts, pinned `claude --version` 2.1.318 / `codex --version` 0.116.0 / `gemini --version` 0.67.0, 0600 per-tool secrets, no published ports and no sentinel in CLI output, store, logs or container logs. Full validation including race and branch-scoped lint passed. Fix-verification result: **fixed** (root cause, no new surface, all instances, legitimate path intact). Dependency advisory scans named in the review remain a separate pre-release task.

## Security data-flow note (2026-11-08)

Added `docs/security/data-flow.md` based on `.agents/skills/review-app-security/reference/data-flow-note.md` at baseline `61a1e57`. Traced sensitive model keys, bot/GitHub tokens, SSH credentials, chat content, trust boundaries, and rules A1–A12 directly to source code citations.

Review evidence and limits:
- Draft revisions: Lead review rejected two initial drafts for inaccurate recipe table citations, unverified upstream runtime claims asserted as facts, conflation of file-based vs env-mapped secret delivery, anchor syntax errors (`#Lx-Ly`), and over-broad development opt-in assertions. All were corrected: recipe citations were scoped to an exact Hermes example (`recipes/hermes/recipe.yaml:18-26`), upstream chat/runtime behaviors were explicitly marked `UNVERIFIED`, file-based and env-file secret delivery were distinguished (`internal/activate/activate.go:786, 793, 830`), and development opt-in was qualified strictly to development builds lacking embedded release checksums (`internal/deploy/deploy.go:283-292`).
- Scope and threat model limits: Docker daemon and server root have full inspection access to container environments and volume mounts; Olympus does not isolate secrets from privileged host accounts. Upstream runtime logging and chat storage remain UNVERIFIED; the core does not establish a container-log collection path. Upstream model provider and chat platform data retention remain unverified.
- ADR review: Reviewed `docs/ADR.md`. No architecture decision or file format change was introduced by this documentation; no ADR was added.
- Validation: `python3 /private/tmp/olym-doc-links.py` reported 0 JSON errors and 0 doc link/anchor errors. `go build -o /tmp/olym-agy-flow-bin ./cmd/olym/`, `go vet ./...`, and `gofmt -l .` (empty) passed cleanly. `go test ./...` reproduced only the three known macOS deploy failures (`TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`, and `TestToolEntryReuseAndVerification`).

- 2026-11-08 lead review: independent build/vet/formatting passed; full tests reproduced only the three baseline-identical macOS deploy failures. Corrected remaining source-line citations and removed unsupported network, logging and blanket secrecy claims in the detached review tree. Docs links/anchors and tracker JSON pass. No new ADR warranted. The documented hook-execution gap is tracked as OLY-63; no bundled recipe currently uses a hook.


## Pre-release delta review (2026-11-22)

Reviewed `fd8743d..187f33f`. The [findings report](../../security/review-2026-11-22.md) records four confirmed findings and two plausible ones. Outstanding work includes the remediation, dependency and secret scans, and the earlier upstream chat and release artifact checks.

Build, vet, full and race-short Go tests, formatting and branch-scoped lint passed. The first attempts hit read-only caches and blocked mock listener sockets. Retries used writable caches and loopback access. Govulncheck and gitleaks were unavailable. No lab run. Reviewed ADRs 0048–0052. The review changes documentation only, so no ADR was added.

## Release review of development against main (2026-11-22)

A code-only review of everything `development` carries ahead of `main` (#19 to #60) is in [release-review-2026-11-22.md](../../security/release-review-2026-11-22.md). It has four serious findings (OpenClaw can't read its root-owned 0600 skill files; Pi accepts SSE; a secret change restarts a tool before its `-init` step, including on rollback; the port preflight reports `[::1]` and other 127.x listeners as blocking 127.0.0.1) and nine minor ones. Fixes are tracked per finding in that file. No ADR: a findings-only review.

## Release-review findings 2, 5, 6 and 7 fixed (2026-11-22)

Finding 2 is fixed by an optional `supports.mcps.sse: false` recipe capability. `translateMCP` now receives that capability and rejects an SSE entry before writing config, with `<tool>: MCP <name>: transport sse is not supported by this tool (Streamable HTTP only)`. Pi declares the capability; Codex keeps its style-level rejection; omission or `true` preserves Hermes and OpenCode behavior. Other bundled recipe READMEs were checked for the same gap and need no change. [ADR 0059](../../ADR.md#0059-let-recipes-reject-mcp-transports-they-cannot-use) amends 0047 and 0050.

Finding 5 is fixed by removing `uniqueItems` from the four argv lists: `command`, `health.command` and `hooks.post_install` in the recipe schema, and `mcps.args` in the stack schema. Uniqueness stays on semantic sets (volumes, ports, writable paths, templates, build files, skills, MCP names and channel allow-lists). [ADR 0060](../../ADR.md#0060-allow-repeated-argv-entries) records the boundary.

Finding 6 is closed by documentation only: the catalog entry and expanded-size limits, their byte values and their exact error strings are now in [the stack-file spec](../../specs/stack-file.md) and the usage docs ([commands](../../usage/commands.md), [stack reference](../../usage/stack-reference.md)). No limit or code path changed.

Finding 7 is fixed in `internal/lock`: `Resolve` now fetches the index for a digest-pinned reference by its digest, verifies the returned bytes match that digest, and records the platforms. The preflight warning can now be cleared with `olym update`; a mismatched registry response fails the update. [ADR 0061](../../ADR.md#0061-resolve-platforms-for-digest-pinned-images-on-update) amends 0044.

Red-before evidence and the full validation result are in `REPORT.md` at the worktree root. No lab run: no server-side behavior changed, and these fixes are covered by focused unit tests plus the full offline suite. The release-review file itself remains unchanged; its status table is updated at merge. Fix-verification verdict: **fixed** for all four findings (root cause, sibling instances, no new surface, legitimate paths intact).

## 2026-12-16 pre-v1 review (Pi security, OMP edge cases)

Reports at `cf37c72`: Pi found H1 (Compose interpolation escape), H2 (shared network with unauthenticated OpenCode), F4, M1–M10, L1–L2; OMP found E01–E24. Fixed on branch `fix/release-review-findings` from `development` at `cf37c72`. ADR 0063 records the durable changes.

Fixed: H1, H2, M1, M2, M3, M4, M5, M6, M7, M8, M9, M10, L1, L2, F4 docs, E01 (recovery on the next server command), E02 (destroy forgets current), E03–E09, E11–E13, E15–E19, E21–E24, and E10/E16 in part.

Not fixed: E01 boot-time recovery (needs a unit in /etc, conflicts with A11; owner decision); E02 containers removed by hand are not detected by plan; E10 wall-clock steps during confirmation; E14 port conflicts are matched by number, not address and protocol; E20 MCP error messages and listing retained volumes.

Verification: H1 repro re-run with the fixed binary. `docker compose config` keeps `$${X:-..}` literal and the bind stays under the store (before: resolved to host `/etc/hostname`). `go build`, `go vet ./...`, `go vet -tags=lab ./...`, `go test -race ./...` and `gofmt -l` pass. New regression tests: Compose escaping, per-tool networks, interrupted activation reverted by gc, destroy forgets current, rollback refuses changed secrets, store entry repair. Goldens under `testdata/` regenerated. **Not run:** the QEMU lab (`TestLabM1`, `TestLabRealStack`) was not run (the owner declined it in this session), so networks, recovery, destroy and init changes are unverified on a real server.

### Re-review round 1 (2026-12-16)

Pi and OMP re-reviewed the fixed tree (reports in the session scratchpad). Both confirmed H1 and H2 are fixed for newly rendered generations, and found regressions in the new code, now fixed: legacy unfinished state misread as committed (journal flag), recovery/destroy blocked by missing candidate files (file check moved to start time), in-place store repair outside the lock (removed; E08 is now refused with a remedy), GC deleting entries or activators a fresh upload reuses, late probe success accepted, timely confirmation rejected when observed late, delete-data lab assertion updated for the retained lock file. New tests: legacy journal reverted, destroy with a damaged candidate. Full `go test ./...`, race on activate/deploy, vet and lab-tag vet pass.

Still open from the re-review (accepted for now, need owner decision or a later slice): rollback to a pre-fix generation restores its shared network and unescaped Compose; rollback compares secret names, not environment mappings (M1/E11); no fsync of journal for power loss; uploads and payloads are not leased against `destroy --delete-data`; registry realm has no issuer allowlist (M7); release build still runs in the signing job (M9); E02 hand-removed containers, E10 wall clock, E14, E16, E20; process-env fallback skips value checks (N06); no GC-reuse regression test.

### Re-review round 2 (2026-12-16)

Pi and OMP confirmed N1 (legacy journal), N3 (repair removed), N6, N7 and E07 fixed. Fixed after round 2: GC treats every entry a fresh upload reuses as referenced (OMP reproduced the old-entry deletion); the refused-drift message no longer suggests destroy and apply; recovery with a damaged first candidate restores secrets and lets destroy proceed; automatic revert takes the project down instead of starting a base with missing files. Not re-reviewed after these last changes. Full tests, vet, lab-tag vet and race (activate, deploy, cli) pass.

Accepted tradeoff: the waiter accepts a confirmation file before checking expiry (otherwise a timely confirmation is rolled back). A `Confirm` stalled between its deadline check and its write can be accepted slightly late (E10). Still open in addition to round 1's list: E08 drift needs a locked repair path; no request leases against GC/destroy during upload (E04 partly); keep-data destroy has no rollback floor; GC/destroy recovery shares no time budget (N07); SSH cancellation reuses the closing connection for cleanup (N08); no-op apply and status do not report a pending journal (N04).

### PR #79 review (2026-12-16)

Pi and OMP both blocked on the same three Medium defects in the round-2 follow-ups, now fixed: recovery of an unreadable first candidate closed the journal without stopping it (now tears down by project label and stays pending if that fails); a revert whose base lacks files reported "rolled back" and kept `current` (now reports rollback failed and clears `current`); rollback could later restore stale secret backups from a confirmed apply (now discards them before journaling). Tests, vet, lab-tag vet and race (activate, cli) pass.

Follow-up: both flagged two crash windows in that fix, now closed: rollback refuses to journal unless stale backups are removed, and a revert whose base cannot start takes the project down and clears `current` before writing its one terminal state.

## Hermes container-log exposure documented (2026-12-22)

Issue #90: a full-scope QEMU/KVM QA pass of `origin/development` (`9e76f14`) on Ubuntu 24.04 found that upstream `nousresearch/hermes-agent:v0.22.7` logs a rejected `TELEGRAM_BOT_TOKEN` verbatim in container stderr (`ERROR hermes_plugins.platforms__telegram.adapter` and `ERROR gateway.run`), which Docker's default JSON log driver persists on disk. Olympus itself leaked no secrets across CLI output, `stack.lock`, saved plans, rendered generations, `/var/lib/olympus/{store,log,state.json}`, or `0600` secret files. Documented the verified upstream behavior and operator guidance (restrict host/Docker log access; redact before shipping or sharing container logs) in `recipes/hermes/README.md` and `docs/security/data-flow.md`.

ADR review: no ADR added; this documents observed upstream container logging without changing Olympus architecture, file formats, or durable behavior. Validation: `python3 scripts/check-links.py` and `docs/tracker/progress.json` JSON validation pass; no Go code changed. Limits: live authenticated Telegram/Discord message delivery and other upstream runtimes' logging remain unverified.

### 2026-12-25 — Pi npm advisories

Pi 1.5.0 pins affected transitive dependencies exactly. Added exact overrides for cross-spawn 7.1.2 (Windows command and argument injection), minimatch 11.0.23 (wildcard compilation, escaping and cache growth) and semver 7.8.6 (additional range parsing ReDoS). Recheck the overrides when upgrading Pi. The production npm audit went from 3 critical, 1 high and 1 moderate affected packages including parent packages to zero. Claude Code, Codex and Gemini CLI stayed at zero.

No new ADR. The committed integrity pins and script-disabled npm ci build follow ADRs 0051 and 0056. Registry metadata for all five changed or added package versions showed no preinstall, install or postinstall scripts. Pi's npm ci --omit=dev --ignore-scripts dry run passed. No image build or runtime smoke test was run.

TestRecipeGoldens initially detected the changed Pi store hash. Regenerated only Pi fixtures with go test ./internal/eval -update. Both TestRecipeGoldens and TestRecipeNpmInstallScriptsDisabled passed afterward, as did build, vet, eval/recipe/cli tests, short race tests for eval/recipe, formatting, docs links and tracker JSON. Full normal and short race suites failed only in internal/deploy on macOS (mv, Linux ELF requirement and chmod). golangci-lint was unavailable.
