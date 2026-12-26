# Cloudy Multi 插件开发与 API 接口指南（API v1.3 / 宿主 v1.20.0）

本文档整理了 Cloudy Multi 当前版本（宿主 `v1.20.0`，标准扩展契约 `apiVersion: "1.3"`，向下完全兼容 `"1.0"`、`"1.1"` 与 `"1.2"`，同时兼容上游 `plugin.json` `cloudy api: 1`）开放给插件与社区开发者的全部目录规范、Manifest 声明、生命周期、`cloudy` 运行时全局接口、错误码约定、动态挂载模式与远程仓库（`RegistryIndex`）发布标准。

- **TypeScript 类型定义**：[cloudy-plugin.d.ts](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/sdk/cloudy-plugin.d.ts)
- **最小示例插件**：[hello-source](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/hello-source/index.js) · [quick-command](file:///D:/Cloudy-Multi/cloudy-multi-repo/plugins/examples/quick-command/index.js)
- **生态规划与安全边界说明**：[PLUGIN-ECOSYSTEM-ROADMAP.md](file:///D:/Cloudy-Multi/cloudy-multi-repo/docs/PLUGIN-ECOSYSTEM-ROADMAP.md)
- **官方多音源插件参考**：[multisource](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/index.js)

---

## 一、运行模型与目录位置

### 1.1 沙箱隔离原则

- **独立 `goja` JavaScript 引擎**：每个启用的插件运行在独立的 VM 工作协程中，禁止任何 DOM 注入、宿主文件劫持（Hijack）或 Monkey Patching，仅通过全局对象 `cloudy` 与导出的生命周期钩子通信。
- **动态挂载原则**：宿主「音源管理」（排序 / 优先级调度）与搜索来源标签页**严格以插件当前实际调用 `cloudy.sources.register(...)` 且未 `dispose()` 的实例为准**。插件完全可以通过用户配置或登录态自行决定何时注册 / 注销音源，无需改动宿主代码。
- **官方内置扩展状态**：自 `v1.11` 起，官方内置多音源插件（`cloudy.official.multisource`）默认关闭，需用户在「设置 → 插件与扩展」中手动启用后才加载。

### 1.2 默认磁盘目录（`v1.11+`）

| 用途 | 默认路径规则 | 说明 |
|---|---|---|
| **插件安装目录** | 优先 `<程序安装目录>/plugins`；若不可写则回退至 `<用户数据目录>/plugins` | 每个插件为一个子目录，例如 `<plugins>/<plugin-id>/manifest.json` |
| **插件持久化数据与加密凭据** | `<用户数据目录>/plugin-data/` | 包含 `<plugin-id>.json`（`storage`）与 `<plugin-id>.secrets.bin`（`secrets`）；升级/重装不丢失 |
| **插件启用与表单配置** | 用户配置目录 `settings.json`（`disabledPlugins`、`pluginConfigs`、`pluginRegistries`） | 与安装包目录隔离持久化 |

> 提示：可在应用内「设置 → 插件与扩展 → 插件目录与隔离」中一键打开当前实际使用的本地插件目录或触发重新扫描。

---

## 二、插件结构与 `manifest.json` 规范

一个合法的插件目录结构示例：

```text
my.custom.plugin/
├── manifest.json
├── index.js
└── lib/
    └── helper.js   # 支持 CommonJS require('./lib/helper.js')
```

### 2.1 `manifest.json` 字段说明

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `schemaVersion` | `number` | 是 | 固定填 `1` |
| `apiVersion` | `string` | 是 | `"1.0"`、`"1.1"` 或 `"1.2"`（新插件推荐 `"1.2"`，旧插件无须修改） |
| `id` | `string` | 是 | 插件唯一 ID，需匹配正则 `^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$` |
| `name` | `string` | 是 | 插件显示名称 |
| `version` | `string` | 是 | SemVer 版本号，如 `"1.2.1"` |
| `main` | `string` | 是 | 入口 JS 相对路径（禁止绝对路径或 `..` 路径穿越），通常为 `"index.js"` |
| `description` | `string` | 否 | 简介 |
| `author` | `string` | 否 | 作者名称 |
| `license` | `string` | 否 | 开源协议，如 `"MIT"` |
| `homepage` | `string` | 否 | 主页或仓库地址 |
| `kind` | `string` | 否 | `"community"`（社区插件）或 `"official"` |
| `engines.cloudy` | `string` | 否 | 兼容宿主版本 SemVer 范围，如 `">=1.10.0 <2.0.0"` |
| `activationEvents` | `string[]` | 否 | 按需激活时机，见下表；留空则默认按需或在启动后管理 |
| `permissions` | `string[]` | 否 | 声明所需受控权限，未声明调用将抛出权限错误 |
| `allowedHosts` | `string[]` | 否 | 允许 `cloudy.http.request` 访问的域名/通配符列表（支持 `*.example.com`） |
| `contributes` | `object` | 否 | 声明提供的音源/歌词/导入器元信息（用于「音源总览」卡片与未登录门控展示） |
| `configSchema` | `ConfigField[]` | 否 | 设置页自动生成动态配置表单 |

#### `activationEvents` 支持值

- `"onStartup"`：宿主启动加载插件时立即激活（调用 `onEnable`）
- `"onSearch"`：用户发起搜索时按需激活
- `"onSource:<sourceId>"`：使用对应音源（或触发对应登录）时按需激活
- `"*"`：任意激活事件均激活

#### 声明式权限（`permissions` 全部 17 项）

| 权限标识 | 解锁能力 |
|---|---|
| `"network:http"` | 调用 `cloudy.http.request`（受 `allowedHosts` 与 SSRF 防护约束） |
| `"source:register"` | 调用 `cloudy.sources.register` 向搜索、跨源调度与音源管理注册音源 |
| `"storage:local"` | 读写与清空 `cloudy.storage` 本地 KV JSON 存储（`get`/`set`/`delete`/`keys`/`clear`） |
| `"secrets:local"` | 读写与枚举 `cloudy.secrets` 加密凭据存储的键名（Windows DPAPI / 非 Windows AES-256-GCM） |
| `"events:subscribe"` | 使用 `cloudy.events.on` / `emit` |
| `"player:read"` | 读取 `cloudy.player` 当前曲目、状态、队列、音量、模式、歌词并订阅事件 |
| `"player:control"` | 控制 `cloudy.player` 播放/暂停/切歌/Seek/音量/洗牌/循环/点播/插队（`v1.2+`） |
| `"library:read"` | 读取 `cloudy.library` 歌单列表、本地聚合歌单曲目、最近播放与红心状态（`v1.2+`） |
| `"library:write"` | 创建、删除本地聚合歌单，及向其中添加/移除曲目（`v1.2+`） |
| `"ui:notify"` | 调用 `cloudy.ui.toast` 发送应用内提示通知（`v1.2+`） |
| `"ui:navigate"` | 调用 `cloudy.ui.getRoute` / `navigate` / `setNowPlaying` 读取与控制界面路由（`v1.2+`） |
| `"ui:commands"` | 调用 `cloudy.ui.registerCommand` / `registerTrackAction` 注册命令与曲目菜单动作（`v1.2+`） |
| `"catalog:read"` | 调用 `cloudy.catalog.getSources` / `search` / `resolveTrack` 检索多源曲库（`v1.2+`） |
| `"settings:read"` | 调用 `cloudy.settings.getSnapshot()` 读取只读宿主配置快照（`v1.2+`） |
| `"lyrics:register"` | 调用 `cloudy.lyrics.registerProvider` 注册外部歌词源 |
| `"importer:register"` | 调用 `cloudy.importers.register` 注册外部链接导入器 |
| `"auth:register"` | 调用 `cloudy.auth.register` 注册认证/扫码/Cookie 登录适配器 |

#### `contributes` 声明结构

```json
"contributes": {
  "sources": [
    {
      "id": "demo",
      "name": "示例音乐",
      "label": "DEMO",
      "detail": "搜索 · 播放 · 逐字歌词",
      "qualities": ["standard", "high", "lossless", "hires"],
      "capabilities": ["search", "stream", "lyrics"]
    }
  ],
  "lyrics": [
    { "id": "demo-lyrics", "name": "示例歌词源" }
  ],
  "importers": [
    { "id": "demo-link", "name": "示例链接导入", "patterns": ["demo.fm/track/"] }
  ]
}
```

> 注意：`contributes.sources[].id` 不得使用宿主保留 ID `"netease"` 或 `"qq"`，同一插件内不可重复；仅在 `contributes.sources` 声明而**未在代码中调用 `cloudy.sources.register`** 时，音源不会进入「音源管理」与搜索来源栏，但若同时注册了 `cloudy.auth.register`，概览卡片仍可展示「扫码登录 / 登录」入口，便于实现“登录后才挂载音源”。

#### `configSchema` 动态表单字段

```json
"configSchema": [
  {
    "key": "requireLoginToEnable",
    "type": "boolean",
    "label": "仅登录后挂载到音源管理",
    "description": "开启后，需完成登录才会出现在音源管理与搜索栏中",
    "default": false
  },
  {
    "key": "preferredQuality",
    "type": "select",
    "label": "默认请求音质",
    "default": "lossless",
    "options": [
      { "value": "hires", "label": "Hi-Res" },
      { "value": "lossless", "label": "无损 FLAC" },
      { "value": "high", "label": "320k" },
      { "value": "standard", "label": "128k" }
    ]
  },
  { "key": "apiBase", "type": "string", "label": "接口地址", "placeholder": "https://..." },
  { "key": "timeoutSec", "type": "number", "label": "超时(秒)", "default": 8 },
  { "key": "apiToken", "type": "secret", "label": "私有令牌" }
]
```

支持的 `type`：`boolean` | `string` | `number` | `select` | `secret` | `action` | `file`（`action` 可搭配 `button` 文案；`file` 可搭配 `accept` 扩展名列表）。

---

## 三、插件生命周期与资源管理

入口 JS 文件使用 CommonJS 导出以下 4 个可选生命周期钩子：

```js
'use strict';

exports.onLoad = function (ctx) {
  // 插件加载进 VM 时触发；适合读取持久化状态、打日志，不要在此长期占用资源
};

exports.onEnable = function (ctx) {
  // 插件激活时触发；在此注册音源/鉴权/监听，并把返回的 Disposable 放入 ctx.subscriptions
  var disp = cloudy.config.onChange(function (newCfg) {
    // 响应设置页配置热更新（dispose 仅移除当前回调，不会影响其他监听器）
  });
  ctx.subscriptions.push(disp);
};

exports.onDisable = function () {
  // 停用前触发；ctx.subscriptions 中的全部 Disposable 会被宿主自动清理（且支持幂等多次调用）
};

exports.onUnload = function () {
  // 卸载/重载/退出前触发，彻底释放状态
};
```

### `PluginContext`（`ctx`）成员

- `ctx.pluginId`：`string`，清单中的插件 ID
- `ctx.version`：`string`，插件版本号
- `ctx.subscriptions.push(...disposables)`：将实现了 `dispose()` 的句柄托管给当前激活周期，停用或卸载时自动逆序清理，防止内存与事件泄漏。

---

## 四、`cloudy` 全局 API 完整参考

### 4.1 基础、能力探测与日志

- `cloudy.apiVersion`：`"1.0"` / `"1.1"` / `"1.2"`（当前运行时导出 `"1.2"`，向后兼容 `"1.0"` / `"1.1"` 插件）
- `cloudy.hostVersion`：宿主版本（当前 `"1.11.0"`）
- `cloudy.capabilities.has(name)` / `cloudy.capabilities.list()`（无需额外权限）：运行期探测当前宿主实例开放了哪些适配器（例如 `'ui:commands'`、`'player:control'`、`'library:write'`、`'sources'` 等），避免在不完整/受限环境中盲调报错。
- `cloudy.app.getInfo()`（无需额外权限）：返回 `{ name, version, apiVersion, platform, arch, locale }` 运行环境元信息
- `cloudy.log.log(...args)` / `info(...args)` / `warn(...args)` / `error(...args)`

### 4.2 受控 HTTP 客户端（`network:http` + `allowedHosts`）

```js
var resp = await cloudy.http.request({
  url: 'https://api.example.com/search',
  method: 'GET',                // 'GET' | 'POST' | 'HEAD' | 'PUT' | 'DELETE'
  query: { q: '稻香', page: '1' },
  headers: { 'User-Agent': '...' },
  body: '',                     // POST 等请求体字符串
  timeoutMs: 8000,              // 默认 10000ms，上限 20000ms
  followRedirects: true,        // 默认 true；设为 false 可手工检查 302 Location/Cookie
  responseType: 'text',         // 'text' (默认) | 'base64' (二进制响应体推荐)
  signal: controller.signal,    // 可选 AbortController.signal，支持取消在途请求
});
// resp: { status, headers, rawHeaders, cookies, body, url }
```

- **安全与资源约束**：单响应体上限 **4 MiB**，最大请求超时 **20 秒**；内置 DNS Rebinding / 私有及环回 IP 段拦截（SSRF 防护）；宿主代理设置（系统代理/自定义代理）自动透传；插件超时、停用或触发 `AbortController.abort()` 时会自动中断在途请求（取消时抛出 `code: 'ABORTED'`）。
- `resp.cookies` 会保留全部原始 `Set-Cookie` 条目，适合扫码或鉴权接口抓取多 Cookie。

### 4.3 加解密与编解码工具（`cloudy.crypto`）

无需外部依赖，由宿主 Go 原生高效实现：

| 方法 | 说明 |
|---|---|
| `cloudy.crypto.md5(text)` | 返回小写 32 位 Hex MD5 |
| `cloudy.crypto.sha256(text)` | 返回小写 64 位 Hex SHA-256 |
| `cloudy.crypto.hmacSha256(key, message)` | HMAC-SHA256，返回小写 Hex |
| `cloudy.crypto.base64Encode(text)` / `base64Decode(encoded)` | 标准 Base64 编解码 |
| `cloudy.crypto.hexEncode(text)` / `hexDecode(hexText)` | Hex 与 UTF-8 字符串互转 |
| `cloudy.crypto.aesEncrypt(plain, key, iv?, mode?)` | AES 加密（支持 `'cbc'` / `'ecb'`），返回 Base64 |
| `cloudy.crypto.aesDecrypt(cipherBase64, key, iv?, mode?)` | AES 解密（支持 `'cbc'` / `'ecb'`），返回明文 |
| `cloudy.crypto.zlibInflate(base64Data)` | zlib 解压（输入为 Base64） |
| `cloudy.crypto.gzipDecompress(base64Data)` | gzip 解压（输入为 Base64） |
| `cloudy.crypto.xorBase64(plain, key)` | 与指定密钥逐字节 XOR 后做 Base64 编码 |
| `cloudy.crypto.randomHex(bytes?)` | 生成安全随机十六进制串 |
| `cloudy.crypto.krcDecode(raw)` | 解码酷狗 KRC 压缩加密逐字歌词为明文逐字格式 |

### 4.4 本地存储、加密凭据、缓存与配置

- **安全性提示（未实现逐项授权/撤销）**：在当前第一阶段中，插件的权限列表随插件**整体启用/停用**一同生效，尚不支持逐项单独开关某一高风险权限。如需收回某插件权限，请在设置页直接停用该插件。

1. **`cloudy.storage`**（需权限 `storage:local`）
   - `get(key)` / `set(key, value)` / `delete(key)` / `keys()` / `clear()` — 存为 JSON，适用于普通插件偏好与非敏感状态；单插件上限 512 键、**单值序列化上限 64 KiB**；`keys()` 返回按字典序排列的键名数组副本，`clear()` 清空全部条目并同步删除磁盘文件。
2. **`cloudy.secrets`**（需权限 `secrets:local`）
   - `get(key)` / `has(key)` / `set(key, value)` / `delete(key)` / `keys()` — 专用于存放 Cookie、Refresh Token 等敏感字符串凭据（上限 128 条、**单值上限 16 KiB**；Windows DPAPI / 非 Windows AES-256-GCM 加密）；`keys()` 仅返回有序键名列表，永不泄露明文值。用户可在「设置 → 插件与扩展 → 权限 → 清除数据」同时清空该插件的 KV 存储、隔离凭据与内存 TTL 缓存。
3. **`cloudy.cache`**（进程内有界 TTL 缓存，无需额外权限）
   - `get(key)` / `set(key, value, ttlMs?)` / `delete(key)` / `clear()` — 默认 TTL 5 分钟，最大 24 小时，单插件上限 512 条，适合缓存 WBI 密钥、临时签名盐等。
4. **`cloudy.config`**
   - `get(key, fallback?)`：读取单个配置项（优先用户修改值，未设置回退 `configSchema.default`，再回退 `fallback`）
   - `all()`：返回当前生效配置完整浅拷贝对象
   - `onChange(cb)`：订阅用户在设置页保存的配置变更，返回独立的 `Disposable`（`dispose()` 只移除自身监听）。宿主同步等待回调完成以确保依赖配置的 `register`/`dispose` 即时反映到界面。

### 4.5 音源扩展点 `cloudy.sources.register(descriptor, adapter)`（需权限 `source:register`）

```js
var reg = cloudy.sources.register(
  {
    id: 'demo',
    name: '示例音乐',
    label: 'DEMO',
    detail: '搜索 · 无损解析 · KRC 逐字歌词',
    qualities: ['standard', 'high', 'lossless', 'hires'],
  },
  adapter
);
```

#### `MusicSourceAdapter` 接口定义

- **`search(query, kind, limit, offset?)`**（必填）
  - `kind`: `'song' | 'album' | 'artist' | 'playlist'`
  - 返回 `TrackItem[]` 或分页对象 `{ items: TrackItem[], total?: number, hasMore?: boolean }`
  - `TrackItem`:
    ```js
    {
      id: 'track-123',
      name: '歌名',
      artists: ['歌手A', '歌手B'],
      album: '专辑名',
      durationMs: 245000,
      cover: 'https://...',
      extra: { hash: '...', bvid: '...' } // 透传回 getStream / getLyrics
    }
    ```
- **`getStream(track, quality)`**（必填）
  - `track` 包含上述 `TrackItem` 全部字段（含 `extra`）以及 `source`
  - `quality`: `'standard' | 'high' | 'lossless' | 'hires'`
  - 返回：
    ```js
    {
      url: 'https://cdn.example.com/audio.flac',
      format: 'flac',                 // mp3 | flac | m4a | ogg 等
      quality: 'lossless',            // 实际解析到的音质档位
      bitrate: 960,                   // 可选 kbps
      size: 31457280,                 // 可选字节数
      expiresAt: Date.now() + 600000, // 可选时间戳(ms)
      isPreview: false,               // 若 true：跳过永久歌曲缓存，且跨源可用时继续优选完整版
      headers: { Referer: 'https://www.bilibili.com/' } // 透传给音频流下载与播放器
    }
    ```
- **`getLyrics(track)`**（可选）
  - 返回 `{ lrc?, trans?, krc?, lines? }` 或 `null`。
  - 支持标准 LRC 文本 `lrc`、译文 `trans`、解码后的酷狗逐字 `krc`，或结构化逐字行 `lines`:
    ```js
    lines: [
      {
        atMs: 12000,
        text: '原词',
        trans: '译文',
        roma: '罗马音',
        words: [{ atMs: 12000, durationMs: 320, text: '原' }]
      }
    ]
    ```
- **可选扩展列表与内容钩子**：
  - `getUserPlaylists()` -> `Promise<PlaylistItem[]> | PlaylistItem[]`
  - `getPlaylistTracks(playlist)` -> `Promise<TrackItem[]> | TrackItem[]`
  - `getCharts()` -> `Promise<PlaylistItem[]> | PlaylistItem[]`
  - `getDailySongs()`（`v1.2+`）-> `Promise<TrackItem[] | { items, total? }> | TrackItem[] | { items, total? }`
  - `getArtistSongs(artistId, limit, offset)`（`v1.2+`）-> `Promise<TrackItem[] | { items, total? }> | TrackItem[] | { items, total? }`
  - `getAlbumTracks(albumId)`（`v1.2+`）-> `Promise<TrackItem[] | { items, total? }> | TrackItem[] | { items, total? }`
  - `getComments(track, offset, limit)`（`v1.2+`）-> `Promise<CommentItem[] | { items, total? }> | CommentItem[] | { items, total? }`

### 4.6 认证与原生扫码扩展点 `cloudy.auth.register(sourceId, adapter)`（需权限 `auth:register`）

注册后，即便该 `sourceId` 尚未通过 `cloudy.sources.register` 挂载到「音源管理」，在「设置 → 插件与扩展 → 音源总览」卡片仍会展示对应的「扫码登录 / 登录 / 退出」按钮。

```js
cloudy.auth.register('demo', {
  getStatus: function () {
    var ck = cloudy.secrets.get('demo_cookie') || '';
    return {
      loggedIn: Boolean(ck),
      accountName: ck ? '用户昵称' : '',
      avatarUrl: '',
      supportsCookie: true,
      supportsQr: true,
    };
  },
  startQrLogin: async function () {
    return { url: 'https://...', ticket: 'session-key', pollIntervalMs: 1500 };
  },
  pollQrLogin: async function (ticket) {
    // status: 'waiting' | 'scanned' | 'confirmed' | 'expired'
    return { done: true, status: 'confirmed', accountName: '用户昵称', avatarUrl: 'https://...' };
  },
  setCookie: function (rawCookie) {
    if (!String(rawCookie || '').trim()) {
      throw { code: 'INVALID_ARGUMENT', message: 'Cookie 不能为空' };
    }
    cloudy.secrets.set('demo_cookie', String(rawCookie).trim());
  },
  logout: function () {
    cloudy.secrets.delete('demo_cookie');
  },
});
```

> **最佳实践**：可在扫码确认（`pollQrLogin` `confirmed`）、`setCookie` 与 `logout` 内部回调 `syncSources()`，配合 `config.onChange` 实现“仅登录后挂载到音源管理，退出登录即刻从音源管理与搜索栏移除”的纯插件端逻辑。

### 4.7 外置歌词源与链接导入器

1. **`cloudy.lyrics.registerProvider(descriptor, adapter)`**（需权限 `lyrics:register`）
   - 接入宿主逐字/多语歌词增强管道（`wordlyrics.Enhance`）：
   ```js
   cloudy.lyrics.registerProvider(
     { id: 'demo-lrc', name: '扩展歌词' },
     {
       getLyrics: async function (song) {
         // song: { id, qqMid, name, artists, durationMs }
         return { lrc: '...', trans: '...' }; // 或 return null 表示未命中
       },
     }
   );
   ```
2. **`cloudy.importers.register(descriptor, adapter)`**（需权限 `importer:register`）
   - 接管歌单/链接导入弹窗中的外部链接识别：
   ```js
   cloudy.importers.register(
     { id: 'demo-importer', name: '示例链接导入' },
     {
       canHandle: function (rawInput) { return /demo\.fm\/video\//i.test(rawInput); },
       resolve: async function (rawInput) {
         return { matched: true, source: 'demo', sourceLabel: 'DEMO', playlistId: 'p1', name: '解析结果', tracks: [ /* TrackItem[] */ ] };
       },
     }
   );
   ```

### 4.8 播放读取、全局播控、事件总线与定时器

- **`cloudy.player` 只读与订阅**（需权限 `player:read`）
  - `getCurrentTrack()` -> `PlayerSnapshot | null`
  - `getState()` -> `PlayerSnapshot`（`{ trackId, title, artist, album, source, durationMs, positionMs, playing, loading, paused }`）
  - `getQueue()`（`v1.2+`）-> `{ index: number, items: HostTrack[] }`
  - `getVolume()`（`v1.2+`）-> `number`（`0` ~ `1`）
  - `getPlayMode()`（`v1.2+`）-> `'order' | 'loop' | 'one' | 'shuffle'`
  - `getLyrics()`（`v1.2+`）-> `HostLyricLine[]`（`{ atMs, text, trans?, roma? }`）
  - `onTrackChange(cb)` / `onStateChange(cb)` / `onQueueChange(cb)`（`v1.2+`）-> 返回 `Disposable`
- **`cloudy.player` 全局播控**（需权限 `player:control`，`v1.2+`）
  - `play()` / `pause()` / `togglePlay()` / `next()` / `prev()` / `cycleRepeat()`
  - `seek(positionMs)` / `setVolume(volume)`（`0` ~ `1`）/ `setShuffle(enabled)` / `jumpTo(index)`
  - `playTracks(tracks, startIndex?)`：用传入的 `HostTrack[]` 替换当前播放队列并起播
  - `addToQueue(tracks)` -> `number`：追加曲目到当前队列并返回实际添加数量
- **`cloudy.events`**（需权限 `events:subscribe`）
  - `on(eventName, handler)` -> `Disposable`（单插件最多同时持有 **32** 个订阅句柄）
  - `emit(eventName, payload?)`（同样校验 `events:subscribe` 权限，且禁止发送宿主保留前缀 `plugin:*`；事件递归深度上限 8）
- **`cloudy.timers`**
  - `setTimeout(fn, delayMs)` / `setInterval(fn, intervalMs)` -> 返回 `Disposable`（单插件最多同时活动 **16** 个定时器，最小间隔 `50ms`，支持 `clear(disp)` 或随 `ctx.subscriptions` 自动销毁）
  - 命令与曲目动作（`ui.registerCommand` / `ui.registerTrackAction`）单插件上限各 **16** 项。

### 4.9 曲库与本地聚合歌单（`cloudy.library`，`v1.2+`）

> **64 位整数 ID 精度提示**：Cloudy 对非网易云音源及本地聚合歌单使用 62 位负整数合成 ID（超出 JS `Number.MAX_SAFE_INTEGER`）。因此 `HostPlaylist`、`HostTrack` 与 `HostRoute` 均同时提供 `id`（number）与精确十进制字符串 `idStr`（string）；向后续 API 回传合成 ID 时**强烈推荐优先传 `idStr`**，避免 JS 浮点数舍入精度丢失。

- **只读接口**（需权限 `library:read`）
  - `getPlaylists()` -> `HostPlaylist[]`（含本地聚合歌单、网易云个人/收藏歌单与 QQ 歌单）
  - `getLocalPlaylists()` -> `HostPlaylist[]`
  - `getLocalPlaylistTracks(playlistId)` -> `HostTrack[]`（支持传 `id` 或 `idStr`）
  - `getRecentTracks(limit?)` -> `HostTrack[]`（默认 `50`）
  - `isLiked(trackId)` -> `boolean`
- **本地聚合歌单写接口**（需权限 `library:write`）
  - `createLocalPlaylist(name)` -> `HostPlaylist`
  - `addToLocalPlaylist(playlistId, tracks)` -> `number`
  - `removeFromLocalPlaylist(playlistId, trackIds)` -> `number`（`trackIds` 元素支持 `number` 或 `string`）
  - `deleteLocalPlaylist(playlistId)` -> `void`（内置默认聚合歌单不允许删除）

### 4.10 多源曲库检索 `cloudy.catalog`（需权限 `catalog:read`，`v1.2+`）

- `getSources()` -> `HostSourceInfo[]`（`{ id, name, type: 'builtin' | 'lx' | 'plugin', active }`）
- `search({ query, source?, kind?, limit?, offset? })` -> `Promise<{ items: HostTrack[], total: number }>`
  - 在异步工作协程中执行检索并返回 Promise，**不会阻塞当前插件 VM 响应其他回调或定时器**。
- `resolveTrack(trackId)` -> `HostTrack | null`（根据数字 ID 或 `idStr` 解析当前缓存/队列/多源曲目元数据）

### 4.11 界面交互、路由导航、命令面板与曲目菜单动作 `cloudy.ui`（`v1.2+`）

- **应用内轻提示**（需权限 `ui:notify`）
  - `toast(message)`
- **路由与播放页控制**（需权限 `ui:navigate`）
  - `getRoute()` -> `HostRoute`（`{ page, id?, idStr?, query?, kind? }`）
  - `navigate({ page, id?, idStr?, query?, kind? })`：支持 `'home'`、`'daily'`、`'qq_daily'`、`'charts'`、`'playlist'`、`'search'`、`'fm'`、`'artist'`、`'album'`、`'user'`、`'podcast'`、`'podcasts'`、`'downloads'`、`'recent'`、`'cloud'`、`'style'`、`'local'`、`'week'`、`'history_daily'`
  - `setNowPlaying(open)`：展开或收起正在播放页
- **注册全局扩展命令与曲目右键/更多菜单动作**（需权限 `ui:commands`）
  - `registerCommand({ id, title, description? }, fn)` -> `Disposable`
    - 注册后展示在「设置 → 插件与扩展 → 扩展命令」区域，支持异步 `async` 函数，插件停用/卸载或调用 `dispose()` 时立即注销。
  - `registerTrackAction({ id, label }, (track) => ...)` -> `Disposable`
    - 注册后自动追加至歌曲「更多 / 右键菜单」，点击时将当前 `HostTrack` 快照传入回调并支持异步执行。

```js
exports.onEnable = function (ctx) {
  ctx.subscriptions.push(
    cloudy.ui.registerCommand(
      { id: 'sync-recent', title: '汇总最近播放到歌单', description: '新建本地聚合歌单并写入最近 10 首' },
      function () {
        var tracks = cloudy.library.getRecentTracks(10);
        if (!tracks.length) {
          cloudy.ui.toast('暂无最近播放记录');
          return;
        }
        var pl = cloudy.library.createLocalPlaylist('最近听过 Top10');
        var added = cloudy.library.addToLocalPlaylist(pl.idStr, tracks);
        cloudy.ui.navigate({ page: 'playlist', idStr: pl.idStr });
        cloudy.ui.toast('已写入 ' + added + ' 首歌曲');
      }
    ),
    cloudy.ui.registerTrackAction({ id: 'copy-search', label: '检索同名其他音源' }, async function (track) {
      var res = await cloudy.catalog.search({ query: track.name, kind: 'song', limit: 5 });
      cloudy.ui.toast('找到 ' + res.items.length + ' 条跨源结果');
    })
  );
};
```

### 4.12 设置快照 `cloudy.settings`（需权限 `settings:read`，`v1.2+`）

- `cloudy.settings.getSnapshot()` -> `{ appearance, dark, quality, qqQuality, searchSource, homeDailyMode, crossSourceFallback, lyricFurigana }`（只读副本，插件修改返回对象不会影响宿主状态）。

### 4.13 动态背景与受控本地媒体扫描（API `v1.3+`）

完整字段与上游 `plugin.json` 兼容契约见 [docs/plugins.zh-CN.md](plugins.zh-CN.md)。

- **受控动态背景**（需权限 `ui:backdrop`）：
  - `cloudy.ui.setBackdrop(spec)` -> `{ dispose() }`
  - `cloudy.ui.clearBackdrop(id?)`
  - `spec`：`{ id, targets: ("home"|"nowplaying")[], kind: "shader"|"image"|"video", path?, previewPath?, shaderSource?, opacity?, dim?, fps?, fit?, pauseWhenAudioPaused? }`
  - 钳制与安全：`opacity` `[0.05, 1.0]`、`dim` `[0.0, 0.9]`、`fps` `[1, 120]`（插件指定视频帧率上限，省略或传 0 时默认 24）、`fit` `"cover"|"contain"`、`shaderSource <= 32 KiB`；插件停用/卸载/崩溃时宿主自动清理背景。
  - 支持图片格式：`.jpg/.jpeg/.jfif/.png/.webp/.gif/.bmp/.tif/.tiff`；支持视频格式：`.mp4/.m4v/.webm/.mkv/.mov/.avi/.wmv/.gif`。
  - 视频解码优先级：Windows D3D11/DXGI 三缓冲零拷贝硬解 → FFmpeg（前置插件 `cloudy.media.ffmpeg` / exe 同目录 / `PATH`）→ CPU Media Foundation → `previewPath` 回退。
- **受控本地媒体扫描**（需权限 `fs:media.read`）：
  - `cloudy.fs.scanWorkshop(rootDir)` -> `WorkshopItem[]`：只读扫描 `MediaFS.AllowedRoots(pluginId)` 授权目录下的 Wallpaper Engine 工坊项目（校验 `PKGV\d{4}`，上限 `4,000` 目录 / `500` 项 / `project.json <= 1 MiB`）。
  - `cloudy.fs.scanLocalMedia(path)` -> `WorkshopItem[]`：只读扫描授权范围内的单个媒体文件或普通目录（无需 `project.json`，深度 `3`、跳过符号链接与含 `project.json` 的目录，`id` 为 `"local:<relSlash>"`）。
  - 当视频项 `previewPath` 为空时，宿主插件详情页自动提取首帧缩略图（原生 MF 优先，FFmpeg 兜底，并发上限 `2`、`640×480` 等比缩放）。
  - 参考实现：`community.wallpaper-engine` `v1.4.0`（支持 `workshopDir` 与可选 `mediaDir`，两目录均会被插件与宿主详情页扫描并按路径去重）。

---

## 五、结构化错误码与熔断机制

宿主对致命运行时错误（语法异常、未知崩溃、超时）执行 **连续 3 次自动熔断隔离（`quarantined`）**；但对于接口明确抛出的**结构化业务错误码**，宿主会正确识别状态（如提示限流/需登录/回退其他源）而**绝不误触发熔断**：

| `code` 值 | 语义 | 宿主映射行为 |
|---|---|---|
| `"RATE_LIMITED"` | 接口限流 / 风控（可附带 `retryAfterMs`） | 正常业务返回，不熔断 |
| `"AUTH_REQUIRED"` | 需要登录 / Cookie 过期 | 映射为 `music.ErrNeedLogin`，提示认证需要 |
| `"COPYRIGHT_RESTRICTED"` | 版权受限 / VIP 限制 | 映射为 `music.ErrNoPermission`，可触发跨源自动换源 |
| `"GEO_BLOCKED"` | 地区版权限制 | 映射为 `music.ErrNoPermission` |
| `"NOT_FOUND"` | 资源不存在或已下架 | 正常业务错误，不熔断 |
| `"UPSTREAM_ERROR"` | 上游服务响应异常 | 正常业务错误，不熔断 |
| `"INVALID_ARGUMENT"` | 入参校验失败（如空 Cookie） | 返回提示文本给界面 |
| `"NOT_SUPPORTED"` | 宿主或音源未实现对应能力（`v1.2+`） | 映射为 `music.ErrNotSupported`，不触发熔断 |
| `"ABORTED"` | 请求被 `AbortController` 主动中止 | 正常中止状态，不触发熔断 |

推荐抛出方式：

```js
throw { code: 'AUTH_REQUIRED', message: '请先扫码登录后播放高音质' };
// 或限流带退避建议：
throw { code: 'RATE_LIMITED', message: '请求过于频繁，请稍后重试', retryAfterMs: 3000 };
```

---

## 六、完整最小模板（支持按配置与登录状态动态挂载音源）

### 6.1 `manifest.json`

```json
{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "community.example.source",
  "name": "社区扩展音源模板",
  "version": "1.0.0",
  "description": "展示音源注册、配置开关、登录门控与受控 HTTP 请求",
  "author": "Community",
  "license": "MIT",
  "kind": "community",
  "engines": { "cloudy": ">=1.11.0 <2.0.0" },
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": [
    "network:http",
    "source:register",
    "auth:register",
    "secrets:local"
  ],
  "allowedHosts": ["api.example.com"],
  "contributes": {
    "sources": [
      {
        "id": "examplesrc",
        "name": "示例曲库",
        "label": "EXAMPLE",
        "detail": "支持开关控制与登录后挂载",
        "qualities": ["standard", "high"]
      }
    ]
  },
  "configSchema": [
    { "key": "enableExample", "type": "boolean", "label": "启用示例曲库", "default": true },
    { "key": "requireLogin", "type": "boolean", "label": "仅登录后挂载到音源管理", "default": false }
  ]
}
```

### 6.2 `index.js`

```js
'use strict';

var ctxRef = null;
var sourceReg = null;

function isLoggedIn() {
  return Boolean(String(cloudy.secrets.get('token') || '').trim());
}

function syncMount() {
  var cfg = cloudy.config.all();
  var shouldMount = cfg.enableExample !== false && (!cfg.requireLogin || isLoggedIn());
  if (!shouldMount) {
    if (sourceReg) {
      sourceReg.dispose();
      sourceReg = null;
    }
    return;
  }
  if (sourceReg) return;
  sourceReg = cloudy.sources.register(
    { id: 'examplesrc', name: '示例曲库', label: 'EXAMPLE', qualities: ['standard', 'high'] },
    {
      search: async function (query, kind, limit) {
        if (kind !== 'song' || !query) return [];
        var r = await cloudy.http.request({
          url: 'https://api.example.com/search',
          method: 'GET',
          query: { q: query, limit: String(limit || 20) },
          timeoutMs: 8000,
        });
        if (r.status !== 200) throw { code: 'UPSTREAM_ERROR', message: 'HTTP ' + r.status };
        var data = JSON.parse(r.body || '{}');
        return { items: data.items || [], total: data.total || 0, hasMore: false };
      },
      getStream: async function (track, quality) {
        if (!isLoggedIn()) throw { code: 'AUTH_REQUIRED', message: '请先配置登录凭据' };
        return { url: 'https://api.example.com/play/' + encodeURIComponent(track.id), format: 'mp3', quality: quality };
      },
    }
  );
  if (ctxRef && ctxRef.subscriptions && sourceReg) {
    ctxRef.subscriptions.push(sourceReg);
  }
}

exports.onEnable = function (ctx) {
  ctxRef = ctx;
  ctx.subscriptions.push(
    cloudy.auth.register('examplesrc', {
      getStatus: function () {
        var ok = isLoggedIn();
        return { loggedIn: ok, accountName: ok ? '已授权' : '', supportsCookie: true, supportsQr: false };
      },
      setCookie: function (raw) {
        var v = String(raw || '').trim();
        if (!v) throw { code: 'INVALID_ARGUMENT', message: '令牌不能为空' };
        cloudy.secrets.set('token', v);
        syncMount();
      },
      logout: function () {
        cloudy.secrets.delete('token');
        syncMount();
      },
    })
  );
  syncMount();
  ctx.subscriptions.push(cloudy.config.onChange(syncMount));
};

exports.onDisable = function () {
  if (sourceReg) {
    try { sourceReg.dispose(); } catch (e) {}
    sourceReg = null;
  }
  ctxRef = null;
};
```

---

## 七、社区分发与远程插件市场规范（`RegistryIndex` JSON）

可在 GitHub / GitLab / 静态站点托管社区插件索引 JSON，用户将其 URL 填入宿主「设置 → 插件与扩展 → 远程插件市场」即可校验 SHA-256 并一键安全安装（防 Zip-Slip 解压）。

### 7.1 `index.json` 格式

```json
{
  "schemaVersion": 1,
  "name": "Cloudy Multi Community Plugins",
  "updatedAt": "2026-12-17",
  "plugins": [
    {
      "id": "community.example.source",
      "name": "社区扩展音源模板",
      "version": "1.0.0",
      "description": "支持开关控制与登录后挂载的扩展曲库",
      "author": "Community",
      "engines": { "cloudy": ">=1.11.0 <2.0.0" },
      "downloadUrl": "https://github.com/<user>/<repo>/releases/download/v1.0.0/community.example.source.zip",
      "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      "permissions": ["network:http", "source:register", "auth:register", "secrets:local"],
      "sources": ["示例曲库"]
    }
  ]
}
```

### 7.2 插件校验、离线测试与可复现打包（`cloudy-plugin` CLI）

仓库内置命令行工具 [cmd/cloudy-plugin](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-plugin/main.go)，无需真实账号或桌面客户端即可完成开发闭环：

```powershell
# 在 cloudy-local 目录下执行
# 1. 创建插件脚手架（template: command | source）
go run ./cmd/cloudy-plugin init ../plugins/examples/my-plugin --id community.demo.tool --name "我的插件" --template command

# 2. 静态审计清单、权限、allowedHosts、configSchema 与文件体积（不执行 JS）
go run ./cmd/cloudy-plugin validate ../plugins/examples/my-plugin

# 3. 使用离线 MockHost（Zero-Account 模拟数据）运行插件 JS、生命周期与清理检查
#    安全提示：`test` 会实际执行插件 JS，不适合用于审查未知来源插件（未知插件请先运行 `validate`）。
#    默认模式阻断一切外部 HTTP 请求；确需联调外部网络时需显式追加 `--allow-network`。
go run ./cmd/cloudy-plugin test ../plugins/examples/my-plugin --run-commands

# 4. 校验通过后生成可复现 ZIP（过滤 .git / node_modules）并输出 SHA-256 与 RegistryEntry 片段
go run ./cmd/cloudy-plugin pack ../plugins/examples/my-plugin --out ./my-plugin.zip
```

### 7.3 来源标注、Ed25519 验签与 GitHub / `plugin.json` 兼容

- **宿主独占溯源存储**：通过远程 `Registry JSON` 或 GitHub 仓库安装时，仅在全部解压、清单/版本/兼容性校验与暂存切换完成后，才由宿主在自有数据目录（`<DataDir>/provenance/<pluginId>.json`）写入安装记录，**不会把插件目录内的自述文件或 `manifest.kind: "official"` 当作可信来源依据**。设置页区分「随安装包内置（宿主确认）」「远程插件源记录（已通过宿主公钥验签）」「远程插件源记录（未验签）」与「安装路径推断（本地/未知来源）」。
- **Ed25519 签名验证（`cloudy.sig`）**：支持对远程索引中的 `signature` 字段以及 GitHub Release 附带的 `cloudy.sig`（原始包字节的 Base64 Ed25519 签名）使用宿主信任公钥验签。验签成功标记 `SignatureVerified` 并记录 `signerId`（例如 `nya-owo/cloudy`），签名损坏或校验失败则直接阻断安装并保留旧版本；有签名但信任密钥集合为空时为 `SignatureUnverified`，已有可信公钥时指定未知密钥 ID 会阻止安装，未提供签名时为 `SignatureNone`。强制验签时仅接受 `SignatureVerified`。注意：**签名仅证明发布者身份与包完整性，插件仍运行在沙盒权限约束中**；`sha256` 仅证明安装包字节与索引条目一致。索引维护方可通过 `revoked: true` / `deprecated: true` 标记问题版本，客户端会阻断安装已撤销条目。
- **GitHub 仓库直装与无版本号索引**：支持直接输入 `owner/repo`（如 `nya-owo/cloudy-netease`）自动解析最新 Release ZIP 与 `cloudy.sig`，也支持上游 `cloudy-plugins` 的无版本号 JSON 数组索引格式（`[{"id": "...", "repo": "owner/repo", ...}]`）。
- **上游 `plugin.json` 兼容与内置网易云解耦（`v1.20.0` 同步 `nya-owo/cloudy` `ccea66b`）**：通过内置 `moejs` ES 模块运行时兼容加载符合 `mygo-music` / Cloudy `ccea66b` 规范的 `plugin.json` 音源插件（支持 `fetch`、`host.storage`、`host.secrets`、`host.crypto`、`requestHeaders` 等），并新增/完善以下契约能力：
  - **`extra` 全链路回传（`A3`）与宽容解码**：播放、歌词、喜欢、歌单增删、下载完整回传插件歌曲的 `extra` 数据；`mygo_compat` 通过 `mygoExtraMap` 将字符串/数字/布尔值统一归一化为 `map[string]string`。
  - **账号、二维码与统一登录中心（`A1`/`A4`/`A7`/`A9`）**：支持 `cloudy.signInMethods`（`{ id, label }`）、`qrImage` 图片二维码、网页登录会话隔离、扫码切 Cookie 即时取消上一轮请求；聚合版统一登录窗口为 QQ 音乐额外挂载原生 `QQ 扫码` 页签，并与 `v12` 插件及音源管理页双向同步登录/退出态（`CallMyGoSetSetting` / `CallMyGoSignOut`）。
  - **设置控件与动态域名（`A5`）**：`type: "file"` 原生文件选择器上限提升至 **`4 MiB`**（向 `setSetting` 传 `{ key, value: name, file: { name, content } }`）；支持 `type: "action"` 操作按钮调用 `action({ key })`；`permissions.network` 与 `requestHeaders[].hosts` 支持 `{setting:key}` 动态域名授权。
  - **彩色会员标签（`A11`）**：支持 `MemberPlan`（`id`/`name`/`level`/`color`/`expires`）与 `Quality.needs`（`label`/`name`/`color`/`plans`）；聚合版仅作彩色标签展示，不硬锁高音质档位。
  - **未配置音源自动隔离**：当插件所有动态域名 `{setting:key}` 均未填写，或运行时返回配置缺失错误（`ErrSetup`）时，自动排除出播放回退并发池、聚合搜索池与搜索顶部标签页；配置保存后自动恢复。
  - **预打包音源适配**：本地 `cloudy-local/plugins/upstream-compat/` 下 5 款音源插件（QQ、酷狗、波点、飞牛、B 站）已统一重写设置页体验（波点 `v1.1.1` 移除 `audition` 试听回退，QQ `v1.1.1` 补齐 `hires` 档位）。
  - 在「设置 → 插件与扩展 → 插件目录与隔离」保留「解耦内置网易云音乐」开关；`netease` 保留源由 `sourceplugin` 通道通过官方签名安装路由加载，禁止第三方包抢占。

### 7.4 API 弃用与版本迁移策略

1. **向后兼容窗口**：同一主版本（`1.x`）内新增命名空间与方法保持 `apiVersion: "1.0"` / `"1.1"` 插件可无修改继续加载；新特性须通过新增字段或 `cloudy.capabilities.has(...)` 检测。
2. **弃用流程**：计划移除的接口需先在文档与 `cloudy-plugin validate` 中保留至少一个大版本警告期，且不静默破坏旧版契约。
3. **升级建议**：社区新插件建议在 `manifest.json` 设置 `"apiVersion": "1.3"`（仅使用 `v1.2` 能力可保留 `"1.2"`），并通过 `engines.cloudy`（如 `">=1.13.0 <2.0.0"`）声明兼容范围。插件市场默认展示「全部」类型插件，并在打开插件页时后台预拉取及 GitHub/Gitee 并行竞速。
