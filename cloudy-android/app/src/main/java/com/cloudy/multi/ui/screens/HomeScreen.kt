@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Cloud
import androidx.compose.material.icons.rounded.DarkMode
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.LibraryMusic
import androidx.compose.material.icons.rounded.LightMode
import androidx.compose.material.icons.rounded.Palette
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.components.CloudyBadge
import com.cloudy.multi.ui.components.CloudyCard
import com.cloudy.multi.ui.components.CloudyCover
import com.cloudy.multi.ui.components.CloudyPlaylistCard
import com.cloudy.multi.ui.components.CloudySegmentedPill
import com.cloudy.multi.ui.theme.CloudyTheme
import com.moriafly.salt.ui.ItemOuterTitle
import com.moriafly.salt.ui.SaltTheme

@Composable
fun HomeScreen(
    state: AppUiState,
    onOpenPlaylist: (Long) -> Unit,
    onRetry: () -> Unit = {},
    onPlayDaily: (Int) -> Unit = {},
    modifier: Modifier = Modifier,
    onSearchClick: () -> Unit = {},
    onOpenLibrary: () -> Unit = {},
    onOpenRecent: () -> Unit = {},
    onOpenSettings: () -> Unit = {},
    onOpenLX: () -> Unit = onOpenSettings,
    onOpenAppearance: () -> Unit = onOpenSettings,
    onToggleTheme: () -> Unit = {},
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    var showAllChartsDialog by rememberSaveable { mutableStateOf(false) }

    BoxWithConstraints(
        modifier = modifier.fillMaxSize(),
        contentAlignment = Alignment.TopCenter,
    ) {
        val isWide = maxWidth >= 720.dp
        val horizontalPad = if (isWide) 28.dp else 16.dp
        val effectiveWidth = minOf(maxWidth, 1160.dp) - horizontalPad * 2
        val gridColumns = ((effectiveWidth + 14.dp) / 164.dp).toInt().coerceIn(2, 6)

        LazyColumn(
            modifier = Modifier
                .widthIn(max = 1160.dp)
                .fillMaxSize(),
            contentPadding = PaddingValues(
                start = horizontalPad,
                end = horizontalPad,
                top = if (isWide) 12.dp else 4.dp,
                bottom = 116.dp,
            ),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                Column {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            if (isWide) {
                                Text(
                                    text = "发现",
                                    color = sc.text,
                                    style = MaterialTheme.typography.headlineMedium,
                                    fontWeight = FontWeight.Bold,
                                )
                                Spacer(Modifier.height(2.dp))
                            }
                            Text(
                                text = "Cloudy Multi · 网易云 / QQ / 落雪聚合",
                                color = sc.subText,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        SaltHeaderIconButton(
                            icon = Icons.Rounded.Search,
                            contentDescription = "搜索",
                            onClick = onSearchClick,
                        )
                        Spacer(Modifier.width(8.dp))
                        SaltHeaderIconButton(
                            icon = if (colors.isDark) Icons.Rounded.LightMode else Icons.Rounded.DarkMode,
                            contentDescription = if (colors.isDark) "切换浅色" else "切换深色",
                            onClick = onToggleTheme,
                        )
                    }
                    Spacer(Modifier.height(10.dp))
                    val searchShape = SaltTheme.shapes.medium
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(searchShape)
                            .background(sc.subBackground)
                            .border(0.5.dp, sc.stroke, searchShape)
                            .clickable(onClick = onSearchClick)
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(Icons.Rounded.Search, null, Modifier.size(19.dp), tint = sc.highlight)
                        Spacer(Modifier.width(10.dp))
                        Text(
                            text = "搜索歌曲、歌手",
                            color = sc.subText,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                    Spacer(Modifier.height(12.dp))
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        SaltQuickTile(
                            title = "最近播放",
                            icon = Icons.Rounded.History,
                            tint = sc.highlight,
                            onClick = onOpenRecent,
                            modifier = Modifier.weight(1f),
                        )
                        SaltQuickTile(
                            title = "我的歌单",
                            icon = Icons.Rounded.LibraryMusic,
                            tint = colors.smoothGreen,
                            onClick = onOpenLibrary,
                            modifier = Modifier.weight(1f),
                        )
                        SaltQuickTile(
                            title = "音源设置",
                            icon = Icons.Rounded.GraphicEq,
                            tint = sc.highlight,
                            onClick = onOpenLX,
                            modifier = Modifier.weight(1f),
                        )
                        SaltQuickTile(
                            title = "个性化",
                            icon = Icons.Rounded.Palette,
                            tint = colors.vipGold,
                            onClick = onOpenAppearance,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }

            if (state.guestNotice.isNotBlank()) {
                item {
                    CloudyCard(modifier = Modifier.fillMaxWidth()) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Icon(
                                imageVector = Icons.Rounded.Cloud,
                                contentDescription = null,
                                tint = sc.highlight,
                            )
                            Spacer(Modifier.width(10.dp))
                            Text(
                                text = state.guestNotice,
                                color = sc.subText,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
            }

            if (state.charts.isNotEmpty()) {
                val previewCharts = state.charts.take(4)
                val chartCols = if (isWide) 4 else 2
                item {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        SaltSectionHeader(
                            title = "排行榜",
                            subtitle = if (state.charts.size <= 4) "网易云 / QQ 音乐" else null,
                            actionText = if (state.charts.size > 4) "更多 (${state.charts.size})" else null,
                            onActionClick = { showAllChartsDialog = true },
                        )
                        previewCharts.chunked(chartCols).forEach { rowCharts ->
                            Row(
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                rowCharts.forEach { playlist ->
                                    ChartCard(
                                        playlist = playlist,
                                        onClick = { onOpenPlaylist(playlist.id) },
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                repeat(chartCols - rowCharts.size) {
                                    Spacer(Modifier.weight(1f))
                                }
                            }
                        }
                    }
                }
            }

            if (state.dailyTracks.isNotEmpty()) {
                item {
                    SaltSectionHeader(
                        title = "每日推荐",
                        subtitle = "根据你的音乐口味每日更新",
                        actionText = "播放全部",
                        onActionClick = { onPlayDaily(0) },
                    )
                }
                itemsIndexed(
                    items = state.dailyTracks.take(6),
                    key = { index, track -> "daily-$index-${track.id}" },
                ) { index, track ->
                    Surface(
                        onClick = { onPlayDaily(index) },
                        modifier = Modifier.fillMaxWidth(),
                        shape = SaltTheme.shapes.medium,
                        color = sc.subBackground,
                        border = BorderStroke(0.5.dp, sc.stroke),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 10.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            CloudyCover(
                                url = track.picUrl,
                                modifier = Modifier.size(48.dp),
                                cornerRadius = 10,
                            )
                            Spacer(Modifier.width(12.dp))
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = track.name.ifBlank { "未知歌曲" },
                                    color = sc.text,
                                    style = MaterialTheme.typography.titleSmall,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Spacer(Modifier.height(2.dp))
                                Text(
                                    text = listOf(track.artists, track.album)
                                        .filter { it.isNotBlank() }
                                        .joinToString(" · "),
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }
            }

            if (state.featured.isNotEmpty()) {
                item {
                    SaltSectionHeader(title = "精选歌单")
                }
                val rows = state.featured.chunked(gridColumns)
                items(rows) { rowPlaylists ->
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        rowPlaylists.forEach { playlist ->
                            CloudyPlaylistCard(
                                playlist = playlist,
                                onClick = { onOpenPlaylist(playlist.id) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                        repeat(gridColumns - rowPlaylists.size) {
                            Spacer(Modifier.weight(1f))
                        }
                    }
                }
            }

            if (state.charts.isEmpty() && state.featured.isEmpty()) {
                item {
                    CloudyCard(modifier = Modifier.fillMaxWidth()) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier.weight(1f),
                            ) {
                                if (state.homeLoading) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(18.dp),
                                        strokeWidth = 2.dp,
                                        color = sc.highlight,
                                    )
                                    Spacer(Modifier.width(10.dp))
                                }
                                Text(
                                    text = when {
                                        state.homeLoading -> "正在加载推荐内容…"
                                        !state.homeError.isNullOrBlank() -> "加载失败：${state.homeError}"
                                        else -> "暂无推荐内容"
                                    },
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                            if (!state.homeLoading) {
                                Spacer(Modifier.width(12.dp))
                                Button(
                                    onClick = onRetry,
                                    shape = RoundedCornerShape(999.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = sc.highlight),
                                ) {
                                    Text("重试", color = sc.onHighlight)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    if (showAllChartsDialog && state.charts.isNotEmpty()) {
        AllChartsDialog(
            charts = state.charts,
            onSelect = { id ->
                showAllChartsDialog = false
                onOpenPlaylist(id)
            },
            onDismiss = { showAllChartsDialog = false },
        )
    }
}

@Composable
private fun SaltHeaderIconButton(
    icon: ImageVector,
    contentDescription: String,
    onClick: () -> Unit,
) {
    val sc = SaltTheme.colors
    Surface(
        shape = CircleShape,
        color = sc.subBackground,
        border = BorderStroke(0.5.dp, sc.stroke),
        modifier = Modifier.size(38.dp),
        onClick = onClick,
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(
                imageVector = icon,
                contentDescription = contentDescription,
                tint = sc.text,
                modifier = Modifier.size(19.dp),
            )
        }
    }
}

@Composable
private fun SaltQuickTile(
    title: String,
    icon: ImageVector,
    tint: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    Surface(
        modifier = modifier,
        shape = SaltTheme.shapes.medium,
        color = sc.subBackground,
        border = BorderStroke(0.5.dp, sc.stroke),
        onClick = onClick,
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 10.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(CircleShape)
                    .background(tint.copy(alpha = 0.14f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(icon, null, tint = tint, modifier = Modifier.size(18.dp))
            }
            Text(
                text = title,
                color = sc.text,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SaltSectionHeader(
    title: String,
    subtitle: String? = null,
    actionText: String? = null,
    onActionClick: (() -> Unit)? = null,
) {
    val sc = SaltTheme.colors
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(modifier = Modifier.weight(1f)) {
            ItemOuterTitle(text = title)
        }
        if (!actionText.isNullOrBlank() && onActionClick != null) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .clickable(onClick = onActionClick)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = actionText,
                    color = sc.highlight,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                )
                Icon(
                    imageVector = Icons.AutoMirrored.Rounded.KeyboardArrowRight,
                    contentDescription = actionText,
                    tint = sc.highlight,
                    modifier = Modifier.size(16.dp),
                )
            }
        } else if (!subtitle.isNullOrBlank()) {
            Text(
                text = subtitle,
                color = sc.subText,
                style = MaterialTheme.typography.labelMedium,
            )
        }
    }
}

@Composable
private fun ChartCard(
    playlist: Playlist,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    val shape = SaltTheme.shapes.medium
    Row(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .background(sc.subBackground)
            .border(0.5.dp, sc.stroke, shape)
            .clickable(onClick = onClick)
            .padding(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        CloudyCover(playlist.coverUrl, Modifier.size(62.dp), cornerRadius = 10)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            val qq = playlist.source == "qq"
            val tint = if (qq) colors.smoothGreen else sc.highlight
            CloudyBadge(if (qq) "QQ 音乐" else "网易云", container = tint.copy(alpha = 0.14f), tint = tint)
            Text(
                text = playlist.name.ifBlank { "排行榜" },
                color = sc.text,
                style = MaterialTheme.typography.titleSmall,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun AllChartsDialog(
    charts: List<Playlist>,
    onSelect: (Long) -> Unit,
    onDismiss: () -> Unit,
) {
    val sc = SaltTheme.colors
    var sourceFilter by remember { mutableStateOf("all") }
    val filteredCharts = remember(charts, sourceFilter) {
        when (sourceFilter) {
            "netease" -> charts.filter { it.source != "qq" }
            "qq" -> charts.filter { it.source == "qq" }
            else -> charts
        }
    }
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth(0.94f)
                .fillMaxHeight(0.80f)
                .widthIn(max = 720.dp),
            shape = RoundedCornerShape(22.dp),
            color = sc.popup,
            border = BorderStroke(0.5.dp, sc.stroke),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Column {
                        Text(
                            text = "全部排行榜",
                            color = sc.text,
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = "共 ${filteredCharts.size} 个榜单",
                            color = sc.subText,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, contentDescription = "关闭", tint = sc.subText)
                    }
                }

                CloudySegmentedPill(
                    options = listOf(
                        "all" to "全部",
                        "netease" to "网易云",
                        "qq" to "QQ 音乐",
                    ),
                    selected = sourceFilter,
                    onSelect = { sourceFilter = it },
                )

                LazyVerticalGrid(
                    columns = GridCells.Adaptive(minSize = 156.dp),
                    modifier = Modifier.fillMaxSize(),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    contentPadding = PaddingValues(bottom = 8.dp),
                ) {
                    items(
                        count = filteredCharts.size,
                        key = { idx -> "${filteredCharts[idx].source}-${filteredCharts[idx].id}" },
                    ) { idx ->
                        val playlist = filteredCharts[idx]
                        ChartCard(
                            playlist = playlist,
                            onClick = { onSelect(playlist.id) },
                        )
                    }
                }
            }
        }
    }
}
