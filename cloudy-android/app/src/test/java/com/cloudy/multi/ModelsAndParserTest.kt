package com.cloudy.multi

import com.cloudy.multi.data.AuthStatus
import com.cloudy.multi.data.CommentsResponse
import com.cloudy.multi.data.DailyResponse
import com.cloudy.multi.data.HealthInfo
import com.cloudy.multi.data.HeartModeNextResponse
import com.cloudy.multi.data.HeartModeResponse
import com.cloudy.multi.data.LXEntryView
import com.cloudy.multi.data.LikeResponse
import com.cloudy.multi.data.LikedStatusResponse
import com.cloudy.multi.data.LyricLine
import com.cloudy.multi.data.MobileSettings
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.AppUiState
import com.cloudy.multi.ui.activeLyricIndexFor
import com.cloudy.multi.ui.formatDuration
import com.cloudy.multi.ui.nextQueueIndex
import com.cloudy.multi.ui.previousQueueIndex
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.json.Json

class ModelsAndParserTest {

    private val json = Json { ignoreUnknownKeys = true }

    @Test
    fun `parses track with unknown fields`() {
        val raw = """
            {
              "id": 186016,
              "name": "晴天",
              "artists": "周杰伦",
              "album": "叶惠美",
              "picUrl": "https://example.com/a.png",
              "durationMs": 269000,
              "source": "netease",
              "fee": 8,
              "playable": true,
              "unexpectedField": "ignored"
            }
        """.trimIndent()

        val track = json.decodeFromString(Track.serializer(), raw)
        assertEquals(186016L, track.id)
        assertEquals("晴天", track.name)
        assertEquals("周杰伦", track.artists)
        assertEquals(269000L, track.durationMs)
        assertEquals("netease", track.source)
        assertEquals(8, track.fee)
        assertTrue(track.playable)
    }

    @Test
    fun `parses track with defaults when optional fields missing`() {
        val track = json.decodeFromString(Track.serializer(), """{"id": 1}""")
        assertEquals(1L, track.id)
        assertEquals("", track.name)
        assertEquals("netease", track.source)
        assertTrue(track.playable)
        assertEquals(0, track.fee)
    }

    @Test
    fun `parses mobile settings`() {
        val raw = """
            {
              "quality": "lossless",
              "qqQuality": "standard",
              "searchSource": "qq",
              "crossSourceFallback": false,
              "dimVipTracks": false,
              "lxSourceEnabled": true,
              "lxManualHealthCheck": true,
              "lxQualityBestMatch": true,
              "lxMirrorUrl": "https://gh.llkk.cc/",
              "sourceOrder": ["lx-1", "netease", "qq"],
              "extraUnknown": 42
            }
        """.trimIndent()

        val settings = json.decodeFromString(MobileSettings.serializer(), raw)
        assertEquals("lossless", settings.quality)
        assertEquals("standard", settings.qqQuality)
        assertEquals("qq", settings.searchSource)
        assertFalse(settings.crossSourceFallback)
        assertFalse(settings.dimVipTracks)
        assertTrue(settings.lxSourceEnabled)
        assertTrue(settings.lxManualHealthCheck)
        assertTrue(settings.lxQualityBestMatch)
        assertEquals("https://gh.llkk.cc/", settings.lxMirrorUrl)
        assertEquals(listOf("lx-1", "netease", "qq"), settings.sourceOrder)
    }

    @Test
    fun `mobile settings defaults are stable`() {
        val settings = json.decodeFromString(MobileSettings.serializer(), "{}")
        assertEquals("exhigh", settings.quality)
        assertEquals("exhigh", settings.qqQuality)
        assertEquals("all", settings.searchSource)
        assertTrue(settings.crossSourceFallback)
        assertTrue(settings.dimVipTracks)
        assertEquals(listOf("netease", "qq"), settings.sourceOrder)
    }

    @Test
    fun `parses lx entry view with health`() {
        val raw = """
            {
              "id": "lx-1",
              "name": "栖弦Dev1.1.2",
              "baseUrl": "",
              "isJsBridge": true,
              "enabled": true,
              "platforms": ["netease", "qq"],
              "health": {
                "checking": false,
                "checked": true,
                "ok": true,
                "label": "畅通(网易/QQ) 45ms",
                "resolvedUrl": ""
              },
              "futureField": {"nested": true}
            }
        """.trimIndent()

        val entry = json.decodeFromString(LXEntryView.serializer(), raw)
        assertEquals("lx-1", entry.id)
        assertEquals("栖弦Dev1.1.2", entry.name)
        assertTrue(entry.isJsBridge)
        assertTrue(entry.enabled)
        assertEquals(listOf("netease", "qq"), entry.platforms)
        assertTrue(entry.health.ok)
        assertTrue(entry.health.checked)
        assertEquals("畅通(网易/QQ) 45ms", entry.health.label)
    }

    @Test
    fun `parses auth status and playlist`() {
        val auth = json.decodeFromString(
            AuthStatus.serializer(),
            """{"neteaseSignedIn":true,"neteaseUid":123,"neteaseNickname":"Cloudy","qqSignedIn":false}""",
        )
        assertTrue(auth.neteaseSignedIn)
        assertEquals(123L, auth.neteaseUid)
        assertEquals("Cloudy", auth.neteaseNickname)

        val playlist = json.decodeFromString(
            Playlist.serializer(),
            """{"id":7,"name":"私人雷达","trackCount":2,"source":"netease","tracks":[{"id":1},{"id":2}]}""",
        )
        assertEquals(7L, playlist.id)
        assertEquals("私人雷达", playlist.name)
        assertEquals(2, playlist.tracks.size)
    }

    @Test
    fun `visible lx entries filter by platform and preserve source order`() {
        val entries = listOf(
            lxEntry("qq-only", listOf("qq")),
            lxEntry("netease-only", listOf("netease")),
            lxEntry("both", listOf("netease", "qq")),
            lxEntry("other", listOf("migu")),
        )
        val base = AppUiState(
            lxEntries = entries,
            sourceOrder = listOf("both", "other", "qq-only", "netease-only"),
        )

        assertEquals(
            listOf("both", "other", "qq-only", "netease-only"),
            base.copy(lxFilter = "all").visibleLXEntries.map { it.id },
        )
        assertEquals(
            listOf("both", "netease-only"),
            base.copy(lxFilter = "netease").visibleLXEntries.map { it.id },
        )
        assertEquals(
            listOf("both", "qq-only"),
            base.copy(lxFilter = "qq").visibleLXEntries.map { it.id },
        )
        assertEquals(
            listOf("other"),
            base.copy(lxFilter = "other").visibleLXEntries.map { it.id },
        )
    }

    @Test
    fun `visible lx entries with empty source order keep insertion order`() {
        val entries = listOf(lxEntry("a"), lxEntry("b"), lxEntry("c"))
        val state = AppUiState(lxEntries = entries, sourceOrder = emptyList())
        assertEquals(listOf("a", "b", "c"), state.visibleLXEntries.map { it.id })
    }

    @Test
    fun `active lyric index tracks playback position`() {
        val lyrics = listOf(
            LyricLine(0, "第一行"),
            LyricLine(5_000, "第二行"),
            LyricLine(10_000, "第三行"),
        )
        assertEquals(0, activeLyricIndexFor(lyrics, 0))
        assertEquals(0, activeLyricIndexFor(lyrics, 4_999))
        assertEquals(1, activeLyricIndexFor(lyrics, 5_000))
        assertEquals(1, activeLyricIndexFor(lyrics, 9_999))
        assertEquals(2, activeLyricIndexFor(lyrics, 42_000))
        assertEquals(-1, activeLyricIndexFor(listOf(LyricLine(5_000, "第一行")), 4_999))
        assertEquals(-1, activeLyricIndexFor(emptyList(), 1_000))
    }

    @Test
    fun `queue navigation respects repeat mode`() {
        assertEquals(1, nextQueueIndex(0, 3, repeatAll = false))
        assertEquals(-1, nextQueueIndex(2, 3, repeatAll = false))
        assertEquals(0, nextQueueIndex(2, 3, repeatAll = true))
        assertEquals(-1, nextQueueIndex(-1, 3, repeatAll = true))
        assertEquals(-1, nextQueueIndex(0, 0, repeatAll = true))

        assertEquals(1, previousQueueIndex(2, 3, repeatAll = false))
        assertEquals(0, previousQueueIndex(0, 3, repeatAll = false))
        assertEquals(2, previousQueueIndex(0, 3, repeatAll = true))
        assertEquals(0, previousQueueIndex(0, 0, repeatAll = true))
    }

    @Test
    fun `duration formatting pads seconds`() {
        assertEquals("0:00", formatDuration(0))
        assertEquals("0:07", formatDuration(7_000))
        assertEquals("1:05", formatDuration(65_000))
        assertEquals("4:29", formatDuration(269_000))
        assertEquals("0:00", formatDuration(-500))
    }

    private fun lxEntry(id: String, platforms: List<String> = listOf("netease", "qq")) = LXEntryView(
        id = id,
        name = id,
        platforms = platforms,
        health = HealthInfo(checked = true, ok = true),
    )

    @Test
    fun `visible sources include official platforms gated by login state`() {
        val lx = lxEntry("lx-1", listOf("netease", "qq"))
        val signedOut = AppUiState(
            authStatus = AuthStatus(neteaseSignedIn = false, qqSignedIn = false),
            settings = MobileSettings(neteaseSourceEnabled = true, qqSourceEnabled = true),
            lxEntries = listOf(lx),
            sourceOrder = listOf("lx-1", "netease", "qq"),
        )
        val sourcesOut = signedOut.visibleSources
        assertEquals(listOf("lx-1", "netease", "qq"), sourcesOut.map { it.id })
        val neOut = sourcesOut[1] as com.cloudy.multi.ui.SourceListItem.Official
        val qqOut = sourcesOut[2] as com.cloudy.multi.ui.SourceListItem.Official
        assertFalse(neOut.signedIn)
        assertFalse(neOut.enabled)
        assertFalse(qqOut.signedIn)
        assertFalse(qqOut.enabled)

        val signedIn = signedOut.copy(
            authStatus = AuthStatus(neteaseSignedIn = true, qqSignedIn = false),
            lxFilter = "netease",
        )
        val sourcesNe = signedIn.visibleSources
        assertEquals(listOf("lx-1", "netease"), sourcesNe.map { it.id })
        assertTrue((sourcesNe[1] as com.cloudy.multi.ui.SourceListItem.Official).enabled)
    }

    @Test
    fun `quality grouping merges sources under tier while keeping priority order`() {
        val opts = listOf(
            com.cloudy.multi.data.SourceQualityOption(
                sourceId = "lx-1",
                sourceName = "落雪源A",
                level = "lossless",
                format = "flac",
                available = true,
            ),
            com.cloudy.multi.data.SourceQualityOption(
                sourceId = "qq",
                sourceName = "QQ 音乐",
                level = "flac",
                format = "flac",
                available = true,
            ),
            com.cloudy.multi.data.SourceQualityOption(
                sourceId = "netease",
                sourceName = "网易云音乐",
                level = "128k",
                format = "mp3",
                available = true,
            ),
            com.cloudy.multi.data.SourceQualityOption(
                sourceId = "lx-bad",
                sourceName = "不可用源",
                level = "exhigh",
                available = false,
            ),
        )
        val grouped = com.cloudy.multi.ui.groupQualityOptionsByTier(opts)
        assertEquals(listOf("lx-1", "qq"), grouped["lossless"]?.map { it.sourceId })
        assertEquals(listOf("netease"), grouped["standard"]?.map { it.sourceId })
        assertFalse(grouped.containsKey("exhigh"))
        assertEquals("jymaster", com.cloudy.multi.ui.normalizeQualityTier("jymaster"))
        assertEquals("lossless", com.cloudy.multi.ui.normalizeQualityTier("SQ"))
    }

    @Test
    fun `parses daily response and like status`() {
        val daily = json.decodeFromString(
            DailyResponse.serializer(),
            """{"tracks":[{"id":101,"name":"Daily","artists":"A","source":"netease"}]}""",
        )
        assertEquals(1, daily.tracks.size)
        assertEquals(101L, daily.tracks[0].id)
        assertEquals("Daily", daily.tracks[0].name)

        val likes = json.decodeFromString(LikedStatusResponse.serializer(), """{"ids":[101,102]}""")
        assertEquals(listOf(101L, 102L), likes.ids)

        val like = json.decodeFromString(LikeResponse.serializer(), """{"id":101,"liked":true}""")
        assertEquals(101L, like.id)
        assertTrue(like.liked)
    }

    @Test
    fun `parses comments response with hot latest and reply`() {
        val raw = """
            {
              "hot": [{"id": 1, "nickname": "热评", "content": "好听", "likedCount": 9, "liked": true, "timeMs": 1700000000000, "ipLocation": "广东"}],
              "comments": [{"id": 2, "nickname": "小明", "content": "回复", "replyTo": "小红", "replyContent": "原评论", "timeMs": 1700000001000}],
              "total": 12,
              "more": true,
              "nextCursor": "cursor-1"
            }
        """.trimIndent()
        val res = json.decodeFromString(CommentsResponse.serializer(), raw)
        assertEquals(12, res.total)
        assertTrue(res.more)
        assertEquals("cursor-1", res.nextCursor)
        assertEquals(1, res.hot.size)
        assertEquals("热评", res.hot[0].nickname)
        assertEquals(9, res.hot[0].likedCount)
        assertTrue(res.hot[0].liked)
        assertEquals("广东", res.hot[0].ipLocation)
        assertEquals(1, res.comments.size)
        assertEquals("小红", res.comments[0].replyTo)
        assertEquals("原评论", res.comments[0].replyContent)
    }

    @Test
    fun `parses heart mode start and next responses`() {
        val raw = """
            {
              "seed": {"id": 101, "name": "Seed", "artists": "A", "source": "netease"},
              "tracks": [{"id": 201, "name": "Similar", "source": "netease", "playable": true}],
              "startId": 101,
              "playlistId": 555
            }
        """.trimIndent()
        val started = json.decodeFromString(HeartModeResponse.serializer(), raw)
        assertEquals(101L, started.seed?.id)
        assertEquals(101L, started.startId)
        assertEquals(555L, started.playlistId)
        assertEquals(1, started.tracks.size)
        assertEquals(201L, started.tracks[0].id)

        val next = json.decodeFromString(
            HeartModeNextResponse.serializer(),
            """{"tracks":[{"id":202,"name":"More","playable":true}]}""",
        )
        assertEquals(1, next.tracks.size)
        assertEquals(202L, next.tracks[0].id)
    }
}
