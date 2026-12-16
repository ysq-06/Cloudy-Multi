package com.cloudy.multi

import com.cloudy.multi.data.LocalPlaylistImportRequest
import com.cloudy.multi.data.LocalPlaylistImportResult
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.ui.components.normalizeCoverUrlPure
import com.cloudy.multi.ui.theme.UiAppearanceState
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PlaylistAndCoverModelsTest {

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }

    @Test
    fun `local playlist import request encodes content`() {
        val encoded = json.encodeToString(LocalPlaylistImportRequest("{\"playlists\":[]}"))
        assertEquals("""{"content":"{\"playlists\":[]}"}""", encoded)
    }

    @Test
    fun `local playlist import request decodes with unknown fields`() {
        val request = json.decodeFromString(
            LocalPlaylistImportRequest.serializer(),
            """{"content":"[{}]","futureField":42}""",
        )
        assertEquals("[{}]", request.content)
    }

    @Test
    fun `local playlist import result encodes defaults`() {
        assertEquals(
            """{"importedPlaylists":0,"importedTracks":0,"playlists":[]}""",
            json.encodeToString(LocalPlaylistImportResult()),
        )
    }

    @Test
    fun `local playlist import result decodes playlists and ignores unknown keys`() {
        val raw = """
            {
              "importedPlaylists": 2,
              "importedTracks": 5,
              "futureField": {"nested": true},
              "playlists": [
                {"id": 1, "name": "收藏", "coverUrl": "https://p1.music.126.net/a.jpg?param=300y300",
                 "trackCount": 3, "tracks": [{"id": 10, "name": "A"}, {"id": 11, "extra": "ignored"}]},
                {"id": 2, "name": "本地", "trackCount": 2}
              ]
            }
        """.trimIndent()

        val result = json.decodeFromString(LocalPlaylistImportResult.serializer(), raw)
        assertEquals(2, result.importedPlaylists)
        assertEquals(5, result.importedTracks)
        assertEquals(listOf(1L, 2L), result.playlists.map { it.id })
        assertEquals("收藏", result.playlists[0].name)
        assertEquals(2, result.playlists[0].tracks.size)
        assertEquals("A", result.playlists[0].tracks[0].name)
        assertEquals("netease", result.playlists[0].tracks[1].source)
        assertEquals(0, result.playlists[1].tracks.size)
    }

    @Test
    fun `local playlist import result round trips`() {
        val original = LocalPlaylistImportResult(
            importedPlaylists = 1,
            importedTracks = 1,
            playlists = listOf(
                Playlist(id = 9, name = "夜跑", trackCount = 1, source = "qq"),
            ),
        )
        val decoded = json.decodeFromString(
            LocalPlaylistImportResult.serializer(),
            json.encodeToString(original),
        )
        assertEquals(original, decoded)
    }

    @Test
    fun `ui appearance state has v105 defaults`() {
        val appearance = UiAppearanceState()
        assertEquals("system", appearance.themeMode)
        assertEquals("salt_blue", appearance.accentKey)
        assertTrue(appearance.fluidBackground)
        assertEquals(27, appearance.lyricFontSize)
        assertFalse(appearance.lyricCenterAlign)
        assertEquals(800, appearance.lyricFontWeight)
        assertTrue(appearance.lyricBlurEnabled)
        assertFalse(appearance.hideLyricControls)
        assertFalse(appearance.keepScreenOn)
        assertTrue(appearance.searchHistory.isEmpty())
    }

    @Test
    fun `cover url keeps blank and non-cover urls untouched`() {
        assertEquals("", normalizeCoverUrlPure(""))
        assertEquals("", normalizeCoverUrlPure("   "))
        assertEquals(
            "https://example.com/a.png?sig=1",
            normalizeCoverUrlPure("https://example.com/a.png?sig=1"),
        )
        assertEquals(
            "https://example.com/a.png",
            normalizeCoverUrlPure("  https://example.com/a.png  "),
        )
    }

    @Test
    fun `cover url upgrades http to https`() {
        assertEquals(
            "https://p1.music.126.net/a.jpg?param=600y600",
            normalizeCoverUrlPure("http://p1.music.126.net/a.jpg"),
        )
    }

    @Test
    fun `netease cover url replaces param and keeps other query params`() {
        assertEquals(
            "https://p1.music.126.net/abc==/109951.jpg?x=1&param=1200y1200",
            normalizeCoverUrlPure(
                "https://p1.music.126.net/abc==/109951.jpg?param=300y300&x=1",
                1200,
            ),
        )
        assertEquals(
            "https://music.126.net/a.jpg?param=600y600",
            normalizeCoverUrlPure("https://music.126.net/a.jpg"),
        )
        assertEquals(
            "https://p2.music.126.net/a.jpg?sign=abc&param=800y800",
            normalizeCoverUrlPure("https://p2.music.126.net/a.jpg?sign=abc&param=200y200", 800),
        )
    }

    @Test
    fun `qq cover url bumps 300 and 500 sizes to 800`() {
        assertEquals(
            "https://y.qq.com/music/photo_new/T002R800x800M000003RMaRI1iOY3i_150x150.jpg",
            normalizeCoverUrlPure(
                "https://y.qq.com/music/photo_new/T002R300x300M000003RMaRI1iOY3i_150x150.jpg",
            ),
        )
        assertEquals(
            "https://y.gtimg.cn/music/photo_new/T002R800x800M000abc.jpg",
            normalizeCoverUrlPure("https://y.gtimg.cn/music/photo_new/T002R500x500M000abc.jpg"),
        )
        assertEquals(
            "https://p.y.qq.com/music/photo_new/T002R800x800M000abc.jpg",
            normalizeCoverUrlPure(
                "https://p.y.qq.com/music/photo_new/T002R300x300M000abc.jpg",
                500,
            ),
        )
    }

    @Test
    fun `qq cover url is untouched below 500 px`() {
        val url = "https://y.qq.com/music/photo_new/T002R300x300M000abc.jpg"
        assertEquals(url, normalizeCoverUrlPure(url, 300))
        assertEquals(url, normalizeCoverUrlPure(url, 499))
    }
}
