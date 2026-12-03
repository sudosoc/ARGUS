# Releases, Docker, CI and the demo case

* **CI** (`.github/workflows/ci.yml`): gofmt, vet, `go test -race`, linux amd64/arm64 builds, shell-script checks and a Docker build on every push; a weekly site-signature self-test.
* **Releases** (`.github/workflows/release.yml`): push a tag `vX.Y.Z` and the workflow builds static binaries for Linux, macOS (Intel/Apple silicon) and Windows, writes `SHA256SUMS` and a CycloneDX SBOM (`argus-sbom.cdx.json`, with licences) and attaches them to the GitHub release. Verify a download with `sha256sum -c SHA256SUMS`. The workflow has not run yet: it is first exercised by the first tag.
* **Docker** (`Dockerfile`): a static binary on a distroless non-root image. `docker run --rm -p 127.0.0.1:8080:8080 -v argus-data:/data argus` starts the web UI (the access token is printed in the container log). Cases, settings and history live in the `/data` volume. Optional external tools (maigret, theHarvester…) are not in the image; use the installer for those.
* **Demo case**: `argus -demo` saves one entirely fictional case (invented names, `.example` domains) so you can learn the interface without collecting anything. Delete it from the case list when done.
