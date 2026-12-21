# FFmpeg 精简解码组件（`cloudy.media.ffmpeg`）

Cloudy Multi 的可选前置解码插件，为动态壁纸插件（如 **映幕 · Wallpaper Engine**）提供按需裁剪的静态 **LGPL v2.1+** 版 `ffmpeg.exe`。

## 宿主查找优先级
1. 本插件启用状态下的 `bin/ffmpeg.exe`
2. 主程序 `Cloudy-Multi.exe` 同目录的 `ffmpeg.exe`
3. 系统 `PATH` 中的 `ffmpeg`
4. 内置 Windows Media Foundation 原生解码（MP4 及 `scene.pkg` 内嵌 MP4，无需本插件）

## 裁剪范围（纯 LGPL，无 x264/x265）
- **协议**：`file`、`pipe`（已禁用 `network`）
- **解封装**：`mov`（mp4/mov/m4v）、`matroska`（mkv/webm）、`gif`、`image2`
- **解码**：`h264`、`hevc`、`vp8`、`vp9`、`mpeg4`、`gif`、`rawvideo`、`png`、`mjpeg`（可选通过 `ENABLE_AV1=1` 加入 `libdav1d`）
- **输出**：`rawvideo`（`rgba`）
- **滤镜**：`scale`、`crop`、`fps`、`format`
- 已关闭：`ffprobe`、`ffplay`、`avdevice`、`swresample`、`postproc`、`doc`、`debug`

## 构建方式（GitHub Actions 方案 A）
在仓库 Actions 页面手动触发 **`Build FFmpeg Companion Plugin`**（[.github/workflows/build-ffmpeg-plugin.yml](../../../.github/workflows/build-ffmpeg-plugin.yml)），下载 Artifact 中的 `cloudy.media.ffmpeg-1.0.0-win-x64.zip`，在软件 **「插件 → + 添加插件」** 中直接导入即可。

## 许可说明（LGPL v2.1+）
本组件使用 FFmpeg 官方源码按 LGPL v2.1+ 配置编译（未启用 `--enable-gpl` / `--enable-nonfree`），完整编译参数见 `scripts/build-ffmpeg-mini.sh`。FFmpeg 为 Fabrice Bellard 及 FFmpeg 项目贡献者版权所有；对应版本的源码可在 https://github.com/FFmpeg/FFmpeg 获取。
