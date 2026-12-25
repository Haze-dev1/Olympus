# Test lab VM

- **Status:** Done
- **Milestone:** M1 (supports slices 3–5)
- **Decisions:** [ADR 0025](../../ADR.md#0025-test-against-a-local-qemu-vm-from-the-ubuntu-cloud-image) and [ADR 0053](../../ADR.md#0053-select-the-test-lab-guest-os-and-architecture)

`lab/lab.sh` starts a disposable QEMU VM from an official cloud image, with cloud-init, a lab-only SSH identity and a passwordless-sudo user. By default it boots Ubuntu 24.04 amd64 and forwards SSH to `127.0.0.1:2222`. Ubuntu 22.04 and Debian 12 are selectable alongside arm64. All state lives under `.lab/`.

## Full-scope QA on development at `9e76f14` (2026-12-17)

Ubuntu 24.04 amd64 QEMU/KVM, lab-only SSH and sentinel secrets. Full verdict: **fail**. `TestLabM1` and `TestLabRealStack` stopped before deployment: their command helpers pass server-only flags to `check` and `update`, respectively. Build, vet (including lab tags), unit/race, formatting, lint and `lab/lab_test.sh` passed.

A direct two-tool cycle passed initial saved plan and apply, matching builds, no-op re-apply, selective change and image rollback, client-kill timeout rollback, guest-activator-kill recovery by `gc`, per-tool networking including init, literal `${HOME}` skill mounts, loopback publication, sampled secret non-disclosure, and both destroy modes. `status` did not report or recover the orphaned journal; `gc` subsequently recovered it. There is no standalone `init` command. All 11 recipes checked, rendered and resolved registry indexes. A three-tool Hermes/Codex/OpenCode deployment reached healthy with a shared local MCP fixture and sentinel values. OpenClaw reached healthy with a sentinel gateway value; OpenBot exceeded the test harness time budget, was cleaned up, and the remaining one-tool runtime checks were skipped. No provider or live chat calls were made. Public VPS, other guest platforms and release attestation were not verified. No ADR change: this is test evidence for existing behavior and limitations, not an architecture decision.

## Targeted E2E fixes on `fix/e2e-findings` (2026-12-17)

Both CLI lab helpers now pass only command-specific flags. On separately reset Ubuntu 24.04 amd64 guests, `TestLabM1` passed in 110.48 s and `TestLabRealStack` passed in 226.95 s. The first suite also killed the detached activator before its confirmation deadline, verified the interruption and recovery guidance in text and JSON, checked that the journal and `current` were unchanged, then verified `gc` reverted it. The real-stack suite used the public development catalog without credentials, checked all three tools with sentinel values, and verified teardown kept only the server lock. `lab/lab.sh down` passed; the guest PID file and forwarded SSH listener were gone.

Status unit tests cover absent and terminal journals, an active lock before the deadline, an expired deadline, and an abandoned journal without a current generation. Build, vet with and without `lab`, unit and short race suites, formatting, lint (zero issues), doc links, tracker JSON and `git diff --check` passed. The initial tagged compile caught a test-local name collision, fixed before the live runs. ADR 0063 now distinguishes read-only reporting from write-side recovery and records the JSON shape; no new ADR or feature status change. The lab used isolated SSH and matching development activators with explicit opt-in. Release checksum enforcement, public VPS, provider inference and chat were not exercised.

## OLY-32 Ubuntu validation on Omarchy (2026-12-06)

Tested the unchanged `development` source at `1fe3806` in a temporary source
copy on Omarchy, using Go 1.27.4 and the existing QEMU/KVM lab. The guest
reported Ubuntu 22.04.5 LTS, `x86_64`, completed cloud-init and working
passwordless sudo. The official image passed the lab's SHA-256 verification.
The existing Omarchy checkout and lab were not changed.

| Front | Result | Evidence |
| --- | --- | --- |
| Static and unit | Pass | Build, vet, unit tests, `go test -race -short ./...`, formatting of `cmd` and `internal`, and `bash lab/lab_test.sh` all exited 0. Both lab packages compiled with the lab build tag. |
| Recipe validation | Not run | No recipe changes; lifecycle used local nginx fixtures with a pinned digest. Real recipe acceptance remains separate. |
| Edge cases | Pass for scoped lifecycle | No-op apply preserved containers; stale saved plan was refused; config and secret changes recreated only the affected tool; health, managed-copy and post-install failures restored the prior generation; concurrent apply was refused; a killed CLI caused autonomous rollback; teardown preserved unrelated fixture resources. No full edge-case matrix audit. |
| Live cycle | Pass | `TestLabM1` passed in 96.86 s, covering check, plan, apply, status, explicit rollback, gc and both destroy modes. Expected refusal/rollback exit codes 1, 3 and 4 were asserted; detailed plan returned 2. |
| Exposure and secrets | Pass for exercised checks | Host SSH forward bound only to `127.0.0.1:22232`; seed port 8098 stopped after boot. Tests checked fake sentinel delivery, mode 0600 on the tested secret file, and no sentinel matches in container logs or CLI output except the separately captured killed-apply output, which was not scanned. The store/activation-log grep returned no matches, but the assertion also accepts grep errors with empty stdout, so scan success is unverified. No Internet exposure scan. |

CodeRabbit review identified the two leak-check coverage limits recorded above;
the evidence was qualified without changing test or product code. No additional
VM run was performed for this documentation correction.

No product defects were observed in this scope. No ADR is warranted: this run
adds verification evidence without changing architecture, formats or behavior.
An additional `gofmt -l .` sweep reported only the downloaded dependency's
`golang.org/x/crypto@v0.59.0/ssh/testdata/keys.go` inside the isolated `.lab/go`
module cache. The repository source formatting check passed; the dependency
fixture was left unchanged.

All test connections used the lab identity, known_hosts and cache. The
development activator used the explicit unsafe-development opt-in, so this
does not verify release checksum enforcement (A12). No real credentials,
model inference, chat login, host package installation or host service/network
configuration changes were needed.

The test removed the Olympus containers and server state, then the VM was
shut down. Lab SSH/seed ports were released. The stopped VM disk and test
log are retained under `/home/haze/olympus-qa-oly32-yYQio9/.lab/` on Omarchy;
they were not deleted. The log is `oly32-m1.log`.

Not run: separate `TestLabDeploy` (the CLI lifecycle already exercises
deployment and autonomous rollback), real recipe lifecycle, golangci-lint
(unavailable on the remote PATH), Debian, arm64, macOS client, interactive
unknown-host prompt, live GitHub catalog resolution and real VPS checks.
Registry image pulls succeeded, but this is not full catalog/registry release
acceptance.

### Owner-directed closure

The owner accepted the available VM evidence and requested closure of OLY-32.
Real VPS, arm64 runtime and macOS client validation were unavailable for this
run and are explicitly skipped, not passed. Although this session runs on a
Mac, macOS client acceptance against the guest was not exercised. The
interactive unknown-host prompt and full live catalog/registry acceptance
were also not run. Closing the ticket records the owner-approved scope; it
does not establish complete release validation.

## Evidence (2026-10-19)

- `lab/lab.sh up` on the owner's Arch machine: downloaded `ubuntu-24.04-server-cloudimg-amd64.img` (621 MB), verified it against Ubuntu's `SHA256SUMS`, booted with KVM and answered on SSH.
- Inside the VM: `ID=ubuntu`, `VERSION_ID="24.04"`; user `olympus` in group `sudo`; `sudo -n true` succeeded; `cloud-init status` was `done`; root disk 19 GB; about 3.9 GB RAM; 2 CPUs; `systemctl is-system-running` reported `running`.
- On the host only `127.0.0.1:2222` was listening; the cloud-init seed server on port 8099 had stopped.
- `lab/lab.sh reset` produced a fresh VM in 13 seconds, and a file created before the reset was gone afterwards.
- `lab/lab.sh down` stopped the VM and `status` then reported it not running (exit 1).
- `~/.ssh/known_hosts` was unchanged (last modified 2026-08-25).
- `bash -n lab/lab.sh` passed. `shellcheck` is not installed, so it was not run.

## Fix: restarting a kept disk (2026-10-19)

The first `up` after `down` failed with "VM did not answer on SSH within 3 minutes". Two causes, both in `lab/lab.sh`:

1. Each `up` wrote a new cloud-init instance ID, so cloud-init treated the restarted VM as new and regenerated its SSH host keys. SSH then refused the changed key ("REMOTE HOST IDENTIFICATION HAS CHANGED"). The instance ID now lives in `.lab/instance-id`, kept for the life of a disk and replaced only with a fresh disk.
2. `down` killed QEMU, like pulling the power plug. Host keys generated seconds earlier were not yet on disk, so after a restart the SSH server failed on every connection ("Connection reset by peer"). `down` now presses the VM's ACPI power button through a QEMU monitor socket and waits for a clean shutdown (killing QEMU only after 60 seconds), and `up` runs `sync` once the VM is reachable.

Evidence: `reset`, then `down` immediately after first boot, then `up`, twice. Shutdowns took 4 and 5 seconds, restarts 9 and 7 seconds; the host key was unchanged and SSH worked after each restart.

## Fix: TestLabM1 after the release activator check (2026-11-21)

- `TestLabM1` failed on `development` at `3e103ef`: `status: exit 1 ... deploy: cannot read activator`. Since OLY-34 a development build given no `-activator` looks for a bundled `olym-activator_linux_<arch>` beside the CLI, and the test passed `-activator` to `apply` but not to `status`. OLY-34 and OLY-61 merged without a lab run, so the break went unnoticed.
- With that fixed, `status --json` failed to parse: the test read stdout and stderr together, and the development-build warning on stderr came before the JSON.
- The test now passes `-activator` to `status`, keeps stderr apart from stdout, checks both for sentinel secrets, and prints stderr on a failed exit. No product code changed.
- Run on Arch (amd64, KVM, Go 1.27.4), fresh `lab/lab.sh reset`: `OLYMPUS_LAB=1 go test -tags=lab ./internal/cli -run '^TestLabM1$'` passed in 115.4 s, covering apply, status, no-op and selective changes, health-failure rollback, CLI kill with autonomous rollback, gc and both destroys. `TestLabDeploy` and `TestLabRealStack` were not run (the real stack needs the private catalog credential).

## Full lab pass on merged development (2026-11-21)

After PRs #37, #44, #45 and #46 merged (`development` at `9af4c04`), on a fresh VM each:

- `TestLabDeploy` passed (127.9 s).
- `TestLabM1` passed (118.1 s).
- `TestLabRealStack` first failed at `status --json`: as in `TestLabM1`, the test read stderr together with stdout, so the development-build warning broke JSON parsing. `apply` had already brought up the real stack. With stderr kept apart (still scanned for sentinels), it passed in 1354.5 s on a 6144 MiB VM: update, check, plan, apply, health of Hermes, Codex (`codex-cli 0.116.0`) and OpenCode, shared MCP and skill checks, no-op apply, selective change, rollback, status and delete-data destroy. Most of the time went on image pulls from GitHub's CDN at about 41 KiB/s; an earlier run the same day finished `apply` in about 4 minutes. Model inference and chat were not attempted.

## Two-server reproducibility (2026-11-22)

`TestLabTwoServers` exercises [PRD N-P3](../../PRD.md#83-reproducibility) and the [v1 two-server release criterion](../../PRD.md#101-v1-release-criteria) with two fresh Ubuntu 24.04 amd64 lab VMs. Both applies use the same `stack.yaml`, `stack.lock` and local `lab-one` and `lab-two` fixtures. The test supplies each VM's SSH settings in memory before calling the CLI apply path. The local fixture override exercises image pinning while bypassing catalog fetching.

Both fixtures pull a registry image. Neither has a Dockerfile. [ADR 0041](../../ADR.md#0041-prepare-content-addressed-built-images-before-starting-services) and [ADR 0051](../../ADR.md#0051-pin-built-image-inputs-with-committed-lockfiles-and-a-fetch-stage) describe how the content-addressed tag identifies build inputs and why separate Docker builds can have different image IDs. This test adds evidence for the existing criteria and warrants no new ADR.

Set `OLYMPUS_LAB=1` with the connection settings from `lab.sh env` for VM A and the `OLYMPUS_LAB_*` settings suffixed with `_B` for VM B. Run `go test -tags=lab ./internal/cli -run '^TestLabTwoServers$' -count=1 -v`.

Both applies exited 0 on fresh VMs (SSH 2232 and 2282, 4096 MiB each, QEMU software emulation). The strengthened run passed in 145.15s:

| Check | Result on both VMs |
| --- | --- |
| Active generation ID | `sha256-931a824df3f17d19d82cb996872688b02cb3089b8c01e3f45817caef6cb080bc` |
| Manifest SHA-256 (byte-identical) | `sha256-cc106b577fa4885e458e4817a8b7846b43801456764c28c5e84666b2644f06a1` |
| Pinned registry index and Docker image ID for both running tools | `sha256:65645c7bb6a0661892a8b03b89d0743208a18dd2f3f17a54ef4b76fb8e2f2a10` |
| Selected linux/amd64 image manifest for both tools | `sha256:62223d644fa234c3a1cc785ee14242ec47a77364226f1c811d2f669f96dc2ac8` |
| Stored `/etc/nginx/conf.d/default.conf` SHA-256 for both tools | `sha256-6d02656e41940ab128638d95922ae84077481387b3cc1fcc1977dbd97d667f62` |

Build, vet, unit and race suites, formatting, lab-tagged vet and changed-line lint passed. Initial sandboxed runs lacked socket access and the default Go cache was read-only. A subsequent tagged compile caught stale references to the shared pin constant. The final runs used a writable cache and loopback access, with the stale references corrected. The targeted run covered the two-server release criterion for the pinned registry fixture on amd64.

### Orchestrator rerun of TestLabTwoServers (2026-11-22)

After merging `development`, `TestLabTwoServers` passes on two fresh Ubuntu 24.04 VMs (ports 2232 and 2282) in 90.1 s. Both servers report generation `sha256-931a824d…` and manifest `sha256-cc106b57…`, the same values as the agent's run, with identical running image and platform manifest digests and config hashes. Scope stays registry-pulled images; Dockerfile-built images are not expected to share image IDs (ADRs 0041, 0051).

## Not done

- The CLI has no setting yet for a custom `known_hosts` path; it lands with the `olym plan` wiring.
- Port exposure from outside, SSH lockout and arm64 still need a VPS run before release.

## OLY-32 local OS matrix (2026-11-22)

QEMU 11.1.2 used TCG on a Linux amd64 host without `/dev/kvm`. Both official
images passed checksum verification and the guests reported the expected OS
and `x86_64` over SSH. Each test started with its own fresh reset.

| Guest | Image checksum | TestLabDeploy | TestLabM1 |
| --- | --- | ---: | ---: |
| Ubuntu 22.04 amd64 | Ubuntu SHA-256 | Pass, 106.31 s | Pass, 80.83 s |
| Debian 12 amd64 | Debian SHA-512 | Pass, 157.17 s | Pass, 111.68 s |

- `TestLabDeploy` installed Docker and Compose through sudo, activated and
  confirmed a generation, and verified rollback of an unconfirmed generation.
  `TestLabM1` passed the CLI lifecycle and checked for sentinel leaks in CLI
  output, durable artifacts, activation logs and container logs.
- Debian's cloud-init 22.4.2 used the HTTP seed via `ds=nocloud-net`, which also
  worked on Ubuntu 22.04. Debian's first reset took 41.15 s including download
  and verification, and the cached reset took 8.84 s. Ubuntu took 157.38 s
  and 15.68 s, respectively. Both VMs stopped and both lab ports were released.
  [cloud-init NoCloud documentation](https://docs.cloud-init.io/en/22.4.2/topics/datasources/nocloud.html)
- The selector regression check failed against the baseline and passed with
  the change. An offline fixture exercised matching and mismatched checksums.
  Go build, vet, unit tests, race tests, formatting and lint passed. Initial
  sandbox runs blocked DNS, loopback sockets and writes to the default Go
  cache. Reruns used network access and a temporary Go cache.
- Linux arm64 cross-compilation passed. Live arm64 is open because the host
  had neither the emulator nor AArch64 UEFI firmware. Real VPS and macOS
  validation remain open. This pass required no Olympus product fixes.

### Orchestrator review of OLY-32 (2026-11-22)

Renumbered the guest-selection ADR to 0053 (0052 went to OLY-63) and merged `development`. On the merged branch the full offline set and `lab/lab_test.sh` pass. `TestLabM1` passes on fresh VMs of the default Ubuntu 24.04 (159.1 s, confirming the switch to the `nocloud-net` seed mode does not break the default guest) and Debian 12 (120.3 s), both including the OLY-63 post-install hook checks. arm64 remains unrun: the host has no `qemu-system-aarch64` or AArch64 UEFI firmware.

## D8 — Store and log leak checks (2026-12-25)

`TestLabM1` and `TestLabRealStack` now accept only grep exit 1 with empty stdout. A temporary test of the identical conditions accepted a wrapped no-match exit and rejected a match, success without output, exit 1 with output, exits 2 and 127, and a transport error. Lab-tag vet passed. No disposable VM was available, so this does not revalidate previous scans or extend coverage to killed-apply output. No ADR change is needed for a test assertion.
