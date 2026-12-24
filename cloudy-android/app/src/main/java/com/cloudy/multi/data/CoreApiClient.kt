package com.cloudy.multi.data

import com.cloudy.multi.core.CoreProcessManager
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerializationException
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Response
import kotlinx.coroutines.suspendCancellableCoroutine
import okhttp3.RequestBody.Companion.toRequestBody

/** Snapshot the address and token together on every request, including after a core restart. */
class DynamicBaseUrl(private val coreProcessManager: CoreProcessManager) {
    fun current(): CoreProcessManager.Ready {
        val ready = coreProcessManager.state.value as? CoreProcessManager.Ready
            ?: throw IOException("核心服务尚未就绪")
        require(ready.port in 1..65535) { "核心服务端口无效" }
        require(ready.token.isNotBlank()) { "核心服务鉴权令牌为空" }
        return ready
    }
}

class CoreApiException(
    val statusCode: Int,
    val code: String?,
    message: String,
) : IOException(message)

class CoreApiClient(
    private val baseUrl: DynamicBaseUrl,
    private val httpClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(90, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .callTimeout(90, TimeUnit.SECONDS)
        .followRedirects(false)
        .followSslRedirects(false)
        .build(),
) {
    constructor(manager: CoreProcessManager) : this(DynamicBaseUrl(manager))

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }

    private suspend fun raw(
        method: String,
        path: List<String>,
        query: Map<String, String> = emptyMap(),
        body: String? = null,
    ): String = withContext(Dispatchers.IO) {
        val ready = baseUrl.current()
        val url: HttpUrl = "http://127.0.0.1:${ready.port}/api/".toHttpUrl().newBuilder()
            .apply {
                path.forEach { addPathSegment(it) }
                query.forEach { (key, value) -> addQueryParameter(key, value) }
            }.build()
        val requestBody = when (method) {
            "POST", "PUT" -> (body ?: "{}").toRequestBody("application/json; charset=utf-8".toMediaType())
            else -> null
        }
        val request = Request.Builder().url(url)
            .header("X-Auth-Token", ready.token)
            .method(method, requestBody).build()
        val call = httpClient.newCall(request)
        if (path.firstOrNull() == "stream") {
            // Switching tracks must cancel the core's work, including losing candidates.
            suspendCancellableCoroutine { continuation ->
                continuation.invokeOnCancellation { call.cancel() }
                call.enqueue(object : Callback {
                    override fun onFailure(call: Call, e: IOException) {
                        continuation.resumeWith(Result.failure(e))
                    }

                    override fun onResponse(call: Call, response: Response) {
                        continuation.resumeWith(runCatching { readResponse(response) })
                    }
                })
            }
        } else {
            readResponse(call.execute())
        }
    }

    private fun readResponse(result: Response): String =
        result.use { response ->
            val text = response.body?.string().orEmpty()
            if (!response.isSuccessful) {
                val error = try {
                    json.decodeFromString<ErrorResponse>(text)
                } catch (_: SerializationException) {
                    null
                }
                throw CoreApiException(
                    response.code,
                    error?.code,
                    "HTTP ${response.code} · ${error?.error?.takeIf { it.isNotBlank() } ?: response.message}",
                )
            }
            text
        }

    private suspend inline fun <reified T> request(
        method: String,
        vararg path: String,
        query: Map<String, String> = emptyMap(),
        body: String? = null,
    ): T = withContext(Dispatchers.IO) {
        try {
            json.decodeFromString<T>(raw(method, path.toList(), query, body))
        } catch (exception: SerializationException) {
            throw IOException("核心服务响应格式错误 · ${path.joinToString("/")}", exception)
        }
    }

    suspend fun playbackSession(): PlaybackSession = request("GET", "session")
    suspend fun savePlaybackSession(session: PlaybackSession): OkResponse =
        request("PUT", "session", body = json.encodeToString(session))

    suspend fun health(): HealthResponse = request("GET", "health")
    suspend fun search(
        q: String,
        mode: String = "all",
        kind: String = "songs",
        limit: Int = 60,
        offset: Int = 0,
    ): SearchResponse = request(
        "GET",
        "search",
        query = mapOf("q" to q, "mode" to mode, "kind" to kind, "limit" to "$limit", "offset" to "$offset"),
    )
    suspend fun suggest(q: String): SuggestResponse = request("GET", "suggest", query = mapOf("q" to q))
    suspend fun artistDetail(id: Long): ArtistDetail = request("GET", "artist", query = mapOf("id" to "$id"))
    suspend fun artistLatest(id: Long, limit: Int = 50, offset: Int = 0): ArtistLatestResponse =
        request("GET", "artist", "latest", query = mapOf("id" to "$id", "limit" to "$limit", "offset" to "$offset"))
    suspend fun resolveArtist(name: String, preferQQ: Boolean = true): ArtistResolveResponse =
        request("GET", "artist", "resolve", query = mapOf("name" to name, "preferQQ" to "$preferQQ"))
    suspend fun charts(): PlaylistsResponse = request("GET", "charts")
    suspend fun featured(): FeaturedResponse = request("GET", "featured")
    suspend fun playlist(id: Long): Playlist = request("GET", "playlist", query = mapOf("id" to "$id"))
    suspend fun neteasePlaylist(id: Long): Playlist =
        request("GET", "netease", "playlist", query = mapOf("id" to "$id"))
    suspend fun stream(id: Long, level: String = ""): StreamInfo {
        val q = if (level.isBlank()) mapOf("id" to "$id") else mapOf("id" to "$id", "level" to level)
        return request("GET", "stream", query = q)
    }
    suspend fun sourceLevels(id: String): SourceLevels =
        request("GET", "lx", "qualities", query = mapOf("id" to id))
    suspend fun trackQualities(id: Long, refresh: Boolean): TrackQualitiesResponse =
        request("GET", "stream", "qualities", query = mapOf("id" to "$id", "refresh" to if (refresh) "1" else "0"))
    suspend fun pinStream(id: Long, sourceId: String, level: String): StreamInfo =
        request("POST", "stream", "pin", body = json.encodeToString(PinStreamRequest(id, sourceId, level)))
    suspend fun skipStream(id: Long): StreamSkipResponse =
        request("POST", "stream", "skip", query = mapOf("id" to "$id"))
    suspend fun reportStreamStall(id: Long, sourceId: String = ""): StreamStallResponse =
        request("POST", "stream", "stall", body = json.encodeToString(StallStreamRequest(id, sourceId)))
    suspend fun lyrics(id: Long): LyricsResponse = request("GET", "lyrics", query = mapOf("id" to "$id"))
    suspend fun comments(id: Long, offset: Int = 0, limit: Int = 20, cursor: String = ""): CommentsResponse {
        val query = buildMap {
            put("id", "$id")
            put("offset", "$offset")
            put("limit", "$limit")
            if (cursor.isNotBlank()) put("cursor", cursor)
        }
        return request("GET", "comments", query = query)
    }
    suspend fun daily(): DailyResponse = request("GET", "daily")
    suspend fun likedStatus(): LikedStatusResponse = request("GET", "like", "status")
    suspend fun setLike(id: Long, like: Boolean): LikeResponse =
        request("POST", "like", body = json.encodeToString(LikeRequest(id, like)))
    suspend fun startHeartMode(seed: Track? = null): HeartModeResponse =
        request("POST", "heart-mode", "start", body = json.encodeToString(HeartModeStartRequest(seed = seed)))
    suspend fun nextHeartMode(startId: Long, lastId: Long, playlistId: Long): HeartModeNextResponse =
        request("POST", "heart-mode", "next", body = json.encodeToString(HeartModeNextRequest(startId, lastId, playlistId)))
    suspend fun neteasePlaylists(): PlaylistsResponse = request("GET", "netease", "playlists")
    suspend fun localPlaylists(): PlaylistsResponse = request("GET", "local-playlists")
    suspend fun createLocalPlaylist(name: String): LocalPlaylistMutationResponse =
        request("POST", "local-playlists", body = json.encodeToString(CreatePlaylistRequest(name)))
    suspend fun updateLocalPlaylist(id: Long, name: String? = null, coverUrl: String? = null): LocalPlaylistMutationResponse =
        request("PUT", "local-playlists", "$id", body = json.encodeToString(UpdateLocalPlaylistRequest(name, coverUrl)))
    suspend fun deleteLocalPlaylist(id: Long): LocalPlaylistMutationResponse =
        request("DELETE", "local-playlists", "$id")
    suspend fun resolvePlaylistLink(url: String): ResolvedPlaylistImport =
        request("POST", "local-playlists", "resolve-link", body = json.encodeToString(ResolvePlaylistLinkRequest(url)))
    suspend fun batchAddToLocalPlaylist(id: Long, tracks: List<Track>): BatchAddedResponse =
        request("POST", "local-playlists", "$id", "tracks", "batch", body = json.encodeToString(BatchAddTracksRequest(tracks)))
    suspend fun exportLocalPlaylistsJson(): String = raw("GET", listOf("local-playlists", "export"))
    suspend fun importLocalPlaylistsJson(content: String): LocalPlaylistImportResult =
        request("POST", "local-playlists", "import", body = json.encodeToString(LocalPlaylistImportRequest(content)))
    suspend fun addToLocalPlaylist(id: Long, track: Track): AddedResponse =
        request("POST", "local-playlists", "$id", "tracks", body = json.encodeToString(track))
    suspend fun removeFromLocalPlaylist(id: Long, trackId: Long): OkResponse =
        request("DELETE", "local-playlists", "$id", "tracks", "$trackId")
    suspend fun qqPlaylists(): PlaylistsResponse = request("GET", "qq", "playlists")
    suspend fun createQQPlaylist(name: String): LocalPlaylistMutationResponse =
        request("POST", "qq", "playlists", body = json.encodeToString(CreatePlaylistRequest(name)))
    suspend fun renameQQPlaylist(id: Long, name: String): LocalPlaylistMutationResponse =
        request("PUT", "qq", "playlists", "$id", body = json.encodeToString(CreatePlaylistRequest(name)))
    suspend fun deleteQQPlaylist(id: Long): LocalPlaylistMutationResponse =
        request("DELETE", "qq", "playlists", "$id")
    suspend fun addToQQPlaylist(id: Long, track: Track): AddedResponse =
        request("POST", "qq", "playlists", "$id", "tracks", body = json.encodeToString(track))
    suspend fun removeFromQQPlaylist(id: Long, trackId: Long): OkResponse =
        request("DELETE", "qq", "playlists", "$id", "tracks", "$trackId")
    suspend fun settings(): MobileSettings = request("GET", "settings")
    suspend fun updateSettings(settings: MobileSettings): MobileSettings =
        request("PUT", "settings", body = json.encodeToString(settings))
    suspend fun lxSources(): LXSourcesResponse = request("GET", "lx", "sources")
    suspend fun importLXFile(name: String, content: String): LXImportResponse =
        request("POST", "lx", "import-file", body = json.encodeToString(LXImportFileRequest(name, content)))
    suspend fun importLXUrl(url: String): LXImportResponse =
        request("POST", "lx", "import-url", body = json.encodeToString(LXImportUrlRequest(url)))
    // The contract leaves ExportBundle's schema unspecified. Preserve the complete JSON verbatim.
    suspend fun exportLXBundleJson(): String = raw("GET", listOf("lx", "export"))
    suspend fun reorderLX(sourceOrder: List<String>): LXReorderResponse =
        request("POST", "lx", "reorder", body = json.encodeToString(LXReorderRequest(sourceOrder)))
    suspend fun toggleLXEntry(id: String, enabled: Boolean): OkResponse =
        request("POST", "lx", "toggle", body = json.encodeToString(LXToggleRequest(id, enabled)))
    suspend fun deleteLXEntry(id: String): OkResponse = request("DELETE", "lx", "sources", id)
    suspend fun checkAllLXHealth(): LXHealthAllResponse = request("POST", "lx", "health")
    suspend fun checkOneLXHealth(id: String): LXHealthResponse = request("POST", "lx", "health", id)
    suspend fun authStatus(): AuthStatus = request("GET", "auth", "status")
    suspend fun startNeteaseQR(): QRCreateResponse = request("POST", "auth", "netease", "qr")
    suspend fun pollNeteaseQR(key: String): QRPollResponse =
        request("GET", "auth", "netease", "qr", "poll", query = mapOf("key" to key))
    suspend fun loginNeteaseCookie(cookie: String): AuthStatus =
        request("POST", "auth", "netease", "cookie", body = json.encodeToString(CookieLoginRequest(cookie)))
    suspend fun loginNeteasePassword(account: String, password: String): AuthStatus =
        request("POST", "auth", "netease", "password", body = json.encodeToString(PasswordLoginRequest(account, password)))
    suspend fun sendNeteaseCaptcha(phone: String): OkResponse =
        request("POST", "auth", "netease", "captcha", "send", body = json.encodeToString(CaptchaSendRequest(phone)))
    suspend fun loginNeteaseCaptcha(phone: String, code: String): AuthStatus =
        request("POST", "auth", "netease", "captcha", "login", body = json.encodeToString(CaptchaLoginRequest(phone, code)))
    suspend fun logoutNetease(): AuthStatus = request("POST", "auth", "netease", "logout")
    suspend fun loginQQCookie(cookie: String): AuthStatus =
        request("POST", "auth", "qq", "cookie", body = json.encodeToString(CookieLoginRequest(cookie)))
    suspend fun logoutQQ(): AuthStatus = request("POST", "auth", "qq", "logout")
}
