# Release pipeline

- **Status:** Done offline (least-privilege two-job release workflow and script verified locally; tag/release not pushed)
- **Updated:** 2026-12-25
- **Milestone:** M1

Cross-compiles the Olympus CLI (`darwin/amd64`, `darwin/arm64`, `linux/amd64`, `linux/arm64`) and the Linux activator (`linux/amd64`, `linux/arm64`), publishes `SHA256SUMS`, and validates the Linux activator against embedded release checksums before executing it on the target server (rule A12). Release workflow runs via GitHub Actions (`.github/workflows/release.yml`) and `scripts/build-release.sh`. See [ADR 0048](../../ADR.md#0048-cross-compile-release-binaries-and-verify-activator-checksum-against-release-build) and [TRD section 13](../../TRD.md#13-build-and-release).

## Evidence, 2026-11-06

- `scripts/build-release.sh`: Builds Linux activator binaries (`amd64`, `arm64`), calculates their SHA-256 digests, and cross-compiles the CLI binaries (`darwin/amd64`, `darwin/arm64`, `linux/amd64`, `linux/arm64`) embedding the activator digests via `-ldflags` (`ReleaseChecksumLinuxAmd64`, `ReleaseChecksumLinuxArm64`). Packages `.tar.gz` release archives and generates `SHA256SUMS`.
- `.github/workflows/release.yml`: Tag-triggered release workflow on `v*` using official GitHub actions (`actions/checkout@v4`, `actions/setup-go@v5`) and `gh release create`.
- `internal/deploy/deploy.go`: `UploadActivator` calculates the local binary's SHA-256 digest and verifies it matches `c.ExpectedReleaseChecksum(arch)`. Mismatches fail closed with `deploy: activator checksum does not match release build` before any server upload or execution.
- `internal/deploy/commands.go`: `VerifyActivator` checks the server's binary matches the expected release checksum for read-only commands (`status`, `rollback`, `gc`, `destroy`).
- `internal/cli/commands.go`: Development server commands print a visible warning when release checksum verification is unavailable.
- `internal/deploy/release_test.go`: Tests matching and mismatched release checksum validation on `UploadActivator` and `VerifyActivator`, and package-level `ExpectedChecksum` lookup.
- `docs/install.md` and `docs/release.md`: Complete installation, verification, and tag-release instructions.
- Verification commands:
  - `gofmt -l .`: clean
  - `go vet ./...`: clean
  - `go build -o /tmp/olym ./cmd/olym/`: clean
  - `TMPDIR=/private/tmp/olym-oc go test ./internal/deploy/...`: passed new unit tests
  - `scripts/build-release.sh 0.1.0-test`: successfully produced all 4 CLI binaries, 2 activator binaries, 6 `.tar.gz` archives, and `SHA256SUMS`.
- **Not verified:**
  - Pushing git tags or creating live GitHub releases (per explicit instructions: do NOT create tags, releases, or signing keys, and do not push tags).
  - QEMU lab VM tests (no QEMU on host).

## Review fixes, 2026-11-06

- Amended ADR 0048: release archives bundle both Linux activators; clients select the server architecture and reject release builds missing checksums. Development builds warn. The linker can now set the version, and workflow actions are pinned to verified commit SHAs.
- `go build`, `go vet`, and `gofmt -l .` passed. `go test ./...` failed on the three reported macOS baseline cases: `TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`, and `TestToolEntryReuseAndVerification`. The second briefly failed at the new release checksum guard because its fixture used version `test` without a checksum, which would also fail on Linux; at merge review its client was given the binary's release checksum, so on macOS it again fails only for the known non-ELF reason. Focused release tests passed. The 9.9.9 release build reported version 9.9.9; a test using the built amd64 activator and embedded digest accepted it and rejected a modified copy. An initial modification damaged ELF metadata and was rejected earlier; the final test altered a payload byte and reached the checksum rejection. No QEMU lab, actual server deployment, or live release was run.

## Release provenance, 2026-11-06

OLY-59 configures the official `actions/attest-build-provenance` action, pinned to the commit behind v3, for every archive and `SHA256SUMS`; the release job requests only contents, OIDC and attestation write permissions. Install and release instructions describe `gh attestation verify`. ADR 0048 was amended. No release or tag was created, so live attestation and verification remain untested. Build and vet passed, gofmt printed nothing, documentation links and tracker JSON validated. Full tests failed only the known macOS deploy cases: `TestUploadGeneration`, `TestUploadActivatorVersionAndPublication`, and `TestToolEntryReuseAndVerification`. No QEMU lab was available.

## Development activator opt-in, 2026-11-08

OLY-61 (security finding F3) closes the development-build bypass. `checkReleaseChecksum` in `internal/deploy/deploy.go` now requires `Client.UnsafeDevActivator` when the CLI is `0.1.0-dev` and the server architecture has no embedded release checksum; `UploadActivator` and `VerifyActivator` both call it before upload or execution. The CLI flag is `-unsafe-dev-activator`. Release builds are unchanged: missing embedded checksums still fail closed and mismatches still reject. The tagged lab tests pass the flag (or set the field) because they build development activators. ADR 0049 amends ADR 0048.

Verification: the new `TestDevelopmentActivatorRequiresExplicitOptIn` failed on the previous code for both upload and verify, and passes with the guard plus opt-in cases. Build/vet/gofmt and the full test run are recorded in the OLY-61 PR. No lab VM or live release was run.

## Release review fix: development-build warning and untagged release script builds (Finding 8), 2026-11-22

OLY-70 fixes finding 8:
- `internal/cli/commands.go`: `warnDevActivator` suppresses the development-build warning when `-unsafe-dev-activator` is already passed, when embedded release checksums are present (`ReleaseChecksumLinuxAmd64`/`ReleaseChecksumLinuxArm64`), or when running a release build.
- `scripts/build-release.sh`: untagged release-script builds now generate a distinguishable version `0.1.0-dev+<shortsha>` (e.g. `0.1.0-dev+6378475`) instead of bare `0.1.0-dev`, preserving embedded checksum verification without unnecessary warnings.
- Added unit test `TestWarnDevActivator` in `internal/cli/commands_test.go` verifying warning suppression across dev, flagged, embedded-checksum, untagged, and release build configurations.
- Verified on QEMU lab VM that `-unsafe-dev-activator` suppresses the warning during live server operations (`olym plan`).
- Rule A12 enforcement remains unchanged. No new ADR: adheres to ADR 0048 and ADR 0049.

## Least-privilege release workflow hardening and docs audit, 2026-12-25

- `.github/workflows/release.yml`: Split untrusted tests and cross-compilation from attestation and release publishing (issue #89 follow-up):
  - `build` (`permissions: contents: read`, `go-version-file: go.mod`): checks out the repo with `persist-credentials: false`, runs `go test ./...`, executes `./scripts/build-release.sh "${VERSION}"`, verifies `SHA256SUMS`, runs `OLYM_TEST_RELEASE_BUNDLE=1` `TestReleaseBundle` in an isolated temp directory outside `dist/`, emits the SHA-256 of `dist/SHA256SUMS` as a job output, and uploads `dist/` via `actions/upload-artifact` (`cf430e030ddbb5b0abf93d22962f4752f3646cd9`, v7.0.2). No release-publish or OIDC signing tokens are in scope during testing or compilation.
  - `publish` (`needs: build`, `permissions: contents: write, id-token: write, attestations: write`, no repository checkout): downloads `release-dist` via `actions/download-artifact` (`9000827ccba6bdab643e8b6fd33ac0654aef8333`, v8.0.2, `digest-mismatch: error`), validates `EXPECTED_SUMS_SHA` format (`^[0-9a-f]{64}$`), verifies `SHA256SUMS` against `EXPECTED_SUMS_SHA`, verifies every listed asset via `sha256sum -c SHA256SUMS`, verifies `dist/` contains no extra or missing files, attests `dist/*` via `actions/attest-build-provenance` (`4d101475d8b20a2381f78447822ac1eab6504dd8`, v4.2.2), and publishes with `gh release create --repo "${GITHUB_REPOSITORY}" --verify-tag`.
  - Every `uses:` action in `.github/workflows/release.yml` is pinned by full 40-character commit SHA.
- `scripts/build-release.sh`: Audited and verified end-to-end against `origin/development` (`3bd6b10`); no bugs found.
- Release, install, and usage docs updated (`docs/release.md`, `docs/install.md`, `README.md`, `docs/usage/commands.md`, `docs/usage/stack-reference.md`, `docs/specs/stack-file.md`) to match the two-job release workflow, `plan -unsafe-dev-activator`, `olym version`, `status --json` (`tools`, `interrupted_activation`, `recovery_required`), and the `.env`-only secret contract (PR #92).
- **ADR review:** No new ADR warranted; workflow job separation and documentation updates preserve ADR 0048, ADR 0049, and ADR 0064 without changing architecture, artifact formats, or durable product behavior.
- **Verification evidence (2026-12-25 on `3bd6b10`, macOS arm64 host):**
  - `DIST_DIR=<temp> ./scripts/build-release.sh 0.1.0-verify`: built all 4 CLI binaries, 2 Linux activator binaries, 6 `.tar.gz` archives, and `SHA256SUMS`; built `olym_darwin_arm64 version` printed `0.1.0-verify`; tarballs verified to contain `olym` + both Linux activators (and `olym-activator` in activator archives); temp directory removed after verification.
  - `shasum -a 256 -c SHA256SUMS`: all 12 entries `OK`.
  - `OLYM_TEST_RELEASE_BUNDLE=1 ./deploy.test -test.run '^TestReleaseBundle$' -test.v` (with `ReleaseChecksumLinuxAmd64` and `ReleaseChecksumLinuxArm64` injected from `SHA256SUMS`): `PASS` (`bundled activator accepted; modified activator rejected`).
  - Simulated `publish` manifest and SHA-256 verification against `dist/`: `OK`.
  - `.github/workflows/release.yml` YAML parse + job permission + 40-char SHA-pin assertions: `OK`.
  - `go test ./internal/cli -run '^TestExamples$'`: `PASS` (all 12 examples).
  - `python3 scripts/check-links.py`: `Checked Markdown links in 72 files: all resolve`.
  - `python3 -m json.tool docs/tracker/progress.json > /dev/null`: `OK`.
  - `gofmt -l .`: empty (clean).
- **Not verified:** Pushing a live `v*` tag or running the GitHub Actions `release.yml` workflow and `actions/attest-build-provenance` / `gh release create` on GitHub.

## D4 — Untagged activator uploads (2026-12-25)

Untagged builds now use `0.1.0-dev-<shortsha>`. The hyphen keeps the commit in a single prerelease identifier and fits the existing activator filename check. Tagged versions, the plain development build and A12 checks are unchanged. Reviewed ADRs 0048 and 0049. No new ADR is needed because the release policy and artifact layout are unchanged.

Built `0.1.0-dev-8f1041d` automatically and `0.1.0` via an explicit version on macOS arm64. All 12 manifest entries per build verified. `TestReleaseBundle` read each built CLI's version, accepted both Linux activators and rejected both modified copies by checksum. An initial test mutation broke ELF parsing, so the test now appends a byte to isolate the checksum check. No tag was published and no live upload was attempted.
