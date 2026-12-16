@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    androidx.compose.foundation.layout.ExperimentalLayoutApi::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import coil.compose.AsyncImage
import coil.request.ImageRequest
import com.cloudy.multi.data.ArtistSummary
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.components.CloudyBadge
import com.cloudy.multi.ui.components.CloudySegmentedPill
import com.cloudy.multi.ui.components.CloudyTrackRow
import com.cloudy.multi.ui.components.normalizedCoverUrl
import com.moriafly.salt.ui.ItemDivider
import com.moriafly.salt.ui.RoundedColumn
import com.moriafly.salt.ui.SaltTheme

@Composable
fun SearchScreen(
    state: AppUiState,
    searchHistory: List<String> = emptyList(),
    onQueryChange: (String) -> Unit,
    onSubmitSearch: (String) -> Unit,
    onSuggestionClick: (String) -> Unit,
    onHistoryClick: (String) -> Unit = onSuggestionClick,
    onRemoveHistory: (String) -> Unit = {},
    onClearHistory: () -> Unit = {},
    onSearchModeChange: (String) -> Unit,
    onSearchKindChange: (String) -> Unit = {},
    onLoadMore: () -> Unit = {},
    onOpenArtist: (Long) -> Unit = {},
    onPlay: (Track) -> Unit,
    onAddToPlaylist: (Track, Long) -> Unit,
    onSwitchSource: (Track) -> Unit,
    modifier: Modifier = Modifier,
    currentTrack: Track? = null,
) {
    val sc = SaltTheme.colors
    val keyboard = LocalSoftwareKeyboardController.current
    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Column(modifier = Modifier.widthIn(max = 920.dp).fillMaxSize().imePadding().padding(top = 4.dp)) {
            val boxShape = SaltTheme.shapes.medium
            TextField(
                value = state.searchQuery,
                onValueChange = onQueryChange,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp)
                    .border(0.5.dp, sc.stroke, boxShape),
                placeholder = { Text("搜索歌曲、歌手、专辑") },
                singleLine = true,
                shape = boxShape,
                leadingIcon = {
                    IconButton(onClick = {
                        keyboard?.hide()
                        onSubmitSearch(state.searchQuery)
                    }) {
                        Icon(Icons.Rounded.Search, contentDescription = "搜索", tint = sc.highlight)
                    }
                },
                trailingIcon = {
                    if (state.searchQuery.isNotBlank()) {
                        IconButton(onClick = { onQueryChange("") }) {
                            Icon(
                                Icons.Rounded.Close,
                                contentDescription = "清除",
                                tint = sc.subText,
                            )
                        }
                    }
                },
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(
                    onSearch = {
                        keyboard?.hide()
                        onSubmitSearch(state.searchQuery)
                    },
                ),
                colors = TextFieldDefaults.colors(
                    focusedContainerColor = sc.subBackground,
                    unfocusedContainerColor = sc.subBackground,
                    focusedTextColor = sc.text,
                    unfocusedTextColor = sc.text,
                    focusedPlaceholderColor = sc.subText,
                    unfocusedPlaceholderColor = sc.subText,
                    focusedIndicatorColor = Color.Transparent,
                    unfocusedIndicatorColor = Color.Transparent,
                    cursorColor = sc.highlight,
                ),
            )
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 10.dp, bottom = 120.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                item {
                    CloudySegmentedPill(
                        options = listOf("all" to "聚合", "netease" to "网易云", "qq" to "QQ 音乐"),
                        selected = state.searchMode,
                        onSelect = onSearchModeChange,
                        modifier = Modifier.padding(horizontal = 4.dp),
                    )
                }
                item {
                    CloudySegmentedPill(
                        options = listOf("songs" to "单曲", "artists" to "歌手"),
                        selected = state.searchKind,
                        onSelect = onSearchKindChange,
                        modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp),
                    )
                }
                if (state.suggestions.isNotEmpty()) {
                    item {
                        RoundedColumn {
                            state.suggestions.take(6).forEachIndexed { idx, suggestion ->
                                if (idx > 0) ItemDivider()
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clickable {
                                            keyboard?.hide()
                                            onSuggestionClick(suggestion)
                                        }
                                        .padding(horizontal = 16.dp, vertical = 12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Icon(
                                        Icons.Rounded.Search,
                                        contentDescription = null,
                                        tint = sc.subText,
                                        modifier = Modifier.width(18.dp),
                                    )
                                    Spacer(Modifier.width(10.dp))
                                    Text(
                                        text = suggestion,
                                        color = sc.text,
                                        style = MaterialTheme.typography.bodyMedium,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                    }
                } else if (state.searchLoading) {
                    item {
                        Box(
                            modifier = Modifier.fillMaxWidth().padding(vertical = 56.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            CircularProgressIndicator(color = sc.highlight)
                        }
                    }
                } else if (state.searchQuery.isBlank()) {
                    if (searchHistory.isNotEmpty()) {
                        item {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 8.dp, vertical = 6.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Icon(
                                        imageVector = Icons.Rounded.History,
                                        contentDescription = null,
                                        tint = sc.subText,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Spacer(Modifier.width(6.dp))
                                    Text(
                                        text = "搜索历史",
                                        color = sc.text,
                                        style = MaterialTheme.typography.titleSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.weight(1f),
                                    )
                                    TextButton(onClick = onClearHistory) {
                                        Icon(
                                            imageVector = Icons.Rounded.DeleteOutline,
                                            contentDescription = "清空历史",
                                            tint = sc.subText,
                                            modifier = Modifier.size(16.dp),
                                        )
                                        Spacer(Modifier.width(4.dp))
                                        Text("清空", color = sc.subText, style = MaterialTheme.typography.labelMedium)
                                    }
                                }
                                Spacer(Modifier.height(6.dp))
                                FlowRow(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    searchHistory.forEach { term ->
                                        Surface(
                                            shape = RoundedCornerShape(999.dp),
                                            color = sc.subBackground,
                                            border = BorderStroke(0.5.dp, sc.stroke),
                                        ) {
                                            Row(
                                                modifier = Modifier
                                                    .clickable {
                                                        keyboard?.hide()
                                                        onHistoryClick(term)
                                                    }
                                                    .padding(start = 12.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Text(
                                                    text = term,
                                                    color = sc.text,
                                                    style = MaterialTheme.typography.bodySmall,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                                Spacer(Modifier.width(4.dp))
                                                Box(
                                                    modifier = Modifier
                                                        .clickable { onRemoveHistory(term) }
                                                        .padding(3.dp),
                                                ) {
                                                    Icon(
                                                        imageVector = Icons.Rounded.Close,
                                                        contentDescription = "删除历史",
                                                        tint = sc.subText,
                                                        modifier = Modifier.size(13.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    } else {
                        item {
                            Box(Modifier.fillMaxWidth().padding(vertical = 56.dp), contentAlignment = Alignment.Center) {
                                Text(
                                    text = "输入关键词开始搜索",
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        }
                    }
                } else if (state.searchKind == "artists") {
                    if (state.artistSearchResults.isEmpty()) {
                        item {
                            Box(Modifier.fillMaxWidth().padding(vertical = 56.dp), contentAlignment = Alignment.Center) {
                                Text(
                                    text = "暂无歌手结果",
                                    color = sc.subText,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        }
                    } else {
                        item {
                            Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text("歌手结果", color = sc.text, style = MaterialTheme.typography.titleMedium)
                                Spacer(Modifier.width(8.dp))
                                CloudyBadge("${state.searchTotal} 位")
                            }
                        }
                        itemsIndexed(state.artistSearchResults, key = { index, ar -> "$index-${ar.id}" }) { _, artist ->
                            ArtistSearchCard(
                                artist = artist,
                                onClick = { onOpenArtist(artist.id) },
                            )
                        }
                        if (state.searchMore) {
                            item {
                                SearchLoadMoreFooter(loading = state.searchLoadingMore, onLoadMore = onLoadMore)
                            }
                        }
                    }
                } else if (state.searchResults.isEmpty()) {
                    item {
                        Box(Modifier.fillMaxWidth().padding(vertical = 56.dp), contentAlignment = Alignment.Center) {
                            Text(
                                text = "暂无搜索结果",
                                color = sc.subText,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        }
                    }
                } else {
                    item {
                        Row(Modifier.padding(10.dp), verticalAlignment = Alignment.CenterVertically) {
                            Text("搜索结果", color = sc.text, style = MaterialTheme.typography.titleMedium)
                            Spacer(Modifier.width(8.dp))
                            CloudyBadge("${state.searchTotal} 首")
                        }
                    }
                    itemsIndexed(state.searchResults, key = { index, t -> "$index-${t.source}-${t.id}" }) { _, track ->
                        CloudyTrackRow(
                            track = track,
                            isPlaying = currentTrack?.let { it.id == track.id && it.source == track.source } == true,
                            dimVip = state.settings.dimVipTracks,
                            localPlaylists = state.localPlaylists + state.qqPlaylists,
                            onPlay = onPlay,
                            onAddToPlaylist = onAddToPlaylist,
                            onSwitchSource = onSwitchSource,
                        )
                    }
                    if (state.searchMore) {
                        item {
                            SearchLoadMoreFooter(loading = state.searchLoadingMore, onLoadMore = onLoadMore)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ArtistSearchCard(
    artist: ArtistSummary,
    onClick: () -> Unit,
) {
    val sc = SaltTheme.colors
    val context = LocalContext.current
    val avatarUrl = normalizedCoverUrl(artist.avatar, 300)
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = sc.subBackground,
        border = BorderStroke(0.5.dp, sc.stroke),
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 4.dp, vertical = 2.dp),
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(50.dp)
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
                        modifier = Modifier.size(24.dp),
                    )
                }
            }
            Spacer(Modifier.width(14.dp))
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = artist.name.ifBlank { "未知歌手" },
                    color = sc.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(4.dp))
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    CloudyBadge(if (artist.source == "qq") "QQ 音乐" else "网易云")
                    val counts = buildList {
                        if (artist.musicSize > 0) add("${artist.musicSize} 首歌曲")
                        if (artist.albumSize > 0) add("${artist.albumSize} 张专辑")
                    }.joinToString(" · ")
                    if (counts.isNotBlank()) {
                        Text(
                            text = counts,
                            color = sc.subText,
                            style = MaterialTheme.typography.bodySmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
            Icon(
                imageVector = Icons.AutoMirrored.Rounded.KeyboardArrowRight,
                contentDescription = "进入歌手页",
                tint = sc.subText,
            )
        }
    }
}

@Composable
private fun SearchLoadMoreFooter(
    loading: Boolean,
    onLoadMore: () -> Unit,
) {
    val sc = SaltTheme.colors
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 14.dp),
        contentAlignment = Alignment.Center,
    ) {
        if (loading) {
            CircularProgressIndicator(
                color = sc.highlight,
                modifier = Modifier.size(24.dp),
                strokeWidth = 2.dp,
            )
        } else {
            TextButton(onClick = onLoadMore) {
                Text("加载更多", color = sc.highlight, fontWeight = FontWeight.Medium)
            }
        }
    }
}
