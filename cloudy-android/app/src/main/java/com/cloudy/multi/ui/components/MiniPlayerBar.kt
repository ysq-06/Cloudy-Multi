@file:OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
package com.cloudy.multi.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.QueueMusic
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.cloudy.multi.ui.PlayerUiState
import com.cloudy.multi.ui.theme.CloudyTheme
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.flow.StateFlow

/** Salt Player 12.9 floating capsule mini-player with live lyric subtitle and flat controls. */
@Composable
fun MiniPlayerBar(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>? = null,
    onTogglePlay: () -> Unit,
    onNext: () -> Unit = {},
    onOpen: () -> Unit,
    onOpenQueue: () -> Unit = onNext,
    modifier: Modifier = Modifier,
) {
    val track = playerState.currentTrack ?: return
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    val liveLyric = playerState.lyrics.getOrNull(playerState.activeLyricIndex)
        ?.text
        ?.trim()
        ?.takeIf { it.isNotEmpty() }
    val subtitle = liveLyric ?: buildString {
        append(track.artists.ifBlank { "未知歌手" })
        val route = playerState.currentRoute
        if (route != null && route.sourceName.isNotBlank()) {
            append(" · ").append(route.sourceName)
        }
    }

    val containerColor = if (colors.isDark) Color(0xEB222226) else Color(0xF5FFFFFF)
    val borderColor = if (colors.isDark) Color.White.copy(alpha = 0.08f) else sc.stroke

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .widthIn(max = 560.dp),
        shape = RoundedCornerShape(22.dp),
        color = containerColor,
        border = BorderStroke(0.5.dp, borderColor),
        shadowElevation = 8.dp,
        onClick = onOpen,
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                CloudyCover(
                    url = track.picUrl,
                    modifier = Modifier.size(38.dp),
                    cornerRadius = 8,
                    imageSizePx = 160,
                )
                Spacer(Modifier.width(10.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = track.name.ifBlank { "未知曲目" },
                        color = sc.text,
                        fontSize = 14.sp,
                        lineHeight = 18.sp,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = subtitle,
                        color = sc.subText,
                        fontSize = 12.sp,
                        lineHeight = 16.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Spacer(Modifier.width(4.dp))
                IconButton(
                    onClick = onTogglePlay,
                    modifier = Modifier.size(36.dp),
                ) {
                    if (playerState.buffering) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(18.dp),
                            strokeWidth = 2.dp,
                            color = sc.text,
                        )
                    } else {
                        Icon(
                            imageVector = if (playerState.playing) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                            contentDescription = if (playerState.playing) "暂停" else "播放",
                            tint = sc.text,
                            modifier = Modifier.size(24.dp),
                        )
                    }
                }
                IconButton(
                    onClick = onOpenQueue,
                    modifier = Modifier.size(36.dp),
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Rounded.QueueMusic,
                        contentDescription = "播放队列",
                        tint = sc.text,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
            MiniProgressHairline(
                positionMsFlow = positionMsFlow,
                fallbackPositionMs = playerState.positionMs,
                durationMs = playerState.durationMs,
                trackColor = sc.stroke,
                fillColor = sc.highlight,
            )
        }
    }
}

@Composable
private fun MiniProgressHairline(
    positionMsFlow: StateFlow<Long>?,
    fallbackPositionMs: Long,
    durationMs: Long,
    trackColor: Color,
    fillColor: Color,
) {
    val livePos = if (positionMsFlow != null) {
        val pos by positionMsFlow.collectAsState()
        pos
    } else {
        fallbackPositionMs
    }
    val progress = if (durationMs > 0) {
        (livePos.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
    } else {
        0f
    }
    if (progress > 0f) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .height(1.5.dp)
                .drawBehind {
                    val r = CornerRadius(1.dp.toPx(), 1.dp.toPx())
                    drawRoundRect(color = trackColor, cornerRadius = r)
                    drawRoundRect(
                        color = fillColor,
                        size = Size(size.width * progress, size.height),
                        cornerRadius = r,
                    )
                },
        )
    }
}
