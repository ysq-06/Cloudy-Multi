# Cloudy 上游兼容音源插件集合 (`cloudy` API v1 / `mygo-music` 规范)

本目录提供按 Cloudy 上游（1.5.5 `plugin.json` + ES Module `index.js`）接口规范实现的 6 个独立音源插件，可**直接在原版上游 Cloudy 1.5.5** 与 **Cloudy Multi** 中导入使用：

| 插件目录 | 插件 ID | 名称 | 支持能力 | 原版 Cloudy 1.5.5 登录/导入方式 |
|---|---|---|---|---|
| `cloudy-plugin-qq` | `qq` | QQ 音乐 | 搜索 / 播放 / 歌词 / 歌单 / 搜索建议 | 插件页开启 **「网页扫码登录（兼容原版 Cloudy）」** 开关弹窗扫码 |
| `cloudy-plugin-kugou` | `kugou` | 酷狗音乐 | 搜索 / 播放 / 歌词 | 开启 **「网页扫码登录（兼容原版 Cloudy）」** 或填 Token/UID |
| `cloudy-plugin-bodian` | `bodian` | 波点音乐 | 搜索 / 播放 / 歌词 | 开启 **「网页扫码登录（兼容原版 Cloudy）」** 或填 Cookie |
| `cloudy-plugin-bilibili` | `bilibili` | 哔哩哔哩 | WBI 搜索 / 音轨 / CC 字幕 | 开启 **「网页扫码登录（兼容原版 Cloudy）」** 或填 SESSDATA |
| `cloudy-plugin-lx` | `lx` | 洛雪自定义音源 | HTTP 自定义音源 (`BaseURL` + `Key`) | 在 **「在线导入链接 (.js / .json URL)」** 贴链接按回车，或在 **「导入洛雪音源文件/脚本内容」** 直接粘贴脚本/JSON 全文 |
| `cloudy-plugin-fnos` | `fnos` | 飞牛音乐 | NAS 曲库搜索 / 播放流 / 歌词 / 歌单 / 收藏 | 填 **飞牛 NAS 地址** 与 **用户名/密码**（或 `music-token`）后开启 **「触发登录」** |

> 在 **Cloudy Multi** 中：除上述开关与链接导入外，插件详情页与「音源管理」还会直接显示原生 **「登录 / 退出」** 按钮（酷狗 / 波点 / B 站支持原生二维码弹窗）与 **「选择文件…」** 本地文件选择框，同时所有设置页通过 `"page": "sources"` 汇入同一套「音源管理」进行优先级拖拽与跨源协同。

## 打包为 ZIP 安装包

```powershell
powershell -ExecutionPolicy Bypass -File .\pack-all.ps1
```

将在 `dist/` 目录下生成 6 个独立 ZIP 文件，zip 根目录即包含 `plugin.json` 与 `index.js`，可直接在上游 Cloudy 1.5.5 或 Cloudy Multi 的「设置 -> 插件 -> 从文件/文件夹安装」中逐个导入。
