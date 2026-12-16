# Cloudy Multi

基于 [`nya-owo/cloudy`](https://github.com/nya-owo/cloudy)（Go + MyGo 原生 UI）打造的 **网易云音乐 + QQ 音乐双源聚合客户端**，含洛雪（LX）音源兜底、跨源去重/换源、聚合歌单，以及 Android 版（PE）。

当前版本：**v1.05 / 261214**（需求编号 `REQ-054 ~ REQ-065`，见 [CHANGELOG-Multi.md](CHANGELOG-Multi.md)）。

## 仓库结构

| 目录 | 说明 |
|---|---|
| `cloudy-local/` | PC 端（Windows）+ 共享 Go 核心（`internal/`、`cmd/cloudy-mobile-core`），Inno Setup 安装包脚本在 `installer/` |
| `cloudy-android/` | Android PE（Kotlin / Compose），通过 `libcloudycore.so` 复用 Go 核心 |
| `mygo-local/` | 本地 MyGo UI 框架副本（MIT），`cloudy-local/go.mod` 以 `replace => ../mygo-local` 引用 |
| `changelogs/` | 按版本拆分的更新日志（SDD 规格记录） |
| `docs/` | 使用文档与历史交接文档（新手请先看 [PC 版使用说明书](docs/PC-USER-GUIDE.md)） |
| `scripts/` | 统一的构建脚本（PC 安装版 / Android 核心库 / 测试） |

## 快速开始

```powershell
git clone <本仓库地址>
cd cloudy-multi
.\scripts\test.ps1             # Go 单元测试
.\scripts\build-pc.ps1         # 生成 cloudy-local\Cloudy-Multi.exe（安装版 ldflags）
.\scripts\build-android-core.ps1   # 生成 arm64-v8a / x86_64 的 libcloudycore.so
```

完整环境要求与打包流程见 **[BUILDING.md](BUILDING.md)**。

## 协作约定

- **不要提交二进制产物**：`*.exe`、`*.apk`、`*.so`、安装包一律由脚本生成（已写入 `.gitignore`）。
- **不要提交任何凭据**：网易云 `MUSIC_U`、QQ `qm_keyst` 等 Cookie、`.env`、签名密钥。运行时数据位于 `%LOCALAPPDATA%\Cloudy-Installed`，不在仓库内。
- 从 `main` 拉功能分支，通过 Pull Request 合并；提交说明带上 `REQ-xxx` 编号，与 `changelogs/` 对应。
- 涉及用户可见的行为变更，请同步更新 `changelogs/` 当前版本文件。
- PC 与 Android 共用 Go 核心：改了 `internal/` 或 `cmd/cloudy-mobile-core/`，请同时跑 `scripts\test.ps1`，并重编 Android 核心库验证。

## 许可证

- 本项目派生自上游 `nya-owo/cloudy`，沿用 **AGPL-3.0**（见 `cloudy-local/LICENSE`）。向他人分发安装包 / APK 时须同时提供对应源码。
- `mygo-local/` 为 MIT 许可（见 `mygo-local/LICENSE`）。
