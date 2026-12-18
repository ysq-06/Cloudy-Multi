# Cloudy Multi 1.11 → 1.12 更新日志（`v1.12/261218`）

> 发布日期：2026-12-18

---

## 一、上游 `nya-owo/cloudy` `1.5.5-preview.4` 底座合入与 `Ref` 架构重构

- **全局字符串 `Ref` 统一曲目/歌单/专辑模型**（[internal/music](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/music)、[internal/store](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/store)、[internal/app](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app)）：
  - 桌面端核心引擎全面切换至上游 `1.5.5-preview.4`（`6bda1e1`）`Ref` / `Source` / `Sources` / `Ext` 架构，保留对旧版数字 ID 本地配置与歌单数据的向后迁移兼容（[testdata/legacy](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/testdata/legacy)）。
  - 安卓端 `cmd/cloudy-mobile-core` 通过 `internal/legacymusic` 与 `internal/legacysongmatch` 隔离保持独立可构建。
- **网易云音乐解耦与上游 `moejs` 插件宿主机兼容**（[internal/sourceplugin](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin)、[mygo_compat.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/mygo_compat.go)）：
  - 原生接入上游 `plugin.json`（`moejs` 音源插件规范），并支持通过 API v1.2 插件兼容层加载社区 `plugin.json` 音源扩展。

## 二、多音源与社区插件生态（API v1.2）升级

- **Ed25519 签名校验与 GitHub 直装**（[signature.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/signature.go)、[github_install.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/github_install.go)、[registry.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/registry.go)）：
  - 支持 `cloudy.sig` Ed25519 发布者验签、受控暂存校验安装及 GitHub `owner/repo` / 无版本 JSON 索引源直接安装。
  - 引入 `AbortController` / `AbortSignal` 与基于 `singleflight` 的只读请求去重及 `ABORTED` 错误码映射。
- **原生 `RefSource` 适配器与 `HostBridge` 接线**（[ref_source_adapter.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/ref_source_adapter.go)、[v12_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/v12_plugins.go)、[v12_host_bridge.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/v12_host_bridge.go)）：
  - 官方内置多音源插件（酷狗 / 波点 / 哔哩哔哩）与第三方 v1.2 插件通过 `RefSourceAdapter` 挂载至统一的 `music.Sources` 注册表，默认保持关闭以按需启用。
  - 在 `Ref` 架构下完整开放 `cloudy.player`、`cloudy.library`、`cloudy.catalog`、`cloudy.ui`、`cloudy.settings` 与 `cloudy.app` 全局桥接。

## 三、Cloudy Multi 特性全量延续与修复

- **QQ 音乐双渠道直接扫码登录**（[ref_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/ref_source.go)、[qq_multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/qq_multi.go)）：
  - 实现 `qq.RefSource` 原生多源接入，并在插件设置与音源界面提供 **QQ 扫码 / 微信扫码** 双渠道二维码登录弹窗及 Cookie 手动回退入口。
- **洛雪（LX）自定义音源 `Ref` 适配**（[ref_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/lx/ref_source.go)、[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)）：
  - 新增 `lx.RefSource` 适配器（`lx.<id>`），支持在插件与扩展页统一开关并动态挂载/卸载洛雪脚本源。
- **日语假名标注（Furigana）实时渲染与词典镜像**（[lyric_furigana.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/lyric_furigana.go)、[lyric_sweep.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/lyric_sweep.go)、[ui_nowplaying.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_nowplaying.go)）：
  - 恢复 `Ref` 架构下逐字/普通日语歌词上方的假名注音绘制及设置页词典下载源管理。
- **Windows 安装版独立配置与版本升级**：
  - 恢复 `distprofile`（`Cloudy Multi` 应用标识、`%LOCALAPPDATA%\Cloudy-Installed` 独立数据目录及上游更新器隔离），宿主版本 `CurrentHostVersion` 与安装包版本号同步升级至 `1.12`（`1.12/261218`）。
