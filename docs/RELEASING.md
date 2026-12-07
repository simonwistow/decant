# Releasing

Releases follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html) and
are tagged `vX.Y.Z`. The `v` is what Go modules expect, so the tag is also what
`go install github.com/simonwistow/decant/cmd/decant@vX.Y.Z` resolves to. The
tag is stamped into the binaries: `decant version` prints it, and cellarport
shows it in its footer and logs it at startup.

`CHANGELOG.md` follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and its section for a
version becomes the release notes. One version covers both decant and
cellarport.

## As you go

Add each notable change to the `## [Unreleased]` section at the top of
`CHANGELOG.md` when it lands, not at release time. Keep a Changelog groups
entries under these headings, in this order, using only the ones a release
needs:

- `### Added` for new features
- `### Changed` for changes in existing behaviour
- `### Deprecated` for features that will be removed
- `### Removed` for features that have been removed
- `### Fixed` for bug fixes
- `### Security` for vulnerabilities

Call out anything a user has to act on when upgrading, such as a cellar file
format or SQLite schema change.

CI and `make lint` run `go run ./internal/cmd/changelog lint`, which checks
that `[Unreleased]` comes first, that every release has a date and a link, and
that releases run newest first.

## Cutting a release

1. Make sure `main` is green in CI (if GitHub never started a run for the
   last push, start one with `gh workflow run CI --ref main`), then turn `[Unreleased]` into the new
   version:

   ```sh
   git switch main && git pull
   go run ./internal/cmd/changelog release 0.1.0
   ```

   This retitles the section `## [0.1.0] - <today>`, opens an empty
   `## [Unreleased]` above it, and updates the links at the bottom of the file
   so each version links to its diff. It refuses if `[Unreleased]` is empty or
   the version is not newer than the last one. Pass `-date YYYY-MM-DD` before
   `release` to use a different date.

2. Read the result, then run what the release workflow will run, on your
   machine, so a failure shows up before the tag rather than after:

   ```sh
   make release-check VERSION=v0.1.0
   ```

   This is `make check` (everything `ci.yml` does: lint, govulncheck, the
   race-enabled tests, the local smoke test, the builds and the container
   image; it needs Docker), then `tools/package-release.sh`, the script the
   workflow uses to build and package the binaries, then `changelog check`
   and `changelog notes` for the version. Locally the script cross-compiles
   every platform but can only run the binaries for your own; the workflow
   runs each on its own platform. Only the image push is left to the
   workflow.

3. Commit and tag:

   ```sh
   git commit -am "Release v0.1.0"
   git tag -a v0.1.0 -m "v0.1.0"
   git push origin main v0.1.0
   ```

4. Pushing the tag runs `.github/workflows/release.yml`, which:

   - refuses to continue unless `CHANGELOG.md` has a dated `## [0.1.0]`
     section, at the top, with entries in it
   - runs the whole of `ci.yml` and publishes nothing unless it passes
   - builds decant and the cellarport server on four runners, one per
     platform: `ubuntu-26.04` (Linux amd64), `ubuntu-26.04-arm` (Linux
     arm64), `macos-26-intel` (macOS amd64) and `macos-26` (macOS arm64).
     On each it runs `decant version` and smoke-tests the cellarport server
     before packaging them. It also builds the Fastly Compute binary. All of
     them carry the tag as their version.
   - pushes a `linux/amd64` + `linux/arm64` cellarport image to
     `ghcr.io/<owner>/cellarport`
   - creates the GitHub release, with the changelog section as its notes, and
     attaches build provenance attestations to every file

A tag with a hyphen, such as `v0.2.0-rc.1`, is published as a pre-release, and
doesn't move the image's `latest` tag. It needs its own `## [0.2.0-rc.1]`
section, like any other version.

No secrets are needed: the workflow uses its own `GITHUB_TOKEN`. The first
release creates the GHCR package as private. Make it public under the
package's settings if you want anyone to be able to pull the image.

Releasing doesn't deploy cellarport. Deploy each platform as
[DEPLOYING.md](../DEPLOYING.md) describes, then check them all with
`make -C cellarport smoke EXPECT=v0.1.0`.

### If the workflow fails

If it fails before anything is published, fix the problem, then move the tag
onto the fixed commit and push it again. If the problem was the changelog,
fix `CHANGELOG.md` and commit that first:

```sh
git tag -d v0.1.0 && git push origin :refs/tags/v0.1.0
git tag -a v0.1.0 -m "v0.1.0" && git push origin v0.1.0
```

If only a publishing step failed (for example a GHCR or GitHub outage), re-run
the failed jobs instead of moving the tag:

```sh
gh run rerun <run-id> --failed
```

The image and the GitHub release are published by separate jobs, so a
failure in the release job can leave the image already pushed. Re-running, or
re-tagging the same version, overwrites it.

Don't move a tag once the release is published. The Go module proxy caches a
version the first time anyone fetches it and won't pick up a change, and
people may already be running the image. Release a new version instead.

## What a release contains

- `decant_vX.Y.Z_<os>_<arch>.tar.gz` for Linux and macOS, each on amd64 and
  arm64: the `decant` and `cellarport` binaries, plus `LICENSE`, `README.md`
  and `CHANGELOG.md`.
- `cellarport_vX.Y.Z_fastly-compute.wasm`: the Fastly Compute binary.
- `checksums.txt`: SHA-256 sums of the files above.
- `ghcr.io/<owner>/cellarport`: the container image, tagged `X.Y.Z`, `X.Y`,
  `X` (from v1 onwards) and `latest` (final releases only).

The binaries are static (`CGO_ENABLED=0`, and SQLite is the pure-Go
driver), so the Linux ones run on any distribution, with no glibc
requirement. There are no Windows builds yet.

Verify a download came from this repository's release workflow with:

```sh
gh attestation verify <file> --repo simonwistow/decant
```

The macOS binaries aren't signed or notarised, so a copy downloaded with a
browser needs its quarantine flag cleared before it will run:

```sh
xattr -dr com.apple.quarantine decant_vX.Y.Z_darwin_arm64
```

To deploy the released Fastly binary instead of building from source, package
it with the service's `fastly.toml`. It has the Spill theme: Fastly Compute
has no environment variables, so Rack needs a build of its own
(`THEME=rack make -C cellarport/deploy/fastly deploy`).

```sh
cd cellarport/deploy/fastly
fastly compute pack --wasm-binary cellarport_vX.Y.Z_fastly-compute.wasm
fastly compute deploy --package pkg/package.tar.gz
```
