package com.cloudy.multi.ui

import androidx.media3.common.Player
import com.cloudy.multi.data.Track
import com.cloudy.multi.player.CloudyPlaybackBridge
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CloudyPlaybackBridgeTest {
    @Test
    fun navigationFollowsQueueAndRepeatMode() {
        val bridge = CloudyPlaybackBridge
        val originalNext = bridge.hasNext
        val originalPrevious = bridge.hasPrevious
        val state = MutableStateFlow(PlayerUiState(repeatMode = Player.REPEAT_MODE_ALL))
        try {
            bridge.bindQueue(state)
            assertFalse(bridge.hasNext())
            assertFalse(bridge.hasPrevious())

            state.value = PlayerUiState(queue = listOf(Track(1L), Track(2L)), queueIndex = 0)
            assertTrue(bridge.hasNext())
            assertTrue(bridge.hasPrevious())

            state.value = state.value.copy(queueIndex = 1)
            assertFalse(bridge.hasNext())
            assertTrue(bridge.hasPrevious())
            state.value = state.value.copy(repeatMode = Player.REPEAT_MODE_ONE)
            assertFalse(bridge.hasNext())
            state.value = state.value.copy(repeatMode = Player.REPEAT_MODE_ALL)
            assertTrue(bridge.hasNext())
        } finally {
            bridge.hasNext = originalNext
            bridge.hasPrevious = originalPrevious
        }
    }
}
