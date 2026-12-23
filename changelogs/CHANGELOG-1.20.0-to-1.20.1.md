# Cloudy Multi 1.20.0 → 1.20.1 更新日志（`v1.20.1/261224`）

> 发布日期：2026-12-24  
> 上一正式版：`v1.20.0`（`807a9ff`）

---

## 一、内存与性能优化

- **系统媒体控件（SMTC）封面缩放**（`plugin_cover.go`）：优先请求 `512px` 封面，上限 `32 MB → 16 MB`，超过 `256 KB` 自动缩放为 ≤ `512×512` JPEG（Quality `88`）。通过 `heap.pprof` 实测，彻底消除单张原始 PNG 在 `io.ReadAll` + `NowPlayingModule.Set` + `windows.setNowPlaying` + `png.readImagePass` 链路中产生的 **`39.13 MB`** 驻留，Go 活跃堆从 **`84.29 MB` 降至 `43.19 MB`（`-48.8%`）**。
- **LX `goja` Worker 与大脚本编译缓存回收**（`internal/source/lx/js_runtime.go`）：空闲超时 `5 分钟 → 90 秒`；`> 100 KB` 的大混淆脚本在 Worker 退出或隐藏至托盘时同步淘汰 `compiledProgramCache`；小脚本保留缓存以兼顾低 CPU。
- **温和 GC 与空闲堆归还**（`mem_release.go`）：未设置 `GOGC` 时设为 `75`；`quietCheck()` 增加 `HeapIdle - HeapReleased >= 32 MB` 异步 `FreeOSMemory()` 条件；`mem-diag` 日志扩展 `heapInuseMB`/`heapIdleMB`/`heapRelMB`/`idleUnrelMB`/`numG`。保留零开销按需文件触发 `dump-heap.trigger`。
- **首页推荐歌单缓存**（`home_custom.go` / `app.go`）：`dailyRecommendedPlaylists()` 增加结果缓存，消除每帧重复 `slices.Clone([]music.Playlist)` 分配。
- **音质探测缓存收敛**（`multi_media.go`）：`probes` 上限 `128` 条（淘汰最旧），TTL 调整为 `10m` / 空结果 `2m`；`routeCacheMaxEntries` 调至 `256`。

## 二、稳定性修复

- 修复音源登录页 `qrTile` 在 `old == nil` 且 `now.Before(at)` 时解引用 `old.code.Size` 导致闪退的问题（`ui_login_qr.go`、`ui_login_qr_nil_test.go`），已同步向上游提交 PR [`nya-owo/cloudy#739`](https://github.com/nya-owo/cloudy/pull/739)。

## 三、实机验证数据（`test3`，无动态壁纸）

| 指标 | 优化前 (`1.16.7`/开壁纸) | `test2`（修复前） | `test3`（修复后） |
|---|---:|---:|---:|
| Go 活跃堆 (`pprof`) | — | `84.29 MB` | **`43.19 MB`** |
| `goHeapSysMB` | `381.5 MB` | `357.4 MB` | **`188.7 MB`** |
| `PrivateMemory` | `1033.7 MB` | `1005.9 MB` | **`332.6 MB`** |
| `WorkingSet` | `474.4 MB` | `423.9 MB` | **`303.0 MB`** |
