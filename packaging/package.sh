#!/bin/bash
# usage: package.sh <source dir> <work dir> <output dmg>
set -euo pipefail
SRC=$1 WORK=$2 OUT=$3
HERE=$(cd "$(dirname "$0")" && pwd)
STAGE=$(mktemp -d "$WORK/stage.XXXXXX")
APP="$STAGE/MahsaNG Desktop.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" "$STAGE/icon.iconset"

(cd "$SRC" && MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1 GOARCH=arm64 GOTOOLCHAIN=go1.27.5 \
  go build -trimpath -ldflags="-s -w" -o "$APP/Contents/MacOS/mahsang" ./cmd/mahsang)

xcrun swift "$HERE/icon.swift" "$SRC/internal/ui/artwork.png" "$STAGE/icon.png"
for s in 16 32 128 256 512; do
  sips -z $s $s "$STAGE/icon.png" --out "$STAGE/icon.iconset/icon_${s}x${s}.png" >/dev/null
  sips -z $((s*2)) $((s*2)) "$STAGE/icon.png" --out "$STAGE/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$STAGE/icon.iconset" -o "$APP/Contents/Resources/AppIcon.icns"
cp "$SRC/LICENSE" "$APP/Contents/Resources/LICENSE.txt"
cp "$SRC/LICENSE-MahsaNG_Desktop.txt" "$SRC/LICENSE-WireGuard-Windows.txt" "$APP/Contents/Resources/"

cat > "$APP/Contents/Info.plist" <<'P'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>MahsaNG Desktop</string>
<key>CFBundleDisplayName</key><string>MahsaNG Desktop</string>
<key>CFBundleIdentifier</key><string>net.mahsang.desktop</string>
<key>CFBundleExecutable</key><string>mahsang</string>
<key>CFBundleIconFile</key><string>AppIcon</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>0.5.0</string>
<key>CFBundleVersion</key><string>4</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>LSApplicationCategoryType</key><string>public.app-category.utilities</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
P
codesign --force --sign - "$APP"
codesign --verify --strict "$APP"

mkdir "$STAGE/dmg"
mv "$APP" "$STAGE/dmg/"
ln -s /Applications "$STAGE/dmg/Applications"
hdiutil create -quiet -ov -volname "MahsaNG Desktop" -srcfolder "$STAGE/dmg" -format UDZO "$OUT"
hdiutil verify -quiet "$OUT"
ls -la "$OUT"
echo "app: $STAGE/dmg/MahsaNG Desktop.app"
