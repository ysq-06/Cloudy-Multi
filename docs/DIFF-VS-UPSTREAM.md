# Cloudy Multi vs 官方源（`nya-owo/cloudy` `v1.5.2` / `6533ed44`）差异对比

> 对比基线：
> - **官方源（PC）**：[`nya-owo/cloudy`](https://github.com/nya-owo/cloudy) `main`（`6533ed44`，含 `v1.5.2`）
> - **官方源（UI 框架）**：[`nya-owo/mygo`](https://github.com/nya-owo/mygo) `c02dadf9d52b`
> - **本分支**：`yan`（**Cloudy Multi v1.06 / 261216**）

---

## 一、总体规模统计

| 目录 | 相对官方的差异 |
|---|---|
| `cloudy-local/`（vs `nya-owo/cloudy@6533ed44`） | **新增 136 个文件**，**修改 60 个文件**，**删除 0 个文件** |
| `mygo-local/`（vs `nya-owo/mygo@c02dadf9`） | **仅 2 个文件不同**（`internal/gpu/d3d11/shader.hlsl` 与生成的 `shaders.go`） |
| 仓库根新增独立子项目与工程目录 | `cloudy-android/`（Android PE 端）、`changelogs/`、`docs/`、`scripts/`、`README.md`、`BUILDING.md` |

> **说明**：`cloudy-local/` 在此基础上**完整保留了官方 `v1.5.2` 的全部核心能力**（包括 `mygo` AMD 液态玻璃回退、双语同时间戳 LRC 合并 `#544`、Albrecht–Shanahan 调性与智能过渡、MP3 精确帧 seek `#588`、封面抽屉跟随、小窗内存释放、暹罗猫图标与新 MCP 动作）。

---

## 二、功能与架构核心差异

### 1. 多音源与跨源聚合架构（核心新增）
- **双官方源 + 第三方源统一桥接**（`internal/music`、`internal/source/{netease,qq,multi}`）：
  - 官方版仅支持网易云单源；本仓库接入 **QQ 音乐官方源**（搜索、取流、SQ 无损实验档、只读评论、专辑/歌单、歌手页、联想词、桌面 Browser 登录、Cookie 持久化）与 **`multi` 聚合桥接器**。
  - 提供 **1+1 评论数排序聚合搜索**、跨源同歌识别与防山寨配对（`songmatch.go`、`dedup.go`、`search_pairing.go`、`artist.go`），以及搜索页「聚合 / 网易云 / QQ」来源切换与分页修正。
- **内置纯 Go `goja` 洛雪（LX）自定义音源沙箱**（`internal/source/lx/`）：
  - 支持导入本地 `.js` 洛雪脚本（单选/多选）、导出/导入含排序的 `.json` 批量配置、在线导入（带 GitHub 加速站点及自定义反代切换）、手动 HTTP 模板音源、QQ/网易云分平台筛选与拖拽排序。
  - 持久化 `goja` JS Worker Pool（消除重复编译开销）、定时（10 分钟）或手动连通性检测与不可用源自动跳过。
- **全档位音质分级探测与自动择优 / 无版权换源**（`quality_probe.go`、`fallback.go`、`player/multi.go`）：
  - 解除未登录或无会员时的前端高音质选择硬锁，改由可用音源兜底播放；
  - 跨源音质探测与右键菜单聚合展示，智能 QoE 择优、MP3 损伤帧重同步（`resyncs`）、加密流过滤及播放卡顿/试听/无版权自动换源。

### 2. 网络、CDN 与播放器可靠性增强
- **全局网络代理管理与 PC 设置界面**（`internal/netproxy/`、`internal/app/ui_settings.go`）：
  - 官方版无应用内代理设置。本仓库新增 `netproxy` 包，支持「跟随系统 / 不使用代理（直连）/ 自定义代理（`http`/`https`/`socks5`/`socks5h`）」，自动放行本机环回地址（`127.0.0.1` / `localhost` / `::1`），接入 `http.DefaultTransport` 与 AI/LX 独立 HTTP 传输层并在切换时立即清理旧空闲连接。
- **网易云损坏 CDN 副本 MD5 校验与自动换节点重试**（`internal/netease/netease.go`、`internal/player/{stream.go,cache.go}`）：
  - 官方版不读取 `songURL` 返回的 `md5` 字段，下载部分 CDN（如 `m701`/`m801`）坏块文件后会保留进缓存并在固定位置报 FLAC 解码错误（`frame.Subframe.parseHeader: non-zero padding`）。
  - 本仓库解析并规范化 `Stream.MD5`，下载写入缓存前校验完整 MD5；若校验失败或遇非预期 HTTP 状态码，自动按 `m804 → m702 → m802 → m803 → m801 → m701` 轮换未尝试节点重下，全节点失败则返回 `errStreamCorrupt` 且不保留坏缓存；缓存命中时若元数据带 `md5` 也会二次核验。
- **启动暂停恢复静默预载**（`internal/player/player.go`）：
  - 会话恢复处于暂停态时若启动预载触发网络超时，不把原始 `Get "https://..."` 报错红字挂到底栏，保留当前曲目与恢复进度，点播放时自动重新拉取。
- **其它播放器/缓存隔离**：`Cache.lookupLevel` 按 `source` 与 `level` 隔离 QQ/网易云缓存（防止低音质误充高音质），并接入本地跨源/QQ SQ 播放分支。

### 3. PC 端功能、界面与分发隔离
- **安装版环境隔离与覆盖升级**（`internal/distprofile/`、`internal/app/distribution_profile.go`、`installer/Cloudy-Multi.iss`）：
  - 使用独立配置根目录 `%LOCALAPPDATA%\Cloudy-Installed` 与固定 Inno Setup `AppId`（`{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}`），与官方 `Cloudy` 共存互不干扰，支持保留配置/登录态/聚合歌单的简体中文覆盖或全新安装向导；嵌入式图标 `rsrc_windows_amd64.syso`；并禁用从官方上游仓库自动拉包覆盖多源安装版。
- **本地聚合歌单、QQ 歌单与链接导入**（`internal/source/multi/local_playlist.go`、`qq_playlists.go`、`playlist_link.go`）：
  - 侧栏与总览支持分区展示网易云与 QQ 个人歌单（含 QQ 歌单新建/重命名/删除/加删曲目）；
  - 本地聚合歌单支持右键新建/重命名/自定义封面/指定歌曲封面，以及从网易云/QQ 歌单链接解析后预览微调并批量导入。
- **双源聚合歌手页与外语歌词跨源翻译**：
  - 支持 QQ `singer[].mid` 生成稳定合成歌手 ID 实现点击跳转、防山寨跨源歌手配对、热门/最新双源交替聚合；外语曲目缺失翻译时自动跨源补全双语翻译/音译。
- **个性化与界面微调**：新增「VIP / 不可播曲目置灰」开关；单曲右键菜单与播放页支持直接换源/切音质。

### 4. Android PE 客户端与共享 Mobile Core（官方仓库完全没有）
- **Go 移动核心层**（`cloudy-local/cmd/cloudy-mobile-core/`）：
  - 编译为双架构（`arm64-v8a` / `x86_64`）`libcloudycore.so`，向上暴露本地 HTTP API（含 Token 鉴权、同步会话恢复与 `waitRestore` 防竞态）：
  - 覆盖推荐/榜单/每日推荐、双源聚合搜索与歌手页、网易云个人歌单/详情、QQ 个人歌单、本地聚合歌单与链接导入、红心、评论、心动模式、网易云原生密码/短信验证码登录、QQ 登录回传、全档位音质探测与卡顿/失败自动换源。
- **原生 Jetpack Compose 客户端**（`cloudy-android/`）：
  - 基于开源 `SaltUI` + Media3 实现首页、媒体库、搜索、歌单详情、歌手主页、评论面板、侧边栏自由定制、网易云行为验证 WebView、QQ 桌面 UA 登录 WebView；
  - 播放页集成 **Android 13+ AGSL `RuntimeShader` 动态流光背景**（含「减弱流光」降载与低版本平滑降级）、封面弹簧缩放与动态阴影、全屏/横屏双列沉浸歌词、YRC 逐字辉光与「原文/意译/音译」三态切换、快捷对齐切换与防回弹拖拽进度条。

### 5. `mygo-local` UI 引擎补丁（相对 `nya-owo/mygo@c02dadf9`）
- 仅修改 `internal/gpu/d3d11/shader.hlsl`（`sampleLocal` 钳制采样坐标到半像素内，并在非仿射时丢弃越界采样，消除 Windows D3D11 下歌词与缩略字形的边缘白线）及对应的 `go generate` 产物 `shaders.go`；`cloudy-local/go.mod` 通过 `replace github.com/egoist/mygo => ../mygo-local` 锁定引用。

---

## 三、`cloudy-local/` 修改与新增文件索引

- **核心新增包（除测试文件外）**：
  - `cmd/cloudy-mobile-core/`（移动端本地 HTTP 核心）
  - `internal/netproxy/`（全局网络代理与回环直连）
  - `internal/distprofile/`（安装版身份与目录隔离）
  - `internal/music/` & `internal/music/lrc/`（跨源统一领域模型与 LRC 解析对齐）
  - `internal/source/netease/`、`internal/source/qq/`、`internal/source/lx/`、`internal/source/multi/`
  - `installer/`（简体中文 Inno Setup 脚本与安装包构建工具）
- **上游已有包中被修改的 60 个文件**：
  - 配置构建：`go.mod`、`go.sum`、`internal/ai/client.go`、`internal/download/download.go`
  - 网易云接口层：`internal/netease/{auth,catalog,diaglog,eapi,netease,search_suggest,weapi}.go`
  - 播放器层：`internal/player/{cache,gapless,mf_windows,other_windows,player,stream,stream_test}.go`
  - 应用与界面层：`internal/app/` 下 `app.go`、`assoc_windows.go`、`atomic.go`、`automation_server.go`、`mini_more.go`、`more_words.go`、`page_image.go`、`playable_recheck.go`、`player_extras.go`、`session.go`、`settings.go`、`side_custom.go`、`updates.go`、`vip_tags.go`、`ui_{account,artist,comment_drawer,comment_post,comments,cover,dislike,expand,like,main,mine,nowplaying,pages,pane,playlist_batch,playlistedit,queue,red_count,search,settings,social,songmenu,suggest,user,wall}.go` 及 2 个现有测试调整（`catalog_test.go`、`quality_lock_test.go`、`page_image_test.go`）。
