# Cloudy Multi Android (`v1.04/261212`)

Android 客户端将桌面端 Cloudy Multi（网易云 + QQ 音乐双端聚合、纯 Go `goja` 落雪自定义音源沙箱、本地聚合歌单与 `.bak` 容灾、音质自动择优、30 秒试听拦截、连续失败熔断、单曲切换音源与网易云域名自动故障转移）完整移植到移动端。

## 架构说明

- **嵌入式纯 Go 原生核心 (`libcloudycore.so`)**：
  - 源码位于 `../cloudy-local/cmd/cloudy-mobile-core`（通过 `-tags mobile` 构建，复用桌面版 `internal/source/multi`、`internal/source/lx`、`internal/source/qq`、`internal/netease`）。
  - 通过 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64`（以及 x86_64 模拟器所需的 `GOARCH=amd64`）编译为静态 Linux 可执行文件并放置于 `app/src/main/jniLibs/{arm64-v8a,x86_64}/libcloudycore.so`（Gradle `packaging.jniLibs.useLegacyPackaging = true`）。
  - App 启动时由 `NativeCoreProcessManager` 注入活跃网络 DNS（`CLOUDY_DNS_SERVERS`，兜底 `223.5.5.5`/`119.29.29.29`/`8.8.8.8`）并拉起核心，Go 侧加载 Android `/system/etc/security/cacerts` 系统 CA 证书后监听 `127.0.0.1:0`，所有 HTTP 请求携带进程级随机 `X-Auth-Token` 鉴权。
  - HTTP 接口契约见 [API_CONTRACT.md](docs/API_CONTRACT.md)。
- **Android Kotlin + Jetpack Compose 客户端**：
  - UI 采用 Cloudy 经典深/浅色视觉风格（`Color.kt` / `Theme.kt`、`MiniPlayerBar`、`NowPlayingSheet`）。
  - 后台播放由 Media3 `ExoPlayer` + `MediaSessionService`（`CloudyPlaybackService`）驱动，已配置媒体音频焦点、耳机拔出静音处理与网络唤醒锁。
  - QQ 音乐登录通过内置 WebView 读取 `y.qq.com` 会话 Cookie；网易云支持扫码与 Cookie 导入。

## 在 Android Studio 中打开

1. 启动 Android Studio，选择 **Open** 并打开 `D:\Cloudy-Multi\cloudy-android`。
2. `local.properties` 已配置便携 SDK 路径（`D:\Cloudy-Multi\.tools\android-sdk`）；若使用 Android Studio 自带 SDK，在 **File -> Project Structure -> SDK Location** 或 `local.properties` 中更新 `sdk.dir`。
3. 需联网同步 Gradle 与 Maven 依赖（已在 `settings.gradle.kts` 配置阿里云镜像加速）。
4. 连接真机（ARM64 架构）或启动 arm64-v8a 模拟器，点击 **Run 'app'**。

## 命令行构建说明（Windows PowerShell）

### 1. 重新交叉编译 Go 原生核心（仅当修改 `cloudy-local` 后需要）

```powershell
$env:PATH = "D:\Cloudy-Multi\.tools\go\bin;$env:PATH"
$env:GOPROXY = "https://mirrors.aliyun.com/goproxy/,direct"
$env:GOPRIVATE = "github.com/nya-owo"
$env:GOSUMDB = "off"
$env:GOOS = "linux"
$env:GOARCH = "arm64"
$env:CGO_ENABLED = "0"
Set-Location 'D:\Cloudy-Multi\cloudy-local'
go build -tags mobile -trimpath -ldflags "-s -w" -o ..\cloudy-android\app\src\main\jniLibs\arm64-v8a\libcloudycore.so .\cmd\cloudy-mobile-core
```

### 2. 运行单元测试与构建 Debug APK

```powershell
$env:JAVA_HOME = "C:\Program Files\Java\jdk-17"
$env:ANDROID_HOME = "D:\Cloudy-Multi\.tools\android-sdk"
Set-Location 'D:\Cloudy-Multi\cloudy-android'
& 'D:\Cloudy-Multi\.tools\gradle\gradle-8.11.1\bin\gradle.bat' testDebugUnitTest assembleDebug --no-daemon
```

产物输出路径：`app/build/outputs/apk/debug/app-debug.apk`（已同步分发一份至 `../Cloudy-Multi-Android-v1.04.apk`）。
