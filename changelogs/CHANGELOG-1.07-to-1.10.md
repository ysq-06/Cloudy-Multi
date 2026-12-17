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


---

## 四、Plugin API v1.1 全面完善（P0 工程加固 + P1 音乐契约 + P2 通用扩展生态）

- **P0 稳定性与安全边界加固**（[errors.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/errors.go)、[http_client.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/http_client.go)、[runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/runtime.go)、[manager.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manager.go)）：
  - 新增结构化业务错误码 `ErrorCode`（`RATE_LIMITED` / `AUTH_REQUIRED` / `COPYRIGHT_RESTRICTED` / `GEO_BLOCKED` / `NOT_FOUND` / `UPSTREAM_ERROR` / `INVALID_ARGUMENT`）与 `*PluginError`，限流或版权受限等正常业务态不再触发 3 次熔断隔离。
  - `cloudy.http.request` 支持 `followRedirects`、`responseType: "base64"`、完整多值 `rawHeaders` / `cookies`（保留多条 `Set-Cookie`），并通过安全 `DialContext` 防御 DNS Rebinding SSRF；`Runtime` 绑定 `lifecycleCtx` 与 `activeCallCtx`，超时或 `Close()` 立即中断在途 HTTP 请求，并修复 `CallHook` 跨协程访问 VM 竞态。
- **P1 音乐源与鉴权契约升级**（[music.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/music/music.go)、[cache.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/cache.go)、[fallback.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/fallback.go)、[secrets.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/secrets.go)）：
  - 支持分页检索 `PagedSearchProvider`、`QualityHiRes`（`hires`）档位、`Stream.IsPreview`（试听流不落永久歌曲缓存，且跨源可用时继续优选完整版）、逐字歌词时间区间与音译字段 `roma`/`words`。
  - 新增受权限 `secrets:local` 保护的本地加密凭据存储（Windows 桌面采用 DPAPI，移动端/非 Windows 采用 AES-256-GCM）及 `cloudy.auth.register` 统一认证适配器契约。
- **P2 通用扩展生态与设置 UI 闭环**（[extensions.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/extensions.go)、[cache.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/cache.go)、[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[multisource v1.1.0](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/manifest.json)）：
  - 扩充通用 `cloudy.crypto`（`hmacSha256`、`aesEncrypt`/`aesDecrypt`、`zlibInflate`、`gzipDecompress`、`hexEncode`/`hexDecode`）与进程内有界 TTL 缓存 `cloudy.cache`。
  - 开放外部歌词源扩展点 `cloudy.lyrics.registerProvider`（接入 `wordlyrics.Enhance`）、链接导入扩展点 `cloudy.importers.register`（支持 B 站 BV 视频与多 P 曲目导入）及只读播放态订阅 `cloudy.player`（`player:read`）。
  - 在「设置 → 插件与扩展」落地 `configSchema` 动态配置表单、音源卡片内联 Cookie 登录配置，以及远程 `RegistryIndex` JSON 订阅与 SHA-256 一键安装。
- **原生扩展音源扫码登录（参考 Rhine 插件鉴权链路，零后门 `cloudy.auth`）**（[extensions.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/extensions.go)、[plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/plugins.go)、[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[ui_main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_main.go)）：
  - `AuthAdapter` 升级支持标准 `QRSession`（`url`、`ticket`、`pollIntervalMs`）与 `QRPollResult`（`waiting` / `scanned` / `confirmed` / `expired` 及头像/昵称回显）。
  - 官方插件升至 `1.2.0`：接入 **酷狗**（`login-user.kugou.com` `/v2/qrcode` + `/v2/get_userinfo_qrcode` 与 Web 签名）、**波点**（`ucenter/login/qrCode` + `qrCodeStatus` + `ucenter/users/login`）与 **哔哩哔哩**（`passport.bilibili.com` 二维码生成/轮询、URL 参数 + `Set-Cookie` 提取与 `/x/web-interface/nav` 昵称头像拉取），并在「设置 → 插件与扩展」弹窗展示原生二维码扫描卡片及 Cookie 备选入口。
- **插件驱动的动态音源管理与登录门控挂载**（[manager.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manager.go)、[runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/runtime.go)、[bundle.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/lx/bundle.go)、[fallback.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/fallback.go)、[lx_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/lx_source.go)、[multisource v1.2.1](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/index.js)）：
  - 新增 `MountedSources()` 与 `OnSourcesChanged` 实时信号：宿主「音源管理」（`sourceOrderManager`）、动态搜索源标签页与 `fallback` 跨源优先级链路严格以插件当前实际调用 `cloudy.sources.register(...)` / `dispose()` 的已挂载实例为准；未勾选启用或未完成登录的音源不会注入音源管理，同时保留概览卡片的「扫码登录」入口。
  - `NormalizeSourceOrderWithExtras` 与 `lx_source.go` 各变更/重排入口统一保留已挂载插件音源的自定义优先级位置，「音源管理」新增「插件扩展」分类标签页并在 `fallback.go` 中按 `SourceOrder` 精确槽位调度插件音源解析。
  - `Runtime.NotifyConfigChanged()` 增加有界同步等待确保配置变更即时生效；官方多音源插件升至 `1.2.1`，新增「仅登录后挂载到音源管理」（`requireLoginToEnable`）配置项并在扫码确认、Cookie 写入与注销回调中即时触发重挂载与卸载。
- **首页日推与台历新增 QQ 音乐支持及四档来源切换**（[recommend.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/recommend.go)、[qq_recommend.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/qq_recommend.go)、[ui_deck.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_deck.go)、[ui_deck_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_deck_pages.go)、[ui_daily.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_daily.go)、[home_custom.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/home_custom.go)、[ui_main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_main.go)）：
  - **QQ 每日推荐与歌单推荐接口**：新增 `qq.Client.DailySongs`（`uniform_get_Dissinfo` `dirid=202`）与 `qq.Client.RecommendedPlaylists`（`PlaylistSquare.GetRecommendFeed`），经 `multi.Bridge`（`QQDailySongs` / `QQRecommendedPlaylists`）注册进统一歌单与曲目路由；QQ 登录/退出后同步刷新 `loadQQHome()`。
  - **台历插入「QQ 每日推荐」新页（`Q推`）**：在首页台历默认页序中插入 `deckQQDaily`（支持独立翻页、唱片动效、选歌播放与 `编辑台历` 排序/启停），点击卡片跳转 `pageQQDaily`（`QQ 每日歌曲推荐` 完整列表页）。
  - **主页日推四档显示模式（`HomeDailyMode`）**：在「设置 → 首页与侧栏 → 主页日推展示」提供 **同时展示 QQ + 网易云**（默认，推荐歌单交错展示）、**仅 QQ 音乐**、**仅网易云音乐**、**都不展示** 四个选项，同步控制首页台历日推页与「今日为你推荐」模块。
