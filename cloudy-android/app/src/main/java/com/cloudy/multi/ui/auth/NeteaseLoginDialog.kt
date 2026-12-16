package com.cloudy.multi.ui.auth

import android.annotation.SuppressLint
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.cloudy.multi.ui.AppViewModel
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.delay

private const val NETEASE_DESKTOP_URL = "https://music.163.com/"
private const val NETEASE_HOME_URL = "https://music.163.com/"
private const val NETEASE_MOBILE_URL = "https://music.163.com/m/login"
private const val NETEASE_API_URL = "https://interface.music.163.com/"
private const val DESKTOP_CHROME_UA =
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
private const val OPEN_LOGIN_MODAL_JS =
    "(function(){try{var b=document.querySelector('a[data-action=\"login\"]')||document.querySelector('[data-action=\"login\"]');if(b){b.click();return 'clicked';}return 'not-found';}catch(e){return 'err';}})();"

@SuppressLint("SetJavaScriptEnabled")
@Composable
fun NeteaseLoginDialog(
    appViewModel: AppViewModel,
    onDismiss: () -> Unit,
) {
    val state by appViewModel.state.collectAsState()
    val sc = SaltTheme.colors
    var showAdvancedImport by remember { mutableStateOf(false) }
    var desktopMode by remember { mutableStateOf(true) }
    var credentialInput by remember { mutableStateOf("") }
    var webView by remember { mutableStateOf<WebView?>(null) }
    var defaultUa by remember { mutableStateOf<String?>(null) }
    var loadProgress by remember { mutableIntStateOf(0) }
    var captured by remember { mutableStateOf(false) }
    var lastSubmittedMusicU by remember { mutableStateOf("") }
    var statusNotice by remember { mutableStateOf("应用内网页登录（支持网易邮箱 / 手机 / 扫码），完成后自动同步") }

    fun readMergedCookies(): String {
        val cm = CookieManager.getInstance()
        cm.flush()
        val rawParts = listOf(NETEASE_HOME_URL, NETEASE_API_URL)
            .mapNotNull { cm.getCookie(it)?.takeIf { c -> c.isNotBlank() } }
            .flatMap { it.split(';') }
        val map = linkedMapOf<String, String>()
        for (part in rawParts) {
            val idx = part.indexOf('=')
            if (idx <= 0) continue
            val name = part.substring(0, idx).trim()
            val value = part.substring(idx + 1).trim()
            if (name.isNotEmpty() && value.isNotEmpty()) {
                map[name] = value
            }
        }
        return map.entries.joinToString("; ") { "${it.key}=${it.value}" }
    }

    fun clearSessionCookies() {
        val cm = CookieManager.getInstance()
        for (host in listOf(NETEASE_HOME_URL, NETEASE_API_URL)) {
            cm.setCookie(host, "MUSIC_U=; Max-Age=0; Path=/")
            cm.setCookie(host, "__csrf=; Max-Age=0; Path=/")
        }
        cm.flush()
        captured = false
        lastSubmittedMusicU = ""
    }

    fun inspectCookies(force: Boolean = false) {
        if (captured && !force) return
        val merged = readMergedCookies()
        val musicU = merged.split(';')
            .map { it.trim() }
            .firstOrNull { it.startsWith("MUSIC_U=") }
            ?.substringAfter("MUSIC_U=")
            .orEmpty()
        if (musicU.length >= 16 && (force || musicU != lastSubmittedMusicU)) {
            captured = true
            lastSubmittedMusicU = musicU
            statusNotice = "已检测到登录凭证，正在同步账号状态…"
            appViewModel.loginNeteaseCookie(merged).invokeOnCompletion {
                if (!appViewModel.state.value.authStatus.neteaseSignedIn) {
                    captured = false
                    statusNotice = "凭证校验未通过，请重新登录或切换桌面/移动版重试"
                }
            }
        } else if (force) {
            statusNotice = "暂未检测到登录凭证，请先在网页中完成邮箱/手机/扫码登录"
        }
    }

    LaunchedEffect(Unit) {
        if (!state.authStatus.neteaseSignedIn) {
            clearSessionCookies()
        }
    }

    LaunchedEffect(state.authStatus.neteaseSignedIn) {
        if (state.authStatus.neteaseSignedIn) {
            delay(450)
            onDismiss()
        }
    }

    LaunchedEffect(webView, showAdvancedImport) {
        while (webView != null && !showAdvancedImport && !state.authStatus.neteaseSignedIn) {
            inspectCookies(force = false)
            delay(700)
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black.copy(alpha = 0.68f))
            .statusBarsPadding()
            .navigationBarsPadding()
            .imePadding()
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = {},
            ),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth(0.95f)
                .fillMaxHeight(0.92f),
            shape = RoundedCornerShape(22.dp),
            color = sc.popup,
            border = BorderStroke(0.5.dp, sc.stroke),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "网易云音乐登录",
                        color = sc.text,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                    TextButton(onClick = onDismiss) {
                        Text("关闭", color = sc.subText)
                    }
                }

                if (!showAdvancedImport) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        TextButton(
                            onClick = {
                                if (!desktopMode) {
                                    desktopMode = true
                                    webView?.apply {
                                        settings.userAgentString = DESKTOP_CHROME_UA
                                        loadUrl(NETEASE_DESKTOP_URL)
                                    }
                                }
                            },
                        ) {
                            Text(
                                text = "桌面版(邮箱)",
                                color = if (desktopMode) sc.highlight else sc.subText,
                                fontWeight = if (desktopMode) FontWeight.SemiBold else FontWeight.Normal,
                            )
                        }
                        TextButton(
                            onClick = {
                                if (desktopMode) {
                                    desktopMode = false
                                    webView?.apply {
                                        settings.userAgentString = defaultUa
                                        loadUrl(NETEASE_MOBILE_URL)
                                    }
                                }
                            },
                        ) {
                            Text(
                                text = "移动版",
                                color = if (!desktopMode) sc.highlight else sc.subText,
                                fontWeight = if (!desktopMode) FontWeight.SemiBold else FontWeight.Normal,
                            )
                        }
                        Spacer(Modifier.weight(1f))
                        if (desktopMode) {
                            TextButton(onClick = {
                                webView?.evaluateJavascript(OPEN_LOGIN_MODAL_JS, null)
                            }) { Text("弹出登录框", color = sc.highlight) }
                        }
                        TextButton(onClick = {
                            if (webView?.canGoBack() == true) webView?.goBack()
                        }) { Text("后退", color = sc.text) }
                        TextButton(onClick = { webView?.reload() }) { Text("刷新", color = sc.text) }
                        TextButton(onClick = {
                            clearSessionCookies()
                            webView?.apply {
                                clearCache(true)
                                loadUrl(if (desktopMode) NETEASE_DESKTOP_URL else NETEASE_MOBILE_URL)
                            }
                            statusNotice = "已清理缓存并刷新页面"
                        }) { Text("清缓存", color = sc.subText) }
                    }

                    Text(
                        text = statusNotice,
                        color = sc.subText,
                        style = MaterialTheme.typography.bodySmall,
                    )

                    if (loadProgress in 1..99) {
                        LinearProgressIndicator(
                            progress = { loadProgress / 100f },
                            modifier = Modifier.fillMaxWidth(),
                            color = sc.highlight,
                            trackColor = sc.stroke,
                        )
                    }

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f)
                            .clipToBounds()
                            .background(sc.subBackground),
                    ) {
                        AndroidView(
                            modifier = Modifier.fillMaxSize(),
                            factory = { context ->
                                WebView(context).apply {
                                    layoutParams = ViewGroup.LayoutParams(
                                        ViewGroup.LayoutParams.MATCH_PARENT,
                                        ViewGroup.LayoutParams.MATCH_PARENT,
                                    )
                                    defaultUa = settings.userAgentString
                                    setBackgroundColor(android.graphics.Color.TRANSPARENT)
                                    val cm = CookieManager.getInstance()
                                    cm.setAcceptCookie(true)
                                    cm.setAcceptThirdPartyCookies(this, true)
                                    settings.javaScriptEnabled = true
                                    settings.domStorageEnabled = true
                                    settings.loadsImagesAutomatically = true
                                    settings.cacheMode = WebSettings.LOAD_DEFAULT
                                    settings.useWideViewPort = true
                                    settings.loadWithOverviewMode = true
                                    settings.builtInZoomControls = true
                                    settings.displayZoomControls = false
                                    settings.javaScriptCanOpenWindowsAutomatically = true
                                    settings.setSupportMultipleWindows(false)
                                    settings.mixedContentMode = WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
                                    settings.userAgentString = DESKTOP_CHROME_UA
                                    webChromeClient = object : WebChromeClient() {
                                        override fun onProgressChanged(view: WebView?, newProgress: Int) {
                                            loadProgress = newProgress
                                        }
                                    }
                                    webViewClient = object : WebViewClient() {
                                        override fun shouldOverrideUrlLoading(
                                            view: WebView,
                                            request: WebResourceRequest,
                                        ): Boolean {
                                            val scheme = request.url.scheme?.lowercase().orEmpty()
                                            return scheme != "http" && scheme != "https"
                                        }

                                        override fun onPageFinished(view: WebView, url: String) {
                                            loadProgress = 100
                                            if (desktopMode && !captured) {
                                                view.postDelayed({
                                                    view.evaluateJavascript(OPEN_LOGIN_MODAL_JS, null)
                                                }, 450)
                                            }
                                            inspectCookies(force = false)
                                        }

                                        override fun onReceivedError(
                                            view: WebView,
                                            request: WebResourceRequest,
                                            error: WebResourceError,
                                        ) {
                                            if (request.isForMainFrame) {
                                                statusNotice = "网页加载失败 (${error.errorCode})：${error.description}"
                                            }
                                        }

                                        override fun onReceivedHttpError(
                                            view: WebView,
                                            request: WebResourceRequest,
                                            errorResponse: WebResourceResponse,
                                        ) {
                                            if (request.isForMainFrame && errorResponse.statusCode >= 400) {
                                                statusNotice = "网页返回 HTTP ${errorResponse.statusCode}，可尝试切换桌面/移动版"
                                            }
                                        }
                                    }
                                    loadUrl(NETEASE_DESKTOP_URL)
                                    webView = this
                                }
                            },
                            update = { if (webView !== it) webView = it },
                            onRelease = { view ->
                                view.stopLoading()
                                view.webChromeClient = null
                                view.webViewClient = WebViewClient()
                                view.destroy()
                                if (webView === view) webView = null
                            },
                        )
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Button(
                            onClick = { inspectCookies(force = true) },
                            colors = ButtonDefaults.buttonColors(containerColor = sc.highlight),
                            modifier = Modifier.weight(1f),
                        ) {
                            Text("已完成登录，同步状态")
                        }
                        TextButton(onClick = { showAdvancedImport = true }) {
                            Text("高级登录", color = sc.subText)
                        }
                        TextButton(onClick = onDismiss) {
                            Text("取消", color = sc.subText)
                        }
                    }
                } else {
                    Text(
                        text = "手动导入登录凭证（仅高级调试使用，已加密隐藏输入）：",
                        color = sc.text,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    OutlinedTextField(
                        value = credentialInput,
                        onValueChange = { credentialInput = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("手动凭证") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    Button(
                        onClick = { appViewModel.loginNeteaseCookie(credentialInput) },
                        enabled = credentialInput.isNotBlank(),
                        colors = ButtonDefaults.buttonColors(containerColor = sc.highlight),
                        modifier = Modifier.fillMaxWidth(),
                    ) { Text("验证并登录") }
                    TextButton(
                        onClick = { showAdvancedImport = false },
                        modifier = Modifier.align(Alignment.End),
                    ) { Text("返回网页登录", color = sc.highlight) }
                    Spacer(Modifier.weight(1f))
                }
            }
        }
    }
}
