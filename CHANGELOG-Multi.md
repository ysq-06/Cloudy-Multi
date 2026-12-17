# Cloudy Multi 更新日志索引

每个版本的详细变更已拆分为独立 Markdown 文档：

- **[1.07 → 1.10 更新日志（v1.10/261216）](file:///D:/Cloudy-Multi/cloudy-multi-repo/changelogs/CHANGELOG-1.07-to-1.10.md)**：v1.10 开放轻量插件系统架构并升级至 **API v1.1**（声明式 `manifest.json` Schema v1、结构化业务错误码防误熔断、受控 HTTP 多 `Set-Cookie`/禁止跳转/`base64` 响应/DNS SSRF 防护与在途取消、独立 `goja` 隔离沙盒、通用 AES/HMAC/Zlib/Gzip 原语、`cloudy.cache` TTL 缓存、DPAPI/AES-GCM `cloudy.secrets` 加密凭据、歌词/链接导入/`cloudy.player`/`cloudy.auth` 扩展点、`RegistryIndex` SHA-256 安装与完整 TS SDK）、零后门官方多音源扩展 **v1.1.0**（**酷狗 / 波点 / 哔哩哔哩**：Hi-Res 音质、波点 `isPreview` 试听标记、B 站 WBI 缓存与 BV 链接导入、Cookie 登录管理）与「设置 → 插件与扩展」动态 `configSchema` 表单、远程插件源订阅安装及动态搜歌来源集成。
- **[1.06 → 1.07 更新日志（v1.07/261216）](file:///D:/Cloudy-Multi/cloudy-multi-repo/changelogs/CHANGELOG-1.06-to-1.07.md)**：曲目 VIP 铭牌显示范围可选项（默认（网易云 + QQ）/ 仅 QQ / 仅网易云 / 不显示，`REQ-084`）、聚合歌单内置初始封面与首次/批量加歌自动替换（`REQ-085`）、外语/粤语歌多源歌词补全与双语逐字优先级配置（AMLL NCM+QQ / 酷狗多候选 / LRCLIB / 网易云↔QQ 交叉融合，`REQ-086`）、日语歌词汉字假名注音（轻量运行时 + 设置内可选下载 11 MB 词典、默认镜像优选自动切换与启停开关，`REQ-087`）与 PC `1.07` 打包。
- **[1.05 → 1.06 更新日志（v1.06/261216）](file:///D:/Cloudy-Multi/changelogs/CHANGELOG-1.05-to-1.06.md)**：网络代理设置（系统/直连/自定义与环回放行，`REQ-077`）、网易云音频 CDN MD5 校验与节点自动轮换容错（`REQ-078`）、启动恢复暂停预载静默容错（`REQ-079`）、PE 洛雪音源 Android CA 证书池修复（`REQ-080`）、同步合入上游 `nya-owo/cloudy v1.5.2` + `mygo c02dadf9`（AMD 液态玻璃回退、MP3 精确帧 seek、Albrecht–Shanahan 调性/智能过渡调优、同时间戳 LRC 合并、抽屉配色跟随封面、暹罗猫图标等 30 提交）与 PC/PE v1.06 双端打包。
- **[1.04 → 1.05 更新日志（v1.05/261214）](file:///D:/Cloudy-Multi/changelogs/CHANGELOG-1.04-to-1.05.md)**：统一音质全档位分级探测与 QQ SQ 归类/解除高音质会员硬锁（`REQ-054`）、持久化 `goja` JS Worker Pool（`REQ-055`）、智能 QoE 择优/MP3 容错/加密流过滤与自动换源（`REQ-056`）、健康检查准确化与持久化（`REQ-057`）、QQ 个人歌单左侧显示/增删改与总览页分区（`REQ-058`）、聚合歌单新建/封面与侧栏自定义（`REQ-059`）、从链接导入歌单预览微调（`REQ-060`）、外语歌跨源歌词翻译补全（`REQ-061`）、重启队列连切修复（`REQ-062`）、Android PE 初始同步（`REQ-063`）、Android PE 歌单/链接导入/歌词全对齐（`REQ-064`）、PC/PE 搜索分页/QQ 歌手跳转/防山寨双源聚合歌手页同步（`REQ-065`）、PE 网易云个人歌单/每日推荐/红心/评论/心动模式/原生登录与竞态修复/侧栏定制（`REQ-067~075`）、PE 播放页 AGSL 流光/减弱流光/弹簧封面/快捷歌词对齐（`REQ-076`）与上游 `v1.5.2`/`mygo` 合并。
- **[1.03 → 1.04 更新日志（v1.04/261212）](file:///D:/Cloudy-Multi/changelogs/CHANGELOG-1.03-to-1.04.md)**：`goja` 沙箱 `console.group`/`currentScriptInfo`/请求配额加固与播放熔断（`REQ-050`）、播放链路透明化与单曲「换下一音源播放」（`REQ-051`）、未登录首页优雅降级与配置 `.bak` 自动备份恢复（`REQ-052`）。
- **[1.02 → 1.03 更新日志（v1.03/261212）](file:///D:/Cloudy-Multi/changelogs/CHANGELOG-1.02-to-1.03.md)**：洛雪音源 QQ / 网易云双平台自动识别分类、设置页分平台筛选与子集拖拽排序、以及平台定向播放路由（`REQ-049`）。
- **[1.01 → 1.02 更新日志（v1.02/261211）](file:///D:/Cloudy-Multi/changelogs/CHANGELOG-1.01-to-1.02.md)**：多洛雪音源与统一拖拽排序/导出（`REQ-044`）、在线导入与 GitHub 加速站点回退（`REQ-045`）、定期/手动畅通性检测与跳过不可用源（`REQ-046`）、多洛雪源音质择优开关（`REQ-047`）、纯 Go `goja` 洛雪 JS 运行时沙箱（`REQ-048`）、简体中文覆盖/全新安装向导及运行进程关闭修复。
- **[1.00 → 1.01 更新日志（v1.01/261211）](file:///D:/Cloudy-Multi/changelogs/CHANGELOG-1.00-to-1.01.md)**：上游 `nya-owo/cloudy`（`d4d449f → ebc587c`，57 个提交）同步 + 聚合版支线新增（`REQ-038 ~ REQ-043`，含跨源 `songmatch`、原唱协同、QQ 逐字歌词、无版权自动换源、本地聚合收藏、纯 Go 洛雪实验音源、`.syso` 内嵌图标与固定 `AppId` 安装包）。

## v1.00 基线摘要（`REQ-001 ~ REQ-037`）

Cloudy Multi 初版基线：网易云 + QQ 音乐双源并发聚合搜索（「1+1 评论数排序」与搜索源开关）、QQ 联想词、QQ 播放页元数据/只读评论/SQ 实验档位、Edge CDP 登录、`distprofile` 独立配置隔离（`%LOCALAPPDATA%\Cloudy-Installed`）与初始 Windows 安装包。
