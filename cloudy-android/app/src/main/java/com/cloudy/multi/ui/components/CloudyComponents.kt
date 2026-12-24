@file:OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
package com.cloudy.multi.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import coil.request.ImageRequest
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.theme.CloudyTheme
import com.moriafly.salt.ui.SaltTheme

@Composable
fun CloudyCard(
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val sc = SaltTheme.colors
    Surface(
        modifier = modifier,
        shape = SaltTheme.shapes.medium,
        color = sc.subBackground,
        border = BorderStroke(0.5.dp, sc.stroke),
    ) {
        Column(modifier = Modifier.padding(16.dp), content = content)
    }
}

@Composable
fun CloudyBadge(
    text: String,
    modifier: Modifier = Modifier,
    container: Color = CloudyTheme.colors.capsule,
    tint: Color = CloudyTheme.colors.textSecondary,
) {
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(6.dp))
            .background(container)
            .padding(horizontal = 6.dp, vertical = 2.dp),
    ) {
        Text(
            text = text,
            color = tint,
            fontSize = 10.sp,
            lineHeight = 13.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
    }
}

@Composable
fun CloudySegmentedPill(
    options: List<Pair<String, String>>,
    selected: String,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    val shape = RoundedCornerShape(12.dp)
    val itemShape = RoundedCornerShape(9.dp)
    Row(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .background(sc.subBackground)
            .border(0.5.dp, sc.stroke, shape)
            .padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        options.forEach { (value, label) ->
            val isSelected = value == selected
            val background by animateColorAsState(
                targetValue = if (isSelected) sc.highlight.copy(alpha = 0.16f) else Color.Transparent,
                label = "segmentBackground",
            )
            Box(
                modifier = Modifier
                    .weight(1f)
                    .clip(itemShape)
                    .background(background)
                    .clickable { onSelect(value) }
                    .padding(vertical = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = label,
                    color = if (isSelected) sc.highlight else sc.subText,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                )
            }
        }
    }
}

internal fun normalizedCoverUrl(url: String, sizePx: Int = 600): String =
    normalizeCoverUrlPure(url, sizePx)

internal fun normalizeCoverUrlPure(url: String, sizePx: Int = 600): String {
    val raw = url.trim()
    if (raw.isEmpty()) return ""
    val secure = if (raw.startsWith("http://", ignoreCase = true)) "https://${raw.drop(7)}" else raw
    val schemeEnd = secure.indexOf("://")
    if (schemeEnd <= 0) return secure
    val scheme = secure.substring(0, schemeEnd)
    val rest = secure.substring(schemeEnd + 3)
    val authorityEnd = rest.indexOfFirst { it == '/' || it == '?' || it == '#' }
        .let { if (it < 0) rest.length else it }
    val authority = rest.substring(0, authorityEnd)
    val host = authority.substringAfterLast('@').substringBefore(':').lowercase()
    val afterAuthority = rest.substring(authorityEnd)
    val qqHost = host == "y.qq.com" || host.endsWith(".y.qq.com") ||
        host == "y.gtimg.cn" || host.endsWith(".y.gtimg.cn")
    if (qqHost) {
        return if (sizePx >= 500) {
            secure
                .replace("T002R300x300M000", "T002R800x800M000")
                .replace("T002R500x500M000", "T002R800x800M000")
        } else {
            secure
        }
    }
    if (host != "music.126.net" && !host.endsWith(".music.126.net")) return secure
    val hashIndex = afterAuthority.indexOf('#')
    val beforeHash = if (hashIndex < 0) afterAuthority else afterAuthority.substring(0, hashIndex)
    val fragment = if (hashIndex < 0) "" else afterAuthority.substring(hashIndex)
    val queryIndex = beforeHash.indexOf('?')
    val path = if (queryIndex < 0) beforeHash else beforeHash.substring(0, queryIndex)
    val query = if (queryIndex < 0) "" else beforeHash.substring(queryIndex + 1)
    val keptQuery = query.split('&')
        .filter { it.isNotEmpty() && it.substringBefore('=') != "param" }
    val nextQuery = (keptQuery + "param=${sizePx}y${sizePx}").joinToString("&")
    return "$scheme://$authority$path?$nextQuery$fragment"
}

@Composable
fun CloudyCover(
    url: String,
    modifier: Modifier = Modifier,
    cornerRadius: Int = 10,
    imageSizePx: Int = 600,
) {
    val colors = CloudyTheme.colors
    val shape = RoundedCornerShape(cornerRadius.dp)
    val context = LocalContext.current
    val request = remember(context, url, imageSizePx) {
        val normalizedUrl = normalizedCoverUrl(url, imageSizePx)
        ImageRequest.Builder(context).data(normalizedUrl).size(imageSizePx).crossfade(true).build()
    }
    Box(
        modifier = modifier
            .clip(shape)
            .background(Brush.linearGradient(listOf(colors.capsule, colors.card)))
            .border(0.75.dp, Brush.linearGradient(listOf(
                Color.White.copy(alpha = 0.24f), colors.outline.copy(alpha = 0.32f),
            )), shape),
        contentAlignment = Alignment.Center,
    ) {
        Icon(Icons.Rounded.MusicNote, null, tint = colors.textTertiary, modifier = Modifier.size(22.dp))
        if (url.isNotBlank()) {
            AsyncImage(
                model = request,
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        }
    }
}

@Composable
fun CloudySourceBadge(track: Track) {
    when (track.source) {
        "qq" -> CloudyBadge(
            text = "QQ",
            container = CloudyTheme.colors.smoothGreen.copy(alpha = 0.12f),
            tint = CloudyTheme.colors.smoothGreen,
        )
        else -> CloudyBadge(
            text = "网易云",
            container = CloudyTheme.colors.coral.copy(alpha = 0.14f),
            tint = CloudyTheme.colors.coral,
        )
    }
}

@Composable
fun CloudyTrackRow(
    track: Track,
    isPlaying: Boolean,
    dimVip: Boolean,
    localPlaylists: List<Playlist>,
    onPlay: (Track) -> Unit,
    onAddToPlaylist: (Track, Long) -> Unit,
    onSwitchSource: (Track) -> Unit,
    modifier: Modifier = Modifier,
    trackNumber: Int? = null,
    onRemove: (() -> Unit)? = null,
    onSetAsPlaylistCover: ((Track) -> Unit)? = null,
) {
    val colors = CloudyTheme.colors
    val dimmed = dimVip && !track.playable
    var menuOpen by remember { mutableStateOf(false) }
    var showPlaylists by remember { mutableStateOf(false) }
    val titleAlpha = if (dimmed) 0.45f else 1f

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
        color = if (isPlaying) colors.coral.copy(alpha = 0.11f) else Color.Transparent,
        onClick = { onPlay(track) },
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (trackNumber != null) {
                Box(
                    modifier = Modifier.width(28.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    if (isPlaying) {
                        Icon(
                            imageVector = Icons.Rounded.GraphicEq,
                            contentDescription = "正在播放",
                            tint = colors.coral,
                            modifier = Modifier.size(16.dp),
                        )
                    } else {
                        Text(
                            text = trackNumber.toString(),
                            color = colors.textTertiary,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.Medium,
                            textAlign = TextAlign.Center,
                        )
                    }
                }
                Spacer(Modifier.width(6.dp))
            }

            CloudyCover(
                url = track.picUrl,
                modifier = Modifier.size(48.dp),
                cornerRadius = 10,
            )
            Spacer(Modifier.width(12.dp))
            Column(modifier = Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        text = track.name.ifBlank { "未知曲目" },
                        color = if (isPlaying) colors.coral else colors.textPrimary.copy(alpha = titleAlpha),
                        style = MaterialTheme.typography.bodyLarge,
                        fontWeight = if (isPlaying) FontWeight.SemiBold else FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (track.fee != 0) {
                        Spacer(Modifier.width(6.dp))
                        CloudyBadge(
                            text = "VIP",
                            container = colors.vipGold.copy(alpha = 0.16f),
                            tint = colors.vipGold,
                        )
                    }
                }
                Spacer(Modifier.height(3.dp))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    CloudySourceBadge(track)
                    Spacer(Modifier.width(6.dp))
                    Text(
                        text = buildString {
                            append(track.artists.ifBlank { "未知歌手" })
                            if (track.album.isNotBlank()) {
                                append(" · ").append(track.album)
                            }
                        },
                        color = colors.textSecondary.copy(alpha = if (dimmed) 0.45f else 1f),
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (isPlaying && trackNumber == null) {
                Icon(
                    imageVector = Icons.Rounded.GraphicEq,
                    contentDescription = "正在播放",
                    tint = colors.coral,
                    modifier = Modifier.size(18.dp),
                )
            }
            Box {
                IconButton(onClick = { menuOpen = true }) {
                    Icon(
                        imageVector = Icons.Rounded.MoreVert,
                        contentDescription = "更多",
                        tint = colors.textTertiary,
                    )
                }
                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                    if (onRemove != null) {
                        DropdownMenuItem(
                            text = { Text("从歌单移除") },
                            onClick = {
                                menuOpen = false
                                onRemove()
                            },
                        )
                    }
                    DropdownMenuItem(
                        text = { Text("加入歌单 / 收藏") },
                        enabled = localPlaylists.isNotEmpty(),
                        onClick = {
                                menuOpen = false
                                showPlaylists = true
                        },
                    )
                    if (onSetAsPlaylistCover != null && track.picUrl.isNotBlank()) {
                        DropdownMenuItem(
                            text = { Text("设为歌单封面") },
                            onClick = {
                                menuOpen = false
                                onSetAsPlaylistCover(track)
                            },
                        )
                    }
                    DropdownMenuItem(
                        text = { Text("换下一音源播放") },
                        onClick = {
                            menuOpen = false
                            onSwitchSource(track)
                        },
                    )
                }
                DropdownMenu(expanded = showPlaylists, onDismissRequest = { showPlaylists = false }) {
                    Text(
                        text = "选择目标歌单",
                        color = colors.textSecondary,
                        style = MaterialTheme.typography.labelMedium,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                    )
                    localPlaylists.forEach { playlist ->
                        val label = if (playlist.source == "qq") "${playlist.name} (QQ)" else playlist.name
                        DropdownMenuItem(
                            text = { Text(label) },
                            onClick = {
                                showPlaylists = false
                                menuOpen = false
                                onAddToPlaylist(track, playlist.id)
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
fun CloudyPlaylistCard(
    playlist: Playlist,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = CloudyTheme.colors
    Column(
        modifier = modifier
            .clickable(onClick = onClick)
            .padding(2.dp),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .aspectRatio(1f)
                .clip(RoundedCornerShape(12.dp)),
        ) {
            CloudyCover(
                url = playlist.coverUrl,
                modifier = Modifier.fillMaxSize(),
                cornerRadius = 12,
            )
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(44.dp)
                    .align(Alignment.TopCenter)
                    .background(
                        Brush.verticalGradient(
                            listOf(Color.Black.copy(alpha = 0.45f), Color.Transparent),
                        ),
                    ),
            )
            val countText = formatPlayCount(playlist.playCount)
            if (countText.isNotBlank()) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .align(Alignment.TopEnd)
                        .padding(8.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color(0x820E0E18))
                        .border(0.5.dp, Color.White.copy(alpha = 0.22f), RoundedCornerShape(50))
                        .padding(start = 4.dp, end = 7.dp, top = 3.dp, bottom = 3.dp),
                ) {
                    Icon(Icons.Rounded.PlayArrow, "播放量", Modifier.size(13.dp), tint = Color.White)
                    Text(
                        text = countText,
                        color = Color.White.copy(alpha = 0.92f),
                        fontSize = 10.sp,
                        lineHeight = 13.sp,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                    )
                }
            }
        }
        Spacer(Modifier.height(8.dp))
        Text(
            text = playlist.name.ifBlank { "未命名歌单" },
            color = colors.textPrimary,
            style = MaterialTheme.typography.bodyMedium,
            fontWeight = FontWeight.Medium,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            lineHeight = 18.sp,
        )
    }
}

private fun formatPlayCount(value: Long): String = when {
    value >= 100_000_000 -> "${value / 100_000_000}亿"
    value >= 10_000 -> "${value / 10_000}万"
    value > 0 -> value.toString()
    else -> ""
}
