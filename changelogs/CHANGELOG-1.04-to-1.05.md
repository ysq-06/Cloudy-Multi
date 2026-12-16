# Cloudy Multi 更新日志：`1.04 → 1.05`（`v1.05/261214`）

- **发布版本**：`1.05/261214`（Windows 文件版本 `1.5.2612.14`；Android `versionCode = 105`）
- **更新日期**：2026-12-14 ~ 2026-12-15
- **适用范围**：从 `v1.04/261212` 升级至 `v1.05/261214`
- **对应安装包**：
  - PC 安装包：[Cloudy-Multi-Setup-1.05-261214.exe](file:///D:/Cloudy-Multi/Cloudy-Multi-Setup-1.05-261214.exe)
  - Android PE APK：[Cloudy-Multi-Android-v1.05.apk](file:///D:/Cloudy-Multi/Cloudy-Multi-Android-v1.05.apk)

---

## 一、统一音质聚合菜单、分级探测标准与 SQ 无损归类（`REQ-054`）

1. **全档位增量流式探测与缓存复用**（[quality_probe.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/quality_probe.go)、[fallback.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/fallback.go)、[multi_source.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/multi_source.go)）
   - 新增 `ProbeAllTrackQualitiesStream` 与增量单调缓存更新，并发探测 `jymaster` / `hires` / `lossless` / `exhigh` / `higher` / `standard` 全档位；锁定指定源后优先复用已验证缓存直链，并无缝保持当前播放进度切换音质（`Requality`）。
   - 剥离跨源匹配（`resolveMeta` / `resolveAltLX`）耗时，不再挤占单源超时窗口。
2. **不同音质分级校验标准**（[lx.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/lx.go)、[quality_probe.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/quality_probe.go)）
   - **FLAC / Hi-Res**：单源探测超时放宽至 `4.5s`（总探测 `10s`），对不含明确无损特征（`.flac` / `F000` / `RS01` / `A000`）的 URL 自动补做 64 字节音频头嗅探，防止 MP3/OGG 冒充无损。
   - **320k / 128k 有损**：单源超时 `3s`，保持快速跳过流头校验路径。
3. **QQ SQ 无损归类与解除会员硬锁**（[multi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/multi.go)、[ui_songmenu.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_songmenu.go)、[vip_tags.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/vip_tags.go)）
   - 探测 `lossless` 档位时对 QQ 官方源直接调用 `SQStream`，成功后归类到「无损（FLAC）」可选源中（显示 `SQ FLAC`）。
   - 解除 `levelLocked` 的会员强制拦截，未登录或非会员时也可自由选择无损 / Hi-Res / 超清母带并通过可用音源播放（保留 `VIP` / `SVIP` 提示角标）。

---

## 二、持久化 `goja` JS Worker Pool 与低 CPU 优化（`REQ-055`）

- **持久化运行时池**（[js_runtime.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/js_runtime.go)）：
  - 以按脚本 SHA-256 键控的持久化 `scriptWorkerCache`（5 分钟空闲回收、单任务 `scriptJob` 取消与 12 次 HTTP 请求配额隔离、panic 恢复）替代每次取流冷启动 `goja.New()` + `vm.RunProgram`，配合共享 `jsHTTPTransport` 连接池，彻底消除切歌与音质探测时的 CPU 尖峰。

---

## 三、智能 QoE 择优、MP3 解码容错、加密流过滤与自动换源（`REQ-056`）

1. **智能 QoE 择优与中途中慢源切换**（[quality_probe.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/quality_probe.go)、[stream.go](file:///D:/Cloudy-Multi/cloudy-local/internal/player/stream.go)、[multi_source.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/multi_source.go)）
   - 统计各源响应延迟 EMA 并对慢源/卡顿源施加 10 分钟 `RecordSourceStall` 冷却惩罚；同音质优先健康官方源与显著更快源（`>150ms` 优势）。
   - 新增 `player.OnStreamSlow` 与 `player.OnDecodeError` 钩子：启动解码失败或播放中持续缓冲过慢时自动惩罚当前源、清理残缺缓存并无缝切换至下一可用源续播。
2. **MP3 解码容错与加密流拦截**（[stream.go](file:///D:/Cloudy-Multi/cloudy-local/internal/player/stream.go)、[verify.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/verify.go)）
   - 拦截 QQ DRM 加密格式（`.mgg`/`.mflac`/`.qmc*`/`.ncm`/`.kgm`/`.kwm`）并移除 `application/octet-stream` 盲放行；收紧 MP3 魔数校验为严格 MPEG 1/2 Layer III + ADTS AAC。
   - `openMP3Stream` 增加坏帧重同步与 Windows Media Foundation 回退解码，`mp3Stream.Read` 支持流中最多 32 次坏帧重同步与尾部垃圾字节平滑 EOF。

---

## 四、健康检查准确化与重启持久化（`REQ-057`）

- **准确测速与试听拦截**（[health.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/health.go)、[bundle.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/bundle.go)、[lx_source.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/lx_source.go)）：
  - 新增 `WithBypassVerifyCache` 防止健康检测命中缓存返回虚假 `1ms` 延迟，并为探测曲目补全 `DurationMs: 269_000` 拦截 30 秒试听片段。
  - 在 `lx.Entry` 持久化 `LastHealthOK` 与 `LastHealthLabel`，重启软件后继续自动跳过已判定失效的音源。

---

## 五、QQ 个人歌单左侧展示、增删改操作与总览页分区（`REQ-058`）

1. **QQ 歌单协议读写**（[user_playlists.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/qq/user_playlists.go)、[qq_playlists.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/qq_playlists.go)）
   - 接入 QQ 音乐 `musicu.fcg`（`PlaylistBaseRead.GetPlaylistByUin` / `PlaylistBaseWrite` / `PlaylistDetailWrite`），实现拉取「我喜欢」与全部自建歌单、新建、重命名、删除、添加歌曲（网易云曲目自动跨源匹配对应 QQ 曲目写入）与移除歌曲。
2. **左侧边栏与歌单总览页分区**（[qq_login.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/qq_login.go)、[ui_playlistedit.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_playlistedit.go)、[ui_mine.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_mine.go)、[ui_user.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_user.go)）
   - 启动恢复 QQ 会话与完成 QQ 登录时自动加载并在首页左侧展示「QQ 歌单」分组，支持头部 `+` 新建及完整右键/歌曲菜单操作。
   - 点击侧栏「查看全部」进入个人歌单页（`minePage`）后，按 **上方「网易云音乐」/ 下方「QQ 音乐」** 上下分区列出全部歌单，且仅登录 QQ 时也可正常打开。

---

## 六、聚合歌单完整管理、自定义封面与侧栏自定义（`REQ-059`）

- **聚合歌单 CRUD 与封面设置**（[local_playlist.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/local_playlist.go)、[ui_playlistedit.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_playlistedit.go)、[side_custom.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/side_custom.go)）：
  - 支持右键或点击 `+` **新建多个聚合歌单**、重命名、删除自定义聚合歌单（保护默认聚合歌单）。
  - 支持 **选用本地自定义图片**（复用 `ownCovers`）或 **选用指定歌曲封面**（歌单菜单子列表 & 歌单内歌曲右键「设为歌单封面」）作为聚合歌单封面。
  - 将「QQ 歌单」与「聚合歌单」正式注册到 `sideItems`，在「设置 → 首页与侧栏 → 侧栏内容」中支持拖拽排序、默认收起与隐藏。

---

## 七、聚合歌单「从链接导入歌单…」与导入前微调（`REQ-060`）

- **链接解析与微调弹窗**（[playlist_link.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/playlist_link.go)、[playlist_link_import.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/playlist_link_import.go)）：
  - 在聚合歌单更多（`...`）菜单新增 **「从链接导入歌单…」**，自动识别网易云音乐与 QQ 音乐歌单链接（支持直接粘贴分享文案与短链重定向）。
  - 识别后展示来源、原歌单名与全部曲目，支持 **全选 / 全不选、单曲勾选/取消、关键词筛选微调**，并可选择 **导入到当前聚合歌单** 或 **新建聚合歌单导入**。

---

## 八、外语歌跨源歌词翻译补全与 LRC 对齐优化（`REQ-061`）

- **跨源歌词补全**（[multi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/multi.go)、[lrc.go](file:///D:/Cloudy-Multi/cloudy-local/internal/music/lrc/lrc.go)）：
  - 当 QQ 曲目的外语（韩/日）歌词缺少中文翻译或歌词为空时，自动通过已合并 peer 或跨源匹配拉取网易云同名曲目的完整翻译 / 逐字 / 罗马音歌词。
  - `lrc.AttachTranslation` 放宽至 `±150ms` 就近时间戳对齐并过滤 `//` 空翻译占位行。

---

## 九、修复覆盖安装 / 重启后队列快速连切（`REQ-062`）

- **播放熔断与队列源映射持久化**（[player.go](file:///D:/Cloudy-Multi/cloudy-local/internal/player/player.go)、[session.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/session.go)、[multi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/multi.go)）：
  - 暂停恢复预载（`!p.playing`）加载失败时不再自动跳歌；正常播放时连续自动跳过不可播曲目上限熔断为 **5 首**。
  - `session.json` 新增 `multiTracks` 字段持久化队列中 QQ 曲目的 `music.Track` 源信息，重启恢复时自动重新登记回 `multiBridge`。

---

## 十、Android PE 同步更新（`REQ-063`）

- **Mobile Core 与 Kotlin 适配**（[handlers.go](file:///D:/Cloudy-Multi/cloudy-local/cmd/cloudy-mobile-core/handlers.go)、[state.go](file:///D:/Cloudy-Multi/cloudy-local/cmd/cloudy-mobile-core/state.go)、[CoreApiClient.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/data/CoreApiClient.kt)、[PlayerViewModel.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/PlayerViewModel.kt)）：
  - 交叉编译最新 `arm64-v8a` / `x86_64` `libcloudycore.so`，升级 `GET /api/stream/qualities` 为全档位探测，新增 `POST /api/stream/stall` 卡顿/报错上报接口并持久化音源健康状态。
  - Android 端接入解码报错自动换源（最多重试 3 次）、持续缓冲 8 秒卡顿自动换源及切歌/预取跟随设置页音质。

---

## 十一、Android PE 完整对齐 PC 歌单、链接微调导入与歌词翻译补全（`REQ-064`）

1. **Mobile Core 歌单与链接解析 API**（[handlers.go](file:///D:/Cloudy-Multi/cloudy-local/cmd/cloudy-mobile-core/handlers.go)）：
   - 聚合歌单扩展：`POST /api/local-playlists`（新建）、`PUT /api/local-playlists/{id}`（重命名 / 设封面）、`DELETE /api/local-playlists/{id}`（删除）、`POST /api/local-playlists/resolve-link`（解析网易云/QQ 链接）、`POST /api/local-playlists/{id}/tracks/batch`（批量写入）。
   - QQ 个人歌单：`GET/POST /api/qq/playlists`、`PUT/DELETE /api/qq/playlists/{id}`、`POST/DELETE /api/qq/playlists/{id}/tracks`。
2. **PE 客户端界面与播放能力同步**（[LibraryScreen.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/LibraryScreen.kt)、[PlaylistDetailScreen.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/PlaylistDetailScreen.kt)、[PlaylistDialogs.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/PlaylistDialogs.kt)、[CloudyComponents.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/CloudyComponents.kt)、[NowPlayingSheet.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/NowPlayingSheet.kt)）：
   - **媒体库 & 侧栏**：展示「聚合收藏歌单」（新建、重命名、删除、从链接导入）与「QQ 音乐歌单」（「我喜欢」及自建歌单新建/重命名/删除）。
   - **歌单详情 & 歌曲菜单**：聚合歌单支持「链接导入」弹窗（自动识别网易云/QQ 链接，勾选/全选/全不选/搜索筛选微调曲目，支持导入当前或新建聚合歌单）及歌曲「设为歌单封面」；QQ 歌单支持加歌（自动跨源匹配）与移除歌曲；音质弹窗中 QQ 无损展示 `SQ FLAC`。
   - **核心同步**：重编双架构 `libcloudycore.so`，同步外语歌跨源歌词翻译补全、LRC `±150ms` 对齐及分级音质校验标准。


---

## 十二、PC 与 PE 搜索分页、QQ 曲目歌手跳转及防山寨双源聚合歌手页同步（`REQ-065`）

1. **QQ 搜索分页与搜歌手上限修复**（[qq.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/qq/qq.go)、[artist.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/qq/artist.go)、[ui_search.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_search.go)）：
   - 修复登录态 QQ `DoSearchForQQMusicDesktop` 传入字符串页码/每页条数被服务端忽略导致搜索卡在 15 首的问题；将 QQ `search_type=1` 的 `num_per_page` 钳制在 `30` 以内并保留「歌手」搜索 Tab 的来源切换与分页。
   - 收紧「原唱」置顶判断：提高翻唱票数门槛并要求原唱标题或歌手匹配当前搜索词，避免搜歌手名时误置顶无关原唱；切换搜索来源同步清空页面缓存。
2. **防山寨跨源歌手配对与 QQ 曲目歌手点击跳转**（[artist.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/artist.go)、[multi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/multi.go)、[ui_artist.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_artist.go)）：
   - 解析 QQ 歌曲/歌单/歌手接口中的 `singer[].mid` 生成稳定合成歌手 ID，播放页及歌曲菜单均可直接点击跳转歌手主页（含旧缓存按歌手名反查兜底）。
   - 跨源自动配对禁用易被山寨号篡改的 `Alias`，仅匹配主名与官方译名并按作品数降序验证（主名精确匹配放宽至单首重叠即确认），双源热门/最新曲目交替穿插合并，解决无版权热门曲过少导致的无法聚合与山寨号混入。
3. **Android PE 端歌手页与搜索升级**（[handlers.go](file:///D:/Cloudy-Multi/cloudy-local/cmd/cloudy-mobile-core/handlers.go)、[SearchScreen.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/SearchScreen.kt)、[ArtistDetailScreen.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/ArtistDetailScreen.kt)、[NowPlayingSheet.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/NowPlayingSheet.kt)、[AppViewModel.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/AppViewModel.kt)）：
   - Mobile Core 新增 `artistList` 序列化、`GET /api/search?kind=artists`、`GET /api/artist`、`GET /api/artist/latest`、`GET /api/artist/resolve` 并重编双架构 `libcloudycore.so`。
   - PE 搜索页新增「单曲 / 歌手」切换与「加载更多」分页；新增 [ArtistDetailScreen.kt](file:///D:/Cloudy-Multi/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/ArtistDetailScreen.kt) 展示双源聚合热门/最新曲目；播放页歌手名支持点击直达歌手主页。


---

## 十三、Android PE 登录与同步能力补全（`REQ-067 ~ REQ-075`）与播放页全套质感升级（`REQ-076`）

1. **网易云个人歌单、每日推荐、红心、评论与心动模式（`REQ-067 ~ REQ-069`）**：
   - Mobile Core（[handlers.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-mobile-core/handlers.go)）新增 `/api/netease/playlists`、`/api/netease/playlist?id=`、`/api/daily`、`/api/like/status`、`/api/like`、`/api/comments`、`/api/heart-mode/start`、`/api/heart-mode/next`。
   - PE 端（[HomeScreen.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/HomeScreen.kt)、[LibraryScreen.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/LibraryScreen.kt)、[CommentsSheet.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/CommentsSheet.kt)、[NowPlayingSheet.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/NowPlayingSheet.kt)）接入每日推荐、个人歌单与详情重试刷新、歌曲红心、网易云/QQ 评论面板、心动模式续播、歌词三态（原文/意译/音译）与横屏手势分页。
2. **网易云原生登录、QQ 桌面 UA 与启动恢复竞态修复（`REQ-070 ~ REQ-074`）**：
   - 共享 Go 核心（[auth.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/netease/auth.go)、[state.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-mobile-core/state.go)）支持 eapi 账号密码登录与手机验证码登录，启动时同步恢复会话并在依赖账号信息的接口中通过 `waitRestore` 避免空状态覆盖 UI。
   - PE 登录页（[NeteaseLoginDialog.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/auth/NeteaseLoginDialog.kt)、[NeteaseVerifyWebView.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/auth/NeteaseVerifyWebView.kt)、[QQLoginWebView.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/auth/QQLoginWebView.kt)）默认手机验证码 + 60 秒倒计时、自动弹出官方行为验证 WebView（`-462`/`8821`），QQ WebView 固定桌面 Chrome UA。
3. **左侧边栏与播放页个性化升级（`REQ-075 ~ REQ-076`）**：
   - 个性化设置（[UiPreferences.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/theme/UiPreferences.kt)、[SettingsScreen.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/screens/SettingsScreen.kt)）支持侧边栏显隐/宽度/分组/底部入口定制，以及播放页与歌词偏好持久化（含新增「减弱流光动态效果」开关）。
   - 播放页（[NowPlayingSheet.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/components/NowPlayingSheet.kt)、[CloudyApp.kt](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-android/app/src/main/java/com/cloudy/multi/ui/CloudyApp.kt)）Android 13+ 接入 AGSL `RuntimeShader` 动态多色流光背景（低版本平滑降级到 `FluidBackdropCanvas`，开启「减弱流光」则静止展示降载）、封面弹簧缩放与阴影层次过渡、全屏歌词页沉浸控制栏隐显与快捷对齐切换按钮、保留防回弹进度条拖拽与 YRC 逐字辉光。

---

## 十四、合并上游 `nya-owo/cloudy` `v1.5.2`（`9ff7871 → 6533ed44`）与 `mygo`（`c02dadf9`）

1. **上游核心与播放体验同步**（[mygo-local](file:///D:/Cloudy-Multi/cloudy-multi-repo/mygo-local)、[cloudy-local/internal/player](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player)、[cloudy-local/internal/lyrics](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/lyrics)）：
   - **`mygo-local` 升级到 `c02dadf9`** 并保留本地 D3D11 歌词字形白线修复（`sampleLocal` 重编译 `shaders.go`）：新增 AMD 显卡自动回退 1.4.6 液态玻璃着色器兼容（`MYGO_GLASS_LEGACY`）、失焦收起气泡提示、窗口级 Toast 后台自动收尾。
   - **歌词与播放器**：合并同时间戳的双语 LRC 译文行（`#544`）；MP3 按已下载帧索引精确 seek（`#588`，保留 `REQ-056` 坏帧容错重同步 `resyncs`/`br`/`dr`）；分析页与智能过渡统一使用 Albrecht–Shanahan 调性模板及倍速 BPM 节拍对齐（`#574`、`#575`、`#579`、`#586`、`#587`、`#589`）。
   - **桌面界面与自动化**：抽屉与页面底色跟随封面及主题色（`#465`）、小窗与隐藏时视图/封面内存释放（`#464`）、应用图标支持选回暹罗猫（`#567`）、MCP 新增喜欢状态/播放模式与按 ID 搜歌/播歌（`#557`、`#138`），并同步 `libcloudycore.so` 到 Android PE。
