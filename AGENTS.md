# AGENTS.md — Cloudy Multi

精简常驻规则（细节按需查阅下方索引，不改上游 `cloudy-local/AGENTS.md`）。

## 仓库与隔离边界

- 主聚合仓：`D:\Cloudy-Multi\cloudy-multi-repo`
  - `cloudy-local/`：Windows x64 Go 桌面端（当前主线）
  - `mygo-local/`：本地魔改 MyGo GUI / D3D11 框架
  - `cloudy-android/`：Android PE 实验端（复用 `cloudy-local/cmd/cloudy-mobile-core/`）
- 聚合版插件仓：`ysq-06/cloudy-plugins`、`cloudy-plugin-*`（`D:\Cloudy-Multi\cloudy-plugins`）
- **纯上游独立插件仓**（严格与聚合版隔离，禁止混用）：`D:\Cloudy-Multi\cloudy-upstream-plugins`、`cloudy-upstream-plugin-*`
- 上游参考：`nya-owo/cloudy`（应用）、`nya-owo/mygo`（GUI/D3D11）

## 构建、测试与发版（PowerShell 5.1）

- 工具：`D:\Cloudy-Multi\.tools\go\bin\go.exe`、Inno Setup 6（`ISCC.exe`）、JDK 17、Android SDK
- 常用 Go 环境变量：`CGO_ENABLED=0`、`GOMAXPROCS=2`、`GOMEMLIMIT=500MiB`、`GOFLAGS=-p=1`
- 定向回归测试（在 `cloudy-local/` 下）：
  - `go test -count=1 ./internal/source/qq ./internal/player ./internal/source/multi ./cmd/cloudy-mobile-core`
  - `go test -count=1 ./internal/app -run '...'`
  - `mygo-local/`：`go test -count=1 ./internal/gpu/d3d11 -run "TestCompatRepaintsExternalDamage|TestSwapChainPresentation"`
- 正式 PC 发版：
  - `scripts\build-pc.ps1` → 编译 `cloudy-local\installer\Cloudy-Multi.iss`
  - `& .\scripts\sign-update.ps1 -Version <v> -PrevArchives @('ver=path.tar.gz',...) -VerifyDeltas`
- PC 测试包：复用标准 `pcfix` 模板（`lzma2/ultra64`、完整「覆盖安装 / 全新安装」向导、Win32 Toolhelp32 退出旧进程、命名 `Cloudy-Multi-Setup-<ver>-<yyMMdd>-test<N>.exe`）。

## 硬红线

- 保持 Inno Setup `AppId={{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}}` 与 `cloudy-local/internal/app/brand.go` 归属链接不变。
- 禁止限制动态壁纸原生输出分辨率（`targetDisplaySize()` 保持原生）。
- 禁止提交 `docs/PR-TASKBAR-LYRICS.md`、构建产物（`*.exe`/`*.apk`/`*.so`）、Cookie、`.env`、私钥；禁止读取或打印 Token / `mygo-update.key`。
- 禁止混用聚合版与纯上游插件仓；禁止用已废弃的 `DisplayDiagnostic` `zip/6` 精简向导打常规测试或正式包。
- 网络：GitHub 走代理 `http://127.0.0.1:7897`（`git credential fill`）；Gitee 直连 `--noproxy '*'`（`$env:GITEE_TOKEN`）。

## 工作流（Compound + RPI）

- **日常修 Bug / 小功能（Compound）**：定位 → 修复 → 补定向回归测试 → 在 `docs/LESSONS.md` 追加 2–4 行经验。
- **上游同步 / 跨模块重构（RPI）**：拆成独立的 Research（只读调研）→ Plan（人工审阅）→ Implement（干净会话执行）三段短会话。
- **批量插件 / 批量单测**：使用精简清单逐项过脚本校验（`check.py` / `go test`）后小步提交。

## 按需阅读索引

- `docs/LESSONS.md`：已验证坑点与回归测试（排查、打包、发版前必看）
- `cloudy-local/AGENTS.md`：上游 UI 规范、设置行约定与测试风格
- `docs/PLUGIN-API-GUIDE.md`、`docs/plugins.zh-CN.md`：Plugin API v1.3 与上游 v1 契约
- `docs/DIFF-VS-UPSTREAM.md`：相对 `nya-owo/cloudy` 的文件级差异
- `docs/v1.14-ui-and-backdrop-spec.md`、`docs/v1.17-taskbar-lyrics-and-playback-spec.md`、`docs/v1.20.2-pc-compat-spec.md`：专项规格
- `BUILDING.md`：环境与构建说明
