#!/usr/bin/env sh
# Cross-build Showcard Windows x64 binaries with embedded icon/version resources:
#   - Showcard-<version>-Setup-x64.exe  (solid-zstd graphical self-extracting installer)
#   - Showcard-<version>-Windows-x64.zip (portable archive with icon-embedded Showcard.exe)
#
# Usage:
#   cd desktop && sh tools/win-installer/build.sh [--version 0.1.0-beta] [--out dist]
set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
DESKTOP_DIR="$(cd "$SCRIPT_DIR/../.." && pwd)"
REPO_ROOT="$(cd "$DESKTOP_DIR/.." && pwd)"

VERSION="0.1.0-beta"
OUT_DIR="$DESKTOP_DIR/dist"

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version)
      VERSION="$2"
      shift 2
      ;;
    --out)
      OUT_DIR="$2"
      shift 2
      ;;
    -h|--help)
      echo "Usage: sh tools/win-installer/build.sh [--version 0.1.0-beta] [--out dist]"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

case "$OUT_DIR" in
  /*) ;;
  *) OUT_DIR="$DESKTOP_DIR/$OUT_DIR" ;;
esac

STAGE="$(mktemp -d "${TMPDIR:-/tmp}/showcard-win-build.XXXXXX")"
APP_SYSO="$DESKTOP_DIR/rsrc_windows_amd64.syso"
SETUP_SYSO="$DESKTOP_DIR/tools/win-installer/cmd/setup/rsrc_windows_amd64.syso"
SFX_SYSO="$DESKTOP_DIR/tools/win-installer/cmd/sfx/rsrc_windows_amd64.syso"

cleanup() {
  rm -f "$APP_SYSO" "$SETUP_SYSO" "$SFX_SYSO"
  rm -rf "$STAGE"
}
trap cleanup EXIT INT TERM

mkdir -p "$OUT_DIR" "$STAGE/win"
cd "$DESKTOP_DIR"

ICON_PNG="$DESKTOP_DIR/resources/icon.png"
SETUP_EXE_NAME="Showcard-${VERSION}-Setup-x64.exe"
ZIP_NAME="Showcard-${VERSION}-Windows-x64.zip"

echo "=== 1. Generate Windows PE resources (.syso) ==="
go run ./tools/win-installer/cmd/winres \
  -icon "$ICON_PNG" -arch amd64 -version "$VERSION" \
  -id org.showcard.desktop -name "Showcard" -exe "Showcard.exe" -company "Showcard" \
  -out "$APP_SYSO"

go run ./tools/win-installer/cmd/winres \
  -icon "$ICON_PNG" -arch amd64 -version "$VERSION" \
  -id org.showcard.installer -name "Showcard Setup" -exe "Uninstall.exe" -company "Showcard" \
  -out "$SETUP_SYSO"

go run ./tools/win-installer/cmd/winres \
  -icon "$ICON_PNG" -arch amd64 -version "$VERSION" \
  -id org.showcard.installer -name "Showcard Setup" -exe "$SETUP_EXE_NAME" -company "Showcard" \
  -out "$SFX_SYSO"

echo "=== 2. Cross-compile Windows x64 binaries (-trimpath -s -w -H=windowsgui) ==="
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$STAGE/Showcard.exe" .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$STAGE/setup.exe" ./tools/win-installer/cmd/setup
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o "$STAGE/sfx.exe" ./tools/win-installer/cmd/sfx

if [ -n "${USER:-}" ]; then
  for bin in "$STAGE/Showcard.exe" "$STAGE/setup.exe" "$STAGE/sfx.exe"; do
    if strings "$bin" | grep -qi "$USER"; then
      echo "ERROR: local username leaked into $bin" >&2
      exit 1
    fi
  done
  echo "WIN_BINARIES_CLEAN=1"
fi

echo "=== 3. Pack solid-zstd self-extracting installer ==="
go run ./tools/win-installer/cmd/pack \
  -sfx "$STAGE/sfx.exe" \
  -stub "$STAGE/setup.exe" \
  -payload "$STAGE/Showcard.exe" \
  -version "$VERSION" \
  -app-name "Showcard" \
  -identifier "org.showcard.desktop" \
  -install-dir-name "Showcard" \
  -exe-name "Showcard.exe" \
  -out "$OUT_DIR/$SETUP_EXE_NAME"

echo "=== 4. Package portable Windows x64 zip ==="
cp "$STAGE/Showcard.exe" "$STAGE/win/Showcard.exe"
cp "$REPO_ROOT/LICENSE-CODE" "$STAGE/win/LICENSE"
cp "$DESKTOP_DIR/README.md" "$STAGE/win/README.md"
rm -f "$OUT_DIR/$ZIP_NAME"
(cd "$STAGE/win" && zip -q -r "$OUT_DIR/$ZIP_NAME" Showcard.exe LICENSE README.md)

echo "=== 5. Checksums ==="
(cd "$OUT_DIR" && shasum -a 256 "$SETUP_EXE_NAME" "$ZIP_NAME")
ls -lh "$OUT_DIR/$SETUP_EXE_NAME" "$OUT_DIR/$ZIP_NAME"
echo "WIN_INSTALLER_BUILD_OK=1"
