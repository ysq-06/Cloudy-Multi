# Cloudy Multi 聚合版插件制作规范

在 Cloudy Multi 聚合版（当前宿主版本：`v1.20.0`，标准扩展契约：`apiVersion: "1.3"`，上游兼容契约：`cloudy api: 1`，已同步 `nya-owo/cloudy` `ccea66b` 插件接口增强）中，音乐音源与功能扩展完全运行在宿主受控的隔离 JavaScript 虚拟机中。宿主本身通过公开契约向插件提供网络代理、加密辅助、隔离存储、凭据保险库与界面的声明式接入能力——插件**不接触** Go 宿主内部对象、DOM 或真实用户数据目录。

为兼顾社区复用与聚合生态扩展，Cloudy Multi 当前**同时支持两套插件契约**：

1. **标准扩展插件（`manifest.json` · API `v1.3`）**  
   基于 Goja VM 与全局 `cloudy` 对象运行，支持细粒度权限声明（`19` 项）、多音源单包聚合、外置逐字歌词源、跨平台歌单/链接导入器、独立认证适配器、全局扩展命令、曲目右键动作、**首页/播放页受控动态背景（`ui:backdrop`）与授权媒体目录只读扫描（`fs:media.read`）**，以及 `cloudy-plugin` 本地脚手架、离线沙盒测试与分发打包工具链。  
   对应宿主实现：[internal/plugin/](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manifest.go)、TypeScript 声明见 [cloudy-plugin.d.ts](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/sdk/cloudy-plugin.d.ts)。
2. **上游兼容音源插件（`plugin.json` · `cloudy api: 1` / `mygo-music` 兼容格式）**  
   与原版 `nya-owo/cloudy` 1.5.5 预览版及 `egoist/mygo-music` 的插件格式保持兼容，由 MoeJS ES 模块 / TypeScript 运行时加载。除了支持原版 `host` 全局能力、`services` 与全部 `15` 组 `cloudy.*` 扩展外，还包含 Cloudy Multi 聚合版增强（如 `page: "sources"`、`type: "file"` 原生文件选择器、插件详情与音源管理原生登录状态/按钮、GitHub 安装的 Gitee 镜像回退等）。  
   对应宿主实现：[internal/sourceplugin/](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/plugin.go) 与轻量兼容桥接 [mygo_compat.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/mygo_compat.go)。

无论采用哪种格式，插件均运行在独立的目录中：启用、停用、重载与崩溃恢复都由宿主统一托管，**宿主只读取插件声明与导出符号**——未导出的方法宿主不会调用，也视为该插件不支持对应能力。

---

## 快速上手

### 路线 A：制作标准扩展插件（`manifest.json` · 推荐用于多音源/歌词/导入器/工具扩展）

在 `cloudy-local` 目录使用内置 CLI 工具 [cmd/cloudy-plugin](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-plugin/main.go) 完成脚手架创建、静态审计、离线测试与可复现打包：

```powershell
# 1. 生成最小可运行插件骨架（template 可选: source | command）
go run ./cmd/cloudy-plugin init -template source -id community.demo.music -name "示例聚合音源" ./my-plugin

# 2. 静态检查清单、权限、允许域名与单包体积（不执行任何 JS）
go run ./cmd/cloudy-plugin validate ./my-plugin

# 3. 在离线 MockHost 中加载并冒烟执行命令/契约（默认禁用外部网络）
go run ./cmd/cloudy-plugin test ./my-plugin

# 4. 生成可复现 ZIP 压缩包，并输出 SHA-256 与 RegistryIndex 片段
go run ./cmd/cloudy-plugin pack ./my-plugin
```

将插件目录复制到应用扩展插件目录后，在「设置 → 插件」点击**重新扫描**即可启用；最小示例可参考 [hello-source](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/hello-source/manifest.json)、[quick-command](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/quick-command/manifest.json) 与官方多音源内置扩展 [multisource](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/manifest.json)。

### 路线 B：制作上游兼容音源插件（`plugin.json` · 可同时提交至原版 Cloudy 与聚合版）

1. 新建插件目录，如 `example-source/`，目录名建议与 `id` 保持一致。
2. 编写 `plugin.json`，声明 `id`、`name`、`version`、`permissions.network` 与 `cloudy.api = 1`：

```json
{
  "id": "example",
  "name": "示例音源",
  "version": "1.0.0",
  "playback": "stream",
  "permissions": {
    "network": ["api.example.com"]
  },
  "cloudy": {
    "api": 1,
    "qualities": [
      { "id": "standard", "label": "标准 128k" },
      { "id": "high", "label": "极高 320k" },
      { "id": "lossless", "label": "无损 FLAC" }
    ]
  }
}
```

3. 编写入口文件 `index.js`（或通过 `"main": "index.ts"` 编写 TypeScript，宿主内置转译，无需额外打包），使用标准 ES 模块导出（ESM `export async function ...`）：

```js
export async function search({ query, kind, limit, offset }) {
  if (kind !== "tracks") return { tracks: [], more: false };
  const res = await fetch(
    `https://api.example.com/search?q=${encodeURIComponent(query)}&limit=${limit}&offset=${offset}`
  );
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const data = await res.json();
  return {
    tracks: data.items.map((x) => ({
      id: String(x.id),
      name: x.title,
      artists: [{ id: String(x.artistId), name: x.artist }],
      album: { id: String(x.albumId), name: x.album, imageUrl: x.cover },
      duration: Number(x.durationMs || 0),
    })),
    more: Boolean(data.hasMore),
    total: Number(data.total || 0),
  };
}

export async function stream({ id, quality }) {
  const res = await fetch(
    `https://api.example.com/stream?id=${encodeURIComponent(id)}&q=${encodeURIComponent(quality)}`
  );
  const data = await res.json();
  if (!data.url) throw { code: "noStream", message: "暂无可播音轨" };
  return { url: data.url, type: data.format || "mp3", quality };
}
```

4. 如需在「设置 → 插件」和「音源管理」展示登录态及原生扫码/退出按钮，补充导出 `account`、`signIn`、`signOut`（聚合版 UI 会自动识别并呈现控制按钮与状态提示）。
5. 将文件夹打包为 `.zip` 或直接放到本地插件目录进行测试；已有 `6` 套聚合版现成范例可参考 [plugins/upstream-compat](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/README.md)（含 QQ 音乐、酷狗、波点、B 站、洛雪自定义音源、飞牛音乐）。
6. 确认所有错误场景（需登录、无版权、限流等）均抛出约定错误码而非模糊失败，再打包发布。

---

## 文件

插件是一个独立目录，必须包含描述清单（`manifest.json` 或 `plugin.json`）及入口代码文件。

### 插件加载目录与两套运行时路由

Cloudy Multi 宿主启动后会同时扫描两条扩展通道：

| 通道 | 磁盘路径 | 识别清单 | JS 运行时 | 主要适用场景 |
| :--- | :--- | :--- | :--- | :--- |
| **聚合生态管理器** (`v12Plugins`) | 优先 `<AppInstallDir>/plugins/`；隔离/测试环境为 `<UserData>/v12-plugins/` | 优先读取 `manifest.json`；若无则回退读取 `plugin.json` | Goja VM（`manifest.json`）或轻量 `MyGoRuntime` on MoeJS（`plugin.json`） | 多音源扩展包、KRC 逐字歌词、URL 导入器、扩展命令、统一启停/熔断管理 |
| **上游兼容插件管理器** (`plugins`) | `<UserData>/plugins/installed/`（数据与加密凭据位于 `<UserData>/plugins/data/` 与 `<UserData>/plugins/secrets/`） | 严格读取 `plugin.json` | 完整 `sourceplugin` on MoeJS | 与原版 Cloudy 1.5.5 完全对等的独立音源扩展，支持 `15` 组 `cloudy.extensions`、`webSignIn` 与 `spawn` |

> [!NOTE]
> - **统一本地导入自动识别**：「设置 → 插件 → 添加插件…」导入本地**文件夹**或 **`.zip` 压缩包**（支持单层嵌套目录自动解包）时，宿主会先自动检测清单类型：
>   - 检测到 `manifest.json`（API `v1.0` ~ `v1.3`，包括 `contributes.backdrops` 动态背景 / Wallpaper Engine 工坊壁纸类插件）时，自动经原子暂存与安全校验安装至标准扩展目录（`v12Plugins`）并立即启用，溯源标注为 `path_inferred`（本地）；
>   - 检测到 `plugin.json` 时，自动走兼容音源（`sourceplugin`）安装预览流程。
> - 在标准扩展管理器（`v12Plugins`）中若目录仅包含 `plugin.json`，将由 [mygo_compat.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/mygo_compat.go) 自动桥接核心音源能力（`search` / `stream` / `lyrics` / `playlists` / `playlist`）并纳入统一权限展示、溯源记录与 3 次崩溃熔断保护；而依赖完整 `15` 组扩展（如私人云盘上传、听歌报告、一起听）或本地 `webSignIn` / `spawn` 的上游包，推荐直接通过兼容通道（`installed/` 或安装界面导入 `.zip`/仓库）加载。

可选多语言文件可放置在插件目录的 `locales/` 下（如 `locales/en.json`、`locales/zh-CN.json`），键为默认文案（如中文或英文原文），值为目标语言翻译；在 `sourceplugin` 中，`plugin.json` 内的 `name`、设置 `label`/`help`、下拉 `options[].label`、导航 `title` 会自动替换，`host.t(text)` 亦可读取当前语言映射。

---

### 方式一：标准扩展清单 `manifest.json`（API v1.3）

```json
{
  "schemaVersion": 1,
  "apiVersion": "1.3",
  "id": "community.example.multisource",
  "name": "社区示例多音源插件",
  "version": "1.0.0",
  "description": "演示声明式权限、音源挂载、歌词、命令与动态背景接入的标准 v1.3 插件",
  "author": "Community Developer",
  "license": "MIT",
  "homepage": "https://github.com/example/cloudy-demo",
  "kind": "community",
  "engines": {
    "cloudy": ">=1.13.0 <2.0.0"
  },
  "main": "index.js",
  "activationEvents": ["onStartup", "onSearch", "onSource:demo"],
  "permissions": [
    "network:http",
    "source:register",
    "lyrics:register",
    "importer:register",
    "auth:register",
    "storage:local",
    "secrets:local"
  ],
  "allowedHosts": ["api.example.com", "*.cdn.example.com"],
  "contributes": {
    "sources": [
      {
        "id": "demo",
        "name": "示例音源",
        "label": "DEMO",
        "detail": "搜索 · 播放 · 逐字歌词",
        "qualities": ["standard", "high", "lossless"],
        "capabilities": ["search", "playback", "lyrics", "auth"]
      }
    ],
    "lyrics": [
      { "id": "demo-lyrics", "name": "示例逐字歌词" }
    ],
    "importers": [
      {
        "id": "demo-importer",
        "name": "示例链接导入",
        "patterns": ["example.com/playlist"]
      }
    ],
    "backdrops": [
      {
        "id": "aurora",
        "name": "示例极光背景",
        "description": "可作用于首页或播放页的受控动态背景",
        "targets": ["home", "nowplaying"]
      }
    ]
  },
  "configSchema": [
    {
      "key": "preferredQuality",
      "type": "select",
      "label": "默认请求音质",
      "default": "lossless",
      "options": [
        { "value": "lossless", "label": "无损 FLAC" },
        { "value": "high", "label": "极高 320k" },
        { "value": "standard", "label": "标准 128k" }
      ]
    }
  ]
}
```

#### 清单字段说明（`manifest.json`）

- **`schemaVersion`**（必填）：当前固定为 `1`。
- **`apiVersion`**（必填）：契约版本，宿主当前支持 `"1.0"`、`"1.1"`、`"1.2"` 与 `"1.3"`（缺省或未知值会被 `ValidateManifest` 拒绝）。高版本特性（如 `1.2` 的 `player:control`、`library:*`、`catalog:read`、`ui:*`、`settings:read`，以及 `1.3` 的 `ui:backdrop`、`fs:media.read`）建议配合 `cloudy.capabilities.has()` 运行时探测。
- **`id`**：匹配 `^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`（长度 `3~64` 字符，首尾必须为小写字母或数字，不得包含 `..` 或路径分隔符，建议反向域名风格如 `community.foo.bar`）。
- **`name`** / **`version`**：插件显示名称与严格 SemVer（如 `1.2.0`）。
- **`kind`**：可选 `"community"`（默认）或 `"official"`。注意：Manifest 中的 `kind` 仅作声明属性，宿主在判断是否为内置/官方已验签插件时，不会单独轻信该字段，而是依赖内置清单或宿主信任公钥的 Ed25519 验签溯源（见下文「工具链、打包与分发 → 溯源状态与签名验证」）。
- **`engines.cloudy`**：声明支持的 Cloudy Multi 宿主 SemVer 约束范围（当前宿主为 `1.13.0`），支持 `>=`、`<=`、`>`、`<`、`=`、`^`、`~`、`*`、空格分隔的与（AND）条件及 `||` 或（OR）分支（例如 `>=1.13.0 <2.0.0`）。
- **`main`**：CommonJS 入口文件路径（默认 `index.js`），必须位于插件目录内。可使用相对路径 `require("./lib/foo")` 或 `.json`，禁止引入目录外部模块或 Node/系统核心模块。
- **`activationEvents`**：控制激活时机，支持 `"*"`、`"onStartup"`（默认为空时即视为启动激活）、`"onSearch"`（首次搜索时懒加载激活）、`"onSource:<sourceId>"`（命中特定音源调用时激活）。
- **`permissions`**：插件请求的所有宿主能力数组，最小化声明。未声明的能力在运行时调用将立即抛出 `plugin: permission denied`。
- **`allowedHosts`**：当声明 `network:http` 时**不能为空**，支持精确域名（`api.example.com`）、泛域名（`*.example.com`，在 `v12` `ControlledHTTP` 中同时匹配根域 `example.com` 与其子域）或 `"*"`（静态审计会给出告警，社区分发不推荐 `"*"`）。
- **`contributes`**：静态声明插件将在宿主注册的资源槽位：
  - `sources[]`：`id` 与 `name` 均不可为空且不能重复；`ValidateManifest` 禁止占用 `netease`、`qq`，`cloudy-plugin validate` 静态审计还额外禁止 `local`（不区分大小写）。（聚合版 `v12` 中网易云、QQ 音乐与本地音乐由宿主保留/内置统筹；若需发布自定义兼容版 QQ 音源可使用 `plugin.json` 或独立数据源 ID。）插件代码调用 `cloudy.sources.register` 时，其 `descriptor.id` 必须在 `contributes.sources` 中预先声明。
  - `lyrics[]`：`{ id, name }`，用于静态声明外置歌词源。
  - `importers[]`：`{ id, name, patterns? }`，用于静态声明链接/歌单导入器。
  - `backdrops[]`：`{ id, name, description?, targets?: ("home"|"nowplaying")[] }`，用于静态声明可作用于首页或播放页的自定义动态背景场景（`targets` 仅允许 `"home"` / `"nowplaying"`，ID 不可重复）。
- **`configSchema`**：插件的声明式设置表单，详见下文「插件设置（`configSchema` 与 `settings`）」。

---

### 方式二：兼容音源清单 `plugin.json`（`cloudy api: 1` / `mygo-music`）

```json
{
  "id": "example",
  "name": "示例音源",
  "version": "1.0.0",
  "description": "兼容 Cloudy 1.5.5 与 Cloudy Multi 聚合版的音源插件",
  "author": "Developer",
  "main": "index.js",
  "icon": "icon.png",
  "playback": "stream",
  "minAppVersion": "1.5.5",
  "permissions": {
    "network": ["api.example.com", "*.cdn.example.com"],
    "process": []
  },
  "requestHeaders": [
    {
      "hosts": ["*.cdn.example.com", "{setting:server}"],
      "kinds": ["image", "audio"],
      "headers": {
        "Referer": "https://example.com/",
        "Cookie": "session={storage:token}"
      }
    }
  ],
  "cloudy": {
    "api": 1,
    "minVersion": "1.5.5",
    "qualities": [
      { "id": "standard", "label": "标准" },
      { "id": "high", "label": "极高" },
      { "id": "lossless", "label": "无损" }
    ],
    "extensions": {
      "library": 1,
      "songInfo": 1
    },
    "services": ["secrets", "emit"]
  },
  "settings": [
    {
      "key": "cookie",
      "label": "账号 Cookie",
      "help": "留空仅使用访客接口",
      "type": "password",
      "page": "sources"
    }
  ],
  "navigation": [
    { "title": "发现", "builtin": "home", "icon": "home" },
    { "title": "排行榜", "page": "charts", "icon": "chart" }
  ]
}
```

#### 清单字段说明（`plugin.json`）

- **`id`** / **`name`** / **`version`**：插件唯一标识（不得为 `local`，首字符不得为 `.`/`_`/`-`，尾字符不得为 `.`；`netease` 仅官方带 `claims: "netease"` 签名包可认领；完整 `sourceplugin` 通道允许如 `qq`、`lx` 的短 ID，`v12` `ParseMyGoManifest` 现已改用 `mygoIDRegexp` 支持 `2~64` 字符，如 `qq`、`lx`，而 `manifest.json` 仍严格要求 `idRegexp` 的 `3~64` 字符且首尾为字母/数字）、显示名与版本号。
- **`main`**：入口文件（默认 `index.js`；支持 `.ts` TypeScript，宿主通过 MoeJS 自动编译），以 ES 模块方式执行。
- **`icon`**：正方形 PNG/JPEG/WebP 图标文件路径（建议边长至少 `120px`）。
- **`playback`**：默认 `"stream"`（由宿主解码播放器加载插件返回的 URL 与请求头）。若填 `"remote"`，宿主会屏蔽常规 `stream` 导出挂载。
- **`minAppVersion`**：最低兼容的 Cloudy 应用版本，宿主低于此版本时拒绝安装或加载。
- **`permissions`**：
  - `network`：`fetch` 允许访问的域名列表（`*.example.com` 匹配子域，`"*"` 放行目标主机）。在完整 `sourceplugin` 通道中，使用显式地址或 `{setting:server}` 的合法插件（如局域网 NAS 音源）可连接对应主机，且拥有已授权 `process` 权限的插件会自动附带放行 `127.0.0.1` 与 `localhost`；而在 `v12` 与轻量 `MyGoRuntime` 通道中，网络出口经过 `safeDialContext`，默认拦截私网、环回及重绑定地址。
  - `process`：允许 `host.spawn` 启动的程序名（从 `PATH` 查找）或相对插件目录/绝对路径（支持通配符如 `"bin/helper-*"` 或 `true`/`["*"]`）。**首次使用前必须在界面经用户显式同意授权**（记录二进制摘要到 `granted.json`），文件变更后需重新授权。
- **`requestHeaders`**：为图片（封面 `image`）或音频流（`audio`）自动注入宿主发包请求头，使封面与播放流请求无需每次经过 JS：
  - `hosts`：目标域名列表，必须在 `permissions.network` 覆盖范围内，且不得为 `*`；在 `sourceplugin` 中 `*.example.com` 仅匹配子域（不包含根域 `example.com`）。支持写入 `{setting:key}` 动态引用插件配置中的主机地址（如飞牛 NAS 插件中的 `{setting:server}`）。
  - `kinds`：**可选**；仅允许 `"image"` 或 `"audio"`（省略或留空时默认同时作用于两者，填入非法值将在加载清单时被拒绝）。
  - `headers`：键值字典（禁止设置 `Host` 与 `Content-Length`），支持通过 `{storage:key}` 或 `{setting:key}` 占位符动态拼接字段（如 `Cookie: music-token={storage:token}`；若某条 header 引用的值为空，仅跳过该 header，不覆盖业务显式设置的同名头）。
- **`cloudy`**：Cloudy 扩展声明块：
  - `api`：当前兼容契约固定为 `1`（大于 `1` 时宿主会安全拒绝加载）。
  - `minVersion`：所需最低 Cloudy 版本语义。
  - `qualities`：插件支持的音质档位（如 `standard` / `high` / `lossless` / `hires`），未填时默认 `standard`、`high`、`lossless`。
  - `extensions`：按能力分组声明需要开启的 Cloudy 扩展组（值设为 `1`，详见下文「兼容扩展分组：`Cloudy` 的扩展」）。
  - `services`：申请开启的宿主服务列表：`secrets`、`files`、`playerState`、`audioClip`、`fingerprintNCM1`、`upload`、`emit`。
  - `claims`：保留字段（如 `"netease"`），仅在通过官方发布公钥完整验签的压缩包中有效；第三方包声明此字段将被拒绝加载。
- **`navigation`**：向侧栏/页面注册导航项：
  - `title`：标题；`icon`：宿主图标名（`home`、`note`、`album`、`artist`、`playlist`、`radio`、`podcast`、`chart`、`calendar`、`heart`、`search`、`star`）。
  - `builtin`：绑定内置页（`home`、`liked`、`savedAlbums`、`stations`、`shows`，若插件未实现对应能力则自动隐藏）；或 `page`：点击后调用插件导出的 `browse({ page })`（仅完整 `sourceplugin` 通道支持）。

---

### 插件设置（`configSchema` 与 `settings`）

#### 1. 标准扩展 `manifest.json` 的 `configSchema`

宿主自动在「设置 → 插件」为每个已安装扩展渲染设置表单，变更立即持久化并通过 `cloudy.config.onChange` 通知插件运行时：

| `type` 值 | UI 控件 | JS 读取返回值类型 | 说明 |
| :--- | :--- | :--- | :--- |
| `boolean` | 开关（Switch） | `boolean` | 支持 `default` 布尔默认值 |
| `string` | 单行文本输入框 | `string` | 支持 `placeholder` 占位提示 |
| `number` | 数字输入（文本解析） | `number` | 支持数字校验与默认数值 |
| `select` | 下拉选择器 | `string` | 必须提供非空 `options: [{ value, label }]` |
| `secret` | 掩码密码框 | `string` | 用于在设置 UI 中填写轻量配置密钥（**敏感会话凭据仍应通过 `cloudy.secrets` 加密存储**） |
| `action` | 操作按钮 | — | 支持 `button` 自定义按钮文案，触发插件配置的动作回调 |
| `file` | 文件选择按钮 | `string` | 支持 `accept` 扩展名过滤，交由宿主读取 UTF-8 文本文件 |

#### 2. 兼容音源 `plugin.json` 的 `settings`（含聚合版 UI 增强）

`settings` 数组中每项均为 `{ key, label, help?, link?, type?, options?, page? }`，所有读取和写入值**统一为字符串**（`boolean` 写入 `"true"`/`"false"`，`select` 写入选项 `value`）：

| `type` 值 | 原版 Cloudy 行为 | Cloudy Multi 聚合版行为 | 说明与降级建议 |
| :--- | :--- | :--- | :--- |
| `text`（默认） | 文本框 | 文本框 | 失焦/回车保存，触发 `setSetting({ key, value })` |
| `password` | 掩码输入框 | 掩码输入框 | 常用于 Cookie、Token、NAS 密码手动粘贴 |
| `boolean` | 开关 | 开关（`key === "webLogin"` 时在通用表单自动隐藏，改由插件卡原生登录按钮控制） | 插件可通过在 `setSetting` 中抛出错误 / reject Promise 阻止保存（仅返回值不会阻止） |
| `select` | 下拉框 | 下拉框 | `options: [{ value, label }]` |
| **`file`（`A5` / 聚合版）** | 原生 OS 文件选择器（仅传递 `{ name, content }`，不暴露真实路径） | **渲染原生 OS 文件选择按钮**（过滤扩展名、限制最大 **`4 MiB`**），UTF-8 校验并去除 BOM 后传 `{ key, value: name, file: { name, content } }` 给 `setSetting` | 适合洛雪 `.js`/`.json` 等脚本导入。兼容层同时兼容直接传入 JSON 字符串或纯文本。 |
| **`action`（`A5`）** | 操作按钮 | 渲染操作按钮，点击调用插件导出的 `action({ key })` 并展示返回提示文本 | 适合测速、刷新、重新扫描、清除凭据等操作 |

**聚合版 `settings` 扩展特性与字段**：

- **`link`**：外链按钮文案为「去获取」，点击调用系统浏览器打开文档或开放平台取 Cookie 地址。
- **`page`**：控制设置项合并到宿主的哪一页：原版支持 `playback`、`nowPlaying`、`lyrics`、`appearance`、`home`、`storage`、`shortcuts`；**Cloudy Multi 聚合版额外支持 `page: "sources"`**，可将该音源设置分组直接渲染在「**设置 → 音源管理**」对应插件卡片下（在不支持 `"sources"` 的原版宿主机中，未命中的 `page` 会自动回落到「设置 → 插件」该插件自己的详情页，安全无副作用）。
- **原生登录态卡片、统一登录中心与动态域名授权（`v1.20.0`）**：
  - 对于实现了 `account` / `signIn` / `signOut` 的兼容插件，Cloudy Multi 会在插件页详情与「音源管理」自动读取并显示账号头像、昵称，并在统一登录窗口渲染 `cloudy.signInMethods`（`{ id, label }`）声明的多种登录方式（支持 `qr` 文本二维码、`qrImage` 图片二维码、网页登录会话隔离、切换/刷新即时取消上一轮请求与登录成功头像飞入动效）。
  - **QQ 音乐增强**：统一登录窗口自动前置原生 **`QQ 扫码`** 页签（`QQ 扫码` / `微信扫码` / `网页登录`），并与 `v12` 插件及音源管理页双向同步登录/退出态。
  - **动态域名授权（`A5`）**：`permissions.network` 与 `requestHeaders[].hosts` 支持 `{setting:key}` 引用用户填写的服务器地址（如飞牛 NAS）；当某插件所有动态域名均未填写或返回配置缺失错误（`ErrSetup`）时，宿主自动将其跳过并发回退池、聚合搜索池与搜索顶部标签页，保存配置后自动恢复。
  - **`extra` 回传与宽容解码（`A3`）**：播放、歌词、喜欢、歌单增删、下载完整回传 `extra`；`mygo_compat` 兼容将字符串、数字与布尔类型的 `extra` 字段归一化为 `map[string]string`。
  - **彩色会员标签（`A11`）**：支持 `MemberPlan`（`{ id?, name, level?, color?, expires? }`）与 `Quality.needs`（`{ label, name?, color?, plans? }`），仅作彩色徽标展示，不硬锁高音质档位。
  - **仓库内置范例说明**：`cloudy-local/plugins/upstream-compat/` 中 QQ/酷狗/波点/飞牛/B 站 5 款插件均已重写设置页；波点 `v1.1.1` 移除 `audition` 试听回退避免循环试听，QQ `v1.1.1` 补齐 `hires`（`AI00`）档位。

---

### 数据、权限与安全隔离

#### 1. 标准扩展 `manifest.json` 的 19 项声明式权限

| 分组 | 权限 ID | 风险级 | 引入版本 | 允许访问的能力范围 |
| :--- | :--- | :--- | :--- | :--- |
| `network` | `network:http` | high | `1.0` | `cloudy.http.request`，受 `allowedHosts` 白名单、SSRF/私网拦截、4 MiB 响应体上限控制 |
| `content` | `source:register` | medium | `1.0` | `cloudy.sources.register`，向聚合搜索、播放流解析与音源管理注册音源（须匹配 `contributes.sources`） |
| `content` | `lyrics:register` | medium | `1.1` | `cloudy.lyrics.registerProvider`，参与多源歌词与逐字歌词匹配 |
| `content` | `importer:register` | medium | `1.1` | `cloudy.importers.register`，向链接导入解析管道注册导入器 |
| `account` | `auth:register` | high | `1.1` | `cloudy.auth.register`，提供外部音源扫码 / Cookie 登录与退出流程 |
| `data` | `storage:local` | medium | `1.0` | `cloudy.storage.*`，读写隔离的 `<dataDir>/<pluginID>.json`（上限 512 键，单值 64 KiB） |
| `data` | `secrets:local` | high | `1.0` | `cloudy.secrets.*`，读写按插件隔离加密存储（`.secrets.bin`，Windows 桌面端为 DPAPI，非 Windows/移动端为基于主机名与插件 ID 派生的 AES-256-GCM，上限 128 键，单值 16 KiB） |
| `runtime` | `events:subscribe` | low | `1.0` | `cloudy.events.{on,emit}`（禁止发送 `plugin:*` 保留宿主事件，每个插件最多 32 个活跃订阅，递归深度上限 8） |
| `player` | `player:read` | low | `1.0` | `cloudy.player.{getCurrentTrack,getState,getQueue,getVolume,getPlayMode,getLyrics,onTrackChange,onStateChange,onQueueChange}` |
| `player` | `player:control` | high | `1.2` | `cloudy.player.{play,pause,togglePlay,next,prev,seek,setVolume,setShuffle,cycleRepeat,jumpTo,playTracks,addToQueue}` |
| `library` | `library:read` | medium | `1.2` | `cloudy.library.{getPlaylists,getLocalPlaylists,getLocalPlaylistTracks,getRecentTracks,isLiked}` |
| `library` | `library:write` | high | `1.2` | `cloudy.library.{createLocalPlaylist,addToLocalPlaylist,removeFromLocalPlaylist,deleteLocalPlaylist}` |
| `content` | `catalog:read` | medium | `1.2` | `cloudy.catalog.{getSources,search,resolveTrack}` |
| `ui` | `ui:notify` | medium | `1.2` | `cloudy.ui.toast` |
| `ui` | `ui:navigate` | medium | `1.2` | `cloudy.ui.{getRoute,navigate,setNowPlaying}` |
| `ui` | `ui:commands` | medium | `1.2` | `cloudy.ui.{registerCommand,registerTrackAction}`（各自每插件上限 16 个） |
| `settings` | `settings:read` | low | `1.2` | `cloudy.settings.getSnapshot`（只读快照，无法修改宿主设置） |
| `ui` | `ui:backdrop` | medium | `1.3` | `cloudy.ui.{setBackdrop,clearBackdrop}`（受控 GPU Shader、图片/GIF 或视频壁纸背景，停用/卸载自动清理恢复默认） |
| `data` | `fs:media.read` | medium | `1.3` | `cloudy.fs.scanWorkshop` / `cloudy.fs.scanLocalMedia`（仅限只读扫描用户在插件设置中显式授权的目录及 `project.json` / 白名单媒体文件） |

> [!IMPORTANT]
> **权限模型边界与用户控制说明**：宿主会在插件安装预览与详情页完整展示权限清单、风险级别与允许访问域名，但**当前不支持在不卸载/不修改清单的情况下对已启用插件逐项勾选撤销单一权限**。用户可通过以下控制权保障自身安全：
> - 一键停用或卸载插件（停用立即销毁 VM 与所有定时器/注册项/事件监听）；
> - 通过「**清除数据**」彻底销毁该插件在本地的存储 JSON、加密凭据（`.secrets.bin` / 系统钥匙串条目）、内存缓存与配置项；
> - `plugin.json` 中使用 `process` 启动本地子进程必须在 UI 中单独确认，卸载或重装不同来源仓库时自动清空原仓库关联的设置、存储、进程授权与凭据命名空间（基于仓库来源哈希隔离）。

---

## 调用

### 运行隔离、超时预算与熔断策略

| 维度 | 标准扩展（Goja `Runtime`） | 兼容音源（MoeJS `sourceplugin`） |
| :--- | :--- | :--- |
| **调用执行模型** | 独立 goroutine 事件循环，单插件所有调用与事件异步回调排队顺序执行 | 异步 ES 模块事件循环；读请求限制最大 **`4`** 并发槽位（`slots`），写操作串行队列；相同参数自动 singleflight 去重 |
| **默认超时与取消** | 默认 `12s` 单次调用超时（可由上下文缩短），超时自动注入中断并向 `AbortController` 触发取消；停用时强制 `Close()` 清理 `DisposableBag` | 按接口区分预算：`stream`（当前播放 `6s` / 后台预取 `4s`）、`lyrics`/`cover`（5s）、`radio.fm`（8s）、`together.*`（3s）、`download.stream`（10s）；此外每 `3s` 探测一次事件循环是否被 JS 同步死循环卡死 |
| **内存与故障保护** | **熔断隔离**：连续 **`3`** 次非业务异常（超时、未捕获异常、Runtime panic 等）自动标记为 `quarantined` 并销毁挂载；业务结构化错误（如 `AUTH_REQUIRED`、`RATE_LIMITED`）不计入熔断 | MoeJS 强制 `256 MiB` 单运行时内存上限；超时或死循环立即中断并自动重启 VM 实例 |
| **账户切换安全** | 登录态由插件自身通过 `cloudy.secrets` 与 `cloudy.auth` 事件通知管理 | 登录与退出登录共享互斥并使此前飞行中的同源账户请求上下文立即作废（`accountGen` 递增），防止账号切换串台 |

---

### 方式一：标准扩展导出与注册契约（`manifest.json` · `cloudy.*`）

#### 1. 模块生命周期钩子（`module.exports` / `exports.*`）

插件通过 CommonJS `module.exports`（或 `exports.onEnable = ...`）导出异步/同步生命周期函数；入参 `ctx` 为 `{ pluginId, version, subscriptions }`：

- **`onLoad(ctx)`**：模块载入且权限就绪后调用，适合初始化轻量状态；返回 Promise 将等待其 settle（限时 `12s`）。
- **`onEnable(ctx)`**：插件激活时调用（如 `onStartup` 或命中 `onSearch` / `onSource:<id>` 时），**所有 `register*` 注册建议在此处完成**，并将返回的 `Disposable` 推入 `ctx.subscriptions.push(disp)` 以便停用时自动释放。
- **`onDisable()`**：插件停用或重载前调用，随后宿主会自动清理 `DisposableBag`、定时器、事件订阅与缓存。
- **`onUnload()`**：实例销毁前调用（同步/限时清理）。

#### 2. 音源适配器：`cloudy.sources.register(descriptor, adapter)`

`descriptor` 须为 `{ id, name, label?, detail?, qualities?, capabilities? }`（`id` 必须在 `manifest.json` 的 `contributes.sources` 中已声明）：

| 方法名 | 入参 | 返回值（支持同步或 Promise） | 触发时机与说明 |
| :--- | :--- | :--- | :--- |
| `search` | `(query, kind, limit, offset?)` | `TrackItem[]` 或 `{ items, total?, hasMore? }` | **必填**。`kind` 为 `"song"` \| `"album"` \| `"artist"` \| `"playlist"` |
| `getStream` | `(track, quality)` | `{ url, format?, quality?, bitrate?, size?, expiresAt?, isPreview?, headers? }` | **必填**。`track` 含 `id, source, name, artists, album, durationMs, cover, extra`；`quality` 为 `standard`/`high`/`lossless`/`hires` |
| `getLyrics` | `(track)` | `{ lrc?, trans?, krc?, lines? }` 或 `null` | 可选。支持直接返回原始 KRC/Base64 KRC、标准 LRC+翻译，或结构化 `lines`（详见下文「规则 → 音质档位、封面占位与歌词规则」） |
| `getUserPlaylists` | 无 | `PlaylistItem[]` | 可选。`{ id, name, cover?, count?, owner? }` |
| `getPlaylistTracks` | `(playlist)` | `TrackItem[]` | 可选。获取指定歌单曲目列表 |
| `getCharts` | 无 | `PlaylistItem[]` | 可选。获取榜单目录 |
| `getDailySongs` | 无 | `TrackItem[]` 或 `{ items, total? }` | 可选。扩展源每日推荐歌曲 |
| `getArtistSongs` | `(artistId, limit, offset)` | `TrackItem[]` 或 `{ items, total? }` | 可选。获取歌手热门/全部歌曲 |
| `getAlbumTracks` | `(albumId)` | `TrackItem[]` 或 `{ items, total? }` | 可选。获取专辑曲目列表 |
| `getComments` | `(track, offset, limit)` | `CommentItem[]` 或 `{ items, total? }` | 可选。`{ id, user?, avatar?, content, time?, likedCount? }` |

> [!TIP]
> 在聚合搜索与桥接层（[source_bridge.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/source_bridge.go)）中，若 `getLyrics` 返回的 `krc` 字符串不以 `[` 开头，宿主会自动执行 KRC 解密并解析逐字时间轴；如果返回 `lines`，则按 `atMs`、`text`、`trans`、`roma` 与 `words: [{ atMs, durationMs?, text }]` 构造逐字歌词。

#### 3. 外置歌词、链接导入、认证与交互扩展注册

| 注册 API | 所需权限 | Descriptor | 适配器接口（方法与返回） |
| :--- | :--- | :--- | :--- |
| `cloudy.lyrics.registerProvider` | `lyrics:register` | `{ id, name? }` | `getLyrics({ id, qqMid?, name, artists, durationMs }) => LyricResult \| null` |
| `cloudy.importers.register` | `importer:register` | `{ id, name, patterns? }` | `canHandle?(rawInput) => boolean`；`resolve(rawInput) => { matched, source?, sourceLabel?, playlistId?, name?, cover?, tracks } \| null` |
| `cloudy.auth.register(sourceId, adapter)` | `auth:register` | 对应数据源 `sourceId` | `getStatus() => { loggedIn, accountName?, avatarUrl?, supportsCookie?, supportsQr?, error? }`、`setCookie?(raw)`、`startQrLogin?() => { url, ticket, pollIntervalMs? }`、`pollQrLogin?(ticket) => { done, status?, accountName?, avatarUrl?, message? }`、`logout?()` |
| `cloudy.ui.registerCommand` | `ui:commands` | `{ id, title, description? }` | `handler: () => any \| Promise<any>`（注册到设置页扩展命令；单插件上限 `16` 条） |
| `cloudy.ui.registerTrackAction` | `ui:commands` | `{ id, label }` | `handler: (track: HostTrack) => any \| Promise<any>`（注入曲目更多/右键菜单；单插件上限 `16` 条） |

#### 4. 受控动态背景与工坊/本地媒体扫描（API v1.3）

- **`cloudy.ui.setBackdrop(spec)` / `cloudy.ui.clearBackdrop(id?)`**（需 `ui:backdrop` 权限；返回 `{ dispose() }`，停用/卸载/崩溃时宿主自动调用 `ClearPluginBackdrops` 恢复默认背景）：
  - `spec` 字段：`{ id, targets: ("home"|"nowplaying")[], kind: "shader"|"image"|"video", path?, previewPath?, shaderSource?, opacity?, dim?, fps?, fit?, pauseWhenAudioPaused? }`。
  - 安全与配额钳制：`opacity` 钳制至 `[0.05, 1.0]`（默认 `0.85`）、`dim` `[0.0, 0.9]`（默认 `0.2`）、`fps` `[1, 120]`（插件指定视频帧率上限，省略或传 0 时默认 24）、`fit` 仅限 `"cover" | "contain"`（默认 `"cover"`）；`shaderSource` 上限 **`32 KiB`**，接入时由宿主调用 `shader.Compile` 预编译校验，渲染时传入只读 Uniform：`Time`、`Bass`、`Deep`、`Fog`。
  - 媒体格式与解码回退顺序：
    - `image` 支持 `.jpg/.jpeg/.jfif/.png/.webp/.gif/.bmp/.tif/.tiff`（含多帧 GIF；宿主已内置 `golang.org/x/image/bmp` 与 `tiff` 解码器，静态图下采样上限 `1920×1080`）。
    - `video` 支持 `.mp4/.m4v/.webm/.mkv/.mov/.avi/.wmv/.gif`。播放优先级：**1. Windows D3D11/DXGI 三缓冲共享纹理零拷贝硬解**（按屏幕比例 1:1 缩放、硬上限 `4096` / `30fps`、EOF `Flush` 与时间戳重锚定）→ **2. FFmpeg**（前置插件 `cloudy.media.ffmpeg` / exe 同目录 / 系统 `PATH`，隐藏子进程窗口）→ **3. CPU Media Foundation** → **4. `previewPath` 预览图/GIF 回退**。
    - 插件详情页预览图：当视频项 `previewPath` 为空时，宿主自动提取**首帧**作为缩略图（优先原生 Windows Media Foundation，失败且存在 FFmpeg 时回退提取 PNG，并发上限 `2`、`640×480` 等比缩放；失败则显示「暂无预览」）。
- **`cloudy.fs.scanWorkshop(rootDir)`**（需 `fs:media.read` 权限）：
  - 严格限定在宿主 `MediaFS.AllowedRoots(pluginId)` 返回的授权目录（包括插件自身目录及宿主为该插件配置的 `workshopDir` / `mediaDir`）内只读扫描。扫描会识别根目录下的单个项目、常见 Steam Wallpaper Engine 目录，以及普通目录内最多两层的项目目录；最多遍历 `4,000` 个目录项、返回 `500` 个项目，每个 `project.json` 最大 `1 MiB`。拒绝任何路径越界，媒体路径只允许落在项目目录内。
  - 返回 `WorkshopItem[]`（`{ id, title, type, dir, filePath?, previewPath?, scenePkgPath?, hasScenePkg?, sceneMediaKind?, sceneWidth?, sceneHeight?, tags? }`）。当前实现只对可直接播放的媒体识别 `filePath`，并对场景包报告 `scenePkgPath` / `hasScenePkg`；`sceneMediaKind`、`sceneWidth`、`sceneHeight` 是预留字段，当前可能省略。对 `.pkg` / `.pak` 文件额外校验偏移 `0` 或 `4` 处的 **`^PKGV[0-9]{4}$`** 签名特征，拒收无关包文件。
- **`cloudy.fs.scanLocalMedia(path)`**（需 `fs:media.read` 权限）：
  - 在 `AllowedRoots` 授权范围内只读扫描**单个媒体文件或普通目录**（无需 `project.json`），支持上述全部白名单图片与视频扩展名。
  - 目录扫描上限：深度 `3` 层、最多遍历 `4,000` 个目录、最多返回 `500` 个条目；自动跳过符号链接与隐藏目录（`.` 开头），并**自动跳过已包含 `project.json` 的工坊目录**，便于与 `scanWorkshop` 组合去重使用。
  - 返回 `WorkshopItem[]`，其中 `id` 为 `"local:<相对路径>"`（使用 `/` 分隔），静态图片默认 `previewPath = filePath`，视频默认 `previewPath = ""`（交由宿主首帧提取）。
- **官方示例与社区包**：
  - [aurora-backdrop](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/examples/aurora-backdrop/index.js)：最小 GPU Shader 极光动态背景示例。
  - [wallpaper-engine-backdrop](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/examples/wallpaper-engine-backdrop/index.js)：Wallpaper Engine 创意工坊壁纸本地索引基础示例。
  - [community.wallpaper-engine v1.4.0](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/upstream-compat/dist/community.wallpaper-engine/manifest.json)：同时支持 `workshopDir` 与可选 `mediaDir`（单文件/普通目录自动走 `scanLocalMedia` 并按规范化路径去重）；宿主插件详情页也会同步扫描两个目录并展示首帧缩略图。

---

### 方式二：兼容音源导出契约（`plugin.json`）

#### 每个音源都做的事（核心导出）

下列函数通过 ESM `export` 导出。每个函数**只接收一个参数对象**（附带不可枚举的 `signal: AbortSignal`），所有输入输出结构遵循 [music.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/music/music.go) 与 [sourceplugin/source.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/source.go) 的 JSON 字段命名：

> [!NOTE]
> 以下方法均由完整 `sourceplugin` 运行时支持；若插件作为回退加载进 `v12` 轻量 `MyGoRuntime`，当前仅桥接 `search`、`stream`、`lyrics`、`playlists`、`playlist` 五个基础导出。

| 导出函数名 | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `search` | `{ query, kind, limit, offset }` | `SearchResult` (`{ tracks?, albums?, artists?, playlists?, shows?, users?, more?, total? }`) | `kind` 为 `tracks`、`albums`、`artists`、`playlists`、`shows`、`users`；只填充请求的列表即可 |
| `stream` | `{ id, quality }` | `Stream` (`{ url, type, quality?, bitRate?, size?, md5?, peak?, gain?, headers? }`) | 获取音频播放流地址；与 `requestHeaders` (`audio`) 自动补全请求头 |
| `lyrics` | `{ id }` | `Lyrics` (`{ lrc?, translation?, roman?, lines? }`) | `lines` 支持毫秒时间戳与逐字 `words: [{ start, end, text }]` |
| `suggest` | `{ query }` | `string[]` | 搜索联想词建议 |
| `playlists` | `{}` | `Playlist[]` | 当前账号自己的与收藏的歌单列表 |
| `playlist` | `{ id }` | `Playlist`（含 `tracks` 或 `trackIds`） | 歌单详情与曲目 |
| `album` | `{ id }` | `{ album, tracks? }` | 专辑信息与曲目页 |
| `artist` | `{ id }` | `{ artist, tracks?, albums? }` | 歌手信息、热门单曲与专辑页 |
| `account` | `{}` | `Account` (`{ id, name, imageUrl?, page? }`) | 查询当前登录账号（未登录应返回 `{}` 或抛出 `signIn`） |
| `signIn` | `{}` | `Account` | 发起登录。可通过 `host.signInPrompt` 推送二维码/状态文字，或使用 `host.webSignIn` / `host.waitForRedirect` |
| `signOut` | `{}` | 无 | 退出登录并清理保存在 `host.secrets` / `host.storage` 的会话信息 |
| `liked` | `{ offset }` | `Page` (`{ tracks, more?, total? }`) | 喜欢的音乐分页列表 |
| `recent` | `{}` | `Track[]` | 最近播放单曲记录 |
| `isLiked` | `{ ids }` | `Record<string, boolean>` | 批量查询指定 `id` 是否在喜欢列表 |
| `like` | `{ id, on }` | 无 | 喜欢 / 取消喜欢单曲 |
| `likeEpisode` | `{ id, on }` | 无 | 喜欢 / 取消喜欢播客单集 |
| `createPlaylist` | `{ name }` | `Playlist` | 新建个人歌单 |
| `renamePlaylist` | `{ id, name }` | 无 | 重命名歌单 |
| `deletePlaylist` | `{ id }` | 无 | 删除歌单 |
| `addToPlaylist` | `{ id, trackIds }` | 无 | 添加曲目到歌单 |
| `removeFromPlaylist` | `{ id, trackIds }` | 无 | 从歌单移除曲目 |
| `savePlaylist` | `{ id, on }` | 无 | 收藏 / 取消收藏歌单 |
| `followArtist` | `{ id, on }` | 无 | 关注 / 取消关注歌手 |
| `saveAlbum` | `{ id, on }` | 无 | 收藏 / 取消收藏专辑 |
| `savedAlbums` | `{ offset }` | `{ albums, more? }` | 已收藏专辑分页 |
| `shows` | `{}` | `Show[]` | 已订阅播客电台节目列表 |
| `show` | `{ id, offset }` | `{ show, episodes, more? }` | 播客节目详情与单集分页 |
| `subscribeShow` | `{ id, on }` | 无 | 订阅 / 取消订阅播客节目 |
| `stations` | `{}` | `Station[]` | 无线电台列表 |
| `stationNext` | `{ id }` | `Track[]` | 获取电台下一批推荐曲目 |
| `comments` | `{ trackId, offset }` | `{ comments, total?, more?, hot? }` | 歌曲/节目评论页（含热评） |
| `likeComment` | `{ trackId, commentId, on }` | 无 | 点赞 / 取消点赞评论 |
| `postComment` | `{ trackId, text }` | `Comment` | 发表评论 |
| `played` | `{ id }` | 无 | 上报单曲播放完成/计数 |
| `setSetting` | `{ key, value }` | 无 | 用户修改设置项前校验（抛出错误可拒绝保存新值） |
| `home` | `{}` | `Browse` (`{ title?, subtitle?, imageUrl?, description?, sections? }`) | 个性化浏览首页 |
| `browse` | `{ page }` | `Browse` | 二级浏览页面（搭配 `navigation[].page`、`account.page` 等使用） |
| `movePlaylistTrack` | `{ id, from, to }` | 无 | 调整歌单内部曲目排序 |

---

#### 兼容扩展分组：`Cloudy` 的扩展（`cloudy.extensions`）

在 `plugin.json` 的 `cloudy.extensions` 声明对应分组 `"group": 1` 后，模块导出的嵌套对象 `export const cloudy = { ... }`（或同名命名导出对象）中的对应方法才会被激活并暴露给宿主：

##### `membership`
| 方法 (`cloudy.membership.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `importCookie` | `{ text }` | `Account` | 解析导入原始 Cookie 字符串登录并返回账号 |
| `memberships` | `{}` | `MemberPlan[]` | 查询账号当前权益 / VIP 套餐信息 |

##### `discover`
| 方法 (`cloudy.discover.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `daily` | `{}` | `Track[]` | 每日推荐歌曲 |
| `dislike` | `{ id }` | `Track` | 标记日推不感兴趣并返回替补推荐歌曲 |
| `historyDates` | `{}` | `HistoryDays` | 可查看的历史日推日期列表 |
| `historyDaily` | `{ date }` | `Track[]` | 指定日期的历史日推歌曲 |
| `styles` | `{}` | `StyleCategory[]` | 曲风分类列表 |
| `styleDaily` | `{}` | `StyleSongs` | 基于曲风偏好的每日推荐 |
| `saveStyleTags` | `{ category, tags }` | 无 | 保存用户选定的曲风偏好标签 |
| `featured` | `{ limit }` | `Playlist[]` | 精选歌单 |
| `recommended` | `{}` | `Playlist[]` | 个性化推荐歌单 |
| `charts` | `{}` | `Playlist[]` | 排行榜列表 |
| `category` | `{ category, limit }` | `Playlist[]` | 分类歌单列表 |
| `highQuality` | `{ limit }` | `Playlist[]` | 精品歌单列表 |
| `suggestions` | `{ query }` | `Suggestions` | 结构化搜索多类型建议 |

##### `radio`
| 方法 (`cloudy.radio.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `fm` | `{ mode }` | `Track[]` | 获取私人漫游 / FM 队列 |
| `trash` | `{ id }` | 无 | 从 FM 永久移入垃圾桶 |
| `heartMode` | `{ song, start, playlist }` | `Track[]` | 开启心动模式推荐序列 |

##### `library`
| 方法 (`cloudy.library.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `userPlaylists` | `{ user }` | `{ made: Playlist[], saved: Playlist[] }` | 查询指定用户的创建与收藏歌单 |
| `summary` | `{ id }` | `Playlist` | 歌单摘要信息 |
| `moveTracks` | `{ playlist, ids, before }` | `string[]` | 批量移动曲目位置（置于 `before` ID 之前） |
| `likedIds` | `{ user }` | `string[]` | 获取指定用户的喜欢单曲 ID 全集 |
| `details` | `{ ids }` | `Track[]` | 批量补充曲目完整元数据（常搭配 `Playlist.trackIds`） |
| `artistSongs` | `{ id, limit, offset }` | `Page` | 歌手全量单曲分页 |
| `artistAlbums` | `{ id, limit, offset }` | `AlbumList` | 歌手专辑分页 |
| `followedArtists` | `{}` | `Artist[]` | 已关注的歌手列表 |

##### `threads`
| 方法 (`cloudy.threads.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `comments` | `{ thread, offset, limit }` | `CommentPage` | 按资源 Thread ID 获取评论列表（歌曲/专辑/歌单等） |
| `post` | `{ thread, text }` | `Comment` | 发表评论到指定 Thread |
| `delete` | `{ thread, id }` | 无 | 删除自己发表的评论 |
| `like` | `{ thread, id, on }` | 无 | 点赞 / 取消点赞评论 |
| `counts` | `{ thread }` | `Counts` | 获取评论/转发等互动总数 |

##### `songInfo`
| 方法 (`cloudy.songInfo.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `choruses` | `{ ids }` | `Record<string, { start, end }>` | 批量查询歌曲副歌片段起止毫秒 |
| `wiki` | `{ id }` | `SongWiki` | 歌曲百科（制作人员、发行时间、流派、相似歌曲、音色特征 `features` 等） |
| `tags` | `{ id }` | `{ genres: string[], moods: string[] }` | 歌曲流派与情绪标签 |
| `redCount` | `{ id }` | `{ count, description? }` | 红心/热评数量与展示文案 |
| `artistIntro` | `{ id }` | `{ brief?, sections? }` | 歌手详尽生平与分段介绍 |

##### `podcasts`
| 方法 (`cloudy.podcasts.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `recommended` | `{}` | `Show[]` | 推荐播客节目 |
| `hot` | `{ limit, offset }` | `{ shows: Show[], more: boolean }` | 热门播客分页 |
| `created` | `{ user }` | `Show[]` | 用户创建的播客节目 |
| `liked` | `{ episodes }` | `Record<string, boolean>` | 批量检查单集喜欢状态 |
| `episodes` | `{ show, limit, offset }` | `Page` | 节目单集分页 |

##### `social`
| 方法 (`cloudy.social.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `user` | `{ id }` | `User` | 获取用户信息主页摘要 |
| `events` | `{ user, limit, before }` | `EventPage` | 获取用户动态流（`before` 传毫秒时间戳） |
| `ranking` | `{ user }` | `Ranked[]` | 用户听歌排行 |
| `listenTotal` | `{ user }` | `{ songs, days }` | 累计听歌数量与天数 |
| `plays` | `{ limit }` | `Play[]` | 跨设备最近播放动态 |

##### `cloud`（个人云盘）
| 方法 (`cloudy.cloud.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `list` | `{}` | `CloudDrive` (`{ tracks?, files?, used, max }`) | 列出云盘曲目与用量 |
| `delete` | `{ ids }` | `string[]` | 删除云盘文件并返还已删文件 ID |
| `upload` | `{ file, meta }` | `string` (歌曲 ID) | 配合 `cloudy.services` 中的 `"upload"` 或 `"files"`；将用户选择的音频安全上传，禁止越权读写任意本地路径 |
| `lyrics` | `{ id }` | `Lyrics` | 读取云盘匹配或内置歌词 |

##### `scrobble` & `listening` & `download` & `recognize`
| 组别与方法 | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `cloudy.scrobble.start` | `{ play }` | 无 | 通知源端开始播放（`ScrobblePlay` 含 `track` 与来源上下文） |
| `cloudy.scrobble.end` | `{ play, seconds, ended }` | 无 | 播放结束或切歌时上报实听时长与是否完整播完 |
| `cloudy.listening.weekMinutes` | `{ start, current }` | `{ days: number[7], ok: boolean }` | 查询周度每日听歌分钟数 |
| `cloudy.listening.listens` | `{ cursor, size }` | `{ listens, next }` | 游标分页拉取听歌足迹 |
| `cloudy.download.stream` | `{ id, quality }` | `Stream` | 用于下载专用的高码率直链获取（享有独立 10s 超时预算） |
| `cloudy.recognize.match` | 见右侧说明 | `Recognized[]` (`{ track, start? }`) | 若声明了服务 `"fingerprintNCM1"`，宿主先离线提取指纹传入 `{ fingerprint, duration }`；否则传 `{ pcm, rate }` |

##### `messages`（私信）
| 方法 (`cloudy.messages.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `conversations` | `{ offset }` | `ConversationsPage` | 会话列表分页 |
| `history` | `{ user, before }` | `HistoryPage` | 私信历史消息（`before: 0` 取最新） |
| `send` | `{ user, message }` | 无 | 发送私信 |
| `read` | `{ user }` | 无 | 标记指定对话已读 |
| `stickerGroups` | `{}` | `StickerGroup[]` | 表情/贴纸分组 |
| `stickerPage` | `{ group, cursor }` | `StickerPage` | 贴纸列表分页 |
| `emoji` | `{}` | `SmallEmoji[]` | 小表情字典 |

##### `together`（一起听）
| 方法 (`cloudy.together.*`) | 参数 | 返回 | 说明 |
| :--- | :--- | :--- | :--- |
| `status` | `{}` | `RoomState` | 查询当前房间状态 |
| `create` | `{}` | `Room` | 创建一起听房间 |
| `parse` | `{ text }` | `Invitation` | 解析房间邀请口令/链接 |
| `link` | `{ room, inviter, song }` | `string` | 生成分享邀请链接 |
| `check` | `{ room }` | `RoomCheck` | 检查房间可达性 |
| `accept` | `{ room, inviter }` | `Room` | 接受并加入房间 |
| `invite` | `{ room, user }` | 无 | 向指定用户发出邀请 |
| `sync` | `{ room }` | `RoomSnapshot` | 同步房间播放列表与实时进度 |
| `heartbeat` | `{ room, song, playing, progress }` | `RoomBeat` | 心跳保活与状态广播 |
| `send` | `{ room, report }` | 无 | 发送播放操作同步事件 |
| `replace` | `{ room, list }` | 无 | 替换一起听公共列表 |
| `end` | `{ room }` | `RoomTotals` | 退出或结束房间并取得统计摘要 |

---

## 规则

### 1. ID 与保留标识规则

- `manifest.json` 的插件 ID 必须遵守 `^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`（3~64 字符，首尾为小写字母或数字）；`contributes.sources[].id` 须非空且不重复，`ValidateManifest` 禁止 `netease`、`qq`，`cloudy-plugin validate` 静态审计额外禁止 `local`（不区分大小写）。
- `plugin.json` 中除 `local` 被禁止外，非官方签名的包声明 `id: "netease"` 或设置 `cloudy.claims: "netease"` 将无法接管账号主源路线。

### 2. 错误代码契约

抛出错误或 Promise reject 时请附带清晰 `code`，宿主按标准分类呈现给用户并决定是否计入熔断：

#### 标准扩展错误码（`manifest.json` / Goja）

插件可以抛出普通对象或自定义 Error `{ code: "...", message: "...", retryAfterMs?: 3000 }`。除下列 `9` 个标准 `ErrorCode` 外，宿主还兼容易用 HTTP 数字状态码（`401` -> `AUTH_REQUIRED`、`403` -> `COPYRIGHT_RESTRICTED`、`404` -> `NOT_FOUND`/`ErrNotSupported`、`429` -> `RATE_LIMITED`）：

| 错误码 `code` | 宿主语义 | 是否触发熔断 |
| :--- | :--- | :--- |
| `AUTH_REQUIRED` | 映射 `ErrNeedLogin`，提示用户登录或续期凭据 | 否 |
| `COPYRIGHT_RESTRICTED` | 映射 `ErrNoPermission`，提示版权受限/VIP 专享 | 否 |
| `GEO_BLOCKED` | 映射 `ErrNoPermission`，提示地区受限 | 否 |
| `RATE_LIMITED` | 上游限流（可选传 `retryAfterMs`） | 否 |
| `NOT_FOUND` | 目标曲目或资源不存在 | 否 |
| `UPSTREAM_ERROR` | 上游服务异常或超时 | 否 |
| `INVALID_ARGUMENT` | 入参或配置无效（如未填写服务器地址） | 否 |
| `NOT_SUPPORTED` | 当前插件不支持该接口（映射 `ErrNotSupported`，与未实现等价） | 否 |
| `ABORTED` | 被 `AbortSignal` 或生命周期取消 | 否 |

> 未定义错误码且非业务错误的同步 throw、语法错误与超 `12s` 超时将被记为一次崩溃计数，累计 `3` 次即进入 `quarantined`（隔离态）。

#### 兼容音源错误码（`plugin.json` / MoeJS）

| 错误码 `code` | 对应 Go 错误 | 说明 |
| :--- | :--- | :--- |
| `signIn` | `music.ErrSignIn` | 未登录或会话已过期（在 `v12` 兼容桥下映射为 `AUTH_REQUIRED`） |
| `setup` | `music.ErrSetup` | 缺少必要配置（如洛雪链接/地址未填，在 `v12` 兼容桥下映射为 `INVALID_ARGUMENT`） |
| `unsupported` | `music.ErrUnsupported` | 不支持该能力 |
| `noCopyright` | `music.ErrNoCopyright` | 无版权 |
| `refused` | `music.ErrRefused` | 上游拒绝访问 |
| `unavailable` | `music.ErrUnavailable` | 歌曲已下架或不可播放 |
| `noStream` | `music.ErrNoStream` | 找不到可播放音轨 |
| `rateLimited` | `music.ErrRateLimited` | 触发频控限流 |
| `timeout` | `context.DeadlineExceeded` | 请求或操作超时 |
| `sendRejected` / `roomEnded` / `roomSignIn` / `multiRoom` / `publishPending` / `cloudFull` | 对应业务扩展错误 | 分别用于私信拒收、一起听房间结束/未登录/多端冲突、播客待发布、云盘满配额 |
| `format` | `music.FormatError{Type: message}` | 音频编码格式不受支持 |

### 3. 音质档位、封面占位与歌词规则

- **标准音质标识**：`standard`（标准 128k）、`high`（极高 320k）、`lossless`（无损 FLAC）、`hires`（Hi-Res / 至臻）。音频流返回的 `format` / `type` 支持 `mp3`、`flac`、`ogg`、`wav`、`m4a`、`aac`。
- **封面尺寸占位 `{size}`**：图片链接支持写入 `{size}`（如 `https://cdn.example.com/cover.jpg?w={size}`），宿主会根据展示位置（列表缩略图/高清播放页）自动替换为目标像素（缺省兜底为 `600`）。
- **歌词与逐字歌词规则**：
  - 兼顾逐字高亮与外语翻译时，在 `manifest.json`（`getLyrics`）中，既可返回标准 `lines: [{ atMs, text, trans?, roma?, words?: [{ atMs, durationMs?, text }] }]`，也可直接返回 `{ krc }` / `{ lrc, trans }`；
  - 在 `plugin.json`（`lyrics`）中对应字段为 `{ lrc?, translation?, roman?, lines: [{ start, end?, text, translation?, words?: [{ start, end, text }] }] }`。
- **`Track.extra` 透传**：搜索结果、歌单详情返回的每个曲目可附带自定义 `extra`（`manifest.json` 要求 `Record<string, string>`，`plugin.json` 允许任意 JSON 对象）。宿主会在随后调用 `getStream` / `stream` / `getLyrics` 时原封不动传回该曲目的 `extra`，请勿伪造 `source` 或 `localPath`。

### 4. 安全与硬性配额红线

- **严禁 DOM 与未声明模块**：沙盒无 `window`、`document`、`require("fs")`、`require("http")`、`require("child_process")`。
- **严格外网与防 SSRF 控制**：`v12` 沙盒仅允许 `http://` 和 `https://`，默认拒绝 `localhost`、`127.0.0.1`、`*.local`、`*.internal` 及一切私网/环回/多播 IP，且每次 DNS 解析后再次校验目标 IP 防止 DNS Rebinding；HTTP 重定向最多 `5` 跳且每一跳均需在 `allowedHosts` 白名单内。
- **插件包体与条目配额**：单包文件总数 <= `256`，单文件 <= `8 MiB`，解压总大小 <= `32 MiB`，下载 ZIP <= `16 MiB`；拒绝路径穿越（`..`）、大小写重复路径与符号链接等一切非常规文件。
- **运行时配额一览**：
  - HTTP：`cloudy.http.request` 默认超时 `10s`（可配置 `500ms` ~ `20s`），单次响应体严格截断上限 **`4 MiB`**（超限报错拒绝而非静默截断）；兼容模式 `pluginCover` 图片拉取超时 `5s`、重定向最多 `10` 次、上限 `32 MiB`。
  - 持久化存储：`storage` 上限 `512` 键、单值 `64 KiB`；`secrets` 上限 `128` 键、单值 `16 KiB`；`cache` 上限 `512` 项（默认 TTL `5 分钟`，上限 `24 小时`）。
  - 并发订阅与动作：定时器最多 `16` 个且间隔 >= `50ms`；事件总线订阅最多 `32` 个；扩展命令与曲目菜单动作各自最多 `16` 个。

---

## 宿主服务

### 标准扩展全局变量：`cloudy`（API v1.3）

所有能力统一挂在全局只读对象 `cloudy` 上（详见 [cloudy-plugin.d.ts](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/sdk/cloudy-plugin.d.ts) 与 [runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/runtime.go)）：

| 命名空间 | 属性与方法 | 权限要求 | 说明 |
| :--- | :--- | :--- | :--- |
| 基础与探测 | `apiVersion`, `hostVersion`, `capabilities.has(name)`, `capabilities.list()` | 无 | `apiVersion` / `hostVersion` 提供契约与宿主版本；`capabilities` 返回当前运行时实际接入的命名空间或服务能力，例如 `"sources"`、`"player:control"`、`"ui:backdrop"`、`"fs:media.read"`。宿主列出 `api:1.0` 至 `api:1.3`。能力探测不授予权限，调用仍须声明对应权限 |
| 网络请求 | `http.request({ url, method?, query?, headers?, body?, timeoutMs?, followRedirects?, responseType?, signal? }) => Promise<{ status, headers, rawHeaders, cookies, body, url }>` | `network:http` | `responseType: "base64"` 可安全传输二进制；`cookies` 为所有 `Set-Cookie` 数组 |
| 密码与编码 | `crypto.{md5, sha256, hmacSha256, base64Encode, base64Decode, hexEncode, hexDecode, aesEncrypt, aesDecrypt, zlibInflate, gzipDecompress, xorBase64, randomHex, krcDecode}` | 无 | 内置加解密与解压工具，AES 默认 CBC（可选 `"ecb"`） |
| 持久化与秘密 | `storage.{get,set,delete,keys,clear}`、`secrets.{get,has,set,delete,keys}`、`cache.{get,set,delete,clear}` | `storage:local` / `secrets:local` / 缓存无需 | 均按 `pluginId` 物理隔离。`cache.set(key, val, ttlMs?)` 仅内存 |
| 配置监听 | `config.get(key, fallback?)`, `config.all()`, `config.onChange(cb)` | 无 | 只读插件自身的 `configSchema` 配置 |
| 事件与定时器 | `events.on(name, cb)`, `events.emit(name, payload?)`、`timers.{setTimeout,setInterval,clear}` | `events:subscribe` / 定时器无需 | 禁止 `emit("plugin:*")`；定时器返回可 `dispose()` 对象 |
| 注册器 | `sources.register`, `lyrics.registerProvider`, `importers.register`, `auth.register` | 各自对应 `*:register` | 均返回 `Disposable` 句柄 |
| 播放器读写 | 只读：`player.{getCurrentTrack,getState,getQueue,getVolume,getPlayMode,getLyrics,onTrackChange,onStateChange,onQueueChange}`<br>控制：`player.{play,pause,togglePlay,next,prev,seek,setVolume,setShuffle,cycleRepeat,jumpTo,playTracks,addToQueue}` | `player:read` / `player:control` | 播放与队列状态均经脱敏快照返回 |
| 曲库与目录 | `library.{getPlaylists,getLocalPlaylists,getLocalPlaylistTracks,getRecentTracks,isLiked}`<br>`library.{createLocalPlaylist,addToLocalPlaylist,removeFromLocalPlaylist,deleteLocalPlaylist}`<br>`catalog.{getSources,search,resolveTrack}` | `library:read` / `library:write` / `catalog:read` | 支持直接读取/操作用户的“本地聚合歌单”与多源检索；支持 `idStr` 以防止 JS 53 位精度丢失 |
| 界面交互 | `ui.toast(msg)`、`ui.{getRoute,navigate,setNowPlaying}`、`ui.{registerCommand,registerTrackAction}`、`ui.{setBackdrop,clearBackdrop}` | `ui:notify` / `ui:navigate` / `ui:commands` / `ui:backdrop` | 禁止直接渲染任意 HTML 或篡改宿主组件 |
| 受控媒体目录 | `fs.scanWorkshop(rootDir)`、`fs.scanLocalMedia(path)` | `fs:media.read` | 只读扫描用户授权目录下的 Wallpaper Engine 工坊项目（校验 `PKGV\d{4}`）或独立本地视频/图片目录与单文件 |
| 设置、应用与日志 | `settings.getSnapshot()`、`app.getInfo()`、`log.{log,info,warn,error}` | `settings:read` / `app` 与 `log` 无需 | 与全局 `console.*` 同步写入宿主日志 `[plugin:<id>]` |

> [!TIP]
> 在沙盒内置前置脚本中，宿主同时提供 `Object.hasOwn`、`URLSearchParams`、`AbortController` 与 `AbortSignal` 垫片，无需自行 Polyfill。

---

### 兼容音源全局变量：`host` 与 `cloudy.services`（`plugin.json`）

#### 1. 运行环境与 `host` 全局对象

| 能力 | 完整 `sourceplugin` 通道 | 轻量 `MyGoRuntime` 桥接 | 说明 |
| :--- | :--- | :--- | :--- |
| Web 标准能力 | `fetch`, `URL`, `setTimeout`, `setInterval`, `console`, `crypto.getRandomValues(typedArray)`（单次 <= `65536` 字节）, 参数内置 `signal: AbortSignal` | 支持 `fetch`（经安全传输出口与 `requestHeaders` 自动注头）、`console`、`signal` | 域名未列入 `permissions.network` 的请求会被拦截；响应体与行为受超时预算限制 |
| 基础元数据 | `host.platform`, `host.arch`, `host.dir`, `host.dataDir`, `host.language()`, `host.t(text)`, `host.setting(key)` | 同左（`language()` 固定 `"zh-CN"`，`setting(key)` 从 `V12PluginConfigs` 读取） | `host.setting` 读取面板中配置的当前值字符串 |
| 存储与加密 | `host.storage.{get,set,remove}`、`host.crypto.{md5,aesEcbEncrypt}`（`aesEcbEncrypt` 返回十六进制字符串） | 同左 + 额外提供 `host.crypto.randomHex(n)` 与直接挂载 `host.secrets.{get,set,remove}` | 兼容加密由服务端协议适配所需，**切勿替代凭据安全存储** |
| 登录与外部交互 | `host.openURL(url)`、`host.signInPrompt({ qr, text, avatar, name })`、`host.waitForRedirect({ port, path, timeout?, page? })`、`host.webSignIn({ url, cookiesOf, until, userAgent? })`、`host.removeDataDir(name)` | 不开放弹窗类接口 | `webSignIn` 要求 `url` 与 `cookiesOf` 均为 `https://` 且命中 `permissions.network`，`until` 须列明判定登录成功的 Cookie 键名（超时 `5 分钟`）；`removeDataDir(name)` 仅允许删除 `dataDir` 下的本地相对子目录（不能为 `.` 或越界路径） |
| 外部进程 | `host.spawn(cmd, args?)`（返回 `{ pid, readLine, write, closeStdin, kill, wait, errorOutput }`） | 不支持 | 仅当 `permissions.process` 匹配且获用户授权后方可启动；标准错误末尾保留 `8 KiB`；插件卸载或重装时宿主强杀并等待子进程退出 |

#### 2. 按需声明的 `cloudy.services`（仅完整 `sourceplugin`）

需要在 `plugin.json` 的 `cloudy.services` 数组中显式列明才会注入到 `host` 上（`upload` 与 `files`、`secrets` 均受严格的访问与路径沙盒约束）：

| 服务名 | 注入方法 | 说明与安全边界 |
| :--- | :--- | :--- |
| `secrets` | `host.secrets.{get, set, remove}` | 基于系统钥匙串或本地隔离凭据文件存储（`fileSecrets`），与其他插件、旧版账号及不同源仓库强隔离 |
| `files` | `host.files.{read, write, readUpload}` | 严格限制在插件自身数据目录 `<dataDir>/files/` 内读写（经 `os.OpenRoot` 防穿越）；`readUpload(handle, offset)` 按每次 **`256 KiB`** 读取用户本次主动选中的上传音频 |
| `upload` | `host.upload.{info, post}` | 现代上传专用服务：限制上传音频后缀（`.mp3/.flac/.m4a/.ogg/.wav/.ape/.aac/.wma`）与单文件上限 **`1 GiB`**，仅允许投递受信任的对象存储域名（`nosup-hz1.127.net`），并由宿主回传真实进度与核验结果 |
| `playerState` | `host.playerState()` | 返回当前播放器快照 `{ track, positionMs, playing }`（用于 Scrobble、歌单联动或听歌状态同步） |
| `audioClip` | `host.audioClip()` | 预留接口：当前版本始终返回 `ErrUnsupported` |
| `fingerprintNCM1` | 无需 JS 调用，宿主预处理参数 | 搭配 `cloudy.recognize.match` 使用：宿主侧在 VM 外部离线完成音频指纹提取后再传 `{ fingerprint, duration }`（校验采样率 `8k~192kHz`、时长 <= `16s` 且单通道/并发限制） |
| `emit` | `host.emit(topic, data)` | 异步向宿主推送事件（带 `64` 容量环形缓冲区，满时丢弃并记日志，不阻塞音频流程） |

---

## 工具链、打包与分发

### 1. CLI 工具（`cloudy-plugin`）与执行安全边界

位于 [cloudy-local/cmd/cloudy-plugin/main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-plugin/main.go)：

- **`cloudy-plugin init [-template command|source] [-id ...] [-name ...] [-force] <dir>`**  
  生成合法的 `manifest.json` + `index.js` 起始项目。
- **`cloudy-plugin validate [-host-version 1.13.0] [-json] <dir>`**  
  纯静态审计（仅面向 `manifest.json` 规范插件，不适用 `plugin.json`）——**绝不解析运行任何 JS 代码**。检查清单结构、宿主 SemVer 兼容、入口防越界、`network:http` 是否空 `allowedHosts`、禁止通配/保留音源 ID、`configSchema` 合法性以及包文件数/体积/符号链接限制。**审查未知来源插件前应首先运行 `validate`**。
- **`cloudy-plugin test [-host-version 1.13.0] [-run-commands=true] [-allow-network=false] [-timeout-sec=10] <dir>`**  
  构建真实插件运行时，接入内存级 [MockHostBridge](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/mock_host.go) 验证激活、命令执行与适配器导出。**出于安全考虑，默认阻断一切真实外网请求（使用 `NewBlockedHTTP()`）；`test` 仍会执行插件 JavaScript，严禁用于安全审计不明/不可信插件。**
- **`cloudy-plugin pack [-out <zipPath>] <dir>`**  
  先运行静态审计，通过后忽略 `.git`、`.hg`、`.svn`、`node_modules`、`__MACOSX`、`.DS_Store` 等无关目录生成**确定性时间戳的 ZIP 归档**（`2026-01-01T00:00:00Z` 固定文件时间，文件按路径排序，压缩包上限 `16 MiB`），确保同一份代码跨机器打包 SHA-256 严格一致，并打印标准 `RegistryIndex` JSON 条目模板。

### 2. 分发仓库格式、安装边界与镜像加速

Cloudy Multi 同时兼容**两类远程仓库格式**（见 [registry.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/registry.go) 与 [sourceplugin/install.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/sourceplugin/install.go)）：

1. **聚合版 `RegistryIndex` JSON**：
   ```json
   {
     "schemaVersion": 1,
     "name": "Community Plugin Registry",
     "updatedAt": "2026-12-18T00:00:00Z",
     "plugins": [
       {
         "id": "community.example.plugin",
         "name": "示例插件",
         "version": "1.0.0",
         "apiVersion": "1.3",
         "engines": { "cloudy": ">=1.13.0 <2.0.0" },
         "downloadUrl": "https://example.com/plugin-1.0.0.zip",
         "sha256": "<64位小写hex>",
         "signature": "optional_ed25519_sig_string",
         "permissions": ["source:register"],
         "sources": ["example"],
         "deprecated": false,
         "revoked": false
       }
     ]
   }
   ```
   > 索引拉取器同时能自动解析上游 `nya-owo/cloudy-plugins` 使用的**顶层数组格式**（自动映射仓库字段到安装选项）。任何被标记为 `revoked: true` 的索引条目将被宿主禁止安装。
2. **原子暂存安装与完整性边界**：安装远程 ZIP 时，先按 **`16 MiB`** 上限下载 -> 核对 SHA-256 与可选 Ed25519 签名 -> 在临时目录完成解压并校验路径穿越、重复路径、非普通文件（拒收符号链接）、单文件 `<= 8 MiB` 与 ZIP metadata 一致性、总解压 `<= 32 MiB` -> 验证目标 `id`/`version`/`apiVersion` 与索引完全匹配且兼容宿主后 -> 再通过备份回滚目录原子切换进正式目录，并在落盘溯源失败时**完整回滚保留旧插件**。
3. **GitHub 发布与 Gitee 镜像回退**：安装 `owner/repo` 兼容插件时（支持自动匹配平台 ZIP 资产或 release zipball，支持 URL 协议回退），当 `api.github.com` 请求超时或失败时，聚合版宿主按注册映射自动尝试 Gitee 镜像回退（如 `nya-owo/cloudy-netease` → `shuoqi628/cloudy-netease`）。插件市场默认展示源内「全部」类型插件，打开「设置 → 插件」即后台预拉取索引，并对 GitHub / Gitee 插件源并行竞速以降低国内网络加载延迟；客户端主程序更新同样支持 GitHub / Gitee（`shuoqi628/cloudy-multi-updates`）双镜像及 Ed25519 签名 `bsdiff` 增量包。

### 3. 溯源状态与签名验证

宿主通过与插件代码目录物理分离的数据文件持久化每个插件的真实安装来源（[provenance.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/provenance.go) 与 [signature.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/signature.go)），UI 上明确区分展示三种溯源状态，**绝不以插件自报的 `kind` 字段为准**：

- **`host_bundled`（内置）**：由宿主二进制直接释放/白名单认领随包分发。
- **`registry_record`（远程/已验签）**：由注册表/远程索引原子安装并持久记录来源、SHA-256 摘要；UI 安装注册表条目（无论是 GitHub `repo`/`repository` 条目还是直接 `downloadUrl` 条目）均默认注入 `DefaultTrustedPublicKeys()` 进行 Ed25519 签名校验（如上游 `nya-owo/cloudy` 发布公钥 `F3Su/2E+0t0xrBajRl0Ial0MP4+CxMihdafm/ujNAZg=` 对 `archive.zip` / `.sig` 边车的校验），验签通过后展示“已验签”及签名者 ID；未提供签名时为 `none`，有签名但信任密钥集合为空时为 `unverified`。已有可信公钥时，指定未知密钥 ID、签名格式错误或验证失败均阻止安装。若要求强制验签，仅接受 `verified`。
- **`path_inferred`（本地）**：用户手动拷入或通过本地目录加载的插件。

> [!WARNING]
> **安全边界声明**：`sha256` 校验和仅证明传输下载后的压缩包与索引描述字节一致；Ed25519 签名仅证明包出自对应私钥持有者且未经中间篡改——**校验和与签名均不代表代码经过第三方人工审计，也不构成平台对插件行为“绝对安全”或“无害”的保证。**
