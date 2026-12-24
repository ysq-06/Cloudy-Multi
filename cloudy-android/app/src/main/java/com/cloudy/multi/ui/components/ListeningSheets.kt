@file:OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
package com.cloudy.multi.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.theme.CloudyTheme

@Composable
private fun SheetRow(cover: String, name: String, sub: String, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 20.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically) {
        CloudyCover(cover, Modifier.size(46.dp), cornerRadius = 9, imageSizePx = 180)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(sub, color = CloudyTheme.colors.textSecondary, style = MaterialTheme.typography.bodyMedium,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
fun RecentTracksSheet(tracks: List<Track>, onDismiss: () -> Unit, onClear: () -> Unit, onPlay: (Int) -> Unit) {
    var confirm by remember { mutableStateOf(false) }
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = CloudyTheme.colors.card) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 20.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("最近播放", Modifier.weight(1f), style = MaterialTheme.typography.headlineSmall)
            if (tracks.isNotEmpty()) TextButton(onClick = { confirm = true }) { Text("清空") }
        }
        if (tracks.isEmpty()) Text("听过的歌曲会保存在这台设备上，最多保留 100 首。", Modifier.padding(20.dp))
        LazyColumn(Modifier.fillMaxWidth().heightIn(max = 520.dp)) {
            itemsIndexed(tracks) { index, track ->
                val platform = if (track.source == "qq") "QQ 音乐" else "网易云"
                SheetRow(track.picUrl, track.name, track.artists + " · " + platform) { onPlay(index) }
            }
        }
        Spacer(Modifier.height(20.dp))
    }
    if (confirm) AlertDialog(
        onDismissRequest = { confirm = false },
        title = { Text("清空最近播放？") },
        text = { Text("当前队列和歌单会保留。") },
        confirmButton = { TextButton(onClick = { confirm = false; onClear() }) { Text("清空") } },
        dismissButton = { TextButton(onClick = { confirm = false }) { Text("取消") } },
    )
}

@Composable
fun PlaylistPickerSheet(track: Track, lists: List<Playlist>, onDismiss: () -> Unit, onAdd: (Long) -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = CloudyTheme.colors.card) {
        Text("加入歌单", Modifier.padding(horizontal = 20.dp), style = MaterialTheme.typography.headlineSmall)
        Text(track.name, Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
            color = CloudyTheme.colors.textSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (lists.isEmpty()) Text("请先在「我的歌单」新建聚合歌单，或登录 QQ 音乐。", Modifier.padding(20.dp))
        LazyColumn(Modifier.fillMaxWidth().heightIn(max = 520.dp)) {
            itemsIndexed(lists) { _, list ->
                val platform = if (list.source == "qq") "QQ 音乐" else "本地聚合"
                SheetRow(list.coverUrl, list.name, platform + " · " + list.trackCount + " 首") { onAdd(list.id) }
            }
        }
        Spacer(Modifier.height(20.dp))
    }
}
