<div align="center">

<img src="cloudy-local/resources/icon.png" width="120" alt="Cloudy Multi 图标">

# Cloudy Multi

**原生、轻量的多音源聚合与插件化音乐客户端（Windows PC 主线 · Android PE 实验端）**

![版本](https://img.shields.io/badge/版本-v1.13%20%2F%20261219-e0606a)
![平台](https://img.shields.io/badge/平台-Windows%20·%20Android（实验）-555)
![上游基线](https://img.shields.io/badge/上游基线-Cloudy%20v1.5.5（插件化）-6c757d)
![许可证](https://img.shields.io/badge/license-AGPL--3.0-555)

[下载与安装](#下载与安装) · [新手快速上手](#新手快速上手) · [核心特性](#核心特性) · [上游兼容插件生态](#上游兼容插件生态) · [开发者与插件文档](#开发者与插件文档) · [MCP 与 AI 助手](#mcp-与-ai-助手) · [仓库结构与构建](#仓库结构与构建) · [反馈与许可](#反馈与许可)

<img src="cloudy-local/docs/media/demo-nowplaying.webp" width="840" alt="Cloudy 播放页展示（源自上游 Cloudy）">

<sub>演示图源自上游 Cloudy 播放页：全原生自绘无 WebView；本仓库基于上游 v1.5.5 插件化架构持续演进，提供多音源聚合、跨源音质探测与自动择优、聚合歌单、防误标原唱排序以及上游兼容的社区插件生态。</sub>

</div>

---

**Cloudy Multi** 基于 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（派生自 [`egoist/mygo-cloudmusic`](https://github.com/egoist/mygo-cloudmusic) / [`egoist/mygo-music`](https://github.com/egoist/mygo-music)）与 [MyGo](https://github.com/egoist/mygo) 原生 GUI 框架打造，界面全部由客户端自绘，不使用 WebView。PC 端为当前活跃主线（`v1.13`），Android PE（`cloudy-android/`）作为共享同一套 Go 音频与多源核心的阶段性/实验端保留。

> 本项目与网易云音乐、QQ 音乐、酷狗音乐、波点音乐、哔哩哔哩及飞牛（fnOS）官方无关，音乐版权归各权利人所有，仅作个人学习与播放聚合体验使用。

---

## 下载与安装

前往本仓库 **[Releases 页面](https://github.com/yanshuoqi/cloudy-multi/releases)** 获取最新预编译产物：

| 产物 | 适用平台 | 说明 |
|---|---|---|
| `Cloudy-Multi-Setup-1.13-261219.exe` | Windows x64（主线） | 简体中文安装向导，支持保留配置、登录态与聚合歌单的**覆盖安装**；数据目录位于 `%LOCALAPPDATA%\Cloudy-Installed`，与官方版完全隔离 |
| `Cloudy-Multi-Android-*.apk` | Android 8.0+（实验端） | 阶段性/实验移动端，复用共享 Go 核心（`arm64-v8a` / `x86_64`），详见下方说明 |
| [PC 使用说明书](docs/PC-USER-GUIDE.md) | 新手指南 | 图文版快速上手教程（仓库 `docs/` 下亦附 PDF 版说明书） |

---

## 新手快速上手

1. **安装与登录**：运行 `Cloudy-Multi-Setup-1.13-261219.exe` 完成安装。
   - **网易云音乐**：已按上游 `v1.5.5` 架构解耦为官方插件，可在「设置 → 插件」一键安装（访问 GitHub 失败时自动回退至 Gitee 镜像）。
   - **QQ / 酷狗 / 波点 / B站 / 飞牛 NAS**：按需安装对应插件或使用内置多源配置登录；在「设置 → 首页与侧栏」可配置自动切换当前已登录主账号（含 QQ 态「我喜欢」与个人歌单）。
2. **音源管理与拖拽排序**：进入「设置 → 音源管理」（位于「插件」下方），可直接**拖拽调整音源优先级**，并按需调整推荐开关（**滑块在右为开启，在左为关闭**）：
   - `无版权自动换源`：**开启** ｜ `VIP / 不可播曲目置灰`：**关闭**
   - `启用洛雪自定义音源（实验）`：**开启** ｜ `手动连通性检测`：**开启** ｜ `跨源音质探寻与自动择优`：**开启**

   <img src="docs/images/pc-source-switches.png" width="680" alt="PC 版推荐开关状态">

3. **音质等级与单曲切源**：打开底栏或右键菜单中的 **「音质」**，悬停各音质档位即可在左侧查看可用音源列表。
   - **单曲临时切源**：点击左侧某个具体音源仅覆盖当前曲目路由，**不会污染全局默认音质**。
   - **档位行自动切换**：点击当前主源未提供的音质档位时，自动切到优先级最高的可用源播放。
   - **降级/试听自动择优**：开启 `无版权自动换源` + `跨源音质探寻与自动择优` 后，原源发生降级或返回疑似试听片段时自动跨源尝试更高音质/完整流。
4. **网络代理（可选）**：在「设置 → 快捷键与窗口」顶部 **「网络代理」** 中可切换 **跟随系统 / 直连 / 自定义代理**（HTTP / HTTPS / SOCKS5，本机环回地址自动直连）。

---

## 核心特性

<table>
<tr>
<td width="50%" valign="top">

**多源聚合与智能取流**

- **解耦与多源合一**：网易云官方插件 + QQ / 酷狗 / 波点 / B站 / 飞牛 NAS + 纯 Go 洛雪（LX）音源沙箱
- **聚合搜索与原唱防误标**：跨源去重聚合、1+1 评论数排序、歌手/专辑/歌单多分类搜索；加固原唱识别逻辑，拦截单票误标、翻唱/衍生版本及短时长片段劫持榜首
- **智能跨源音质与回退**：打开音质菜单时按需探测（5 分钟缓存）并保留原生档位 ID 与实测标记；依据插件声明动态映射档位；`lx.*` 源在自动回退与探测中统一复用跨平台 ID 解析
- **损坏 CDN 自动自愈**：下载网易云音频流时校验整段 MD5，发现坏块副本自动切换节点重下

</td>
<td width="50%" valign="top">

**歌单、歌词与桌面体验**

- **本地聚合歌单与双源侧栏**：支持双源曲目混合收藏、批量导入、网易云/QQ 链接解析预览导入与首曲自动封面；侧栏分区管理个人歌单并支持自动切换已登录主账号
- **逐字歌词与翻译补全**：AMLL 多镜像对冲请求 + 酷狗 + LRCLIB + 跨源双语补全，支持日语分词词典下载进度显示、占用查看与一键删除
- **桌面歌词正立竖排**：横排/竖排自由切换，竖排模式下英文等非中文字符**逐字正立排版**，不再顺时针横躺 90°
- **原生视觉与音频工具**：零 WebView、10 种动态播放页背景、液态玻璃、首页翻页台历、分析页、10 段 EQ 与智能过渡、全局快捷键与听歌识曲

</td>
</tr>
<tr>
<td width="50%" valign="top">

**插件平台与安全边界**

- **双契约兼容**：同时支持聚合版 API `v1.3`（`manifest.json`，宿主版本 `1.13.0`，含 `ui:backdrop` 动态背景与 `fs:media.read` 工坊本地索引）与上游 `cloudy api: 1` / `mygo-music`（`plugin.json`，支持 2 位短 ID 如 `qq`、`lx`）
- **动态背景扩展与示例**：支持 GPU Shader、图片/GIF、`ffmpeg` 视频壁纸（缺失时自动回退预览图）与 `PKGV\d{4}` 识别，仓库内置示例 [`aurora-backdrop`](cloudy-local/plugins/examples/aurora-backdrop) 与 [`wallpaper-engine-backdrop`](cloudy-local/plugins/examples/wallpaper-engine-backdrop)
- **原子安装与验签溯源**：临时目录解压校验（路径穿越、重复路径、符号链接、单文件/总量上限与元数据一致性）后原子替换；UI 安装注册表条目（含 GitHub `repo` 与直接 `downloadUrl`）默认注入可信公钥进行 Ed25519 验签，与插件目录分离持久化来源状态（内置 / 远程 / 已验签 / 本地）
- **最小权限与隔离**：网络域名白名单与默认禁私网，新增显式 `network:lan` 权限与鉴权封面拉取支持私有 NAS 音源；凭据隔离存储、停用与数据清理完整回收

</td>
<td width="50%" valign="top">

**Android PE 客户端（阶段性 / 实验端）**

- **定位说明**：Windows PC（`v1.13`）为当前主要迭代与发布线；`cloudy-android/` 作为共享同一套 Go 音频与多源核心的**阶段性/实验端**保留
- **共享核心**：交叉编译 `arm64-v8a` / `x86_64` 的 `libcloudycore.so`，内置完整系统根证书池
- **原生界面（Compose + SaltUI + Media3）**：多源搜索、流光播放页、评论抽屉、心动模式与侧栏自定义

</td>
</tr>
</table>

---

## 上游兼容插件生态

以下 6 个音源插件均按上游 `cloudy api: 1` 规范适配，**既可用于 Cloudy Multi，也可直接安装到上游官方 Cloudy `1.5.5+`**（含独立登录态查询控件、退出清除与按需配置项）：

| 插件 | ID | 形态与仓库 | 能力与登录说明 |
|---|---|---|---|
| **QQ 音乐** | `qq` | 独立仓库 [`yanshuoqi/cloudy-plugin-qq`](https://github.com/yanshuoqi/cloudy-plugin-qq)（已提交收录 PR [#1](https://github.com/nya-owo/cloudy-plugins/pull/1)） | 搜索 / 播放 / 歌词 / 歌单 / 搜索建议；支持微信扫码、网页登录、Cookie 与登录态查询 |
| **飞牛音乐（fnOS）** | `fnos` | 独立仓库 [`yanshuoqi/cloudy-plugin-fnos`](https://github.com/yanshuoqi/cloudy-plugin-fnos)（已提交收录 PR [#2](https://github.com/nya-owo/cloudy-plugins/pull/2)） | 对接私有飞牛 NAS `/music/api/v1`（动态 `authx` 签名、流播放、歌词、歌单与收藏）；支持账密、网页与 Token 登录 |
| **酷狗音乐** | `kugou` | 独立仓库 [`yanshuoqi/cloudy-plugin-kugou`](https://github.com/yanshuoqi/cloudy-plugin-kugou)（已提交收录 PR [#3](https://github.com/nya-owo/cloudy-plugins/pull/3)） | 搜索 / 多音质播放 / LRC 歌词；支持二维码/网页登录、Token/UserID/DFID 配置与「单击右侧开关获取登录状态」查询控件 |
| **波点音乐** | `bodian` | 独立仓库 [`yanshuoqi/cloudy-plugin-bodian`](https://github.com/yanshuoqi/cloudy-plugin-bodian)（已提交收录 PR [#4](https://github.com/nya-owo/cloudy-plugins/pull/4)） | 搜索 / 多音质播放 / LRC 歌词；网页扫码登录（请使用酷我账号登录或手机号快捷登录）、Cookie 与登录态查询控件 |
| **哔哩哔哩** | `bilibili` | 仓库内打包 [`cloudy-local/plugins/upstream-compat/cloudy-plugin-bilibili`](cloudy-local/plugins/upstream-compat/cloudy-plugin-bilibili) | 音频检索、播放与相关登录配置适配 |
| **洛雪自定义音源** | `lx` | 仓库内打包 [`cloudy-local/plugins/upstream-compat/cloudy-plugin-lx`](cloudy-local/plugins/upstream-compat/cloudy-plugin-lx) | 洛雪自定义音源接口适配 |

本地可一键打包全部 6 个上游兼容插件 zip（输出至 `cloudy-local/plugins/upstream-compat/dist/`）：

```powershell
powershell -ExecutionPolicy Bypass -File .\cloudy-local\plugins\upstream-compat\pack-all.ps1
```

---

## 开发者与插件文档

| 文档 | 内容 |
|---|---|
| [docs/plugins.zh-CN.md](docs/plugins.zh-CN.md) | 聚合版插件接口说明文档（覆盖 `manifest.json` API `v1.3` 与上游 `plugin.json` `cloudy api: 1` 契约、动态背景、权限、溯源与安全边界） |
| [docs/PLUGIN-ECOSYSTEM-ROADMAP.md](docs/PLUGIN-ECOSYSTEM-ROADMAP.md) | 插件生态评估与分阶段建设路线图 |
| [docs/UPSTREAM-PLUGIN-HOST-API-PROPOSAL.md](docs/UPSTREAM-PLUGIN-HOST-API-PROPOSAL.md) | 面向更完整第三方登录/音源插件的宿主 API 扩展建议 |
| [docs/DIFF-VS-UPSTREAM.md](docs/DIFF-VS-UPSTREAM.md) | 与上游官方 Cloudy 的差异对比清单 |
| [docs/PC-USER-GUIDE.md](docs/PC-USER-GUIDE.md) | PC 版新手使用说明书 |
| [BUILDING.md](BUILDING.md) | 依赖工具链、交叉编译与打包说明 |
| [CHANGELOG-Multi.md](CHANGELOG-Multi.md) | 版本更新日志索引（详细记录见 `changelogs/`） |

---

## MCP 与 AI 助手

PC 客户端支持通过 [Model Context Protocol (MCP)](https://modelcontextprotocol.io) 让 Claude Code、Codex、Cursor 等 AI 助手读取状态、执行播放动作、检查控件树或导出截图：

| 工具 | 作用 |
|---|---|
| `app_state` | 读取当前页面、登录账号、正在播放曲目、喜欢状态、播放模式与队列 |
| `app_action` | 跳转页面、搜索、播放/暂停/切歌/跳转进度、喜欢、播放模式、迷你窗与桌面歌词等 |
| `ui_inspect`、`ui_input` | 读取窗口控件树，或静默模拟点击、输入、滚动与右键操作 |
| `ui_capture` | 导出主窗口或当前画面截图用于排查与回归 |
| `app_session` | 连接运行中的客户端、启动安装版，或拉起隔离测试实例 |
| `workspace_info`、`run_checks`、`capture_scene` | 源码检查、运行回归测试并生成固定场景截图 |

安装、注册及验收脚本用法详见 [`cloudy-local/mcp/README.md`](cloudy-local/mcp/README.md)。

---

## 仓库结构与构建

### 目录结构

| 目录 | 说明 |
|---|---|
| `cloudy-local/` | PC 端（Windows 主线）+ 共享 Go 核心（`internal/`、`cmd/cloudy-mobile-core`）、插件 CLI/示例与 Inno Setup 打包脚本（`installer/Cloudy-Multi.iss`） |
| `cloudy-android/` | Android PE 客户端（Kotlin / Jetpack Compose / SaltUI / Media3，阶段性/实验端） |
| `mygo-local/` | 本地 MyGo UI 框架副本（MIT），由 `cloudy-local/go.mod` 通过 `replace => ../mygo-local` 引用 |
| `docs/` | 插件接口说明、新手说明书、架构规划与官方差异文档 |
| `changelogs/` | 按版本拆分的更新日志与变更记录 |
| `scripts/` | 统一构建与测试脚本（PC 可执行文件 / Android 核心库 / Go 核心单测） |

### 快速构建与测试

完整依赖版本与打包工具链配置见 **[BUILDING.md](BUILDING.md)**：

```powershell
git clone https://github.com/yanshuoqi/cloudy-multi.git
cd cloudy-multi

.\scripts\test.ps1                 # 核心包、多源与移动端核心 Go 测试
.\scripts\build-pc.ps1             # 编译安装版 Cloudy-Multi.exe（含 distprofile 与实验开关 ldflags）
.\scripts\build-android-core.ps1   # 交叉编译 arm64-v8a / x86_64 的 libcloudycore.so（实验端）
```

> 使用 Inno Setup 6 编译 `cloudy-local/installer/Cloudy-Multi.iss` 前，请先将生成的 `cloudy-local/Cloudy-Multi.exe` 复制到 `cloudy-local/installer/build/Cloudy-Multi.exe`。

### 协作约定

- **不提交构建产物**：`*.exe`、`*.apk`、`*.so`、安装包与临时输出一律由脚本/CI 生成（已写入 `.gitignore`）。
- **不提交任何凭据**：网易云/QQ/酷狗/波点 Cookie、Token、`.env` 与签名密钥。
- **保护用户数据目录**：开发与测试均使用临时目录，避免污染真实配置（`%LOCALAPPDATA%\Cloudy-Installed`）。
- **同步日志与双端验证**：涉及 `internal/` 或共享核心的改动请补充相关测试并运行 `.\scripts\test.ps1`。

---

## 反馈与许可

### 问题反馈

遇到 bug、插件兼容性问题或有功能建议，欢迎前往 **[GitHub Issues](https://github.com/yanshuoqi/cloudy-multi/issues)** 提交反馈。为方便排查，建议附带：
- 客户端版本号（如 `v1.13 / 261219`）与操作系统版本；
- 使用的音源/插件名称与版本；
- 复现步骤、截图或相关错误提示。

### 许可证与致谢

- 本项目派生自上游 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（基于 [`egoist/mygo-cloudmusic`](https://github.com/egoist/mygo-cloudmusic)），沿用 **AGPL-3.0**（见 [`cloudy-local/LICENSE`](cloudy-local/LICENSE)）。向他人分发安装包 / APK 时须同时提供对应源码。
- `mygo-local/` 沿用 **MIT** 许可（见 [`mygo-local/LICENSE`](mygo-local/LICENSE)）。
- 4 个独立上游兼容插件仓库均采用 **MIT** 许可。
