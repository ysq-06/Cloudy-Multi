@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui.screens

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AccountCircle
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Cloud
import androidx.compose.material.icons.rounded.CloudDownload
import androidx.compose.material.icons.rounded.Delete
import androidx.compose.material.icons.rounded.FileUpload
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.HighQuality
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.Palette
import androidx.compose.material.icons.rounded.Public
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.Wallpaper
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import kotlin.math.roundToInt
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.RadioButton
import androidx.compose.foundation.layout.heightIn
import com.cloudy.multi.data.SourceLevels
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.cloudy.multi.data.AuthStatus
import com.cloudy.multi.data.LXEntryView
import com.cloudy.multi.data.MobileSettings
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.AppViewModel
import com.cloudy.multi.ui.SourceListItem
import com.cloudy.multi.ui.components.CloudyBadge
import com.cloudy.multi.ui.components.CloudySegmentedPill
import com.cloudy.multi.ui.theme.CloudyTheme
import com.cloudy.multi.ui.theme.SaltAccentOptions
import com.cloudy.multi.ui.theme.ThemeModeOptions
import com.cloudy.multi.ui.theme.UiAppearanceState
import com.cloudy.multi.ui.theme.UiPreferences
import com.moriafly.salt.ui.Item
import com.moriafly.salt.ui.ItemArrowType
import com.moriafly.salt.ui.ItemContainer
import com.moriafly.salt.ui.ItemDivider
import com.moriafly.salt.ui.ItemEdit
import com.moriafly.salt.ui.ItemOuterLargeTitle
import com.moriafly.salt.ui.ItemOuterSpacer
import com.moriafly.salt.ui.ItemOuterTip
import com.moriafly.salt.ui.ItemOuterTitle
import com.moriafly.salt.ui.ItemSelect
import com.moriafly.salt.ui.ItemSwitcher
import com.moriafly.salt.ui.ItemTip
import com.moriafly.salt.ui.ItemValue
import com.moriafly.salt.ui.RoundedColumn
import com.moriafly.salt.ui.SaltTheme
import com.moriafly.salt.ui.UnstableSaltUiApi
import com.moriafly.salt.ui.popup.PopupMenuItem
import com.moriafly.salt.ui.popup.rememberPopupState
import kotlinx.coroutines.launch

private val NETEASE_QUALITIES = listOf(
    "best" to "最高可用",
    "jymaster" to "超清母带",
    "standard" to "标准",
    "higher" to "较高",
    "exhigh" to "极高",
    "lossless" to "无损",
    "hires" to "Hi-Res",
)

private val QQ_QUALITIES = listOf(
    "best" to "最高可用",
    "standard" to "标准",
    "exhigh" to "极高",
    "lossless" to "无损",
)

private val QQ_GREEN = Color(0xFF31C27C)

@OptIn(UnstableSaltUiApi::class)
@Composable
fun SettingsScreen(
    state: AppUiState,
    appViewModel: AppViewModel,
    onOpenNeteaseLogin: () -> Unit,
    onOpenQQLogin: () -> Unit,
    onOpenLX: () -> Unit = {},
    onOpenAppearance: () -> Unit = {},
    onOpenAbout: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    var accountDialogOpen by rememberSaveable { mutableStateOf(false) }

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 920.dp),
            contentPadding = PaddingValues(top = 6.dp, bottom = 120.dp),
        ) {
            item {
                ItemOuterLargeTitle(
                    text = "设置",
                    sub = "账号授权 · 音质偏好与播放策略",
                )
            }

            item {
                AccountSection(
                    onOpenAccountManager = { accountDialogOpen = true },
                )
            }

            item { ItemOuterSpacer() }

            item {
                PlaybackQualitySection(
                    settings = state.settings,
                    onSettingsChange = { appViewModel.updateSettings(it) },
                )
            }
        }
    }

    if (accountDialogOpen) {
        AccountManagementDialog(
            auth = state.authStatus,
            onNeteaseLogin = {
                accountDialogOpen = false
                onOpenNeteaseLogin()
            },
            onNeteaseLogout = { appViewModel.logoutNetease() },
            onQQLogin = {
                accountDialogOpen = false
                onOpenQQLogin()
            },
            onQQLogout = { appViewModel.logoutQQ() },
            onDismiss = { accountDialogOpen = false },
        )
    }
}

@OptIn(UnstableSaltUiApi::class)
@Composable
fun LXSourcesScreen(
    state: AppUiState,
    appViewModel: AppViewModel,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var urlInput by remember { mutableStateOf("") }
    var editing by remember { mutableStateOf<LXEntryView?>(null) }
    LaunchedEffect(Unit) { appViewModel.refreshSettingsAndLX() }
    editing?.let { entry ->
        SourceQualityDialog(
            entry, state.settings.sourceQuality[entry.id].orEmpty(), appViewModel::sourceLevels,
            onPick = { level ->
                appViewModel.setSourceQuality(entry.id, level)
                editing = null
            },
            onDismiss = { editing = null },
        )
    }

    val importLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenMultipleDocuments(),
    ) { uris: List<Uri> ->
        uris.forEach { uri ->
            scope.launch {
                runCatching {
                    val name = uri.lastPathSegment?.substringAfterLast('/') ?: "imported.js"
                    val content = context.contentResolver.openInputStream(uri)
                        ?.bufferedReader()?.use { it.readText() }
                        .orEmpty()
                    if (content.isNotBlank()) appViewModel.importLXFile(name, content)
                }
            }
        }
    }

    val exportLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.CreateDocument("application/json"),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching {
                val json = appViewModel.exportLXBundleJson()
                context.contentResolver.openOutputStream(uri)?.bufferedWriter()?.use { it.write(json) }
            }
        }
    }

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 920.dp),
            contentPadding = PaddingValues(top = 6.dp, bottom = 120.dp),
        ) {
            item {
                PlaybackQualitySection(state.settings) { appViewModel.updateSettings(it) }
            }

            item {
                LXSourceSection(
                    onQuality = { editing = it },
                    settings = state.settings,
                    sources = state.visibleSources,
                    lxFilter = state.lxFilter,
                    mirrors = state.mirrors,
                    urlInput = urlInput,
                    onUrlInputChange = { urlInput = it },
                    onSettingsChange = { appViewModel.updateSettings(it) },
                    onFilterChange = { appViewModel.setLXFilter(it) },
                    onImportFile = {
                        importLauncher.launch(
                            arrayOf(
                                "application/javascript",
                                "application/json",
                                "text/plain",
                                "*/*",
                            ),
                        )
                    },
                    onExport = { exportLauncher.launch("cloudy-lx-sources.json") },
                    onImportUrl = {
                        if (urlInput.isNotBlank()) {
                            appViewModel.importLXUrl(urlInput.trim())
                            urlInput = ""
                        }
                    },
                    onCheckAll = { appViewModel.checkAllLXHealth() },
                    onToggleOfficial = { id, enabled -> appViewModel.toggleOfficialSource(id, enabled) },
                    onToggle = { id, enabled -> appViewModel.toggleLXEntry(id, enabled) },
                    onCheckOne = { id -> appViewModel.checkOneLXHealth(id) },
                    onMoveUp = { visibleIndex ->
                        appViewModel.moveSourceItem(visibleIndex, visibleIndex - 1)
                    },
                    onMoveDown = { visibleIndex ->
                        appViewModel.moveSourceItem(visibleIndex, visibleIndex + 1)
                    },
                    onDelete = { id -> appViewModel.deleteLXEntry(id) },
                )
            }
        }
    }
}

@OptIn(UnstableSaltUiApi::class)
@Composable
fun AppearanceScreen(
    uiPreferences: UiPreferences,
    modifier: Modifier = Modifier,
) {
    val appearance by uiPreferences.state.collectAsStateWithLifecycle()

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 920.dp),
            contentPadding = PaddingValues(top = 6.dp, bottom = 120.dp),
        ) {
            item {
                ItemOuterLargeTitle(
                    text = "个性化",
                    sub = "主题色彩 · 左侧边栏 · 播放页与歌词样式 · 沉浸控制",
                )
            }

            item {
                AppearanceSection(
                    appearance = appearance,
                    onThemeModeChange = uiPreferences::setThemeMode,
                    onAccentChange = uiPreferences::setAccentKey,
                    onFluidBgChange = uiPreferences::setFluidBackground,
                    onCoverStyle = uiPreferences::setCoverStyle,
                )
            }

            item { ItemOuterSpacer() }

            item {
                SidebarSection(
                    appearance = appearance,
                    onShowSidebarChange = uiPreferences::setShowSidebar,
                    onWidthChange = uiPreferences::setSidebarWidth,
                    onShowBadgesChange = uiPreferences::setSidebarShowBadges,
                    onShowLocalChange = uiPreferences::setSidebarShowLocalPlaylists,
                    onShowNeteaseChange = uiPreferences::setSidebarShowNeteasePlaylists,
                    onShowQQChange = uiPreferences::setSidebarShowQQPlaylists,
                    onShowLXChange = uiPreferences::setSidebarShowLXSources,
                    onShowAppearanceChange = uiPreferences::setSidebarShowAppearance,
                    onShowAboutChange = uiPreferences::setSidebarShowAbout,
                )
            }

            item { ItemOuterSpacer() }

            item {
                PlaybackPersonalizationSection(
                    appearance = appearance,
                    onReduceFlowingLightChange = uiPreferences::setReduceFlowingLight,
                    onLyricFontSizeChange = uiPreferences::setLyricFontSize,
                    onLyricCenterAlignChange = uiPreferences::setLyricCenterAlign,
                    onLyricFontWeightChange = uiPreferences::setLyricFontWeight,
                    onLyricBlurChange = uiPreferences::setLyricBlurEnabled,
                    onHideControlsChange = uiPreferences::setHideLyricControls,
                    onKeepScreenOnChange = uiPreferences::setKeepScreenOn,
                )
            }

            item { ItemOuterSpacer() }

            item {
                val sc = SaltTheme.colors
                ItemOuterTitle(text = "快速切换强调色")
                RoundedColumn {
                    ItemContainer {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 8.dp),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            SaltAccentOptions.forEach { option ->
                                val selected = appearance.accentKey == option.key
                                Column(
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(12.dp))
                                        .clickable { uiPreferences.setAccentKey(option.key) }
                                        .padding(horizontal = 8.dp, vertical = 6.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(36.dp)
                                            .clip(CircleShape)
                                            .background(option.color)
                                            .then(
                                                if (selected) {
                                                    Modifier.border(2.dp, sc.text, CircleShape)
                                                } else {
                                                    Modifier
                                                },
                                            ),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        if (selected) {
                                            Icon(
                                                imageVector = Icons.Rounded.Check,
                                                contentDescription = option.label,
                                                tint = Color.White,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        }
                                    }
                                    Spacer(Modifier.height(6.dp))
                                    Text(
                                        text = option.label,
                                        color = if (selected) sc.highlight else sc.subText,
                                        style = MaterialTheme.typography.labelSmall,
                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                    )
                                }
                            }
                        }
                    }
                }
                ItemOuterTip(text = "强调色会同步应用到侧边栏高亮、进度条、开关与按钮。")
            }
        }
    }
}

@OptIn(UnstableSaltUiApi::class)
@Composable
fun AboutScreen(modifier: Modifier = Modifier) {
    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 920.dp),
            contentPadding = PaddingValues(top = 6.dp, bottom = 120.dp),
        ) {
            item {
                ItemOuterLargeTitle(
                    text = "关于",
                    sub = "Cloudy Multi · 跨源聚合音乐播放器",
                )
            }

            item {
                ItemOuterTitle(text = "应用信息")
                RoundedColumn {
                    ItemValue(text = "应用版本", sub = "Cloudy Multi v${com.cloudy.multi.BuildConfig.VERSION_NAME}")
                    ItemDivider()
                    ItemValue(text = "界面组件", sub = "Moriafly SaltUI 2.5.2 (Compose)")
                    ItemDivider()
                    ItemValue(text = "跨源引擎", sub = "纯 Go 内核 · 网易云 / QQ / goja 落雪沙箱")
                    ItemDivider()
                    ItemTip(text = "内嵌跨源检索、无版权自动换源与高清封面动态流光播放页。")
                }
                ItemOuterTip(text = "设置与本地聚合歌单均采用主文件 + .bak 双备份持久化保存。")
            }
        }
    }
}

@Composable
private fun AppearanceSection(
    appearance: UiAppearanceState,
    onThemeModeChange: (String) -> Unit,
    onAccentChange: (String) -> Unit,
    onFluidBgChange: (Boolean) -> Unit,
    onCoverStyle: (String) -> Unit,
) {
    val sc = SaltTheme.colors
    val themePopup = rememberPopupState()
    val accentPopup = rememberPopupState()
    val covers = rememberPopupState()
    val styles = mapOf("square" to "圆角方形", "circle" to "圆形", "vinyl" to "黑胶")

    ItemOuterTitle(text = "外观与主题")
    RoundedColumn {
        ItemSelect(
            state = themePopup,
            text = "外观模式",
            value = appearance.themeModeLabel,
            iconPainter = rememberVectorPainter(Icons.Rounded.Tune),
            iconColor = sc.highlight,
        ) {
            ThemeModeOptions.forEach { (value, label) ->
                PopupMenuItem(
                    onClick = {
                        themePopup.dismiss()
                        onThemeModeChange(value)
                    },
                    selected = appearance.themeMode == value,
                    text = label,
                )
            }
        }
        ItemDivider()
        ItemSelect(
            state = accentPopup,
            text = "主题强调色",
            value = appearance.accentLabel,
            iconPainter = rememberVectorPainter(Icons.Rounded.Palette),
            iconColor = sc.highlight,
        ) {
            SaltAccentOptions.forEach { option ->
                PopupMenuItem(
                    onClick = {
                        accentPopup.dismiss()
                        onAccentChange(option.key)
                    },
                    selected = appearance.accentKey == option.key,
                    text = option.label,
                )
            }
        }
        ItemDivider()
        ItemSelect(
            state = covers,
            text = "播放页封面",
            value = styles[appearance.coverStyle] ?: "圆角方形",
            iconPainter = rememberVectorPainter(Icons.Rounded.Wallpaper),
            iconColor = sc.highlight,
        ) {
            styles.forEach { (id, label) ->
                PopupMenuItem(
                    onClick = { covers.dismiss(); onCoverStyle(id) },
                    selected = appearance.coverStyle == id,
                    text = label,
                )
            }
        }
        ItemDivider()
        ItemSwitcher(
            state = appearance.fluidBackground,
            onChange = onFluidBgChange,
            text = "流光播放页背景",
            sub = "根据专辑封面动态生成多色流光背景",
            iconPainter = rememberVectorPainter(Icons.Rounded.Wallpaper),
            iconColor = sc.highlight,
        )
    }
}

@Composable
private fun SidebarSection(
    appearance: UiAppearanceState,
    onShowSidebarChange: (Boolean) -> Unit,
    onWidthChange: (Int) -> Unit,
    onShowBadgesChange: (Boolean) -> Unit,
    onShowLocalChange: (Boolean) -> Unit,
    onShowNeteaseChange: (Boolean) -> Unit,
    onShowQQChange: (Boolean) -> Unit,
    onShowLXChange: (Boolean) -> Unit,
    onShowAppearanceChange: (Boolean) -> Unit,
    onShowAboutChange: (Boolean) -> Unit,
) {
    val sc = SaltTheme.colors
    ItemOuterTitle(text = "左侧边栏")
    RoundedColumn {
        ItemSwitcher(
            state = appearance.showSidebar,
            onChange = onShowSidebarChange,
            text = "显示左侧边栏",
            sub = "关闭后宽屏隐藏侧边栏，可点击页面左上角菜单按钮重新展开",
        )
        ItemDivider()
        ItemContainer {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "侧边栏宽度",
                        color = sc.text,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = "${appearance.sidebarWidth}dp",
                        color = sc.subText,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                Slider(
                    value = appearance.sidebarWidth.toFloat(),
                    onValueChange = { onWidthChange(it.roundToInt()) },
                    valueRange = 180f..300f,
                    colors = SliderDefaults.colors(
                        thumbColor = Color.White,
                        activeTrackColor = sc.highlight,
                        inactiveTrackColor = sc.stroke,
                    ),
                )
            }
        }
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowBadges,
            onChange = onShowBadgesChange,
            text = "显示歌单数量徽标",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowLocalPlaylists,
            onChange = onShowLocalChange,
            text = "显示聚合歌单",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowNeteasePlaylists,
            onChange = onShowNeteaseChange,
            text = "显示网易云歌单",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowQQPlaylists,
            onChange = onShowQQChange,
            text = "显示 QQ 歌单",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowLXSources,
            onChange = onShowLXChange,
            text = "显示音源设置",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowAppearance,
            onChange = onShowAppearanceChange,
            text = "显示个性化",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.sidebarShowAbout,
            onChange = onShowAboutChange,
            text = "显示关于",
        )
    }
    ItemOuterTip(text = "设置入口固定保留；隐藏底部功能项后，剩余项目会自动收紧间距。")
}

@Composable
private fun PlaybackPersonalizationSection(
    appearance: UiAppearanceState,
    onReduceFlowingLightChange: (Boolean) -> Unit,
    onLyricFontSizeChange: (Int) -> Unit,
    onLyricCenterAlignChange: (Boolean) -> Unit,
    onLyricFontWeightChange: (Int) -> Unit,
    onLyricBlurChange: (Boolean) -> Unit,
    onHideControlsChange: (Boolean) -> Unit,
    onKeepScreenOnChange: (Boolean) -> Unit,
) {
    val sc = SaltTheme.colors
    ItemOuterTitle(text = "播放页与歌词")
    RoundedColumn {
        ItemSwitcher(
            state = appearance.reduceFlowingLight,
            onChange = onReduceFlowingLightChange,
            text = "减弱流光动态效果",
            sub = "静止展示封面多色背景，系统省电时自动减弱",
        )
        ItemDivider()
        ItemContainer {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "歌词视图字体大小",
                        color = sc.text,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = "${appearance.lyricFontSize}",
                        color = sc.subText,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                Slider(
                    value = appearance.lyricFontSize.toFloat(),
                    onValueChange = { onLyricFontSizeChange(it.roundToInt()) },
                    valueRange = 20f..34f,
                    colors = SliderDefaults.colors(
                        thumbColor = Color.White,
                        activeTrackColor = sc.highlight,
                        inactiveTrackColor = sc.stroke,
                    ),
                )
            }
        }
        ItemDivider()
        ItemSwitcher(
            state = appearance.lyricCenterAlign,
            onChange = onLyricCenterAlignChange,
            text = "歌词视图文本居中对齐",
        )
        ItemDivider()
        ItemContainer {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "字体粗细",
                        color = sc.text,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = "${appearance.lyricFontWeight}",
                        color = sc.subText,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                Slider(
                    value = appearance.lyricFontWeight.toFloat(),
                    onValueChange = { onLyricFontWeightChange(it.roundToInt()) },
                    valueRange = 400f..900f,
                    steps = 4,
                    colors = SliderDefaults.colors(
                        thumbColor = Color.White,
                        activeTrackColor = sc.highlight,
                        inactiveTrackColor = sc.stroke,
                    ),
                )
            }
        }
        ItemDivider()
        ItemSwitcher(
            state = appearance.lyricBlurEnabled,
            onChange = onLyricBlurChange,
            text = "歌词视图模糊",
            sub = "仅支持 Android 12 及更新系统版本",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.hideLyricControls,
            onChange = onHideControlsChange,
            text = "隐藏歌词界面控制面板",
            sub = "歌词页自动隐藏底部控制栏，轻触歌词显示",
        )
        ItemDivider()
        ItemSwitcher(
            state = appearance.keepScreenOn,
            onChange = onKeepScreenOnChange,
            text = "播放界面保持屏幕常亮",
            sub = "打开播放页时阻止屏幕自动熄灭",
        )
    }
}

@Composable
private fun AccountSection(
    onOpenAccountManager: () -> Unit,
) {
    val sc = SaltTheme.colors
    ItemOuterTitle(text = "账号与授权")
    RoundedColumn {
        Item(
            onClick = onOpenAccountManager,
            text = "账号管理",
            sub = "管理平台登录与授权状态",
            iconPainter = rememberVectorPainter(Icons.Rounded.AccountCircle),
            iconColor = sc.highlight,
            arrowType = ItemArrowType.Arrow,
        )
    }
}

private fun maskAccountLabel(nickname: String): String {
    val trimmed = nickname.trim()
    return when {
        trimmed.isEmpty() -> "已授权账号"
        trimmed.length <= 2 -> "${trimmed.first()}*"
        else -> "${trimmed.first()}${"*".repeat((trimmed.length - 2).coerceAtMost(4))}${trimmed.last()}"
    }
}

@Composable
private fun AccountManagementDialog(
    auth: AuthStatus,
    onNeteaseLogin: () -> Unit,
    onNeteaseLogout: () -> Unit,
    onQQLogin: () -> Unit,
    onQQLogout: () -> Unit,
    onDismiss: () -> Unit,
) {
    val sc = SaltTheme.colors
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth(0.92f)
                .widthIn(max = 460.dp),
            shape = RoundedCornerShape(22.dp),
            color = sc.popup,
            border = BorderStroke(0.5.dp, sc.stroke),
        ) {
            Column(
                modifier = Modifier.padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Column {
                        Text(
                            text = "账号管理",
                            color = sc.text,
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = "授权状态已安全封装，仅在管理面板展示",
                            color = sc.subText,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, contentDescription = "关闭", tint = sc.subText)
                    }
                }

                AccountPlatformRow(
                    title = "网易云音乐",
                    statusText = if (auth.neteaseSignedIn) "已授权 · ${maskAccountLabel(auth.neteaseNickname)}" else "未授权",
                    signedIn = auth.neteaseSignedIn,
                    accent = sc.highlight,
                    onLogin = onNeteaseLogin,
                    onLogout = onNeteaseLogout,
                )

                AccountPlatformRow(
                    title = "QQ 音乐",
                    statusText = if (auth.qqSignedIn) "已授权" else "未授权",
                    signedIn = auth.qqSignedIn,
                    accent = QQ_GREEN,
                    onLogin = onQQLogin,
                    onLogout = onQQLogout,
                )
            }
        }
    }
}

@Composable
private fun AccountPlatformRow(
    title: String,
    statusText: String,
    signedIn: Boolean,
    accent: Color,
    onLogin: () -> Unit,
    onLogout: () -> Unit,
) {
    val sc = SaltTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(sc.subBackground)
            .border(0.5.dp, sc.stroke, RoundedCornerShape(14.dp))
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(36.dp)
                .clip(CircleShape)
                .background(accent.copy(alpha = 0.14f)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = if (accent == QQ_GREEN) Icons.Rounded.Cloud else Icons.Rounded.MusicNote,
                contentDescription = null,
                tint = accent,
                modifier = Modifier.size(18.dp),
            )
        }
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = title,
                color = sc.text,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Medium,
            )
            Text(
                text = statusText,
                color = sc.subText,
                style = MaterialTheme.typography.bodySmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Spacer(Modifier.width(8.dp))
        if (signedIn) {
            OutlinedButton(
                onClick = onLogout,
                shape = RoundedCornerShape(999.dp),
                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
            ) {
                Text("退出登录", color = sc.text, style = MaterialTheme.typography.labelMedium)
            }
        } else {
            Button(
                onClick = onLogin,
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = accent),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
            ) {
                Text("登录", color = Color.White, style = MaterialTheme.typography.labelMedium)
            }
        }
    }
}

@Composable
private fun PlaybackQualitySection(
    settings: MobileSettings,
    onSettingsChange: (MobileSettings) -> Unit,
) {
    val nePopup = rememberPopupState()
    val qqPopup = rememberPopupState()
    val neLabel = NETEASE_QUALITIES.firstOrNull { it.first == settings.quality }?.second ?: settings.quality
    val qqLabel = QQ_QUALITIES.firstOrNull { it.first == settings.qqQuality }?.second ?: settings.qqQuality

    ItemOuterTitle(text = "音质与播放")
    RoundedColumn {
        ItemSelect(
            state = nePopup,
            text = "网易云音质",
            value = neLabel,
            iconPainter = rememberVectorPainter(Icons.Rounded.HighQuality),
        ) {
            NETEASE_QUALITIES.forEach { (value, label) ->
                PopupMenuItem(
                    onClick = {
                        nePopup.dismiss()
                        onSettingsChange(settings.copy(quality = value))
                    },
                    selected = settings.quality == value,
                    text = label,
                )
            }
        }
        ItemDivider()
        ItemSelect(
            state = qqPopup,
            text = "QQ 音乐音质",
            value = qqLabel,
            iconPainter = rememberVectorPainter(Icons.Rounded.GraphicEq),
        ) {
            QQ_QUALITIES.forEach { (value, label) ->
                PopupMenuItem(
                    onClick = {
                        qqPopup.dismiss()
                        onSettingsChange(settings.copy(qqQuality = value))
                    },
                    selected = settings.qqQuality == value,
                    text = label,
                )
            }
        }
        ItemDivider()
        ItemSwitcher(
            state = settings.crossSourceFallback,
            onChange = { onSettingsChange(settings.copy(crossSourceFallback = it)) },
            text = "失败自动切源",
            sub = "主源失败或播放卡顿时，按优先级并发尝试最多 3 个备选源",
        )
        ItemDivider()
        ItemSwitcher(
            state = settings.dimVipTracks,
            onChange = { onSettingsChange(settings.copy(dimVipTracks = it)) },
            text = "VIP / 不可播曲目置灰",
            sub = "列表中弱化显示需要付费的受限曲目",
        )
    }
}

@Composable
private fun LXSourceSection(
    onQuality: (LXEntryView) -> Unit,
    settings: MobileSettings,
    sources: List<SourceListItem>,
    lxFilter: String,
    mirrors: List<String>,
    urlInput: String,
    onUrlInputChange: (String) -> Unit,
    onSettingsChange: (MobileSettings) -> Unit,
    onFilterChange: (String) -> Unit,
    onImportFile: () -> Unit,
    onExport: () -> Unit,
    onImportUrl: () -> Unit,
    onCheckAll: () -> Unit,
    onToggleOfficial: (String, Boolean) -> Unit,
    onToggle: (String, Boolean) -> Unit,
    onCheckOne: (String) -> Unit,
    onMoveUp: (Int) -> Unit,
    onMoveDown: (Int) -> Unit,
    onDelete: (String) -> Unit,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    val mirrorPopup = rememberPopupState()

    ItemOuterTitle(text = "音源优先级与管理")
    RoundedColumn {
        ItemSwitcher(
            state = settings.lxSourceEnabled,
            onChange = { onSettingsChange(settings.copy(lxSourceEnabled = it)) },
            text = "启用落雪自定义音源",
            sub = "使用 JS 音源补充网易云 / QQ 缺失曲目",
        )
        ItemDivider()
        ItemSwitcher(
            state = settings.lxManualHealthCheck,
            onChange = { onSettingsChange(settings.copy(lxManualHealthCheck = it)) },
            text = "手动畅通性检测",
            sub = "仅在手动点击测速时探测音源可用性",
        )
        ItemDivider()
        ItemSwitcher(
            state = settings.lxQualityBestMatch,
            onChange = { onSettingsChange(settings.copy(lxQualityBestMatch = it)) },
            text = "音质不足时竞速",
            sub = "开启自动切源后，主源未达到目标音质时再比较备选源，最多等待 8 秒",
        )
        ItemDivider()
        ItemSelect(
            state = mirrorPopup,
            text = "GitHub 加速镜像",
            value = settings.lxMirrorUrl.ifBlank { "自动" },
            iconPainter = rememberVectorPainter(Icons.Rounded.Public),
        ) {
            listOf("" to "自动").plus(mirrors.map { it to it }).forEach { (value, label) ->
                PopupMenuItem(
                    onClick = {
                        mirrorPopup.dismiss()
                        onSettingsChange(settings.copy(lxMirrorUrl = value))
                    },
                    selected = settings.lxMirrorUrl == value,
                    text = label,
                )
            }
        }
        ItemDivider()
        ItemEdit(
            text = urlInput,
            onChange = onUrlInputChange,
            hint = "粘贴音源 JSON / JS 链接",
            actionContent = {
                com.moriafly.salt.ui.TextButton(
                    onClick = onImportUrl,
                    text = "导入",
                    enabled = urlInput.isNotBlank(),
                    textColor = if (urlInput.isNotBlank()) sc.highlight else sc.subText,
                )
            },
        )
        ItemDivider()
        ItemContainer {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CompactTool("在线", Icons.Rounded.CloudDownload, onImportUrl, enabled = urlInput.isNotBlank(), modifier = Modifier.weight(1f))
                    CompactTool("文件", Icons.Rounded.FileUpload, onImportFile, modifier = Modifier.weight(1f))
                    CompactTool("导出", Icons.Rounded.ArrowUpward, onExport, modifier = Modifier.weight(1f))
                    CompactTool("全测", Icons.Rounded.Speed, onCheckAll, modifier = Modifier.weight(1f))
                }
                Spacer(Modifier.height(10.dp))
                CloudySegmentedPill(
                    options = listOf(
                        "all" to "全部",
                        "netease" to "网易云",
                        "qq" to "QQ",
                        "other" to "待分类",
                    ),
                    selected = lxFilter,
                    onSelect = onFilterChange,
                )
            }
        }
        if (sources.isEmpty()) {
            ItemDivider()
            ItemTip(text = "当前筛选下暂无音源")
        } else {
            sources.forEachIndexed { index, item ->
                ItemDivider()
                when (item) {
                    is SourceListItem.Official -> OfficialSourceRow(
                        item = item,
                        canMoveUp = index > 0,
                        canMoveDown = index < sources.lastIndex,
                        onToggle = { enabled -> onToggleOfficial(item.id, enabled) },
                        onMoveUp = { onMoveUp(index) },
                        onMoveDown = { onMoveDown(index) },
                    )
                    is SourceListItem.LX -> LXEntryRow(
                        entry = item.entry,
                        quality = settings.sourceQuality[item.id].orEmpty(),
                        onQuality = { onQuality(item.entry) },
                        canMoveUp = index > 0,
                        canMoveDown = index < sources.lastIndex,
                        onToggle = { onToggle(item.id, it) },
                        onCheckOne = { onCheckOne(item.id) },
                        onMoveUp = { onMoveUp(index) },
                        onMoveDown = { onMoveDown(index) },
                        onDelete = { onDelete(item.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun OfficialSourceRow(
    item: SourceListItem.Official,
    canMoveUp: Boolean,
    canMoveDown: Boolean,
    onToggle: (Boolean) -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .then(
                if (!item.signedIn) {
                    Modifier.clickable { onToggle(true) }
                } else {
                    Modifier
                },
            )
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = item.name,
                color = if (item.signedIn) sc.text else sc.subText,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(3.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                CloudyBadge(
                    text = "官方",
                    container = sc.stroke.copy(alpha = 0.45f),
                    tint = sc.subText,
                )
                Spacer(Modifier.width(4.dp))
                when (item.platform) {
                    "netease" -> CloudyBadge(
                        text = "网易云",
                        container = sc.highlight.copy(alpha = 0.14f),
                        tint = sc.highlight,
                    )
                    "qq" -> CloudyBadge(
                        text = "QQ",
                        container = QQ_GREEN.copy(alpha = 0.16f),
                        tint = QQ_GREEN,
                    )
                }
                Spacer(Modifier.width(6.dp))
                Text(
                    text = if (item.signedIn) {
                        if (item.enabled) "已登录 · 可用" else "已登录 · 已关闭"
                    } else {
                        "需登录后可用"
                    },
                    color = if (item.signedIn && item.enabled) colors.smoothGreen else sc.subText,
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        IconButton(onClick = onMoveUp, enabled = canMoveUp, modifier = Modifier.size(34.dp)) {
            Icon(
                imageVector = Icons.Rounded.ArrowUpward,
                contentDescription = "上移",
                tint = if (canMoveUp) sc.subText else sc.subText.copy(alpha = 0.35f),
                modifier = Modifier.size(17.dp),
            )
        }
        IconButton(onClick = onMoveDown, enabled = canMoveDown, modifier = Modifier.size(34.dp)) {
            Icon(
                imageVector = Icons.Rounded.ArrowDownward,
                contentDescription = "下移",
                tint = if (canMoveDown) sc.subText else sc.subText.copy(alpha = 0.35f),
                modifier = Modifier.size(17.dp),
            )
        }
        Switch(
            checked = item.signedIn && item.enabled,
            onCheckedChange = onToggle,
            enabled = item.signedIn,
        )
        Spacer(Modifier.width(34.dp))
    }
}

@Composable
private fun LXEntryRow(
    entry: LXEntryView,
    quality: String,
    onQuality: () -> Unit,
    canMoveUp: Boolean,
    canMoveDown: Boolean,
    onToggle: (Boolean) -> Unit,
    onCheckOne: () -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
    onDelete: () -> Unit,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f).clickable(onClickLabel = "选择默认音质", onClick = onQuality)) {
            Text(
                text = entry.name.ifBlank { entry.id },
                color = sc.text,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val label = NETEASE_QUALITIES.firstOrNull { it.first == quality }?.second ?: "跟随歌曲"
            Text(
                "音质 · $label  ▾", color = sc.highlight, style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(vertical = 4.dp),
            )
            Spacer(Modifier.height(3.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                entry.platforms.forEach { platform ->
                    when (platform) {
                        "netease" -> CloudyBadge(
                            text = "网易云",
                            container = sc.highlight.copy(alpha = 0.14f),
                            tint = sc.highlight,
                        )
                        "qq" -> CloudyBadge(
                            text = "QQ",
                            container = QQ_GREEN.copy(alpha = 0.16f),
                            tint = QQ_GREEN,
                        )
                    }
                    Spacer(Modifier.width(4.dp))
                }
                if (entry.health.checking) {
                    Text(
                        text = "检测中…",
                        color = sc.subText,
                        style = MaterialTheme.typography.labelSmall,
                    )
                } else if (entry.health.checked) {
                    Text(
                        text = entry.health.label.ifBlank { if (entry.health.ok) "畅通" else "不可用" },
                        color = if (entry.health.ok) colors.smoothGreen else colors.danger,
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                } else {
                    Text(
                        text = "未检测",
                        color = sc.subText,
                        style = MaterialTheme.typography.labelSmall,
                    )
                }
            }
        }
        IconButton(onClick = onCheckOne, modifier = Modifier.size(34.dp)) {
            Icon(
                imageVector = Icons.Rounded.Speed,
                contentDescription = "测速",
                tint = sc.subText,
                modifier = Modifier.size(17.dp),
            )
        }
        IconButton(onClick = onMoveUp, enabled = canMoveUp, modifier = Modifier.size(34.dp)) {
            Icon(
                imageVector = Icons.Rounded.ArrowUpward,
                contentDescription = "上移",
                tint = if (canMoveUp) sc.subText else sc.subText.copy(alpha = 0.35f),
                modifier = Modifier.size(17.dp),
            )
        }
        IconButton(onClick = onMoveDown, enabled = canMoveDown, modifier = Modifier.size(34.dp)) {
            Icon(
                imageVector = Icons.Rounded.ArrowDownward,
                contentDescription = "下移",
                tint = if (canMoveDown) sc.subText else sc.subText.copy(alpha = 0.35f),
                modifier = Modifier.size(17.dp),
            )
        }
        Switch(checked = entry.enabled, onCheckedChange = onToggle)
        IconButton(onClick = onDelete, modifier = Modifier.size(34.dp)) {
            Icon(Icons.Rounded.Delete, "删除音源", tint = colors.danger, modifier = Modifier.size(17.dp))
        }
    }
}

@Composable
private fun CompactTool(
    text: String,
    icon: ImageVector,
    onClick: () -> Unit,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(50),
        color = sc.background,
        border = BorderStroke(0.5.dp, sc.stroke),
        onClick = onClick,
        enabled = enabled,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 6.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            Icon(icon, null, Modifier.size(15.dp), tint = if (enabled) sc.highlight else sc.subText.copy(alpha = 0.45f))
            Spacer(Modifier.width(4.dp))
            Text(
                text = text,
                color = if (enabled) sc.text else sc.subText.copy(alpha = 0.45f),
                style = MaterialTheme.typography.labelSmall,
                maxLines = 1,
            )
        }
    }
}


@Composable
private fun SourceQualityDialog(
    entry: LXEntryView,
    selected: String,
    load: suspend (String) -> SourceLevels,
    onPick: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    var data by remember(entry.id) { mutableStateOf<SourceLevels?>(null) }
    var failed by remember(entry.id) { mutableStateOf(false) }
    LaunchedEffect(entry.id) {
        try {
            data = load(entry.id)
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Exception) {
            failed = true
        }
    }
    val tiers = data?.levels.orEmpty()
    val options = listOf("" to "跟随歌曲") + NETEASE_QUALITIES.filter { it.first == "best" || it.first in tiers }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(entry.name.ifBlank { entry.id }, maxLines = 2, overflow = TextOverflow.Ellipsis) },
        text = {
            Column {
                val remaining = data?.cooldownSeconds ?: entry.cooldownSeconds
                Text(
                    when {
                        failed || data != null && tiers.isEmpty() -> "暂时无法读取音源档位"
                        data == null -> "正在读取支持的音质…"
                        remaining > 0 -> "冷却中，约 $remaining 秒后恢复。测速成功可提前恢复"
                        else -> "默认音质 · 播放页可临时切换"
                    },
                    color = SaltTheme.colors.subText, style = MaterialTheme.typography.bodySmall,
                )
                LazyColumn(Modifier.heightIn(max = 360.dp)) {
                    items(options.size) { index ->
                        val (level, label) = options[index]
                        Row(
                            Modifier.fillMaxWidth().clickable { onPick(level) }.heightIn(min = 48.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            RadioButton(selected = level == selected, onClick = null)
                            Spacer(Modifier.width(12.dp))
                            Text(label)
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("取消") } },
    )
}
