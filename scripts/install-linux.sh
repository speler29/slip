#!/usr/bin/env bash
set -euo pipefail

REPO="${SLIP_REPO:-speler29/slip}"
INSTALL_DIR="${SLIP_INSTALL_DIR:-$HOME/.local/bin}"
SYSTEM_INSTALL=0

usage() {
  cat <<EOF
Install slip CLI from GitHub Releases.

Usage: $0 [--system]

Default install path: ~/.local/bin/slip
With --system:        /usr/local/bin/slip (may require sudo)

Environment:
  SLIP_REPO          GitHub repo (default: speler29/slip)
  SLIP_VERSION       Tag to install (default: latest)
  SLIP_INSTALL_DIR   Override install directory
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  usage
  exit 0
fi
if [[ "${1:-}" == "--system" ]]; then
  SYSTEM_INSTALL=1
  INSTALL_DIR="/usr/local/bin"
fi

need() { command -v "$1" >/dev/null || { echo "missing dependency: $1" >&2; exit 1; }; }
need curl
need sha256sum

ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "unsupported arch: $ARCH" >&2; exit 1 ;;
esac
OS=linux
ASSET="slip_${OS}_${ARCH}"

if [[ -n "${SLIP_VERSION:-}" ]]; then
  TAG="$SLIP_VERSION"
  BASE="https://github.com/${REPO}/releases/download/${TAG}"
else
  BASE="https://github.com/${REPO}/releases/latest/download"
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

echo "Downloading ${ASSET} and SHA256SUMS..."
curl -fsSL "$BASE/SHA256SUMS" -o "$TMP/SHA256SUMS"
curl -fsSL "$BASE/$ASSET" -o "$TMP/$ASSET"

echo "Verifying checksum..."
(cd "$TMP" && sha256sum -c --ignore-missing SHA256SUMS)

mkdir -p "$INSTALL_DIR"
TARGET="$INSTALL_DIR/slip"
if [[ -f "$TARGET" ]]; then
  mv "$TARGET" "$TARGET.bak"
fi
install -m 0755 "$TMP/$ASSET" "$TARGET"
echo "Installed: $TARGET"
echo "Config is never overwritten. Run: slip configure"
if [[ "$SYSTEM_INSTALL" -eq 1 && ! -w "$INSTALL_DIR" ]]; then
  echo "Note: system install may require sudo."
fi
