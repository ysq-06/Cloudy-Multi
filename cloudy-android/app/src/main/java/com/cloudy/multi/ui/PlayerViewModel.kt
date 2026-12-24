package com.cloudy.multi.ui

import android.content.ComponentName
import android.content.Context
import androidx.core.content.ContextCompat
import com.cloudy.multi.data.PlaybackSession
import com.cloudy.multi.ui.components.normalizedCoverUrl
import kotlinx.coroutines.channels.Channel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import com.cloudy.multi.core.CoreProcessManager
import com.cloudy.multi.data.CoreApiClient
import com.cloudy.multi.data.LyricLine
import com.cloudy.multi.data.SourceQualityOption
import com.cloudy.multi.data.StreamInfo
import com.cloudy.multi.data.Track
import com.cloudy.multi.player.CloudyPlaybackBridge
import com.cloudy.multi.player.CloudyPlaybackService
import com.google.common.util.concurrent.ListenableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executor
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class PlayerUiState(
    val currentTrack: Track? = null,
    val queue: List<Track> = emptyList(),
    val queueIndex: Int = -1,
    val playing: Boolean = false,
    val playRequested: Boolean = false,
    val recent: List<Track> = emptyList(),
    val coreVersion: String = "",
    val sampleRate: Int = 0,
    val channels: Int = 0,
    val bitrate: Int = 0,
    val positionMs: Long = 0,
    val durationMs: Long = 0,
    val buffering: Boolean = false,
    val currentRoute: StreamInfo? = null,
    val lyrics: List<LyricLine> = emptyList(),
    val activeLyricIndex: Int = -1,
    val repeatMode: Int = Player.REPEAT_MODE_OFF,
    val playbackSpeed: Float = 1.0f,
    val trackQualities: List<SourceQualityOption> = emptyList(),
    val qualitiesLoading: Boolean = false,
    val toastMessage: String? = null,
    val heartModeActive: Boolean = false,
)

data class QualityTierSpec(val level: String, val label: String, val shortLabel: String)

val STANDARD_QUALITY_TIERS = listOf(
    QualityTierSpec("jymaster", "超清母带", "母带"),
    QualityTierSpec("hires", "Hi-Res", "Hi-Res"),
    QualityTierSpec("lossless", "无损（FLAC）", "无损"),
    QualityTierSpec("exhigh", "极高（320k）", "极高"),
    QualityTierSpec("higher", "较高（192k）", "较高"),
    QualityTierSpec("standard", "标准（128k）", "标准"),
)

fun normalizeQualityTier(level: String): String = when (level.trim().lowercase()) {
    "master", "jymaster" -> "jymaster"
    "hires", "flac24bit" -> "hires"
    "lossless", "sq", "flac" -> "lossless"
    "high", "exhigh", "320k" -> "exhigh"
    "higher", "192k" -> "higher"
    "standard", "128k" -> "standard"
    else -> "exhigh"
}

fun groupQualityOptionsByTier(options: List<SourceQualityOption>): Map<String, List<SourceQualityOption>> =
    options.filter { it.available }.groupBy { normalizeQualityTier(it.level) }

internal fun CloudyPlaybackBridge.bindQueue(state: StateFlow<PlayerUiState>) {
    hasNext = {
        val s = state.value
        s.queue.isNotEmpty() && (s.queueIndex < s.queue.lastIndex || s.repeatMode == Player.REPEAT_MODE_ALL || s.heartModeActive)
    }
    hasPrevious = { state.value.queue.isNotEmpty() }
}

class PlayerViewModel(
    context: Context,
    private val coreProcessManager: CoreProcessManager,
    private val api: CoreApiClient,
) : ViewModel() {
    private val appContext = context.applicationContext
    private val mutableState = MutableStateFlow(PlayerUiState())
    val state = mutableState.asStateFlow()
    private val mutablePositionMs = MutableStateFlow(0L)
    val positionMs: StateFlow<Long> = mutablePositionMs.asStateFlow()
    private var controllerFuture: ListenableFuture<MediaController>? = null
    @Volatile private var controller: MediaController? = null
    private data class CachedStream(val stream: StreamInfo, val cachedAtMs: Long)

    private var positionJob: Job? = null
    private var coreStateJob: Job? = null
    private var activeRequest: Job? = null
    private var prefetchJob: Job? = null
    private var qualitiesJob: Job? = null
    private var heartModeJob: Job? = null
    private var heartPlaylistId = 0L
    private var heartStartId = 0L
    private var heartFetching = false
    private var toastClearJob: Job? = null
    private var requestSerial = 0L
    private val streamCache = ConcurrentHashMap<Long, CachedStream>()
    @Volatile private var currentServedFromCache = false
    @Volatile private var currentRetriedStaleCache = false
    @Volatile private var autoFailoverTrackId = 0L
    @Volatile private var autoFailoverCount = 0
    private var switchingRoute = false
    private var bufferingSinceMs = 0L
    private var bufferingPosMs = -1L

    private val mainExecutor: Executor = ContextCompat.getMainExecutor(appContext)
    var foreground = true
    private val prefs = appContext.getSharedPreferences("playback_checkpoint", Context.MODE_PRIVATE)
    private val snapshots = Channel<PlaybackSession>(Channel.CONFLATED)
    private var lastCheckpoint = 0L
    private var restored = false
    private var historyPending = false

    private fun saveQueue() {
        val s = state.value
        if (s.queue.isNotEmpty()) snapshots.trySend(PlaybackSession(s.queue, s.recent))
    }

    fun clearRecent() {
        mutableState.update { it.copy(recent = emptyList()) }
        saveQueue()
    }

    fun checkpoint() {
        val s = state.value
        val track = s.currentTrack ?: return
        lastCheckpoint = android.os.SystemClock.elapsedRealtime()
        prefs.edit().putLong("track", track.id).putInt("index", s.queueIndex)
            .putLong("position", mutablePositionMs.value).putInt("repeat", s.repeatMode).apply()
    }

    private suspend fun restoreQueue() {
        try {
            val session = api.playbackSession() // also restores provider IDs after a core restart
            if (restored) return
            restored = true
            if (requestSerial != 0L || session.queue.isEmpty()) return
            val id = prefs.getLong("track", 0)
            val index = restoredIndex(session.queue.map { it.id }, prefs.getInt("index", 0), id)
            val track = session.queue[index]
            val pos = restoredPosition(track.id, id, track.durationMs, prefs.getLong("position", 0))
            val mode = prefs.getInt("repeat", Player.REPEAT_MODE_OFF).coerceIn(0, 2)
            mutablePositionMs.value = pos
            mutableState.update { it.copy(queue = session.queue, recent = session.recent,
                queueIndex = index, currentTrack = track, positionMs = pos, durationMs = track.durationMs,
                repeatMode = mode) }
            syncRepeatMode()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            showToast("上次的播放队列暂时无法恢复")
        }
    }

    // Media3 holds only one item. REPEAT_ALL here would repeat that one item forever.
    private fun syncRepeatMode() {
        controller?.repeatMode = if (state.value.repeatMode == Player.REPEAT_MODE_ONE)
            Player.REPEAT_MODE_ONE else Player.REPEAT_MODE_OFF
    }
    private val playerListener = object : Player.Listener {
        override fun onIsPlayingChanged(isPlaying: Boolean) {
            mutableState.update { it.copy(playing = isPlaying) }
            if (!isPlaying) {
                val current = controller
                if (current != null && current.playbackState != Player.STATE_ENDED &&
                    current.currentMediaItem?.mediaId == state.value.currentTrack?.id?.toString()) {
                    mutablePositionMs.value = current.currentPosition.coerceAtLeast(0)
                }
                checkpoint()
            }
            if (isPlaying && historyPending && controller?.currentMediaItem?.mediaId == state.value.currentTrack?.id?.toString()) {
                historyPending = false
                val track = state.value.currentTrack ?: return
                mutableState.update { it.copy(recent = recentWith(track, it.recent)) }
                saveQueue()
            }
        }

        override fun onPlaybackStateChanged(playbackState: Int) {
            mutableState.update {
                it.copy(
                    buffering = playbackState == Player.STATE_BUFFERING,
                    durationMs = controller?.duration?.takeUnless { duration -> duration == C.TIME_UNSET } ?: it.durationMs,
                )
            }
            if (playbackState == Player.STATE_ENDED && state.value.currentRoute != null) {
                val snapshot = state.value
                if (snapshot.queueIndex < snapshot.queue.lastIndex ||
                    snapshot.repeatMode == Player.REPEAT_MODE_ALL ||
                    snapshot.heartModeActive
                ) {
                    next()
                } else {
                    controller?.pause()
                    mutablePositionMs.value = 0
                    checkpoint()
                }
            }
        }

        override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
            mutableState.update { it.copy(playRequested = playWhenReady) }
        }

        @androidx.annotation.OptIn(androidx.media3.common.util.UnstableApi::class)
        override fun onTracksChanged(tracks: androidx.media3.common.Tracks) {
            val audio = tracks.groups.firstOrNull { it.type == C.TRACK_TYPE_AUDIO && it.isSelected }
            val selected = audio?.let { group -> (0 until group.length).firstOrNull { group.isTrackSelected(it) } }
            val format = selected?.let { audio.getTrackFormat(it) }
            mutableState.update { it.copy(sampleRate = format?.sampleRate ?: 0,
                channels = format?.channelCount ?: 0, bitrate = format?.bitrate ?: 0) }
        }

        override fun onPlayerError(error: PlaybackException) {
            val current = state.value.currentTrack
            if (current != null && currentServedFromCache && !currentRetriedStaleCache) {
                currentRetriedStaleCache = true
                streamCache.remove(current.id)
                val idx = state.value.queueIndex.takeIf { it >= 0 } ?: 0
                loadTrack(current, idx, playWhenReady = controller?.playWhenReady ?: true, seekMs = mutablePositionMs.value, bypassCache = true)
                return
            }
            if (current != null && tryAutoFailover(current, "音频流解码失败，自动切换音源")) {
                return
            }
            controller?.pause()
            mutableState.update { it.copy(currentRoute = null, playing = false, buffering = false) }
            showToast(error.message ?: "播放失败")
        }
    }

    init {
        CloudyPlaybackBridge.onNext = { next() }
        CloudyPlaybackBridge.onPrevious = { previous() }
        CloudyPlaybackBridge.bindQueue(state)
        viewModelScope.launch {
            for (session in snapshots) {
                try {
                    api.savePlaybackSession(session)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    showToast("播放队列保存失败")
                }
            }
        }
        coreStateJob = viewModelScope.launch {
            coreProcessManager.state.collect { coreState ->
                if (coreState is CoreProcessManager.Failed) showToast(coreState.message)
                if (coreState is CoreProcessManager.Ready) {
                    restoreQueue()
                    val version = runCatching { api.health().version }.getOrDefault("")
                    mutableState.update { it.copy(coreVersion = version) }
                }
            }
        }
        val token = SessionToken(appContext, ComponentName(appContext, CloudyPlaybackService::class.java))
        val future = MediaController.Builder(appContext, token).buildAsync()
        controllerFuture = future
        future.addListener({
            try {
                controller = future.get().also { it.addListener(playerListener) }
                syncRepeatMode()
            } catch (exception: Exception) {
                showToast("无法连接播放器：${exception.cause?.message ?: exception.message.orEmpty()}")
            }
        }, mainExecutor)
        positionJob = viewModelScope.launch {
            while (true) {
                val player = controller
                if (player != null && state.value.currentRoute != null) {
                    val position = if (player.playbackState == Player.STATE_ENDED) 0L else player.currentPosition.coerceAtLeast(0)
                    mutablePositionMs.value = position
                    val duration = player.duration.takeUnless { it == C.TIME_UNSET }?.coerceAtLeast(0) ?: 0
                    val current = state.value
                    val activeIndex = activeLyricIndexFor(current.lyrics, position)
                    val isPlaying = player.isPlaying
                    val isBuffering = player.playbackState == Player.STATE_BUFFERING
                    if (isPlaying && android.os.SystemClock.elapsedRealtime() - lastCheckpoint >= 10_000) checkpoint()
                    if (autoSwitchEnabled && player.playWhenReady && isBuffering && current.currentTrack != null && current.currentRoute != null && !switchingRoute) {
                        val nowMs = System.currentTimeMillis()
                        if (bufferingSinceMs == 0L || kotlin.math.abs(position - bufferingPosMs) > 500L) {
                            bufferingSinceMs = nowMs
                            bufferingPosMs = position
                        } else if (nowMs - bufferingSinceMs >= STALL_BUFFER_MS) {
                            bufferingSinceMs = 0L
                            bufferingPosMs = -1L
                            tryAutoFailover(current.currentTrack, "当前源缓冲过慢，自动切换更快音源")
                        }
                    } else {
                        bufferingSinceMs = 0L
                        bufferingPosMs = -1L
                    }
                    if (current.playing != isPlaying ||
                        current.durationMs != duration ||
                        current.buffering != isBuffering ||
                        current.activeLyricIndex != activeIndex
                    ) {
                        mutableState.update {
                            it.copy(
                                playing = isPlaying,
                                durationMs = duration,
                                buffering = isBuffering,
                                activeLyricIndex = activeLyricIndexFor(it.lyrics, position),
                            )
                        }
                    }
                }
                delay(if (!foreground) 750 else if (player?.isPlaying == true) 33 else 400)
            }
        }
    }

    private fun showToast(message: String) {
        mutableState.update { it.copy(toastMessage = message) }
        toastClearJob?.cancel()
        toastClearJob = viewModelScope.launch {
            delay(3_000)
            mutableState.update { it.copy(toastMessage = null) }
        }
    }

    private fun mediaItem(track: Track, stream: StreamInfo): MediaItem = MediaItem.Builder()
        .setMediaId(track.id.toString())
        .setUri(stream.url)
        .setMediaMetadata(
            MediaMetadata.Builder()
                .setTitle(track.name)
                .setArtist(track.artists)
                .setAlbumTitle(track.album)
                .setArtworkUri(normalizedCoverUrl(track.picUrl, 384).takeIf { it.isNotBlank() }?.let(android.net.Uri::parse))
                .build(),
        ).build()

    private suspend fun awaitController(): MediaController? {
        controller?.let { return it }
        val future = controllerFuture ?: return null
        return suspendCancellableCoroutine { continuation ->
            future.addListener({
                try {
                    val connected = future.get()
                    if (controller == null) {
                        controller = connected
                        connected.addListener(playerListener)
                    }
                    if (continuation.isActive) continuation.resume(connected)
                } catch (exception: Exception) {
                    if (continuation.isActive) continuation.resumeWithException(exception)
                }
            }, mainExecutor)
        }
    }

    private fun cachedStreamFor(trackId: Long): StreamInfo? {
        val cached = streamCache[trackId] ?: return null
        if (System.currentTimeMillis() - cached.cachedAtMs > STREAM_CACHE_TTL_MS) {
            streamCache.remove(trackId)
            return null
        }
        return cached.stream
    }

    private fun cacheStream(trackId: Long, stream: StreamInfo) {
        if (stream.url.isBlank()) return
        if (streamCache.size >= STREAM_CACHE_MAX_ENTRIES) {
            streamCache.keys.firstOrNull()?.let { streamCache.remove(it) }
        }
        streamCache[trackId] = CachedStream(stream, System.currentTimeMillis())
    }

    private fun prefetchNextTrack(currentIndex: Int) {
        prefetchJob?.cancel()
        val snapshot = state.value
        val nextIndex = nextQueueIndex(currentIndex, snapshot.queue.size, snapshot.repeatMode == Player.REPEAT_MODE_ALL)
        val nextTrack = snapshot.queue.getOrNull(nextIndex) ?: return
        if (cachedStreamFor(nextTrack.id) != null) return
        prefetchJob = viewModelScope.launch {
            delay(400)
            runCatching { api.stream(nextTrack.id) }
                .onSuccess { stream -> cacheStream(nextTrack.id, stream) }
        }
    }

    private fun loadTrack(
        track: Track,
        index: Int,
        playWhenReady: Boolean = true,
        seekMs: Long = 0,
        bypassCache: Boolean = false,
    ) {
        activeRequest?.cancel()
        prefetchJob?.cancel()
        qualitiesJob?.cancel()
        val serial = ++requestSerial
        switchingRoute = false
        controller?.pause()
        controller?.clearMediaItems()
        currentServedFromCache = false
        if (!bypassCache) currentRetriedStaleCache = false
        historyPending = true
        if (autoFailoverTrackId != track.id) {
            autoFailoverTrackId = track.id
            autoFailoverCount = 0
        }
        bufferingSinceMs = 0L
        bufferingPosMs = -1L
        mutablePositionMs.value = seekMs
        mutableState.update {
            it.copy(
                currentTrack = track,
                queueIndex = index,
                positionMs = seekMs,
                durationMs = track.durationMs,
                currentRoute = null,
                sampleRate = 0,
                channels = 0,
                bitrate = 0,
                lyrics = emptyList(),
                activeLyricIndex = -1,
                trackQualities = emptyList(),
                qualitiesLoading = false,
                buffering = true,
            )
        }
        checkpoint()
        activeRequest = viewModelScope.launch {
            try {
                val cached = if (bypassCache) null else cachedStreamFor(track.id)
                currentServedFromCache = cached != null
                val stream = cached ?: api.stream(track.id).also { cacheStream(track.id, it) }
                if (serial != requestSerial) return@launch
                val player = awaitController()
                if (player == null) {
                    mutableState.update { it.copy(buffering = false) }
                    showToast("播放器尚未连接")
                    return@launch
                }
                player.setMediaItem(mediaItem(track, stream), seekMs)
                player.playWhenReady = playWhenReady
                player.prepare()
                val speed = state.value.playbackSpeed
                if (speed != 1.0f) player.setPlaybackSpeed(speed)
                mutableState.update { it.copy(currentRoute = stream, playing = playWhenReady) }
                prefetchNextTrack(index)
                launch {
                    try {
                        val lines = api.lyrics(track.id).lines.sortedBy { line -> line.timeMs }
                        if (serial == requestSerial) mutableState.update { it.copy(lyrics = lines) }
                    } catch (exception: CancellationException) {
                        throw exception
                    } catch (exception: Exception) {
                        if (serial == requestSerial) mutableState.update { it.copy(lyrics = emptyList()) }
                    }
                }
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                if (serial == requestSerial) {
                    mutableState.update { it.copy(buffering = false, playing = false) }
                    showToast(exception.message ?: "获取播放地址失败")
                }
            }
        }
    }

    fun playQueue(tracks: List<Track>, index: Int) {
        require(tracks.isNotEmpty()) { "播放列表为空" }
        require(index in tracks.indices) { "播放位置无效" }
        resetHeartMode()
        mutableState.update { it.copy(queue = tracks.toList(), heartModeActive = false) }
        saveQueue()
        loadTrack(tracks[index], index)
    }

    fun startHeartMode(seed: Track? = null) {
        heartModeJob?.cancel()
        heartModeJob = viewModelScope.launch {
            try {
                val neteaseSeed = seed?.takeIf { it.source == "netease" && it.id > 0 }
                val res = api.startHeartMode(neteaseSeed)
                val merged = buildList {
                    res.seed?.let { add(it) }
                    res.tracks.filter { it.playable }.forEach { track ->
                        if (none { it.id == track.id && it.source == track.source }) add(track)
                    }
                }
                if (merged.isEmpty()) {
                    showToast("心动模式暂时无法开启，请稍后再试")
                    return@launch
                }
                heartPlaylistId = res.playlistId
                heartStartId = res.startId
                heartFetching = false
                mutableState.update { it.copy(queue = merged, heartModeActive = true) }
                saveQueue()
                loadTrack(merged[0], 0)
                showToast("已开启心动模式")
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                showToast(exception.message ?: "心动模式暂时无法开启，请稍后再试")
            }
        }
    }

    private fun resetHeartMode() {
        heartModeJob?.cancel()
        heartFetching = false
        heartPlaylistId = 0L
        heartStartId = 0L
    }

    private fun appendHeartModeTracksAndPlay() {
        val snapshot = state.value
        val last = snapshot.queue.lastOrNull() ?: return
        val startId = heartStartId
        val playlistId = heartPlaylistId
        if (startId <= 0 || playlistId <= 0) {
            showToast("心动模式暂时无法续播")
            return
        }
        heartFetching = true
        heartModeJob = viewModelScope.launch {
            try {
                val res = api.nextHeartMode(startId, last.id, playlistId)
                val existing = state.value.queue.mapTo(HashSet()) { it.id to it.source }
                val more = res.tracks.filter { it.playable && (it.id to it.source) !in existing }
                if (more.isEmpty()) {
                    heartFetching = false
                    showToast("心动模式暂时没有更多推荐")
                    return@launch
                }
                val merged = state.value.queue + more
                mutableState.update { it.copy(queue = merged) }
                saveQueue()
                heartFetching = false
                val nextIndex = state.value.queueIndex + 1
                if (nextIndex in merged.indices) loadTrack(merged[nextIndex], nextIndex)
            } catch (exception: CancellationException) {
                heartFetching = false
                throw exception
            } catch (exception: Exception) {
                heartFetching = false
                showToast(exception.message ?: "心动模式续播失败")
            }
        }
    }

    /** Only the explicit exit action stops playback. Home and ordinary back keep it alive. */
    fun stopForExit() {
        requestSerial++
        activeRequest?.cancel()
        prefetchJob?.cancel()
        qualitiesJob?.cancel()
        resetHeartMode()
        controller?.pause()
        checkpoint()
        mutableState.update {
            it.copy(playing = false, buffering = false, playRequested = false, currentRoute = null)
        }
        controller?.stop()
        controller?.clearMediaItems()
    }

    fun togglePlayPause() {
        val player = controller ?: return showToast("播放器尚未连接")
        val s = state.value
        val track = s.currentTrack ?: return
        when {
            s.currentRoute == null && !s.buffering -> loadTrack(track, s.queueIndex, seekMs = mutablePositionMs.value)
            player.playbackState == Player.STATE_ENDED -> { player.seekTo(0); player.play() }
            player.playWhenReady -> player.pause()
            else -> player.play()
        }
    }

    fun seekTo(ms: Long) {
        val target = ms.coerceAtLeast(0)
        if (state.value.currentRoute != null) controller?.seekTo(target)
        mutablePositionMs.value = target
        checkpoint()
        mutableState.update {
            it.copy(
                positionMs = target,
                activeLyricIndex = activeLyricIndexFor(it.lyrics, target),
            )
        }
    }

    fun next() {
        val snapshot = state.value
        if (snapshot.queue.isEmpty()) return
        if (snapshot.queueIndex >= snapshot.queue.lastIndex && snapshot.heartModeActive) {
            if (!heartFetching) appendHeartModeTracksAndPlay()
            return
        }
        val nextIndex = nextQueueIndex(snapshot.queueIndex, snapshot.queue.size, snapshot.repeatMode == Player.REPEAT_MODE_ALL)
        if (nextIndex < 0) return
        loadTrack(snapshot.queue[nextIndex], nextIndex)
    }

    fun previous() {
        val snapshot = state.value
        if (snapshot.queue.isEmpty()) return
        if (mutablePositionMs.value > 3_000) {
            seekTo(0)
            return
        }
        val previousIndex = previousQueueIndex(snapshot.queueIndex, snapshot.queue.size, snapshot.repeatMode == Player.REPEAT_MODE_ALL)
        loadTrack(snapshot.queue[previousIndex], previousIndex)
    }

    fun setRepeatMode(mode: Int) {
        require(mode in listOf(Player.REPEAT_MODE_OFF, Player.REPEAT_MODE_ONE, Player.REPEAT_MODE_ALL))
        mutableState.update { it.copy(repeatMode = mode) }
        syncRepeatMode()
        checkpoint()
    }

    fun setPlaybackSpeed(speed: Float) {
        val clamped = speed.coerceIn(0.25f, 2.0f)
        controller?.setPlaybackSpeed(clamped)
        mutableState.update { it.copy(playbackSpeed = clamped) }
    }

    private var autoSwitchEnabled = true

    fun updateRouting(automatic: Boolean) {
        autoSwitchEnabled = automatic
        prefetchJob?.cancel()
        streamCache.clear()
        qualitiesJob?.cancel()
        mutableState.update { it.copy(trackQualities = emptyList(), qualitiesLoading = false) }
    }

    fun loadTrackQualities(trackId: Long? = state.value.currentTrack?.id, refresh: Boolean = false) {
        val targetId = trackId ?: return
        qualitiesJob?.cancel()
        mutableState.update { it.copy(qualitiesLoading = true) }
        qualitiesJob = viewModelScope.launch {
            try {
                val res = api.trackQualities(targetId, refresh)
                if (state.value.currentTrack?.id == targetId) {
                    mutableState.update { it.copy(trackQualities = res.options, qualitiesLoading = false) }
                }
            } catch (exception: CancellationException) {
                throw exception
            } catch (_: Exception) {
                if (state.value.currentTrack?.id == targetId) {
                    mutableState.update { it.copy(qualitiesLoading = false) }
                }
            }
        }
    }

    fun selectQualityTier(tier: String) {
        val track = state.value.currentTrack ?: return showToast("当前没有播放曲目")
        val grouped = groupQualityOptionsByTier(state.value.trackQualities)
        val best = grouped[tier]?.firstOrNull()
        if (best != null) {
            selectQualityOption(best)
            return
        }
        val label = STANDARD_QUALITY_TIERS.firstOrNull { it.level == tier }?.shortLabel ?: tier
        applyPinnedStream(track, sourceId = "", level = tier, toastText = "已切换为${label}音质")
    }

    fun selectQualityOption(option: SourceQualityOption) {
        val track = state.value.currentTrack ?: return showToast("当前没有播放曲目")
        val tierLabel = STANDARD_QUALITY_TIERS.firstOrNull { it.level == normalizeQualityTier(option.level) }?.shortLabel
            ?: option.level
        applyPinnedStream(
            track = track,
            sourceId = option.sourceId,
            level = normalizeQualityTier(option.level),
            toastText = "已切换为『${option.sourceName.ifBlank { option.sourceId }}』(${tierLabel})",
        )
    }

    private fun applyPinnedStream(track: Track, sourceId: String, level: String, toastText: String) {
        val player = controller ?: return showToast("播放器尚未连接")
        activeRequest?.cancel()
        prefetchJob?.cancel()
        streamCache.remove(track.id)
        val serial = ++requestSerial
        val wasPlaying = player.playWhenReady
        val position = mutablePositionMs.value
        mutableState.update { it.copy(buffering = true) }
        switchingRoute = true
        activeRequest = viewModelScope.launch {
            try {
                val stream = api.pinStream(track.id, sourceId, level)
                if (serial != requestSerial) return@launch
                currentServedFromCache = false
                cacheStream(track.id, stream)
                player.setMediaItem(mediaItem(track, stream), position)
                player.playWhenReady = wasPlaying
                player.prepare()
                mutableState.update {
                    it.copy(currentRoute = stream, buffering = true, trackQualities = emptyList(), qualitiesLoading = false)
                }
                val matches = (sourceId.isEmpty() || sourceId == stream.sourceId) &&
                    normalizeQualityTier(level) == normalizeQualityTier(stream.level)
                val actual = STANDARD_QUALITY_TIERS.firstOrNull { it.level == normalizeQualityTier(stream.level) }
                showToast(if (matches) toastText else "当前使用 ${stream.sourceName} · ${actual?.shortLabel ?: stream.level}")
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                if (serial == requestSerial) {
                    mutableState.update { it.copy(buffering = false) }
                    showToast(exception.message ?: "切换音质失败")
                }
            } finally {
                if (serial == requestSerial) switchingRoute = false
            }
        }
    }

    fun switchTrackSource() {
        val track = state.value.currentTrack ?: return showToast("当前没有播放曲目")
        val player = controller ?: return showToast("播放器尚未连接")
        activeRequest?.cancel()
        prefetchJob?.cancel()
        qualitiesJob?.cancel()
        streamCache.remove(track.id)
        val serial = ++requestSerial
        val wasPlaying = player.playWhenReady
        val position = mutablePositionMs.value
        mutableState.update { it.copy(buffering = true) }
        switchingRoute = true
        activeRequest = viewModelScope.launch {
            try {
                val skipped = api.skipStream(track.id)
                val stream = api.stream(track.id)
                if (serial != requestSerial) return@launch
                currentServedFromCache = false
                cacheStream(track.id, stream)
                player.setMediaItem(mediaItem(track, stream), position)
                player.playWhenReady = wasPlaying
                player.prepare()
                mutableState.update {
                    it.copy(currentRoute = stream, buffering = true, trackQualities = emptyList(), qualitiesLoading = false)
                }
                showToast("已跳过『${skipped.skippedName.ifBlank { "当前源" }}』，切换为『${stream.sourceName.ifBlank { stream.sourceId }}』")
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                if (serial == requestSerial) {
                    mutableState.update { it.copy(buffering = false) }
                    showToast(exception.message ?: "切换音源失败")
                }
            } finally {
                if (serial == requestSerial) switchingRoute = false
            }
        }
    }

    private fun tryAutoFailover(track: Track, reason: String): Boolean {
        if (!autoSwitchEnabled || state.value.currentRoute == null) return false
        if (autoFailoverTrackId != track.id) {
            autoFailoverTrackId = track.id
            autoFailoverCount = 0
        }
        if (autoFailoverCount >= MAX_AUTO_FAILOVER) {
            return false
        }
        val player = controller ?: return false
        autoFailoverCount++
        val sourceId = state.value.currentRoute?.sourceId.orEmpty()
        activeRequest?.cancel()
        prefetchJob?.cancel()
        streamCache.remove(track.id)
        val serial = ++requestSerial
        val wasPlaying = player.playWhenReady
        val position = mutablePositionMs.value
        mutableState.update { it.copy(buffering = true) }
        switchingRoute = true
        activeRequest = viewModelScope.launch {
            try {
                bufferingSinceMs = 0L
                if (sourceId.isNotBlank()) streamCache.entries.removeIf { it.value.stream.sourceId == sourceId }
                api.reportStreamStall(track.id, sourceId)
                val stream = api.stream(track.id)
                if (serial != requestSerial) return@launch
                currentServedFromCache = false
                cacheStream(track.id, stream)
                player.setMediaItem(mediaItem(track, stream), position)
                player.playWhenReady = wasPlaying
                player.prepare()
                mutableState.update {
                    it.copy(currentRoute = stream, buffering = true, trackQualities = emptyList(), qualitiesLoading = false)
                }
                showToast("$reason → ${stream.sourceName.ifBlank { stream.sourceId }}")
            } catch (exception: CancellationException) {
                throw exception
            } catch (exception: Exception) {
                if (serial == requestSerial) {
                    mutableState.update { it.copy(buffering = false) }
                    if (player.playbackState == Player.STATE_IDLE) {
                        player.pause()
                        mutableState.update { it.copy(currentRoute = null, playing = false) }
                    }
                    showToast(exception.message ?: "自动切换音源失败")
                }
            } finally {
                if (serial == requestSerial) switchingRoute = false
            }
        }
        return true
    }

    override fun onCleared() {
        CloudyPlaybackBridge.onNext = null
        CloudyPlaybackBridge.onPrevious = null
        CloudyPlaybackBridge.hasNext = { true }
        CloudyPlaybackBridge.hasPrevious = { true }
        positionJob?.cancel()
        coreStateJob?.cancel()
        activeRequest?.cancel()
        prefetchJob?.cancel()
        qualitiesJob?.cancel()
        heartModeJob?.cancel()
        controller?.removeListener(playerListener)
        controllerFuture?.let { MediaController.releaseFuture(it) }
        controller = null
        controllerFuture = null
        super.onCleared()
    }

    private companion object {
        const val STREAM_CACHE_TTL_MS = 5 * 60_000L
        const val STREAM_CACHE_MAX_ENTRIES = 50
        const val STALL_BUFFER_MS = 8_000L
        const val MAX_AUTO_FAILOVER = 3
    }
}
