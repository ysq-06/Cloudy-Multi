package com.cloudy.multi.ui.screens

import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Album
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.FileDownload
import androidx.compose.material.icons.rounded.FileUpload
import androidx.compose.material.icons.rounded.ImportExport
import androidx.compose.material.icons.rounded.Link
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil.compose.AsyncImage
import coil.request.ImageRequest
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.ResolvedPlaylistImport
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.components.CloudyCover
import com.cloudy.multi.ui.components.PlaylistLinkImportDialog
import com.cloudy.multi.ui.components.PlaylistNameInputDialog
import com.cloudy.multi.ui.components.normalizedCoverUrl
import com.cloudy.multi.ui.theme.CloudyTheme
import kotlinx.coroutines.launch

@Composable
fun LibraryScreen(
    state: AppUiState,
    onOpenPlaylist: (Long) -> Unit,
    onOpenAuth: () -> Unit,
    onOpenNeteaseLogin: () -> Unit,
    onOpenQQLogin: () -> Unit,
    modifier: Modifier = Modifier,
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
    onRefreshNeteasePlaylists: () -> Unit = {},
) {
    val colors = CloudyTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()

    var showCreateLocalDialog by rememberSaveable { mutableStateOf(false) }
    var showCreateQQDialog by rememberSaveable { mutableStateOf(false) }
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

    BoxWithConstraints(modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        val wide = maxWidth >= 720.dp
        val gutter = if (wide) 28.dp else 16.dp
        val width = (minOf(maxWidth, 1160.dp) - gutter * 2).coerceAtLeast(0.dp)
        val labelWidth = width / LocalDensity.current.fontScale
        val local = state.localPlaylists
        val netease = state.authStatus.neteaseSignedIn
        val qq = state.authStatus.qqSignedIn

        LazyVerticalGrid(
            columns = GridCells.Adaptive(minSize = if (width < 340.dp) 132.dp else 150.dp),
            modifier = Modifier.widthIn(max = 1160.dp).fillMaxSize(),
            contentPadding = PaddingValues(start = gutter, end = gutter, top = if (wide) 16.dp else 4.dp, bottom = 116.dp),
            horizontalArrangement = Arrangement.spacedBy(14.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item(span = { GridItemSpan(maxLineSpan) }) {
                var backupMenu by remember { mutableStateOf(false) }
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    SectionTitle(
                        "本地歌单", Modifier.weight(1f),
                        count = local.size.takeIf { it > 1 && labelWidth >= 340.dp },
                        large = wide,
                    )
                    if (labelWidth >= 440.dp) {
                        ActionText("链接导入", Icons.Rounded.Link) { showLinkImportDialog = true }
                        Spacer(Modifier.width(8.dp))
                    } else {
                        IconButton(onClick = { showLinkImportDialog = true }) {
                            Icon(Icons.Rounded.Link, "链接导入", tint = colors.textPrimary)
                        }
                    }
                    Button(
                        onClick = { showCreateLocalDialog = true },
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 8.dp),
                    ) {
                        Icon(Icons.Rounded.Add, null, Modifier.size(18.dp))
                        Spacer(Modifier.width(4.dp))
                        Text(if (labelWidth >= 440.dp) "新建歌单" else "新建")
                    }
                    Box {
                        IconButton(onClick = { backupMenu = true }) {
                            Icon(Icons.Rounded.ImportExport, "歌单导入与导出", tint = colors.textSecondary)
                        }
                        DropdownMenu(expanded = backupMenu, onDismissRequest = { backupMenu = false }) {
                            DropdownMenuItem(
                                text = { Text("导入 JSON") },
                                leadingIcon = { Icon(Icons.Rounded.FileDownload, null) },
                                onClick = {
                                    backupMenu = false
                                    importLauncher.launch(arrayOf("application/json", "text/plain", "*/*"))
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("导出 JSON") },
                                leadingIcon = { Icon(Icons.Rounded.FileUpload, null) },
                                onClick = {
                                    backupMenu = false
                                    exportLauncher.launch("cloudy-playlists.json")
                                },
                            )
                        }
                    }
                }
            }

            if (local.isEmpty()) {
                item(span = { GridItemSpan(maxLineSpan) }) {
                    Text("还没有本地歌单，可以新建或从链接导入。", color = colors.textSecondary)
                }
            } else if (local.size == 1) {
                val playlist = local.single()
                item(key = "featured-${playlist.id}", span = { GridItemSpan(maxLineSpan) }) {
                    FeaturedPlaylist(
                        playlist, width,
                        onOpen = { onOpenPlaylist(playlist.id) },
                        onRename = { renameTarget = false to playlist },
                    )
                }
            } else {
                items(local, key = { "local-${it.id}" }) { playlist ->
                    PlaylistTile(
                        playlist,
                        onOpen = { onOpenPlaylist(playlist.id) },
                        onRename = { renameTarget = false to playlist },
                        onDelete = { onDeleteLocalPlaylist(playlist.id) },
                    )
                }
            }

            item(span = { GridItemSpan(maxLineSpan) }) {
                Row(
                    Modifier.fillMaxWidth().padding(top = if (wide) 16.dp else 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SectionTitle("平台歌单", modifier = Modifier.weight(1f))
                    TextButton(onClick = onOpenAuth) {
                        Text("账号管理", color = colors.textSecondary)
                        Icon(Icons.Rounded.ChevronRight, null, Modifier.size(18.dp), tint = colors.textSecondary)
                    }
                }
            }
            if (!netease || !qq) {
                item(span = { GridItemSpan(maxLineSpan) }) {
                    @Composable
                    fun NeteaseLogin(modifier: Modifier) = LoginTile(
                        "网易云音乐", Icons.Rounded.Album, Color(0xFFE94D5D), modifier, onOpenNeteaseLogin,
                    )
                    @Composable
                    fun QQLogin(modifier: Modifier) = LoginTile(
                        "QQ 音乐", Icons.Rounded.MusicNote, Color(0xFF19B685), modifier, onOpenQQLogin,
                    )
                    if (!netease && !qq && labelWidth >= 480.dp) {
                        Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                            NeteaseLogin(Modifier.weight(1f))
                            QQLogin(Modifier.weight(1f))
                        }
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            if (!netease) NeteaseLogin(Modifier.fillMaxWidth())
                            if (!qq) QQLogin(Modifier.fillMaxWidth())
                        }
                    }
                }
            }
            if (netease) {
                item(span = { GridItemSpan(maxLineSpan) }) {
                    PlatformHeader("网易云音乐", state.neteasePlaylists.size, "刷新", Icons.Rounded.Refresh, onRefreshNeteasePlaylists)
                }
                items(state.neteasePlaylists, key = { "netease-${it.id}" }) { playlist ->
                    PlaylistTile(playlist, onOpen = { onOpenPlaylist(playlist.id) })
                }
            }
            if (qq) {
                item(span = { GridItemSpan(maxLineSpan) }) {
                    PlatformHeader("QQ 音乐", state.qqPlaylists.size, "新建 QQ 歌单", Icons.Rounded.Add) {
                        showCreateQQDialog = true
                    }
                }
                items(state.qqPlaylists, key = { "qq-${it.id}" }) { playlist ->
                    val editable = playlist.specialType != 5
                    PlaylistTile(
                        playlist,
                        onOpen = { onOpenPlaylist(playlist.id) },
                        onRename = if (editable) ({ renameTarget = true to playlist }) else null,
                        onDelete = if (editable) ({ onDeleteQQPlaylist(playlist.id) }) else null,
                    )
                }
            }
        }
    }
}

@Composable
private fun SectionTitle(text: String, modifier: Modifier = Modifier, count: Int? = null, large: Boolean = false) {
    val colors = CloudyTheme.colors
    Row(modifier, verticalAlignment = Alignment.CenterVertically) {
        Text(
            text, color = colors.textPrimary, fontWeight = FontWeight.Bold,
            style = if (large) MaterialTheme.typography.headlineMedium else MaterialTheme.typography.titleLarge,
        )
        if (count != null) {
            Text("$count", Modifier.padding(start = 8.dp), color = colors.textSecondary, style = MaterialTheme.typography.titleSmall)
        }
    }
}

@Composable
private fun ActionText(label: String, icon: ImageVector, onClick: () -> Unit) {
    TextButton(onClick = onClick) {
        Icon(icon, null, Modifier.size(18.dp))
        Spacer(Modifier.width(6.dp))
        Text(label)
    }
}

@Composable
private fun PlatformHeader(name: String, count: Int, action: String, icon: ImageVector, onClick: () -> Unit) {
    val colors = CloudyTheme.colors
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(name, color = colors.textPrimary, style = MaterialTheme.typography.titleMedium)
        Text(
            if (count == 0) "暂无歌单" else "$count 个歌单",
            Modifier.weight(1f).padding(start = 8.dp), color = colors.textSecondary, style = MaterialTheme.typography.bodySmall,
        )
        ActionText(action, icon, onClick)
    }
}

@Composable
private fun LoginTile(name: String, icon: ImageVector, tint: Color, modifier: Modifier, onLogin: () -> Unit) {
    val colors = CloudyTheme.colors
    Row(
        modifier.clip(RoundedCornerShape(18.dp)).background(colors.card).clickable(onClick = onLogin)
            .padding(horizontal = 18.dp, vertical = 20.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(44.dp).background(tint, CircleShape), contentAlignment = Alignment.Center) {
            Icon(icon, null, Modifier.size(27.dp), tint = Color.White)
        }
        Column(Modifier.weight(1f).padding(horizontal = 14.dp)) {
            Text(name, color = colors.textPrimary, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(3.dp))
            Text("登录后同步歌单", color = colors.textSecondary, style = MaterialTheme.typography.bodySmall)
        }
        Icon(Icons.Rounded.ChevronRight, null, tint = colors.textSecondary)
    }
}

@Composable
private fun FeaturedPlaylist(playlist: Playlist, width: Dp, onOpen: () -> Unit, onRename: () -> Unit) {
    val colors = CloudyTheme.colors
    val compact = width < 480.dp || width / LocalDensity.current.fontScale < 400.dp
    val inset = if (compact) 16.dp else 28.dp
    val coverSize = (width * 0.29f).coerceIn(64.dp, 184.dp)
    Box(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(if (compact) 20.dp else 26.dp))
            .background(colors.card).clickable(onClickLabel = "查看歌单", onClick = onOpen),
    ) {
        // A tiny, interpolated copy gives the sleeve its colour without a full-size blur pass.
        if (playlist.hasArtwork) {
            val context = LocalContext.current
            val tint = remember(context, playlist.coverUrl) {
                ImageRequest.Builder(context).data(normalizedCoverUrl(playlist.coverUrl))
                    .size(8, 8).crossfade(true).build()
            }
            AsyncImage(
                model = tint, contentDescription = null, contentScale = ContentScale.FillBounds,
                modifier = Modifier.matchParentSize(), alpha = if (colors.isDark) 0.46f else 0.38f,
            )
        }
        Box(
            Modifier.matchParentSize().background(
                Brush.horizontalGradient(listOf(colors.coral.copy(alpha = 0.13f), colors.card.copy(alpha = 0.78f))),
            ),
        )
        Row(
            Modifier.fillMaxWidth().padding(start = inset, top = inset, bottom = inset, end = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RecordSleeve(playlist, coverSize)
            Column(Modifier.weight(1f).padding(start = if (compact) 16.dp else 36.dp)) {
                Text(
                    playlist.name.ifBlank { "未命名歌单" }, color = colors.textPrimary, fontWeight = FontWeight.Bold,
                    style = when {
                        width < 320.dp -> MaterialTheme.typography.titleMedium
                        compact -> MaterialTheme.typography.titleLarge
                        else -> MaterialTheme.typography.headlineLarge
                    },
                    maxLines = 2, overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(6.dp))
                Text(
                    "${playlist.trackCount} 首歌曲", color = colors.textPrimary.copy(alpha = 0.86f),
                    style = if (compact) MaterialTheme.typography.bodySmall else MaterialTheme.typography.bodyLarge,
                )
                if (!compact) {
                    Spacer(Modifier.height(26.dp))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("查看歌单", color = colors.textPrimary, style = MaterialTheme.typography.labelLarge)
                        Spacer(Modifier.width(6.dp))
                        Icon(Icons.AutoMirrored.Rounded.ArrowForward, null, Modifier.size(17.dp), tint = colors.textPrimary)
                    }
                }
            }
            PlaylistMenu(onRename, null)
        }
    }
}

@Composable
private fun RecordSleeve(playlist: Playlist, size: Dp) {
    Box(Modifier.width(size * 1.34f).height(size), contentAlignment = Alignment.CenterStart) {
        Canvas(Modifier.size(size * 0.96f).align(Alignment.CenterEnd)) {
            val radius = this.size.minDimension / 2
            val black = Color(0xFF101015)
            val sheen = Color(0xFF42414B)
            drawCircle(Brush.sweepGradient(0f to black, 0.14f to sheen, 0.23f to black, 0.62f to black, 0.82f to sheen, 1f to black))
            repeat(14) { ring ->
                drawCircle(Color.White.copy(alpha = 0.08f), radius * (0.42f + ring * 0.043f), style = Stroke(0.5.dp.toPx()))
            }
            drawCircle(Color.White.copy(alpha = 0.18f), radius, style = Stroke(0.6.dp.toPx()))
        }
        LibraryCover(playlist, Modifier.size(size).shadow(10.dp, RoundedCornerShape(12.dp)), large = true)
    }
}

// The mobile core returns a sentinel URI until an aggregate playlist gets artwork.
private val Playlist.hasArtwork: Boolean
    get() = coverUrl.isNotBlank() && coverUrl != "cloudy://default-aggregated-cover"

private val sleeveColors = listOf(
    Color(0xFF4456AD), Color(0xFF25766F), Color(0xFF965074),
    Color(0xFF8057A1), Color(0xFFB25B3C), Color(0xFF346C9A), Color(0xFF7061A4),
)

@Composable
private fun LibraryCover(playlist: Playlist, modifier: Modifier, large: Boolean = false) {
    val radius = if (large) 12 else 14
    if (playlist.hasArtwork) {
        CloudyCover(playlist.coverUrl, modifier, cornerRadius = radius, imageSizePx = if (large) 600 else 400)
        return
    }

    // Give playlists without artwork a stable sleeve even if their order changes.
    val ink = sleeveColors[playlist.name.hashCode().mod(sleeveColors.size)]
    Box(
        modifier.clip(RoundedCornerShape(radius.dp))
            .background(Brush.linearGradient(listOf(lerp(ink, Color.White, 0.32f), ink, lerp(ink, Color.Black, 0.32f)))),
        contentAlignment = Alignment.Center,
    ) {
        Canvas(Modifier.matchParentSize()) {
            val origin = Offset(size.width * 0.15f, size.height * 0.98f)
            repeat(12) { index ->
                drawCircle(
                    Color.White.copy(alpha = 0.12f), size.width * (0.26f + 0.075f * index),
                    center = origin, style = Stroke(0.8.dp.toPx()),
                )
            }
        }
        Icon(Icons.Rounded.MusicNote, null, Modifier.fillMaxSize(0.36f), tint = Color.White)
    }
}

@Composable
private fun PlaylistTile(
    playlist: Playlist,
    onOpen: () -> Unit,
    onRename: (() -> Unit)? = null,
    onDelete: (() -> Unit)? = null,
) {
    val colors = CloudyTheme.colors
    Column(Modifier.clip(RoundedCornerShape(14.dp)).clickable(onClickLabel = "查看歌单", onClick = onOpen)) {
        LibraryCover(playlist, Modifier.fillMaxWidth().aspectRatio(1f))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f).padding(start = 2.dp, top = 8.dp, bottom = 6.dp)) {
                Text(
                    playlist.name.ifBlank { "未命名歌单" }, color = colors.textPrimary,
                    style = MaterialTheme.typography.titleSmall, maxLines = 2, overflow = TextOverflow.Ellipsis,
                )
                Text(
                    if (playlist.specialType == 5) "${playlist.trackCount} 首 · 我喜欢" else "${playlist.trackCount} 首",
                    color = colors.textSecondary, style = MaterialTheme.typography.bodySmall,
                )
            }
            if (onRename != null) PlaylistMenu(onRename, onDelete)
        }
    }
}

@Composable
private fun PlaylistMenu(onRename: () -> Unit, onDelete: (() -> Unit)?) {
    var expanded by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { expanded = true }) {
            Icon(Icons.Rounded.MoreHoriz, "歌单操作", tint = CloudyTheme.colors.textPrimary)
        }
        DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            DropdownMenuItem(
                text = { Text("重命名…") },
                onClick = {
                    expanded = false
                    onRename()
                },
            )
            if (onDelete != null) {
                DropdownMenuItem(
                    text = { Text("删除歌单", color = CloudyTheme.colors.danger) },
                    onClick = {
                        expanded = false
                        onDelete()
                    },
                )
            }
        }
    }
}
