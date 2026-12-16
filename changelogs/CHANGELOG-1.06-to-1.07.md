# Cloudy Multi 1.06 → 1.07 更新日志（`v1.07/261216`）

> 发布日期：2026-12-16  
> 上游基线：`nya-owo/cloudy v1.5.2`（`6533ed44`）+ `nya-owo/mygo`（`c02dadf9`）

---

## 一、曲目 VIP 铭牌显示可选项（`REQ-084`）

- **四档精细控制**（[settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/settings.go)、[vip_tags.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/vip_tags.go)、[ui_settings.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings.go)）：
  - 在「设置 → 播放与音源」的「VIP / 不可播曲目置灰」下方新增 **「曲目 VIP 铭牌显示」**，支持 **默认（网易云 + QQ）**、**仅 QQ**、**仅网易云**、**不显示** 四个可选项。
  - 统一接入曲目列表（[ui_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_pages.go)）与听歌识曲结果行（[ui_recognition.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_recognition.go)），不影响账号栏个人黑胶标与音质切换菜单标识。

---

## 二、聚合歌单内置初始封面与首次加歌自动替换（`REQ-085`）

- **内置默认初始图片**（[artwork.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/artwork.go)、[local_playlist.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/local_playlist.go)）：
  - 空聚合歌单（包括新建或移除全部曲目时）统一展示内置 `cloudy://default-aggregated-cover` 初始渐变音符封面（本地生成，不占额外网络请求）。
- **首次加歌自动替换规则**（[local_playlist.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/local_playlist.go)、[local_playlist_test.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/local_playlist_test.go)）：
  - 若聚合歌单尚未被用户指定封面（`!CustomCover` 且无歌曲封面），加入第一首歌时自动将其封面设为歌单封面；首次同时批量加入多首歌曲时，自动取批量中的第一首封面作为歌单封面；后续再加歌不会覆盖已有封面。
  - 用户通过「更换封面」或指定歌曲封面设置后标记为自定义封面（`CustomCover = true`），不会被后续加歌覆盖。

---

## 三、外语 / 粤语多源歌词补全、扩充歌词源与优先级配置（`REQ-086`）

- **扩充可用歌词源与双源融合**（[wordlyrics.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/wordlyrics/wordlyrics.go)、[multi.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/source/multi/multi.go)）：
  - 并发汇集 **AMLL TTML DB（网易云 `ncm-lyrics` + QQ `qq-lyrics` 双目录）**、**网易云 ↔ QQ 交叉歌词（含音译与人工翻译）**、**酷狗 KRC 多候选（最多前 3 条匹配候选取最优）** 与 **LRCLIB 国际同步歌词库**。
  - 识别外语（日/韩/欧美）及含粤语特征词但缺少中文翻译的曲目（`NeedsBilingual`），在通过文本时间轴一致性校验（`lyrics.Agrees`）后，支持自动把高置信度**逐字时间轴**与**中文翻译**融合为**双语逐字歌词**。
- **歌词优先级与自动补全设置**（[more_words.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/more_words.go)、[gapless.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/player/gapless.go)、[ui_settings_pages.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_settings_pages.go)）：
  - 在「设置 → 歌词 → 歌词内容」新增 **「歌词获取优先级」**（**双语逐字优先**、**双语优先**、**逐字优先**、**仅使用当前音源**）及 **「外语/粤语歌自动补全翻译」** 开关，切换后即时重新评估当前播放歌曲歌词。

---

## 四、日语歌词自动标注汉字假名（可选轻量化词典 + 镜像优选）（`REQ-087`）

- **小而美轻量架构（不臃肿打包）**（[furigana.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/furigana/furigana.go)、[download.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/furigana/download.go)）：
  - 二进制仅内置轻量纯 Go 分词运行时（不内嵌十余 MB 词典文件，保持 PC 与 Android 端体积精简）。
  - 在「设置 → 歌词 → 歌词内容」新增 **「日语歌词标注汉字假名」** 开关、**「日语分词词典」** 可选下载/删除管理，以及 **「词典下载源」**（默认 **自动（优先可用镜像）** 自动依次探测 `jsDelivr 官方镜像`、`ghfast.top 镜像`、`gh-proxy.com 镜像` 并在可用时自动切换，回退 `GitHub 官方直连`；亦允许手动指定）。
- **送假名剥离与播放页渲染**（[lyric_furigana.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/lyric_furigana.go)、[ui_nowplaying.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_nowplaying.go)、[lyric_sweep.go](file:///D:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/lyric_sweep.go)）：
  - 仅在曲目包含平假名/片假名时激活，避免误标注中文/粤语歌词；自动剥离前后缀与中间送假名（如 `食べる → 食(た)`、`振り返る → 振(ふ)り返(かえ)る`）。
  - 在播放页自动增高日语汉字行间距与留白，居中在汉字上方绘制小号平假名注音，并在演唱当前行时随逐字高亮同步点亮。

---

## 五、版本打包

- PC 安装包升级为 `1.07/261216`（[Cloudy-Multi-Setup-1.07-261216.exe](file:///D:/Cloudy-Multi/Cloudy-Multi-Setup-1.07-261216.exe)，保持原 `AppId` `{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}` 支持覆盖升级）。
