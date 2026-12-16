package com.cloudy.multi.ui.components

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
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ChatBubbleOutline
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.cloudy.multi.data.CommentItem
import com.cloudy.multi.data.Track
import com.moriafly.salt.ui.SaltTheme
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
fun CommentsSheet(
    track: Track,
    hot: List<CommentItem>,
    comments: List<CommentItem>,
    total: Int,
    more: Boolean,
    loading: Boolean,
    loadingMore: Boolean,
    error: String?,
    onLoadMore: () -> Unit,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
) {
    val sc = SaltTheme.colors
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 12.dp, vertical = 20.dp),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .widthIn(max = 640.dp)
                    .fillMaxHeight(0.88f),
                shape = RoundedCornerShape(22.dp),
                color = Color(0xFF15151C),
                border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.14f)),
            ) {
                Column(modifier = Modifier.fillMaxSize().padding(16.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Icon(
                            imageVector = Icons.Rounded.ChatBubbleOutline,
                            contentDescription = null,
                            tint = sc.highlight,
                            modifier = Modifier.size(20.dp),
                        )
                        Spacer(Modifier.width(10.dp))
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = if (total > 0) "评论 · $total" else "评论",
                                color = Color.White,
                                fontSize = 18.sp,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = listOf(track.name, track.artists).filter { it.isNotBlank() }.joinToString(" · "),
                                color = Color.White.copy(alpha = 0.56f),
                                fontSize = 12.sp,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        IconButton(onClick = onDismiss) {
                            Icon(Icons.Rounded.Close, "关闭", tint = Color.White.copy(alpha = 0.75f))
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    HorizontalDivider(color = Color.White.copy(alpha = 0.08f))
                    when {
                        loading -> Box(modifier = Modifier.fillMaxWidth().weight(1f), contentAlignment = Alignment.Center) {
                            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                CircularProgressIndicator(modifier = Modifier.size(24.dp), strokeWidth = 2.dp, color = sc.highlight)
                                Spacer(Modifier.height(10.dp))
                                Text("正在加载评论…", color = Color.White.copy(alpha = 0.5f), fontSize = 12.sp)
                            }
                        }
                        error != null && hot.isEmpty() && comments.isEmpty() -> Box(
                            modifier = Modifier.fillMaxWidth().weight(1f),
                            contentAlignment = Alignment.Center,
                        ) {
                            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                Text(
                                    text = error,
                                    color = Color.White.copy(alpha = 0.62f),
                                    fontSize = 13.sp,
                                    lineHeight = 18.sp,
                                    textAlign = TextAlign.Center,
                                    modifier = Modifier.padding(horizontal = 16.dp),
                                )
                                Spacer(Modifier.height(14.dp))
                                Text(
                                    text = "重试",
                                    color = sc.highlight,
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.Medium,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .border(0.5.dp, sc.highlight.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                                        .clickable(onClick = onRetry)
                                        .padding(horizontal = 24.dp, vertical = 9.dp),
                                )
                            }
                        }
                        hot.isEmpty() && comments.isEmpty() -> Box(
                            modifier = Modifier.fillMaxWidth().weight(1f),
                            contentAlignment = Alignment.Center,
                        ) {
                            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                Box(
                                    modifier = Modifier
                                        .size(48.dp)
                                        .clip(CircleShape)
                                        .background(Color.White.copy(alpha = 0.06f)),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.ChatBubbleOutline,
                                        contentDescription = null,
                                        tint = Color.White.copy(alpha = 0.42f),
                                        modifier = Modifier.size(22.dp),
                                    )
                                }
                                Spacer(Modifier.height(12.dp))
                                Text(
                                    text = "暂无评论",
                                    color = Color.White.copy(alpha = 0.62f),
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.Medium,
                                )
                                Spacer(Modifier.height(4.dp))
                                Text(
                                    text = "这首歌还没有人评论",
                                    color = Color.White.copy(alpha = 0.4f),
                                    fontSize = 12.sp,
                                )
                            }
                        }
                        else -> LazyColumn(
                            modifier = Modifier.fillMaxWidth().weight(1f),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                            contentPadding = PaddingValues(vertical = 12.dp),
                        ) {
                            if (hot.isNotEmpty()) {
                                item(key = "hot-title") { CommentSectionTitle("热门评论") }
                                items(hot, key = { "hot-${it.id}" }) { CommentRow(it) }
                            }
                            if (comments.isNotEmpty()) {
                                item(key = "latest-title") { CommentSectionTitle("最新评论") }
                                items(comments, key = { "latest-${it.id}" }) { CommentRow(it) }
                            }
                            if (error != null) {
                                item(key = "error") {
                                    Text(
                                        text = error,
                                        color = Color.White.copy(alpha = 0.55f),
                                        fontSize = 12.sp,
                                        lineHeight = 17.sp,
                                        textAlign = TextAlign.Center,
                                        modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp),
                                    )
                                }
                            }
                            if (more) {
                                item(key = "load-more") {
                                    Row(
                                        modifier = Modifier.fillMaxWidth().padding(vertical = 6.dp),
                                        horizontalArrangement = Arrangement.Center,
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        if (loadingMore) {
                                            Box(
                                                modifier = Modifier.height(36.dp),
                                                contentAlignment = Alignment.Center,
                                            ) {
                                                CircularProgressIndicator(
                                                    modifier = Modifier.size(18.dp),
                                                    strokeWidth = 2.dp,
                                                    color = sc.highlight,
                                                )
                                            }
                                        } else {
                                            Text(
                                                text = "加载更多",
                                                color = sc.highlight,
                                                fontSize = 13.sp,
                                                fontWeight = FontWeight.Medium,
                                                modifier = Modifier
                                                    .clip(RoundedCornerShape(999.dp))
                                                    .background(sc.highlight.copy(alpha = 0.10f))
                                                    .clickable(onClick = onLoadMore)
                                                    .padding(horizontal = 24.dp, vertical = 9.dp),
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
    }
}

@Composable
private fun CommentSectionTitle(text: String) {
    val sc = SaltTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(
            modifier = Modifier
                .width(3.dp)
                .height(12.dp)
                .clip(RoundedCornerShape(2.dp))
                .background(sc.highlight),
        )
        Spacer(Modifier.width(6.dp))
        Text(
            text = text,
            color = Color.White.copy(alpha = 0.62f),
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
        )
    }
}

@Composable
private fun CommentRow(comment: CommentItem) {
    Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
        CloudyCover(
            url = comment.avatar,
            modifier = Modifier.size(36.dp),
            cornerRadius = 18,
        )
        Spacer(Modifier.width(10.dp))
        Column(modifier = Modifier.weight(1f)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = comment.nickname.ifBlank { "匿名用户" },
                    color = Color.White.copy(alpha = 0.86f),
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (comment.ipLocation.isNotBlank()) {
                    Text(
                        text = comment.ipLocation,
                        color = Color.White.copy(alpha = 0.38f),
                        fontSize = 11.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.width(8.dp))
                }
                if (comment.likedCount > 0) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Icon(
                            imageVector = if (comment.liked) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                            contentDescription = null,
                            tint = if (comment.liked) Color(0xFFFF6B81) else Color.White.copy(alpha = 0.46f),
                            modifier = Modifier.size(12.dp),
                        )
                        Spacer(Modifier.width(3.dp))
                        Text(
                            text = comment.likedCount.toString(),
                            color = if (comment.liked) Color(0xFFFF6B81) else Color.White.copy(alpha = 0.46f),
                            fontSize = 11.sp,
                            maxLines = 1,
                        )
                    }
                }
            }
            if (comment.replyTo.isNotBlank() || comment.replyContent.isNotBlank()) {
                Spacer(Modifier.height(3.dp))
                Text(
                    text = if (comment.replyTo.isNotBlank()) {
                        "回复 @${comment.replyTo}：${comment.replyContent}"
                    } else {
                        comment.replyContent
                    },
                    color = Color.White.copy(alpha = 0.56f),
                    fontSize = 12.sp,
                    lineHeight = 17.sp,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.height(4.dp))
            Text(
                text = comment.content,
                color = Color.White.copy(alpha = 0.92f),
                fontSize = 14.sp,
                lineHeight = 20.sp,
            )
            if (comment.timeMs > 0) {
                Spacer(Modifier.height(4.dp))
                Text(
                    text = formatCommentTime(comment.timeMs),
                    color = Color.White.copy(alpha = 0.42f),
                    fontSize = 11.sp,
                )
            }
        }
    }
}

private fun formatCommentTime(timeMs: Long): String =
    SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.getDefault()).format(Date(timeMs))
