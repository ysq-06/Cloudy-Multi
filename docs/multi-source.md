# 多源接入（QQ 音乐 + 网易云）

这份文档说明 `internal/music`、`internal/music/lrc`、`internal/source/*` 是怎么来的、
为什么这样放，以及怎么验证。

## 为什么在仓库里而不是独立模块

Go 的 `internal/` 规则只允许**同一个模块**内的代码导入它。`internal/netease`
是 Cloudy 十年积累的那套 eapi 实现（登录、加密、风控回退、云盘、评论都在里面），
独立模块无法 `import` 它，只能复制或搬进来。

搬进来的好处是：网易云源不需要重写加密，直接调
`netease.Search` / `netease.SongURLContext` / `netease.Lyrics`，
登录态用 Cloudy 自己的会话，行为与主程序完全一致。

## 目录

```
internal/music/           中性模型与 Provider 契约（UI 只认这里）
internal/music/lrc/       LRC 解析与翻译合并（两个源共用）
internal/source/netease/  适配器：包装 internal/netease
internal/source/qq/       QQ 音乐源（自带 sign，不依赖第三方包）
```

命名说明：解析器放在 `internal/music/lrc` 而不是 `internal/lyrics`，
因为后者已经是 Cloudy 自己的歌词包，重名会冲突。

## 契约

`music.Provider` 五个方法：`Search` / `Stream` / `Lyrics` / `Playlists` / `PlaylistTracks`。
目前两个源都实现了前三项；歌单相关返回 `ErrNotSupported`，等 P1 再接。

两个错误语义是刻意留的：

- `ErrNoPermission`：登录了但没这个音质/这首歌的权限（网易云的 `ErrUnavailable`、QQ 的空 `purl`）
- `ErrNeedLogin`：压根没登录

UI 要靠它们区分"该提示开会员"还是"该提示登录"。

## 验证

```bash
# 单元测试（不联网）
go test ./internal/music/... ./internal/source/...

# 真网：搜索 + 取流 + 歌词
MULTI_LIVE=1 go test ./internal/source/netease/ -run TestAdapterLive -v
```

2026-11-25 实测：`Search` 返回 3 条，`Stream` 取到 `m701.music.126.net` 地址，
`Lyrics` 解析出 65 行。

## 还没做的

- UI 没有接这套契约：`internal/app` 仍然直接用 `netease.Track`，
  要切过去得改 200 个文件，建议按视图逐步替换
- QQ 源没有登录流程（当前靠环境变量或手动 cookie）
- 歌单、逐字歌词、音质自动降级

## 接入界面（P0-2）

界面没有大改，只替换了两个已有的函数变量——它们本来就是给测试留的口子：

| 位置 | 原值 | 改为 |
|---|---|---|
| `internal/app/ui_search.go` `searchResults` | `netease.SearchPage` | `multiBridge.SearchPage` |
| `internal/player/player.go` `songURL` | `netease.SongURLContext` | `multiBridge.Stream` |
| `internal/player/player.go` `lyricsOf` | `netease.LyricsWithRoman` | `multiBridge.Lyrics` |

接线在 `internal/app/multi_source.go`（5 行），播放器多了一个
`SetSourceResolvers` 用于替换取流与歌词。

**对网易云零影响**：网易云的曲目 ID 原样保留、不登记，取流和歌词仍走
Cloudy 自己的路径。只有 QQ 的曲目会进登记表，并用负数合成 ID。

## 曲目 ID 怎么处理

QQ 的曲目 ID 是 14 位字符串（如 `0042rlGx2WHBrG`），装不进
`netease.Track.ID`（int64）。做法是算一个稳定的负数 ID：

```
synth("qq", "0042rlGx2WHBrG") = -3764480280746925658
```

负数保证不会撞上网易云的正数 ID；同一个曲目每次算出来都一样。
反向映射存在内存里，进程重启后失效——重启后重新搜一次就恢复，
但**历史记录里旧的合成 ID 会指向空**。这是当前明确的限制。

## 怎么跑

```bash
go build -o Cloudy-multi.exe .

# QQ 凭据：环境变量优先，其次读文件
#   %APPDATA%\music3\qq-cookie      内容形如 uin=o123456; qm_keyst=...
```

没有凭据也能跑：搜索只返回网易云的结果，QQ 那侧被服务端限流（`2001`），
桥会静默跳过，不影响整体。

## 已知限制

- **来源只能用专辑名后缀看出来**（`专辑 · QQ`），因为界面没有显示源的位置
- **发现页榜单已合并**（网易云 65 + QQ 9）；每日推荐、我的歌单、播放历史仍是网易云（见 `qq-parity.md`）
- **翻页只翻网易云**：`Provider.Search` 没有 offset，第二页起交给 Cloudy 自己
- **QQ 登录**：设置 → 账号 → QQ 音乐，借系统浏览器走官方登录，程序自己读回 cookie
- **歌单只在"打开"这一层接通**：发现页能点进去，但"我的歌单"列表里不会出现 QQ 的歌单
- **会员曲目会失败**：QQ 返回空地址时显示"这首歌暂无版权"，
  界面不会提示"该开绿钻"——需要分辨 `ErrNoPermission` 的文案
- **音质分源**：设置里「播放音质」只管网易云，「QQ 音乐音质」只管 QQ（最高 320k）

## 依赖与环境

构建需要拉 `github.com/nya-owo/mygo` 和 `golang.org/x/*`。受限网络下：

```bash
export GOPROXY=https://goproxy.cn,direct
export GOPRIVATE=github.com/nya-owo
export GOSUMDB=off
```
