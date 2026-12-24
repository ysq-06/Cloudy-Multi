# Cloudy Multi Android (`v1.08/261224`)

Android 端使用 Compose、SaltUI 和 Media3，移动 Go 核心提供网易云、QQ、LX 自定义音源和本地聚合歌单。桌面插件宿主没有编入 Android。

## 1.08 内测

- 发现页进入「音源设置」，可管理音源顺序、启用状态和健康检查，分别设置网易云、QQ 音乐与各 LX 音源的默认音质。LX 配置导入和导出保留分源偏好。
- 播放页打开「音质」时探测当前曲目可用档位，点按档位后按优先级选择音源，长按指定音源，可手动刷新。切换时保留播放进度与暂停状态。
- 开启「失败自动切源」后，优先尝试原平台或手动指定的音源。主源失败时，按优先级并发尝试候选源，最多同时请求 3 个，竞速总时限 8 秒。再开启「音质不足时竞速」，主源未达到目标音质时也会比较备选源。
- 播放出错或持续缓冲 8 秒时可自动切源，每首最多重试 3 次。连续失败两次的源冷却 5 分钟，取消的竞速请求不计入失败。

## 1.07 内测

- 发现页新增最近播放，可回放或清空本机最近 100 首。榜单和精选歌单先读取本地公开缓存，各区独立刷新。
- 当前队列、模式与进度在冷启动时恢复为暂停。仅在实际开始播放后记入最近播放。心动模式重启后保留已获取的队列。
- 播放页可加入本地或 QQ 歌单，长按播放键切换沉浸模式。个性化支持方形、圆形和黑胶封面。系统省电时自动减弱流光。
- UI 与活跃播放共享 PlaybackRuntime。退出界面不打断播放，无界面且停止播放约一分钟后释放控制器和 Go 核心。强行停止应用会终止播放。

## 架构说明

- **嵌入式纯 Go 原生核心 (`libcloudycore.so`)**：
  - 源码位于 `../cloudy-local/cmd/cloudy-mobile-core`（通过 `-tags mobile` 构建，复用桌面版 `internal/source/multi`、`internal/source/lx`、`internal/source/qq`、`internal/netease`）。
  - 通过 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64`（以及 x86_64 模拟器所需的 `GOARCH=amd64`）编译为静态 Linux 可执行文件并放置于 `app/src/main/jniLibs/{arm64-v8a,x86_64}/libcloudycore.so`（Gradle `packaging.jniLibs.useLegacyPackaging = true`）。
  - App 启动时由 `NativeCoreProcessManager` 注入活跃网络 DNS（`CLOUDY_DNS_SERVERS`，兜底 `223.5.5.5`/`119.29.29.29`/`8.8.8.8`）并拉起核心，Go 侧加载 Android `/system/etc/security/cacerts` 系统 CA 证书后监听 `127.0.0.1:0`，所有 HTTP 请求携带进程级随机 `X-Auth-Token` 鉴权。
  - HTTP 接口契约见 [API_CONTRACT.md](docs/API_CONTRACT.md)。
- **Android Kotlin + Jetpack Compose 客户端**：
  - UI 采用 Cloudy 经典深/浅色视觉风格（`Color.kt` / `Theme.kt`、`MiniPlayerBar`、`NowPlayingSheet`）。
  - 后台播放由 Media3 `ExoPlayer` + `MediaSessionService`（`CloudyPlaybackService`）驱动，已配置媒体音频焦点、耳机拔出静音处理与网络唤醒锁。
  - QQ 音乐登录通过内置 WebView 读取 `y.qq.com` 会话 Cookie；网易云支持验证码、账号密码、网页验证和备用 Cookie 导入。

## 本地构建

从本仓库根目录运行。使用 JDK 17、Android SDK 35、Gradle 8.9。系统需提供 Go，或设置 GO_EXE。首次同步依赖需要网络。local.properties 使用本机 SDK 路径，无需入库。

```powershell
$env:GO_EXE = 'D:\Cloudy-Multi\.tools\go\bin\go.exe'
$env:JAVA_HOME = 'C:\Program Files\Java\jdk-17'
$env:ANDROID_HOME = 'D:\Cloudy-Multi\.tools\android-sdk'
$root = $PWD.Path
Push-Location cloudy-local
try {
    & $env:GO_EXE test -count=1 ./cmd/cloudy-mobile-core/...
    if ($LASTEXITCODE -ne 0) { throw 'mobile core tests failed' }
} finally { Pop-Location }
.\scripts\build-android-core.ps1
Set-Location (Join-Path $root 'cloudy-android')
.\gradlew.bat testDebugUnitTest assembleDebug
```

本机也可用 `D:\Cloudy-Multi\.tools\gradle-8.9\bin\gradle.bat` 替代 Wrapper。输出位于 `app/build/outputs/apk/debug/app-debug.apk`。默认包名 `com.cloudy.multi`。加 `-PcloudySmoke` 构建的是独立包 `com.cloudy.multi.smoke`，用于隔离测试，两者的应用数据互不共享。覆盖旧版本前确认签名一致。
