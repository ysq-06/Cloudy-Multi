@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui.screens

import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.ResolvedPlaylistImport
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.components.CloudyCover
import com.cloudy.multi.ui.components.PlaylistLinkImportDialog
import com.cloudy.multi.ui.components.PlaylistNameInputDialog
import com.cloudy.multi.ui.theme.CloudyTheme
import com.moriafly.salt.ui.Item
import com.moriafly.salt.ui.ItemArrowType
import com.moriafly.salt.ui.ItemContainer
import com.moriafly.salt.ui.ItemDivider
import com.moriafly.salt.ui.ItemOuterLargeTitle
import com.moriafly.salt.ui.ItemOuterSpacer
import com.moriafly.salt.ui.ItemOuterTip
import com.moriafly.salt.ui.ItemOuterTitle
import com.moriafly.salt.ui.ItemTip
import com.moriafly.salt.ui.RoundedColumn
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.launch

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LibraryScreen(
    state: AppUiState,
    onOpenPlaylist: (Long) -> Unit,
    onOpenAuth: () -> Unit,
    onExportPlaylists: suspend () -> String = { "" },
    onImportPlaylists: (String) -> Unit = {},
    onCreateLocalPlaylist: (String) -> Unit = {},
    onRenameLocalPlaylist: (Long, String) -> Unit = { _, _ -> },
    onDeleteLocalPlaylist: (Long) -> Unit = {},
    onResolvePlaylistLink: suspend (String) -> ResolvedPlaylistImport = { ResolvedPlaylistImport() },
    onImportResolvedTracks: (Long?, String, String, List<Track>, (Long) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onCreateQQPlaylist: (String) -> Unit = {},
    onRenameQQPlaylist: (Long, String) -> Unit = { _, _ -> },
    onDeleteQQPlaylist: (Long) -> Unit = {},
    onOpenQQLogin: () -> Unit = onOpenAuth,
    onRefreshNeteasePlaylists: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    val colors = CloudyTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var showCreateLocalDialog by remember { mutableStateOf(false) }
    var showCreateQQDialog by remember { mutableStateOf(false) }
    var renameTarget by remember { mutableStateOf<Pair<Boolean, Playlist>?>(null) } // first=isQQ
    var showLinkImportDialog by remember { mutableStateOf(false) }

    val importLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching {
                val content = context.contentResolver.openInputStream(uri)
                    ?.bufferedReader()?.use { it.readText() }
                    .orEmpty()
                if (content.isBlank()) error("文件内容为空")
                onImportPlaylists(content)
            }.onFailure { err ->
                Toast.makeText(context, "导入失败：${err.message ?: "无法读取文件"}", Toast.LENGTH_SHORT).show()
            }
        }
    }

    val exportLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.CreateDocument("application/json"),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching {
                val json = onExportPlaylists()
                context.contentResolver.openOutputStream(uri)?.bufferedWriter()?.use { it.write(json) }
                    ?: error("无法写入目标文件")
            }.onSuccess {
                Toast.makeText(context, "已导出聚合歌单", Toast.LENGTH_SHORT).show()
            }.onFailure { err ->
                Toast.makeText(context, "导出失败：${err.message ?: "写入失败"}", Toast.LENGTH_SHORT).show()
            }
        }
    }

    if (showCreateLocalDialog) {
        PlaylistNameInputDialog(
            title = "新建聚合歌单",
            confirmLabel = "创建",
            onDismiss = { showCreateLocalDialog = false },
            onConfirm = { name ->
                showCreateLocalDialog = false
                onCreateLocalPlaylist(name)
            },
        )
    }

    if (showCreateQQDialog) {
        PlaylistNameInputDialog(
            title = "新建 QQ 歌单",
            confirmLabel = "创建",
            onDismiss = { showCreateQQDialog = false },
            onConfirm = { name ->
                showCreateQQDialog = false
                onCreateQQPlaylist(name)
            },
        )
    }

    renameTarget?.let { (isQQ, targetPl) ->
        PlaylistNameInputDialog(
            title = if (isQQ) "重命名 QQ 歌单" else "重命名聚合歌单",
            initialValue = targetPl.name,
            confirmLabel = "保存",
            onDismiss = { renameTarget = null },
            onConfirm = { newName ->
                renameTarget = null
                if (isQQ) onRenameQQPlaylist(targetPl.id, newName) else onRenameLocalPlaylist(targetPl.id, newName)
            },
        )
    }

    if (showLinkImportDialog) {
        PlaylistLinkImportDialog(
            currentLocalPlaylistId = state.localPlaylists.firstOrNull()?.id,
            onDismiss = { showLinkImportDialog = false },
            onResolveLink = onResolvePlaylistLink,
            onConfirmImport = { destId, newName, coverUrl, tracks ->
                showLinkImportDialog = false
                onImportResolvedTracks(destId, newName, coverUrl, tracks) { createdId ->
                    onOpenPlaylist(createdId)
                }
            },
        )
    }

    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .widthIn(max = 920.dp),
            contentPadding = PaddingValues(top = 6.dp, bottom = 120.dp),
        ) {
            item {
                ItemOuterLargeTitle(
                    text = "我的歌单",
                    sub = "本地聚合收藏与网易云 / QQ 音乐歌单管理",
                )
            }

            item {
                ItemOuterTitle(text = "聚合收藏歌单")
                RoundedColumn {
                    ItemContainer {
                        FlowRow(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 4.dp),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            com.moriafly.salt.ui.Button(
                                onClick = { showCreateLocalDialog = true },
                                text = "新建歌单",
                            )
                            com.moriafly.salt.ui.Button(
                                onClick = { showLinkImportDialog = true },
                                text = "链接导入",
                            )
                            com.moriafly.salt.ui.Button(
                                onClick = { importLauncher.launch(arrayOf("application/json", "text/plain", "*/*")) },
                                text = "导入 JSON",
                            )
                            com.moriafly.salt.ui.Button(
                                onClick = { exportLauncher.launch("cloudy-playlists.json") },
                                text = "导出 JSON",
                            )
                        }
                    }
                    ItemDivider()
                    if (state.localPlaylists.isEmpty()) {
                        ItemTip(text = "还没有聚合歌单，点击「新建歌单」或「链接导入」即可创建。")
                    } else {
                        state.localPlaylists.forEachIndexed { index, playlist ->
                            if (index > 0) ItemDivider()
                            LibraryPlaylistRow(
                                playlist = playlist,
                                subText = "${playlist.trackCount} 首 · 本地聚合",
                                canRename = true,
                                canDelete = index > 0 || state.localPlaylists.size > 1,
                                onOpen = { onOpenPlaylist(playlist.id) },
                                onRename = { renameTarget = false to playlist },
                                onDelete = { onDeleteLocalPlaylist(playlist.id) },
                            )
                        }
                    }
                }
            }

            item { ItemOuterSpacer() }

            if (state.authStatus.neteaseSignedIn) {
                item {
                    ItemOuterTitle(text = "网易云音乐歌单")
                    RoundedColumn {
                        ItemContainer {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = if (state.neteasePlaylists.isEmpty()) "暂无网易云歌单" else "共 ${state.neteasePlaylists.size} 个歌单",
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodySmall,
                                    modifier = Modifier.weight(1f),
                                )
                                com.moriafly.salt.ui.Button(
                                    onClick = onRefreshNeteasePlaylists,
                                    text = "刷新",
                                )
                            }
                        }
                        ItemDivider()
                        if (state.neteasePlaylists.isEmpty()) {
                            ItemTip(text = "暂无网易云歌单，点击「刷新」重试；仍为空请确认账号下是否有自建或收藏歌单。")
                        } else {
                            state.neteasePlaylists.forEachIndexed { index, playlist ->
                                if (index > 0) ItemDivider()
                                LibraryPlaylistRow(
                                    playlist = playlist,
                                    subText = if (playlist.specialType == 5) "${playlist.trackCount} 首 · 我喜欢的音乐" else "${playlist.trackCount} 首 · 网易云",
                                    canRename = false,
                                    canDelete = false,
                                    onOpen = { onOpenPlaylist(playlist.id) },
                                    onRename = {},
                                    onDelete = {},
                                )
                            }
                        }
                    }
                }
                item { ItemOuterSpacer() }
            }

            item {
                ItemOuterTitle(text = "QQ 音乐歌单")
                RoundedColumn {
                    if (!state.authStatus.qqSignedIn) {
                        ItemContainer {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Column(modifier = Modifier.weight(1f)) {
                                    Text("未登录 QQ 音乐", color = sc.text, style = MaterialTheme.typography.titleSmall)
                                    Text("登录后可查看并管理「我喜欢」和全部自建 QQ 歌单", color = sc.subText, style = MaterialTheme.typography.bodySmall)
                                }
                                Spacer(Modifier.width(8.dp))
                                com.moriafly.salt.ui.Button(onClick = onOpenQQLogin, text = "去登录")
                            }
                        }
                    } else {
                        ItemContainer {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                com.moriafly.salt.ui.Button(
                                    onClick = { showCreateQQDialog = true },
                                    text = "新建 QQ 歌单",
                                )
                            }
                        }
                        ItemDivider()
                        if (state.qqPlaylists.isEmpty()) {
                            ItemTip(text = "暂无 QQ 音乐歌单，可点击上方新建或等待刷新。")
                        } else {
                            state.qqPlaylists.forEachIndexed { index, playlist ->
                                if (index > 0) ItemDivider()
                                val editable = playlist.specialType != 5
                                LibraryPlaylistRow(
                                    playlist = playlist,
                                    subText = if (playlist.specialType == 5) "${playlist.trackCount} 首 · QQ 我喜欢" else "${playlist.trackCount} 首 · QQ 音乐",
                                    canRename = editable,
                                    canDelete = editable,
                                    onOpen = { onOpenPlaylist(playlist.id) },
                                    onRename = { renameTarget = true to playlist },
                                    onDelete = { onDeleteQQPlaylist(playlist.id) },
                                )
                            }
                        }
                    }
                }
            }

            item { ItemOuterSpacer() }

            item {
                ItemOuterTitle(text = "平台收藏扩展")
                RoundedColumn {
                    Item(
                        onClick = onOpenAuth,
                        text = "同步私人歌单与红心收藏",
                        sub = "登录网易云或 QQ 音乐后，可在发现页或歌单页管理个人收藏",
                        iconPainter = rememberVectorPainter(Icons.Rounded.Favorite),
                        iconColor = colors.coral,
                        arrowType = ItemArrowType.Arrow,
                    )
                }
                ItemOuterTip(text = "本地聚合收藏会自动双备份保存（aggregated-playlists.json + .bak）。")
            }
        }
    }
}

@Composable
private fun LibraryPlaylistRow(
    playlist: Playlist,
    subText: String,
    canRename: Boolean,
    canDelete: Boolean,
    onOpen: () -> Unit,
    onRename: () -> Unit,
    onDelete: () -> Unit,
) {
    val sc = SaltTheme.colors
    var menuOpen by remember { mutableStateOf(false) }

    ItemContainer {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            CloudyCover(
                url = playlist.coverUrl,
                modifier = Modifier.size(48.dp),
                cornerRadius = 10,
            )
            Spacer(Modifier.width(12.dp))
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = playlist.name.ifBlank { "未命名歌单" },
                    color = sc.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    text = subText,
                    color = sc.subText,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            com.moriafly.salt.ui.Button(
                onClick = onOpen,
                text = "打开",
            )
            if (canRename || canDelete) {
                Box {
                    IconButton(onClick = { menuOpen = true }) {
                        Icon(
                            imageVector = Icons.Rounded.MoreVert,
                            contentDescription = "歌单操作",
                            tint = sc.subText,
                        )
                    }
                    DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                        if (canRename) {
                            DropdownMenuItem(
                                text = { Text("重命名…") },
                                onClick = {
                                    menuOpen = false
                                    onRename()
                                },
                            )
                        }
                        if (canDelete) {
                            DropdownMenuItem(
                                text = { Text("删除歌单") },
                                onClick = {
                                    menuOpen = false
                                    onDelete()
                                },
                            )
                        }
                    }
                }
            }
        }
    }
}
