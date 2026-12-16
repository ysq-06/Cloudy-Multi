# Cloudy Multi 更新日志：`1.02 → 1.03`（`v1.03/261212`）

- **发布版本**：`1.03/261212`（Windows 文件版本 `1.3.2612.12`）
- **更新日期**：2026-12-12
- **适用范围**：从 `v1.02/261211` 升级至 `v1.03/261212`
- **对应安装包**：[Cloudy-Multi-Setup-1.03-261212.exe](file:///D:/Cloudy-Multi/Cloudy-Multi-Setup-1.03-261212.exe)

---

## 一、洛雪音源 QQ / 网易云双平台自动分类与定向路由（`REQ-049`）

### 1. 双平台并发畅通性探测与自动持久化分类
- **双路并发校验**：`CheckHealthWithMirrors` 对 JS 脚本（`globalThis.lx`）与 HTTP(S) 音源均并发探测网易云（`186016`）与 QQ 音乐（`0039MnYb0qxYhV`），等待双路探测全部返回并结合真实音频流头校验，精确标注状态标签（[health.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/health.go)）：
  - `畅通(网易) Xms`：仅网易云通道可用
  - `畅通(QQ) Xms`：仅 QQ 音乐通道可用
  - `畅通(网易/QQ) Xms`：双平台均可用
- **配置持久化与自动识别**：为 `lx.Entry` 新增 `Platforms []string`（`json:"platforms,omitempty"`）并通过 `NormalizePlatforms` 规范去重存储（[bundle.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/bundle.go)）。单源测速、全部测速完成后自动持久化分类；关闭「手动连通性检测」时，导入文件、在线导入或手动添加新音源后自动后台触发检测并分类。

### 2. 设置页分类筛选与子视图拖拽排序
- **平台筛选标签**：设置页「音源优先级与平台分类」列表顶部新增 **`全部` / `网易云` / `QQ 音乐` / `待分类/不可用`** 筛选标签及数量统计，并在各条音源副标题显示 `仅网易云` / `仅 QQ` / `网易云 + QQ` / `待检测分类` 徽标（[lx_source.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/lx_source.go)）。
- **子集精确拖拽排序**：切换到「网易云」或「QQ 音乐」筛选列表时，可直接拖拽调整当前平台内音源优先级，并通过 `reorderSubset` 精确写回全局 `SourceOrder`。

### 3. 播放取流定向路由（跳过无效平台请求）
- `Bridge.streamWithFallback` 读取 `SourcePolicy.SupportedPlatforms` 与 `SupportsPlatform`（[fallback.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/fallback.go)）：
  - **仅通 QQ 的洛雪音源**：播放网易云曲目时直接通过 `FindAlternative` 解析对应 QQ 曲目 ID 并请求 `tx` 通道，不再浪费时间探测网易云接口。
  - **仅通网易云的洛雪音源**：只请求 `wy` 通道，不对 QQ 通道发起无效对冲。
  - **多落雪源音质择优**：`tryLXBestMatch` 同样按目标平台支持情况过滤候选源后再并发探测音质。

---

## 二、版本资源与安装打包

- 主程序内嵌资源（`rsrc_windows_amd64.syso`）与安装向导同步升级为 `1.03/261212`（Windows 数字版本 `1.3.2612.12`）。
- 延续 `1.02` 简体中文 Inno Setup 安装向导特性（固定 `AppId`、自动识别旧版目录并默认「覆盖安装」保留配置与登录态、支持前置 `taskkill` 终止运行中主程序、可选「全新安装」先卸载清理后安装）。
