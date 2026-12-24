package com.cloudy.multi.ui

import com.cloudy.multi.data.Track
import org.junit.Assert.assertEquals
import org.junit.Test

class SessionTest {
    @Test fun restoredTrackFollowsIdWhenOrderChanges() {
        val ids = listOf(1L, -2L, 1L)
        assertEquals(2, restoredIndex(ids, 2, 1L))
        assertEquals(1, restoredIndex(ids, 0, -2L))
        assertEquals(0, restoredIndex(ids, 99, 5L))
        assertEquals(0L, restoredPosition(1L, 5L, 3000, 2000))
        assertEquals(0L, restoredPosition(1L, 1L, 3000, 3000))
        assertEquals(2000L, restoredPosition(-2L, -2L, 3000, 2000))
    }

    @Test fun historyIsBoundedAndDeduplicated() {
        val tracks = (1L..100L).map { Track(id = it) }
        val updated = recentWith(tracks[42], tracks)
        assertEquals(100, updated.size)
        assertEquals(43L, updated.first().id)
        assertEquals(1, updated.count { it.id == 43L })
        assertEquals(99L, recentWith(Track(-1L, source = "qq"), tracks).last().id)
    }

    @Test fun repeatAllAdvancesTheApplicationQueue() {
        assertEquals(1, nextQueueIndex(0, 3, true))
        assertEquals(0, nextQueueIndex(2, 3, true))
        assertEquals(-1, nextQueueIndex(2, 3, false))
        assertEquals(2, previousQueueIndex(0, 3, true))
    }
}
