<div align="center">

<img src="cloudy-local/resources/icon.png" width="120" alt="Cloudy Multi 图标">

# Cloudy Multi

**原生、轻量的插件化多音源桌面音乐客户端（Windows 主线 · Android 实验端）**

![版本](https://img.shields.io/badge/版本-v1.20.2%20%2F%20261224-e0606a)
![平台](https://img.shields.io/badge/平台-Windows%20x64%20·%20Android（实验）-555)
![上游基线](https://img.shields.io/badge/上游基线-Cloudy%20v1.5.5（插件化）-6c757d)
![插件契约](https://img.shields.io/badge/Plugin%20API-v1.3%20%2B%20Upstream%20v1-4c8bf5)
![许可证](https://img.shields.io/badge/license-AGPL--3.0-555)

[免责与合规声明](#免责与合规声明) · [与上游源项目的功能对比](#与上游源项目的功能对比) · [核心特性](#核心特性) · [插件生态](#插件生态) · [快速构建](#快速构建) · [文档索引](#文档索引) · [许可证与致谢](#许可证与致谢)

<img src="cloudy-local/docs/media/demo-nowplaying.webp" width="840" alt="Cloudy 播放页演示（源自上游 Cloudy）">

<sub>界面演示源自上游 Cloudy 播放页：全原生自绘、零 WebView。本仓库为个人维护的私有/开源学习分支，基于上游 Cloudy 插件化架构持续演进。</sub>

</div>

---

## 免责与合规声明

1. **非商业学习与研究用途**：本项目是一个开源的本地音频播放器与插件宿主框架，仅用于个人学习、界面工程与跨平台音视频技术研究，不包含任何商业盈利行为。
2. **不提供任何音视频内容与版权规避能力**：
   - 本仓库及客户端**不托管、不存储、不分发**任何受版权保护的音乐文件、歌词版权库或第三方会员权益；
   - 本项目**不提供**破解、绕过付费墙/会员限制或免费获取收费资源的功能，所有在线播放能力均需用户自行通过合法授权的自有账号或本地/局域网自有媒体库使用。
3. **用户与插件责任边界**：
   - 第三方扩展插件均按开放插件契约独立加载与隔离运行，插件来源及其行为由用户自行审核并承担相应责任；
   - 请严格遵守所在地区法律法规以及各第三方平台的服务条款，并在合法授权范围内使用本软件。若任何内容涉及权利方关切，请通过仓库 Issues 联系移除。
4. **商标声明**：本文档及软件中提及的网易云音乐、QQ 音乐、酷狗音乐、波点音乐、哔哩哔哩、飞牛（fnOS）、Wallpaper Engine、Steam 等名称与标识均归其各自权利人所有。本项目与上述任何官方机构均无隶属、合作或背书关系。

---

## 项目简介

**Cloudy Multi** 派生自上游 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（源头为 [`egoist/mygo-music`](https://github.com/egoist/mygo-music)），基于 [MyGo](https://github.com/egoist/mygo) 原生 GUI 框架构建，界面全程 GPU 自绘、无 WebView。

- **PC 端（`cloudy-local/`）**：Windows x64 当前活跃主线（`v1.20.2 / 261224`）。
- **Android PE 端（`cloudy-android/`）**：共享同一套 Go 音频与扩展核心的阶段性/实验端。
- **插件宿主**：同时兼容 Cloudy Multi API `v1.3`（`manifest.json`）与上游 `cloudy api: 1`（`plugin.json`）双契约。

---

## 与上游源项目的功能对比

> 对比基线：上游官方 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（`v1.5.2`–`ccea66b`）vs 本仓库 **Cloudy Multi `v1.20.0`**（详细变更与上游致谢清单见 [changelogs/CHANGELOG-1.16.6-to-1.20.0.md](changelogs/CHANGELOG-1.16.6-to-1.20.0.md)）。  
> 详细文件级差异索引见 [docs/DIFF-VS-UPSTREAM.md](docs/DIFF-VS-UPSTREAM.md)、[docs/v1.14-ui-and-backdrop-spec.md](docs/v1.14-ui-and-backdrop-spec.md) 与 [docs/v1.17-taskbar-lyrics-and-playback-spec.md](docs/v1.17-taskbar-lyrics-and-playback-spec.md)。

| 维度 | 上游官方 `nya-owo/cloudy` | Cloudy Multi `v1.20.0`（本仓库） |
| :--- | :--- | :--- |
| **省电模式与性能** | 手动省电开关 | 新增**跟随系统省电模式**（Windows `GetSystemPowerStatus` 同步、不覆盖手动设置）、可选**省电时暂停动态壁纸**（不限制原生分辨率）、隐藏立即暂停解码、任务栏歌词动态降频（`60/250/400ms`）与 `mem-diag` 堆快照日志 |
| **定位与端侧** | Windows / 桌面单端主线 | Windows PC 主线（`v1.20.0`）+ Android PE 实验端（`cloudy-android/` 复用 Go 核心） |
| **数据源与扩展架构** | 以单一主音源为主（`v1.5.5` 起插件化） | 保留上游插件化设计，新增多源统一桥接、聚合搜索去重、有界并发竞速（上限 `3` / `8s` 预算）、路由缓存与预热、**LX 死源冷却熔断（2 次失败冷却 5 分钟）**及**按音源独立音质菜单与配置** |
| **本地聚合歌单** | 无 | 支持本地混合歌单（跨源曲目收藏、批量导入、歌单链接解析预览、自定义/首曲自动封面） |
| **侧栏与无主插件可用性** | 依赖主账号插件存在 | 支持侧栏左下角主账号平台自动切换；未安装网易云插件时，音源管理、首页台历与侧栏编辑器仍可正常访问与预先配置 |
| **启动缓存与封面并发** | 实时拉取 | 启动快照 `v3`（分离网易云与 QQ 日历刷新时间）、歌单 `stale-while-revalidate`、启动期 `a.post` 回调缓冲（防封面/头像 `busy` 死锁）、封面连接池与独立头像并发槽 |
| **连续推荐与私人 FM 页** | 顶部卡片仅展示私人 FM；心动模式独立在下方 | 顶部 Hero 卡片统一承载 **私人 FM / 风格漫游 / 网易云心动模式 / QQ 猜你喜欢** 与 4 枚播控（含左侧垃圾桶「不感兴趣」）；「连续推荐」统一列出三项并带来源小字标，设置中支持显隐开关 |
| **QQ 音乐个人库交互** | 无内置支持 | 用户自有账号下支持个人歌单、**「我喜欢」同步与红心操作**、**添加歌曲至自建歌单**、**猜你喜欢连续电台**、`musicu` 翻译轨歌词（自动剔除版权声明行）、独立 QQ 音质偏好（`QQQuality` / `SourceQuality["qq"]` 归一化） |
| **播放页多源三键操作** | 面向主音源歌曲 | QQ 源歌曲同样展示 **红心 / 评论 / 添加到歌单（`+`）**；添加菜单汇总全部歌单（未聚合到网易云的曲目对网易云歌单置灰并点击提示，聚合歌单始终可用） |
| **播放页、桌面与任务栏歌词** | 基础排版与桌面歌词 | 新增**任务栏歌词（独立透明悬浮层，不注入 `explorer.exe`）**：Windows UIA 精确探测图标右边缘、字号与图标分离缩放 + 百分比直输、双行回退下一句、共享播放页颜色预设并支持自定义保存、控制按钮方向性展开/自动隐藏、微调与诊断折叠；另含振假名异步预加载与跨源歌词翻译补全 |
| **液态玻璃设置** | 系统透明偏好受限时不显示说明 | 保留尊重系统透明效果语义，注明「需开启系统透明效果」，并在「材质」卡片下直接提供紧凑的**玻璃透明度**（深/浅色分开记忆）与**折射强度**滑块 |
| **插件 API 与动态背景** | 音源类 `plugin.json`（`cloudy api: 1`） | 双契约兼容：**API `v1.3`（`manifest.json`）** 新增 `ui:backdrop`、`fs:media.read`（含 `scanWorkshop` 与 `scanLocalMedia`）、`network:lan`、Ed25519 验签与来源溯源 |
| **插件市场与管理界面** | 基础列表页 | 分栏式插件工作室、市场默认显示全部类型插件、后台预拉取、GitHub/Gitee 并行竞速与镜像回退、同时扫描 `workshopDir` 与 `mediaDir`、**本地视频默认提取首帧缩略图** |
| **动态视频壁纸渲染管线** | 无 | Windows 原生 **D3D11/DXGI 三缓冲共享纹理零拷贝硬解 + EOF Flush 与时间戳重锚定**（消除循环抽动）、`kmAcquireSync` `8ms` 等待、支持主流静态图片（`.jpg/.jpeg/.jfif/.png/.webp/.gif/.bmp/.tif/.tiff`）与本地视频（`.mp4/.m4v/.webm/.mkv/.mov/.avi/.wmv`）及 FFmpeg 回退（可选前置插件 `cloudy.media.ffmpeg`） |
| **网络代理与可靠性** | 依赖系统环境 | 内置全局代理设置（跟随系统 / 直连 / HTTP / HTTPS / SOCKS5，环回自动直连）、音频流完整性校验与损坏节点自动切换、暂停恢复静默预载 |
| **安装隔离与增量更新** | 官方目录与官方自动更新 | 独立数据目录 `%LOCALAPPDATA%\Cloudy-Installed` 与固定 Inno Setup `AppId`，支持覆盖升级；内置 Ed25519 签名 **`bsdiff` 增量更新**（保留最近 5 个版本增量包）与 GitHub / Gitee 双镜像 |
| **自动化与 AI 辅助** | 基础 MCP 支持 | 保留并扩展 MCP 协议控制、控件树检查、截图回归与自动化测试脚本 |

---

## 核心特性

- **原生零 WebView 体验**：全程 GPU 渲染，支持液态玻璃、动态播放页背景、首页翻页台历、分析页、10 段均衡器与全局快捷键。
- **插件化多源与局域网自建服务**：支持接入用户合法使用的在线音源插件，以及通过显式 `network:lan` 权限对接飞牛 NAS（fnOS Music）等局域网私有音乐服务。
- **流畅的动态背景引擎**：
  - API `v1.3` 插件可通过 `cloudy.ui.setBackdrop` 注册 GPU Shader、静态图片、GIF 或本地视频背景；
  - Windows 下优先走 **D3D11/DXGI 双缓冲零拷贝硬解** 与 PTS 节拍同步，不占用 CPU 回读内存，避免主线程阻塞与画面抽动；
  - 无硬解时可按需回退至精简版 FFmpeg 或 Media Foundation。
- **多源歌单与歌词增强**：本地聚合歌单、链接预览导入、跨源歌词与翻译补全、日语振假名异步预加载及正立竖排桌面歌词。
- **安全与隐私边界**：默认禁止插件访问私网地址（需显式声明 `network:lan`）、凭据隔离存储、插件包原子安装与路径穿越/符号链接拦截、支持 Ed25519 签名校验。

---

## 插件生态

仓库内提供以下示例与规范支持（第三方插件均需按开放契约自行获取与审查）：

| 类型 | 目录 / 仓库 | 说明 |
| :--- | :--- | :--- |
| **前置解码组件（示例）** | [`cloudy-local/plugins/addons/cloudy.media.ffmpeg`](cloudy-local/plugins/addons/cloudy.media.ffmpeg) | 可选精简 LGPL FFmpeg 插件定义，用于无原生硬解时的视频回退 |
| **动态背景示例** | [`cloudy-local/plugins/examples/aurora-backdrop`](cloudy-local/plugins/examples/aurora-backdrop) | 最小 GPU Shader 动态背景示例 |
| **工坊与本地壁纸插件** | [`cloudy-local/plugins/upstream-compat/dist/community.wallpaper-engine`](cloudy-local/plugins/upstream-compat/dist/community.wallpaper-engine) | `community.wallpaper-engine` `v1.4.0`：Steam 工坊图片/视频 + 任意本地视频/图片目录与单文件，支持首帧预览缩略图 |
| **上游兼容音源适配** | [`cloudy-local/plugins/upstream-compat`](cloudy-local/plugins/upstream-compat) | 仓库内历史适配范例（QQ / 酷狗 / 波点 / B 站 / 飞牛 / 洛雪）；纯上游 `nya-owo/cloudy` 最新规范（`6d7b2ae` / `api: 1`）独立适配版 `v1.2.0` 已分离维护（移除 `*` 通配与冗余设置、修正 `fnos` 音质升序、改用 `accept` + `{setting:key}` 动态域名），与聚合版插件彻底解耦 |

---

## 快速构建

完整环境依赖与交叉编译说明见 [BUILDING.md](BUILDING.md)。

```powershell
git clone https://github.com/ysq-06/Cloudy-Multi.git
cd Cloudy-Multi

.\scripts\test.ps1                 # 运行核心包与多源 Go 单元测试
.\scripts\build-pc.ps1             # 编译 Windows 安装版 Cloudy-Multi.exe
.\scripts\build-android-core.ps1   # 交叉编译 Android 实验端 Go 核心库 libcloudycore.so
```

> 使用 Inno Setup 6 编译 `cloudy-local/installer/Cloudy-Multi.iss` 生成安装向导前，请先将生成的 `cloudy-local/Cloudy-Multi.exe` 复制到 `cloudy-local/installer/build/Cloudy-Multi.exe`。生成签名归档与 `bsdiff` 增量包可使用 `mygo-local/cmd/cloudy-delta-sign`（`-prev-archive <ver>=<path.tar.gz>`，配合 `-verify-deltas` 校验字节级还原）。

### 仓库目录

| 目录 | 说明 |
| :--- | :--- |
| `cloudy-local/` | Windows PC 主线源码、共享 Go 核心（`internal/`、`cmd/cloudy-mobile-core`）、插件 SDK/CLI 与打包脚本 |
| `cloudy-android/` | Android PE 客户端（Kotlin / Jetpack Compose / SaltUI / Media3，实验端） |
| `mygo-local/` | 本地 MyGo UI 框架（MIT），通过 `cloudy-local/go.mod` `replace` 引用 |
| `docs/` | 插件 API 规范、功能规格、新手指南与上游差异文档 |
| `scripts/` | 统一构建、裁剪与测试脚本 |

### 协作与提交约定

- **不入库构建产物**：`*.exe`、`*.apk`、`*.so`、`*.zip`、`docs/*.pdf` 与临时输出一律不提交（已写入 `.gitignore`）。
- **不入库任何凭据**：禁止提交 Cookie、Token、`.env` 与签名私钥。
- **隔离真实用户数据**：开发与自动化测试均使用临时目录，避免影响 `%LOCALAPPDATA%\Cloudy-Installed`。

---

## 文档索引

| 文档 | 说明 |
| :--- | :--- |
| [docs/plugins.zh-CN.md](docs/plugins.zh-CN.md) | 聚合版插件接口规范（API `v1.3` 与上游 `cloudy api: 1` 双契约、`scanLocalMedia`、权限与安全边界） |
| [docs/PLUGIN-API-GUIDE.md](docs/PLUGIN-API-GUIDE.md) | 标准扩展插件 API 开发与参考指南（`v1.3` / 宿主 `v1.16.4`） |
| [docs/v1.14-ui-and-backdrop-spec.md](docs/v1.14-ui-and-backdrop-spec.md) | 动态壁纸流畅度、本地壁纸与首帧预览、私人 FM 重构与播放页多源操作规格 |
| [docs/v1.17-taskbar-lyrics-and-playback-spec.md](docs/v1.17-taskbar-lyrics-and-playback-spec.md) | 任务栏歌词、液态玻璃、启动缓存、熔断与按源音质规格 |
| [docs/DIFF-VS-UPSTREAM.md](docs/DIFF-VS-UPSTREAM.md) | 相对上游 `nya-owo/cloudy` 的详细文件级差异 |
| [docs/UPSTREAM-PLUGIN-HOST-API-PROPOSAL.md](docs/UPSTREAM-PLUGIN-HOST-API-PROPOSAL.md) | 面向更完整第三方登录/音源插件的宿主 API 扩展提案 |
| [docs/PC-USER-GUIDE.md](docs/PC-USER-GUIDE.md) | PC 版使用指南（Markdown 版） |
| [cloudy-local/mcp/README.md](cloudy-local/mcp/README.md) | MCP 与 AI 助手接入说明 |
| [BUILDING.md](BUILDING.md) | 依赖工具链与构建说明 |
| [CHANGELOG-Multi.md](CHANGELOG-Multi.md) | 历史变更日志索引 |

---

## 许可证与致谢

- 本项目基于上游 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（派生自 [`egoist/mygo-music`](https://github.com/egoist/mygo-music)），沿用 **AGPL-3.0** 许可证（见 [`cloudy-local/LICENSE`](cloudy-local/LICENSE)）。根据 AGPL-3.0 条款，向他人分发修改后的二进制/安装包时须同步提供对应完整源码。
- `mygo-local/` 沿用 **MIT** 许可证（见 [`mygo-local/LICENSE`](mygo-local/LICENSE)）。
- 协议签名参考实现署名与许可声明见 [`cloudy-local/internal/source/qq/QMWEB-SIGN-LICENSE.txt`](cloudy-local/internal/source/qq/QMWEB-SIGN-LICENSE.txt)（MIT）。
- 感谢上游 Cloudy、MyGo 及开源社区贡献者。
