#!/usr/bin/env bash
# Build and package what a release publishes, into dist/:
#
#   decant_<version>_<os>_<arch>.tar.gz   decant and the cellarport server,
#                                         with LICENSE, README.md, CHANGELOG.md
#   cellarport_<version>_fastly-compute.wasm
#   checksums.txt
#
#   tools/package-release.sh <version> [target ...]
#
# Targets are os/arch pairs (linux/amd64, linux/arm64, darwin/amd64,
# darwin/arm64) and "fastly"; the default is all of them. A binary built for
# the machine running the script is also run before it is packaged:
# `decant version` must print the version, and the cellarport server must
# pass the smoke test serving it. The release workflow builds each platform
# on a runner of its own, so every binary is run; `make release-check` runs
# them all here, cross-compiling the ones this machine cannot run.
set -euo pipefail

version=${1:?usage: tools/package-release.sh <version> [target ...]}
shift
targets=("$@")
[ ${#targets[@]} -gt 0 ] || targets=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 fastly)
cd "$(git rev-parse --show-toplevel)"
host="$(go env GOHOSTOS)/$(go env GOHOSTARCH)"

rm -rf build dist
mkdir -p build dist
for target in "${targets[@]}"; do
  if [ "$target" = fastly ]; then
    make edge-build BIN=build VERSION="$version"
    cp build/cellarport.wasm "dist/cellarport_${version}_fastly-compute.wasm"
    continue
  fi
  case "$target" in
    linux/amd64 | linux/arm64 | darwin/amd64 | darwin/arm64) ;;
    *) echo "unknown target $target" >&2; exit 2 ;;
  esac
  os="${target%/*}" arch="${target#*/}"
  dir="build/decant_${version}_${os}_${arch}"
  GOOS="$os" GOARCH="$arch" make build BIN="$dir" VERSION="$version"
  if [ "$target" = "$host" ]; then
    got=$("$dir/decant" version)
    if [ "$got" != "decant $version" ]; then
      echo "$dir/decant version printed \"$got\", want \"decant $version\"" >&2; exit 1
    fi
    tools/smoke-local.sh "$dir/cellarport" "$version"
  else
    echo "Not run: $target binaries cannot run on $host"
  fi
  cp LICENSE README.md CHANGELOG.md "$dir/"
  tar -C build -czf "dist/$(basename "$dir").tar.gz" "$(basename "$dir")"
done
if command -v sha256sum >/dev/null; then
  (cd dist && sha256sum -- * > checksums.txt)
else
  (cd dist && shasum -a 256 -- * > checksums.txt)
fi
ls -l dist
