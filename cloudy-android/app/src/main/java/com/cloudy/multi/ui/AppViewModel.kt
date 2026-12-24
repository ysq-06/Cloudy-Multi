package com.cloudy.multi.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.cloudy.multi.data.*
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.ensureActive
import kotlinx.serialization.json.Json
import kotlinx.serialization.encodeToString
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.supervisorScope
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

sealed interface SourceListItem {
    val id: String

    data class Official(
        override val id: String,
        val name: String,
        val platform: String,
        val signedIn: Boolean,
        val enabled: Boolean,
    ) : SourceListItem

    data class LX(
        val entry: LXEntryView,
    ) : SourceListItem {
        override val id: String get() = entry.id
    }
}

data class AppUiState(
    val charts: List<Playlist> = emptyList(),
    val featured: List<Playlist> = emptyList(),
    val guestNotice: String = "",
    val homeLoading: Boolean = true,
    val homeError: String? = null,
    val searchQuery: String = "",
    val suggestions: List<String> = emptyList(),
    val searchMode: String = "all",
    val searchKind: String = "songs",
    val searchResults: List<Track> = emptyList(),
    val artistSearchResults: List<ArtistSummary> = emptyList(),
    val searchTotal: Int = 0,
    val searchMore: Boolean = false,
    val searchPages: Int = 0,
    val searchLoading: Boolean = false,
    val searchLoadingMore: Boolean = false,
    val openedArtist: ArtistDetail? = null,
    val artistLoading: Boolean = false,
    val artistTab: String = "hot",
    val artistLatestTracks: List<Track> = emptyList(),
    val artistLatestLoading: Boolean = false,
    val artistLatestMore: Boolean = false,
    val artistLatestTotal: Int = 0,
    val artistLatestPages: Int = 0,
    val localPlaylists: List<Playlist> = emptyList(),
    val qqPlaylists: List<Playlist> = emptyList(),
    val neteasePlaylists: List<Playlist> = emptyList(),
    val dailyTracks: List<Track> = emptyList(),
    val likedIds: Set<Long> = emptySet(),
    val openedPlaylist: Playlist? = null,
    val playlistLoading: Boolean = false,
    val playlistError: String? = null,
    val settings: MobileSettings = MobileSettings(),
    val lxEntries: List<LXEntryView> = emptyList(),
    val sourceOrder: List<String> = emptyList(),
    val mirrors: List<String> = emptyList(),
    val lxFilter: String = "all",
    val authStatus: AuthStatus = AuthStatus(),
    val neteaseQR: QRCreateResponse? = null,
    val neteaseQRPoll: QRPollResponse? = null,
    val commentsTrack: Track? = null,
    val commentsHot: List<CommentItem> = emptyList(),
    val comments: List<CommentItem> = emptyList(),
    val commentsTotal: Int = 0,
    val commentsMore: Boolean = false,
    val commentsNextCursor: String = "",
    val commentsLoading: Boolean = false,
    val commentsLoadingMore: Boolean = false,
    val commentsError: String? = null,
) {
    val visibleLXEntries: List<LXEntryView>
        get() {
            val positions = sourceOrder.withIndex().associate { it.value to it.index }
            return lxEntries.sortedBy { positions[it.id] ?: Int.MAX_VALUE }.filter {
                when (lxFilter) {
                    "netease", "qq" -> lxFilter in it.platforms
                    "other" -> it.platforms.none { platform -> platform == "netease" || platform == "qq" }
                    else -> true
                }
            }
        }

    val visibleSources: List<SourceListItem>
        get() {
            val positions = sourceOrder.withIndex().associate { it.value to it.index }
            val official = listOf(
                SourceListItem.Official(
                    id = "netease",
                    name = "网易云官方源",
                    platform = "netease",
                    signedIn = authStatus.neteaseSignedIn,
                    enabled = authStatus.neteaseSignedIn && settings.neteaseSourceEnabled,
                ),
                SourceListItem.Official(
                    id = "qq",
                    name = "QQ 音乐官方源",
                    platform = "qq",
                    signedIn = authStatus.qqSignedIn,
                    enabled = authStatus.qqSignedIn && settings.qqSourceEnabled,
                ),
            )
            val all = official + lxEntries.map { SourceListItem.LX(it) }
            val fallbackIndex = all.withIndex().associate { it.value.id to it.index }
            return all
                .sortedWith(compareBy({ positions[it.id] ?: Int.MAX_VALUE }, { fallbackIndex[it.id] ?: Int.MAX_VALUE }))
                .filter { item ->
                    val platforms = when (item) {
                        is SourceListItem.Official -> listOf(item.platform)
                        is SourceListItem.LX -> item.entry.platforms
                    }
                    when (lxFilter) {
                        "netease", "qq" -> lxFilter in platforms
                        "other" -> platforms.none { platform -> platform == "netease" || platform == "qq" }
                        else -> true
                    }
                }
        }
}

data class SnackbarMessage(val text: String, val isError: Boolean = false)

class AppViewModel(private val api: CoreApiClient, context: Context) : ViewModel() {
    private val mutableState = MutableStateFlow(AppUiState())
    val state = mutableState.asStateFlow()
    private val messageChannel = Channel<SnackbarMessage>(Channel.UNLIMITED)
    val messages = messageChannel.receiveAsFlow()
    private val mutationMutex = Mutex()
    private val qrMutex = Mutex()
    private var searchJob: Job? = null
    private var suggestJob: Job? = null
    private var playlistJob: Job? = null
    private var artistJob: Job? = null
    private var artistLatestJob: Job? = null
    private var commentsJob: Job? = null

    private fun action(block: suspend () -> Unit): Job = viewModelScope.launch {
        try {
            block()
        } catch (exception: CancellationException) {
            throw exception
        } catch (exception: Exception) {
            messageChannel.send(SnackbarMessage(exception.message ?: "操作失败", isError = true))
        }
    }

    private fun applyAuth(auth: AuthStatus, changed: Boolean = true) {
        if (changed) homeJob?.cancel()
        mutableState.update { current ->
            val keep = auth.neteaseSignedIn && current.authStatus.neteaseUid == auth.neteaseUid
            current.copy(authStatus = auth,
                neteaseQR = if (changed) null else current.neteaseQR,
                neteaseQRPoll = if (changed) null else current.neteaseQRPoll,
                qqPlaylists = if (auth.qqSignedIn && !changed) current.qqPlaylists else emptyList(),
                neteasePlaylists = if (keep) current.neteasePlaylists else emptyList(),
                dailyTracks = if (keep) current.dailyTracks else emptyList(),
                likedIds = if (keep) current.likedIds else emptySet())
        }
    }

    private val homeCache = context.getSharedPreferences("public_home", Context.MODE_PRIVATE)
    private var homeJob: Job? = null

    // Cache public cards only. Account lists and recommendations are never shared across logins.
    private suspend fun loadCards(key: String, fetch: suspend () -> List<Playlist>) {
        fun publish(items: List<Playlist>) {
            mutableState.update { if (key == "charts") it.copy(charts = items) else it.copy(featured = items) }
        }
        val cached = withContext(Dispatchers.IO) {
            runCatching { Json.decodeFromString<List<Playlist>>(homeCache.getString(key, null) ?: "[]") }
                .getOrDefault(emptyList())
        }
        if (cached.isNotEmpty()) publish(cached)
        try {
            val items = fetch()
            publish(items)
            val encoded = withContext(Dispatchers.Default) {
                Json.encodeToString(items.map { it.copy(tracks = emptyList()) })
            }
            homeCache.edit().putString(key, encoded).apply()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (cached.isEmpty()) mutableState.update { it.copy(homeError = e.message ?: "推荐内容加载失败") }
        }
    }

    fun loadHome(): Job {
        homeJob?.cancel()
        return viewModelScope.launch {
            mutableState.update { it.copy(homeLoading = true, homeError = null) }
            launch {
                runCatching { api.localPlaylists() }.onSuccess { result ->
                    mutableState.update { it.copy(localPlaylists = result.playlists) }
                }
            }
            launch {
                supervisorScope {
                    launch { loadCards("charts") { api.charts().playlists } }
                    launch {
                        loadCards("featured") {
                            val result = api.featured()
                            mutableState.update { it.copy(guestNotice = result.guestNotice) }
                            result.playlists
                        }
                    }
                }
                mutableState.update { it.copy(homeLoading = false) }
            }
            val auth = runCatching { api.authStatus() }.getOrElse { state.value.authStatus }
            ensureActive()
            applyAuth(auth, changed = false)
            if (auth.qqSignedIn) launch {
                runCatching { api.qqPlaylists() }.onSuccess { result ->
                    mutableState.update { it.copy(qqPlaylists = result.playlists) }
                }
            }
            if (auth.neteaseSignedIn) {
                launch { runCatching { api.neteasePlaylists() }.onSuccess { result ->
                    mutableState.update { it.copy(neteasePlaylists = result.playlists) }
                } }
                launch { runCatching { api.daily() }.onSuccess { result ->
                    mutableState.update { it.copy(dailyTracks = result.tracks) }
                } }
                launch { runCatching { api.likedStatus() }.onSuccess { result ->
                    mutableState.update { it.copy(likedIds = result.ids.toSet()) }
                } }
            }
        }.also { homeJob = it }
    }

    fun setSearchQuery(query: String) {
        searchJob?.cancel()
        suggestJob?.cancel()
        mutableState.update { it.copy(searchQuery = query, suggestions = emptyList()) }
    }

    fun search(query: String = state.value.searchQuery, limit: Int = 60, offset: Int = 0): Job {
        searchJob?.cancel()
        suggestJob?.cancel()
        val trimmed = query.trim()
        val kind = state.value.searchKind
        val mode = state.value.searchMode
        mutableState.update {
            it.copy(
                searchQuery = query,
                suggestions = emptyList(),
                searchLoading = trimmed.isNotEmpty(),
                searchLoadingMore = false,
            )
        }
        return action {
            try {
                if (trimmed.isEmpty()) {
                    mutableState.update {
                        it.copy(
                            searchResults = emptyList(),
                            artistSearchResults = emptyList(),
                            searchTotal = 0,
                            searchMore = false,
                            searchPages = 0,
                            searchLoading = false,
                        )
                    }
                } else {
                    val result = api.search(trimmed, mode, kind, limit, offset)
                    mutableState.update {
                        it.copy(
                            searchResults = if (kind == "songs") result.tracks else emptyList(),
                            artistSearchResults = if (kind == "artists") result.artists else emptyList(),
                            searchTotal = result.total,
                            searchMore = result.more,
                            searchPages = 1,
                            searchLoading = false,
                        )
                    }
                }
            } finally {
                mutableState.update { it.copy(searchLoading = false) }
            }
        }.also { searchJob = it }
    }

    fun loadMoreSearch(limit: Int = 60): Job? {
        val cur = state.value
        val trimmed = cur.searchQuery.trim()
        if (trimmed.isEmpty() || cur.searchLoading || cur.searchLoadingMore || !cur.searchMore) {
            return null
        }
        val kind = cur.searchKind
        val mode = cur.searchMode
        val offset = cur.searchPages.coerceAtLeast(1) * limit
        mutableState.update { it.copy(searchLoadingMore = true) }
        return action {
            try {
                val result = api.search(trimmed, mode, kind, limit, offset)
                mutableState.update { st ->
                    if (st.searchQuery.trim() != trimmed || st.searchKind != kind || st.searchMode != mode) {
                        return@update st.copy(searchLoadingMore = false)
                    }
                    if (kind == "artists") {
                        val existing = st.artistSearchResults.mapTo(HashSet()) { it.id }
                        val merged = st.artistSearchResults + result.artists.filter { it.id !in existing }
                        st.copy(
                            artistSearchResults = merged,
                            searchTotal = maxOf(st.searchTotal, result.total),
                            searchMore = result.more && result.artists.isNotEmpty(),
                            searchPages = st.searchPages + 1,
                            searchLoadingMore = false,
                        )
                    } else {
                        val existing = st.searchResults.mapTo(HashSet()) { it.id }
                        val merged = st.searchResults + result.tracks.filter { it.id !in existing }
                        st.copy(
                            searchResults = merged,
                            searchTotal = maxOf(st.searchTotal, result.total),
                            searchMore = result.more && result.tracks.isNotEmpty(),
                            searchPages = st.searchPages + 1,
                            searchLoadingMore = false,
                        )
                    }
                }
            } finally {
                mutableState.update { it.copy(searchLoadingMore = false) }
            }
        }.also { searchJob = it }
    }

    fun fetchSuggestions(query: String = state.value.searchQuery): Job {
        suggestJob?.cancel()
        return action {
            val queries = if (query.isBlank()) emptyList() else api.suggest(query).queries
            mutableState.update { it.copy(suggestions = queries) }
        }.also { suggestJob = it }
    }

    fun setSearchMode(mode: String) {
        require(mode in listOf("all", "netease", "qq"))
        mutableState.update { it.copy(searchMode = mode) }
        if (state.value.searchQuery.isNotBlank()) {
            search()
        }
    }

    fun setSearchKind(kind: String) {
        require(kind in listOf("songs", "artists"))
        if (state.value.searchKind == kind) return
        mutableState.update {
            it.copy(
                searchKind = kind,
                searchResults = emptyList(),
                artistSearchResults = emptyList(),
                searchTotal = 0,
                searchMore = false,
                searchPages = 0,
            )
        }
        if (state.value.searchQuery.isNotBlank()) {
            search()
        }
    }

    fun openArtist(id: Long): Job {
        artistJob?.cancel()
        artistLatestJob?.cancel()
        mutableState.update {
            it.copy(
                openedArtist = null,
                artistLoading = true,
                artistTab = "hot",
                artistLatestTracks = emptyList(),
                artistLatestLoading = false,
                artistLatestMore = false,
                artistLatestTotal = 0,
                artistLatestPages = 0,
            )
        }
        return viewModelScope.launch {
            try {
                val detail = api.artistDetail(id)
                mutableState.update { it.copy(openedArtist = detail, artistLoading = false) }
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                mutableState.update { it.copy(artistLoading = false) }
                messageChannel.send(SnackbarMessage(exception.message ?: "歌手加载失败", isError = true))
            }
        }.also { artistJob = it }
    }

    fun openArtistFromTrack(track: Track, onOpened: (Long) -> Unit) {
        val directId = track.artistList.firstOrNull { it.id != 0L }?.id
        if (directId != null) {
            openArtist(directId)
            onOpened(directId)
            return
        }
        val firstName = track.artistList.firstOrNull()?.name?.trim().orEmpty().ifBlank {
            track.artists.split(",", "、", "/").firstOrNull()?.trim().orEmpty()
        }
        if (firstName.isBlank()) {
            action { messageChannel.send(SnackbarMessage("当前曲目缺少歌手信息")) }
            return
        }
        action {
            val resolved = api.resolveArtist(firstName, preferQQ = track.source == "qq")
            if (resolved.id == 0L) {
                messageChannel.send(SnackbarMessage("未找到歌手「$firstName」的主页"))
            } else {
                openArtist(resolved.id)
                onOpened(resolved.id)
            }
        }
    }

    fun setArtistTab(tab: String) {
        require(tab in listOf("hot", "latest"))
        mutableState.update { it.copy(artistTab = tab) }
        if (tab == "latest" && state.value.artistLatestTracks.isEmpty() && !state.value.artistLatestLoading) {
            val artistId = state.value.openedArtist?.id ?: return
            loadArtistLatest(artistId, reset = true)
        }
    }

    fun loadMoreArtistLatest() {
        val cur = state.value
        val artistId = cur.openedArtist?.id ?: return
        if (cur.artistLatestLoading || !cur.artistLatestMore) return
        loadArtistLatest(artistId, reset = false)
    }

    private fun loadArtistLatest(id: Long, reset: Boolean) {
        artistLatestJob?.cancel()
        val pageSize = 50
        val offset = if (reset) 0 else state.value.artistLatestPages * pageSize
        mutableState.update { it.copy(artistLatestLoading = true) }
        artistLatestJob = viewModelScope.launch {
            try {
                val res = api.artistLatest(id, pageSize, offset)
                mutableState.update { cur ->
                    if (cur.openedArtist?.id != id) {
                        return@update cur.copy(artistLatestLoading = false)
                    }
                    val merged = if (reset) {
                        res.tracks
                    } else {
                        val existing = cur.artistLatestTracks.mapTo(HashSet()) { it.id }
                        cur.artistLatestTracks + res.tracks.filter { it.id !in existing }
                    }
                    cur.copy(
                        artistLatestTracks = merged,
                        artistLatestLoading = false,
                        artistLatestMore = res.more && res.tracks.isNotEmpty(),
                        artistLatestTotal = maxOf(cur.artistLatestTotal, res.total),
                        artistLatestPages = if (reset) 1 else cur.artistLatestPages + 1,
                    )
                }
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                mutableState.update { it.copy(artistLatestLoading = false) }
                messageChannel.send(SnackbarMessage(exception.message ?: "加载最新歌曲失败", isError = true))
            }
        }
    }

    fun openPlaylist(id: Long): Job {
        playlistJob?.cancel()
        val cur = mutableState.value
        val preview = cur.openedPlaylist?.takeIf { it.id == id }
            ?: cur.charts.firstOrNull { it.id == id }
            ?: cur.featured.firstOrNull { it.id == id }
            ?: cur.localPlaylists.firstOrNull { it.id == id }
            ?: cur.qqPlaylists.firstOrNull { it.id == id }
            ?: cur.neteasePlaylists.firstOrNull { it.id == id }
        val isNetease = id > 0 &&
            cur.localPlaylists.none { it.id == id } &&
            cur.qqPlaylists.none { it.id == id }
        mutableState.update { it.copy(openedPlaylist = preview, playlistLoading = true, playlistError = null) }
        return viewModelScope.launch {
            try {
                val playlist = if (isNetease) api.neteasePlaylist(id) else api.playlist(id)
                mutableState.update { it.copy(openedPlaylist = playlist, playlistLoading = false, playlistError = null) }
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                val message = exception.message ?: "加载歌单失败"
                mutableState.update { it.copy(playlistLoading = false, playlistError = message) }
                messageChannel.send(SnackbarMessage(message, isError = true))
            }
        }.also { playlistJob = it }
    }

    fun refreshNeteasePlaylists() = viewModelScope.launch {
        val cur = mutableState.value
        if (!cur.authStatus.neteaseSignedIn) return@launch
        try {
            val resp = api.neteasePlaylists()
            mutableState.update { it.copy(neteasePlaylists = resp.playlists) }
        } catch (exception: CancellationException) {
            throw exception
        } catch (exception: Exception) {
            messageChannel.send(SnackbarMessage(exception.message ?: "加载网易云歌单失败", isError = true))
        }
    }

    private suspend fun refreshLocalPlaylist(id: Long) {
        val local = api.localPlaylists()
        mutableState.update { it.copy(localPlaylists = local.playlists) }
        if (state.value.openedPlaylist?.id == id) {
            val detail = api.playlist(id)
            mutableState.update {
                if (it.openedPlaylist?.id == id) it.copy(openedPlaylist = detail) else it
            }
        }
    }

    private suspend fun refreshQQPlaylist(id: Long) {
        val qq = api.qqPlaylists()
        mutableState.update { it.copy(qqPlaylists = qq.playlists) }
        if (state.value.openedPlaylist?.id == id) {
            val detail = api.playlist(id)
            mutableState.update {
                if (it.openedPlaylist?.id == id) it.copy(openedPlaylist = detail) else it
            }
        }
    }

    private fun isQQPlaylistId(id: Long): Boolean = state.value.qqPlaylists.any { it.id == id }

    fun addToLocalPlaylist(id: Long, track: Track) = action {
        mutationMutex.withLock {
            if (isQQPlaylistId(id)) {
                api.addToQQPlaylist(id, track)
                refreshQQPlaylist(id)
                messageChannel.send(SnackbarMessage("已添加到 QQ 歌单"))
            } else {
                api.addToLocalPlaylist(id, track)
                refreshLocalPlaylist(id)
                messageChannel.send(SnackbarMessage("已添加到聚合歌单"))
            }
        }
    }

    fun removeFromLocalPlaylist(id: Long, trackId: Long) = action {
        mutationMutex.withLock {
            if (isQQPlaylistId(id)) {
                api.removeFromQQPlaylist(id, trackId)
                refreshQQPlaylist(id)
            } else {
                api.removeFromLocalPlaylist(id, trackId)
                refreshLocalPlaylist(id)
            }
        }
    }

    fun createLocalPlaylist(name: String) = action {
        val trimmed = name.trim()
        require(trimmed.isNotEmpty()) { "歌单名称不能为空" }
        mutationMutex.withLock {
            val res = api.createLocalPlaylist(trimmed)
            mutableState.update { it.copy(localPlaylists = res.playlists) }
            messageChannel.send(SnackbarMessage("已新建聚合歌单「$trimmed」"))
        }
    }

    fun renameLocalPlaylist(id: Long, name: String) = action {
        val trimmed = name.trim()
        require(trimmed.isNotEmpty()) { "歌单名称不能为空" }
        mutationMutex.withLock {
            val res = api.updateLocalPlaylist(id, name = trimmed)
            mutableState.update { cur ->
                cur.copy(
                    localPlaylists = res.playlists,
                    openedPlaylist = cur.openedPlaylist?.let { op -> if (op.id == id) op.copy(name = trimmed) else op },
                )
            }
            messageChannel.send(SnackbarMessage("已重命名为「$trimmed」"))
        }
    }

    fun setLocalPlaylistCover(id: Long, coverUrl: String) = action {
        mutationMutex.withLock {
            val res = api.updateLocalPlaylist(id, coverUrl = coverUrl)
            mutableState.update { cur ->
                cur.copy(
                    localPlaylists = res.playlists,
                    openedPlaylist = cur.openedPlaylist?.let { op -> if (op.id == id) op.copy(coverUrl = coverUrl) else op },
                )
            }
            messageChannel.send(SnackbarMessage(if (coverUrl.isBlank()) "已恢复默认封面" else "已将该歌曲封面设为歌单封面"))
        }
    }

    fun deleteLocalPlaylist(id: Long) = action {
        mutationMutex.withLock {
            val res = api.deleteLocalPlaylist(id)
            mutableState.update { cur ->
                cur.copy(
                    localPlaylists = res.playlists,
                    openedPlaylist = cur.openedPlaylist?.takeUnless { it.id == id },
                )
            }
            messageChannel.send(SnackbarMessage("已删除聚合歌单"))
        }
    }

    suspend fun resolvePlaylistLink(url: String): ResolvedPlaylistImport = api.resolvePlaylistLink(url.trim())

    fun importResolvedTracksToLocalPlaylist(
        targetPlaylistId: Long?,
        newPlaylistName: String,
        coverUrl: String,
        tracks: List<Track>,
        onImported: (Long) -> Unit = {},
    ) = action {
        require(tracks.isNotEmpty()) { "请至少勾选一首歌曲" }
        mutationMutex.withLock {
            var destId = targetPlaylistId
            if (destId == null) {
                val title = newPlaylistName.trim().ifEmpty { "导入的聚合歌单" }
                val created = api.createLocalPlaylist(title)
                destId = created.playlist?.id ?: created.playlists.lastOrNull()?.id ?: error("创建聚合歌单失败")
                if (coverUrl.isNotBlank()) {
                    api.updateLocalPlaylist(destId, coverUrl = coverUrl)
                }
            }
            val res = api.batchAddToLocalPlaylist(destId, tracks)
            val detail = api.playlist(destId)
            mutableState.update { cur ->
                cur.copy(
                    localPlaylists = res.playlists,
                    openedPlaylist = if (cur.openedPlaylist?.id == destId) detail else cur.openedPlaylist,
                )
            }
            messageChannel.send(SnackbarMessage(if (res.added == 0) "所选歌曲均已在歌单中" else "已导入 ${res.added} 首歌曲"))
            onImported(destId)
        }
    }

    fun createQQPlaylist(name: String) = action {
        val trimmed = name.trim()
        require(trimmed.isNotEmpty()) { "歌单名称不能为空" }
        mutationMutex.withLock {
            val res = api.createQQPlaylist(trimmed)
            mutableState.update { it.copy(qqPlaylists = res.playlists) }
            messageChannel.send(SnackbarMessage("已新建 QQ 歌单「$trimmed」"))
        }
    }

    fun renameQQPlaylist(id: Long, name: String) = action {
        val trimmed = name.trim()
        require(trimmed.isNotEmpty()) { "歌单名称不能为空" }
        mutationMutex.withLock {
            val res = api.renameQQPlaylist(id, trimmed)
            mutableState.update { cur ->
                cur.copy(
                    qqPlaylists = res.playlists,
                    openedPlaylist = cur.openedPlaylist?.let { op -> if (op.id == id) op.copy(name = trimmed) else op },
                )
            }
            messageChannel.send(SnackbarMessage("已重命名为「$trimmed」"))
        }
    }

    fun deleteQQPlaylist(id: Long) = action {
        mutationMutex.withLock {
            val res = api.deleteQQPlaylist(id)
            mutableState.update { cur ->
                cur.copy(
                    qqPlaylists = res.playlists,
                    openedPlaylist = cur.openedPlaylist?.takeUnless { it.id == id },
                )
            }
            messageChannel.send(SnackbarMessage("已删除 QQ 歌单"))
        }
    }

    fun toggleLike(track: Track) = action {
        if (!state.value.authStatus.neteaseSignedIn) {
            messageChannel.send(SnackbarMessage("请先登录网易云音乐", isError = true))
            return@action
        }
        if (track.source != "netease" || track.id <= 0) {
            messageChannel.send(SnackbarMessage("暂不支持对 QQ 音乐曲目执行喜欢操作", isError = true))
            return@action
        }
        val wasLiked = track.id in state.value.likedIds
        val next = !wasLiked
        mutableState.update { st ->
            st.copy(likedIds = if (next) st.likedIds + track.id else st.likedIds - track.id)
        }
        try {
            api.setLike(track.id, next)
            messageChannel.send(SnackbarMessage(if (next) "已添加到「我喜欢的音乐」" else "已取消喜欢"))
        } catch (exception: Exception) {
            mutableState.update { st ->
                st.copy(likedIds = if (wasLiked) st.likedIds + track.id else st.likedIds - track.id)
            }
            throw exception
        }
    }

    fun openComments(track: Track) {
        commentsJob?.cancel()
        mutableState.update {
            it.copy(
                commentsTrack = track,
                commentsHot = emptyList(),
                comments = emptyList(),
                commentsTotal = 0,
                commentsMore = false,
                commentsNextCursor = "",
                commentsLoading = true,
                commentsLoadingMore = false,
                commentsError = null,
            )
        }
        fetchComments(track, offset = 0, cursor = "", reset = true)
    }

    fun loadMoreComments() {
        val snapshot = state.value
        val track = snapshot.commentsTrack ?: return
        if (snapshot.commentsLoading || snapshot.commentsLoadingMore || !snapshot.commentsMore) return
        mutableState.update { it.copy(commentsLoadingMore = true) }
        fetchComments(track, offset = snapshot.comments.size, cursor = snapshot.commentsNextCursor, reset = false)
    }

    fun closeComments() {
        commentsJob?.cancel()
        mutableState.update {
            it.copy(
                commentsTrack = null,
                commentsHot = emptyList(),
                comments = emptyList(),
                commentsTotal = 0,
                commentsMore = false,
                commentsNextCursor = "",
                commentsLoading = false,
                commentsLoadingMore = false,
                commentsError = null,
            )
        }
    }

    private fun fetchComments(track: Track, offset: Int, cursor: String, reset: Boolean) {
        commentsJob = viewModelScope.launch {
            try {
                val res = api.comments(track.id, offset = offset, limit = 20, cursor = cursor)
                mutableState.update { cur ->
                    if (cur.commentsTrack?.id != track.id) {
                        return@update cur.copy(commentsLoading = false, commentsLoadingMore = false)
                    }
                    cur.copy(
                        commentsHot = if (reset) res.hot else cur.commentsHot,
                        comments = if (reset) res.comments else cur.comments + res.comments,
                        commentsTotal = res.total,
                        commentsMore = res.more,
                        commentsNextCursor = res.nextCursor,
                        commentsLoading = false,
                        commentsLoadingMore = false,
                        commentsError = null,
                    )
                }
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                mutableState.update { cur ->
                    if (cur.commentsTrack?.id != track.id) {
                        cur
                    } else {
                        cur.copy(
                            commentsLoading = false,
                            commentsLoadingMore = false,
                            commentsError = exception.message ?: "评论加载失败",
                        )
                    }
                }
            }
        }
    }

    private suspend fun refreshSettingsAndLXNow() {
        val settings = api.settings()
        val sources = api.lxSources()
        mutableState.update {
            it.copy(
                settings = settings.copy(sourceOrder = sources.sourceOrder),
                searchMode = settings.searchSource,
                lxEntries = sources.entries,
                sourceOrder = sources.sourceOrder,
                mirrors = sources.mirrors,
            )
        }
    }

    fun refreshSettingsAndLX() = action { mutationMutex.withLock { refreshSettingsAndLXNow() } }

    fun updateSettings(settings: MobileSettings) = action {
        mutationMutex.withLock {
            val saved = api.updateSettings(settings)
            mutableState.update { it.copy(settings = saved, searchMode = saved.searchSource, sourceOrder = saved.sourceOrder) }
        }
    }

    suspend fun sourceLevels(id: String) = api.sourceLevels(id)

    fun setSourceQuality(id: String, level: String) = action {
        mutationMutex.withLock {
            val current = state.value.settings
            val levels = if (level.isBlank()) current.sourceQuality - id else current.sourceQuality + (id to level)
            val saved = api.updateSettings(current.copy(sourceQuality = levels))
            mutableState.update { it.copy(settings = saved) }
        }
    }

    fun setLXFilter(filter: String) {
        require(filter in listOf("all", "netease", "qq", "other"))
        mutableState.update { it.copy(lxFilter = filter) }
    }

    fun importLXFile(name: String, content: String) = action {
        mutationMutex.withLock {
            val result = api.importLXFile(name, content)
            refreshSettingsAndLXNow()
            messageChannel.send(SnackbarMessage("已导入 ${result.imported} 个音源"))
        }
    }

    fun importLXUrl(url: String) = action {
        mutationMutex.withLock {
            val result = api.importLXUrl(url)
            refreshSettingsAndLXNow()
            messageChannel.send(SnackbarMessage("已导入 ${result.imported} 个音源"))
        }
    }

    suspend fun exportLXBundleJson(): String = try {
        api.exportLXBundleJson()
    } catch (exception: CancellationException) {
        throw exception
    } catch (exception: Exception) {
        messageChannel.send(SnackbarMessage(exception.message ?: "导出失败", isError = true))
        throw exception
    }

    suspend fun exportLocalPlaylistsJson(): String = try {
        api.exportLocalPlaylistsJson()
    } catch (exception: CancellationException) {
        throw exception
    } catch (exception: Exception) {
        messageChannel.send(SnackbarMessage(exception.message ?: "导出失败", isError = true))
        throw exception
    }

    fun importLocalPlaylistsJson(content: String) = action {
        mutationMutex.withLock {
            val res = api.importLocalPlaylistsJson(content)
            mutableState.update { it.copy(localPlaylists = res.playlists) }
            loadHome()
            messageChannel.send(SnackbarMessage("已导入 ${res.importedPlaylists} 个歌单 / ${res.importedTracks} 首曲目"))
        }
    }

    fun checkAllLXHealth() = action {
        mutableState.update { s ->
            s.copy(lxEntries = s.lxEntries.map { it.copy(health = it.health.copy(checking = true)) })
        }
        try {
            val result = api.checkAllLXHealth()
            mutableState.update { it.copy(lxEntries = result.entries) }
            messageChannel.send(SnackbarMessage("音源检测完成：可用 ${result.okCount}/${result.total}"))
        } finally {
            mutableState.update { s ->
                s.copy(
                    lxEntries = s.lxEntries.map {
                        if (it.health.checking) it.copy(health = it.health.copy(checking = false)) else it
                    },
                )
            }
        }
    }

    fun checkOneLXHealth(id: String) = action {
        mutableState.update { s ->
            s.copy(
                lxEntries = s.lxEntries.map {
                    if (it.id == id) it.copy(health = it.health.copy(checking = true)) else it
                },
            )
        }
        try {
            val entry = api.checkOneLXHealth(id).entry
            mutableState.update { state -> state.copy(lxEntries = state.lxEntries.map { if (it.id == id) entry else it }) }
            val statusLabel = entry.health.label.ifBlank { if (entry.health.ok) "畅通" else "不可用" }
            messageChannel.send(SnackbarMessage("${entry.name.ifBlank { id }}：$statusLabel", isError = !entry.health.ok))
        } finally {
            mutableState.update { s ->
                s.copy(
                    lxEntries = s.lxEntries.map {
                        if (it.id == id && it.health.checking) it.copy(health = it.health.copy(checking = false)) else it
                    },
                )
            }
        }
    }

    fun moveSourceItem(visibleFrom: Int, visibleTo: Int) = action {
        mutationMutex.withLock {
            val snapshot = state.value
            val visible = snapshot.visibleSources.map { it.id }.toMutableList()
            require(visibleFrom in visible.indices && visibleTo in visible.indices) { "音源排序位置无效" }
            if (visibleFrom == visibleTo) return@withLock
            val visibleIds = visible.toSet()
            visible.add(visibleTo, visible.removeAt(visibleFrom))
            val global = (snapshot.sourceOrder + listOf("netease", "qq") + snapshot.lxEntries.map { it.id }).distinct()
            val iterator = visible.iterator()
            val order = global.map { if (it in visibleIds) iterator.next() else it }
            val saved = api.reorderLX(order).sourceOrder
            mutableState.update { it.copy(sourceOrder = saved, settings = it.settings.copy(sourceOrder = saved)) }
        }
    }

    fun moveLXItem(visibleFrom: Int, visibleTo: Int) = moveSourceItem(visibleFrom, visibleTo)

    fun toggleOfficialSource(id: String, enabled: Boolean) = action {
        val snapshot = state.value
        val signedIn = when (id) {
            "netease" -> snapshot.authStatus.neteaseSignedIn
            "qq" -> snapshot.authStatus.qqSignedIn
            else -> false
        }
        if (!signedIn) {
            val platformName = if (id == "netease") "网易云音乐" else "QQ 音乐"
            messageChannel.send(SnackbarMessage("请先登录${platformName}后可用", isError = true))
            return@action
        }
        val updated = when (id) {
            "netease" -> snapshot.settings.copy(neteaseSourceEnabled = enabled)
            "qq" -> snapshot.settings.copy(qqSourceEnabled = enabled)
            else -> snapshot.settings
        }
        mutationMutex.withLock {
            val saved = api.updateSettings(updated)
            mutableState.update { it.copy(settings = saved, searchMode = saved.searchSource, sourceOrder = saved.sourceOrder) }
        }
    }

    fun toggleLXEntry(id: String, enabled: Boolean) = action {
        mutationMutex.withLock {
            api.toggleLXEntry(id, enabled)
            refreshSettingsAndLXNow()
        }
    }

    fun deleteLXEntry(id: String) = action {
        mutationMutex.withLock {
            api.deleteLXEntry(id)
            refreshSettingsAndLXNow()
        }
    }

    fun startNeteaseQR() = action {
        qrMutex.withLock {
            mutableState.update { it.copy(neteaseQR = null, neteaseQRPoll = null) }
            val qr = api.startNeteaseQR()
            mutableState.update { it.copy(neteaseQR = qr) }
        }
    }

    fun pollNeteaseQR() = action {
        qrMutex.withLock {
            val qr = state.value.neteaseQR ?: return@withLock
            val result = api.pollNeteaseQR(qr.key)
            mutableState.update { it.copy(neteaseQRPoll = result, authStatus = result.status) }
            if (result.code == 803) messageChannel.send(SnackbarMessage("网易云登录成功"))
        }
    }

    private fun authenticate(operation: suspend () -> AuthStatus) = action {
        qrMutex.withLock {
            val auth = operation()
            applyAuth(auth)
        }
        loadHome().join()
    }

    suspend fun loginNeteasePassword(account: String, password: String): Result<Unit> {
        val acc = account.trim()
        if (acc.isEmpty()) return Result.failure(IllegalArgumentException("请输入网易云账号（手机号或邮箱）"))
        if (password.isEmpty()) return Result.failure(IllegalArgumentException("请输入密码"))
        return try {
            qrMutex.withLock {
                val auth = api.loginNeteasePassword(acc, password)
                applyAuth(auth)
            }
            messageChannel.send(SnackbarMessage("网易云音乐登录成功"))
            loadHome().join()
            Result.success(Unit)
        } catch (exception: CancellationException) {
            throw exception
        } catch (exception: Exception) {
            Result.failure(exception)
        }
    }

    suspend fun sendNeteaseCaptcha(phone: String): Result<Unit> {
        val value = phone.trim()
        if (value.isEmpty()) return Result.failure(IllegalArgumentException("请输入手机号"))
        return try {
            api.sendNeteaseCaptcha(value)
            Result.success(Unit)
        } catch (exception: CancellationException) {
            throw exception
        } catch (exception: Exception) {
            Result.failure(exception)
        }
    }

    suspend fun loginNeteaseCaptcha(phone: String, code: String): Result<Unit> {
        val value = phone.trim()
        val captcha = code.trim()
        if (value.isEmpty()) return Result.failure(IllegalArgumentException("请输入手机号"))
        if (captcha.isEmpty()) return Result.failure(IllegalArgumentException("请输入验证码"))
        return try {
            qrMutex.withLock {
                val auth = api.loginNeteaseCaptcha(value, captcha)
                applyAuth(auth)
            }
            messageChannel.send(SnackbarMessage("网易云音乐登录成功"))
            loadHome().join()
            Result.success(Unit)
        } catch (exception: CancellationException) {
            throw exception
        } catch (exception: Exception) {
            Result.failure(exception)
        }
    }

    suspend fun loginNeteaseCookie(cookie: String): Result<Unit> {
        val value = cookie.trim()
        if (value.isEmpty()) return Result.failure(IllegalArgumentException("请输入 MUSIC_U Cookie"))
        return try {
            qrMutex.withLock {
                val auth = api.loginNeteaseCookie(if (value.contains("=")) value else "MUSIC_U=$value")
                applyAuth(auth)
            }
            messageChannel.send(SnackbarMessage("网易云音乐登录成功"))
            loadHome().join()
            Result.success(Unit)
        } catch (exception: CancellationException) {
            throw exception
        } catch (exception: Exception) {
            Result.failure(exception)
        }
    }

    fun logoutNetease() = authenticate { api.logoutNetease() }

    fun loginQQCookie(cookie: String) = action {
        val value = cookie.trim()
        require(value.isNotEmpty()) { "QQ Cookie 为空" }
        qrMutex.withLock {
            val auth = api.loginQQCookie(value)
            applyAuth(auth)
        }
        messageChannel.send(SnackbarMessage("QQ 音乐登录成功"))
        loadHome().join()
    }

    fun logoutQQ() = authenticate { api.logoutQQ() }
}
