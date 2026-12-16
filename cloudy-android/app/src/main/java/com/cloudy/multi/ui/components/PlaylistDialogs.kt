package com.cloudy.multi.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import com.cloudy.multi.data.ResolvedPlaylistImport
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.theme.CloudyTheme
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.launch

@Composable
fun PlaylistNameInputDialog(
    title: String,
    initialValue: String = "",
    confirmLabel: String = "确定",
    onDismiss: () -> Unit,
    onConfirm: (String) -> Unit,
) {
    val sc = SaltTheme.colors
    var name by remember(initialValue) { mutableStateOf(initialValue) }

    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 420.dp),
            shape = RoundedCornerShape(20.dp),
            color = sc.subBackground,
            border = BorderStroke(0.5.dp, sc.stroke),
        ) {
            Column(
                modifier = Modifier.padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(
                    text = title,
                    color = sc.text,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    placeholder = { Text("输入歌单名称") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                ) {
                    TextButton(onClick = onDismiss) { Text("取消") }
                    Spacer(Modifier.width(8.dp))
                    TextButton(
                        enabled = name.trim().isNotEmpty(),
                        onClick = { onConfirm(name.trim()) },
                    ) { Text(confirmLabel) }
                }
            }
        }
    }
}

@Composable
fun PlaylistLinkImportDialog(
    currentLocalPlaylistId: Long?,
    onDismiss: () -> Unit,
    onResolveLink: suspend (String) -> ResolvedPlaylistImport,
    onConfirmImport: (targetPlaylistId: Long?, newPlaylistName: String, coverUrl: String, tracks: List<Track>) -> Unit,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    val scope = rememberCoroutineScope()

    var rawUrl by remember { mutableStateOf("") }
    var resolving by remember { mutableStateOf(false) }
    var errorMsg by remember { mutableStateOf<String?>(null) }
    var resolved by remember { mutableStateOf<ResolvedPlaylistImport?>(null) }
    val selected = remember { mutableStateMapOf<Int, Boolean>() }
    var filterText by remember { mutableStateOf("") }
    var createNew by remember(currentLocalPlaylistId) { mutableStateOf(currentLocalPlaylistId == null) }
    var newName by remember { mutableStateOf("") }

    fun resolveNow() {
        if (rawUrl.isBlank() || resolving) return
        resolving = true
        errorMsg = null
        resolved = null
        selected.clear()
        filterText = ""
        scope.launch {
            runCatching { onResolveLink(rawUrl.trim()) }
                .onSuccess { res ->
                    resolved = res
                    newName = res.name
                    res.tracks.indices.forEach { idx -> selected[idx] = true }
                    resolving = false
                }
                .onFailure { err ->
                    errorMsg = err.message ?: "识别歌单失败"
                    resolving = false
                }
        }
    }

    val selectedTracks = resolved?.tracks.orEmpty().filterIndexed { index, _ -> selected[index] == true }

    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 560.dp),
            shape = RoundedCornerShape(22.dp),
            color = sc.subBackground,
            border = BorderStroke(0.5.dp, sc.stroke),
        ) {
            Column(
                modifier = Modifier.padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = "从链接导入歌单",
                            color = sc.text,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = "支持网易云音乐 / QQ 音乐歌单链接或分享文案",
                            color = sc.subText,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, contentDescription = "关闭", tint = sc.subText)
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    OutlinedTextField(
                        value = rawUrl,
                        onValueChange = { rawUrl = it },
                        placeholder = { Text("粘贴网易云或 QQ 歌单链接…") },
                        singleLine = true,
                        modifier = Modifier.weight(1f),
                    )
                    com.moriafly.salt.ui.Button(
                        onClick = ::resolveNow,
                        text = if (resolving) "识别中" else "识别",
                    )
                }

                if (resolving) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = sc.highlight)
                        Spacer(Modifier.width(8.dp))
                        Text("正在解析歌单与曲目列表…", color = sc.subText, style = MaterialTheme.typography.bodySmall)
                    }
                }

                if (!errorMsg.isNullOrBlank()) {
                    Text(
                        text = errorMsg.orEmpty(),
                        color = colors.coral,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }

                resolved?.let { res ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = "${res.sourceLabel} · ${res.name}（${selectedTracks.size}/${res.tracks.size} 首）",
                            color = sc.text,
                            style = MaterialTheme.typography.bodySmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        TextButton(onClick = { res.tracks.indices.forEach { selected[it] = true } }) {
                            Text("全选")
                        }
                        TextButton(onClick = { selected.clear() }) {
                            Text("全不选")
                        }
                    }

                    OutlinedTextField(
                        value = filterText,
                        onValueChange = { filterText = it },
                        placeholder = { Text("按歌名 / 歌手筛选微调…") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )

                    val query = filterText.trim().lowercase()
                    val filteredPairs = remember(res.tracks, query) {
                        res.tracks.mapIndexedNotNull { index, track ->
                            if (query.isEmpty() ||
                                track.name.lowercase().contains(query) ||
                                track.artists.lowercase().contains(query) ||
                                track.album.lowercase().contains(query)
                            ) {
                                index to track
                            } else {
                                null
                            }
                        }
                    }

                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(230.dp),
                        shape = RoundedCornerShape(14.dp),
                        color = sc.background,
                        border = BorderStroke(0.5.dp, sc.stroke),
                    ) {
                        if (filteredPairs.isEmpty()) {
                            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                                Text("没有匹配的歌曲", color = sc.subText, style = MaterialTheme.typography.bodySmall)
                            }
                        } else {
                            LazyColumn(
                                modifier = Modifier.fillMaxSize().padding(4.dp),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                itemsIndexed(filteredPairs, key = { _, pair -> pair.first }) { _, (origIndex, track) ->
                                    val checked = selected[origIndex] == true
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(10.dp))
                                            .clickable { selected[origIndex] = !checked }
                                            .padding(horizontal = 6.dp, vertical = 4.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Checkbox(
                                            checked = checked,
                                            onCheckedChange = { selected[origIndex] = it },
                                            colors = CheckboxDefaults.colors(checkedColor = sc.highlight),
                                        )
                                        CloudyCover(url = track.picUrl, modifier = Modifier.size(34.dp), cornerRadius = 6)
                                        Spacer(Modifier.width(8.dp))
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(
                                                text = track.name,
                                                color = sc.text,
                                                style = MaterialTheme.typography.bodyMedium,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            Text(
                                                text = buildString {
                                                    append(track.artists.ifBlank { "未知歌手" })
                                                    if (track.album.isNotBlank()) append(" · ").append(track.album)
                                                },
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
                    }

                    if (currentLocalPlaylistId != null) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            FilterChip(
                                selected = !createNew,
                                onClick = { createNew = false },
                                label = { Text("导入到当前歌单") },
                            )
                            FilterChip(
                                selected = createNew,
                                onClick = { createNew = true },
                                label = { Text("新建聚合歌单导入") },
                            )
                        }
                    }

                    if (createNew) {
                        OutlinedTextField(
                            value = newName,
                            onValueChange = { newName = it },
                            placeholder = { Text("新聚合歌单名称") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                HorizontalDivider(color = sc.stroke)

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End,
                ) {
                    TextButton(onClick = onDismiss) { Text("取消") }
                    Spacer(Modifier.width(8.dp))
                    TextButton(
                        enabled = resolved != null && selectedTracks.isNotEmpty() && !resolving,
                        onClick = {
                            val res = resolved ?: return@TextButton
                            onConfirmImport(
                                if (createNew) null else currentLocalPlaylistId,
                                newName.ifBlank { res.name },
                                res.coverUrl,
                                selectedTracks,
                            )
                        },
                    ) {
                        Text(if (selectedTracks.isNotEmpty()) "确认导入 (${selectedTracks.size})" else "确认导入")
                    }
                }
            }
        }
    }
}
