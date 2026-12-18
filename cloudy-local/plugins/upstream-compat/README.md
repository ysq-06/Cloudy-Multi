# Cloudy 上游兼容音源插件集合 (`cloudy` API v1 / `mygo-music` 规范)

本目录提供按 Cloudy 上游（1.5.5 `plugin.json` + ES Module `index.js`）接口规范实现的 5 个独立音源插件：

| 插件目录 | 插件 ID | 名称 | 支持能力 |
|---|---|---|---|
| `cloudy-plugin-qq` | `qq` | QQ 音乐 | 搜索、播放流、歌词、歌单解析、搜索建议 |
| `cloudy-plugin-kugou` | `kugou` | 酷狗音乐 | 搜索、播放流、歌词 |
| `cloudy-plugin-bodian` | `bodian` | 波点音乐 | 搜索、播放流、歌词 |
| `cloudy-plugin-bilibili` | `bilibili` | 哔哩哔哩音乐 | WBI 视频音频搜索、DASH/FLAC 播放流、CC 字幕歌词 |
| `cloudy-plugin-lx` | `lx` | 洛雪自定义音源 | HTTP 自定义音源 (`BaseURL` + `API Key`) 搜索与播放流 |

## 安装与打包

1. **打包全部 `.zip` 安装包**：
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\pack-all.ps1
   ```
   将在 `dist/` 目录下生成 5 个独立 ZIP 文件，zip 根目录即包含 `plugin.json` 与 `index.js`，可直接在上游版 Cloudy 或 Cloudy Multi 的「设置 -> 插件 -> 从文件/文件夹安装」中逐个导入。

2. **单独安装与多插件协同**：
   - 每个插件均可单独导入并使用。
   - 所有插件的 `settings` 均声明了 `"page": "sources"`，安装并启用多个插件后，会在 Cloudy Multi 的「音源管理」设置页中共享同一套音源管理入口、优先级排序、跨源换源与总览控制。
