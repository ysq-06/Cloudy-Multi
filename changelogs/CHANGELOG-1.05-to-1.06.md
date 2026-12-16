# Cloudy Multi 1.05 → 1.06 更新日志（`v1.06/261216`）

> 发布日期：2026-12-16  
> 上游基线：`nya-owo/cloudy v1.5.2`（`6533ed44`）+ `nya-owo/mygo`（`c02dadf9`）

---

## 一、网络代理设置（`REQ-077`）

- **全局代理管理包**（[proxy.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/netproxy/proxy.go)、[proxy_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/netproxy/proxy_test.go)）：
  - 支持 **跟随系统**（`system`）、**不使用代理（直连）**（`direct`）与 **自定义代理**（`custom`，支持 `http://`、`https://`、`socks5://`、`socks5h://` 及无前缀自动补齐）三种模式。
  - 自动放行本机环回地址（`127.0.0.1`、`localhost`、`::1` 及所有 loopback IP），避免误代理本地 Mobile Core 或回调接口；切换代理时自动关闭旧空闲连接，覆盖 `http.DefaultTransport` 与 AI/LX 运行时独立传输层（[client.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/ai/client.go)、[js_runtime.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/lx/js_runtime.go)、[verify.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/lx/verify.go)）。
- **PC 设置与持久化**（[settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/settings.go)、[app.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/app.go)、[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)）：
  - 新增 `proxyMode`、`proxyURL` 配置项与启动自动生效；在「设置」→「快捷键与窗口」顶部新增 **「网络代理」** 分组，支持即时切换模式、填写并应用自定义代理地址。

---

## 二、网易云损坏 CDN 副本自动校验与节点切换（`REQ-078`）

- **MD5 元数据接入**（[netease.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/netease/netease.go)）：
  - `Stream` 与 `songURLData` 读取并规范化接口返回的 `md5` 字段（32 位小写十六进制）。
- **下载校验与 CDN 节点轮换**（[stream.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/stream.go)、[cache.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/cache.go)、[stream_md5_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/stream_md5_test.go)）：
  - 新增 `startDownloadMD5`：对 `m*.music.126.net` 音频 CDN 在下载完成写入缓存前校验整段 MD5；遇到坏副本（如部分 `m701`/`m801` 节点块清零导致 FLAC `frame.Subframe.parseHeader: non-zero padding`）或非预期 HTTP 状态码/请求失败时，截断临时数据并自动按 `m804 → m702 → m802 → m803 → m801 → m701` 顺序切换未尝试节点重下。
  - 若所有候选节点均校验失败，返回明确的 `errStreamCorrupt`，绝不保留损坏文件到缓存目录；缓存命中读取时若元数据带有 `md5` 也会二次核验，不一致即自动清理重下。

---

## 三、启动恢复静默预载（`REQ-079`）

- **暂停态会话恢复优化**（[player.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/player.go)、[restore_silent_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/restore_silent_test.go)）：
  - `Restore()` 启动暂停态预载失败时不把底层 `Get "https://..."` 原始网络错误挂在底栏红字，保留曲目与恢复进度；点击播放时由 `TogglePlay()` 按原有进度自动重新拉取。

---

## 四、版本升级与双端打包

- PC 安装包升级为 `1.06/261216`（[Cloudy-Multi-Setup-1.06-261216.exe](file:///D:/Cloudy-Multi/Cloudy-Multi-Setup-1.06-261216.exe)，保持原 `AppId` `{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}` 支持覆盖升级）。
- Android PE 升级为 `versionCode = 106`、`versionName = "1.06/261216"`（[Cloudy-Multi-Android-v1.06.apk](file:///D:/Cloudy-Multi/Cloudy-Multi-Android-v1.06.apk)，保持原 `applicationId = "com.cloudy.multi"`），重编双架构 `libcloudycore.so` 同步核心网络代理与 CDN MD5 修复。

---

## 五、Android PE 洛雪音源 TLS 证书池与权限修复（`REQ-080`）

- **独立传输层注入系统根证书**（[proxy.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/netproxy/proxy.go)、[main.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-mobile-core/main.go)）：
  - 新增 `netproxy.SetRootCAs(pool)`：在 `configureSystemCerts()` 加载 Android 系统 CA 证书池后，同步把根证书注入 `http.DefaultTransport` 与 `netproxy.RegisterTransport` 登记的全部独立传输层（涵盖 `internal/source/lx/js_runtime.go` 的 `jsHTTPTransport` 与 `internal/source/lx/verify.go` 的 `verifyHTTPClient`）。
  - 修复此前仅配置 `http.DefaultTransport` 导致 Android 无 Go 默认证书路径时，LX 自定义音源请求因 `x509: certificate signed by unknown authority` 失败、VIP 歌曲兜底失败并回落原生报错无权限的问题。
- **导入后清理旧失败状态**（[handlers.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/cmd/cloudy-mobile-core/handlers.go)）：
  - `importContent` 导入或覆盖音源后同步清除对应音源在 `s.health` 中的旧不可用标记，避免之前因证书或网络失败被缓存跳过的音源无法立即参与取流。

---

## 六、上游同步更新（`nya-owo/cloudy v1.5.2` / `9ff7871 → 6533ed44` + `nya-owo/mygo c02dadf9`）

本版本同步合入官方上游 **30 个 Cloudy 提交** 与 **9 个 MyGo 提交**（保留 `mygo-local` 的 D3D11 歌词字形白线修复）：

- **液态玻璃与窗口交互（`mygo c02dadf9`）**：
  - AMD 显卡（如 RDNA3 驱动分块问题）自动改用 1.4.6 效果着色器绘制液态玻璃，并保留 `MYGO_GLASS_LEGACY=1/0` 手动开关（`#590`）。
  - 窗口失焦时收起气泡提示（`#566`）；切走窗口后播放模式等 Toast 提示照常自动消失（`#570`）。
- **播放器、调性与智能过渡**：
  - MP3 支持按已下载字节中的帧索引精确 seek 到采样点（`#588`）。
  - 分析页与智能过渡调性统一按低音本音计入，并将模板替换为 Albrecht–Shanahan（`#574`、`#579`）；分析页 BPM 按节拍层级对齐并跟上同速读数（`#575`）。
  - 智能过渡保留变速时的低频下潜，平滑 build-up 过渡且仅对高置信度节拍做柔和变速（`#586`、`#587`、`#589`）。
- **歌词与界面体验**：
  - 合并同一时间戳下的双语 LRC 译文行（`#544`）。
  - 抽屉与页面底色跟随所选主题色与封面自适应变化（`#465`）；迷你窗与隐藏窗口时释放视图缓存与封面并在迷你窗播完后销毁主窗（`#464`）。
  - 应用图标支持选回经典的暹罗猫样式（`#567`）；macOS 新增程序坞（Dock）显示开关（`#541`）；Linux 播放页控制按钮与窗口按钮对齐（`#578`）。
- **MCP 自动化增强**：
  - 新增读取与设置当前曲目红心喜欢状态和播放模式（`#557`），新增搜索歌曲及按 ID 播放歌曲和歌单能力（`#138`）。
