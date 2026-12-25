# Release Process (OLY-34)

Olympus uses a tag-triggered GitHub Actions workflow (`.github/workflows/release.yml`) to cross-compile CLI and activator binaries, compute activator checksums, embed them into CLI binaries according to security rule A12, package release archives, and publish GitHub Releases.

## Manual Steps to Release

Follow these steps to create a release:

1. **Verify build, tests, lint, and formatting:**
   ```sh
   go build -o /tmp/olym ./cmd/olym/
   go vet ./...
   go test ./...
   go test -race -short ./...
   gofmt -l . # must print nothing
   golangci-lint run ./...
   ```

2. **Verify cross-compilation locally (optional check):**
   ```sh
   ./scripts/build-release.sh 0.1.0
   rm -rf dist
   ```

3. **Ensure the working directory is clean and on `main` (promoted from `development` once release checks pass).**

4. **Create a version tag:**
   ```sh
   git tag -a v0.1.0 -m "Release v0.1.0"
   ```

5. **Push the tag to GitHub:**
   ```sh
   git push origin v0.1.0
   ```

6. **Monitor the GitHub Actions run:**
   - The workflow `.github/workflows/release.yml` triggers on the pushed `v*` tag and splits untrusted build work from signing and publishing into two jobs:
     - **`build` (`Test and Build Release`, `permissions: contents: read`):** runs `go test ./...`, builds Linux activator binaries (`amd64`, `arm64`), computes their SHA-256 checksums, cross-compiles CLI binaries (`darwin/amd64`, `darwin/arm64`, `linux/amd64`, `linux/arm64`) injecting the activator checksums via `-ldflags` (rule A12), packages `olym_${VERSION}_${OS}_${ARCH}.tar.gz` (each bundling both Linux activators next to `olym`) and `olym-activator_${VERSION}_linux_${ARCH}.tar.gz`, emits `SHA256SUMS`, verifies `SHA256SUMS` and `TestReleaseBundle`, and uploads `dist/` as the `release-dist` workflow artifact alongside the SHA-256 digest of `SHA256SUMS`. No release-publish or OIDC signing tokens are in scope during testing or compilation.
     - **`publish` (`Attest and Publish Release`, `contents: write`, `id-token: write`, `attestations: write`):** downloads `release-dist` without checking out repository code or running build scripts, verifies `SHA256SUMS` against the digest from `build` and checks that every file in `dist/` matches `SHA256SUMS`, attests every published file (archives, standalone binaries, and `SHA256SUMS`) with GitHub build provenance, and publishes the GitHub Release via `gh release create --verify-tag`.

7. **Verify the published release:**
   - Browse to `https://github.com/Haze-dev1/Olympus/releases/tag/v0.1.0`.
   - Check that `SHA256SUMS` and all archives are attached.

   - Download each archive and `SHA256SUMS`, then verify each file with the GitHub CLI (authentication required):
     ```sh
     gh attestation verify <file> --repo Haze-dev1/Olympus \
       --signer-workflow Haze-dev1/Olympus/.github/workflows/release.yml
     ```
   - Also check the archive against the verified `SHA256SUMS`.
