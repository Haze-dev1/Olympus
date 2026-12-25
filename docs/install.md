# Installing Olympus

Olympus provides precompiled binaries for macOS and Linux on both x86_64 (`amd64`) and ARM64 (`arm64`).

## 1. Official GitHub Releases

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

## 2. Building from Source

Building from source requires Go 1.26 or newer:

```sh
git clone https://github.com/Haze-dev1/Olympus.git
cd Olympus
go build -o /usr/local/bin/olym ./cmd/olym
```

To cross-compile all release targets and produce release archives with embedded activator checksums (rule A12):

```sh
./scripts/build-release.sh 0.1.0
```

Release artifacts and `SHA256SUMS` will be placed in `dist/`. On an untagged commit with no version argument, `scripts/build-release.sh` embeds activator checksums and stamps the version as `0.1.0-dev-<shortsha>`.

## 3. Server Deployments & The Linux Activator (Rule A12)

Olympus evaluates your stack locally and manages the target Linux host over SSH using a server-side activator binary (`/var/lib/olympus/bin/olym-<version>`).

Each CLI archive, for both Linux and macOS, includes Linux activators for amd64 and arm64. Keep both `olym-activator_linux_amd64` and `olym-activator_linux_arm64` beside `olym`; Olympus selects the server architecture and checks its embedded release checksum. An explicit `--activator <path>` is also checked. Release builds refuse an activator with no embedded release checksum.

A plain `go build` development binary (`olym version` reports `0.1.0-dev`) has no embedded release checksum, so server commands (`plan`, `apply`, `status`, `rollback`, `gc`, `destroy`) refuse to upload or run an activator unless you pass `--unsafe-dev-activator`. Only use that flag with a development CLI and an activator you built yourself; it knowingly removes the release trust check (rule A12). Release builds and `scripts/build-release.sh` builds embed checksums, ignore `--unsafe-dev-activator`, and always verify their embedded checksum.

## 4. Planned Package Managers

- **Homebrew:** `brew install <owner>/tap/olym` (own tap).
- **Arch Linux:** `olym` on the AUR.
