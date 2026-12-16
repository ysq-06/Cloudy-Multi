package com.cloudy.multi.ui

import com.cloudy.multi.data.LyricLine

internal fun activeLyricIndexFor(lines: List<LyricLine>, positionMs: Long): Int {
    var low = 0
    var high = lines.size
    while (low < high) {
        val mid = (low + high) ushr 1
        if (lines[mid].timeMs <= positionMs) low = mid + 1 else high = mid
    }
    return low - 1
}

internal fun nextQueueIndex(currentIndex: Int, queueSize: Int, repeatAll: Boolean): Int {
    if (queueSize <= 0 || currentIndex !in 0 until queueSize) return -1
    return when {
        currentIndex < queueSize - 1 -> currentIndex + 1
        repeatAll -> 0
        else -> -1
    }
}

internal fun previousQueueIndex(currentIndex: Int, queueSize: Int, repeatAll: Boolean): Int {
    if (queueSize <= 0) return 0
    return when {
        currentIndex > 0 -> currentIndex - 1
        repeatAll -> queueSize - 1
        else -> 0
    }
}

fun formatDuration(ms: Long): String {
    val totalSeconds = ms.coerceAtLeast(0) / 1000
    val minutes = totalSeconds / 60
    val seconds = totalSeconds % 60
    return "%d:%02d".format(minutes, seconds)
}
