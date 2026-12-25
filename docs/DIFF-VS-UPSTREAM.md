# Cloudy Multi vs 上游项目详细差异对比

> 对比日期：`2026-12-25`
>
> | 对象 | 仓库 / 分支 | 基线版本 / Commit |
> |---|---|---|
> | **聚合版（当前正式版）** | `ysq-06/Cloudy-Multi` · `feat/upstream-ccea66b-batch1-2` | **`v1.20.3 / 261225`**（`316a9b3`） |
> | **上游应用（同步基线）** | `nya-owo/cloudy` | `ccea66b`（`1.5.5-preview.5` 前后） |
> | **上游应用（最新主线）** | `nya-owo/cloudy` · `main` | `8c9ee4a`（含 `v1.5.3` Linux 过渡版） |
> | **上游框架（本地魔改基线）** | `nya-owo/mygo` | `c02dadf9`（上游 `cloudy` `go.mod` 已迁至 `da3657e7f86a`，`mygo` `main` 至 `5cfc0b7`） |

---

## 一、总体规模与精确文件统计

| 对比范围 | 本地文件数 | 上游文件数 | 完全相同 | 修改 | 新增 | 上游独有 / 未携带 |
|---|---:|---:|---:|---:|---:|---:|
| `cloudy-local/` vs `nya-owo/cloudy@ccea66b` | **1,390** | **1,155** | **421** | **535**\* | **434** | **199** |
| `nya-owo/cloudy@8c9ee4a` vs `ccea66b` | — | **1,159** | — | — | +4 文件 | 共 6 个提交（见第四节） |
| `mygo-local/` vs `nya-owo/mygo@c02dadf9` | **1,942** | **1,936** | **1,907** | **29** | **6** | **0** |

\* *经 LF 规范化字节级全量核验，`cloudy-local/` 的 **535** 个修改文件与 `mygo-local/` 的 **29** 个修改文件均为 **100% 真实内容差异**（`CRLFOnly = 0`）；`internal/app/` 下 414 个修改文件的主因是上游 `ccea66b` 转向去内置源（`main_source`）与 `internal/audio`，而聚合版保留内置双源并深度改造应用层。`mygo-local/` 共 **35 个文件差异**（新增 6、修改 29、删除 0），其中除 `v1.06` 保留的 2 个 D3D11 着色器文件（`shader.hlsl`、`shaders.go`）外，其余 33 个文件合计 **`+1,567 / -111` 行**。*

### 1.1 上游独有 / 聚合版未携带的 199 个文件构成

| 类别 | 文件数 | 说明 |
|---|---:|---|
| `internal/app/support/avatars/*` | **122** | 上游赞助者墙头像（聚合版未随包携带） |
| `internal/audio/*` | **32** | 上游新拆出的内嵌音频包（聚合版继续复用 `mygo-local/audio`） |
| `internal/plugin/*`（上游新版宿主） | **22** | 上游 `cloudy api: 1` 插件宿主（如 `archive.go`、`calls.go`、`grant.go`、`host.go`、`install.go`、`network.go`、`release.go` 等）；聚合版改为自研 **API v1.3** 宿主（`internal/plugin/` **46 文件**）+ 上游兼容层（`internal/sourceplugin/` **24 文件**） |
| 其它平台 / 结构差异 | **23** | 含去内置源重构（`main_source*.go`、`source_states*.go`、`plugin_needs_test.go`）、Linux GTK 4.14 迁移（`update_gtk*.go`）、设置分拆文件（`ui_settings_{look,lyrics,sound,storage,system}.go`）、`ui_support_{cup,hall}.go`、`taskbar_lyrics.go`、`desk_input.go`、`lyric_match.go`、`ui_login_qr_test.go`、`docs/plugins*.md`、`support/nya.jpg`、`resources/icon-mac.png` |

### 1.2 聚合版独有子项目、工程目录与配套插件生态

| 路径 / 仓库 | 规模与用途 |
|---|---|
| `cloudy-android/` | **50 个文件**（含 `app/src/` **40 个文件**）：Android PE 原生 Jetpack Compose 客户端（SaltUI + Media3） |
| `cloudy-local/cmd/cloudy-mobile-core/` | **10 个文件**：共享 Go 移动核心，编译双架构 `libcloudycore.so` 供 Android 端调用 |
| `docs/` | 专项架构与使用文档（`DIFF-VS-UPSTREAM.md`、`LESSONS.md`、`PLUGIN-API-GUIDE.md`、`plugins.zh-CN.md`、`v1.14` / `v1.17` / `v1.20.2` 规格、`PC-USER-GUIDE.md` 等） |
| `changelogs/` | `CHANGELOG-1.00-to-1.01.md` 至 `CHANGELOG-1.20.2-to-1.20.3.md` 共 **14 份**独立版本变更日志 |
| `scripts/` | 5 个工程脚本：`build-pc.ps1`、`sign-update.ps1`、`test.ps1`、`build-android-core.ps1`、`build-ffmpeg-mini.sh` |
| `plugins/sdk/cloudy-plugin.d.ts` | 完整 TypeScript SDK 类型定义及最小示例（`hello-source`、`quick-command`） |
| `AGENTS.md` / `BUILDING.md` | 聚合版精简开发规范与构建指引（不改动上游 `cloudy-local/AGENTS.md`） |
| `cloudy-plugins`（独立仓库） | 聚合版插件市场 `RegistryIndex`（7 项：`bilibili`、`bodian`、`community.wallpaper-engine`、`fnos`、`kugou`、`netease`、`qq`） |
| `cloudy-upstream-plugins`（严格隔离） | 纯上游适配插件仓库（6 款：`bilibili`、`bodian`、`fnos`、`kugou`、`lx`、`qq`），禁止与聚合版混用 |

---

## 二、核心架构范式对比（一览表）

| 维度 | 上游 `nya-owo/cloudy`（`ccea66b` / `v1.5.3`） | 聚合版 `Cloudy Multi`（`v1.20.3`） |
|---|---|---|
| **音源定位** | 逐步转向「去内置音源」通用壳，音源交由外部插件提供（`main_source.go`） | **内建双官方源（网易云 + QQ 音乐）+ 洛雪（LX）沙箱 + 跨源聚合引擎**，同时兼容外部音源插件 |
| **插件体系** | 单轨 `plugin.json`（`cloudy api: 1`），22 个宿主文件 | **双轨兼容**：自研 `goja` **API v1.3**（46 文件，19 项权限）+ 上游 `api: 1` 兼容层 `sourceplugin`（24 文件） |
| **音频后端** | 拆出独立 `cloudy/internal/audio`（32 文件） | 复用 `mygo-local/audio`（含 WASAPI 独占修复） |
| **GUI / 渲染框架** | `nya-owo/mygo`（`go.mod` 指向 `da3657e7f86a`） | `replace` 锁定本地魔改 `../mygo-local`（35 文件差异：新增 6、修改 29，含 D3D11 共享纹理零拷贝、着色器半像素钳制、定参热路径、双缓冲无障碍树、BitBlt 兼容等） |
| **多端覆盖** | 桌面端（Windows / macOS / Linux） | **Windows x64 桌面端 + Android PE 原生客户端**（共享 `cmd/cloudy-mobile-core`） |
| **分发与更新** | 官方 GitHub Releases；Linux `v1.5.3` 推 GTK 4.14 迁移 | 独立 Inno Setup `AppId` 与目录隔离 + Win32 Toolhelp32 静默退旧 + **GitHub & Gitee 双源回退** + **5 历史版本 Ed25519/bsdiff 签名增量更新** |
| **目录与升级策略** | 官方 `Cloudy` 用户目录 | `%LOCALAPPDATA%\Cloudy-Installed` 完全隔离，与官方版共存互不干扰，禁止从上游自动覆盖更新 |

---

## 三、功能与技术差异详解（10 大板块）

### 1. 多音源聚合与洛雪（LX）自定义音源 JS 沙箱
- **统一跨源桥接**（`internal/source/{netease(3),qq(38),multi(32),lx(15)}` + `internal/netease(101)`）：
  - **1+1 评论数排序聚合搜索**，支持「聚合 / 网易云 / QQ」及动态插件源切换与分页修正。
  - **跨源同歌识别与防山寨配对**（`internal/songmatch`、`internal/legacysongmatch`），支持聚合歌手页（热门 / 最新双源交替聚合）。
  - **本地聚合歌单与链接导入**（`agg_playlists.go`、`playlist_link_import.go`）：右键新建/重命名/自定义封面、默认初始封面自动替换，以及从网易云/QQ 歌单链接解析预览并批量导入。
- **内置纯 Go `goja` 洛雪（LX）运行时**（`internal/source/lx/`）：
  - 持久化 JS Worker Pool，支持 **`90s` 空闲回收与大脚本编译缓存释放**（`v1.20.1`）。
  - 支持多 `.js` 脚本导入、`.json` 含排序批量导入导出、在线导入（含 GitHub 加速站点与自定义反代切换）、手动 HTTP 模板音源。
  - **QQ / 网易云双平台自动分类**、分平台筛选与拖拽排序、定时/手动连通性检测、冷却跳过不可用源及重合度提示。

### 2. QQ 音乐深度原生适配
- **取流端点与协议**：切回 `u.y.qq.com`（修复 `u6.y.qq.com` `code=2000` 失效），恢复绿钻 FLAC 与非绿钻免费曲；`ag-1` 写接口采用 AES-128-GCM（12B 随机 IV）+ **Base64 编码** + `zzc` 签名。
- **原生 QRC 逐字歌词与音译解码**（`v1.20.3`）：
  - 新增 `internal/lyrics/{qrc_des.go,qrc.go}`（移植 MIT 协议 `jixunmoe-go/qrc` 自定义 DES 与 QRC 解析器），`GetPlayLyricInfo` 请求 `"qrc": 1, "trans": 1, "roma": 1`，支持 hex QRC 与 Base64 LRC 双格式解码、翻译/音译挂接及 `songID=0` 空结果重试。
  - 新增 `fetchLyricsForRef`：即使外部 QQ JS 插件覆盖了 `sources["qq"]`，歌词请求仍优先走内置原生 QRC 解码器（失败或为空再平滑回退插件）。
- **统一 QQ 登录中心**：固定前三项「QQ 扫码 / 微信扫码 / 网页登录」+ 浏览器备用，支持换页/关闭取消旧请求防覆盖、登录态变化立即清理探测缓存/路由缓存/冷却记录。
- **QQ 歌单与互动**：侧栏独立分区展示 QQ 个人歌单；自建 QQ 歌单支持 `•••` 菜单（调整顺序/批量操作/重命名/更换封面/分享/删除歌单及单曲/批量移除，含 `qqGen` 会话守卫与失败回滚）；红心同步 QQ「我喜欢」、评论抽屉与数量徽标、「猜你喜欢」并入私人 FM「连续推荐」。

### 3. 跨源播放调度、音质探测与 CDN 容错
- **解除高音质前端硬锁 & 全档位分级探测**（`playback_quality.go`、`multi_media.go`）：未登录/无会员时允许选择高音质并由可用音源兜底；自动模式保留 `best` 到选源阶段，仅将实返档位标为已验证；菜单支持单曲右键换源与切音质。
- **并发竞速与预算收敛**：
  - 跨源回退并发上限 `maxFallbackConcurrency = 3`，竞速总预算 `8s`；自动模式拿到可用流后最多再等 `1.5s` 寻更高音质。
  - 单曲解析总预算 `13s`，播放器单次加载 `20s`，最多自动重试 `2` 次。
  - 主源、手动、缓存、探测与竞速全链路**过滤试听片段**（`isPreview`）。
- **路由缓存与队列预热**：`routeCache`（上限 `256` 条 / TTL `30m`，`probeCacheMaxEntries = 128`），播放稳定后后台单协程预热下一首路由（不预下整首音频）。
- **网易云损坏 CDN 副本 MD5 校验与节点轮换**：解析 `Stream.MD5` 并在写缓存/命中时校验，坏块或异常状态自动按 `m804 → m702 → m802 → m803 → m801 → m701` 轮换节点，全失败返回 `errStreamCorrupt` 且不留坏缓存；缓存键按 `source + level` 隔离。
- **结构化诊断日志**：输出 `[quality-reset]` / `[quality-probe]` / `[stream-start]` / `[stream-primary]` / `[stream-route]` / `[play-open]`（脱敏不含凭据/URL/歌名）。

### 4. 双轨插件生态（API v1.3 + 上游 v1 兼容）
- **自研 `goja` API v1.3 宿主**（`internal/plugin/` **46 文件**）：
  - 向下兼容 `1.0` / `1.1` / `1.2`，声明式 `manifest.json` Schema v1，**19 项细粒度权限**（`network:http`、`source:register`、`storage:local`、`secrets:local`、`events:subscribe`、`player:read`、`player:control`、`library:read`、`library:write`、`ui:notify`、`ui:navigate`、`ui:commands`、`catalog:read`、`settings:read`、`lyrics:register`、`importer:register`、`auth:register`、`ui:backdrop`、`fs:media.read`）。
  - 安全沙箱：DNS SSRF 防护、`allowedHosts` 通配符、多 `Set-Cookie`、禁自动跳转、在途取消；`cloudy.secrets` 使用 Windows DPAPI / 非 Windows AES-256-GCM 加密。
  - **动态设置工作台**（`ui_plugins_studio.go`）：根据 `configSchema` 自动渲染表单（`v1.20.3` 补齐 `number` 类型输入框），支持远程 `RegistryIndex`（SHA-256 校验）订阅安装。
  - **动态壁纸与媒体扩展点**：`cloudy.backdrop` 扩展点驱动 `community.wallpaper-engine`（已支持工坊目录与任意本地视频/图片，`v1.20.3` 上限提升至 **120 FPS**）。
- **上游 `api: 1` 兼容层**（`internal/sourceplugin/` **24 文件**）：可直接加载运行纯上游 `plugin.json` 音源插件，与聚合版内置源和 v1.3 插件并存。
- **内置与扩展包**（`cloudy-local/plugins/`）：`official/multisource`（默认关闭，手动启用）、`addons/cloudy.media.ffmpeg`、`examples/{aurora-backdrop,wallpaper-engine-backdrop}`、`upstream-compat/`（6 款音源插件打包模板与 `dist`）。

### 5. 歌词与假名系统增强
- **多源逐字增强加速与本地缓存**（`internal/wordlyrics`、`lyrics_cache.go`）：
  - 自动剥离 QQ 复合 `songmid|mediamid`（`CleanQQMid`），修复 `AMLL-QQ` 误 404。
  - 高置信度命中立即取消与 `450ms` 宽限早停、已有时间轴歌词时跳过无意义 `lrclib`、酷狗候选并发拉取。
  - **内存 LRU（64 条）+ 磁盘缓存（300 条、7 天 TTL、自动淘汰损坏/旧版文件）**，版本升至 `v3` 自动失效旧版非逐字缓存。
  - 播放链路接入可取消 `ctx` 与预加载预增强。
- **日语汉字假名注音**（`internal/furigana/` **7 文件** + `lyric_furigana.go`）：
  - 设置内按需下载 11 MB 词典（默认镜像优选切换）。
  - `v1.20.3` 重构为 **Kagome 无指针 `mmap` 扁平词典 `ipa.furi`**（`flat_dict.go`、`mmap_windows.go`、`mmap_unix.go`），消除约 `88.5 MB` Go 堆常驻，支持按需懒加载与并发世代安全卸载。
- **播放页歌词工具栏与多形态歌词**：
  - `v1.20.3` 将 **「假名」拆分为独立胶囊按钮**（与 `原文 | 意译 | 音译` 互斥三选一分离），宽窗单行居中、窄窗/矮横屏自动折为两行居中并动态预留竖屏底部高度。
  - **桌面歌词悬浮控制栏**：新增上一首 / 播放暂停 / 下一首。
  - **Windows 任务栏悬浮歌词**（`taskbar_lyrics_windows.go`、`taskbar_uia_windows.go`、`ui_taskbar_lyrics.go`）：独立透明置顶点击穿透窗口（**不注入 `explorer.exe`**），**28 项持久化配置字段**（`settings.go` 第 283–310 行）、任务栏区域可视化测试与 JSON 导出、全屏自动隐藏、动态降频。

### 6. 内存、GC、省电与 D3D11 动态壁纸
- **Go 活跃堆与 GC 抖动治理**：
  - `pluginCover` 封面下采样（`v1.20.1` Go 活跃堆 `84.3 → 43.2 MB`，`-48.8%`）。
  - `v1.20.3` 默认 `defaultMemoryLimit = 384 MiB` 并恢复默认 `GOGC`（修复此前 `192 MiB / GOGC=75` 在播放页/分析页引发的 GC 风暴）；`thumbGlyph` 复用已编码 PNG；`music.SizedImage` 去正则快路径；`sweepLaid` 扩容至 `64`。
  - `mem_release.go` / `mem_trim_windows.go`：窗口隐藏/最小化满 `2.5s`（`hiddenDelay`）与失焦满 `3s`（`blurDelay`）触发常规释放，最小化满 `10s`（`minimizeDeepDelay`）触发深度释放与工作集修剪。
  - `npK <= npTextStart` 不可见阶段跳过 `analysisPane` / `wallPane` 构建及过渡期频谱重绘抢占。
- **系统省电与隐藏休眠**（`power_saver_windows.go`）：监听 `GetSystemPowerStatus`，支持可选「省电时暂停动态壁纸」，窗口隐藏/托盘立即暂停解码。
- **D3D11/DXGI 三缓冲零拷贝动态壁纸**（`plugin_mf_d3d11_windows.go`、`plugin_backdrop.go`）：
  - 3 槽环形共享 BGRA8 纹理，内存流零读盘循环，原生输出分辨率红线（`targetDisplaySize()` 不降分辨率）。
  - `v1.20.3` 修复每 2 秒误重置时钟的周期性抽帧 bug（`(ts-baseTS)` → `(lastTS >= 0 && (ts-lastTS))`），keyed-mutex 等待放宽至 `25ms`，宿主与 `community.wallpaper-engine` 插件最大帧率上限从 `30` 放开至 **`120 FPS`**。

### 7. Windows 显示兼容、新手引导与 UI 稳定性
- **显示兼容模式（BitBlt 整帧重绘）**（`display_gpu*.go`、`display_log*.go`）：支持「设置 → 外观 → 显示兼容模式」与 `--display-compat` 参数；`v1.20.3` 保留应用内液态玻璃与首页动态壁纸。
- **伪装显卡识别与非强制提示**：读取 PCI ID 推断真实显卡型号，判断疑似伪装显卡时不强制开启兼容模式，而在引导选项中大字提示切换入口。
- **3 步原生首次启动引导弹窗**（`ui_onboarding.go`）：支持矮屏滚动、v12 插件去重计数及 QQ-only 登录态识别。
- **UI 卡死看门狗与设置/渲染修复**：`ui_watchdog.go` 监测 UI 停顿；修复双显示器全屏下液态玻璃闪烁、托盘隐藏切歌后恢复残影、搜索页退出 QQ 空指针崩溃、下载与存储页同名下拉菜单 `growK` 碰撞（打开即消失）以及三轮安全审计（`//go:uintptrescapes`、DXGI 共享纹理 LIFO 释放、快照序列化与任务栏回调竞态修复）。
- **杂项 UI 定制**：VIP/不可播曲目置灰显示范围选项（网易云+QQ / 仅 QQ / 仅网易云 / 不显示）、自定义下载文件名模板、侧栏与设置预览卡片（`ui_settings_*_preview.go`）。

### 8. 网络、分发隔离与双源签名增量更新
- **网络代理与 IPv6 开关**（`internal/netproxy/`）：
  - 支持「跟随系统 / 直连 / 自定义代理（`http`/`https`/`socks5`/`socks5h`）」，自动放行本机环回地址，切换时清理空闲连接。
  - `v1.20.3` 在代理设置旁新增 **`EnableIPv6` 开关（默认关闭）**，解决无公网 IPv6 网络直连超时。
- **安装版环境隔离与 Win32 安装器**（`internal/distprofile/`、`installer/Cloudy-Multi.iss`）：
  - 独立配置目录 `%LOCALAPPDATA%\Cloudy-Installed`，固定 Inno Setup `AppId={{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}}`。
  - 使用原生 **Win32 Toolhelp32** 退出旧进程（消除 WMI 卡死与火绒拦截），支持简体中文「覆盖安装 / 全新安装」向导，嵌入式图标 `rsrc_windows_amd64.syso`。
- **双源镜像与签名增量更新**（`mygo-local/cmd/cloudy-delta-sign/`、`mygo-local/updater.go`、`scripts/sign-update.ps1`）：
  - GitHub Releases 为主源，自动回退 **Gitee 国内镜像**（`shuoqi628/cloudy-multi-updates`）；
  - 为最近 **5 个历史版本** 生成 Ed25519 签名 + `bsdiff` 增量包（`.delta`），发布前执行 `ApplyDelta` 字节级往返校验。

### 9. `mygo-local/` 框架魔改明细（相对 `c02dadf9`：共 35 个文件差异，新增 6、修改 29、删除 0）

| 模块 | 文件 | 主要改动 |
|---|---|---|
| **D3D11 渲染、着色器与热路径** | `internal/gpu/d3d11/{d3d11.go,d3d11_test.go,refresh_test.go,device/device.go,legacy.go,diagnostics_windows.go,shader.hlsl,shaders.go}`、`internal/gpu/bands.go`、`internal/renderdiag/log.go` | `sampleLocal` 半像素钳制与非仿射越界丢弃（消除歌词/缩略字形边缘白线）、共享纹理零拷贝、三缓冲 keyed-mutex 同步、定参 `call1..call6` + 复用 `r.scratch` 降分配、BitBlt 兼容与诊断日志、外部损坏重绘 |
| **场景与字形图集** | `internal/scene/{atlas.go,atlas_test.go,scene.go}`、`internal/text/{raster.go,trim_test.go}`、`ui/bitmap.go` | 上游 D3D11/atlas/text raster 性能与边缘修剪回移 |
| **窗口、玻璃与过渡** | `internal/windows/{glass_test.go,surface.go,window.go}`、`ui/{window.go,gpu_windows.go,d3d_other.go,gpu_test.go,input.go,runtime.go,transition.go,repaint_test.go}` | 双显示器全屏玻璃闪烁修复、托盘隐藏切歌恢复残影修复、兼容模式窗口接管 |
| **无障碍树双缓冲** | `ui/{access.go,access_test.go}` | `accessTree` 改用双缓冲消除高频重建分配 |
| **音频独占输出** | `audio/{output.go,output_exclusive_windows.go,exclusive_live_test.go}` | Windows WASAPI 独占模式兼容性修复 |
| **签名增量更新与镜像** | `updater.go`、`updater_mirror_test.go`、`cmd/cloudy-delta-sign/main.go` | Gitee 镜像 URL 自动重写回退、更新竞态修复、Ed25519 + bsdiff 签名增量包生成与校验工具 |

*新增的 6 个文件：`cmd/cloudy-delta-sign/main.go`、`internal/gpu/d3d11/diagnostics_windows.go`、`internal/gpu/d3d11/refresh_test.go`、`internal/renderdiag/log.go`、`internal/text/trim_test.go`、`ui/d3d_other.go`。*

### 10. Android PE 客户端与共享 Go Mobile Core（上游完全没有）
- **Go 移动核心**（`cloudy-local/cmd/cloudy-mobile-core/` **10 文件**）：编译 `arm64-v8a` / `x86_64` 双架构 `libcloudycore.so`，提供带 Token 鉴权的本地 HTTP API（推荐/榜单/每日推荐、双源聚合搜索与歌手页、网易云/QQ/本地聚合歌单、链接导入、红心/评论/心动模式、原生密码/短信登录、QQ 登录回传、全档位探测与自动换源）。
- **Android 原生客户端**（`cloudy-android/` **50 文件**，`app/src/` **40 文件**）：基于 SaltUI + Jetpack Compose + Media3，集成 Android 13+ AGSL `RuntimeShader` 动态流光背景（含「减弱流光」）、弹簧封面缩放、全屏/横屏双列逐字歌词、三态译文/音译切换、防回弹进度条及网易云行为验证 / QQ 桌面 UA 登录 WebView。

---

## 四、上游具备但聚合版尚未合入 / 主动差异化的部分

### 4.1 晚于同步基线 `ccea66b` 已合入上游 `main` 的提交（截至 `8c9ee4a`）
- **1 个功能/UI 修复**：`6d7b2ae`（`2026-12-23`）— 打开评论抽屉时，页面的封面色不再被切断（`#736` / `#737`）。
- **5 个赞助者更新**：`ef89eb5` ~ `8c9ee4a`（Add supporters 124–127 及头像）。

### 4.2 主动不合入 / 路线差异
- **「去内置网易云」重构**（`main_source*.go`、`source_states*.go`）：聚合版保留内置双官方源以维持开箱即用体验。
- **Linux GTK 4.14 迁移与 `v1.5.3` 过渡包**（`update_gtk*.go`）：聚合版当前主线聚焦 Windows x64 + Android PE。
- **赞助者墙头像**（`internal/app/support/avatars/*`，122 文件）：不随聚合版安装包分发。
- **内嵌音频栈 `internal/audio/*`**（32 文件）：聚合版继续复用 `mygo-local/audio`，待后续评估整体升级 `mygo-local` 时再考虑是否对齐。

### 4.3 上游活跃 Open PR 观察（尚未合入 `main`，供后续参考）
- `nya-owo/cloudy#772`：Keep Windows working set steady after startup（Windows 内存工作集稳态优化）
- `nya-owo/cloudy#755 / #756 / #757`：前奏伴听插件协议 `companion` + 播放器叠音混音 + 设置 UI（面向 `1.0` 分支）
- `nya-owo/cloudy#719`：修复本地音乐和下载歌曲中 GBK 标签导致的歌名乱码
- `nya-owo/cloudy#720`：修复拖动侧边栏时分隔线与鼠标指针不同步
- `nya-owo/cloudy#739`：`qrTile blow()` nil 保护（**聚合版已在 `v1.20.1` 修复**）
- `nya-owo/mygo#20`：BitBlt 兼容模式关闭局部刷新与进程内切换（**聚合版已实现同类方案**）

---

## 五、`cloudy-local/` 按目录文件级差异明细（vs `nya-owo/cloudy@ccea66b`）

| 目录 | 新增 | 修改 | 相同 | 说明 |
|---|---:|---:|---:|---|
| `internal/app` | 93 | 414 | 176 | 47 个非测试新增文件（见下表）+ 46 个新增测试文件 |
| `internal/netease` | 101 | 0 | 0 | 聚合版保留/扩展的网易云完整协议与适配层 |
| `internal/source` | 88 | 0 | 0 | `qq`(38) / `multi`(32) / `lx`(15) / `netease`(3) |
| `internal/plugin` | 45 | 1 | 0 | 自研 API v1.3 插件宿主（共 46 文件） |
| `internal/sourceplugin` | 24 | 0 | 0 | 上游 `cloudy api: 1` 兼容层 |
| `internal/player` | 3 | 50 | 52 | 多源调度、MD5 CDN 校验轮换、缓存隔离、试听过滤 |
| `plugins/upstream-compat` | 15 | 0 | 0 | 上游兼容插件打包工程（`dist/` 被 `.gitignore` 忽略） |
| `cmd/cloudy-mobile-core` | 10 | 0 | 0 | Android 共享 Go 核心 |
| `installer/` | 10 | 0 | 0 | 简体中文 Inno Setup 安装器脚本与资源 |
| `internal/furigana` | 7 | 0 | 0 | Kagome 无指针 `mmap` 日语假名注音 |
| `plugins/official` | 6 | 0 | 0 | 默认关闭的官方内置多音源扩展 |
| `plugins/examples` | 5 | 0 | 0 | `aurora-backdrop` / `wallpaper-engine-backdrop` |
| `internal/legacymusic` | 5 | 0 | 0 | 兼容层旧曲目领域模型 |
| `internal/legacysongmatch` | 4 | 0 | 0 | 兼容层跨源匹配 |
| `internal/lyrics` | 3 | 4 | 8 | 新增 `qrc.go`、`qrc_des.go`、`qrc_test.go` |
| `plugins/addons` | 3 | 0 | 0 | `cloudy.media.ffmpeg` |
| `internal/netproxy` | 2 | 0 | 0 | 全局网络代理与 `EnableIPv6` 控制 |
| `cmd/cloudy-plugin` | 2 | 0 | 0 | 插件打包/校验命令行工具 |
| `cmd/cloudy-update-sign` | 1 | 0 | 0 | 更新清单签名工具 |
| `internal/distprofile` | 1 | 0 | 0 | 安装版独立身份与目录隔离 |
| `internal/store` / `download` / `automix` / `flacframe` / `music` 等 | 0 | 31 | 25 | 存储、下载模板、混音、FLAC 容错、跨源 `SizedImage` 等 |
| 其余目录与根文件 | 6 | 35 | 160 | `go.mod`/`go.sum`/`mygo.json`/`rsrc_windows_amd64.syso`/CI/文档等 |
| **合计** | **434** | **535** | **421** | **共 1,390 个文件（另上游独有 / 未携带 199 个）** |

### `internal/app/` 全部 47 个非测试新增文件索引

- **多源、搜索、歌单与账户**：`agg_playlists.go`、`multi_media.go`、`playback_quality.go`、`playlist_link_import.go`、`qq_multi.go`、`search_aggregate.go`、`sidebar_account.go`、`startup_cache.go`、`ui_sources.go`、`ui_v12_mygo_account.go`
- **插件系统与动态壁纸**：`plugin_backdrop.go`、`plugin_backdrop_other.go`、`plugin_backdrop_windows.go`、`plugin_icons.go`、`plugin_mf_d3d11_windows.go`、`plugin_mf_other.go`、`plugin_mf_windows.go`、`ui_plugins_studio.go`、`v12_host_bridge.go`、`v12_plugins.go`、`we_engine_other.go`、`we_engine_windows.go`
- **歌词与假名**：`lyric_furigana.go`、`lyric_style.go`、`lyrics_cache.go`、`taskbar_lyrics_other.go`、`taskbar_lyrics_windows.go`、`taskbar_uia_windows.go`、`ui_taskbar_lyrics.go`
- **显示兼容、内存、省电与稳定性**：`display_gpu.go`、`display_gpu_other.go`、`display_gpu_windows.go`、`display_log.go`、`display_log_other.go`、`display_log_windows.go`、`mem_trim_other.go`、`mem_trim_windows.go`、`power_saver_other.go`、`power_saver_windows.go`、`ui_onboarding.go`、`ui_watchdog.go`
- **设置预览与分发**：`distribution_profile.go`、`ui_settings_look_preview.go`、`ui_settings_lyrics_preview.go`、`ui_settings_sound_preview.go`、`ui_settings_storage_preview.go`、`support/author.jpg`
