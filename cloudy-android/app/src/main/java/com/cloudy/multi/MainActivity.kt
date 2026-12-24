package com.cloudy.multi

import android.Manifest
import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.OpenableColumns
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.core.content.ContextCompat
import androidx.core.content.IntentCompat
import androidx.core.view.WindowCompat
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.lifecycleScope
import com.cloudy.multi.player.PlaybackRuntime
import com.cloudy.multi.player.CloudyPlaybackService
import com.cloudy.multi.core.CoreProcessManager
import com.cloudy.multi.core.NativeCoreProcessManager
import com.cloudy.multi.data.CoreApiClient
import com.cloudy.multi.ui.AppViewModel
import com.cloudy.multi.ui.CloudyApp
import com.cloudy.multi.ui.PlayerViewModel
import com.cloudy.multi.ui.theme.CloudyTheme
import com.cloudy.multi.ui.theme.UiPreferences
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class MainActivity : ComponentActivity() {

    private lateinit var coreManager: NativeCoreProcessManager
    private lateinit var api: CoreApiClient
    private lateinit var appViewModel: AppViewModel
    private lateinit var playerViewModel: PlayerViewModel
    private lateinit var uiPreferences: UiPreferences
    private val openLXTabNonce = MutableStateFlow(0)
    private var exitRequested = false

    private val notificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { /* Permission result does not block playback. */ }

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)

        requestNotificationPermission()

        uiPreferences = UiPreferences(applicationContext)
        val runtime = PlaybackRuntime.acquire(applicationContext)
        coreManager = runtime.core
        api = runtime.api
        appViewModel = ViewModelProvider(
            this,
            viewModelFactory { AppViewModel(api, applicationContext) },
        )[AppViewModel::class.java]
        playerViewModel = ViewModelProvider(
            runtime,
            viewModelFactory { PlayerViewModel(applicationContext, coreManager, api) },
        )[PlayerViewModel::class.java]
        runtime.observePlayback(playerViewModel)

        lifecycleScope.launch {
            coreManager.state.first { it is CoreProcessManager.Ready }
            appViewModel.loadHome()
            appViewModel.refreshSettingsAndLX()
        }
        if (savedInstanceState == null) {
            handleIncomingImportIntent(intent)
        }

        setContent {
            val openLXTabTick by openLXTabNonce.collectAsStateWithLifecycle()
            val appearance by uiPreferences.state.collectAsStateWithLifecycle()
            val systemDark = isSystemInDarkTheme()
            val isDark = when (appearance.themeMode) {
                "dark" -> true
                "light" -> false
                else -> systemDark
            }

            val view = LocalView.current
            if (!view.isInEditMode) {
                SideEffect {
                    val window = (view.context as? Activity)?.window
                    if (window != null) {
                        val controller = WindowCompat.getInsetsController(window, view)
                        controller.isAppearanceLightStatusBars = !isDark
                        controller.isAppearanceLightNavigationBars = !isDark
                    }
                }
            }

            CloudyTheme(
                darkTheme = isDark,
                accentColor = appearance.accentColor,
            ) {
                Surface(
                    modifier = Modifier.fillMaxSize(),
                    color = SaltTheme.colors.background,
                ) {
                    CloudyApp(
                        appViewModel = appViewModel,
                        playerViewModel = playerViewModel,
                        uiPreferences = uiPreferences,
                        onReturnToDesktop = ::returnToDesktop,
                        onExitApp = ::exitApp,
                        openLXTabNonce = openLXTabTick,
                    )
                }
            }
        }
    }

    private fun returnToDesktop() {
        try {
            startActivity(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (_: ActivityNotFoundException) {
            moveTaskToBack(true)
        }
    }

    private fun exitApp() {
        if (exitRequested) return
        exitRequested = true
        playerViewModel.stopForExit()
        stopService(Intent(this, CloudyPlaybackService::class.java))
        finishAndRemoveTask()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIncomingImportIntent(intent)
    }

    private fun handleIncomingImportIntent(incoming: Intent?) {
        incoming ?: return
        val uri: Uri? = when (incoming.action) {
            Intent.ACTION_VIEW -> incoming.data
            Intent.ACTION_SEND -> {
                IntentCompat.getParcelableExtra(incoming, Intent.EXTRA_STREAM, Uri::class.java)
                    ?: incoming.clipData?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.uri
            }
            else -> null
        }
        if (uri == null) return

        lifecycleScope.launch {
            val loaded = withContext(Dispatchers.IO) {
                runCatching {
                    val name = queryDisplayName(uri)
                    val bytes = contentResolver.openInputStream(uri)?.use { input ->
                        val maxBytes = 4 * 1024 * 1024
                        val out = java.io.ByteArrayOutputStream()
                        val chunk = ByteArray(8192)
                        var total = 0
                        while (true) {
                            val read = input.read(chunk)
                            if (read <= 0) break
                            total += read
                            if (total > maxBytes) error("导入文件过大（超过 4 MB）")
                            out.write(chunk, 0, read)
                        }
                        out.toByteArray()
                    } ?: error("无法读取该文件内容")
                    val text = bytes.toString(Charsets.UTF_8)
                    if (text.isBlank()) error("导入文件内容为空")
                    name to text
                }
            }
            val pair = loaded.getOrElse { err ->
                Toast.makeText(applicationContext, err.message ?: "无法导入文件", Toast.LENGTH_SHORT).show()
                return@launch
            }
            coreManager.state.first { it is CoreProcessManager.Ready }
            openLXTabNonce.value += 1
            appViewModel.importLXFile(pair.first, pair.second)
        }
    }

    private fun queryDisplayName(uri: Uri): String {
        if (uri.scheme == "content") {
            contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { cursor ->
                if (cursor.moveToFirst()) {
                    val idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    if (idx >= 0) {
                        val name = cursor.getString(idx)
                        if (!name.isNullOrBlank()) return name
                    }
                }
            }
        }
        return uri.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() } ?: "imported.js"
    }

    override fun onStart() {
        super.onStart()
        playerViewModel.foreground = true
    }

    override fun onStop() {
        playerViewModel.foreground = false
        playerViewModel.checkpoint()
        super.onStop()
    }

    override fun onDestroy() {
        super.onDestroy()
        PlaybackRuntime.release(exitRequested)
    }

    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val granted = ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.POST_NOTIFICATIONS,
            ) == PackageManager.PERMISSION_GRANTED
            if (!granted) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }
}

private fun <T : ViewModel> viewModelFactory(create: () -> T): ViewModelProvider.Factory =
    object : ViewModelProvider.Factory {
        @Suppress("UNCHECKED_CAST")
        override fun <VM : ViewModel> create(modelClass: Class<VM>): VM = create() as VM
    }
