package plugin

import (
	"slices"
	"strings"
)

// PermissionRisk classifies how sensitive a manifest permission is for end users.
type PermissionRisk string

const (
	RiskLow    PermissionRisk = "low"
	RiskMedium PermissionRisk = "medium"
	RiskHigh   PermissionRisk = "high"
)

// PermissionInfo describes one declarative manifest permission for UI disclosure and auditing.
type PermissionInfo struct {
	ID          string         `json:"id"`
	Group       string         `json:"group"`
	Risk        PermissionRisk `json:"risk"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Since       string         `json:"since"`
}

var permissionRegistry = []PermissionInfo{
	{
		ID:          PermNetworkHTTP,
		Group:       "network",
		Risk:        RiskHigh,
		Title:       "访问声明白名单域名网络",
		Description: "通过宿主受控 HTTP 客户端向 manifest allowedHosts 中列出的域名发送请求（含 SSRF 与 4 MiB 响应上限限制）。",
		Since:       "1.0",
	},
	{
		ID:          PermSourceRegister,
		Group:       "content",
		Risk:        RiskMedium,
		Title:       "挂载音乐音源",
		Description: "向聚合搜索、播放流解析与音源管理注册或注销音源适配器。",
		Since:       "1.0",
	},
	{
		ID:          PermLyricsRegister,
		Group:       "content",
		Risk:        RiskMedium,
		Title:       "注册外置歌词源",
		Description: "参与宿主多源歌词与逐字歌词匹配流程。",
		Since:       "1.1",
	},
	{
		ID:          PermImporterRegister,
		Group:       "content",
		Risk:        RiskMedium,
		Title:       "注册歌单链接导入器",
		Description: "识别用户输入的外部歌曲或歌单链接并解析为曲目列表。",
		Since:       "1.1",
	},
	{
		ID:          PermAuthRegister,
		Group:       "account",
		Risk:        RiskHigh,
		Title:       "管理扩展音源登录流程",
		Description: "提供扫码或 Cookie 登录界面逻辑，用于管理对应外部音源的认证会话。",
		Since:       "1.1",
	},
	{
		ID:          PermStorageLocal,
		Group:       "data",
		Risk:        RiskMedium,
		Title:       "读写插件本地存储",
		Description: "在独立 JSON 文件中读写该插件自己的非敏感状态与缓存配置（上限 512 键，单值 64 KiB）。",
		Since:       "1.0",
	},
	{
		ID:          PermSecretsLocal,
		Group:       "data",
		Risk:        RiskHigh,
		Title:       "读写插件加密凭据",
		Description: "在该插件隔离的加密区（DPAPI / AES-GCM）存取 Cookie、Token 等敏感凭据（仅该插件可读）。",
		Since:       "1.0",
	},
	{
		ID:          PermEventsSub,
		Group:       "runtime",
		Risk:        RiskLow,
		Title:       "订阅与发送扩展事件",
		Description: "监听与触发非宿主保留命名空间的插件事件总线消息（禁止发送 plugin:* 宿主事件）。",
		Since:       "1.0",
	},
	{
		ID:          PermPlayerRead,
		Group:       "player",
		Risk:        RiskLow,
		Title:       "读取播放状态与歌词",
		Description: "只读获取当前播放曲目、队列、音量、播放模式、实时歌词与状态变化事件。",
		Since:       "1.0",
	},
	{
		ID:          PermPlayerControl,
		Group:       "player",
		Risk:        RiskHigh,
		Title:       "控制播放器与队列",
		Description: "执行播放、暂停、切歌、调节音量、跳转进度、切换模式与替换/追加队列。",
		Since:       "1.2",
	},
	{
		ID:          PermLibraryRead,
		Group:       "library",
		Risk:        RiskMedium,
		Title:       "读取歌单与播放历史",
		Description: "读取本地聚合歌单、最近播放记录、喜欢的曲目状态及账号歌单摘要。",
		Since:       "1.2",
	},
	{
		ID:          PermLibraryWrite,
		Group:       "library",
		Risk:        RiskHigh,
		Title:       "修改本地聚合歌单",
		Description: "创建、删除用户自建的本地聚合歌单，以及向其中添加或移除曲目。",
		Since:       "1.2",
	},
	{
		ID:          PermCatalogRead,
		Group:       "content",
		Risk:        RiskMedium,
		Title:       "检索已挂载多源曲库",
		Description: "查询可用音源列表，并发起曲库检索或按 ID 解析曲目元数据。",
		Since:       "1.2",
	},
	{
		ID:          PermUINotify,
		Group:       "ui",
		Risk:        RiskMedium,
		Title:       "发送应用内提示通知",
		Description: "在界面显示简短 Toast 提示信息。",
		Since:       "1.2",
	},
	{
		ID:          PermUINavigate,
		Group:       "ui",
		Risk:        RiskMedium,
		Title:       "读取与切换界面页面",
		Description: "读取当前所在页面路由，或跳转至指定歌单/搜索/最近播放页面及展开播放页。",
		Since:       "1.2",
	},
	{
		ID:          PermUICommands,
		Group:       "ui",
		Risk:        RiskMedium,
		Title:       "注册命令与曲目菜单动作",
		Description: "在设置页扩展命令及曲目右键/更多菜单中添加可由用户触发的交互动作。",
		Since:       "1.2",
	},
	{
		ID:          PermSettingsRead,
		Group:       "settings",
		Risk:        RiskLow,
		Title:       "读取宿主设置只读快照",
		Description: "读取外观主题、默认音质、搜索模式等只读设置摘要（不可修改任何宿主设置）。",
		Since:       "1.2",
	},
	{
		ID:          PermUIBackdrop,
		Group:       "ui",
		Risk:        RiskMedium,
		Title:       "设置首页与播放页背景",
		Description: "通过宿主受控管线渲染自定义 GPU Shader、图片/GIF 或视频壁纸背景（不含 DOM 注入，停用或异常时自动恢复默认）。",
		Since:       "1.3",
	},
	{
		ID:          PermFSMediaRead,
		Group:       "data",
		Risk:        RiskMedium,
		Title:       "只读扫描授权媒体目录",
		Description: "仅限只读扫描用户在插件设置中显式授权的目录（如 Wallpaper Engine 创意工坊目录）及其中的 project.json 与白名单媒体文件。",
		Since:       "1.3",
	},
}

var permissionByID = func() map[string]PermissionInfo {
	m := make(map[string]PermissionInfo, len(permissionRegistry))
	for _, p := range permissionRegistry {
		m[p.ID] = p
	}
	return m
}()

// AllPermissions returns a defensive copy of all known permission descriptors.
func AllPermissions() []PermissionInfo {
	return slices.Clone(permissionRegistry)
}

// DescribePermission returns metadata for perm, or falls back when unknown.
func DescribePermission(perm string) (PermissionInfo, bool) {
	info, ok := permissionByID[strings.TrimSpace(perm)]
	return info, ok
}

// ManifestPermissions returns ordered PermissionInfo entries for unique permissions in m.
func ManifestPermissions(m Manifest) []PermissionInfo {
	seen := make(map[string]bool, len(m.Permissions))
	out := make([]PermissionInfo, 0, len(m.Permissions))
	for _, raw := range m.Permissions {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if info, ok := DescribePermission(id); ok {
			out = append(out, info)
			continue
		}
		out = append(out, PermissionInfo{
			ID:          id,
			Group:       "unknown",
			Risk:        RiskHigh,
			Title:       "未识别权限",
			Description: "该权限未被当前宿主定义。",
			Since:       "unknown",
		})
	}
	return out
}
