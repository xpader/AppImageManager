#!/usr/bin/env bash
# 将 mygo 构建产物打包为 Type 2 AppImage（仓库发行格式的唯一打包方式）。
#
# 用法：scripts/build-appimage.sh
# 前置条件：mksquashfs（squashfs-tools）；tools/runtime-x86_64 缺失时自动下载。
#
# Type 2 AppImage 的结构 = runtime 前缀 + squashfs 镜像，两者拼接即可，
# 无需 appimagetool（其 continuous 构建在本机存在运行时问题）。
set -euo pipefail

cd "$(dirname "$0")/.."

VERSION=$(grep -o '"version": *"[^"]*"' mygo.json | cut -d'"' -f4)
ARCH=$(uname -m)
SLUG="AppImageManager-${VERSION}-${ARCH}"

echo "==> mygo build（版本 ${VERSION}）"
go tool mygo build

BUILD=build/linux-amd64
APPDIR=$(mktemp -d /tmp/appdir.XXXXXX)
trap 'rm -rf "$APPDIR"' EXIT

echo "==> 组装 AppDir"
install -m 755 "$BUILD/appimagemanager" "$APPDIR/appimagemanager"
install -m 644 "$BUILD/appimagemanager.png" "$APPDIR/appimagemanager.png"
cat > "$APPDIR/appimagemanager.desktop" << 'EOF'
[Desktop Entry]
Type=Application
Name=AppImageManager
Comment=Linux AppImage manager
Exec=appimagemanager
Icon=appimagemanager
Categories=Utility;
Terminal=false
StartupNotify=true
EOF
ln -sf appimagemanager.png "$APPDIR/.DirIcon"
install -m 755 tools/AppRun "$APPDIR/AppRun"

RUNTIME=tools/runtime-x86_64
if [ ! -f "$RUNTIME" ]; then
    echo "==> 下载 AppImageKit runtime"
    PROXY_ARGS=()
    [ -n "${AIM_PROXY:-}" ] && PROXY_ARGS=(--proxy "$AIM_PROXY")
    curl "${PROXY_ARGS[@]}" -L --max-time 300 \
        -o "$RUNTIME" \
        https://github.com/AppImage/AppImageKit/releases/download/continuous/runtime-x86_64
    chmod 644 "$RUNTIME"
fi

echo "==> mksquashfs + 拼接 runtime"
SQ=$(mktemp /tmp/appimg.XXXXXX.squashfs)
trap 'rm -rf "$APPDIR" "$SQ"' EXIT
mksquashfs "$APPDIR" "$SQ" -comp gzip -noappend > /dev/null

OUT="build/linux-amd64/${SLUG}.AppImage"
mkdir -p build/linux-amd64
cat "$RUNTIME" "$SQ" > "$OUT"
chmod 755 "$OUT"

echo "==> 完成：$OUT"
"$OUT" --appimage-version | head -1
