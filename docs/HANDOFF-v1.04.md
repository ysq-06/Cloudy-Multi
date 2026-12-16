# Cloudy Multi — 开发与交接说明（v1.04/261212）

> 更新日期：2026-12-12
> 一句话：基于 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（Go + MyGo 原生 UI）打造 **网易云 + QQ 音乐双源聚合客户端**（含实验性洛雪 HTTP 音源兜底）。

---

## 1. 目录结构（`D:\Cloudy-Multi\`）

| 路径 | 说明 |
|---|---|
| `D:\Cloudy-Multi\cloudy-local\` | **主开发仓库**（分支 `multi-source`，已变基同步上游 `ebc587c`，push 已禁用） |
| `D:\Cloudy-Multi\cloudy-local\Cloudy-multi.exe` | 开发调试版可执行文件（已内嵌 `.syso` 图标与 `1.04/261212` 版本信息） |
| `D:\Cloudy-Multi\cloudy-local\installer\build\Cloudy-Multi.exe` | **Inno Setup 打包专用版**（`-H windowsgui` + `distprofile.mode=installed` + QQ 评论/SQ 开关 + `.syso` 图标） |
| `D:\Cloudy-Multi\cloudy-local\installer\Cloudy-Multi.iss` | Inno Setup 6 打包脚本（固定 `AppId`，支持识别旧版路径覆盖升级与配置保留） |
| `D:\Cloudy-Multi\cloudy-local\installer\Cloudy-Multi.ico` | 多尺寸「云 C」Windows 图标 |
| `D:\Cloudy-Multi\cloudy-multi\docs\SDD.md` | **SDD 规格与追溯表（REQ-001 ~ REQ-052）** |
| `D:\Cloudy-Multi\cloudy-multi\docs\spec\` | 各模块规格文档与历史调研 |
| `D:\Cloudy-Multi\.tools\go\` | 便携版 Go 1.27.4 工具链（免改系统 PATH） |
| `D:\Cloudy-Multi\archive\` | 历史开发期验证构建归档（`REQ029` ~ `REQ033`） |

---

## 2. 本版核心能力（截至 `1.04/261212`）

- **上游主线同步（`ebc587c`）**：AI 接入层（`internal/ai`）、系统离线 OCR（`internal/ocr`）、曲目对齐（`internal/songmatch`）、原唱置顶并标「原唱」、律动新样式「尺素」「心象」、智能混音 BPM 回归与 DJ 前奏对拍、评论抽屉覆盖与复制、歌单批量移除、播放页「添加到歌单」。
- **双源聚合与交互（`REQ-001 ~ REQ-037`）**：网易云 + QQ 音乐并发搜索、评论数决定双源先后（1+1 交错）、搜索源开关（聚合/网易云/QQ）、QQ 搜索联想词、QQ 播放页元数据/评论只读/SQ 实验档位、Edge CDP QQ 登录。
- **跨源 `songmatch` 适配（`REQ-038`）**：支持指定源匹配、跨源优选、对侧同名曲查找及 OCR 歌单行识别对齐。
- **原唱置顶协同（`REQ-039`）**：聚合模式下保护负数 QQ ID，至多置顶 1 条原唱且保留 1+1 顺序；纯 QQ 模式自动跳过网易云原唱置顶。
- **QQ 逐字歌词补全（`REQ-040`）**：QQ 曲目无逐字歌词时可经 `wordlyrics` 匹配第三方逐字歌词。
- **无版权 / 试听自动换源兜底（`REQ-041`）**：`设置 → 音质 → 无版权自动换源`（默认开启），遇无版权/30s 试听自动以 `Sure` 置信度切至另一源完整流。
- **本地「聚合收藏」歌单 & 跨源添加到歌单（`REQ-042`）**：本地持久化 `aggregated-playlists.json`（同时保存网易云与 QQ 曲目快照，未登录网易云也可用）；QQ 曲目加入网易云歌单时自动用 `songmatch` 映射对应网易云 ID。
- **洛雪自定义音源实验模式（`REQ-043`）**：`设置 → 音质 → 实验性音源（洛雪）`（默认关闭），纯 Go 轻量实现（支持 HTTP 地址/模板、`X-Request-Key` 与明文 `.js` 脚本导入），仅作为官方网易云/QQ 与跨源换源均失败时的最后一级兜底。

---

## 3. 编译与测试（PowerShell）

```powershell
$env:PATH = "D:\Cloudy-Multi\.tools\go\bin;$env:PATH"
$env:GOPROXY = "https://mirrors.aliyun.com/goproxy/,direct"
$env:GOPRIVATE = "github.com/nya-owo"
$env:GOSUMDB = "off"
Set-Location D:\Cloudy-Multi\cloudy-local

# 运行基础包与多源/洛雪测试（注意：internal/app 全量在部分 Windows 环境下会因光栅线程卡住，务必带 -run）
go test ./internal/music/... ./internal/source/... ./internal/songmatch/... ./internal/ocr/... ./internal/wordlyrics/... ./internal/player/...
go test ./internal/app/ -run "Settings|Account|Quality|LX|Origin|Playlist|QQ|LocalAggregated"

# 编译开发版
go build -o Cloudy-multi.exe .

# 编译安装包专用版（带独立配置隔离与实验开关）
$env:GOARCH = "amd64"; $env:GOOS = "windows"; $env:CGO_ENABLED = "0"
$flags = "-H windowsgui -X netease-music-mygo/internal/distprofile.mode=installed -X netease-music-mygo/internal/app.qqCommentsExperiment=on -X netease-music-mygo/internal/app.qqSQExperiment=on"
go build -trimpath -buildvcs=false -ldflags $flags -o installer\build\Cloudy-Multi.exe .
```

> 如需用 Inno Setup 打包：直接用 Inno Setup 6 打开 `D:\Cloudy-Multi\cloudy-local\installer\Cloudy-Multi.iss` 编译，将在 `installer\build\Cloudy-Multi-Setup-1.04-261212.exe` 输出安装包；完整版本变更说明见 [CHANGELOG-Multi.md](file:///D:/Cloudy-Multi/CHANGELOG-Multi.md)。
