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

if [ ! -f "$BIN_SRC" ]; then
  printf 'erro: binário não encontrado: %s\n' "$BIN_SRC" >&2
  exit 1
fi

ROOT_DIR="$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)"
VERSION="$("$ROOT_DIR/packaging/scripts/semver.sh" "$RAW_VERSION")"
mkdir -p "$OUT_DIR"
OUT_DIR_ABS="$(CDPATH='' cd -- "$OUT_DIR" && pwd)"

STAGE="$(mktemp -d)"
limpar() {
  rm -rf "$STAGE"
}
trap limpar EXIT

APP="$STAGE/Resqui.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$ROOT_DIR/packaging/Info.plist" "$APP/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$VERSION" "$APP/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$VERSION" "$APP/Contents/Info.plist"
cp "$ROOT_DIR/packaging/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
cp "$BIN_SRC" "$APP/Contents/MacOS/resqui"
chmod 0755 "$APP/Contents/MacOS/resqui"

if [ -n "${APPLE_SIGN_IDENTITY:-}" ]; then
  codesign --force --deep --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$APP"
else
  codesign --force --deep --sign - "$APP"
fi

ZIP_OUT="$OUT_DIR_ABS/resqui-${VERSION}-darwin-${ARCH}.app.zip"
DMG_OUT="$OUT_DIR_ABS/resqui-${VERSION}-darwin-${ARCH}.dmg"

rm -f "$ZIP_OUT" "$DMG_OUT"
ditto -c -k --sequesterRsrc --keepParent "$APP" "$ZIP_OUT"

DMG_STAGE="$STAGE/dmg"
mkdir -p "$DMG_STAGE"
cp -R "$APP" "$DMG_STAGE/Resqui.app"
ln -s /Applications "$DMG_STAGE/Applications"

STAGE_MB="$(find "$DMG_STAGE" -type f -exec stat -f '%z' {} + | awk '{s += $1} END {printf "%d\n", int(s / 1048576) + 1}')"
DMG_MB=$((STAGE_MB + 128))
if [ "$DMG_MB" -lt 200 ]; then
  DMG_MB=200
fi

tentativa=1
while :; do
  rm -f "$DMG_OUT"
  if hdiutil create -volname "Resqui" -fs HFS+ -size "${DMG_MB}m" -srcfolder "$DMG_STAGE" -ov -format UDZO "$DMG_OUT" >/dev/null; then
    break
  fi
  if [ "$tentativa" -ge 3 ]; then
    printf 'erro: falha ao criar DMG após %d tentativas: %s\n' "$tentativa" "$DMG_OUT" >&2
    exit 1
  fi
  tentativa=$((tentativa + 1))
  sleep 2
done

printf 'pronto: %s\n' "$ZIP_OUT"
printf 'pronto: %s\n' "$DMG_OUT"
