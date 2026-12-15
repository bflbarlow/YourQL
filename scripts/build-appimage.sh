#!/bin/bash
set -e

PROJECT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
OUTPUT="$PROJECT_DIR/build/bin"

echo "=== Step 1: Generate Wails bindings ==="
cd "$PROJECT_DIR"
export PATH="$HOME/go/bin:$PATH"
wails generate module

echo ""
echo "=== Step 2: Build frontend ==="
cd "$PROJECT_DIR/frontend"
npm run build

echo ""
echo "=== Step 3: Build Docker image ==="
cd "$PROJECT_DIR"
VERSION_TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "dev")
docker build --platform linux/amd64 --build-arg VERSION="$VERSION_TAG" -t yourql-appimage -f Dockerfile.appimage . 2>&1 | tail -20

echo ""
echo "=== Step 4: Extract AppImage ==="
CID=$(docker create yourql-appimage)
# linuxdeploy names the output after the VERSION build arg, so discover the name
# rather than hard-coding it.
APPIMAGE=$(docker run --rm --entrypoint sh yourql-appimage -c 'ls -1 /*.AppImage | head -n1')
NAME=$(basename "$APPIMAGE")
docker cp "$CID:$APPIMAGE" "$OUTPUT/$NAME"
docker rm "$CID" >/dev/null 2>&1
chmod +x "$OUTPUT/$NAME"

echo ""
ls -lh "$OUTPUT/$NAME"
echo ""
echo "Done! Run on Linux: chmod +x $NAME && ./$NAME"