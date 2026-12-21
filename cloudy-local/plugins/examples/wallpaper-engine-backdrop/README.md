# Wallpaper Engine 工坊壁纸插件（API v1.3 示例）

将本机 Steam **Wallpaper Engine 创意工坊**（`workshop/content/431960`）中的壁纸索引为 Cloudy Multi 的首页或播放页动态背景。

## 设计说明

- **只建立本地索引，不复制大型项目**：仅扫描用户授权目录下各子目录的 `project.json` 与 `PKGV\d{4}` 签名特征，索引元数据保存在插件隔离存储 `we_index` 中。
- **Video 壁纸**：直接交由宿主 `ffmpeg` 管道解码循环播放（上限 `1280×720` / `30fps`，音频暂停时可自动暂停）；若本机未安装 `ffmpeg`，宿主自动回退显示 `preview` 预览图 / GIF。
- **Scene / PKGV 与 Web 壁纸**：自动识别有效 `PKGV\d{4}` 场景包（拒收无关 `.pkg`/`.pak` 文件），当前阶段使用 `preview` 预览图 / GIF 回退显示，并给出提示；原生 `wallpaper64.exe` 实时渲染待后续宿主接入 WGC/DWM 桥接。

## 使用步骤

1. 在「设置 → 插件」中导入并启用本插件。
2. 填写 **Wallpaper Engine 工坊目录**（例如 `C:\Program Files (x86)\Steam\steamapps\workshop\content\431960`）并保存。
3. 可选填 **指定壁纸 ID 或标题关键词**，以及应用范围（仅播放页 / 仅首页 / 首页 + 播放页）、缩放模式、帧率、不透明度与压暗遮罩。
4. 在「扩展命令（插件注册）」中可执行：
   - 扫描工坊目录并建立本地索引
   - 应用当前/指定工坊壁纸
   - 切换到下一张 / 上一张工坊壁纸
   - 清除工坊动态背景

## 权限与安全边界

- `ui:backdrop`：仅通过宿主受控背景管线绘制，停用或卸载时自动清理并恢复默认背景。
- `fs:media.read`：仅允许只读访问用户在设置中显式填写的 `workshopDir` 目录，宿主严格校验路径越界与 `..` 穿越。
- `storage:local`：仅保存轻量级索引与当前游标。
- `ui:commands` / `ui:notify`：注册操作命令并显示简短提示。
