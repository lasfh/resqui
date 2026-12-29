#!/bin/sh
set -eu

REPO="${RESQUI_REPO:-lasfh/resqui}"
PREFIX="${PREFIX:-$HOME/.local}"
DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}"
BIN_DIR="$PREFIX/bin"
BIN_PATH="$BIN_DIR/resqui"
APP_DIR="$DATA_HOME/applications"
ICON_PNG_DIR="$DATA_HOME/icons/hicolor/256x256/apps"
ICON_SVG_DIR="$DATA_HOME/icons/hicolor/scalable/apps"

if [ "${1:-}" = "--uninstall" ]; then
  rm -f "$BIN_PATH" "$APP_DIR/resqui.desktop" "$ICON_PNG_DIR/resqui.png" "$ICON_SVG_DIR/resqui.svg"
  if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true
  fi
  if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -f -t "$DATA_HOME/icons/hicolor" >/dev/null 2>&1 || true
  fi
  printf 'Resqui removed from %s\n' "$PREFIX"
  exit 0
fi

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  cat <<EOF
Usage: ./install.sh [--uninstall]

Optional environment variables:
  PREFIX          Base installation directory (default: \$HOME/.local)
  XDG_DATA_HOME   Freedesktop data directory (default: \$HOME/.local/share)
  RESQUI_REPO     GitHub repository (default: lasfh/resqui)
  RESQUI_VERSION  Specific release version (e.g. v0.1.0; default: latest)
EOF
  exit 0
fi

SCRIPT_DIR="$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)"
TMP_DIR=""
cleanup() {
  if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}
trap cleanup EXIT

verify_sha256() {
  file="$1"
  expected="$2"
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print $1}')"
  else
    printf 'warning: sha256sum/shasum not found; skipping integrity check.\n' >&2
    return 0
  fi
  if [ "$actual" != "$expected" ]; then
    printf 'error: invalid checksum for %s\n  expected: %s\n  actual:   %s\n' "$file" "$expected" "$actual" >&2
    exit 1
  fi
}

download() {
  url="$1"
  dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    printf 'error: please install curl or wget to download Resqui.\n' >&2
    exit 1
  fi
}

if [ -f "$SCRIPT_DIR/resqui" ] && [ -f "$SCRIPT_DIR/resqui.desktop" ]; then
  SRC_DIR="$SCRIPT_DIR"
else
  case "$(uname -m)" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *)
      printf 'error: unsupported architecture: %s\n' "$(uname -m)" >&2
      exit 1
      ;;
  esac
  if [ -n "${RESQUI_VERSION:-}" ]; then
    BASE_URL="https://github.com/$REPO/releases/download/$RESQUI_VERSION"
  else
    BASE_URL="https://github.com/$REPO/releases/latest/download"
  fi
  TMP_DIR="$(mktemp -d)"
  CHECKSUMS="$TMP_DIR/checksums.txt"
  printf 'Downloading checksums from %s...\n' "$BASE_URL"
  download "$BASE_URL/checksums.txt" "$CHECKSUMS"
  TAR_NAME="$(awk -v suffix="-linux-${ARCH}.tar.gz" 'index($2, suffix) && substr($2, length($2)-length(suffix)+1) == suffix {print $2; exit}' "$CHECKSUMS")"
  if [ -z "$TAR_NAME" ]; then
    printf 'error: package linux-%s.tar.gz not found in checksums.txt\n' "$ARCH" >&2
    exit 1
  fi
  EXPECTED="$(awk -v name="$TAR_NAME" '$2 == name {print $1; exit}' "$CHECKSUMS")"
  printf 'Downloading %s...\n' "$TAR_NAME"
  download "$BASE_URL/$TAR_NAME" "$TMP_DIR/$TAR_NAME"
  verify_sha256 "$TMP_DIR/$TAR_NAME" "$EXPECTED"
  mkdir -p "$TMP_DIR/extracted"
  tar -xzf "$TMP_DIR/$TAR_NAME" -C "$TMP_DIR/extracted"
  SRC_DIR="$TMP_DIR/extracted"
fi

mkdir -p "$BIN_DIR" "$APP_DIR" "$ICON_PNG_DIR" "$ICON_SVG_DIR"
install -m 0755 "$SRC_DIR/resqui" "$BIN_PATH"
install -m 0644 "$SRC_DIR/resqui.png" "$ICON_PNG_DIR/resqui.png"
install -m 0644 "$SRC_DIR/resqui.svg" "$ICON_SVG_DIR/resqui.svg"

# Rewrite Exec and TryExec with the chosen absolute path so the launcher
# and "resqui mcp" always point to this binary.
ESCAPED_BIN="$(printf '%s' "$BIN_PATH" | sed 's/[&|\\]/\\&/g')"
sed \
  -e "s|^Exec=.*|Exec=$ESCAPED_BIN -open|" \
  -e "s|^TryExec=.*|TryExec=$ESCAPED_BIN|" \
  "$SRC_DIR/resqui.desktop" > "$APP_DIR/resqui.desktop"
chmod 0644 "$APP_DIR/resqui.desktop"

if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database "$APP_DIR" >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -f -t "$DATA_HOME/icons/hicolor" >/dev/null 2>&1 || true
fi

printf 'Resqui installed at %s\n' "$BIN_PATH"
case ":${PATH:-}:" in
  *":$BIN_DIR:"*) ;;
  *) printf 'Tip: add %s to your PATH to use "resqui" and "resqui mcp" in your terminal.\n' "$BIN_DIR" ;;
esac
