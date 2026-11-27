# cloudy-dev MCP

让 Claude Code、Codex 直接操作 Cloudy：读页面和控件、点按钮、输入、放歌、截图，也能跑源码回归。默认操作的是你自己正在用、已经登录网易云账号的 Cloudy。窗口藏在托盘里或最小化时同样能用，而且不会动你的鼠标和键盘。

## 工作方式

AI 控制是隐性的，设置里没有开关。Cloudy 一启动就在 `%TEMP%\cloudy-automation.sock` 上监听，只有你的 Windows 账户能连上。放在临时目录，是因为这台电脑上 AppData 里其他目录的 Unix 套接字会报“参数无效”，框架的单实例锁也放在临时目录。

MCP 服务器 `cloudy-dev-mcp.exe` 连到这个套接字，把下面这些工具提供给 AI。

| 工具 | 作用 |
| --- | --- |
| `app_state` | 当前页面、登录账号、正在播放、播放队列、各窗口是否可见或最小化 |
| `app_action` | 跳转页面、打开设置或正在播放、播放、暂停、切歌、跳转进度、调音量、迷你窗口、桌面歌词，以及显示、隐藏、最小化窗口 |
| `ui_inspect` | 读取窗口里的控件：编号、角色、文字、位置、可用动作 |
| `ui_input` | 点击、双击、右键、移动、拖动、滚动、按键、输入文字，或执行控件动作 |
| `ui_capture` | 把窗口画面保存成 PNG，也可以直接返回图片 |
| `app_session` | 连接、启动或断开 Cloudy（见下） |
| `workspace_info`、`run_checks`、`capture_scene` | 核对工作树，跑歌词或正在播放回归，生成固定场景截图 |

其他工具在没有会话时会自己去连你的 Cloudy。`app_session` 用来决定连哪一个：

- `{"action":"start"}`：连你的 Cloudy。它没在运行就先启动已安装的版本，加 `"background":true` 时启动后直接藏在托盘里。
- `{"action":"start","source":"worktree"}`：Cloudy 没在运行时，按配置的工作树构建一份，用你的数据和登录启动。版本号会比工作树高一个补丁号并带 `-dev`，所以不会弹更新。
- `{"action":"start","profile":"isolated"}`：按工作树构建一份隔离的、未登录的 Cloudy，和你的 Cloudy 同时运行，MCP 退出时一起退出。之后工具不会再自动改连你的 Cloudy，测试动作不会落到你的账号上。它默认藏在托盘里（托盘图标照常显示）并且静音，加 `"visible":true` 显示窗口，加 `"audible":true` 出声。

## 静默操作

- 输入不动你的鼠标和键盘，窗口藏在托盘里或最小化时也能读、能点、能截图。
- `show`、`restore` 默认只显示窗口，不抢焦点，也不挡在你正在用的窗口前面。加 `"focus":true` 才会激活窗口。
- 这些操作会影响窗口以外的地方：放歌会出声，用在你的 Cloudy 上还会改播放队列和听歌记录；迷你窗口和桌面歌词会出现在桌面上；菜单里的「复制」会写剪贴板；「打开文件夹」会打开资源管理器。MCP 的说明要求 AI 在你的 Cloudy 上只有你要求时才放歌或改账号内容，并在操作前说明会有哪些影响。

## 注意

- 指针输入分批送达，按下、每段移动和松开之间隔约两帧，和真人操作一样，进度条这类控件才能正常响应。
- 「正在播放」静止 3 秒后会进入安静模式（`app_state.now_playing_calm`），这时第一次按下只负责唤醒。先移动两次指针，等控件坐标稳定后再点或拖。
- 打开「正在播放」时，底部播放栏和面板里会短暂各有一根「播放进度」，等只剩一根再操作。
- 窗口在后台时，每次输入后会补画一帧，动画按真实时间推进。
- 截图是 CPU 重画的最后一帧。已经上传到显卡、内存里不再保留的图片会画成透明。

## 安装和注册

```powershell
cd mcp
$env:GOWORK = 'off'
go build -trimpath -o "$env:LOCALAPPDATA\cloudy-dev-mcp\cloudy-dev-mcp.exe" .
claude mcp add-json --scope user cloudy-dev '{"type":"stdio","command":"C:/Users/<你>/AppData/Local/cloudy-dev-mcp/cloudy-dev-mcp.exe","args":["-root","<Cloudy 工作树>","-go","<go.exe>","-gowork","<go.work 或 auto>","serve"]}'
```

Codex 在 `~/.codex/config.toml` 里加一段 `[mcp_servers.cloudy-dev]`，`command` 和 `args` 同上，`tool_timeout_sec = 900`（第一次构建工作树要几分钟）。

## 验收

```powershell
node mcp/verify-live.mjs
```

脚本会启动一份隔离的 Cloudy，依次验证读控件、点击、中文输入、键盘、滚动、播放、暂停、跳转、拖动进度条、音量、右键菜单、截图、迷你窗口、桌面歌词，以及窗口隐藏和最小化时的读取、点击和截图，最后关闭这份 Cloudy。用环境变量 `CLOUDY_GO` 和 `CLOUDY_GOWORK` 指定 Go 和工作区文件。
