# Deploy

- Status: Done for the requested package and server command scope.
- Milestone: M1.
- Scope: client package and server activate/confirm commands, without an apply command.

## Implementation

`internal/deploy` reuses `remote` argument-list SSH commands and Docker install steps. OS validation precedes mutation; non-root preparation requires `sudo -n`. The server root and transfer directories are root-owned 0700. Generation uploads validate the canonical manifest identity and declared tool file hashes, transfer a regular-file-only tar on stdin, verify all files remotely, and rename only after verification. Existing entries are reused only if they verify. Failed stages are removed when the connection remains usable; a disconnected upload can leave only an unpublished `.incoming` directory.

Activator uploads validate Linux ELF architecture, stage mode 0755, compare remote SHA256 to the local bytes before running `version`, require an exact version match, publish and update the stable symlink. Activation rechecks checksum and version. Payloads match the activator JSON format and travel exclusively on stdin to its PayloadPath at mode 0600. Secret-bearing remote output and errors are discarded. Named file secrets are checked against manifest declarations; the caller still supplies the recipe-derived environment mapping because the manifest does not describe that mapping.

Activation uses a unique detached systemd service, retains the exit result with `RemainAfterExit`, polls awaiting-confirm, rejects a pre-existing nonce and confirms through a fresh SSH connection. It observes exit codes 0, 1, 3 and 4, including failures before state is written. Successful and failed services are cleaned after their result is observed. Failed reconnection permits automatic rollback while the original connection continues monitoring.

`internal/cli/server.go` implements root-only activate/confirm and a version query. The dispatch change is one early branch. It uses the real Compose runner and Checker, with a temporary empty HealthSource because this branch's generation manifest does not yet contain health data. Container output is suppressed before the activator can log an error. `remote.Config.HostKeyAlgorithms` permits the lab to select its pinned Ed25519 key without weakening host-key verification.

## Decisions and remaining work

[ADR 0029](../../ADR.md#0029-verify-deployment-uploads-and-retain-the-activation-result) records verified transfers and retained transient service results. No changes to internal/plan, internal/eval or internal/generation, and no new dependencies.

Follow up when manifest health lands: replace emptyHealth with a manifest-backed source for activation and rollback. Release checksums remain local-file verification as explicitly scoped. No apply command, release downloading, fingerprints, secret-change recreation or container-user chown was added. The existing fixed secrets payload path requires serialization by the eventual apply caller; concurrent payload uploads are not protected by the activator's lock. Disconnected uploads and completed transient units can require later cleanup. Existing corrupted immutable entries are refused rather than overwritten.

## Verification

- Go 1.27.2.
- Package unit tests pass. Fake commands cover unsupported OS, missing sudo, installed/missing Docker, successful upload and verified reuse, checksum failure with no published entry or staging residue, manifest disagreement, binary checksum/version rejection, publication after verification, secret stdin/mode/error safety, undeclared secrets, fresh connection, cleanup and exit mappings.
- Final `go build -o /tmp/olym ./cmd/olym/`, `go vet ./...` and `go test ./...` passed; `gofmt -l .` printed nothing. Tests used an explicit /tmp Go cache. The initial sandbox attempt hit the read-only default cache and localhost listener restrictions; subsequent full tests ran outside the sandbox with the explicit cache.
- Lab reset uses `/home/haze/Projects/Olympus/lab/lab.sh`; key, known_hosts and XDG cache are explicit, with no developer SSH/cache fallback. The first attempt correctly refused host-key negotiation against a different key type; selecting the pinned Ed25519 algorithm resolved it. The next attempt installed Docker and activated/confirmed a generation but exposed systemd unloading the successful unit before result polling. Added result retention and cleanup. The fresh rerun passed in 104.389 seconds: Docker/Compose installed, pinned BusyBox generation uploaded, activated and confirmed through a new SSH connection, current resolved to it, and a second activation with a simulated reconnect failure rolled back autonomously after its confirmation timeout. The client observed exit 3 and current still resolved to the first generation. The canonical lab VM was shut down after verification.
- Every relative Markdown link and anchor in docs resolved; tracker JSON parsed successfully. `git diff --check` passed. The lab-tag test skips without OLYMPUS_LAB=1 as required. No real VPS, arm64 or macOS run, no manifest health readiness checks and no external security scan.

## Security

A1: secret payload only on stdin, remote output discarded; server Compose errors omit container output. A2: every remote operation uses argv through remote.Run. A5: 0600 payload and inherited per-tool secret enforcement; environment mapping and container-user chown remain caller/activator limitations. A6: both SSH connections verify host keys. A11: deployment state stays under /var/lib/olympus and Compose stays in project olympus; the explicitly requested Docker bootstrap additionally modifies system apt/Docker configuration. A12: local file checksum and version checked before activation; embedded release trust is deferred as requested. No external security scan was run.

## Merge into development (2026-10-20)

- End-to-end lab test re-run by the reviewer on a reset lab VM: `OLYMPUS_LAB=1 go test -tags lab ./internal/deploy -run TestLabDeploy` passed in 101 s. Docker and Compose were installed through sudo; a generation was uploaded, activated and confirmed, and `current` was verified; a second, unconfirmed activation rolled back by itself.
- Merged `development` (plan and manifest health, ADR 0028). The server commands now load health checks from `store/gen-<id>/manifest.json`, replacing the empty health source.
- `RollbackFailedError` now maps to exit code 5 on the server and in `deploy.Activate`, documented in TRD 10.1.

## Per-tool entries, 2026-10-20

ADR 0030 changes upload layout: validate every declared config hash, upload and verify each `store/<tool hash>/files/...` entry independently, reuse only verified entries, then publish the generation's Compose and manifest. A regression test uploads two generations sharing one tool entry and refuses reuse after tampering. No live lab evidence for this contract yet; the full M1 cycle remains pending.

## M1 integration, 2026-10-20

Apply and rollback now share the detached start and fresh-SSH confirmation protocol. Each deployment has a unique payload and request id; current-id validation runs under the server lock. Shared connection setup, repeated sudo detection, status verification and safe exit-status propagation are tested. Full CLI lab cycles include fresh Docker bootstrap, verified tool-entry reuse, no-op reapply, concurrent apply and cleanup. See core-plan-apply.md for exact results, failures and release trust limits.

Final M1 evidence: source-complete `TestLabM1` passed in 77.902 s on a reset Ubuntu VM, 2026-10-20. Build, vet, full unit suite and formatting passed; see [core-plan-apply.md](core-plan-apply.md) for failures, exact commands and release limits.

## Development activator opt-in, 2026-11-08

OLY-61 fixes security finding F3. `checkReleaseChecksum` refuses an activator when a development build has no release checksum for the server architecture, unless `Client.UnsafeDevActivator` is set; the CLI exposes that as `-unsafe-dev-activator`. Both `UploadActivator` and `VerifyActivator` call the guard, so an unsigned development activator can no longer be uploaded or run by accident. Release builds still fail closed on a missing checksum and reject a mismatch. ADR 0049 amends ADR 0048. The tagged deploy lab test sets the field directly; the CLI lab tests pass the flag. Red-before evidence and offline test results are recorded in [security-review.md](security-review.md). Lab and server runs were not performed (no QEMU on this host).

## OLY-68 store readability and init hardening, 2026-11-22

Release-review findings 1 and 9. ADR 0058 amends 0030 and 0055. Deploy publishes rendered non-secret files as 0644 under 0755 tool entry directories. The Olympus root and store stay root-owned 0700, and secret files remain 0600 outside the store. A change to tool identity publishes new entries without mutating older generations. Init copies files under the tool's effective user and shares its no-new-privileges and seccomp options.

The deploy regression test failed before the fix on the entry directory and file modes. The evaluation test failed on missing init security options and metadata-preserving copies. Both passed after the fix. Build, vet, the full unit and race suites, formatting, and lint with and without the `lab` tag passed. The full unit suite was retried with loopback sockets enabled. `TestLabM1` passed in 243.63 s on the fresh Ubuntu 24.04 amd64 QEMU guest. A single-tool OpenClaw fixture with a read-only actual app config reached init but rolled back when OpenClaw tried to replace its config. A corrected fixture uses init for that file and separately binds a probe config read-only.

The corrected OpenClaw apply and status passed with the pinned image. UID 1000 read the 0644 mounted skill and config probe, read the actual app config, and owned the 0644 writable copy. Init exited zero with no-new-privileges. Store and Olympus root were 0700, secret files were 0600, the port was loopback-only, and sentinel scans were clean. A second apply was a no-op and destroy passed. Seccomp inheritance was verified in rendered Compose. Pre-fix rollback generations retain their original behavior.

### Orchestrator review of OLY-68 (2026-11-22)

Renumbered the ADR to 0058 (0057 went to OLY-67). Codex's first OpenClaw run failed with `EBUSY` only because its lab-only recipe override mounted `openclaw.json` read-only; the real `recipes/openclaw` has no such template. Live check of the real recipe on fresh Ubuntu 24.04 VMs with one mounted skill: on `development`, uid 1000 got `Permission denied` reading `/home/node/.openclaw/skills/deploy-checklist/SKILL.md` while the tool reported healthy; with this branch the read succeeds. Both runs kept `/var/lib/olympus` and the store `root 0700` and every secret file `0600`, and no sentinel appeared in the apply output. After merging `development` (OLY-67), the full offline set and whole-tree lint pass, `TestLabM1` passes in 167.2 s and `TestLabSecretRotationInit` in 87.9 s.

## Issue #84 — detached transition resilience (2026-12-24)

- Added `LoadState` to the systemd status query. `not-found` and `inactive/dead` units now terminate promptly after consulting `state.json` for the matching request; confirmed and rollback terminal states map to existing results, while unfinished or mismatched state returns an error.
- Fresh-SSH reconnect and `confirm` failures retry on the normal poll interval while the request-bound awaiting state remains before its deadline. A created connection is closed after each confirm attempt; all remote commands remain discrete argv (A2), and activator checksum/version verification remains in place (A12).
- Added table-driven unit coverage for both disappearance signals and both reconnect/confirm transient failure paths. `go test ./internal/deploy/...` passed. Full validation passed: build, vet, `go test ./...`, `go test -race -short ./...`, clean `gofmt -l .`, `golangci-lint run ./...` (0 issues), `python3 scripts/check-links.py` (72 files), and tracker JSON validation. QEMU lab was intentionally not run; the coordinator will run it after merge. No ADR: this fixes edge cases in the existing ADR 0017 protocol without changing architecture or durable behavior.

## Issue #88: fewer SSH sessions and activator uploads (2026-12-25)

- `UploadActivator` runs `VerifyActivator` first and transfers the binary only if the server's `olym-<version>` fails the checksum or version check. The expected digest is the release checksum, or the SHA-256 of the local build for a development client with `-unsafe-dev-activator`, so a rebuilt development activator is uploaded again. The `bin/olym` link is refreshed either way. `transition` still re-verifies before running (A12).
- `remote.SHA256Sums` hashes files in batches of at most 30 KiB of quoted command (sshd passes the command to the shell as one argument, capped at 128 KiB by Linux). It matches digests by file name, understands `sha256sum`'s escaped names, and fails if a digest is missing without an error status. `deploy.verifyFiles` and `plan.ReadCurrent` use it; `plan` probes only the files left out to tell a deleted file (drift) from an unreadable one.
- A new store entry is hashed once in staging. `mv -T -n -v` must report `renamed`; any other output (another run published first, a translated message, a cross-filesystem copy) hashes the destination. Changed entries are still refused (ADR 0063).
- OS, architecture and privilege are read once per `Client`. `plan.ReadCurrent` keeps its own `sudo id -u` probe, because a failing sudo exits 1 and would otherwise look like an empty server.
- Activation polls after 200, 400, 800 and then 1000 ms, and returns to 200 ms once the server awaits confirmation. The delay never exceeds a tenth of `confirm_timeout` (or 200 ms, if larger).
- Tests: `TestSHA256Sums`, `TestSHA256SumsSplitsLongCommands`, `TestUploadActivatorSkipsMatchingBinary`, `TestUploadEntryVerifiesInOneBatch`, `TestServerFactsAreReadOnce`, `TestActivatePollBackoff`, `TestReadCurrentHashesInOneBatch`.
- Three deploy tests failed on macOS before this change (`TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`, `TestToolEntryReuseAndVerification`) because they ran GNU-only options or needed an ELF test binary. The fakes now cover macOS and all three pass there. CI still skips them on macOS.
- Validation on macOS arm64, Go 1.27.3: build, vet (also with the `lab` tag), `go test ./...`, `go test -race -short ./...`, `gofmt -l .`, `scripts/check-links.py` and tracker JSON pass. Not run: `golangci-lint` (not installed; left to CI), GNU `mv` output on Linux (left to CI), and the QEMU lab (left to the coordinator). No latency was measured.
- No ADR: file formats, the activation protocol and the security rules are unchanged.

## 2026-12-25 — VPS diagnostics and recovery (#87)

- Deploy preserves command names through sudo and the apt environment wrapper. Bootstrap checks the dpkg architecture, waits up to 120 seconds on dpkg locks and tries systemd before reinstalling an existing Docker/Compose setup. Rollback, gc and destroy prepare private upload directories.
- The activation log records the lifecycle verb, exit failure and recognized Docker error phrases. Unknown stderr stays private because build and registry text can contain credentials. Exec and post-install output is discarded. Tests check mode 0600 and sentinel exclusion.
- With no readable current generation, destroy removes project-labelled containers and networks. Only explicit data deletion removes project volumes and can discard an unrecoverable journal with a damaged current generation. Tests cover a fresh host with and without Docker, retained data, broken manifests, interrupted activation and failed network cleanup.
- Catalog HTTP defaults to two minutes and reports oversized compressed archives for declared and chunked sizes. SSH sends keepalives every 30 seconds and closes a stalled transport after another 30 seconds. Loopback tests cover cancellation, negative replies and missing replies.
- No ADR change. These fixes preserve the one-project boundary, deployment protocol and file formats. No milestone status changed.
- macOS arm64, Go 1.27.3. Build, vet and formatting passed. Full tests and the short race suite failed only in TestUploadGeneration (mv), TestToolEntryReuseAndVerification (chmod) and TestUploadActivatorVersionAndPublication (Mach-O instead of Linux ELF). All three reproduced on 3bd6b10 using a Go overlay. An initial overlay had duplicate filenames and was corrected. An intermediate AsType compile error was fixed. The short race suite passed excluding those three tests. Local golangci-lint was unavailable. QEMU and live VPS verification deferred to the coordinator.
- Documentation links resolved in all 72 files. Tracker JSON and git diff whitespace checks passed.
