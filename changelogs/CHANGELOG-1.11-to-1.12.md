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

## 四、Phase R1–R4 体验修复与 v1.11 功能完整回归

- **启动与首页加载优化（Phase R1）**：
  - `fetchHome` 改为并发拉取并施加 15 秒子请求超时，配合 `boot()` 1.5 秒提前触发首屏渲染，显著缓解首页长时间白屏或卡顿（[ui_main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_main.go)、[ui_account.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_account.go)）。
  - 同步恢复播放页右上角迷你模式控件（[fullscreen.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/fullscreen.go)），扩展插件默认优先扫描安装目录 `<exeDir>/plugins`（[v12_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/v12_plugins.go)）。
- **铭牌、双语歌词、CDN 校验与双源日推（Phase R2）**：
  - 恢复 VIP 铭牌四模式（默认（网易云 + QQ）/ 仅 QQ / 仅网易云 / 不显示）（[vip_tags.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/vip_tags.go)）。
  - 恢复多源双语/逐字歌词优先级策略与跨源歌词补全（[gapless.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/gapless.go)、[more_words.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/more_words.go)）。
  - 恢复网易云音频 CDN MD5 完整性校验与损坏节点自动切换（`m804/m702/m802/m803/m801/m701.music.126.net`）（[stream.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/stream.go)）。
  - 恢复首页每日推荐四模式切换与 QQ 日推台历页（[ui_daily.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_daily.go)、[ui_deck_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_deck_pages.go)）。
- **多源搜索、自动换源、插件控件与排版修复（Phase R3–R4）**：
  - 恢复多音源搜索页分段切换（网易云 / QQ / 扩展插件 / LX）与 `Ref` 原生跨音源自动换源兜底播放（`CrossSourceFallback`）（[ui_search.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_search.go)、[multi_media.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/multi_media.go)）。
  - 补全 v1.2 插件动态配置表单、扩展命令分组、曲目菜单动作、QQ 浏览器备用登录与 LX 单条开关，并修复设置页插件名称竖排挤压问题（[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)）。
- **本地跨源聚合歌单与链接导入（Phase R4）**：
  - 补全 `agg` 源本地跨源聚合歌单（兼容迁移 v1.11 `aggregated-playlists.json`）、内置默认封面与首曲/批量首曲自动封面（[agg_playlists.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/agg_playlists.go)、[artwork.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/artwork.go)）。
  - 补全网易云歌单、QQ 音乐歌单与 B 站视频 BV 链接解析与筛选导入弹窗（[playlist_link_import.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/playlist_link_import.go)）。

## 五、Phase R5–R6 全量 v1.11 对齐回归与交互完善

- **页面入口与核心交互修复（Phase R5）**：
  - 放行本地聚合歌单 `agg` 路由校验，修复打开聚合歌单提示「此内容来自 agg，它的插件还没有安装」的问题（[source_ui.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/source_ui.go)）。
  - 恢复非播放页顶部右上角 `全屏 (F11) / 退出全屏 (Esc)` 切换按钮（[ui_main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_main.go)）。
- **独立「音源管理」设置页与插件内嵌扫码（Phase R5）**：
  - 在「插件」下方新增独立「音源管理」分类，集中展示 **音源总览**、**QQ 音乐（双扫码 + 浏览器备用 + Cookie + QQ 音质）**、**洛雪自定义音源**与**音源优先级排序**（[ui_sources.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_sources.go)）。
  - 完整恢复洛雪音源管理：支持旧版配置迁移、本地 `.js` / `.json` 导入、在线 URL 导入、手动添加、单条/全部连通性测速与平台识别、以及单条开关/删除/导出，并始终清晰显示音源名称与启用状态。
  - 在「插件」页官方多音源扩展的酷狗 / 波点 / 哔哩哔哩子行开关旁直接内嵌 `扫码登录 / 退出` 按钮，并接入原生 `pluginQRDialog` 二维码弹窗（[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)）。
- **多源音质选播、VIP 置灰、插件市场、搜索联想与 QQ 评论（Phase R5–R6）**：
  - 恢复播放设定 `VIP / 不可播曲目置灰`（`DimVIPTracks`）开关（[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)、[ui_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_pages.go)）。
  - 恢复音质菜单跨源并发探寻（各音质档位显示 `N个源` 与按源选播子菜单）及单曲右键 `换源播放`（[multi_media.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/multi_media.go)、[ui_songmenu.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_songmenu.go)）。
  - 恢复「插件」页「插件市场与远程订阅」（Registry JSON 订阅、拉取与校验安装）（[v12_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/v12_plugins.go)）。
  - 恢复 `qq.RefSource` 原生歌曲评论 (`Threads`) 与搜索联想 (`Suggest`)，以及并发多源搜索框联想聚合（[ref_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/ref_source.go)、[ui_suggest.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_suggest.go)）。

- **上游兼容 5 音源独立插件 & 拖拽式「音源管理」重设计**：
  - 新增 5 套符合 Cloudy 1.5.5 上游规范（`plugin.json` + ES Module `index.js`）的独立音源插件：QQ 音乐 (`qq`)、酷狗音乐 (`kugou`)、波点音乐 (`bodian`)、哔哩哔哩音乐 (`bilibili`)、洛雪自定义音源 (`lx`)，均声明 `"page": "sources"`，可单独安装或在安装多个时共享「音源管理」选项，并附一键打包脚本 `pack-all.ps1`（[upstream-compat](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/README.md)）。
  - 宿主兼容接入：插件页注册 `"sources": settingsSources` 页面映射，卸载 `qq` 插件时自动回退重新挂载内置 QQ 音源（[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/plugins.go)）。
  - 「音源管理」界面重设计：新增导入/批量导出/全部测速工具条、在线导入、GitHub 加速站点选择器、平台分类筛选胶囊（全部 / 网易云 / QQ 音乐 / 插件 / 待分类或不可用）、带 6 点抓手与弹簧动画的拖拽优先级列表（跨筛选保留隐藏项相对顺序）、单行测速状态/开关/删除操作，以及底部内联手动添加 HTTP 音源栏（[ui_sources.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_sources.go)）。
  - 补全 5 套上游兼容插件交互登录（`signIn()` + 宿主登录态/扫码/网页登录弹窗联动：QQ 网页扫码、酷狗扫码、波点扫码、B 站扫码、洛雪配置校验）与插件 `"file"` 类型设置项支持，洛雪插件 (`cloudy-plugin-lx`) 支持直接通过「选择文件…」导入 `.js` / `.json`（[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[ui_sources.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_sources.go)）。
  - 聚合版（Cloudy Multi）交互与音质探针优化：
    - 恢复聚合版直连扫码登录体验（插件细节页 / 音源总览 / 拖拽列表中 QQ 音乐直接提供「QQ 扫码 / 微信扫码」且 Cookie 与上游 `qq` 插件自动双向同步，酷狗 / 波点 / B 站直接弹原生扫码框，隐藏仅用于原版上游的 `webLogin` 开关；[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[ui_sources.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_sources.go)、[qq_multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/qq_multi.go)）。
    - 移除「设置 -> 播放 -> 音质与声音」卡片下冗余的各插件/洛雪音质下拉行，保持主音质设定简洁（[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)）。
    - 音质菜单改为**悬停对应音质等级时在左侧弹出该音质的可用音源列表**（点击音质行直接切主音质，点击左侧浮窗项切换至指定音源；[ui_pane.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_pane.go)、[ui_songmenu.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_songmenu.go)）。
    - 重写跨源音质可用性探针：改为并发实测各可用源与已启用洛雪自定义源（`lx.*`）的真实 `Stream` 响应，依据返回格式与音质降级推算实际最高可达档位，不再直接照搬静态声明列表（[multi_media.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/multi_media.go)）。
  - 恢复 v1.11 不锁死高音质档位策略：未登录或无网易云 VIP 时不再把「无损 (FLAC) / Hi-Res / 超清母带」置灰锁定，允许自由选择并通过多音源/自动降级播放（[vip_tags.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/vip_tags.go)）。
  - 音质探测升级为 v1.11 增量式快检机制 & 日语分词词典对齐完全体模型交互：
    - 移除菜单主行上粘滞的“检测中”文字，采用 `lx.WithSkipVerify` 跳过冗余音频下载字节验证、6 并发限流与逐源即时增量发布（`publishOpts`），并共享 QQ/网易云对端 ID 解析以支持单平台洛雪源，彻底解决长时间卡在“检测中”的问题（[multi_media.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/multi_media.go)、[ui_songmenu.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_songmenu.go)）。
    - 「日语分词词典」设置行对齐「完全体模型」状态机与按钮展示：下载前持久显示 `未下载，约 11.2 MB` 与「下载」，下载中显示 `正在下载 X / Y（pct%）` 与「取消」，完成后显示 `已下载，占用 Z` 与二次确认「删除」按键（[lyric_furigana.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/lyric_furigana.go)）。
  - 恢复多源 **「聚合」搜索与跨源去重归并**（覆盖单曲 / 歌手 / 专辑 / 歌单 / 用户 / 播客）：
    - 多源搜索页默认在头部展示 **「聚合」** 标签（排在最左侧并默认选中），并发请求所有可搜索源按优先级轮询交错合并；个别音源失败或不支持特定类型时不影响其他音源展示（[search_aggregate.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/search_aggregate.go)、[ui_search.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_search.go)、[source_ui.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/source_ui.go)）。
    - **跨源去重与信息补全**：单曲按曲名/专辑/时长（±3 秒）与歌手交集去重并自动将不可播曲目原地替换为可播音源版本；歌手/专辑按标准化名称与首曲歌手去重并优先保留有封面的项；歌单按 `(source, id)` 及歌名+创建者去重；所有非单曲条目保留真实来源 `Ref`，点击可准确跳入对应平台详情页。
  - 修复未登录状态 QQ 音乐搜索返回 0 结果并还原 v1.11 QQ 音乐登录体验：
    - 匿名 QQ 单曲搜索（`DoSearchForQQMusicLite` / `search_type=7`）单页请求上限收敛至 `<= 30`（解决高 `limit` 导致的匿名限流空结果）并在空结果或异常时自动回退桌面搜索（`DoSearchForQQMusicDesktop`），同时补齐 `RefSource` 及上游插件版（`cloudy-plugin-qq`）的歌手/专辑/歌单多类型搜索与 `Total` 字段填充（[qq.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qq.go)、[ref_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/ref_source.go)、[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-qq/index.js)）。
    - 「设置 -> 账号」与「音源管理」同步还原为 v1.11 的「QQ 音乐」登录卡片（主按钮「扫码登录」+ 次按钮「浏览器登录（备用）」+ 登录后展示「重新扫码 / 浏览器备用 / 退出登录」），且 QQ 扫码弹窗底部恢复「使用浏览器 / WebView 登录（备用）」入口，移除未安装/未登录网易云时对「账号」分页的隐藏限制（[qq_multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/qq_multi.go)、[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)、[ui_sources.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_sources.go)）。
  - 修复网易云与 QQ 扫码确认阶段失败、状态提示丢失与登录态同步竞态：
    - 移除 `settingsPanel` 中未安装网易云插件时强行把「账号」页切回「播放」页的旧跳转逻辑（[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)）。
    - 修复网易云扫码在 802（已扫描待确认）同时回传 `QR` 与用户头像/昵称时被 `switch` 吞掉扫码反馈的问题，新增 `prof == nil` 防护并向弹窗与 `cloudy.log` 透出具体失败原因（[ui_account.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_account.go)）。
    - 修复 QQ 扫码轮询/确认阶段错误被吞导致弹窗一直转圈不提示的问题：细化 `qrAuthorize` 跳转阶段报错信息（`check_sig` / `login_jump` / `authorize`），在已扫码失败或连续失败 3 次后立即展示错误与重试/浏览器备用入口并写入 `cloudy.log`；抽取 `setQQSession` 统一持久化完整 `qq.Session`（含过期时间）、刷新首页推荐歌单并将上游 `qq` 插件缓存刷新严格串行在 `SetSetting("cookie", ...)` 之后（[qq_multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/qq_multi.go)、[qr_login.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qr_login.go)）。
    - 修复 QQ 扫码 `check_sig` 回调「`qq: QQ 授权缺少登录凭据`」错误：服务端在同一次响应下发 `.graph.qq.com` 有效凭据后常附带 `qq.com` / `ptlogin2.graph.qq.com` 等域的清空 `Set-Cookie`，原逻辑按 Cookie 名称盲目覆盖导致 `p_uin` / `p_skey` / `pt_oauth_token` 被清零；现抽取 `qrGraphCookies` 仅采信 `graph.qq.com`（及无域兜底）的有效未过期 Cookie，并在缺失时输出具体字段名（[qr_login.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qr_login.go)、[qr_login_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qr_login_test.go)）。
  - 修复 QQ 音乐「歌手 / 专辑 / 歌单」搜索与详情页，并将「聚合」搜索升级对齐 v1.11：
    - 修复 `SearchAlbums` 错误传入 `search_type=8` 导致无结果的问题（修正为桌面版/Lite 通用的 `search_type=2`），并在 `SearchArtists` / `SearchAlbums` / `SearchPlaylists` 中支持桌面端优先 + Lite（`item_album` / `item_songlist` / `singer`）自动回退（[qq.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qq.go)、[artist.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/artist.go)）。
    - 为 `qq.RefSource` 实现 `Artist()` 与 `Album()` 详情接口（接入 `GetSingerSongList` 与 `AlbumSongs` / `GetAlbumSongList`），并在 `sourceSearch` / `sourceArtist` / `sourceAlbum` 增加 `nativeQQRef` 原生兜底：即使旧版 `qq` 插件缺失对应方法也能正常搜出并打开 QQ 歌手与专辑详情页（[ref_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/ref_source.go)、[qq_multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/qq_multi.go)、[sources.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/sources.go)、[ui_search.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_search.go)）。
    - 上游兼容 `cloudy-plugin-qq` 同步修复专辑 `search_type=2`、补充 Lite 搜索回退及 `artist` / `album` 详情处理器并重新打包（[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-qq/index.js)）。
    - 「聚合」搜索升级对齐 v1.11：单曲首屏增加 5 分钟完整结果缓存（部分源失败时不缓存降级结果）、网易云/QQ 逐行并发评论数竞速重排（`pairedCommentTotals`）、跨分页已展示曲目去重抑制（`aggSeen`）；歌手搜索增加 `filterNeteaseArtists` 过滤无作品普通账号；用户/播客聚合页签直接路由网易云主源（[search_aggregate.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/search_aggregate.go)）。
  - 修复英文/译名副标题同名曲目未聚合及关闭「VIP 置灰」开关后仍被置灰的问题：
    - 跨源曲目去重新增 `aggBaseTitle` 与 `aggIsVersionTag`：对 `晴天 (Sunny Day)` 等非版本类括号副标题可与 `晴天` 自动归并优选可播版本，同时严格保留 `(Live)` / `(伴奏)` / `(Remix)` 等真实版本后缀不误并；`originalFirst` 反查 `CoverOf` 原唱后亦同步参与去重并将最优版本置顶，避免搜歌重复出现两首相同原唱（[search_aggregate.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/search_aggregate.go)、[ui_search.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_search.go)）。
    - 抽离 `trackDimmed` 与 `trackUnavailable`：行透明置灰严格仅受 `DimVIPTracks` 开关控制（关闭时任何 VIP / 不可播 / 下架曲目均保持正常亮度显示），可点击试听/换源则由 `CrossSourceFallback` 独立控制（[ui_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_pages.go)）。
  - 修复访问 QQ 歌手 / 专辑详情页提示「还没有可用音源，装一个插件才能查看歌手」：
    - `missingPage` 在检查 `search` / `playlist` / `artist` / `album` 能力时接入 `qqFallbackSource(id)` 原生兜底：即使旧版外置 `qq` 插件未声明 `artist` / `album` 能力，仍可正常进入详情页并通过内置 `qq.RefSource` 加载（[source_ui.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/source_ui.go)）。
    - 修复 `convertLegacyTracksToRef` 未映射 `artist_mids` 与 `album_mid` 的问题，QQ 搜歌/曲目行上的歌手名与专辑名链接现已携带真实 `Artist.ID` 与 `Album.ID`，可直接点击跳转（[ref_source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/ref_source.go)）。
  - 全面修复 5 套上游 `Cloudy 1.5.5` 兼容音源插件（`qq` / `kugou` / `bodian` / `bilibili` / `lx`）协议细节与接口兼容性并重新打包发布：
    - **QQ 音乐**（[plugin.json](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-qq/plugin.json)、[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-qq/index.js)）：保留 `media_mid` 修正 2 段式取流 `filename` 以解决 CDN 403、补充 `*.tc.qq.com` 网络权限与请求头、补齐 `comm` 登录凭据与 `ct=24/cv=0`，并过滤 `RS01/RS02` 试听片段。
    - **酷狗音乐**（[plugin.json](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-kugou/plugin.json)、[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-kugou/index.js)）：同步新版客户端与网关请求头（`x-router: complexsearch.kugou.com` / `trackercdn.kugou.com`）、修正 `/v5/url` 签名、保留 `HQ/SQFileHash` 分档取流、补全头像 `imageUrl` 字段及非单曲 `search` 类型防御。
    - **波点音乐**（[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-bodian/index.js)）：区分无需签名的搜索/取流接口与需签名的账号/试听接口、修正 `format` 与 `br` 参数及 `checkRight` 试听回退，补全封面 `.webp` 转 `.jpg` 与 `imageUrl` 字段及非单曲 `search` 防御。
    - **哔哩哔哩音乐**（[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-bilibili/index.js)）：匿名自动获取并缓存 `buvid3`/`buvid4`（`/x/frontend/finger/spi`）并支持 `-352`/412 WBI 自动重试、扫码补充解析 `Set-Cookie` 响应头、补全头像 `imageUrl`、升级 `fnval=4048` 音频流（`durl` 回退改为 `m4a`）及非单曲 `search` 防御。
    - **洛雪自定义音源**（[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-lx/index.js)）：补齐非单曲 `search` 防御，并支持 `/url/{source}/{id}/{quality}` 失败时自动回退 `/url?source=...&songId=...&quality=...` 查询参数风格；同步强化契约测试（[upstream_compat_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/upstream_compat_test.go)）。
    - **QQ 音乐上游原生扫码登录**（[plugin.json](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-qq/plugin.json)、[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-qq/index.js)）：新增 `loginMode`（默认 `wechat` / 可切 `web`）及微信开放平台直连扫码登录流程（拉取 `uuid` 并通过 `host.signInPrompt({ qr })` 在登录弹窗渲染可扫二维码，从设置开关 `setSetting("webLogin", "true")` 触发时则立即通过 `host.openURL` 在系统浏览器打开二维码图片并转为非阻塞后台长轮询，消除 30 秒卡顿与「插件正在处理上一件事」提示）；网页备用模式将 `until` 收敛为 `["qqmusic_key", "uin"]` 并在后台执行；新增 `checkStatus`（查看当前登录状态）与 `clearLogin`（退出登录 / 清除 Cookie）开关、持久化 `qq_login_status` 与 `qq_ignored_cookie` 清除旧设置 Cookie 机制，并调整为 `secrets`/`storage` 优先覆盖旧手动 Cookie 及契约回归测试（[upstream_compat_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/upstream_compat_test.go)）。
  - 修复内置扩展插件 `Cloudy 官方多音源扩展（酷狗 / 波点 / B站）` 手动启用后重启再次自动变回「已停用」的问题：
    - 移除 `settings.DisabledV12Plugins` 字段 JSON tag 的 `,omitempty`（[settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/settings.go)），避免启用全部插件后空切片被省略并在下次启动反序列化为 `nil` 时被 `ensureV12Manager()` 误判为首次启动重新禁用，并新增持久化回归测试（[v12_plugins_persist_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/v12_plugins_persist_test.go)）。
  - 为 `sourceplugin` GitHub 插件安装/更新链路接入 Gitee 失败回退镜像：
    - 在 [install.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/install.go) 新增 `SetGiteeMirrors` / `giteeLatest`，当直连 `api.github.com` 获取 Release 失败（如 TLS 握手超时）时自动回退至对应 Gitee 公开仓库 Release（同步校验 `cloudy.sig` Ed25519 官方签名，[plugin_host.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/plugin_host.go) 默认映射 `nya-owo/cloudy-netease` → `shuoqi628/cloudy-netease`），并补充回退单元测试（[install_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/install_test.go)）。
  - 新增上游兼容 **飞牛音乐（`cloudy-plugin-fnos`）** 独立 NAS 音源插件（[plugin.json](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-fnos/plugin.json)、[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/cloudy-plugin-fnos/index.js)）：
    - 基于 `/music/api/v1` 实现 `authx` 签名（内置纯 JS SHA-256 + `host.crypto.md5`）、飞牛音乐账密登录 / 静默续期 / HTTPS 网页登录、单曲/专辑/歌手搜索、音频流与歌词拉取、歌单/收藏/最近播放读写与播放上报、以及 `{setting:server}` + `music-token={storage:token}` 图片/音频请求头透传和 `checkStatus` / `clearLogin` 状态控制；同步接入 [pack-all.ps1](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/pack-all.ps1) 与契约测试（[upstream_compat_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/upstream_compat_test.go)）。
  - 侧边栏左下角账号栏支持跨音源切换与自动展示已登录平台：
    - 在 **「设置 → 首页与侧栏 → 侧边栏」** 新增 **「侧边栏底部账号」** 下拉选项（支持 `自动（优先已登录）`、网易云音乐、QQ 音乐、酷狗音乐、波点音乐、哔哩哔哩及已安装的飞牛音乐等扩展插件；[settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/settings.go)、[sidebar_account.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/sidebar_account.go)、[ui_account.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_account.go)、[ui_settings_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings_pages.go)），未登录点击直达对应平台登录入口，已登录自动切换展示对应账号并可跳转设置页；同步补充测试（[sidebar_account_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/sidebar_account_test.go)）。
