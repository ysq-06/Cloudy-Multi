# QQ 源对网易云的能力对照

Cloudy 给网易云做的能力（`internal/netease` 的公开接口，80 多个函数），
按"聚合播放器"的需要分成几档。✅ 已实现　⛔ 接口不可用　◐ 部分　— 没做

## 一、搜与播（聚合播放器的地基）

| 网易云能力 | QQ | 说明 |
|---|---|---|
| `Search` 搜歌曲 | ✅ | 见下 |
| `SearchPage` 分类搜索（专辑/歌手/歌单/用户/播客） | — | 只做了搜歌；其余类型仍走网易云 |
| `SearchSuggest` 搜索建议 | — | QQ 有 smartbox 接口，未接 |
| `SongURL` 取流 | ✅ | M500 起；会员曲按权限返回或拒绝 |
| `Lyrics` 歌词 | ✅ | Base64 LRC，不需要签名 |
| `SongDetails` 批量详情 | — | 搜索结果已自带所需字段 |
| `SongTags` 曲风标签 | — | 用于自动音效，QQ 接口未验证 |

## 二、逛（发现页）

| 网易云能力 | QQ | 说明 |
|---|---|---|
| `Charts` 榜单 | ✅ | 9 个榜：热歌、新歌、飙升、流行指数、内地、港台、韩国、日本、说唱 |
| `PlaylistDetail` 歌单详情 + 曲目 | ✅ | `uniform_get_Dissinfo`，一次给元信息与歌曲 |
| `FeaturedPlaylists` 推荐歌单 | ⛔ | `fcg_v8_page_index.fcg` 已 404 |
| `CategoryPlaylists` 分类歌单 | ⛔ | 广场接口需另一套签名，未验证 |
| `HighQualityPlaylists` 精品歌单 | ⛔ | 同上 |
| `RecommendedPlaylists` 每日推荐歌单 | — | 需登录态专用的推荐接口 |
| `DailySongs` 每日推荐歌曲 | — | 同上 |
| `PersonalFM` 私人漫游 | — | 同上 |

## 三、我的

| 网易云能力 | QQ | 说明 |
|---|---|---|
| `UserPlaylists` 我的歌单 | — | QQ 有 `fcg_ucc_get`，需登录与 uin，未接 |
| `LikedIDs` 我喜欢的 | — | 需登录 |
| `Like` 红心 | — | 写操作，需登录 |
| `RecentPlays` 最近播放 | — | 需登录 |
| `Scrobble` 播放上报 | — | 需登录；不上报会影响 QQ 侧的推荐 |

## 四、网易云独有（QQ 没有对应物）

云盘、播客、私信、歌手动态、歌曲百科、评论红点。

## 关键决定：为什么榜单和歌单是两个接口

QQ 的榜单用 `topid`（两位数：26/27/62…），歌单用 `disstid`（十位数）。
两者都走 `music.Playlist`，所以 `Playlist()` 里按 id 大小分流：
榜单 `topid` 走 `fcg_v8_toplist_cp.fcg`，其余走 `uniform_get_Dissinfo`。
两套接口的字段名还不一样（`name/mid` vs `songname/songmid`，且榜单多包一层 `data`），
解析时统一收口到一个 `qqSong` 结构。

## 下一步优先级

1. **我的歌单**（需登录）——聚合播放器最常点的地方
2. **搜索建议**——输入框体验
3. **每日推荐**——每天打开的理由
4. **播放上报**——不上报，QQ 侧的"最近播放"和推荐都不会动
5. 分类歌单/精品歌单——需要再攻一次广场接口

评论、私信、播客不在聚合播放器的必要范围内，建议不做。
