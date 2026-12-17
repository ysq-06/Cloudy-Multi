# Cloudy Multi 1.10 → 1.11 更新日志（`v1.11/261217`）

> 发布日期：2026-12-17

---

## 一、QQ 音乐 QQ / 微信双渠道直接扫码登录（优先扫码 · 保留浏览器备用）

- **原生双通道扫码流程**（[qr_login.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qr_login.go)、[qr_login_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/qq/qr_login_test.go)）：
  - **QQ 扫码（`QRChannelQQ`）**：对接 `ptqrshow` / `ptqrlogin`、`check_sig`、`login_jump`、`oauth2.0/authorize` 与 `QQConnectLogin.LoginServer.QQLogin` 换取 `uin` + `qm_keyst` + `qqmusic_key` 凭据。
  - **微信扫码（`QRChannelWeChat`）**：对接微信开放平台 `connect/qrconnect`、`lp.open.weixin.qq.com/connect/l/qrconnect` 长轮询与 `music.login.LoginServer.Login`（`tmeLoginType=1`）。
- **扫码弹窗与浏览器备用入口**（[qq_login.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/qq_login.go)、[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)、[ui_plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_plugins.go)、[ui_main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_main.go)）：
  - 设置页「QQ 音乐」与插件总览 QQ 卡片默认触发直接扫码弹窗，可在同一弹窗内自由切换 **「QQ 扫码」** 与 **「微信扫码」**，并支持扫码状态回显与刷新。
  - 保留原有独立 Chromium 调试浏览器 / WebView 登录作为备用入口（「使用浏览器 / WebView 登录（备用）」 / 「浏览器登录（备用）」）。

## 二、首页右上角与播放页右上角控件同步

- **播放页补充「迷你窗口」按钮**（[fullscreen.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/fullscreen.go)）：
  - 播放页（Now Playing）右上角与主界面右上角对齐，统一提供 **全屏 → 迷你窗口 → 设置** 控制组合；在播放页点击迷你窗口时先自动退出全屏再呼出迷你条。

## 三、官方多音源插件默认关闭与目录迁至安装目录

- **官方插件改为默认关闭**（[settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/settings.go)、[plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/plugins.go)）：
  - `defaultSettings()` 默认将 `cloudy.official.multisource` 列入 `DisabledPlugins`，首次启动默认不自动加载内置第三方多音源扩展。
  - 去掉 `DisabledPlugins` JSON 序列化 `omitempty` 并在清空禁用列表时保留空数组 `[]`，确保用户在「插件与扩展」手动开启官方插件后可跨重启持久生效。
- **插件默认目录移动至安装目录下**（[plugins.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/plugins.go)）：
  - `pluginsRootDir()` 在桌面运行环境下优先指向可执行文件同级 `<安装目录>/plugins`（安装目录不可写或 `go run` / 单测临时可执行文件目录时安全回退至用户数据目录，单测沙箱继续隔离于 `t.TempDir()`）。
  - `pluginDataDir()`（各插件配置与 DPAPI 加密凭据）继续独立保存于用户数据目录，覆盖安装或卸载升级不会丢失凭据数据。

## 四、插件系统安全性与生命周期优化（GPT-6.3A 专项审查优化）

- **监听器隔离与防误伤**（[runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/runtime.go)、[plugin_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/plugin_test.go)）：
  - 修复 `cloudy.config.onChange(...).dispose()` 误清空全部配置与播放器监听的问题，改为按句柄精确定向移除，并使音源注销 `dispose` 幂等。
  - 无监听回调时跳过冗余配置快照构建。
- **并发与内存开销优化**（[manager.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manager.go)、[http_client.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/http_client.go)、[index.js](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/plugins/official/multisource/index.js)）：
  - 为 `DisabledIDs` 读取加锁保护并用 Map O(1) 查找替代线性扫描 `sourcesMounted`。
  - 优化 `ControlledHTTP` 在 Base64 响应分支中的冗余字符串分配与 `safeDialContext` IP 切片拷贝；简化官方插件内开关与鉴权检测分支。
- **版本号升级至 `1.11`**（[manifest.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/plugin/manifest.go)、[Cloudy-Multi.iss](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/installer/Cloudy-Multi.iss)）。
