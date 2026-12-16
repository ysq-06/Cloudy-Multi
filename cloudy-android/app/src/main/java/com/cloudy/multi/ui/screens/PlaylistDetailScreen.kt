@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui.screens

import android.os.Build
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import coil.compose.AsyncImage
import coil.request.ImageRequest
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.ResolvedPlaylistImport
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.components.CloudyCover
import com.cloudy.multi.ui.components.CloudyTrackRow
import com.cloudy.multi.ui.components.PlaylistLinkImportDialog
import com.cloudy.multi.ui.components.PlaylistNameInputDialog
import com.cloudy.multi.ui.components.normalizedCoverUrl
import com.cloudy.multi.ui.theme.CloudyColors
import com.cloudy.multi.ui.theme.CloudyTheme
import com.moriafly.salt.ui.SaltTheme
import com.moriafly.salt.ui.TitleBar

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun PlaylistDetailScreen(
    state: AppUiState,
    isLocal: Boolean,
    playingTrackId: Long?,
    playingSource: String? = null,
    onBack: () -> Unit,
    onPlayAll: (List<Track>, Int) -> Unit,
    onPlayTrack: (Track) -> Unit,
    onAddToPlaylist: (Track, Long) -> Unit,
    onSwitchSource: (Track) -> Unit,
    onRemoveTrack: (Long, Long) -> Unit,
    isQQPlaylist: Boolean = false,
    onRenamePlaylist: (Long, String) -> Unit = { _, _ -> },
    onSetPlaylistCover: (Long, String) -> Unit = { _, _ -> },
    onResolvePlaylistLink: suspend (String) -> ResolvedPlaylistImport = { ResolvedPlaylistImport() },
    onImportResolvedTracks: (Long?, String, String, List<Track>, (Long) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onOpenPlaylist: (Long) -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    val playlist: Playlist? = state.openedPlaylist

    if (playlist == null) {
        Column(modifier = modifier.fillMaxSize()) {
            TitleBar(
                onBack = onBack,
                text = "歌单详情",
                showBackBtn = true,
            )
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                if (state.playlistLoading) {
                    CircularProgressIndicator(color = sc.highlight)
                } else {
                    Text(
                        text = "歌单加载失败或不存在",
                        color = sc.subText,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }
        return
    }

    val tracks = remember(playlist.tracks) { playlist.tracks }
    val context = LocalContext.current
    var showRenameDialog by remember { mutableStateOf(false) }
    var showLinkImportDialog by remember { mutableStateOf(false) }
    val canRename = isLocal || (isQQPlaylist && playlist.specialType != 5)

    if (showRenameDialog) {
        PlaylistNameInputDialog(
            title = if (isQQPlaylist) "重命名 QQ 歌单" else "重命名聚合歌单",
            initialValue = playlist.name,
            confirmLabel = "保存",
            onDismiss = { showRenameDialog = false },
            onConfirm = { newName ->
                showRenameDialog = false
                onRenamePlaylist(playlist.id, newName)
            },
        )
    }

    if (showLinkImportDialog) {
        PlaylistLinkImportDialog(
            currentLocalPlaylistId = if (isLocal) playlist.id else null,
            onDismiss = { showLinkImportDialog = false },
            onResolveLink = onResolvePlaylistLink,
            onConfirmImport = { destId, newName, coverUrl, selectedTracks ->
                showLinkImportDialog = false
                onImportResolvedTracks(destId, newName, coverUrl, selectedTracks) { targetId ->
                    if (targetId != playlist.id) {
                        onOpenPlaylist(targetId)
                    }
                }
            },
        )
    }
    val heroRequest = remember(context, playlist.coverUrl) {
        ImageRequest.Builder(context)
            .data(normalizedCoverUrl(playlist.coverUrl))
            .crossfade(true)
            .build()
    }

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 1040.dp),
        ) {
            TitleBar(
                onBack = onBack,
                text = "歌单详情",
                showBackBtn = true,
            )

            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 130.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                item {
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 4.dp, bottom = 12.dp),
                        shape = SaltTheme.shapes.medium,
                        color = sc.subBackground,
                        border = BorderStroke(0.5.dp, sc.stroke),
                    ) {
                        Box(modifier = Modifier.fillMaxWidth()) {
                            if (playlist.coverUrl.isNotBlank()) {
                                AsyncImage(
                                    model = heroRequest,
                                    contentDescription = null,
                                    contentScale = ContentScale.Crop,
                                    modifier = Modifier
                                        .matchParentSize()
                                        .then(
                                            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                                                Modifier.blur(48.dp)
                                            } else {
                                                Modifier
                                            },
                                        ),
                                )
                                Box(
                                    modifier = Modifier
                                        .matchParentSize()
                                        .background(
                                            Brush.horizontalGradient(
                                                listOf(
                                                    sc.subBackground.copy(alpha = 0.80f),
                                                    sc.subBackground.copy(alpha = 0.94f),
                                                ),
                                            ),
                                        ),
                                )
                            }
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(16.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                CloudyCover(
                                    url = playlist.coverUrl,
                                    modifier = Modifier
                                        .size(124.dp)
                                        .shadow(14.dp, RoundedCornerShape(16.dp), clip = false)
                                        .border(0.5.dp, sc.stroke, RoundedCornerShape(16.dp)),
                                    cornerRadius = 16,
                                )
                                Spacer(Modifier.width(16.dp))
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = playlist.name.ifBlank { "未命名歌单" },
                                        color = sc.text,
                                        style = MaterialTheme.typography.headlineSmall,
                                        fontWeight = FontWeight.Bold,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Spacer(Modifier.height(6.dp))
                                    Text(
                                        text = "${playlist.trackCount} 首 · ${if (playlist.source == "qq") "QQ 音乐" else if (isLocal) "本地聚合" else "网易云音乐"}",
                                        color = sc.subText,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                    if (playlist.description.isNotBlank()) {
                                        Spacer(Modifier.height(6.dp))
                                        Text(
                                            text = playlist.description,
                                            color = colors.textTertiary,
                                            style = MaterialTheme.typography.bodySmall,
                                            maxLines = 2,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    Spacer(Modifier.height(14.dp))
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        verticalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Surface(
                                            shape = RoundedCornerShape(999.dp),
                                            color = sc.highlight,
                                            onClick = { onPlayAll(tracks, 0) },
                                        ) {
                                            Row(
                                                modifier = Modifier.padding(horizontal = 18.dp, vertical = 8.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Icon(
                                                    imageVector = Icons.Rounded.PlayArrow,
                                                    contentDescription = null,
                                                    tint = sc.onHighlight,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                                Spacer(Modifier.width(4.dp))
                                                Text(
                                                    text = "全部播放",
                                                    color = sc.onHighlight,
                                                    style = MaterialTheme.typography.labelLarge,
                                                    fontWeight = FontWeight.SemiBold,
                                                )
                                            }
                                        }
                                        if (isLocal) {
                                            Surface(
                                                shape = RoundedCornerShape(999.dp),
                                                color = sc.background,
                                                border = BorderStroke(0.5.dp, sc.stroke),
                                                onClick = { showLinkImportDialog = true },
                                            ) {
                                                Row(
                                                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                ) {
                                                    Icon(
                                                        imageVector = Icons.Rounded.Link,
                                                        contentDescription = null,
                                                        tint = sc.text,
                                                        modifier = Modifier.size(16.dp),
                                                    )
                                                    Spacer(Modifier.width(4.dp))
                                                    Text(
                                                        text = "链接导入",
                                                        color = sc.text,
                                                        style = MaterialTheme.typography.labelLarge,
                                                    )
                                                }
                                            }
                                        }
                                        if (canRename) {
                                            Surface(
                                                shape = RoundedCornerShape(999.dp),
                                                color = sc.background,
                                                border = BorderStroke(0.5.dp, sc.stroke),
                                                onClick = { showRenameDialog = true },
                                            ) {
                                                Row(
                                                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                ) {
                                                    Icon(
                                                        imageVector = Icons.Rounded.Edit,
                                                        contentDescription = null,
                                                        tint = sc.text,
                                                        modifier = Modifier.size(16.dp),
                                                    )
                                                    Spacer(Modifier.width(4.dp))
                                                    Text(
                                                        text = "重命名",
                                                        color = sc.text,
                                                        style = MaterialTheme.typography.labelLarge,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                if (tracks.isEmpty()) {
                    item {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 48.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (state.playlistLoading) {
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(18.dp),
                                        strokeWidth = 2.dp,
                                        color = sc.highlight,
                                    )
                                    Spacer(Modifier.width(10.dp))
                                    Text(
                                        text = "正在加载曲目…",
                                        color = sc.subText,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                }
                            } else if (state.playlistError != null) {
                                Column(
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Text(
                                        text = "歌单加载失败：${state.playlistError}",
                                        color = CloudyColors.DangerRed,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                    com.moriafly.salt.ui.Button(
                                        onClick = { onOpenPlaylist(playlist.id) },
                                        text = "重试",
                                    )
                                }
                            } else {
                                Text(
                                    text = if (playlist.specialType == 5) "该歌单暂无歌曲" else "歌单暂无可播放曲目",
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        }
                    }
                }

                itemsIndexed(tracks, key = { _, t -> "${t.source}-${t.id}" }) { index, track ->
                    CloudyTrackRow(
                        track = track,
                        isPlaying = track.id == playingTrackId && (playingSource == null || track.source == playingSource),
                        dimVip = state.settings.dimVipTracks,
                        localPlaylists = state.localPlaylists + state.qqPlaylists,
                        trackNumber = index + 1,
                        onPlay = onPlayTrack,
                        onAddToPlaylist = onAddToPlaylist,
                        onSwitchSource = onSwitchSource,
                        onRemove = if (isLocal || isQQPlaylist) {
                            { onRemoveTrack(playlist.id, track.id) }
                        } else {
                            null
                        },
                        onSetAsPlaylistCover = if (isLocal) {
                            { t -> onSetPlaylistCover(playlist.id, t.picUrl) }
                        } else {
                            null
                        },
                    )
                }
            }
        }
    }
}
