package com.cloudy.multi.core

import kotlinx.coroutines.flow.StateFlow

/** Implemented by the owner of the native core process. Ready must belong to the current process. */
interface CoreProcessManager {
    val state: StateFlow<State>

    sealed interface State
    data object Stopped : State
    data object Starting : State
    data class Ready(val port: Int, val token: String) : State
    data class Failed(val message: String) : State
}
