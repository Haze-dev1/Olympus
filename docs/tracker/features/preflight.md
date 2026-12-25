# Apply preflight

- **Status:** Done; verified offline and on QEMU lab VM
- **Updated:** 2026-11-22
- **Milestone:** M1

`plan` and `apply` stop before any server mutation when the server cannot run the
stack: unsupported OS, unsupported architecture or an image without the server's
architecture, less than 1 GiB free disk, or a declared port already in use. Less
than 5 GiB free disk and less memory than a recipe's `resources.min_ram` warn and
are covered by the normal apply confirmation. The server's own current
generation never conflicts with its published ports. See
[ADR 0044](../../ADR.md#0044-preflight-the-server-before-plan-and-apply),
[TRD 7.2](../../TRD.md#72-server-preparation) and
[edgecases/apply.md](../../edgecases/apply.md).

## Evidence, 2026-11-05

- `internal/deploy/preflight.go`: read-only checks built only from argument
  lists, run after SSH/privilege checks and before `ReadCurrent` or
  `PrepareServer`. OS via `/etc/os-release`, architecture via `uname -m`,
  memory via `/proc/meminfo`, disk via `df -kP /var/lib`, listeners via
  `ss -ltnp`, and the current generation's own published ports via
  `docker ps --filter label=com.docker.compose.project=olympus`. Remote process
  names and addresses are stripped of control characters before they reach a
  message. All problems are reported together as `preflight failed:` with exit 1.
- `internal/lock`: `update` and a lock-creating `check` record the resolved
  index's sorted, de-duplicated `os/architecture` pairs as `platforms` on each
  lock tool; the field is optional and validated. Since release-review finding 7
  (2026-11-22), `update` also fetches and digest-verifies the index for a
  digest-pinned reference so it records platforms there too.
- `internal/recipe`: `resources.min_ram` must parse as a size (`4GB`,
  `512MiB`); malformed values fail recipe validation instead of being ignored.
- `internal/cli`: `preflightRequest` maps tool ports (and their public flag),
  recipe minimum memory, images and locked platforms into the request; warnings
  print after the plan diff and before the apply prompt.
- Tests added: `TestPreflightPassesHealthyServer`,
  `TestPreflightRejectsUnsupportedOS`, `TestPreflightRejectsUnsupportedArchitecture`,
  `TestPreflightChecksLockedPlatforms`, `TestPreflightWarnsWithoutPlatformRecord`,
  `TestPreflightWarnsForLowMemory`, `TestPreflightDiskThresholds`,
  `TestPreflightPortConflicts` (including own-project and foreign-container
  ports), `TestPreflightSanitizesRemoteText`, `TestPreflightPublicPortConflict`,
  `TestPreflightSkipsUnreadableMeasurements`, `TestPreflightRequestUsesStackAndRecipes`,
  `TestParseSize`, `TestParseSizeRejectsBadValues`, recipe `min_ram` validation
  cases, lock platform canonicalisation/rejection cases, and resolver platform
  extraction with an ignored `unknown/unknown` attestation.
- `go build -o /tmp/olym ./cmd/olym/`, `go vet ./...` and `gofmt -l .` were
  clean. `go test ./internal/deploy/ ./internal/lock/ ./internal/recipe/` passed
  apart from the pre-existing failures listed below.
- Full `go test ./...` still fails only in the same tests that fail at
  `origin/development` (`5b2e052`), confirmed by stashing this change and rerunning:
  `internal/cli` `TestCatalogCommands`, `TestOfflineCommands`,
  `TestBuildReplacesDefaultOutputAfterStackChange`; `internal/deploy`
  `TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`,
  `TestToolEntryReuseAndVerification`; `internal/eval` `TestCopiedSkillsPruned`;
  `internal/generation` `TestReplacementIsCompleteAndFailedStagingPreservesOutput`,
  `TestReplacementDoesNotFollowOldOutputSymlinks`. They are host-specific
  sandbox/build failures unrelated to this change and were not "fixed" here.
- **Lab verification: not run.** `lab/lab.sh` needs QEMU, `qemu-img` and
  `sha256sum`, which are absent on this arm64 macOS host, and the lab image is
  amd64 under emulation. The user chose to skip installing them, as for OLY-30.
  Therefore the real `ss`, `df`, `/proc/meminfo`, Docker label and prompt output
  on a live server are unverified; only the fake-transport tests above cover
  them.
- New tests exercise a new entry point, so there is no red-before revision to
  compare against. The lock field and resolver changes do run against existing
  tests, which were updated alongside them.

## Finding 7 follow-up, 2026-11-22

The missing-platforms warning now has an actionable remedy: `olym update` fetches the index for digest-pinned images and verifies its bytes against the pinned digest before writing platforms. `plan` and `apply` still make no registry call for this check. [ADR 0061](../../ADR.md#0061-resolve-platforms-for-digest-pinned-images-on-update) amends 0044; red-before evidence is in [catalog-lock.md](catalog-lock.md). No lab run for this follow-up.

## Limits

- Public ports are checked, but public-port builds are still rejected by the
  evaluator, so that path cannot reach `apply` yet.
- Memory is compared against `MemTotal`, not currently available memory. Since
  issue #89 (2026-12-25, [ADR 0066](../../ADR.md#0066-harden-init-writes-gc-lifecycle-secret-mappings-preflight-and-recipe-defaults)),
  `Preflight` checks both per-tool `min_ram` and the combined sum across all
  tools (emitting a combined RAM warning when 2+ tools exceed `MemTotal`).
  Verified offline with `TestPreflightWarnsForCombinedLowMemory` under `-race`.
- Missing `ss` or Docker degrades the port check to a warning; a hand-edited lock
  can claim platforms the image does not have, and the pull remains the real
  check.
- No registry, network or pull verification happens in the preflight.
- Security: the preflight adds no secret handling, prints no remote stderr and
  writes nothing on the server (A1, A2, A11). No dependency was added. No
  external scanner or independent review ran.

## Release review fix: loopback conflict checks (Finding 4), 2026-11-22

OLY-70 fixes finding 4 in `internal/deploy/preflight.go`: `conflictsWithLoopback` previously treated any `127.x` address or `[::1]` as blocking a bind to `127.0.0.1`. Linux allows these addresses to bind side by side on loopback. `conflictsWithLoopback` now checks only the exact address (`127.0.0.1`), IPv4 wildcards (`0.0.0.0`, `*`, `""`), and dual-stack IPv6 wildcard (`[::]`). Distinct loopback addresses like `127.0.0.2` and `[::1]` do not conflict.

Evidence:
- Unit test: Added table-driven test `TestConflictsWithLoopback` in `internal/deploy/preflight_test.go`. Failed before fix on `[::1]:8080`, `127.0.0.2:8080`, and `127.0.0.53:53` (returned true instead of false); passes with fix.
- Live lab verification: Started HTTP listeners on `[::1]:9876` and `127.0.0.2:9876` simultaneously on the Ubuntu 24.04 QEMU lab VM (`.lab/`, SSH port 2272). `olym plan` for a stack with private port 9876 successfully passed preflight. Tested positive conflict detection by starting a listener on `127.0.0.1:9876` (preflight failed with `web: port 9876 is already in use (process python3 listening on 127.0.0.1:9876)`) and on `0.0.0.0:9876` (preflight failed with `web: port 9876 is already in use (process python3 listening on 0.0.0.0:9876)`).
- No new ADR: adheres to ADR 0044 and TRD 7.2.


### Orchestrator review of OLY-70 (2026-11-22)

Added the IPv4-mapped `::ffff:127.0.0.1` listener as a conflict (a v6 socket bound there blocks 127.0.0.1) with a test case. Checked that untagged release-script builds (`0.1.0-dev+<sha>`) no longer equal `DevelopmentVersion`, so they are held to their embedded checksums (A12 unchanged or stricter). After merging `development`, the full offline set and whole-tree lint pass; `TestLabDeploy` passes in 135.8 s and `TestLabM1` in 150.4 s on fresh Ubuntu 24.04 VMs.
