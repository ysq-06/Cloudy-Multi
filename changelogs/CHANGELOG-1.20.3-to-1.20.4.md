## Cloudy Multi 1.20.4

### 稳定性与插件修复

- **修复启用/重载动态壁纸插件导致软件未响应且不生效**：移除 `ensurePluginBackdrops()` 中跨线程调用 `a.win.NativeHandle()`（改用主线程启动时原子缓存 `hostHWND` 及包级 `pluginBackdropsMu`/管理器互斥锁保护），并将 `toggleV12Plugin` 与 `reloadV12Plugin` 改为后台异步执行（带每插件防重入与「启用中… / 停用中…」状态提示），彻底消除主线程等待 `onEnable` 与 goja 协程等待 `NativeHandle()` 的 AB-BA 死锁；同时排除 `StatusError` 状态避免失败插件开关误显为已启用。
- **修复音源总览重复显示两个「QQ 音乐」**：`mountedPluginSourceIDs()` 与 `settingsSourcesPage` 过滤内置源（`netease`、`local`、`qq`、`lx.*`），防止上游兼容格式插件 `cloudy-plugin-qq` 重复挂载显示。

### 4K 动态壁纸与播放页过渡流畅度

- **修复 4K 共享视频纹理每帧被驱逐重建**：`mygo-local` 的 `trimImages(limit > 0)` 跳过外部共享纹理 `sharedHandle != 0`（仅在 `Idle()`、`sweep()` 与 `Release()` 时释放），消除 4K 视频环缓冲槽位超过 `32 MiB` 缓存上限导致的频繁重建与掉帧。
- **多槽位环缓冲回退与目标帧率跳帧**：`blitView` 按顺序尝试所有非 `front` 槽位（`4ms` / `8ms`）减少 `acquireTimeouts` 阻塞；当目标帧率低于视频源帧率时，`renderNextFrameMinTS` 跳过多余中间帧并在空闲/EOF 后干净重置时钟。
- **消除开启动态壁纸时开关播放页卡顿**：当首页与播放页共用同一插件背景时，改为在 `root` 单次绘制（`sharedPluginBackdrop`）并在过渡期跳过 4K `nowPlayingReveal` 离屏渲染目标，浅色模式遮罩随 `npK` 平滑淡出。

### 任务栏歌词修复

- **修复任务栏歌词第二行字体被横着裁切**：改为使用 `c.MeasureText` 实测行高计算显式 `lineH`（超出任务栏可用高度时按比例轻度缩放），为文本外层列补充 `.AlignSelf(ui.Stretch)` 避免 `col.ClipY()` 裁掉第二行底部；同时将默认宽度提升至 `220 DIP`、采用 `P95 + 16 DIP` 宽度估算，并在异步译文抵达后自动重测宽度。

### 安装与升级说明

- Windows 64 位用户可下载 `Cloudy-Multi-Setup-1.20.4-261226.exe`；已有版本支持应用内签名增量更新（覆盖 `1.16.6`、`1.20.0`、`1.20.1`、`1.20.2`、`1.20.3`）。
- 手动覆盖安装保留全部配置、登录态、插件与聚合歌单。
