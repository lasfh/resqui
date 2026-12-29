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
  amd64) RPM_ARCH="x86_64" ;;
  arm64) RPM_ARCH="aarch64" ;;
  *)
    printf 'erro: arquitetura Linux não suportada: %s (use amd64 ou arm64)\n' "$ARCH" >&2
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

STAGE="$(mktemp -d)"
limpar() {
  rm -rf "$STAGE"
}
trap limpar EXIT

cp "$BIN_SRC_ABS" "$STAGE/resqui"
chmod 0755 "$STAGE/resqui"
cp "$ROOT_DIR/packaging/linux/install.sh" "$STAGE/install.sh"
chmod 0755 "$STAGE/install.sh"
cp "$ROOT_DIR/packaging/linux/resqui.desktop" "$STAGE/resqui.desktop"
cp "$ROOT_DIR/packaging/linux/resqui.png" "$STAGE/resqui.png"
cp "$ROOT_DIR/packaging/linux/resqui.svg" "$STAGE/resqui.svg"
cp "$ROOT_DIR/LICENSE" "$STAGE/LICENSE"
if [ -f "$ROOT_DIR/README.md" ]; then
  cp "$ROOT_DIR/README.md" "$STAGE/README.md"
fi

TAR_OUT="$OUT_DIR_ABS/resqui-${VERSION}-linux-${ARCH}.tar.gz"
rm -f "$TAR_OUT"
tar -czf "$TAR_OUT" -C "$STAGE" .
cp "$ROOT_DIR/packaging/linux/install.sh" "$OUT_DIR_ABS/install.sh"
chmod 0755 "$OUT_DIR_ABS/install.sh"
printf 'pronto: %s\n' "$TAR_OUT"

if [ "${SKIP_NFPM:-0}" = "1" ]; then
  exit 0
fi

NFPM_CMD=""
if command -v nfpm >/dev/null 2>&1; then
  NFPM_CMD="nfpm"
elif command -v go >/dev/null 2>&1; then
  NFPM_CMD="go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.43.0"
else
  if [ "${REQUIRE_NFPM:-0}" = "1" ]; then
    printf 'erro: nfpm não encontrado e REQUIRE_NFPM=1.\n' >&2
    exit 1
  fi
  printf 'aviso: nfpm não encontrado; pulando geração de .deb e .rpm.\n' >&2
  exit 0
fi

DEB_OUT="$OUT_DIR_ABS/resqui_${VERSION}_linux_${ARCH}.deb"
RPM_OUT="$OUT_DIR_ABS/resqui-${VERSION}-1.${RPM_ARCH}.rpm"
rm -f "$DEB_OUT" "$RPM_OUT"

NFPM_CFG="$STAGE/nfpm.yaml"
NFPM_ARCH="$ARCH" NFPM_VERSION="$VERSION" NFPM_BIN="$STAGE/resqui" awk '
  function trocar(texto, alvo, valor,    pos, saida) {
    saida = ""
    while ((pos = index(texto, alvo)) > 0) {
      saida = saida substr(texto, 1, pos - 1) valor
      texto = substr(texto, pos + length(alvo))
    }
    return saida texto
  }
  {
    $0 = trocar($0, "${NFPM_ARCH}", ENVIRON["NFPM_ARCH"])
    $0 = trocar($0, "${NFPM_VERSION}", ENVIRON["NFPM_VERSION"])
    $0 = trocar($0, "${NFPM_BIN}", ENVIRON["NFPM_BIN"])
    print
  }
' "$ROOT_DIR/packaging/nfpm.yaml" > "$NFPM_CFG"

(
  cd "$ROOT_DIR"
  $NFPM_CMD package -f "$NFPM_CFG" -p deb -t "$DEB_OUT"
  $NFPM_CMD package -f "$NFPM_CFG" -p rpm -t "$RPM_OUT"
)

printf 'pronto: %s\n' "$DEB_OUT"
printf 'pronto: %s\n' "$RPM_OUT"
