# 上游 Cloudy 宿主插件接口放开建议（面向 QQ 源与洛雪源）

本文档整理自真实开发并调试上游兼容插件 `cloudy-plugin-qq`（QQ 音乐）与 `cloudy-plugin-lx`（洛雪自定义音源）过程中遇到的宿主沙盒限制，列出为了在原版 `Cloudy 1.5.5` 中完整支持高质量登录、账号状态刷新与自定义音源导入所需放开的**最小宿主能力集合**。

---

## 一、背景与当前宿主限制

根据当前 `internal/sourceplugin` 与 `internal/app` 实现：

- **设置页与登录解耦缺失**（`internal/sourceplugin/plugin.go`、`internal/app/ui_plugins.go`）：`Account()`、`SignIn()`、`SignOut()` 仅接入了内置网易云主源（`accountSource`）；第三方音源插件虽然能导出 `account` / `signIn` / `signOut`，但在上游设置页没有任何入口触发或展示。
- **`SetSetting` 无法承载长交互登录**：`SetSetting` 默认 30 秒超时、持有插件队列锁（易触发「插件正在处理上一件事，请稍后再试」），且不绑定 `host.signInPrompt` 二维码弹窗。
- **二维码与重定向能力受限**（`internal/music/source.go`、`internal/sourceplugin/host.go`）：`SignInPrompt.QR` 仅支持文本重编码；`host.webSignIn` 共用系统 WebView2 持久化 Cookie，无法清空或隔离旧会话。
- **文件选择与动态域名授权缺失**：`Setting.Type` 仅支持 `text` / `password` / `boolean` / `select`，落雪源导入 `.js` / `.json` 只能依赖粘贴文本，且网络权限无法按导入地址按需授权。

---

## 二、最小必需接口清单（6 项）

### 1. 第三方插件原生 `SignIn` / `SignOut` / `Account` UI 接线与自动刷新（通用）

- **现状痛点**
  插件只能借 `boolean` 设置开关在 `setSetting` 内模拟登录和退出，既无法复用宿主原生二维码弹窗，也无法在登录完成后自动刷新页面上的账号展示。
- **建议契约**
  - 宿主扫描任意已启用音源插件的能力表（`p.Can("account")` / `p.Can("signIn")` / `p.Can("signOut")`），在插件详情卡片自动渲染**当前账号卡片（昵称 / 头像 `imageUrl`）**以及 **「登录 / 退出登录」**按钮。
  - 当 `SignIn()` 或 `SignOut()` 返回时，宿主自动再次调用 `Account()` 并重绘 UI；支持 `signOut` 后同步清理该插件的会话状态。
- **安全边界**
  仅在插件声明的沙盒能力范围内调用既有导出函数，不向插件开放读写宿主全局 UI 状态的权限。

---

### 2. 动作按钮设置项（`type: "action"`）或账号变更通知（`host.emit("accountChanged")`）（通用）

- **现状痛点**
  当前设置项只有状态型控件，做“查看登录状态”“立即退出 / 清除 Cookie”“一键测速”只能用 `boolean` 开关抛错回弹来变相提示；后台轮询完成登录后也无法通知宿主刷新状态。
- **建议契约**
  ```json
  {
    "key": "clearLogin",
    "label": "退出登录 / 清除 Cookie",
    "help": "清除本地保存的 QQ 音乐凭据",
    "type": "action",
    "buttonLabel": "退出并清除"
  }
  ```
  - 点击 `action` 按钮时触发插件逻辑（例如 `setSetting({ key, value: "trigger" })` 或专有 `runAction(key)`），正常返回字符串时宿主弹窗/Toast 提示结果。
  - 同时开放 `host.emit("accountChanged")`（或 `host.refreshAccount()`），允许后台异步登录完成后主动通知宿主重拉 `account()`。
- **安全边界**
  事件名白名单限制（仅允许 `"accountChanged"` 等少量宿主受控事件），并对通知频率做防抖节流。

---

### 3. `SignInPrompt` 支持直接展示图片二维码（QQ 源原生双码登录必备）

- **现状痛点**
  微信 QRConnect 可提取 `uuid` 后用 `https://open.weixin.qq.com/connect/confirm?uuid=...` 交给宿主生成二维码，但 **QQ 号扫码（`ptqrshow`）** 由腾讯直接返回 PNG 图像字节流，无法还原为纯文本由宿主重新编码。
- **建议契约**
  在 `music.SignInPrompt` 中增加图片字段（或兼容 `qr` 传入 `data:image/...`）：
  ```json
  {
    "qrImage": "data:image/png;base64,iVBORw0KGgo...",
    "text": "请使用手机 QQ 扫描二维码登录",
    "name": "已扫码，请在手机确认"
  }
  ```
- **安全边界**
  宿主限定仅解码 `data:image/png;base64,` / `data:image/jpeg;base64,`（禁止任意远程 URL 或 HTML 注入），限制最大体积（如 `<= 512 KB`）并用原生图片解码器渲染。

---

### 4. 受控 `fetch` 手动重定向与 `Set-Cookie` 读取 / `webSignIn` 无痕模式（QQ 源必备）

- **现状痛点**
  1. QQ 扫码 OAuth 换票链（`check_sig` → `login_jump` → `authorize`）要求拦截 `302` 响应的 `Location` 并按 `Domain` 过滤 `Set-Cookie`（只取 `.graph.qq.com` 的 `p_uin`、`p_skey`、`pt_oauth_token`，忽略同响应中的清空 Cookie）。
  2. 若保留 `host.webSignIn` 网页登录，现行 WebView2 共用持久化 Cookie，只要曾经登录过就会瞬间自动命中旧 QQ 账号并秒关窗口，用户无法选号或换号。
- **建议契约**
  - **纯接口方案**：在请求主机的 `permissions.network` 授权清单内，允许 `fetch(url, { redirect: "manual" })` 返回 `status: 302`、暴露 `res.headers.get("location")` 以及 `res.headers.getSetCookie()`。
  - **网页兜底方案**：为 `WebSignIn`（`internal/sourceplugin/host.go`）新增：
    ```json
    {
      "url": "https://y.qq.com/",
      "cookiesOf": "https://u.y.qq.com/",
      "until": ["qqmusic_key", "uin"],
      "ephemeral": true
    }
    ```
    启用 `ephemeral: true`（或 `clearCookies: true`）时使用独立无痕 WebView 会话，不继承已有登录 Cookie。
- **安全边界**
  - `redirect: "manual"` 的 `Location` 若继续请求仍受 `permissions.network` 校验约束，不会绕过域名白名单。
  - `Set-Cookie` 仅向拥有该站点 `permissions.network` 权限的插件返回当次请求头，不读取其他插件或全局浏览器数据。

---

### 5. 原生文件选择设置项（`type: "file"`）（落雪 LX 源必备）

- **现状痛点**
  落雪自定义音源（`.js` 脚本 / `.json` 配置）体积通常数 KB 至数十 KB；没有文件选择器时，用户只能用文本编辑器打开脚本整段复制到设置文本框中，易触发剪贴板截断或格式错误。
- **建议契约**
  ```json
  {
    "key": "scriptFile",
    "label": "导入落雪音源脚本",
    "help": "选择本地 .js 或 .json 音源文件",
    "type": "file",
    "accept": [".js", ".json"]
  }
  ```
  用户选中文件后，宿主读取文件内容并以 `{ "name": "<filename>", "content": "<utf8-text>" }` 传给 `setSetting`。
- **安全边界**
  由宿主控制弹窗选择与文件读取（限制单文件最大字节数，如 `<= 2 MB`，校验 UTF-8 文本），插件始终**不具备任意文件系统路径访问权限**。

---

### 6. 用户确认式动态网络域名授权（落雪 LX 源最小权限化必备）

- **现状痛点**
  落雪插件在编译打包时无法预知用户将来导入哪家第三方解析接口域名（如 `https://example-lx-api.com`），被迫在 `plugin.json` 中声明 `"network": ["*"]`，导致权限提示过于宽泛。
- **建议契约**
  支持以下任一种机制：
  - **动态宿主绑定**（类似现有 `requestHeaders` 的 `{setting:key}` 语法）：允许设置项值中的 URL 主机自动受控绑定；或
  - **运行时单次授权提示**：开放 `await host.requestNetwork(["api.example.com"])`，由宿主弹窗请用户确认放行后写入该插件的持久化授权列表。
- **安全边界**
  仅在用户显式导入或弹窗点击「允许」后放行具体 `host`（禁止直接通过此接口申请 `"*"` 通配符），并支持在插件权限详情页随时撤销。

---

## 三、推荐实施优先级

| 优先级 | 放开能力 | 主要受益对象 | 预期效果 |
| :--- | :--- | :--- | :--- |
| **P0（最先落地）** | 1. 第三方插件 `SignIn` / `Account` / `SignOut` 原生 UI 与自动刷新 | QQ / 酷狗 / 波点 / B 站 / 落雪 | 统一登录入口，彻底告别开关模拟与手动查状态 |
| **P0（最先落地）** | 3 & 4. `SignInPrompt` 图片二维码 + `fetch` 受控 `manual` 重定向（或 `webSignIn.ephemeral`） | QQ 音乐 | 支持原生 QQ 号 + 微信双扫码，网页登录也可自由换号 |
| **P0（最先落地）** | 5. 设置项 `type: "file"` | 洛雪自定义音源 | 一键导入 `.js` / `.json`，免去整段文本复制 |
| **P1（体验与安全完善）** | 2. `action` 按钮 / `accountChanged` 事件 | 全部音源插件 | 支持测试连接、清除缓存、后台异步更新账号状态 |
| **P1（体验与安全完善）** | 6. 用户确认式动态网络授权 | 洛雪 / 第三方自定义 API 插件 | 摆脱 `"*"` 全局网络权限，落实最小授权原则 |
