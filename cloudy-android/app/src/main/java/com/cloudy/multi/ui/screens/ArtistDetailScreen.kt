@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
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
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import coil.compose.AsyncImage
import coil.request.ImageRequest
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.components.CloudyBadge
import com.cloudy.multi.ui.components.CloudySegmentedPill
import com.cloudy.multi.ui.components.CloudyTrackRow
import com.cloudy.multi.ui.components.normalizedCoverUrl
import com.moriafly.salt.ui.SaltTheme
import com.moriafly.salt.ui.TitleBar

@Composable
fun ArtistDetailScreen(
    state: AppUiState,
    playingTrackId: Long?,
    playingSource: String? = null,
    onBack: () -> Unit,
    onSelectTab: (String) -> Unit,
    onLoadMoreLatest: () -> Unit,
    onPlayAll: (List<Track>, Int) -> Unit,
    onAddToPlaylist: (Track, Long) -> Unit,
    onSwitchSource: (Track) -> Unit,
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    val artist = state.openedArtist

    if (artist == null) {
        Column(modifier = modifier.fillMaxSize()) {
            TitleBar(
                onBack = onBack,
                text = "歌手主页",
                showBackBtn = true,
            )
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                if (state.artistLoading) {
                    CircularProgressIndicator(color = sc.highlight)
                } else {
                    Text(
                        text = "歌手加载失败或不存在",
                        color = sc.subText,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }
        return
    }

    val displayedTracks = if (state.artistTab == "latest") state.artistLatestTracks else artist.songs
    val avatarUrl = normalizedCoverUrl(artist.avatar, 600)
    val context = LocalContext.current
    val dualAggregated = artist.neteaseId > 0L && (artist.source == "qq" || artist.songs.any { it.id < 0L })

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Column(modifier = Modifier.widthIn(max = 920.dp).fillMaxSize()) {
            TitleBar(
                onBack = onBack,
                text = artist.name.ifBlank { "歌手主页" },
                showBackBtn = true,
            )
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 8.dp, bottom = 120.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                item {
                    Surface(
                        shape = RoundedCornerShape(18.dp),
                        color = sc.subBackground,
                        border = BorderStroke(0.5.dp, sc.stroke),
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 4.dp, vertical = 4.dp),
                    ) {
                        Column(modifier = Modifier.padding(16.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Box(
                                    modifier = Modifier
                                        .size(84.dp)
                                        .clip(CircleShape)
                                        .border(0.5.dp, sc.stroke, CircleShape),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    if (avatarUrl.isNotBlank()) {
                                        AsyncImage(
                                            model = ImageRequest.Builder(context)
                                                .data(avatarUrl)
                                                .crossfade(true)
                                                .build(),
                                            contentDescription = artist.name,
                                            contentScale = ContentScale.Crop,
                                            modifier = Modifier.fillMaxSize(),
                                        )
                                    } else {
                                        Icon(
                                            imageVector = Icons.Rounded.Person,
                                            contentDescription = null,
                                            tint = sc.subText,
                                            modifier = Modifier.size(36.dp),
                                        )
                                    }
                                }
                                Spacer(Modifier.width(16.dp))
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = artist.name.ifBlank { "未知歌手" },
                                        color = sc.text,
                                        style = MaterialTheme.typography.headlineSmall,
                                        fontWeight = FontWeight.Bold,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Spacer(Modifier.height(6.dp))
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        CloudyBadge(
                                            when {
                                                dualAggregated -> "网易云 + QQ 聚合"
                                                artist.source == "qq" -> "QQ 音乐"
                                                else -> "网易云"
                                            },
                                        )
                                        val meta = buildList {
                                            if (artist.musicSize > 0) add("${artist.musicSize} 首歌曲")
                                            if (artist.albumSize > 0) add("${artist.albumSize} 张专辑")
                                        }.joinToString(" · ")
                                        if (meta.isNotBlank()) {
                                            Text(
                                                text = meta,
                                                color = sc.subText,
                                                style = MaterialTheme.typography.bodySmall,
                                            )
                                        }
                                    }
                                }
                            }
                            if (artist.briefDesc.isNotBlank()) {
                                Spacer(Modifier.height(10.dp))
                                Text(
                                    text = artist.briefDesc,
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 3,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            Spacer(Modifier.height(12.dp))
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Surface(
                                    shape = RoundedCornerShape(999.dp),
                                    color = sc.highlight,
                                    onClick = {
                                        if (displayedTracks.isNotEmpty()) {
                                            onPlayAll(displayedTracks, 0)
                                        }
                                    },
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 9.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Icon(
                                            imageVector = Icons.Rounded.PlayArrow,
                                            contentDescription = null,
                                            tint = Color.White,
                                            modifier = Modifier.size(18.dp),
                                        )
                                        Spacer(Modifier.width(6.dp))
                                        Text(
                                            text = "播放全部 (${displayedTracks.size})",
                                            color = Color.White,
                                            style = MaterialTheme.typography.labelLarge,
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                item {
                    CloudySegmentedPill(
                        options = listOf("hot" to "热门", "latest" to "最新"),
                        selected = state.artistTab,
                        onSelect = onSelectTab,
                        modifier = Modifier.padding(horizontal = 4.dp, vertical = 4.dp),
                    )
                }

                if (state.artistTab == "latest" && state.artistLatestLoading && displayedTracks.isEmpty()) {
                    item {
                        Box(
                            modifier = Modifier.fillMaxWidth().padding(vertical = 48.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            CircularProgressIndicator(color = sc.highlight)
                        }
                    }
                } else if (displayedTracks.isEmpty()) {
                    item {
                        Box(
                            modifier = Modifier.fillMaxWidth().padding(vertical = 48.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = "暂无歌曲",
                                color = sc.subText,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        }
                    }
                } else {
                    itemsIndexed(displayedTracks, key = { index, t -> "$index-${t.source}-${t.id}" }) { index, track ->
                        CloudyTrackRow(
                            track = track,
                            isPlaying = playingTrackId != null && track.id == playingTrackId && track.source == playingSource,
                            dimVip = state.settings.dimVipTracks,
                            localPlaylists = state.localPlaylists + state.qqPlaylists,
                            onPlay = { onPlayAll(displayedTracks, index) },
                            onAddToPlaylist = onAddToPlaylist,
                            onSwitchSource = onSwitchSource,
                        )
                    }
                    if (state.artistTab == "latest" && state.artistLatestMore) {
                        item {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 14.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                if (state.artistLatestLoading) {
                                    CircularProgressIndicator(
                                        color = sc.highlight,
                                        modifier = Modifier.size(24.dp),
                                        strokeWidth = 2.dp,
                                    )
                                } else {
                                    TextButton(onClick = onLoadMoreLatest) {
                                        Text("加载更多", color = sc.highlight, fontWeight = FontWeight.Medium)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
