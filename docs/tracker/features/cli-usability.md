# CLI usability

- Status: done
- Updated: 2026-12-25
- Scope: existing client help, first-run guidance, option errors, progress output, operational status handoff, confirmation wording, and onboarding docs.

## Audit and changes

Traced `run`, `interspersedArgs`, `prepare`, `manageGeneration`, `serverCommand`, `ask`, connection setup and `plan.Diff.Print`, against TRD section 10, the stack spec and apply edge cases. Base was development `22bdb9c`. Used the compiled CLI and offline tests, without real credentials, SSH connections or remote apply.

| Reproduction | Before | Expected and observed after |
| --- | --- | --- |
| `olym --help`, `olym help`, `olym apply --help` without a stack | Exit 1; root usage or generic invalid-flags message | Exit 0; root command list and first-run steps, or command options and defaults |
| `olym check --delete-data -f <missing-stack>` | Silently accepts irrelevant flag, then attempts to load stack | Exit 1 before stack loading; points to `olym check --help` |
| `olym destroy --yes` | Accepts an apply-only option that does nothing | Exit 1 before stack loading; points to destroy help |
| Parse `apply -- --yes` | Drops `--`, enables yes and loses the filename | Keeps `--yes` as a positional filename; yes stays false |
| `olym gc -keep -1` | Generic invalid-flags message | Explains nonnegative keep and the meaning of zero |
| Decline `olym destroy -f <fixture>` and repeat with `--delete-data` | Same vague question for both | Prompt says whether data is kept or permanently deleted; both decline with `Cancelled.` and exit 1 before SSH |

Root help now explains creating the stack and adjacent environment file and the check/plan/apply sequence, including first-check network access. Command help uses registered flags and defaults. Invalid flag diagnostics deliberately omit raw parser errors, which can contain supplied values. Unexpected positionals get a separate usage hint. `update -recipes` retains its existing explicit rejection rather than becoming an unknown flag.

No plan formatting change: the current renderer already names changed tools/files, separates drift and secret/image changes, and prints action totals and volume retention. No new commands, dependencies, server behavior, recipe work or onboarding framework.

## Decisions and security

ADR 0062 records command-specific option validation and the argument/help contract. TRD, command reference and apply edge cases agree with it. No format changes.

Reviewed A1–A12 for the touched boundaries. No secret values appear in new help or errors; sentinel tests cover malformed values and unknown flags. `--` cannot accidentally enable `--yes`. Confirmation acceptance, fail-closed defaults, host verification, release checks, server commands and data scope are unchanged. Prompt checks were declined, so no server command ran. No authentication/access-control code, real environment files or developer SSH files were changed. Full security scan and live lab are outside this offline UX pass.

## Verification

Environment: macOS arm64, Go 1.27.3. No packages installed. Private temp root created with `mktemp -d "$HOME/.olympus-cli-test.XXXXXX"`; below, `$UX_TMP` denotes that generated directory, supplied through `TMPDIR` on each test run.

- Regression red check: temporarily ran the new `TestInterspersedArgsTerminator` and `TestCommandHelpAndInvalidOptions` against the original `cli.go`, restoring the edited file afterwards. Failed on literal `--yes` becoming a flag, all help forms and unrelated-option handling, as expected.
- First implementation check exposed an inserted `--` satisfying a missing value. Fixed it in argument reordering; added `apply plan.json -f` coverage as well as `build -o`.
- `TMPDIR="$UX_TMP" go test ./internal/cli/...` and `TMPDIR="$UX_TMP" go test -race -short ./internal/cli/...`: pass.
- `go build -o /tmp/olym ./cmd/olym/`: pass.
- `go vet ./...`: pass.
- `gofmt -l .`: pass, empty output.
- `go test ./...` and `go test -race -short ./...` with the default macOS temp root: fail, including existing unsafe-build-ancestor failures. No permissions changed to bypass them.
- `TMPDIR="$UX_TMP" go test ./...` and `TMPDIR="$UX_TMP" go test -race -short ./...`: CLI and all other packages pass except three unchanged deploy tests: `TestUploadGeneration/false` reports `deploy: mv failed`, `TestToolEntryReuseAndVerification` reports `deploy: chmod failed`, and `TestUploadActivatorVersionAndPublication/test` reports `deploy: activator must be a Linux ELF binary`. Those fixtures execute Linux commands against the host and reuse the current test executable. Direct host probes confirm BSD `mv` rejects `-T` and BSD `chmod` treats `--` as a path. No product workaround or test suppression added.
- `golangci-lint run ./...`: skipped after invocation returned command-not-found, exit 127. No installed binary found in standard Homebrew/local/Go bin paths.
- `/tmp/olym check -f "$UX_TMP/ux-stack.yaml" -recipes testdata/sample/recipes`: pass, `Stack is valid.` The fixture declares one offline sample recipe and no secret references.
- CLI smoke checks against before/after binaries: help and error outcomes match the table; destroy prompts checked with a generated stack and `n` input only. No prose-mirroring unit tests added.
- `python3 scripts/check-links.py`, JSON parse of `docs/tracker/progress.json`, and `git diff --check`: pass.

## Parent verification (2026-12-06)

Reviewed the parser, command dispatch, argument terminator handling, regression tests,
destroy wording and documentation. No blocking issue found. Copied tracked source
and the implementation diff to an isolated directory on Omarchy, without touching
its existing checkout or running server commands. With Go 1.27.4 on Linux amd64,
`go build`, `go vet ./...`, `go test ./...` and
`go test -race -short ./...` all passed. This includes the three deploy tests
that failed on macOS. A compiled `apply --help` smoke check also passed.
Markdown links resolve across 72 files and `git diff --check` passes.

Remaining verification: whole-tree lint on an equipped machine. No host packages
installed, credentials used or remote deployment performed. Publishing authorized by the owner after review; CI lint verification remains pending.

### Omarchy terminal demonstration (2026-12-06)

Repeated build, CLI unit/race tests, vet and source formatting on Omarchy;
all exited 0 (Go test results were cached). Captured root help, apply help
and rejection of `check --delete-data` from the compiled Linux CLI in a
new temporary directory without a stack. Help returned 0; the invalid option
returned 1 before stack loading. A PNG renders the captured terminal text;
it is not a desktop screenshot. No deployment or destructive command ran.

## Council UX polish pass (2026-12-25)

Three independent Council members (Claude Opus 5.6, Codex GPT-6.2-Sol, Antigravity Gemini 4 Neon) walked through full fresh Ubuntu 24.04 KVM deployments (`0.1.0-ux1`) and scored Round 1 at 5/10, 6/10, and 5.5/10. Implemented their agreed fixes on branch `feat/ux-polish-council` (ADR 0067):

- **Security fix (live catch):** Added `"$schema": "https://opencode.ai/config.json"` to `recipes/opencode/opencode.json.tmpl` so OpenCode `v1.0.196` does not rewrite `opencode.json` with expanded secret values on first request; regenerated `testdata/golden-real`.
- **Progress & in-progress visibility:** Tracked `Step` and `Generation` in `state.json`, streamed progress lines to `stderr` in `check`/`update`/`apply`/`rollback`, and reported `InProgress` in `status` while an activation holds the lock.
- **Operational handoff:** Added `Uptime` and `Ports` to `ToolStatus`; formatted `status` with `tabwriter` and copyable `Connect:` (`ssh -L`) / `Inspect:` (`logs`, `shell`) commands; printed generation number, elapsed time, and status handoff after `apply`; enriched `plan` with missing-Docker note and per-tool `+` summaries.
- **Ergonomics & diagnostics:** Added `-yes` to `rollback` (now prompted) and `destroy`; reported restored generation and non-versioned secret caveat on `rollback`; made `gc` human-readable with `-json`; accepted `--version`/`-v` and listed `version` in root help; hid `-unsafe-dev-activator` from `--help` on signed release builds; added unknown-field suggestions, cleaner missing-file/`.env`/recipe errors, actionable MCP secret hints, auto-wired `channels.<name>.token` secrets, and allowlist-safe flag errors.
- **Docs & tests:** Fixed copy-paste quickstarts in `README.md` and `docs/usage/stack-reference.md` with `TestDocQuickstartStacksValid`; synced `docs/usage/commands.md`, `recipes/opencode/README.md`, and `docs/security/data-flow.md`.
- **Verification:** Full `go build`, `go vet ./...`, `go vet -tags=lab ./...`, `go test -count=1 ./...`, `go test -race -short -count=1 ./...`, `gofmt -l .`, `golangci-lint run ./...`, `scripts/check-links.py`, and `docs/tracker/progress.json` check — followed by Council Round 2 live Ubuntu 24.04 KVM verification.

### Round 2 follow-ups (2026-12-25)

- `enrichPlanDetails` matched kind `add`, but `plan.Compare` sets `+`, so the new-tool summary never reached live `olym plan` output. The old test built the wrong kind by hand and hid it; `TestEnrichPlanDetails` now goes through `plan.Compare` and `Diff.Print`.
- `UPTIME` trims Compose's trailing " ago" (`6 seconds`), covered in `TestToolStatusProbesConcurrently`.
- The `full-stack` and `05-multi-agent-team` examples no longer give OpenCode the `npx` GitHub MCP, because its image has no `npx`. `full-stack` also drops OpenCode's now unused `github-token`. The README quickstart states the limit.
- No new ADR: these correct behaviour already described by ADR 0067.
- Verification (macOS arm64): `go build`, `go vet ./...`, `go vet -tags=lab ./...`, `go test -count=1 ./...`, `go test -race -short -count=1 ./...`, `gofmt -l .`, `scripts/check-links.py` and the `progress.json` parse pass. The updated plan test fails against the old `add` check. Not run: `golangci-lint` (not installed locally; left to CI) and the lab VM.

### Round 2 follow-ups, second pass (2026-12-25, #105)

- The CLI fills missing or null OpenCode `$schema` values even with no MCPs selected, including for locked catalogs that predate the template fix. It preserves nonblank strings and rejects blank strings, booleans, numbers, arrays, objects and malformed JSON without quoting input. Reapply with the updated CLI and rotate any previously exposed credentials.
- The numbered rollback prompt runs before upload. The activator checks both approved generation numbers under lock before starting Compose. A stale pair produces retry advice through the detached service exit status. `--yes` skips the lookup. A failed lookup or dangling target gives a generic prompt. Neither path pins a pair.
- GC logs go to stderr. Both CLI modes reject malformed results without printing the raw response. JSON uses `generations`, `entries` and `freed_bytes`, with empty arrays for an empty collection. The byte count excludes Docker image storage.
- The SSH examples in status and apply preserve the SSH key and custom known-hosts file through shell and SSH option parsing. Inspection uses the first listed tool. Missing recipe and skill diagnostics omit fictitious positions.
- Amended the same-day, unreleased ADR 0067 in place for rollback approval, JSON fields, SSH formatting and the managed-config guard. No new ADR or milestone change.

#### Verification on macOS arm64, Go 1.27.3

- Focused tests passed for approval flags and drift refusal, lock contention, sudo and failed lookups, missing store entries, schema validation, populated and malformed GC responses in both modes, SSH formatting and diagnostics. An offline `ssh -G -F /dev/null` check confirmed the known-hosts quoting for spaces, quotes, backslashes and percent signs.
- Passed `go build -o /tmp/olym-105 ./cmd/olym/` (temporary binary removed), `go vet ./...`, `go vet -tags=lab ./...`, `go test -count=1 ./...` and `go test -race -short -count=1 ./...`. `gofmt -l .` printed nothing.
- The standalone linter was unavailable. Ran the CI pin via `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...`. The first run flagged the generation list loop. Switched to `strings.FieldsSeq` and reran with zero issues.
- `python3 scripts/check-links.py` checked 72 Markdown files. `python3 -m json.tool docs/tracker/progress.json` and `git diff --check` passed.
- Added lab assertions for the numbered rollback prompt and clean GC JSON during interrupted activation recovery. QEMU was unavailable, so the lab was vetted only. No live VPS, live OpenCode request or release-bundle test was run.
