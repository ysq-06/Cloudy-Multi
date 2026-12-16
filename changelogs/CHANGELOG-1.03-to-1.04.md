# Cloudy Multi 更新日志：`1.03 → 1.04`（`v1.04/261212`）

- **发布版本**：`1.04/261212`（Windows 文件版本 `1.4.2612.12`）
- **更新日期**：2026-12-12
- **适用范围**：从 `v1.03/261212` 升级至 `v1.04/261212`
- **对应安装包**：[Cloudy-Multi-Setup-1.04-261212.exe](file:///D:/Cloudy-Multi/Cloudy-Multi-Setup-1.04-261212.exe)

---

## 一、`goja` 沙箱兼容性扩展、请求配额与运行时熔断（`REQ-050`）

1. **JS 运行时兼容性补齐**（[script.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/script.go)、[js_runtime.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/lx/js_runtime.go)）
   - `console` 补充 `group`、`groupEnd`、`groupCollapsed`、`table`、`dir`、`time`、`timeEnd`、`trace`，兼容调用分组日志的社区脚本（如 `Huibq`、`ikun`、`gdstudio` 系列等）。
   - 解析脚本头部 `@name`、`@version`、`@author`、`@description`、`@homepage` 并完整填入 `globalThis.lx.currentScriptInfo`。
2. **沙箱资源配额防护**
   - 限制单次 `ExecuteScriptStream` 内 `lx.request` / `fetch` 总 HTTP 请求次数上限为 **12 次**（超出直接返回 `lx-js: 请求次数超限`），结合单次响应体 `2 MiB` 上限防止异常循环脚本耗尽协程与带宽。
3. **运行时连续失败熔断器**（[multi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/multi.go)、[fallback.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/fallback.go)、[lx_source.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/lx_source.go)）
   - 任意洛雪音源在播放取流时若**连续失败 3 次**，自动开启 **10 分钟**运行时熔断隔离，期间取流路由直接跳过；用户点击单源「测速」畅通或运行「检测全部畅通性」后自动清除熔断状态。

---

## 二、播放链路透明化与单曲「换下一音源播放」（`REQ-051`）

1. **精确音源与音质提示**（[multi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/multi.go)、[multi_source.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/multi_source.go)）
   - 新增 `PlaybackRoute`（记录实际命中的 `SourceID` / `SourceName` / `Level` / `Format`）与 `SetOnRoute` / `LastRoute`。
   - 命中洛雪音源、跨源换源或手动切换音源起播时，顶部提示改为明确展示 **「已通过『具体音源名称』(Hi-Res / FLAC / 320k / 128k) 播放」**。
2. **单曲右键菜单「换下一音源播放」**（[ui_songmenu.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_songmenu.go)、[cache.go](file:///D:/Cloudy-Multi/cloudy-local/internal/player/cache.go)）
   - 在任意在线曲目的右键 / 更多菜单首组加入 **「换下一音源播放」**。
   - 点击后将当前曲目正在使用的音源加入本曲跳过列表（`Bridge.SkipCurrentSource`），并自动清理该曲磁盘试听/音频缓存（`Cache.DropTrack`）后按剩余优先级顺序重新起播下一可用音源；全部源用尽时自动重置循环。

---

## 三、未登录游客模式降级展示与配置 `.bak` 自动备份恢复（`REQ-052`）

1. **未登录状态首页优雅降级**（[ui_main.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_main.go)、[ui_pages.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/ui_pages.go)）
   - 即使未登录导致网易云精选歌单拉取受限，只要 QQ 榜单可用就正常渲染首页与排行榜，不再被整页错误提示阻塞，并在首页顶部显示游客模式提示横幅；彻底断网时提供更明确的未登录引导文案。
2. **配置版本化、原子写入 `.bak` 备份与损坏自愈**（[atomic.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/atomic.go)、[settings.go](file:///D:/Cloudy-Multi/cloudy-local/internal/app/settings.go)、[local_playlist.go](file:///D:/Cloudy-Multi/cloudy-local/internal/source/multi/local_playlist.go)）
   - 为 `settings.json`（`schemaVersion: 2`）与 `aggregated-playlists.json`（`schemaVersion: 1`）增加保存前自动备份为 `.bak` 机制；当主配置文件因异常关机损坏或缺失时，自动从 `.bak` 恢复既有设置与聚合收藏歌单。

---

## 四、网易云主域（`music.163.com`）连接异常自动容灾切换（`REQ-053`）

- **问题修复**（[netease.go](file:///D:/Cloudy-Multi/cloudy-local/internal/netease/netease.go)、[weapi.go](file:///D:/Cloudy-Multi/cloudy-local/internal/netease/weapi.go)）：修复部分网络环境下 `music.163.com` 单节点超时/断连导致首页私人雷达封面空白、左侧个人歌单/榜单/歌词长期转圈或加载失败的问题。
- **主备域名自动切换与健康粘滞**：当 `music.163.com` 在 `5` 秒内握手超时或断连时，自动携带用户会话 Cookie（`MUSIC_U` / `__csrf`）无缝切换至 `interfacepc.music.163.com` / `interface.music.163.com` 重试，并在 `5` 分钟内粘滞使用已验证畅通的备用接口域名。

