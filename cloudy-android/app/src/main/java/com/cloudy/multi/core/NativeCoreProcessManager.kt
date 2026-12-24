package com.cloudy.multi.core

import android.content.Context
import android.net.ConnectivityManager
import android.os.SystemClock
import android.util.Log
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.io.File
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.min

/**
 * Manages the lifecycle of the embedded pure-Go native HTTP core (`libcloudycore.so`).
 */
class NativeCoreProcessManager(context: Context) : CoreProcessManager {

    private val appContext = context.applicationContext
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val stopped = AtomicBoolean(false)
    private val _state = MutableStateFlow<CoreProcessManager.State>(CoreProcessManager.Starting)

    @Volatile
    private var currentProcess: Process? = null
    private var runnerJob: Job? = null

    override val state: StateFlow<CoreProcessManager.State> = _state.asStateFlow()

    init {
        runnerJob = startLoop()
    }

    private fun startLoop(): Job = scope.launch {
        val bin = File(appContext.applicationInfo.nativeLibraryDir, BINARY_NAME)
        if (!bin.exists() || !bin.canExecute()) {
            _state.value = CoreProcessManager.Failed("找不到可执行的核心库: ${bin.absolutePath}")
            return@launch
        }

        var consecutiveFailures = 0
        while (!stopped.get() && isActive) {
            _state.value = CoreProcessManager.Starting
            val token = UUID.randomUUID().toString()
            var readySinceMs = 0L

            val exitCode = try {
                val dataDir = appContext.filesDir.apply { mkdirs() }
                val dnsServers = resolveActiveDnsServers()
                val process = ProcessBuilder(bin.absolutePath).apply {
                    environment()["CLOUDY_AUTH_TOKEN"] = token
                    environment()["CLOUDY_DATA_DIR"] = dataDir.absolutePath
                    environment()["CLOUDY_LISTEN"] = "127.0.0.1:0"
                    environment()["CLOUDY_DNS_SERVERS"] = dnsServers
                }.start()
                currentProcess = process
                if (stopped.get()) {
                    process.destroyForcibly()
                    currentProcess = null
                    break
                }

                val stderrJob = launch {
                    runCatching {
                        process.errorStream.bufferedReader().useLines { lines ->
                            lines.forEach { line -> Log.d(TAG, line) }
                        }
                    }
                }

                val stdoutJob = launch {
                    runCatching {
                        process.inputStream.bufferedReader().useLines { lines ->
                            var bound = false
                            lines.forEach { line ->
                                if (!bound) {
                                    val port = parsePort(line)
                                    if (port > 0) {
                                        bound = true
                                        readySinceMs = SystemClock.elapsedRealtime()
                                        _state.value = CoreProcessManager.Ready(port = port, token = token)
                                        Log.i(TAG, "Core ready on 127.0.0.1:$port")
                                    } else {
                                        Log.d(TAG, line)
                                    }
                                } else {
                                    Log.d(TAG, line)
                                }
                            }
                        }
                    }
                }

                val code = process.waitFor()
                stdoutJob.join()
                stderrJob.join()
                code
            } catch (ce: CancellationException) {
                throw ce
            } catch (t: Throwable) {
                Log.e(TAG, "Core process error", t)
                -1
            } finally {
                currentProcess = null
            }

            if (stopped.get()) {
                _state.value = CoreProcessManager.Stopped
                break
            }

            if (readySinceMs > 0L && SystemClock.elapsedRealtime() - readySinceMs > STABLE_UPTIME_MS) {
                consecutiveFailures = 0
            } else {
                consecutiveFailures += 1
            }

            if (consecutiveFailures >= MAX_RESTARTS) {
                _state.value = CoreProcessManager.Failed("核心进程异常退出 (exit=$exitCode)")
                break
            }

            val backoffMs = min(consecutiveFailures * 1000L, MAX_BACKOFF_MS)
            Log.w(TAG, "Core exited with $exitCode; restarting attempt=$consecutiveFailures in ${backoffMs}ms")
            _state.value = CoreProcessManager.Starting
            delay(backoffMs)
        }
    }

    private fun resolveActiveDnsServers(): String {
        val servers = linkedSetOf<String>()
        runCatching {
            val cm = appContext.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            val props = cm?.getLinkProperties(cm.activeNetwork)
            props?.dnsServers?.forEach { addr ->
                addr.hostAddress?.takeIf { it.isNotBlank() }?.let { servers.add(it) }
            }
        }
        servers.add("223.5.5.5")
        servers.add("119.29.29.29")
        servers.add("8.8.8.8")
        return servers.joinToString(",")
    }

    private fun parsePort(line: String): Int {
        val trimmed = line.trim()
        if (!trimmed.startsWith("{")) return 0
        return runCatching {
            JSONObject(trimmed).optInt("port", 0)
        }.getOrDefault(0)
    }

    fun shutdown() {
        if (!stopped.compareAndSet(false, true)) return
        currentProcess?.let { proc ->
            runCatching {
                proc.destroy()
                if (proc.isAlive) {
                    proc.destroyForcibly()
                }
            }
        }
        currentProcess = null
        runnerJob?.cancel()
        scope.cancel()
        _state.value = CoreProcessManager.Stopped
    }

    private companion object {
        const val TAG = "CloudyCore"
        const val BINARY_NAME = "libcloudycore.so"
        const val MAX_RESTARTS = 5
        const val MAX_BACKOFF_MS = 5000L
        const val STABLE_UPTIME_MS = 30_000L
    }
}
