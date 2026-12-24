## Cloudy Multi 1.20.2

### QQ 音乐取流与音质探测修复

- **修复 QQ 音乐 `CgiGetVkey` 返回 `code=2000`**：将内置 QQ 音源取流端点从已失效的 `https://u6.y.qq.com/cgi-bin/musics.fcg` 切换为 `https://u.y.qq.com/cgi-bin/musicu.fcg`（`internal/source/qq/qq.go`，同时覆盖 `Stream` 与 `SQStream`）。绿钻用户可正常获取 FLAC 无损 / 320k / 128k，非绿钻用户在免费曲目下可正常获取可用档位且不虚标高音质。
- **跨源音质探测与匹配优化**：
  - `activeSourceFor` 按覆盖 → 路由缓存 → 原曲顺序识别当前活跃源，播放菜单选中标记同步回退到路由缓存档位。
  - `probeLXLevels` 保留插件实际回退返回的可用档位，按档位去重且优先精确匹配。
  - `ensureTrackQualityProbe` 将冷却中的 LX 音源后置而非直接隐藏，避免唯一可播源被吞没。
  - `rankFallbackMatches` 增加 `compactArtistText` 空格/标点归一化，改善如「G.E.M. 邓紫棋」与「G.E.M.邓紫棋」等跨源同曲匹配。
  - `quality-probe` 日志新增安全的 `reason=` 字段（不输出 URL 与凭据）。

### 稳定性、动效与磁盘 I/O 优化

- **修复退出/切换 QQ 账号闪退**：`setQQSession` 与 `signOutQQ` 清空 `a.searches` 后若当前处于搜索页立即重载路由，同时在 `searchPage` 增加 `d == nil` 兜底骨架屏与异步重载，彻底消除空指针崩溃。
- **扫码登录成功回缩动效**：`ui_login_motion.go` 新增 `doneShrink` 逆向圆环回缩阶段，网易云扫码成功后圆环直接回缩至二维码卡片中心头像位置（72×72），消除双头像重影后飞入侧栏头像。
- **动态壁纸本地内存循环（零持续读盘）**：`≤ 64 MiB` 的本地动态壁纸视频改为加载到 `SHCreateMemStream` + `MFCreateMFByteStreamOnStream` 内存流循环播放（超限回退 URL），消除持续读盘占用（硬件 D3D11 单测 `dReadOps=0 dReadBytes=0`）。
- **安装器无 WMI / 无 PowerShell 警告**：`Cloudy-Multi.iss` 退出旧进程改为 Inno Setup 内置调用 Win32 Toolhelp32 API（`CreateToolhelp32Snapshot` / `TerminateProcess`），避免 `taskkill.exe /IM` 在 WMI 异常时卡死，也消除隐藏 `powershell.exe` 触发火绒警告。

### 显示兼容模式与统一体验（`1.20.2` PC/Android 整合）

- **Windows 显示兼容模式**：在「设置 → 外观 → 显示兼容模式」提供开关（重启生效，默认关闭，亦支持 `--display-compat` 启动参数）。开启后主窗口切换为 DXGI BitBlt 整帧重绘、暂停玻璃效果，并附带 `display` / `d3d11` 诊断日志。
- **统一 QQ 登录中心与侧栏账号菜单**：统一「QQ 扫码 / 微信扫码 / 网页登录」入口，完善会话切换时的探测/路由缓存即时重置，独立保留 QQ 与网易云侧栏菜单操作。
- **播放加载预算与重试收敛**：单次加载超时预算 `20s`，聚合版同曲最多自动重试 `2` 次。
- **日语歌词假名注音改进**：完善逐字/逐行/纯文本注音排版与跨行几何分配，并支持独立显隐偏好 `hideFurigana`。
- **Android 端核心与界面同步**：同步多源路由、会话管理与相关单元测试（`cloudy-android/` 与 `cloudy-local/cmd/cloudy-mobile-core/`）。

### 安装与升级说明

- Windows 64 位用户可下载 `Cloudy-Multi-Setup-1.20.2-261224.exe`，已有版本支持应用内增量更新（覆盖 `1.16.4`–`1.16.6`、`1.20.0`、`1.20.1`）；手动覆盖安装会保留全部配置、登录态与歌单。
- **插件提示**：若已从插件市场安装独立 `qq` 插件（`v1.1.0`），请一并更新/替换其中 `STREAM_URL` 为 `https://u.y.qq.com/cgi-bin/musicu.fcg`（避免旧版插件覆盖内置 QQ 取流端点）。
