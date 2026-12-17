# Cloudy Multi 社区插件生态现状评估与分阶段建设方案

> 文档基准：基于本地仓库 [cloudy-local](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local) 源码、SDK 与示例核实，**未执行未知插件代码，未读写用户数据目录**。
>
> 实际运行时契约版本：`apiVersion: "1.2"`（向后兼容 `"1.0"` 与 `"1.1"`），宿主基准版本：`1.11.0`。

---

## 一、现状评估与代码/文档/SDK 一致性核查

### 1.1 已有坚实基础

1. **沙箱与桥接边界**：插件运行于独立 `goja` JS 引擎，不能注入 DOM、不能篡改宿主文件或访问宿主内部 Go 结构体；所有宿主交互经版本化 `cloudy` 对象与受控 Go 结构体（JSON 深拷贝边界）转发。
2. **生命周期与清理机制**：已具备 `onLoad` / `onEnable` / `onDisable` / `onUnload` 与 `Disposable` / `DisposeBag` 自动回收机制；连续 3 次非业务错误或超时自动隔离（`StatusQuarantined`），而限流、需登录、无版权、不支持等结构化业务错误不触发误隔离。
3. **受控网络与隔离凭据**：`cloudy.http.request` 强制要求 `network:http` + `allowedHosts` 白名单，带 DNS 解析前/重绑定 SSRF 防护、4 MiB 响应体上限、20s 超时上限与宿主代理透传；`cloudy.secrets` 使用 Windows DPAPI / 非 Windows AES-256-GCM 按插件隔离持久化；`cloudy.cache` 有 512 条 / 24h TTL 上限。
4. **插件与宿主能力现状**：
   - 宿主插件契约：`1.2`（[manifest.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manifest.go)）
   - 官方示范扩展：`cloudy.official.multisource` v1.2.1（酷狗/波点/B站、URL 导入、扫码/Cookie 认证）
   - 注册表基础设施：[registry.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/registry.go)（JSON 索引 + SHA-256 校验 + Zip-Slip 拦截 + 16 MiB 包体积限制）

### 1.2 审计发现的不一致与缺口

| 类别 | 现状核查发现 | 影响 | 本次第一阶段处理 |
|---|---|---|---|
| **示例插件过时 / 错误码不一致** | [hello-source/index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/hello-source/index.js) 第 29 行抛出数字 `{ code: 403, ... }`，而引擎 `parsePluginError` 与 SDK 规范要求字符串结构化码（如 `'NOT_SUPPORTED'` / `'AUTH_REQUIRED'`），数字码会被忽略为普通异常 | 开发者按示例复制会产生非预期熔断计数 | 修正为 `{ code: 'NOT_SUPPORTED', ... }`，并新增 v1.2 命令与曲目动作示例插件 [quick-command](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/quick-command/index.js) |
| **事件发出权限缺口** | [runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/runtime.go) 中 `cloudy.events.on` 校验 `events:subscribe`，但 `cloudy.events.emit` 未校验权限且允许任意前缀（包括伪造宿主内部 `plugin:*` 事件）；且缺少单插件订阅数上限 | 低权限插件可向总线广播或伪造 `plugin:enabled` 生命周期事件，或注册海量监听器 | `events.emit` 强制校验 `events:subscribe` 并拒绝保留前缀 `plugin:`；增加单插件事件订阅配额上限（32） |
| **能力探测缺失** | 开发者只能读 `cloudy.apiVersion`（永远返回当前宿主支持上限 `"1.2"`），无法探测某项宿主适配（如移动端未接线播放控制、或部分宿主禁用了 UI 导航）是否存在 | 跨版本或跨端插件只能在调用时 `try/catch NOT_SUPPORTED` | 新增只读 `cloudy.capabilities.has(name)` / `list()` |
| **存储单条体积与命令配额缺失** | `Storage` / `SecretStore` 仅限制键数量（512 / 128），未限制单条 value 体积；`commands` / `trackActions` 未限制单插件最大注册数；`SecretStore` 缺 `Clear()`；`Manager` 缺一键清除单个插件持久化数据方法 | 恶意或失控插件可写入超大 JSON/凭据或向曲目右键菜单塞入上百个菜单项；用户无法在 UI 中单独清除某插件残留数据 | 增加单值上限（Storage 64 KiB JSON、Secret 16 KiB）、单插件命令/动作上限（各 16 个）、`Manager.ClearPluginData(id)` |
| **用户侧权限可见性与来源区分缺失** | 设置页 [ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go) 仅展示插件名、作者、版本与开关，**不展示插件声明了哪些权限、允许访问哪些域名、来自本地/官方/远程哪个源，也无法查看撤销状态或清除插件数据** | 用户启用第三方插件时对权限边界处于“黑盒”状态，违反最小授权与可撤销原则 | 新增插件权限与来源溯源展开面板（低/中/高风险分级、`allowedHosts`、来源标识、清除数据二次确认） |
| **Registry 维护与撤销字段缺失** | `RegistryEntry` 仅含基本下载与 `sha256`，缺少 `deprecated` / `revoked` / `signature` / `apiVersion` 等维护字段，也未在宿主数据区记录安装来源 | 发现失效或恶意包后客户端无法识别已撤销条目，安装后无法区分来源并容易被包内文件伪造 | 扩展 `RegistryEntry` 可选字段、先全部在暂存目录核验后再原子切换并由宿主在 `<DataDir>/provenance/<id>.json` 记录溯源、阻断 `revoked` 条目 |
| **开发者本地工具链空白** | 缺乏本地清单审计命令、无账号/离线 Mock 宿主与可复现打包工具 | 开发者只能手拼 JSON/ZIP 并放到桌面客户端启动试错 | 新增 `cmd/cloudy-plugin` CLI（`init` / `validate` / `test` / `pack`）与 `internal/plugin/mock_host.go` |

---

## 二、可组合扩展能力盘点与安全边界规划

### 2.1 为何扩展能力必须经契约而非直接访问宿主内部状态

1. **桌面/移动端共享与并发隔离**：桌面端（`internal/app`）UI 遵循无锁主线程模型，网络与解码在工作协程运行，核心状态通过 `a.post` 与 `multi.Bridge` 协调。直接暴露 `app` 或 `player.Player` 指针会导致数据竞争、死锁与崩溃，且无法复用至 `cloudy-mobile-core`。
2. **MyGo 渲染架构限制**：宿主界面采用 MyGo 即时模式 GPU 绘制，**没有 DOM 树**，且视觉/设置规范对圆角（8/14/20/26）、配色对比度与动效等级（关闭/轻量/完整）有强约束。开放任意绘图回调或宿主劫持会导致帧率崩溃、GPU 内存泄漏、界面错位及隐私窃取。
3. **跨版本演化弹性**：通过 JSON 值拷贝 DTO（如 `HostTrack` / `HostPlaylist`）+ `idStr` 精确传输 62 位合成 ID，宿主可以自由重构内部 `netease.Track`、`multi.Bridge` 与渲染管道而不破坏既有社区插件。

### 2.2 现有与规划扩展点全景矩阵

| 扩展点 | 状态 | 用户价值 | 所需权限 | 输入 / 输出 | 生命周期与清理 | 资源配额与风险控制 |
|---|---|---|---|---|---|---|
| **音乐源 (`sources.register`)** | **已实现** | 接入聚合搜索、流解析、跨源兜底与歌单 | `source:register` (+ 按需 `network:http`) | `search` / `getStream` / `getLyrics` / `getCharts` / 可选 `getDailySongs` 等 | 激活期注册，`dispose` 或停用立即从 `multiBridge` 卸载 | 单次调用 12s 超时；网络限制 `allowedHosts`；3 次非业务错熔断 |
| **外置歌词 (`lyrics.registerProvider`)** | **已实现** | 补充双语、逐字、小语种或社区校准歌词 | `lyrics:register` | `{ id, qqMid, name, artists, durationMs }` -> `{ lrc, trans, krc, lines }` | 随 `dispose` 从 `wordlyrics` 外部列表注销 | 禁止外部脚本执行，返回结构仅作歌词文本解析 |
| **链接导入器 (`importers.register`)** | **已实现** | 将外部歌单/视频音轨链接一键导入聚合歌单 | `importer:register` | `canHandle(url)` / `resolve(url)` -> `ImportedPlaylistResult` | 随 `dispose` 从导入路由器注销 | 受限于 `allowedHosts` 与 4 MiB 响应限制 |
| **认证适配器 (`auth.register`)** | **已实现** | 扫码或 Cookie 登录扩展音源并管理状态 | `auth:register` (+ `secrets:local`) | `getStatus` / `startQrLogin` / `pollQrLogin` / `setCookie` / `logout` | 从 `Manager.auths` 注销 | 凭据写入按插件加密隔离的 `SecretStore`，不得跨插件读取 |
| **全局命令与曲目动作 (`ui.registerCommand` / `ui.registerTrackAction`)** | **已实现 (v1.2)** | 一键汇总最近播放、批量处理当前曲目或自动化操作 | `ui:commands` (+ 操作对应域权限) | 命令回调 / 曲目菜单动作接收只读 `HostTrack` 快照 | 停用/卸载/调用 `dispose` 即刻移除菜单项，且总在后台协程执行避免阻塞 UI | 单插件上限各 16 项；超时 15s 自动取消 |
| **播放页声明式视觉场景 (`visualScene` — 规划阶段二)** | **规划中（不直接开放任意绘制）** | 让社区创作动态背景/律动预设（如渐变星云、纸纹粒子、节拍响应配色） | 新增 `ui:visuals` (中风险) | 清单声明 `visualScenes[]` JSON + 可选 `onAudioMetrics` 低频参数更新（禁止像素读取与 GPU 上下文访问） | 进入对应场景按需加载，切页/关闭立即销毁 | 仅允许声明式参数（颜色/速度/网格/合规材质预算），由宿主 shader/UI 渲染；遵守 `ReduceMotion` 与帧预算，超预算自动降级为静态封面 |
| **主题色板与静态视觉包 (`theme` — 规划阶段二)** | **规划中** | 提供统一、高对比度的配色方案与壁纸预设 | 新增 `ui:theme` (低风险) | 纯声明式 JSON 调色板 + 本地相对路径静态资源 | 无需运行 JS；删除或切换主题即时回退默认主题 | 宿主校验 WCAG 对比度与文件体积（如单壁纸 <= 8 MiB），禁止代码执行 |
| **搜索结果后处理 (`searchProcessor` — 规划阶段二)** | **规划中** | 自定义重排、同曲去重偏好或标签高亮 | 新增 `catalog:transform` (中风险) | 只读候选项摘要 -> `{ scores/filter }`（不得篡改 URL 指向恶意域） | 异步流水线，停用即摘除 | 严格 150ms 超时与只读快照；超时直接跳过保持宿主原生排序 |
| **元数据/标签补全 (`metadataEnricher` — 规划阶段三)** | **规划中** | 为本地文件或冷门歌曲补全专辑信息、年份或语种标签 | `catalog:read` (+ 后续细粒度元数据写权限) | 只读曲目元数据 -> 建议补全字段（需用户确认或可回退） | 按需触发 | 禁止未经确认批量改写本地音频文件实体 |

---

## 三、权限模型、资源配额与信任治理设计

### 3.1 分级权限与最小授权

全部 17 项现有权限分为三档风险等级（由 [permissions.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/permissions.go) 结构化导出，UI 在授权与查看面板直接解释）：
- **低风险（只读环境/订阅）**：`events:subscribe`、`player:read`、`settings:read`
- **中风险（本地数据与受限注册扩展）**：`storage:local`、`source:register`、`lyrics:register`、`importer:register`、`library:read`、`catalog:read`、`ui:notify`、`ui:navigate`、`ui:commands`
- **高风险（外网通信、凭据隔离区、写库与主动播控）**：`network:http`、`secrets:local`、`auth:register`、`player:control`、`library:write`

**不开放的默认红线能力**：原生进程执行 (`os/exec`)、任意文件系统读写 (`fs`)、剪贴板监听、宿主内部内存与窗口句柄访问。

### 3.2 运行时资源配额清单

| 资源维度 | 当前限额 | 越界行为 / 清理 |
|---|---|---|
| JS 单次钩子/接口调用超时 | `12s`（UI 动作 `15s`） | 中断 goja VM (`vm.Interrupt`) 并记入熔断计数 |
| HTTP 单次超时 / 最大重定向上限 / 响应体上限 | 默认 `10s`（上限 `20s`）/ 5 跳（每跳校验白名单+IP）/ `4 MiB` | 直接中止请求并报错 |
| 插件包 ZIP 下载体积 / 解压文件数 / 解压总大小 | `16 MiB` / `256` 文件 / `32 MiB` | 拒绝安装并清理临时目录 |
| 持久化 KV 存储 (`cloudy.storage`) | 单插件 `512` 键，单值序列化上限 `64 KiB` | 键满淘汰最旧条目；超单值上限直接拒绝并返回错误 |
| 加密凭据 (`cloudy.secrets`) | 单插件 `128` 键，单值上限 `16 KiB` | 超限拒绝写入；停用/清除数据可彻底删除 `.secrets.bin` |
| 内存 TTL 缓存 (`cloudy.cache`) | 单插件 `512` 条，最大 TTL `24h` | 淘汰过期条目，卸载时清空 |
| 定时器 (`cloudy.timers`) | 单插件最多 `16` 个并发活动定时器，最小间隔 `50ms` | 超限抛错；停用/卸载统一销毁 |
| 事件总线 (`cloudy.events`) | 递归重入深度 `8`，单插件最多 `32` 个订阅句柄；禁止广播 `plugin:*` | 超深静默丢弃；超额抛错；停用全部 `dispose` |
| 命令 / 曲目菜单动作 | 单插件命令 `16` 个，曲目动作 `16` 个（覆盖同 ID 不重复计数） | 超限抛错；停用/卸载实时从桌面界面摘除 |

### 3.3 分发 provenance 与安全表述边界

1. **来源区分**：宿主通过独立于插件目录的自身状态区分来源，并在 UI 中标注来源依据（`Basis`）：
   - `bundled` (`host_bundled`)：仅当插件 ID 位于宿主硬编码 `BundledIDs` 列表时判定，**不信任包内 `manifest.kind: "official"` 自称**。
   - `remote` (`registry_record`)：仅当安装时在临时区核验全部安全条件并由宿主写入 `<DataDir>/provenance/<id>.json` 且磁盘版本号一致时判定；任何插件目录内伪造的 `.cloudy-provenance.json` 均被忽略且压缩包内禁止携带该文件。
   - `local` (`path_inferred`)：本地目录直接扫描发现且无宿主内置/远程安装记录的插件，按路径推断为本地或未知来源。
2. **明确边界，不做误导性宣传**：
   - `sha256` **只证明下载到的 ZIP 与当前索引文件中的描述字节一致**，不代表源码经过人工审计或绝对无害；
   - 当前 `signature` 字段**尚未实现密码学验签**，在任何界面与接口中仅标为 `unverified` / 「未验证签名数据，仅供展示」；
   - 一旦索引标记 `revoked: true`，客户端拒绝安装（在旧安装存在时也不会破坏现有安装）。

---

## 四、分阶段实施路线

### 第一阶段：共用基础设施（**本次立即实施并验证**）
1. **契约规范化与能力探测**：统一 API `1.2` 语义、`PermissionInfo` 结构化元数据、`cloudy.capabilities.has/list()`、修正示例错误码并补齐第二个声明式命令示例。
2. **安全边界与配额加固**：`events.emit` 权限与命名空间保护；事件/命令/曲目动作数量上限；KV/Secrets 单值大小上限与 `ClearPluginData`；ZIP 解压文件数与总字节上限；`RegistryEntry` 撤销/弃用/维护字段与 `.cloudy-provenance.json` 溯源记录。
3. **社区开发者 CLI (`cmd/cloudy-plugin`) + `NewMockHostBridge`**：提供无需真实账号与 GUI 的 `init` / `validate` / `test` / `pack` 一体化命令行工具与离线 Mock 宿主。
4. **桌面 UI 权限可见性与数据控制**：在「设置 → 插件与扩展」中展示已声明权限详情、风险分级、允许访问域名、来源溯源信息、远程市场撤销状态与「清除插件数据」操作。

### 第二阶段：声明式视觉与内容扩展（后续迭代，先评审规范再实施）
1. **声明式播放页视觉场景 (`visualScenes`)**：定义纯数据着色/粒子/色彩模板 Schema，宿主按 `ReduceMotion` 与帧耗时预算渲染，不向插件暴露 GPU 上下文或任意 `Draw` 回调。
2. **静态主题预设 (`themes`)**：声明式亮暗双色板 + 合规字体/壁纸体积限制。
3. **搜索结果后处理管线**：严格超时控制与只读候选项排序/标记。
4. **精细化能力撤销**：允许用户在保留插件启用状态的同时，单独撤销如 `player:control` 或 `library:write` 等高风险运行时权限。

### 第三阶段：社区仓库与治理流程（生态规模化后启动）
1. **索引 CI 与静态门禁**：GitHub PR 自动运行 `cloudy-plugin validate --json`、SHA-256 核对、禁止私服/恶意正则检测。
2. **签名校验与密钥轮换**：支持索引签发者 Ed25519 公钥钉扎（仅作为来源与完整性依据）。
3. **举报、撤销列表与客户端遥测告警**：客户端定期刷新已安装远程插件所在索引的 `revoked` / `deprecated` 状态，向用户预警已撤销插件并支持一键停用回滚。

---

## 五、仍需产品决策的事项

1. **高风险权限的运行前弹窗确认策略**：启用第三方本地或远程插件时，如果其声明了 `network:http`、`secrets:local` 或 `library:write` 等高风险权限，是否需要阻断式二次确认弹窗，还是在开关旁提供权限提示即可？
2. **单权限动态撤销开关的粒度**：第二阶段是否需要支持按单项权限动态关停（例如关闭某插件的 `player:control` 但保留 `catalog:read`），可能使插件开发者必须完整处理所有高风险接口抛出权限错误后的降级体验。
3. **官方默认社区索引托管策略**：是否提供一个社区 Git 仓库作为默认推荐索引；若提供，准入审核团队、隐私合规准则与下架响应 SLA 需提前明确。
4. **远程已撤销插件的自动处理行为**：当某个之前已安装的插件在后续索引刷新中被标记 `revoked: true` 时，宿主是**仅在 UI 强烈警告并高亮停用按钮**，还是**自动禁用该插件等待用户确认**？
