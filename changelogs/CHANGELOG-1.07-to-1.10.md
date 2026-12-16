# Cloudy Multi 1.07 → 1.10 更新日志（`v1.10/261216`）

> 发布日期：2026-12-16  
> 架构设计文档：[v1.10-plugin-architecture.md](file:///D:/Cloudy-Multi/cloudy-multi-repo/docs/v1.10-plugin-architecture.md)

---

## 一、阶段一：开放轻量插件系统架构（`internal/plugin` + SDK）

- **声明式清单与兼容校验**（[manifest.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manifest.go)）：
  - 定义 `manifest.json` Schema v1（`schemaVersion`、`apiVersion`、`id`、`version`、`engines.cloudy` SemVer 范围、`activationEvents`、`permissions`、`allowedHosts`、`contributes.sources` 与 `configSchema`），支持按需激活（`onStartup` / `onSearch` / `onSource:<id>`）。
- **独立 `goja` 隔离运行时与错误熔断**（[runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/runtime.go)、[manager.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manager.go)、[disposable.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/disposable.go)）：
  - 每个插件运行于独立 `goja` VM 工作协程，严格隔离宿主内部对象，仅暴露版本化 `cloudy` (`apiVersion: "1.0"`) 契约。
  - 完整实现 `onLoad` / `onEnable` / `onDisable` / `onUnload` 生命周期与 `DisposableBag` 资源统一回收（停用/卸载时自动注销音源、事件监听与定时器）。
  - 单次调用执行超时自动中断（`vm.Interrupt`）与 Panic `recover`，连续 3 次失败自动进入 `quarantined`（熔断隔离）状态，绝不拖垮宿主。
- **受控 HTTP 客户端、持久化与远程源协议**（[http_client.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/http_client.go)、[storage.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/storage.go)、[crypto.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/crypto.go)、[registry.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/registry.go)）：
  - 宿主页签代理插件网络请求：强制校验 `network:http` 权限、`allowedHosts` 域名白名单及私有/环回地址 SSRF 防护（`AllowLoopback` 默认关闭）。
  - 预留远程插件仓库 `RegistryIndex` JSON 索引校验、SHA-256 下载校验与安全 ZIP 解压安装，并附带完整 TypeScript SDK（[cloudy-plugin.d.ts](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/sdk/cloudy-plugin.d.ts)）与最小示例插件（[hello-source](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/hello-source/index.js)）。

---

## 二、阶段二：零后门官方多音源扩展插件（酷狗 / 波点 / 哔哩哔哩）

- **100% 经由公开 `cloudy` v1.0 API 接入**（[multisource](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/index.js)、[embed.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/embed.go)）：
  - **酷狗音乐（`kugou`）**（[kugou.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/adapters/kugou.js)）：歌曲搜索（去重/音质哈希选择）、播放流解析及 KRC 逐字 / LRC 歌词解码与封面补全。
  - **波点音乐（`bodian`）**（[bodian.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/adapters/bodian.js)）：重构 `bd-api.kuwo.cn` `sign` 签名与 `xorBase64` / AES 解密请求链路、播放权限校验与 `mlyric.kuwo.cn` 歌词解析，支持试听流兜底。
  - **哔哩哔哩音乐（`bilibili`）**（[bilibili.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/adapters/bilibili.js)）：WBI 签名搜索（`music_zone` / 全站音轨筛选）、DASH 音频流 / `durl` 音质优选、自定义请求头传递（`Referer: https://www.bilibili.com/`）及 CC 字幕转 LRC。
- **跨源匹配与高可用降级**（[matcher.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/lib/matcher.js)、[multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/multi.go)）：
  - 支持歌名/歌手/时长一致性匹配打分；扩展 `music.Stream.Headers` 与 `player/stream.go` 透传播放 CDN 所需自定义请求头；外部音源曲目无缝接入跨源换源与歌词获取链路。

---

## 三、宿主设置界面与动态搜索源集成

- **「设置 → 插件与扩展」页面**（[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)、[plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/plugins.go)）：
  - 新增「音源总览」卡片组（内置 QQ 音乐 / 本地音乐 + 插件贡献的酷狗 / 波点 / 哔哩哔哩状态卡片）。
  - 支持插件独立启停切换（`DisabledPlugins` 持久化到 `settings.json`）、一键重载、重新扫描本地插件目录与快捷打开插件文件夹，程序退出时统一调用 `UnloadAll` 清理资源。
- **动态搜索来源栏**（[multi_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/multi_source.go)、[ui_search.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_search.go)）：
  - 搜索歌曲页按已启用/待激活插件动态追加「酷狗」「波点」「B站」来源切换选项；停用对应插件时自动清理并回退至「聚合」模式。
