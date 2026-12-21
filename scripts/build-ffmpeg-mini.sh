#!/usr/bin/env bash
# Builds a minimal, static, LGPL v2.1+ ffmpeg.exe tailored specifically for
# Cloudy Multi's backdrop video pipeline (plugin_backdrop.go), then packages it
# as the optional prerequisite plugin `cloudy.media.ffmpeg`.
#
# Expected environment: MSYS2 MINGW64 (x86_64-w64-mingw32).
# Optional env vars:
#   FFMPEG_TAG   FFmpeg git tag (default: n7.1.1)
#   ENABLE_AV1   Set to 1 to link static libdav1d for AV1 decoding (default: 0)
#   OUT_DIR      Output directory for ffmpeg.exe and plugin zip (default: dist/ffmpeg-plugin)
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
FFMPEG_TAG="${FFMPEG_TAG:-n7.1.1}"
ENABLE_AV1="${ENABLE_AV1:-0}"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/dist/ffmpeg-plugin}"
WORK_DIR="${WORK_DIR:-$REPO_ROOT/build/ffmpeg-mini}"
SRC_DIR="$WORK_DIR/ffmpeg-$FFMPEG_TAG"
PLUGIN_SRC="$REPO_ROOT/cloudy-local/plugins/addons/cloudy.media.ffmpeg"
PLUGIN_VER="$(sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$PLUGIN_SRC/manifest.json" | head -n1)"
PLUGIN_VER="${PLUGIN_VER:-1.0.0}"

mkdir -p "$WORK_DIR" "$OUT_DIR"

if [[ ! -d "$SRC_DIR" ]]; then
  echo ">>> Cloning FFmpeg $FFMPEG_TAG..."
  git clone --depth 1 --branch "$FFMPEG_TAG" https://github.com/FFmpeg/FFmpeg.git "$SRC_DIR"
fi

EXTRA_FLAGS=()
if [[ "$ENABLE_AV1" == "1" ]]; then
  EXTRA_FLAGS+=(--enable-libdav1d --enable-decoder=libdav1d)
fi

BUILD_DIR="$WORK_DIR/obj"
rm -rf "$BUILD_DIR"
mkdir -p "$BUILD_DIR"
cd "$BUILD_DIR"

echo ">>> Configuring minimal LGPL FFmpeg ($FFMPEG_TAG, ENABLE_AV1=$ENABLE_AV1)..."
"$SRC_DIR/configure" \
  --target-os=mingw32 \
  --arch=x86_64 \
  --prefix="$WORK_DIR/install" \
  --enable-static \
  --disable-shared \
  --enable-small \
  --disable-doc \
  --disable-debug \
  --disable-network \
  --disable-autodetect \
  --disable-all \
  --enable-ffmpeg \
  --enable-avcodec \
  --enable-avformat \
  --enable-avutil \
  --enable-swscale \
  --enable-avfilter \
  --enable-w32threads \
  --disable-pthreads \
  --enable-zlib \
  --enable-protocol=file,pipe \
  --enable-demuxer=mov,matroska,gif,image2 \
  --enable-parser=h264,hevc,vp8,vp9,mpeg4video,av1 \
  --enable-decoder=h264,hevc,vp8,vp9,mpeg4,gif,rawvideo,png,mjpeg \
  --enable-encoder=rawvideo \
  --enable-muxer=rawvideo \
  --enable-filter=scale,crop,fps,format \
  --extra-cflags="-Os" \
  --extra-ldflags="-static -s" \
  --pkg-config-flags="--static" \
  "${EXTRA_FLAGS[@]}"

echo ">>> Building ffmpeg.exe..."
JOBS="$(nproc 2>/dev/null || echo 4)"
make -j"$JOBS" ffmpeg.exe
strip --strip-all ffmpeg.exe || true

cp -f ffmpeg.exe "$OUT_DIR/ffmpeg.exe"

echo ">>> Smoke-checking ffmpeg.exe capabilities..."
"$OUT_DIR/ffmpeg.exe" -hide_banner -version | head -n 4
for cap in "decoders:h264" "decoders:hevc" "decoders:vp9" "decoders:vp8" "demuxers:mov" "demuxers:matroska" "muxers:rawvideo" "filters:scale" "filters:crop" "filters:fps" "filters:format" "protocols:file" "protocols:pipe"; do
  kind="${cap%%:*}"
  name="${cap##*:}"
  if ! "$OUT_DIR/ffmpeg.exe" -hide_banner -"$kind" 2>/dev/null | grep -qw "$name"; then
    echo "ERROR: missing required capability $kind:$name" >&2
    exit 1
  fi
done

SIZE_BYTES="$(stat -c%s "$OUT_DIR/ffmpeg.exe" 2>/dev/null || wc -c < "$OUT_DIR/ffmpeg.exe")"
echo ">>> ffmpeg.exe size: $SIZE_BYTES bytes"

STAGE="$WORK_DIR/plugin-stage"
rm -rf "$STAGE"
mkdir -p "$STAGE/bin"
cp -f "$PLUGIN_SRC/manifest.json" "$PLUGIN_SRC/index.js" "$PLUGIN_SRC/README.md" "$STAGE/"
cp -f "$OUT_DIR/ffmpeg.exe" "$STAGE/bin/ffmpeg.exe"

ZIP_NAME="cloudy.media.ffmpeg-${PLUGIN_VER}-win-x64.zip"
ZIP_PATH="$OUT_DIR/$ZIP_NAME"
rm -f "$ZIP_PATH"

if command -v python3 >/dev/null 2>&1; then
  PY=python3
elif command -v python >/dev/null 2>&1; then
  PY=python
else
  PY=""
fi

if [[ -n "$PY" ]]; then
  "$PY" - "$STAGE" "$ZIP_PATH" <<'PYEOF'
import os, sys, zipfile
stage, out_zip = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(out_zip, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
    for root, _, files in os.walk(stage):
        for fn in sorted(files):
            full = os.path.join(root, fn)
            rel = os.path.relpath(full, stage).replace(os.sep, "/")
            zf.write(full, rel)
PYEOF
else
  echo "ERROR: python not found to package zip" >&2
  exit 1
fi

(
  cd "$OUT_DIR"
  sha256sum ffmpeg.exe "$ZIP_NAME" > SHA256SUMS.txt
  cat SHA256SUMS.txt
)
echo ">>> Done: $ZIP_PATH"
