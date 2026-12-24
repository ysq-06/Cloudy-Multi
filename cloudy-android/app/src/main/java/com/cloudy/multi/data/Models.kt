package com.cloudy.multi.data

import kotlinx.serialization.Serializable

@Serializable
data class ArtistRef(
    val id: Long = 0,
    val name: String = "",
)

@Serializable
data class Track(
    val id: Long,
    val name: String = "",
    val artists: String = "",
    val artistList: List<ArtistRef> = emptyList(),
    val album: String = "",
    val picUrl: String = "",
    val durationMs: Long = 0,
    val source: String = "netease",
    val fee: Int = 0,
    val playable: Boolean = true,
)

@Serializable
data class PlaybackSession(val queue: List<Track>, val recent: List<Track>)

@Serializable
data class ArtistSummary(
    val id: Long,
    val name: String = "",
    val avatar: String = "",
    val musicSize: Int = 0,
    val albumSize: Int = 0,
    val source: String = "netease",
)

@Serializable
data class ArtistDetail(
    val id: Long,
    val name: String = "",
    val avatar: String = "",
    val briefDesc: String = "",
    val musicSize: Int = 0,
    val albumSize: Int = 0,
    val source: String = "netease",
    val neteaseId: Long = 0,
    val songs: List<Track> = emptyList(),
)

@Serializable
data class ArtistLatestResponse(
    val tracks: List<Track> = emptyList(),
    val more: Boolean = false,
    val total: Int = 0,
)

@Serializable
data class ArtistResolveResponse(val id: Long = 0)

@Serializable
data class Playlist(
    val id: Long,
    val name: String = "",
    val coverUrl: String = "",
    val trackCount: Int = 0,
    val playCount: Long = 0,
    val source: String = "netease",
    val specialType: Int = 0,
    val description: String = "",
    val tracks: List<Track> = emptyList(),
)

@Serializable
data class StreamInfo(
    val url: String,
    val format: String = "",
    val level: String = "",
    val sourceId: String = "",
    val sourceName: String = "",
    val alternate: Boolean = false,
)

@Serializable
data class LyricWord(
    val text: String = "",
    val startMs: Long = 0,
    val endMs: Long = 0,
)

@Serializable
data class LyricLine(
    val timeMs: Long,
    val text: String,
    val trans: String = "",
    val endMs: Long = 0,
    val roman: String = "",
    val timed: Boolean = false,
    val words: List<LyricWord> = emptyList(),
)

@Serializable
data class HealthInfo(
    val checking: Boolean = false,
    val checked: Boolean = false,
    val ok: Boolean = false,
    val label: String = "",
    val resolvedUrl: String = "",
)

@Serializable
data class LXEntryView(
    val id: String,
    val name: String = "",
    val baseUrl: String = "",
    val isJsBridge: Boolean = false,
    val enabled: Boolean = true,
    val platforms: List<String> = emptyList(),
    val health: HealthInfo = HealthInfo(),
    val cooldownSeconds: Int = 0,
)

@Serializable
data class SourceLevels(val levels: List<String> = emptyList(), val cooldownSeconds: Int = 0)

@Serializable
data class MobileSettings(
    val sourceQuality: Map<String, String> = emptyMap(),
    val quality: String = "exhigh",
    val qqQuality: String = "exhigh",
    val searchSource: String = "all",
    val crossSourceFallback: Boolean = true,
    val dimVipTracks: Boolean = true,
    val neteaseSourceEnabled: Boolean = true,
    val qqSourceEnabled: Boolean = true,
    val lxSourceEnabled: Boolean = false,
    val lxManualHealthCheck: Boolean = false,
    val lxQualityBestMatch: Boolean = false,
    val lxMirrorUrl: String = "",
    val sourceOrder: List<String> = listOf("netease", "qq"),
)

@Serializable
data class AuthStatus(
    val neteaseSignedIn: Boolean = false,
    val neteaseUid: Long = 0,
    val neteaseNickname: String = "",
    val neteaseAvatar: String = "",
    val qqSignedIn: Boolean = false,
)

@Serializable data class ErrorResponse(val error: String = "", val code: String? = null)
@Serializable data class HealthResponse(val ok: Boolean, val version: String = "")
@Serializable data class OkResponse(val ok: Boolean)
@Serializable data class AddedResponse(val added: Int)
@Serializable data class CreatePlaylistRequest(val name: String)
@Serializable data class UpdateLocalPlaylistRequest(
    val name: String? = null,
    val coverUrl: String? = null,
)
@Serializable data class LocalPlaylistMutationResponse(
    val ok: Boolean = true,
    val playlist: Playlist? = null,
    val playlists: List<Playlist> = emptyList(),
)
@Serializable data class ResolvePlaylistLinkRequest(val url: String)
@Serializable data class ResolvedPlaylistImport(
    val source: String = "",
    val sourceLabel: String = "",
    val playlistId: String = "",
    val name: String = "",
    val coverUrl: String = "",
    val tracks: List<Track> = emptyList(),
)
@Serializable data class BatchAddTracksRequest(val tracks: List<Track>)
@Serializable data class BatchAddedResponse(
    val added: Int = 0,
    val playlists: List<Playlist> = emptyList(),
)
@Serializable
data class SearchResponse(
    val tracks: List<Track> = emptyList(),
    val artists: List<ArtistSummary> = emptyList(),
    val total: Int = 0,
    val more: Boolean = false,
)
@Serializable data class SuggestResponse(val queries: List<String> = emptyList())
@Serializable data class PlaylistsResponse(val playlists: List<Playlist> = emptyList())
@Serializable data class LocalPlaylistImportRequest(val content: String)
@Serializable data class LocalPlaylistImportResult(
    val importedPlaylists: Int = 0,
    val importedTracks: Int = 0,
    val playlists: List<Playlist> = emptyList(),
)
@Serializable data class FeaturedResponse(
    val playlists: List<Playlist> = emptyList(),
    val guestNotice: String = "",
)
@Serializable data class StreamSkipResponse(val skippedName: String = "", val reset: Boolean = false)
@Serializable data class StallStreamRequest(val id: Long, val sourceId: String = "")
@Serializable data class StreamStallResponse(
    val skippedName: String = "",
    val reset: Boolean = false,
    val stalledSourceId: String = "",
)
@Serializable data class SourceQualityOption(
    val sourceId: String = "",
    val sourceName: String = "",
    val level: String = "",
    val format: String = "",
    val available: Boolean = false,
    val active: Boolean = false,
)
@Serializable data class TrackQualitiesResponse(
    val options: List<SourceQualityOption> = emptyList(),
    val sourceOrder: List<String> = emptyList(),
)
@Serializable data class PinStreamRequest(
    val id: Long,
    val sourceId: String = "",
    val level: String = "",
)
@Serializable data class LyricsResponse(val lines: List<LyricLine> = emptyList())
@Serializable data class LXSourcesResponse(
    val sourceOrder: List<String> = emptyList(),
    val entries: List<LXEntryView> = emptyList(),
    val mirrors: List<String> = emptyList(),
)
@Serializable data class LXImportFileRequest(val name: String, val content: String)
@Serializable data class LXImportUrlRequest(val url: String)
@Serializable data class LXImportResponse(
    val imported: Int = 0,
    val usedUrl: String = "",
    val entries: List<LXEntryView> = emptyList(),
)
@Serializable data class LXReorderRequest(val sourceOrder: List<String>)
@Serializable data class LXReorderResponse(val sourceOrder: List<String>)
@Serializable data class LXToggleRequest(val id: String, val enabled: Boolean)
@Serializable data class LXHealthAllResponse(
    val okCount: Int = 0,
    val total: Int = 0,
    val entries: List<LXEntryView> = emptyList(),
)
@Serializable data class LXHealthResponse(val entry: LXEntryView)
@Serializable data class CookieLoginRequest(val cookie: String)
@Serializable data class PasswordLoginRequest(val account: String, val password: String)
@Serializable data class CaptchaSendRequest(val phone: String)
@Serializable data class CaptchaLoginRequest(val phone: String, val code: String)
@Serializable data class QRCreateResponse(val key: String, val url: String)
@Serializable data class QRPollResponse(
    val code: Int,
    val message: String = "",
    val status: AuthStatus = AuthStatus(),
)

@Serializable data class DailyResponse(val tracks: List<Track> = emptyList())
@Serializable data class LikedStatusResponse(val ids: List<Long> = emptyList())
@Serializable data class LikeRequest(val id: Long, val like: Boolean)
@Serializable data class LikeResponse(val id: Long = 0, val liked: Boolean = false)

@Serializable
data class CommentItem(
    val id: Long = 0,
    val nickname: String = "",
    val avatar: String = "",
    val content: String = "",
    val timeMs: Long = 0,
    val likedCount: Int = 0,
    val liked: Boolean = false,
    val ipLocation: String = "",
    val replyTo: String = "",
    val replyContent: String = "",
)

@Serializable
data class CommentsResponse(
    val hot: List<CommentItem> = emptyList(),
    val comments: List<CommentItem> = emptyList(),
    val total: Int = 0,
    val more: Boolean = false,
    val nextCursor: String = "",
)

@Serializable data class HeartModeStartRequest(val seed: Track? = null, val playlistId: Long = 0)
@Serializable data class HeartModeNextRequest(val startId: Long, val lastId: Long, val playlistId: Long)
@Serializable
data class HeartModeResponse(
    val seed: Track? = null,
    val tracks: List<Track> = emptyList(),
    val startId: Long = 0,
    val playlistId: Long = 0,
)
@Serializable data class HeartModeNextResponse(val tracks: List<Track> = emptyList())
