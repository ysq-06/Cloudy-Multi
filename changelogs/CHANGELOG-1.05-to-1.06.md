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
