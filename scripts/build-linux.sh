#!/bin/bash
set -e

echo "=== YourQL Linux + AppImage Builder ==="
echo ""

# ---- 1. Install dependencies ----
echo "[1/5] Installing system dependencies..."
sudo apt-get update -qq

# Wails' Linux webview backend is WebKitGTK. Use the 4.1 ABI (available on
# Ubuntu 22.04+, Debian 12+, Fedora 39+, Arch); the AppImage's AppRun checks
# for libwebkit2gtk-4.1.so.0 at runtime.
WEBKIT_PKG="libwebkit2gtk-4.1-dev"
WEBKIT_TAG="webkit2_41"

sudo apt-get install -y -qq build-essential libgtk-3-dev $WEBKIT_PKG imagemagick wget curl

# ---- 2. Install Go ----
if ! command -v go &>/dev/null; then
    echo "[2/5] Installing Go..."
    curl -fsSL https://go.dev/dl/go1.23.0.linux-amd64.tar.gz | sudo tar -C /usr/local -xz
    echo 'export PATH="/usr/local/go/bin:$HOME/go/bin:$PATH"' >> ~/.bashrc
    export PATH="/usr/local/go/bin:$HOME/go/bin:$PATH"
else
    echo "[2/5] Go already installed: $(go version)"
    export PATH="$HOME/go/bin:$PATH"
fi

# ---- 3. Install Node ----
if ! command -v node &>/dev/null; then
    echo "[3/5] Installing Node.js..."
    curl -fsSL https://deb.nodesource.com/setup_20.x | sudo bash -
    sudo apt-get install -y -qq nodejs
else
    echo "[3/5] Node already installed: $(node --version)"
fi

# ---- 4. Build the app ----
echo "[4/5] Cloning and building YourQL..."
if [ ! -d YourQL ]; then
    git clone https://github.com/bflbarlow/YourQL.git
fi
cd YourQL
git pull

# Build the binary
VERSION_TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "dev")
go install github.com/wailsapp/wails/v2/cmd/wails@v2.13.0
if [ -n "$WEBKIT_TAG" ]; then
    WEBKIT_FLAGS="-tags $WEBKIT_TAG"
else
    WEBKIT_FLAGS=""
fi
wails build -platform linux/amd64 $WEBKIT_FLAGS -ldflags "-X main.appVersion=$VERSION_TAG"

# ---- 5. Package as AppImage ----
echo "[5/5] Packaging AppImage..."

# The AppImage ships the app only — GTK3 and WebKitGTK come from the system.
# WebKitGTK cannot be bundled: its helper processes are launched from a
# hardcoded absolute path and must match the library exactly. See
# scripts/AppDir/AppRun for the runtime dependency check.
mkdir -p AppDir/usr/bin AppDir/usr/share/applications AppDir/usr/share/icons/hicolor/256x256/apps

cp build/bin/YourQL AppDir/usr/bin/yourql
chmod +x AppDir/usr/bin/yourql

cp scripts/AppDir/AppRun AppDir/AppRun
cp scripts/AppDir/usr/share/applications/yourql.desktop AppDir/usr/share/applications/yourql.desktop
chmod +x AppDir/AppRun

ln -sf usr/share/applications/yourql.desktop AppDir/yourql.desktop

# Generate icon
convert -size 256x256 xc:'#1a1a1a' \
    -fill '#0288d1' -draw 'roundrectangle 48,48 208,208 24,24' \
    -fill white -font DejaVu-Sans-Bold -pointsize 110 -gravity center -annotate 0 'YQ' \
    AppDir/usr/share/icons/hicolor/256x256/apps/yourql.png
ln -sf usr/share/icons/hicolor/256x256/apps/yourql.png AppDir/yourql.png

# appimagetool only packages the AppDir (it does not copy the library stack).
wget -q -O appimagetool.AppImage \
    https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage
chmod +x appimagetool.AppImage
./appimagetool.AppImage --appimage-extract >/dev/null 2>&1
ARCH=x86_64 ./squashfs-root/AppRun AppDir "YourQL-${VERSION_TAG}-x86_64.AppImage"

echo ""
echo "=== Done! ==="
ls -lh YourQL-*.AppImage
echo ""
echo "Run: chmod +x YourQL-*.AppImage && ./YourQL-*.AppImage"