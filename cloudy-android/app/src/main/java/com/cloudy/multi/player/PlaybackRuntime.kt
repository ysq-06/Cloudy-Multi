package com.cloudy.multi.player

import android.content.Context
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import com.cloudy.multi.core.NativeCoreProcessManager
import com.cloudy.multi.data.CoreApiClient
import com.cloudy.multi.ui.PlayerViewModel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/** Main-thread owner shared by the UI and the active Media3 playback session. */
class PlaybackRuntime private constructor(context: Context) : ViewModelStoreOwner {
    override val viewModelStore = ViewModelStore()
    val core = NativeCoreProcessManager(context)
    val api = CoreApiClient(core)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var clients = 0
    private var active = false
    private var observer: Job? = null
    private var shutdown: Job? = null

    fun observePlayback(player: PlayerViewModel) {
        if (observer != null) return
        observer = scope.launch {
            player.state.map { it.playing || it.buffering || it.playRequested }
                .distinctUntilChanged().collect {
                    active = it
                    scheduleRelease()
                }
        }
    }

    private fun dispose() {
        instance = null
        viewModelStore.clear()
        core.shutdown()
        scope.cancel()
    }

    private fun scheduleRelease() {
        shutdown?.cancel()
        if (clients != 0 || active) return
        shutdown = scope.launch {
            // Allow task switches, transient audio focus loss and configuration changes.
            delay(60_000)
            if (clients == 0 && !active && instance === this@PlaybackRuntime) {
                dispose()
            }
        }
    }

    companion object {
        private var instance: PlaybackRuntime? = null

        fun acquire(context: Context): PlaybackRuntime {
            val owner = instance ?: PlaybackRuntime(context.applicationContext).also { instance = it }
            owner.clients++
            owner.shutdown?.cancel()
            return owner
        }

        fun release(exitRequested: Boolean) {
            val owner = instance ?: return
            owner.clients--
            if (exitRequested && owner.clients == 0) owner.dispose() else owner.scheduleRelease()
        }
    }
}
