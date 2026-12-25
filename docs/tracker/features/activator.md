# Activator

- **Status:** Done for M1, integrated CLI lab acceptance verified
- **Milestone:** M1
- **Plan:** [plans/v1.md](../../plans/v1.md)

## Pre-deployment review D1–D3 · 2026-12-25

[ADR 0068](../../ADR.md#0068-guard-generation-recovery-rollback-and-saved-plans-under-lock) amends the activation protocol. All three fixes passed focused regression checks.

- **D1, High.** Publish journals the exact pending number before linking. Both recovery paths check the link target. Failed rollbacks retain the transaction metadata. Tests preserve generations 1–5 with current at 3, after keep-data destroy, on a failed rollback retry, and with a legacy journal. An old journal can leave a link behind when ownership is unknown.
- **D2, High.** Manual rollback and the read-only diagnostic use the confined, digest-verified store reader. Linux tests refused missing and blank OpenCode `$schema` values without changing the store, journal, current or Compose calls. Guarded and unrelated configs rolled back successfully. The CLI maps a fixed diagnostic to reapply and rotation guidance.
- **D3, Medium.** A saved plan sends only a digest of the approved server HMAC fingerprints. A first deploy and a matching rotation passed. A competing rotation with the same manifest ID caused the stale request to fail before replacing credentials or starting Compose. Its staged payload was removed. Internal exit 9 maps to public exit 1.
- **Verification.** On macOS arm64 with Go 1.27.3, build, both vet modes, uncached full tests, uncached short race tests, formatting, both whole-tree lint modes (v2.15.0, zero issues), links, tracker JSON and diff checks passed on the branch based on `9521836`. The full activator package also passed in a network-isolated Linux arm64 container. Docker Desktop was returned to its stopped state.
- **Limits.** Extended `TestLabDeploy` compiled and skipped without a configured disposable QEMU guest. No live VPS or external security scan ran. Operators must rotate any previously exposed OpenCode credentials.

## Issue #89 · Hardening init, GC, secret rollback, and recreate · 2026-12-25

- `<tool>-init` now writes all managed configs, copied skills, and the skill ledger atomically via `atomic_copy` (sibling `.olympus-tmp-<base>` + `mv -f`, symlink-checked via `check_path`, rejecting directory targets and cleaning up temp files on failure).
- `GC` now unlinks retired `generations/<n>` symlinks before deleting store entries, tolerates up to 15 minutes of backward clock skew in `recent()`, and prunes unreferenced removed-tool secret directories under `secrets/<tool>/`, old logs under `log/` (>30 days or beyond newest 50, preserving the active log and recent logs), and unused `olympus/<tool>:sha256-<12hex>` built images via `Compose.PruneImages` (strictly honoring A11).
- `generation.Tool` records deterministic `secret_envs` in `manifest.json`; `compatibleSecrets` refuses rollback across changed or swapped secret environment mappings while preserving backwards compatibility with older manifests lacking `secret_envs`. `installSecrets` and `load` validate `secret_envs` at the trust boundary. `Compose.Recreate` passes `--remove-orphans`.
- Recorded in [ADR 0066](../../ADR.md#0066-harden-init-writes-gc-lifecycle-secret-mappings-preflight-and-recipe-defaults).
- Offline verification on macOS after rebase onto `origin/development`: `go build`, `go vet ./...`, `go vet -tags lab ./...`, `gofmt -l .` (empty), `python3 scripts/check-links.py`, `python3 -m json.tool docs/tracker/progress.json`, `go test ./...`, and `go test -race -short ./...` all pass across every package. `golangci-lint` (not installed on Mac) and QEMU lab verification are deferred to CI and the coordinator's Omarchy lab pass.

## Issue #83 · Activation crash windows · 2026-12-24

- Failed `publish` removes its numbered link when `current` cannot be updated. The original cleanup used the journal base as a cutoff. ADR 0068 replaces that cutoff with an exact pending number.
- Revert teardown now removes `current` only after Compose down succeeds, and leaves the journal open whenever teardown or current cleanup fails. Failed reactivation also tears down the failed project before recording `rollback_failed`.
- Status JSON includes `recovery_required`; `status` continues to report abandoned `activating`, `awaiting-confirm`, and `rollback_failed` journals. `apply` checks that field before the unchanged-generation shortcut and reaches activator recovery when needed. ADR 0064 records the status contract.
- Table-driven status and CLI coverage plus activator regressions cover failed publish cleanup, generation pruning, failed teardown retryability, and successful teardown after a failed reactivation. `go test ./internal/activate/... ./internal/cli/... -count=1` passed.
- Full validation passed: build, vet, `go test ./...`, `go test -race -short ./...`, `gofmt -l .` (empty), `golangci-lint run ./...` (0 issues), `scripts/check-links.py` (72 files), and tracker JSON validation. QEMU lab tests were intentionally skipped for the parent coordinator.
- Security: cleanup uses only numeric generation links in the Olympus root and the fixed Olympus Compose project. No secrets enter logs, status, or process arguments. No external security scan was run.

The server-side activator (`internal/activate`): it takes the lock, installs a generation's secrets, brings it up through Docker Compose, health-checks every tool in parallel, and either makes it current after a confirmation or re-activates the previous generation. It also implements `confirm`, `rollback` and `gc` ([TRD](../../TRD.md) sections 5.4, 7.1, 8.1–8.6, 9.2, 10.1 and 11; [edge cases](../../edgecases/apply.md#during-apply) and [#generations](../../edgecases/apply.md#generations); [ADR 0027](../../ADR.md#0027-activate-a-generation-from-the-store-by-manifest-id)).

## Scope

- The layout under a configurable root (default `/var/lib/olympus`): `store/gen-<manifest id>/`, `generations/<n>` relative symlinks to the store entry, `current` a relative symlink to a numbered generation, `secrets/<tool>/`, `state.json`, `lock`, `lock.json` and `log/<timestamp>-<command>.log`. Directories are created 0700 and files 0600; a symlinked root is refused.
- One exclusive `flock` on `<root>/lock` for the whole of activate, rollback and gc, with `lock.json` naming the holder (pid, user, command, start). A second caller gets `*LockedError` with those fields and does not wait.
- `Activate(ctx, id)` validates the id and the manifest at the trust boundary (`^sha256-[0-9a-f]{64}$`, manifest version 1, `manifest.id == id`, a `compose.yaml`, tool names that pass the stack name rule), installs the secrets payload, runs pull, `up -d --remove-orphans`, and the health checks, then writes `state.json` with `awaiting-confirm`, a 256-bit nonce and a deadline and waits for a matching confirmation. Confirmed: creates the next `generations/<n>` and atomically points `current` at it. Health failure, deadline or a publish error: re-activates the generation `current` points at, or runs `docker compose down` when this was the first generation. A revert that passes returns `*RolledBackError` and records `rolled-back`; one that fails to come back returns `*RollbackFailedError` and records `rollback_failed`, so a caller never reports a rollback that did not happen.
- `Confirm(id, nonce)` writes the confirmation file only when the id and nonce match the waiting activation; otherwise it reports that the server already rolled back or that the confirmation is stale. Stale confirmations are discarded before a new nonce is published.
- `Rollback(ctx)` re-activates the newest generation numbered below `current`, with the same health checks and the same confirm-or-revert protection, then re-points `current` at that existing link. A failure records the generation it tried to activate, not the one it returned to. No previous generation is `ErrNoPrevious`.
- `GC(ctx, keep)` keeps the newest `keep` generations plus `current`, deletes the other links, then deletes only store entries no kept generation references (its own entry plus every `store/<entry>/` path in its Compose file), skipping dot directories such as `store/.incoming`. It reports the removed numbers, entries and bytes. If a kept generation cannot be resolved or its Compose file cannot be read, `GC` deletes nothing and returns an error: collecting on a guess could delete what a kept generation needs.
- Secrets: the payload (`<root>/secrets.incoming`, written by the CLI over stdin) is read and deleted before anything is written; the whole payload is validated first, so a bad entry writes nothing. Each declared secret becomes `secrets/<tool>/<name>` at 0600, and the tool's `environment` file at 0600 (`VAR=value`, sorted) because the offline Compose file's `env_file` points at it. Before a tool's files are replaced, its current values are copied to `secrets/<tool>.previous` (0700/0600); a revert restores that copy before re-activating the previous generation, and a confirmation deletes it. An unknown tool or an undeclared secret name fails the activation before Compose runs (A5). No value appears in `state.json`, the lock file, a command line or a log line (A1).
- `Compose` is the production runner: `docker compose -p olympus -f <file> pull|up -d --remove-orphans|down|exec -T <tool> …`, always an argument list, never a shell string (A2, A11). `Checker` is the production health checker: an HTTP GET to `127.0.0.1:<port><path>` expecting 2xx, or a command run with `docker compose exec` inside the tool (A8), polled every two seconds until the per-tool timeout (default 120 s).
- `Clock`, `Runner`, `HealthChecker` and `HealthSource` are interfaces, so every test runs offline against fakes and a temporary root.

Not in this slice: CLI commands (`activate`, `confirm`, `rollback`, `gc` wiring), uploads, SSH, `systemd-run` and checksum verification (other agents own `internal/cli` and `internal/remote`), secret fingerprints and the server `key` (TRD 8.4), `--force-recreate` for tools whose secrets changed, host-side chown of secret files, fetching a failed tool's last 50 log lines (TRD 11), `bin/` binaries in `gc`, and process supervision outside the process.

## Decisions

- **Health checks are supplied per generation, not read from the manifest.** `generation.Tool` has no health field, so `HealthSource.Health(id)` returns the checks for one generation and `internal/activate` defines `Health` (HTTP port and path, or a command, plus a timeout). Follow-up: add an optional `health` field to `generation.Tool`, filled from `recipe.Health` in `internal/eval`, so `manifest.json` becomes the `HealthSource` and server-side rollback is self-contained. That change amends ADR 0027.
- **The store entry is named after the manifest id** (`store/gen-sha256-…`) and `generations/<n>`/`current` are relative symlinks, which fixes the shorthand in TRD 7.1 for the uploading CLI. Recorded in ADR 0027.
- **`Confirm` writes a file; the activator polls it.** The confirmation is tied to one activation by a random nonce in `state.json`, and the file is deleted before each new nonce is published, so a leftover confirmation can never approve a later generation.
- **A rollback that cannot come back says so.** `RollbackFailedError` wraps both causes (why the new generation failed, why returning failed), `state.json` records `rollback_failed`, and `RolledBackError` is kept for a revert whose health checks passed. `Rollback` records the generation it tried to activate.
- **The previous secret values are kept until the new generation is confirmed.** A copy of each affected tool's secrets lives in `secrets/<tool>.previous` (0700/0600) for the length of the activation: a revert restores it before re-activating the previous generation, a confirmation deletes it. This closes the TRD 8.3/8.4 gap for a tool whose secrets changed; what remains open is a *failed first* activation (no previous values exist) and fingerprint-based change detection, which is what would drive `--force-recreate`.
- **`gc` refuses rather than guesses.** A kept generation that cannot be resolved or whose Compose file cannot be read aborts the collection before anything is deleted.
- **Secrets stay root-owned 0600 on the host.** Chowning them to the tool's container user needs `recipe.User`, which the manifest does not carry; Compose's own secret `uid`/`gid`/`mode` handles the container side.
- **The Compose runner keeps the last 4 KiB of command output** so a pull or start failure names its reason, and health-check commands run with `docker compose exec` rather than `docker exec` so they stay inside the `olympus` project (A8, A11).
- ADR 0027 records the activation contract: activate by manifest id, the server-owned generation links, the lock, the nonce, the health source and the rollback gap.

## Verification

- `go build -o /tmp/olym ./cmd/olym/` — no output.
- `go vet ./...` — no output.
- `go test ./...` — every package `ok`; `internal/activate` `ok … 0.819s` (23 tests).
- `gofmt -l .` — no output.
- `python3 -m json.tool docs/tracker/progress.json` — valid.
- The tests cover: a confirmation in time switches `current` and clears the nonce; deadline expiry rolls back; a health failure rolls back to the previous generation and names the tool; retries until a check passes; a first-generation failure runs `down` and leaves no `current`; a second activation fails with the holder's pid and command; stale, wrong and spent nonces are rejected; rollback with no previous generation is `ErrNoPrevious`; a confirmed rollback re-points `current`; a rollback that fails to come back is `RollbackFailedError` with `rollback_failed`, not a claimed rollback; a rollback records the generation it tried to activate; `gc` keeps referenced entries and generations and reports freed bytes, and deletes nothing when a kept generation is unreadable; a failed activation after a secret change restores the previous values; a confirmed activation keeps only the new values and leaves no copy; secret files are 0600 and the payload is deleted; an undeclared secret is refused before Compose runs; a manifest secret name that leaves its directory is refused; an environment name or a value with a newline is refused before Compose runs; no secret value appears in any file under the root outside `secrets/`; every Compose command is scoped to `-p olympus` and passed as arguments.

## Limits

- Only a tool whose secrets were replaced during the failed activation gets its old values back: a first activation that fails has nothing to restore. Secret change detection and selective recreation are implemented (ADR 0032, ADR 0043).
- The Compose runner and the checker were covered by argument-level and fake tests before the M1 lab cycle; the full CLI cycle now also runs them against a real Docker daemon.
- `HealthSource` has a production implementation: `internal/cli` reads the generation manifest (ADR 0028).
- The failure path reports the failing tool and the check's error, not the tool's container logs (TRD 11 asks for the last 50 lines).
- `gc` does not collect old activator binaries from `bin/`, and activation does not write them.
- `--no-confirm` is a CLI decision: the activator always waits, so the CLI must confirm immediately or skip calling it.
- One activation at a time is enforced by `flock`; there is no queue and no timeout for a holder that hangs.

## Merge into development (2026-10-20)

- Reviewed the fixes: `gc` aborts when a kept generation is unreadable; a failed revert returns `RollbackFailedError` with status `rollback_failed`; previous secrets are restored on revert and dropped on confirm; a failed `Rollback` records the generation it tried. Each has a test.
- Merged `development` (catalog wiring, ADR 0026). This ADR is 0027. ADR 0027's consequence about secrets was updated to match the restore behaviour.
- Follow-up: if `installSecrets` fails partway through writing (after validation, so only on I/O errors), the `.previous` copies are not restored before returning. Restore them on that path too.

## Per-tool store retention, 2026-10-20

GC also retains tool hashes referenced by kept manifests (ADR 0030), independent of Compose text references. A regression test protects a manifest-referenced tool entry. Full M1 command/lab integration remains in progress.

## M1 integration, 2026-10-20

Server activate, confirm, rollback, status, GC and destroy now use the manifest HealthSource and real scoped Compose runner. Per-request state prevents foreign confirmation. Secret fingerprints select recreation; partial-install restoration includes fingerprints and reports failed restoration as exit 5. GC retains manifest tool entries and needed activator versions. Full CLI lab cycles prove health failure, secret-only rotation, autonomous rollback after real CLI termination, GC and scoped destroy. See core-plan-apply.md for exact results and limits; ADRs 0030–0032 record these contracts.

Final integration evidence: the source-complete `TestLabM1` passed on a reset Ubuntu VM in 77.902 s on 2026-10-20. Build, vet, full unit suite and gofmt passed. The M1 integration section supersedes earlier slice deferrals; retained release limits are in [core-plan-apply.md](core-plan-apply.md). No external vulnerability or secret scanner was run.

## OLY-30 selective recreation and failed-first-activation cleanup, 2026-11-05

Branch `fix/oly-30-secret-recreate`, cut from `development` at `5b2e052`. The forward rotation path already reached Compose (`installSecrets` → `bk.changed` → `Activate` → `startWithSecrets`), but four gaps remained:

- `Recreate` was an optional method asserted from `Runner` in `startWithSecrets`; a runner without it silently skipped rotation. It is now part of the `Runner` interface, and `fakeRunner` implements it.
- `Compose.Recreate` ran `up -d --no-deps --force-recreate` without `--no-build --pull never`. It now matches `Up`, so recreation cannot build or pull a moving tag (A7).
- The automatic revert called `start`, which never recreated anything, so containers of the previous generation kept the values the failed activation had installed. `revertOrDown` now calls `startWithSecrets` with `restoredTools(bk, prev)`: the tools whose secret files were restored, filtered to those the previous generation's manifest declares, so a newly added tool cannot break the revert command.
- A failed `restoreSecrets` returned early and never took the project down. It now runs `docker compose down` for the failed generation as well, records `rollback_failed` and returns `RollbackFailedError` (exit 5); `rolled-back` (exit 3) still means the server came back.

Decisions recorded in [ADR 0043](../../ADR.md#0043-recreate-only-the-containers-whose-secrets-changed-including-on-revert), which amends 0027 and 0032. TRD 8.3, 8.4 and the section 11 failure table, and the apply edge-case rows for a first-apply failure, a secret-only change and a failed restoration, were updated to match.

### Verification

- `gofmt -l .` — no output.
- `go build -o /tmp/olym ./cmd/olym/` — no output.
- `go vet ./...` — no output.
- `go test ./internal/activate/... -count=1` — `ok` (34 tests, 5 new).
- New tests: `TestSecretRotationRecreatesOnlyTheChangedTool`, `TestRevertRecreatesTheRestoredTools`, `TestRevertSkipsToolsThePreviousGenerationDoesNotDeclare`, `TestFirstActivationTakesTheProjectDownWhenSecretRestoreFails`, `TestFailedFirstActivationLeavesARetryableState`, and the `Recreate` argv assertion in `TestComposeCommandsAreScopedAndListed`.
- Red-before check with only `internal/activate/activate.go` and `compose.go` stashed: `TestRevertRecreatesTheRestoredTools` failed (`recreate calls are [[observatory] [observatory]]`, no revert recreation), `TestRevertSkipsToolsThePreviousGenerationDoesNotDeclare` failed (only the forward `recreate [added one]`), `TestFirstActivationTakesTheProjectDownWhenSecretRestoreFails` failed (`taken down 0 times`), and `TestComposeCommandsAreScopedAndListed` failed on the missing `--no-build --pull never`. Green after the change. The two documentation tests (`TestSecretRotationRecreatesOnlyTheChangedTool`, `TestFailedFirstActivationLeavesARetryableState`) pass on both revisions: they lock in behaviour that already worked rather than a fix.
- `go test ./... -count=1` — `internal/activate` and the other touched-sensitive packages pass, but the suite is not green on this host. Pre-existing failures, reproduced identically at `5b2e052` with this branch's changes stashed: `internal/cli` (`TestBuildReplacesDefaultOutputAfterStackChange` "unsafe build directory ancestor", `TestCatalogCommands`, `TestOfflineCommands`), `internal/deploy` (`TestUploadGeneration/false`, `TestUploadActivatorVersionAndPublication/test` "activator must be a Linux ELF binary", `TestToolEntryReuseAndVerification`, all "mv failed"), `internal/eval` (`TestCopiedSkillsPruned`), `internal/generation` (`TestReplacementIsCompleteAndFailedStagingPreservesOutput`, `TestReplacementDoesNotFollowOldOutputSymlinks`, "unsafe build directory ancestor"). They are environment-dependent and unrelated to this diff; no attempt was made to fix them here.
- **Lab verification was not run.** `lab/lab.sh up` fails with `lab: qemu-system-x86_64 not found`; this is an arm64 macOS host with no QEMU, `qemu-img` or `sha256sum`, and the lab image is amd64-only under software emulation. The user chose to skip the host install, so there is no live evidence for this branch. The existing `TestLabM1` secret-rotation assertions and the new offline tests remain the only coverage until someone runs it on a Linux host.

### Limits

- The revert recreation is unit-verified only, against the fake runner. It has not run against Docker or Compose.
- `restoredTools` uses `bk.changed`, which only covers tools present in the payload. A tool dropped from the stack keeps its old secret files; this pre-dates the change and is not addressed here.
- The teardown-on-restoration-failure path is exercised by a deliberately broken secrets directory in the unit test, not by a real I/O failure on a server.
- No external vulnerability or secret scanner was run. Security review of this diff: secret values still never enter argv, logs, state or errors; recreation adds only tool names from a validated manifest; the project scope stays `-p olympus` (A11).

## OLY-63 · Post-install hooks · 2026-11-22

- Each version 1 manifest tool can carry the recipe's literal `post_install` argv. Under the activation lock, the activator runs pending hooks via Compose after readiness and before confirmation. Hook errors reuse the revert path. Hook output is discarded.
- [ADR 0052](../../ADR.md#0052-record-post-install-completion-by-stack-tool-name) amends ADR 0027. Completion lives at `/var/lib/olympus/post-install/<tool>` and survives rollback, GC, and removal and re-addition under the same stack name. Full data destruction clears it. A crash between hook success and recording completion can cause a retry.
- Red before implementation: `go test ./internal/eval ./internal/activate -run TestPostInstall -count=1` failed for missing manifest argv, first execution, repeat suppression, and hook failure rollback. The package suites passed after the fix. Full Go and race suites passed with loopback sockets enabled, after the sandbox denied local HTTP and SSH listeners. Build, vet, formatting and diff lint passed. The lint check initially flagged the direct Compose subprocess and then passed with a documented G204 exception for the scoped argv call.
- Extended `TestLabM1` passed on a reset Ubuntu 24.04 VM (125.79 s initially, 107.80 s on the final run). It observed the marker inside the first container, unchanged after a no-op re-apply, no rerun after container replacement and explicit rollback, and exit 3 with the prior current generation after a failing hook. The existing M1 lifecycle and sentinel checks also passed.

### Orchestrator review of OLY-63 (2026-11-22)

Reviewed the diff against A1, A2, A8 and A11: the hook argv runs through `docker compose exec -T --interactive=false -- <tool>` inside the tool's service, output is discarded, and the completion marker is a 0600 file under the server root, written under the activation lock. Merged `development` (OLY-64's `clearConfirm` handling) without conflict in code. On the merged branch the full offline set passes (build, vet, test, race, gofmt, lint 0 issues), and `TestLabM1` passes on a fresh Ubuntu 24.04 lab VM in 96.5 s with all four hook checks: marker present after first apply, unchanged on no-op re-apply, kept across replacement and rollback, and a failing hook rolls back.

## OLY-67 · Secret rotation and rollback · 2026-11-22

- Selective Compose recreation follows the selected tools' init dependencies on forward apply and automatic revert. Project teardown removes orphans while retaining volumes. [ADR 0057](../../ADR.md#0057-preserve-init-order-during-secret-rotation) amends ADR 0043.
- Both confirmation-cleanup tests assert `RolledBackError` and verify that `current` still points to the generation active before the operation.
- Red before the fix: `TestComposeLifecycleArguments` found `--no-deps` on recreation and no `--remove-orphans` on teardown. On a fresh Ubuntu 24.04 QEMU VM, `TestLabSecretRotationInit` found nginx serving the rejected config after rollback (CLI exit 3) and serving the previous config after a successful forward apply (exit 0). The writable file on disk already matched in both cases.
- Green after the fix: `TestLabSecretRotationInit` passed in 108.18 s on a reset VM, checking both on-disk and loaded config, current link preservation and credential delivery. Package tests, build, vet, full test and race suites, formatting, and both whole-tree lint modes passed. The full Go suites required loopback socket access outside the sandbox.
- `TestLabM1` passed in 163.47 s on another reset VM. It verified selective recreation, explicit and automatic rollback, orphan cleanup, preservation of volumes and unrelated Docker resources, 0600 secret files, and no sentinel leaks. Restore failure itself uses unit-level fault injection. The lab was shut down.

### Orchestrator review of OLY-67 (2026-11-22)

Checked that dropping `--no-deps` from `Recreate` only pulls in the tool's own `-init` service: the evaluator emits no other `depends_on`. After merging `development`, the full offline set and whole-tree lint pass. On fresh Ubuntu 24.04 VMs `TestLabSecretRotationInit` passes in 127.2 s (it failed before the fix: the rolled-back nginx served the rejected config) and `TestLabM1` in 148.8 s.

## Issue #88: parallel builds and probes, fail-fast health (2026-12-25)

- `Compose.Build` still inspects each distinct image, then passes every missing service to one `docker compose build --build-arg SOURCE_DATE_EPOCH=0 <services...>`. With nothing missing it runs no build, because a bare `build` would rebuild everything.
- `healthy` validates every check before starting any. The first failure cancels the others, and it returns only after they have stopped. The error now names that one tool rather than every failing tool.
- `status` loads the manifest's checks once and probes running tools concurrently, each limited to 5 seconds. Output stays in tool-name order.
- `TestHealthyRejectsInvalidSpecsBeforeChecking`, `TestHealthyCancelsSiblingsOnFirstFailure`, `TestToolStatusProbesConcurrently` and the extended `TestBuildDeduplicatesImagesAndReusesExisting` pass, also under the race detector. No real Docker build or QEMU lab run was made; the coordinator will run the lab after merge.
- No ADR: [TRD 8.5](../../TRD.md#85-health-checks) records the fail-fast behavior. Full validation is recorded in [deploy.md](deploy.md).

## 2026-12-25 — Edge-case gaps from the QEMU QA pass

- Login warning: `plan` and the `apply` preview warn when a recipe takes a provider key (a secret delivered as `*_API_KEY`) and the stack gives none. No schema change. [ADR 0065](../../ADR.md#0065-treat-api-key-secrets-as-the-provider-login) records the naming rule and its limits.
- Rollback: the activator collects every missing store entry with its tool name before it changes anything. The detached unit returns only an exit code, so after a failed rollback the CLI runs the activator's read-only `rollback --server -check` and prints the names. Missing generation entries, manifests and Compose files are covered too.
- Destroy: without `--delete-data`, the activator returns the volumes labelled for the `olympus` project (A11), sorted. A failed listing does not turn a finished destroy into a failure.
- Disk full: #99 keeps the disk reason in the activator log, but the generic exit code still hid it from the operator. The activator now marks pull and build failures caused by a full disk and exits 7 internally; the CLI prints the reason and still exits 3. No other Docker output is passed on (A1).
- Tests: `TestRollbackNamesMissingStoreEntries`, `TestCheckRollbackWithoutPrevious`, `TestProjectVolumes`, `TestDiskFullKeepsCurrent`, `TestLoginWarnings`, `TestLoginWarningsSkipRecipesWithoutAProviderKey`, `TestDiskFullReachesTheOperator`, `TestDestroyedMessage`, `TestDestroyReturnsKeptVolumes`, `TestCheckRollback`, and exit code 7 in `TestActivateFreshConnectionAndExitCodes`. Undoing the disk detection, the missing-manifest handling or the volume sort made the matching tests fail.
- macOS arm64, Go 1.27.3: build, vet (also with the `lab` tag), formatting, links and tracker JSON passed. After rebasing onto #98 and #99, `go test ./...` and `go test -race -short ./...` passed in full. `Destroy` now shares the volume listing.
- Not run: `golangci-lint` is not installed on this host, and there is no QEMU, so nothing ran against a real server or Docker. `TestLabM1` now also checks the volume names printed by `destroy`, but that check has only been compiled.
