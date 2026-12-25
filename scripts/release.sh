#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-${VERSION:-$(git -C "$ROOT_DIR" describe --tags --always --dirty 2>/dev/null || echo "dev")}}"
OUT_DIR="${ROOT_DIR}/dist/release/${VERSION}"

TARGETS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/arm64"
  "darwin/amd64"
  "windows/amd64"
)

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"

echo "Building Alchemy release ${VERSION} into ${OUT_DIR}"

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXT=""
  if [[ "$GOOS" == "windows" ]]; then
    EXT=".exe"
  fi

  PKG_NAME="alchemy_${VERSION}_${GOOS}_${GOARCH}"
  STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/alchemy-release.XXXXXX")"
  PKG_DIR="${STAGE_DIR}/${PKG_NAME}"
  mkdir -p "$PKG_DIR"

  echo "  -> ${GOOS}/${GOARCH}"
  (
    cd "$ROOT_DIR"
    CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
      go build -trimpath -ldflags="-s -w" \
      -o "${PKG_DIR}/alchemy${EXT}" ./cmd/alchemy
  )
  (
    cd "${ROOT_DIR}/mcp"
    CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
      go build -trimpath -ldflags="-s -w" \
      -o "${PKG_DIR}/alchemy-mcp${EXT}" ./cmd/alchemy-mcp
    CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
      go build -trimpath -ldflags="-s -w" \
      -o "${PKG_DIR}/alchemy-load${EXT}" ./cmd/alchemy-load
  )

  if [[ "$GOOS" == "windows" ]]; then
    (
      cd "$STAGE_DIR"
      zip -qr "${OUT_DIR}/${PKG_NAME}.zip" "$PKG_NAME"
    )
  else
    tar -C "$STAGE_DIR" -czf "${OUT_DIR}/${PKG_NAME}.tar.gz" "$PKG_NAME"
  fi

  rm -rf "$STAGE_DIR"
done

(
  cd "$OUT_DIR"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum alchemy_*.tar.gz alchemy_*.zip > SHA256SUMS
  else
    shasum -a 256 alchemy_*.tar.gz alchemy_*.zip > SHA256SUMS
  fi
)

echo "Release artifacts ready in ${OUT_DIR}:"
ls -lh "$OUT_DIR"
