<div align="center">

<img src="cloudy-local/resources/icon.png" width="120" alt="Cloudy Multi 图标">

# Cloudy Multi

**原生、轻量的网易云 + QQ 音乐双源聚合客户端（Windows PC & Android PE）**

![版本](https://img.shields.io/badge/版本-v1.06%20%2F%20261216-e0606a)
![平台](https://img.shields.io/badge/平台-Windows%20·%20Android-555)
![上游基线](https://img.shields.io/badge/上游基线-Cloudy%20v1.5.2-6c757d)
![许可证](https://img.shields.io/badge/license-AGPL--3.0-555)

[下载与安装](#下载与安装) · [新手快速上手](#新手快速上手) · [核心特性](#核心特性) · [与官方版差异](#与官方版差异) · [MCP 与 AI 助手](#mcp-与-ai-助手) · [仓库结构与构建](#仓库结构与构建) · [更新日志](CHANGELOG-Multi.md)

<img src="cloudy-local/docs/media/demo-nowplaying.webp" width="840" alt="Cloudy 播放页展示（源自上游 Cloudy）">

<sub>演示图源自上游 Cloudy 播放页：全原生自绘无 WebView；本仓库在此基础上同步上游 v1.5.2，并扩展 QQ 音乐官方源、纯 Go 洛雪（LX）音源沙箱、聚合歌单与 Android PE 端。</sub>

</div>

---

**Cloudy Multi** 基于 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（派生自 [`egoist/mygo-cloudmusic`](https://github.com/egoist/mygo-cloudmusic) / [`egoist/mygo-music`](https://github.com/egoist/mygo-music)）与 [MyGo](https://github.com/egoist/mygo) 原生 GUI 框架打造，界面全部由客户端自绘，不使用 WebView。PC 与 Android PE 共用同一套 Go 音频与多源聚合核心。

> 本项目与网易云音乐、QQ 音乐官方无关，音乐版权归各权利人所有，仅作个人学习与播放聚合体验使用。

---

## 下载与安装

前往本仓库 **[Releases 页面](https://github.com/yanshuoqi/cloudy-multi/releases)** 获取最新预编译产物：

| 产物文件名 | 适用平台 | 说明 |
|---|---|---|
| `Cloudy-Multi-Setup-1.06-261216.exe` | Windows x64 | PC 安装程序（简体中文向导）。支持保留配置、登录态与聚合歌单的**覆盖安装**，配置目录与官方版完全隔离（`%LOCALAPPDATA%\Cloudy-Installed`） |
| `Cloudy-Multi-Android-v1.06.apk` | Android 8.0+ | PE 客户端（含 `arm64-v8a` / `x86_64`，debug 测试签名包，首次覆盖或全新安装按系统提示允许即可） |
| `Cloudy-Multi-PC使用说明书.pdf` | 新手指南 | 图文版 PC 快速上手说明书，含推荐开关配置与音源导入教程 |

---

## 新手快速上手

完整图文版教程请直接阅读 **[PC 版新手使用说明书](docs/PC-USER-GUIDE.md)**（或在 Releases 下载对应的 PDF）。

1. **安装与登录**：运行 `Cloudy-Multi-Setup-1.06-261216.exe` 完成安装；在「设置」→「账号」按需完成 **网易云扫码登录** 与 **QQ 音乐浏览器登录**（无会员也可使用高音质兜底）。
2. **调整推荐开关**：进入「设置」→「播放」，建议将下方 5 个开关调整为一致状态（**滑块在右为开启，在左为关闭**）：
   - `无版权自动换源`：**开启** ｜ `VIP / 不可播曲目置灰`：**关闭**
   - `启用洛雪自定义音源（实验）`：**开启** ｜ `手动连通性检测`：**开启** ｜ `跨源音质探寻与自动择优`：**开启**

   <img src="docs/images/pc-source-switches.png" width="680" alt="PC 版推荐开关状态">

3. **导入音源**：在同一页面点击 **「导入音源 (.js / .json)…」** 本地多选 `.js` 脚本或导入 `.json` 配置，也支持 **「在线导入音源」**（内置 GitHub 加速站点及自定义反代前缀）或手动添加 HTTP 解析接口。
4. **网络代理（可选）**：如所处网络需要代理或需强制直连，可在「设置」→「快捷键与窗口」顶部 **「网络代理」** 中切换 **跟随系统 / 直连 / 自定义代理**（支持 HTTP / HTTPS / SOCKS5，本机环回地址自动直连）。

---

## 核心特性

<table>
<tr>
<td width="50%" valign="top">

**多源聚合与音质控制**

- **三路音源合一**：网易云音乐官方源 + QQ 音乐官方源 + 内置纯 Go `goja` 洛雪（LX）脚本沙箱
- **跨源聚合搜索与歌手页**：1+1 评论数排序聚合、来源切换、QQ 歌曲直跳防山寨双源聚合歌手页
- **全档位音质探测与换源**：解除未开会员选择高音质硬锁，并发探寻跨源音质与智能 QoE 择优，无版权/仅试听/卡顿自动换源
- **损坏 CDN 自动自愈**：下载网易云音频流时校验整段 MD5，发现坏块副本自动切换 `m804/m702/...` 节点重下，不保留坏缓存

</td>
<td width="50%" valign="top">

**歌单、歌词与可靠性**

- **分区与聚合歌单**：侧栏及媒体库分区管理网易云与 QQ 个人歌单；本地聚合歌单支持同时收藏双源曲目、自定义封面及**从网易云/QQ 链接解析预览微调导入**
- **跨源歌词补全**：外语歌曲缺失译文时自动从另一源补全双语翻译/音译，同步合并同时间戳双语 LRC 行（`#544`）
- **全局网络代理与环回直连**：支持系统代理 / 禁用代理 / 自定义 HTTP & SOCKS5 代理，切换即刷新空闲连接
- **启动静默预载与故障容错**：暂停态会话恢复预载失败不弹底栏报错，点击播放时自动重试拉流；MP3 损伤帧自动重同步

</td>
</tr>
<tr>
<td width="50%" valign="top">

**PC 桌面体验（已同步上游 `v1.5.2`）**

- **纯原生渲染与液态玻璃**：零 WebView，支持液态玻璃/毛玻璃与 AMD RDNA3 兼容着色器自动回退（`#590`）
- **封面取色背景与律动歌词**：10 种动态播放页背景、首页可翻页台历、抽屉底色跟随封面（`#465`）、桌面歌词（横/竖排）、迷你窗口与暹罗猫图标回归（`#567`）
- **分析页与智能过渡**：立体声频谱、Albrecht–Shanahan 调性/BPM 探测、智能变速过渡与音频 MP3 精确帧 seek（`#588`）
- **实用工具**：Windows 听歌识曲、云盘上传管理、9 种预设 + 10 段均衡器 + 智能/情绪调音、全局快捷键、小窗释放内存（`#464`）

</td>
<td width="50%" valign="top">

**Android PE 客户端（`cloudy-android`）**

- **共享 Go 核心**：交叉编译双架构 `libcloudycore.so`，内置完整 Android 系统根证书池保障 LX HTTPS 请求正常可用
- **原生 UI（Compose + SaltUI + Media3）**：首页每日推荐与榜单、媒体库三类歌单、聚合搜索与歌手主页、网易云/QQ 评论抽屉、心动模式续播与侧边栏全项自定义
- **完整登录体系**：网易云手机号验证码（含 `-462`/`8821` 行为验证弹窗）、账号密码、Cookie 登录，以及 QQ 桌面 UA 登录抓 Cookie
- **流光播放页**：Android 13+ AGSL `RuntimeShader` 动态流光（可开「减弱流光」）、封面弹簧缩放、YRC 逐字辉光与原文/意译/音译三态及快捷对齐

</td>
</tr>
</table>

---

## 与官方版差异

本仓库完整保留了官方 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy) `v1.5.2`（`6533ed44`）与 `mygo`（`c02dadf9`）的全部特性，同时在多音源架构、播放器稳定性、网络代理、分发隔离与 Android 移动端方面进行了大量扩展（`cloudy-local/` 新增 **136** 个文件、修改 **60** 个文件，`mygo-local/` 包含 D3D11 歌词白线修复）。

详细对比与文件级清单请见 **[与官方源差异对比文档](docs/DIFF-VS-UPSTREAM.md)**。

---

## MCP 与 AI 助手

PC 客户端支持通过 [Model Context Protocol (MCP)](https://modelcontextprotocol.io) 让 Claude Code、Codex、Cursor 等 AI 助手在不抢占鼠标键盘的情况下控制播放器、读页面控件、截图或运行界面验收。客户端启动时在本机临时目录的受保护本地套接字上监听，由 `cloudy-dev-mcp.exe` 桥接通信：

| 工具 | 作用 |
| --- | --- |
| `app_state` | 读取当前页面、登录账号、正在播放曲目、喜欢状态（`can_like`/`liked`）、播放模式与队列 |
| `app_action` | 执行跳转页面、搜索、播放/暂停/切歌/跳转进度、设置喜欢（`set_liked`）、切播放模式（`set_play_mode`）、迷你窗与桌面歌词等动作 |
| `ui_inspect`、`ui_input` | 读取窗口控件树，或静默模拟点击、输入、滚动、右键与触屏手势 |
| `ui_capture` | 将主窗口或当前画面导出为截图用于排查或回归 |
| `app_session` | 连接运行中的 Cloudy、启动安装版，或拉起未登录隔离测试实例 |
| `workspace_info`、`run_checks`、`capture_scene` | 源码检查、跑歌词/播放页回归测试并生成固定场景截图 |

安装、注册及 live 验收脚本用法详见 [`cloudy-local/mcp/README.md`](cloudy-local/mcp/README.md)。

---

## 仓库结构与构建

### 目录结构

| 目录 | 说明 |
|---|---|
| `cloudy-local/` | PC 端（Windows）+ 共享 Go 核心（`internal/`、`cmd/cloudy-mobile-core`），Inno Setup 打包脚本在 `installer/` |
| `cloudy-android/` | Android PE 客户端（Kotlin / Jetpack Compose / SaltUI / Media3），通过 `libcloudycore.so` 复用 Go 核心 |
| `mygo-local/` | 本地 MyGo UI 框架副本（MIT，`c02dadf9` + D3D11 歌词白线修复），`cloudy-local/go.mod` 以 `replace => ../mygo-local` 引用 |
| `changelogs/` | 按版本拆分的更新日志与需求规格记录（[索引见 CHANGELOG-Multi.md](CHANGELOG-Multi.md)） |
| `docs/` | 新手说明书（[PC-USER-GUIDE.md](docs/PC-USER-GUIDE.md)）、官方差异对比（[DIFF-VS-UPSTREAM.md](docs/DIFF-VS-UPSTREAM.md)）及历史交接文档 |
| `scripts/` | 统一构建与测试脚本（PC 安装版可执行文件 / Android 核心库 / Go 核心单测） |

### 快速构建与测试

完整依赖版本与打包工具链配置见 **[BUILDING.md](BUILDING.md)**：

```powershell
git clone https://github.com/yanshuoqi/cloudy-multi.git
cd cloudy-multi

.\scripts\test.ps1                 # 核心包、多源与移动端核心 Go 测试
.\scripts\build-pc.ps1             # 编译安装版 Cloudy-Multi.exe（含 distprofile 与实验开关 ldflags）
.\scripts\build-android-core.ps1   # 交叉编译 arm64-v8a / x86_64 的 libcloudycore.so
```

### 协作约定

- **不要提交二进制产物**：`*.exe`、`*.apk`、`*.so`、安装包与临时构建输出一律由脚本/CI 生成（已写入 `.gitignore`）。
- **不要提交任何凭据**：网易云会话、QQ `qm_keyst` 等 Cookie、`.env`、签名密钥（运行时数据分别位于 `%LOCALAPPDATA%\Cloudy-Installed` 与系统 `filesDir`）。
- **分支与日志**：日常开发在个人/功能分支推进，通过 Pull Request 合并至 `main`；用户可见改动请同步更新 `changelogs/`，**若版本包含上游同步更新须一并列出上游更新明细**。
- **双端联动验证**：修改 `internal/` 或 `cmd/cloudy-mobile-core/` 后，请运行 `.\scripts\test.ps1` 并重新执行 `.\scripts\build-android-core.ps1` 与 Gradle 测试。

---

## 许可证

- 本项目派生自上游 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)，沿用 **AGPL-3.0**（见 [`cloudy-local/LICENSE`](cloudy-local/LICENSE)）。向他人分发安装包 / APK 时须同时提供对应源码。
- `mygo-local/` 沿用 **MIT** 许可（见 [`mygo-local/LICENSE`](mygo-local/LICENSE)）。
