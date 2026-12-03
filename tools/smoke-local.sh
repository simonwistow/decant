#!/usr/bin/env bash
# Serve a cellarport server binary on localhost and run the smoke test
# (cellarport/cmd/smoke) against it, as CI and `make check` do, and as
# package-release.sh does for each binary it builds on its own platform.
#
#   tools/smoke-local.sh                     # build one from this checkout
#   tools/smoke-local.sh <binary> <version>  # and require it serves <version>
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
bin=${1:-}
version=${2:-}
tmp=$(mktemp -d)
pid=
cleanup() {
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT

if [ -z "$bin" ]; then
  bin=$tmp/cellarport
  (cd cellarport && CGO_ENABLED=0 go build -o "$bin" ./cmd/server)
fi

port=$((20000 + RANDOM % 20000))
url=http://127.0.0.1:$port
APP_ADDR=127.0.0.1:$port "$bin" > "$tmp/server.log" 2>&1 &
pid=$!
for _ in $(seq 100); do
  curl -fsS "$url/readyz" > /dev/null 2>&1 && break
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "cellarport exited before it was ready:" >&2; cat "$tmp/server.log" >&2; exit 1
  fi
  sleep 0.1
done
if ! curl -fsS "$url/readyz" > /dev/null; then
  echo "cellarport was not ready on $url after 10s:" >&2; cat "$tmp/server.log" >&2; exit 1
fi

(cd cellarport && go run ./cmd/smoke ${version:+-version "$version"} "$url")
