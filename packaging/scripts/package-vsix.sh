#!/bin/sh
set -eu

if [ "$#" -lt 3 ] || [ "$#" -gt 4 ]; then
  printf 'uso: %s <target> <binary-path> <out-dir> [version]\n' "$0" >&2
  exit 1
fi

TARGET="$1"
BIN_SRC="$2"
OUT_DIR="$3"
VERSION_ARG="${4:-}"
VSCE_VERSION="4.1.1"

case "$TARGET" in
  darwin-arm64|darwin-x64|linux-x64|linux-arm64) BIN_NAME="resqui" ;;
  win32-x64|win32-arm64) BIN_NAME="resqui.exe" ;;
  *)
    printf 'erro: target inválido para VSIX: %s\n' "$TARGET" >&2
    exit 1
    ;;
esac

if [ ! -f "$BIN_SRC" ]; then
  printf 'erro: binário não encontrado: %s\n' "$BIN_SRC" >&2
  exit 1
fi

ROOT_DIR="$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)"
VSCODE_DIR="$ROOT_DIR/vscode"
mkdir -p "$OUT_DIR"
OUT_DIR_ABS="$(CDPATH='' cd -- "$OUT_DIR" && pwd)"
BIN_SRC_ABS="$(CDPATH='' cd -- "$(dirname -- "$BIN_SRC")" && pwd)/$(basename -- "$BIN_SRC")"

caminho_nativo() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -w "$1"
  else
    printf '%s\n' "$1"
  fi
}

PKG_JSON="$VSCODE_DIR/package.json"
PKG_JSON_NATIVO="$(caminho_nativo "$PKG_JSON")"
PKG_BACKUP=""
limpar() {
  if [ -n "$PKG_BACKUP" ] && [ -f "$PKG_BACKUP" ]; then
    mv -f "$PKG_BACKUP" "$PKG_JSON"
  fi
}
trap limpar EXIT

if [ -n "$VERSION_ARG" ]; then
  SEMVER="$("$ROOT_DIR/packaging/scripts/semver.sh" "$VERSION_ARG")"
else
  SEMVER="$(node -p "JSON.parse(require('node:fs').readFileSync(process.argv[1], 'utf8')).version" "$PKG_JSON_NATIVO")"
fi

if [ -n "$VERSION_ARG" ]; then
  PKG_BACKUP="$(mktemp)"
  cp "$PKG_JSON" "$PKG_BACKUP"
  node -e "
    const fs = require('node:fs');
    const p = process.argv[1];
    const v = process.argv[2];
    const pkg = JSON.parse(fs.readFileSync(p, 'utf8'));
    pkg.version = v;
    fs.writeFileSync(p, JSON.stringify(pkg, null, 2) + '\n');
  " "$PKG_JSON_NATIVO" "$SEMVER"
fi

rm -rf "$VSCODE_DIR/bin" "$VSCODE_DIR/out"
mkdir -p "$VSCODE_DIR/bin"
cp "$BIN_SRC_ABS" "$VSCODE_DIR/bin/$BIN_NAME"
chmod 0755 "$VSCODE_DIR/bin/$BIN_NAME"

(cd "$VSCODE_DIR" && npm run compile)
OUT_FILE="$OUT_DIR_ABS/resqui-${TARGET}-${SEMVER}.vsix"
OUT_FILE_NATIVO="$(caminho_nativo "$OUT_FILE")"
(cd "$VSCODE_DIR" && npx --yes "@vscode/vsce@${VSCE_VERSION}" package --target "$TARGET" --no-dependencies --out "$OUT_FILE_NATIVO")
printf 'pronto: %s\n' "$OUT_FILE"
