# LESSONS.md — Cloudy Multi 复利经验库

只记录已实测验证的坑点（现象 → 根因 → 约束/回归测试），每次修关键 Bug 后追加 2–4 行；过期条目定期合并清理。

## 安装器与打包

- **安装器卡死 / 火绒警告**：本机 `Winmgmt`（WMI）死锁会卡死 `taskkill.exe /IM` 与 `Get-CimInstance`；隐藏启动 `powershell.exe` 会触发火绒「隐藏执行PowerShell」。约束：`Cloudy-Multi.iss` 必须通过 Inno Setup `[Code]` 直接调用 Win32 Toolhelp32 API（`CreateToolhelp32Snapshot` / `Process32FirstW` / `TerminateProcess`，`SizeOf(TProcessEntry32W)=556`）。
- **测试包向导格式**：不要使用已否决的 `DisplayDiagnostic` `zip/6` 精简向导。约束：测试包与正式包统一使用 `lzma2/ultra64` + 完整「覆盖安装 / 全新安装」向导（`AppId={{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}}`）。
- **测试包必须携带完整安装版 `-ldflags`（`distprofile.mode=installed`）**：`test13–test15` 曾漏传 `-X netease-music-mygo/internal/distprofile.mode=installed`（及 `qqCommentsExperiment`/`qqSQExperiment`/`production`/`package*` 与 `rsrc_windows_amd64.syso`），导致 `distprofile.Installed()` 为 `false`、误用 `%APPDATA%\Cloudy-multi` 而非 `%LOCALAPPDATA%\Cloudy-Installed\app`，重启后误报「这首歌来自网易云音乐，它的插件还没有安装」。约束：所有 PC 测试包必须严格沿用 `pcfix22\build.ps1` 的完整 `-ldflags` 与临时 `main.go` + `.syso` 打包流程。
- **增量签名参数与编码**：`scripts/sign-update.ps1 -PrevArchives` 需传 `ver=path.tar.gz`，且应在同一 PowerShell 会话用 `& script.ps1` 调用（避免 `powershell -File` 畸形解析数组）。含中文的 `.ps1`/`.iss` 须带 UTF-8 BOM，否则 PowerShell 5.1 会按 GBK 乱码。

## QQ 音乐与插件

- **QQ `CgiGetVkey` 返回 `code=2000`**：`https://u6.y.qq.com/cgi-bin/musics.fcg` 对 `CgiGetVkey` 无论是否签名/是否绿钻均返回 `code=2000`。约束：统一使用 `https://u.y.qq.com/cgi-bin/musicu.fcg`，修改时同步检查内置 `internal/source/qq/qq.go`、聚合版 `cloudy-plugin-qq` 与纯上游 `cloudy-upstream-plugin-qq`。
- **插件覆盖内置 QQ 源**：`v12_plugins.go` 允许 `plugins/qq` 覆盖内置 `a.qqRef`。排查 QQ 音质/取流异常时，先查 `cloudy.log` 的 `quality-probe: source=qq ... reason=` 并核对 `plugins/qq` 版本。
- **上游兼容插件重复挂载内置源**：`plugin.json`（`cloudy api: 1`）走 `a.v12Plugins` 绕过原生 `manifest.json` 内置源冲突检查，导致音源总览出现两个「QQ 音乐」。约束：`mountedPluginSourceIDs()` 与 `settingsSourcesPage` 均须过滤 `netease`/`local`/`qq`/`lx.*`（`TestMountedPluginSourceIDsExcludesBuiltInQQAndNetease`）。
- **插件启用/重载 AB-BA 死锁**：`toggleV12Plugin`/`reloadV12Plugin` 在主线程同步等待 goja `onEnable`，而 `ensurePluginBackdrops()` 调用 `a.win.NativeHandle()` → `onMainValue` 反过来阻塞等待主线程 12s 超时并置 `StatusError`。约束：主线程就绪后原子缓存 `hostHWND`（`uintptr` 配合 `atomic.{Load,Store}Uintptr` 与包级 `pluginBackdropsMu`，避免 `covered_test.go` 值拷贝触发 `copylocks`），`toggleV12Plugin`/`reloadV12Plugin` 在 `a.win != nil` 时异步执行且开关排除 `StatusError`（`TestToggleEnableWallpaperPluginDoesNotDeadlockOrCallNativeHandle`）。
- **QQ 原生 QRC 歌词被 JS 插件绕过**：已装的 `plugins/qq/index.js` 只请求旧版 `fcg_query_lyric_new.fcg`（无逐字/无翻译/无音译）。约束：歌词拉取统一走 `fetchLyricsForRef`（`sources.go`、`multi_media.go`、`more_words.go`），在插件适配器覆盖 `sources["qq"]` 时优先调用原生 `internal/source/qq` 的 QRC 解码（失败回退插件），回归测试 `TestFallbackMediaLyricsPrefersNativeQQOverV12Plugin`、`TestLyricsMusicuDecodesQRCWithTransAndRoma`。
- **跨源同曲匹配与 LX 音质探测**：艺人名含空格/标点差异（如 `G.E.M. 邓紫棋` ↔ `G.E.M.邓紫棋`）需走 `compactArtistText`（`TestRankFallbackMatchesDaoShuAcrossSpaces`）；`probeLXLevels` 须保留实际回退档位并去重，冷却中 LX 源后置而非隐藏（`TestProbeLXLevelsKeepsActualFallbackTier`、`TestEnsureTrackQualityProbeIncludesCooledLXAfterHealthy`）。

## UI、搜索与登录稳定性

- **搜索页退出/切换 QQ 崩溃**：`qq_multi.go` 的 `setQQSession`/`signOutQQ` 清空 `a.searches` 后未重载当前路由，导致 `ui_search.go:searchPage` 解引用 `nil`。约束：清空后若 `a.route.page == pageSearch` 立即 `a.load(a.route)`，并在 `searchPage` 保留 `d == nil` 兜底（`TestSignOutQQOnSearchPageReloadsCurrentRoute`）。
- **扫码页空指针与逆向回缩动效**：`qrTile.blow()` 需判空 `old`（上游 `nya-owo/cloudy#739`）；网易云扫码成功回缩圆环目标为二维码卡片中心 `a.lm.tile`（半径 `36px`），`picFade = words` 消除双头像重影（`TestLoginDoneCircleReversesIntoAvatar`）。
- **后台切歌后底栏歌名/封面卡在上一首或重影**：`mygo-local/ui/window.go` 的 `waitDisplay` 在窗口隐藏时调用 `p.FrameNow()`（Windows 隐藏窗口不触发 `WM_PAINT`）未清空 `h.rt.frameAt`，导致恢复显示首帧沿用隐藏前时间戳、切换动画冻结或新旧歌名重叠。约束：`p.FrameNow()` 返回后立即清零 `h.rt.frameAt`（移植上游 `nya-owo/cloudy#751` / `mygo f55bcaf88989`，回归测试 `TestFrameNotDrawnLeavesNoTime`）。

## 桌面歌词假名
- 桌面假名子开关随日语假名总开关显隐，任务栏保留原文和副行。横排按 UTF-16 字位定位，扣除额外行距和正文上方留白，竖排按实际字格和字体高度排版。
- 用本地词典设置 FURIGANA_TEST_DICT 后运行 TestOverlayFurigana 和 TestTaskbarLyrics 系列，检查桌面标注及任务栏双行显示。

## PC 网络请求与分段传输
- 插件索引并发取回后按订阅顺序去重，官方主源优先。成功检查后一分钟内切回更新页复用结果，手动刷新始终可触发新检查。
- 词典自动选源要检测响应正文和停滞，校验通过才替换本地文件。手动指定源时保持单源。
- 在线播放和下载只在已获准的同一 URL 上预取。校验 206、Content-Range 和可用的版本标记，首段直读，后续按序交付。回归运行 internal/rangeread 及播放器续传、跳转和缓冲测试。

## Windows 渲染、动态壁纸与内存

- **插件视频帧率**：插件指定 1～120 FPS 上限，宿主不能再压到 30。源帧率较低时保留源节奏，FFmpeg 用 source_fps 取较小值，MF 软件解码在转换前按时间戳跳帧，避免限帧变慢放。
- **静置播放抽动**：D3D11 壁纸限帧若以实际选中帧为下一次起点，30 fps 限 24 会降到 15。按固定时间网格取最近的源帧，未限帧时沿用源 PTS。测试素材 3708869407 前 4 秒选帧从 60 恢复到 96。
- 解码停顿后避免突发追帧，循环回卷要扣除已耗时间。共享纹理和刷新标记在同一锁内交接。回归运行 TestMFFrameClock、TestD3D11Wallpaper 和 TestD3D11ZeroCopyMF 系列。

- **BitBlt 兼容模式残影**：`r.bitblt` 开启时必须同步禁用 `r.ctx1` 局部刷新（强制整帧重绘），避免外部 overlay 写入后保留残影（`TestCompatRepaintsExternalDamage`，上游 `nya-owo/mygo#20`）。
- **显卡伪装兼容引导**：如 RTX 5070（`0x10de`/`0x2f04`）被改名为 `GTX 750 Ti` 或跨厂商改名时，启动前仅用纯 DXGI（`dxgi.dll`，零 WMI）读取 `VendorID`/`DeviceID`/`DedicatedVideoMemory` 做硬矛盾检测（含精简 PCI ID 型号推断与 `nvidia-vram-mismatch`）；未显式选择时**不强制开启兼容模式**，而是弹窗大字提示「如出现花屏、闪屏或重影，请切换到显示兼容模式」（提供「暂不开启 / 切换并重启」，`TestDetectSpoofedAdapter`、`TestFormatAdapterSummaryAndKnownGPU`、`TestDisplayAutoCompatAndGuideDialog`）；兼容模式（`BitBlt`）仅禁用桌面透出材质（`VibrancyNone`），应用内液态玻璃与首页视频/图片/Shader 壁纸保持可用（`ui_main.go` 放行 `homeBackdrop`，`TestDisplayCompatPreference`）。
- **动态壁纸持续读盘**：本地视频 `≤ 64 MiB` 需经 `SHCreateMemStream` + `MFCreateMFByteStreamOnStream`（设置 `MF_BYTESTREAM_CONTENT_TYPE`）在内存循环，超限回退 URL（`TestD3D11ZeroCopyMFMemoryLoopZeroDiskIO`）。
- **4K 动态壁纸每帧驱逐与开关播放页卡顿**：4K 环缓冲槽位（~33.2 MB）超出 `imageCacheLimit`（32 MB），导致 `trimImages(limit > 0)` 每帧驱逐重建共享纹理；且开关播放页时双次绘制壁纸并分配 4K `nowPlayingReveal` 离屏目标。约束：`trimImages(limit > 0)` 跳过 `sharedHandle != 0`（`TestTrimImagesPreservesSharedTexturesUntilIdle`），同源背景走 `paintSharedRootBackdrop` 单次绘制并跳过 `nowPlayingReveal`（`TestSharedPluginBackdropSinglePaintDuringNowPlayingTransition`）。
- **任务栏歌词第二行被横向截断**：丢弃 `c.MeasureText` 实测行高且外层 `col` 缺 `AlignSelf(ui.Stretch)` 会让 `col.ClipY()` 裁掉第二行底部。约束：使用实测行高传入显式 `lineH`、按可用高度轻度缩放并补 `AlignSelf(ui.Stretch)`（`TestTaskbarLyricsSecondLineNeverVerticallyClipped`）。
- **内存占用控制**：`pluginCover` 封面缩放至 ≤ `512px` JPEG；LX `goja` 空闲 Worker `90s` 回收且 `> 100 KB` 脚本同步淘汰编译缓存；`watchQuiet()` 设默认 `debug.SetMemoryLimit(384<<20)`（此前 `192 MiB + GOGC=75` 导致切换播放/分析页时 30s 内 223–444 次 GC 风暴，尊重显式 `GOMEMLIMIT`）。
- **单测污染宿主机缓存目录**：`newTestApp()` 未设 `settings.path` 时 `startupCacheDir()` 曾回退到本机 `AppData\Local\Cloudy\cache\startup`，导致前序用例写入的缓存干扰 `TestPlaylistAndRadioLaterWins`。约束：`startupCacheDir()` 在 `testing.Testing() && a.settings.path == ""` 时返回 `""`。
- **最小化/托盘深度释放与 `sweepLaid` 抖动**：`a.sweepLaid [4]` 在 44 行注音歌词下 100% 抖动失效（`layoutSweep` 累计 `217–808 MB`）→ 扩至 `[64]`；`artLimit` `32→16 MB`、`hiddenArtLimit` `8→2 MB`、`releaseViews()` 清空 `sweepLaid`/`furiganaCache`（`a.backdrop` 仅 `48×48` 无 decoder 位图，`ReleasePixels()` 是空操作）。最小化满 `10s` 升级为托盘深度释放并在 `FreeOSMemory()` 后仅于仍隐藏/最小化时调用 `SetProcessWorkingSetSize(-1,-1)`（恢复时取消并重置 `art.setHidden(false)`）。
- **无公网 IPv6 网络直连 `music.163.com` 超时**：DNS 返回 `AAAA` 但本机无公网 IPv6 时双栈拨号易抖动超时；`netproxy` 新增 `EnableIPv6` 开关（默认关闭，`tcp4`/`udp4`/`ip4`，保留 `[::1]` 回环与自定义 SSRF `DialContext`，`TestIPv6DefaultOffAndToggle`），`safeDialContext` 同步走 `pickDialIP`。
- **Kagome 日语词典常驻 88.5 MB 与四大热路径分配**（`heap.pprof` 实测 `inuse=143.23 MB`、`alloc=25.52 GB`）：`kagome-dict` 启动无条件 `Preload` 独吞 `88.49 MB` / `47.8 万` 对象 → 已改为按需懒加载 + 隐藏/关闭 `Unload()`，并新增无指针扁平只读 `ipa.furi`（`21.20 MB`）+ 纯 `syscall` `mmap`（`mmap_windows.go`/`mmap_unix.go`、`flat_dict.go`），打开仅 `0.5 ms`，Go 堆降为 **`0.25 MB`**（`TestFlatDictMatchesKagomeAndStaysOffHeap` 与 `kagome/v2` 完全一致，编译完立即 `FreeOSMemory`）。`d3d11.go:call(...)` 可变参数 + `//go:uintptrescapes` 在 `drawBuilt` 内层循环导致 `9.09 GB` 堆逃逸 → 改用定参 `call1..call6` 与 `r.scratch` 字段并跳过重复 `ClipMask` 绑定；`accessTree` 改双缓冲（`BenchmarkAccessTree` `0 B/op`）；`thumbGlyph` 缓存 PNG 字节（`TestThumbGlyphCacheReusesEncodedPNG`）；`music.SizedImage` 去正则快路径（`TestSizedImage` `0 allocs/op`）。
- **UI 主线程卡顿看门狗**：`ui_watchdog.go` 心跳探测必须用 `mygo.RunOnMain`（不要用会触发重绘的 `a.post()`），并在 `OnBeforeQuit` 停止，仅在超 `3s` 且非休眠时钟跳变时按 `30s` 冷却写入主线程堆栈（`TestUIWatchdogLogsStallAndRecovery`）。

## 发布与网络运维

- **代理与认证**：GitHub API/Git 走 `http://127.0.0.1:7897`（凭证用 `git credential fill`，`gh` keyring 已失效）；Gitee 直连 `--noproxy '*'`（`$env:GITEE_TOKEN`）。Gitee API `releases` 列表按从旧到新返回，查特定 tag 应拉全量/按 `tag_name` 匹配。
- **保密与仓边界**：永不读取/打印 `mygo-update.key`、Token 或 Cookie；`docs/PR-TASKBAR-LYRICS.md` 保持未跟踪。纯上游 `cloudy-upstream-plugin-*` 与聚合版 `cloudy-plugin-*` 严格分开维护。
