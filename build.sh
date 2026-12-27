#!/usr/bin/env bash
# Build mailrat for the current OS. The Fyne UI needs cgo (OpenGL), so this
# must run natively: on macOS it needs Xcode command line tools; on Linux,
# gcc plus libgl1-mesa-dev and the X11 dev packages.
#
#   ./build.sh          → ./mailrat            (binary)
#   ./build.sh app      → ./MailRat.app        (macOS .app bundle via fyne)
#   ./build.sh web      → ./mailrat-web        (web server with the React UI embedded; static, needs Node)
#   ./build.sh release  → ./dist/              (static Linux amd64 + arm64 archives with checksums)
set -euo pipefail

# Pure Go, static, stripped mailrat-web. $1 is the output path; GOOS/GOARCH apply.
build_web() {
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$1" ./cmd/mailrat-web
}

if [[ "${1:-}" == "app" ]]; then
  command -v fyne >/dev/null || go install fyne.io/tools/cmd/fyne@latest
  cd cmd/mailrat
  # Version: $VERSION, else latest git tag (sans "v"), else FyneApp.toml's.
  v="${VERSION:-$(git describe --tags --abbrev=0 2>/dev/null || true)}"
  fyne package -os darwin -release ${v:+-app-version "${v#v}"}
  rm -rf ../../MailRat.app && mv MailRat.app ../../MailRat.app
elif [[ "${1:-}" == "web" ]]; then
  (cd web && npm ci && npm run build)
  build_web mailrat-web
elif [[ "${1:-}" == "release" ]]; then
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
else
  CGO_ENABLED=1 go build -ldflags="-s -w" -o mailrat ./cmd/mailrat
fi
