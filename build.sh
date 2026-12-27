#!/usr/bin/env bash
# Build mailrat-web: one static, pure-Go binary with the React UI embedded.
# Needs Go and Node with npm.
#
#   ./build.sh          → ./mailrat-web (also: ./build.sh web)
#   ./build.sh release  → ./dist/       (Linux amd64 + arm64 archives with checksums)
set -euo pipefail

# $1 is the output path; GOOS/GOARCH apply.
build_web() {
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$1" ./cmd/mailrat-web
}

case "${1:-web}" in
web)
  (cd web && npm ci && npm run build)
  build_web mailrat-web
  ;;
release)
  (cd web && npm ci && npm run build)
  rm -rf dist && mkdir dist
  for arch in amd64 arm64; do
    GOOS=linux GOARCH="$arch" build_web dist/mailrat-web
    info=$(file -b dist/mailrat-web)
    echo "$arch: $info"
    if [[ "$info" != *"statically linked"* || "$info" != *", stripped"* ]]; then
      echo "error: $arch binary is not static and stripped" >&2
      exit 1
    fi
    name="mailrat-web-linux-$arch.tar.gz"
    tar -C dist -czf "dist/$name" mailrat-web
    (cd dist && sha256sum "$name" > "$name.sha256")
    rm dist/mailrat-web
  done
  ;;
*)
  echo "usage: ./build.sh [web|release]" >&2
  exit 2
  ;;
esac
