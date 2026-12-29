#!/bin/sh
set -eu

if [ "$#" -ne 4 ]; then
  printf 'uso: %s <binary-path> <arch> <version> <out-dir>\n' "$0" >&2
  exit 1
fi

BIN_SRC="$1"
ARCH="$2"
RAW_VERSION="$3"
OUT_DIR="$4"

case "$ARCH" in
  amd64) INNO_ARCH="x64compatible" ;;
  arm64) INNO_ARCH="arm64" ;;
  *)
    printf 'erro: arquitetura Windows não suportada: %s (use amd64 ou arm64)\n' "$ARCH" >&2
    exit 1
    ;;
esac

if [ ! -f "$BIN_SRC" ]; then
  printf 'erro: binário não encontrado: %s\n' "$BIN_SRC" >&2
  exit 1
fi

ROOT_DIR="$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)"
VERSION="$("$ROOT_DIR/packaging/scripts/semver.sh" "$RAW_VERSION")"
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

STAGE="$(mktemp -d)"
limpar() {
  rm -rf "$STAGE"
}
trap limpar EXIT

cp "$BIN_SRC_ABS" "$STAGE/resqui.exe"
cp "$ROOT_DIR/LICENSE" "$STAGE/LICENSE"
ZIP_OUT="$OUT_DIR_ABS/resqui-${VERSION}-windows-${ARCH}.zip"
rm -f "$ZIP_OUT"
if command -v zip >/dev/null 2>&1; then
  (cd "$STAGE" && zip -q "$ZIP_OUT" resqui.exe LICENSE)
else
  STAGE_WIN="$(caminho_nativo "$STAGE")" \
  ZIP_WIN="$(caminho_nativo "$ZIP_OUT")" \
  powershell.exe -NoProfile -Command 'Compress-Archive -Force -Path ($env:STAGE_WIN + "\*") -DestinationPath $env:ZIP_WIN'
fi
printf 'pronto: %s\n' "$ZIP_OUT"

ISCC="${ISCC_BIN:-}"
if [ -z "$ISCC" ]; then
  if [ -x "/c/Program Files (x86)/Inno Setup 6/ISCC.exe" ]; then
    ISCC="/c/Program Files (x86)/Inno Setup 6/ISCC.exe"
  elif [ -x "/c/Program Files/Inno Setup 6/ISCC.exe" ]; then
    ISCC="/c/Program Files/Inno Setup 6/ISCC.exe"
  elif command -v iscc >/dev/null 2>&1; then
    ISCC="$(command -v iscc)"
  elif command -v ISCC.exe >/dev/null 2>&1; then
    ISCC="$(command -v ISCC.exe)"
  fi
fi

if [ -z "$ISCC" ]; then
  if [ "${REQUIRE_ISCC:-0}" = "1" ]; then
    printf 'erro: ISCC (Inno Setup 6) não encontrado e REQUIRE_ISCC=1.\n' >&2
    exit 1
  fi
  printf 'aviso: ISCC (Inno Setup 6) não encontrado; pulando instalador .exe.\n' >&2
  exit 0
fi

SETUP_BASE="resqui-${VERSION}-windows-${ARCH}-setup"
BIN_NATIVO="$(caminho_nativo "$BIN_SRC_ABS")"
OUT_NATIVO="$(caminho_nativo "$OUT_DIR_ABS")"
ISS_NATIVO="$(caminho_nativo "$ROOT_DIR/packaging/windows/resqui.iss")"
MSYS2_ARG_CONV_EXCL="*" "$ISCC" \
  "/DMyAppVersion=$VERSION" \
  "/DMyAppArch=$INNO_ARCH" \
  "/DMyBinPath=$BIN_NATIVO" \
  "/DMyOutDir=$OUT_NATIVO" \
  "/DMyOutName=$SETUP_BASE" \
  "$ISS_NATIVO"
printf 'pronto: %s/%s.exe\n' "$OUT_DIR_ABS" "$SETUP_BASE"
