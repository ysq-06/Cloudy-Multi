package com.cloudy.multi.ui

import com.cloudy.multi.data.MobileSettings
import com.cloudy.multi.data.SourceQualityOption
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Test

class SourceRoutingTest {
    @Test fun oldSettingsAndIndependentDefaultsRoundTrip() {
        val old = Json.decodeFromString<MobileSettings>("{}")
        assertEquals(emptyMap<String, String>(), old.sourceQuality)
        val saved = old.copy(quality = "best", qqQuality = "lossless", sourceQuality = mapOf("lx-a" to "hires"))
        assertEquals(saved, Json.decodeFromString<MobileSettings>(Json.encodeToString(saved)))
    }

    @Test fun pickerKeepsSourceOrderAndOnlyGroupsAvailableTiers() {
        val options = listOf(
            SourceQualityOption(sourceId = "first", level = "flac24bit", available = true),
            SourceQualityOption(sourceId = "second", level = "hires", available = true),
            SourceQualityOption(sourceId = "disabled", level = "lossless", available = false),
        )
        val groups = groupQualityOptionsByTier(options)
        assertEquals(setOf("hires"), groups.keys)
        assertEquals(listOf("first", "second"), groups.getValue("hires").map { it.sourceId })
        assertEquals("jymaster", normalizeQualityTier("master"))
        assertEquals("exhigh", normalizeQualityTier("320k"))
        assertEquals("lossless", normalizeQualityTier("sq"))
    }
}
