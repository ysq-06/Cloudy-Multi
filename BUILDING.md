# 构建指南

所有命令均为 **Windows PowerShell 5.1** 写法（不要用 `&&` / `||` 链接命令）。

## 环境要求

| 工具 | 版本 / 说明 |
|---|---|
| Go | 与 `cloudy-local/go.mod` 的 `go` 行一致（当前 `1.27.3`）。不在 PATH 时设置 `$env:GO_EXE = 'C:\path\to\go.exe'` |
| JDK | 17（Android 构建） |
| Gradle | 仓库自带 wrapper：`cloudy-android\gradlew.bat`（当前使用 Gradle 8.9） |
| Android SDK | 在 `cloudy-android\local.properties` 写 `sdk.dir=...`（该文件已被忽略，不入库） |
| Inno Setup 6 | 仅打 PC 安装包时需要，`ISCC.exe` |

## PC 端

```powershell
.\scripts\test.ps1          # 单元测试
.\scripts\build-pc.ps1      # 生成 cloudy-local\Cloudy-Multi.exe
```

`build-pc.ps1` 固定使用「安装版」链接参数，请勿手工省略：

```
-H windowsgui -s -w
-X netease-music-mygo/internal/distprofile.mode=installed
-X netease-music-mygo/internal/app.qqCommentsExperiment=on
-X netease-music-mygo/internal/app.qqSQExperiment=on
```

`distprofile.mode=installed` 会把配置与登录态隔离到 `%LOCALAPPDATA%\Cloudy-Installed`，不会碰上游版本的 `%APPDATA%\Cloudy`。

### 打安装包

```powershell
Copy-Item cloudy-local\Cloudy-Multi.exe cloudy-local\installer\build\Cloudy-Multi.exe -Force
& "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe" cloudy-local\installer\Cloudy-Multi.iss
```

产物在 `cloudy-local\installer\build\`。**请勿修改 `Cloudy-Multi.iss` 里的 `AppId`**，否则新版无法识别旧版安装目录。

## Android 端

Android 通过 Go 核心的 `libcloudycore.so` 工作，`.so` 不入库，需要先生成：

```powershell
.\scripts\build-android-core.ps1   # 输出到 cloudy-android\app\src\main\jniLibs\{arm64-v8a,x86_64}\
cd cloudy-android
.\gradlew.bat testDebugUnitTest assembleDebug --no-daemon
# APK: cloudy-android\app\build\outputs\apk\debug\app-debug.apk
```

注意：核心库**必须**以 `GOOS=linux CGO_ENABLED=0 -tags mobile` 交叉编译，**不要**用 `GOOS=android`（脚本已固定）。

## 与上游同步

```powershell
git remote -v                      # upstream 指向 nya-owo/cloudy，push 已禁用
git fetch upstream
git merge upstream/main            # 在功能分支上合并并解决冲突，再走 PR
```

## 提交前自检

- [ ] `.\scripts\test.ps1` 通过
- [ ] `git status` 中没有 `*.exe` / `*.apk` / `*.so` / Cookie / `.env`
- [ ] 用户可见变更已写入 `changelogs/`
