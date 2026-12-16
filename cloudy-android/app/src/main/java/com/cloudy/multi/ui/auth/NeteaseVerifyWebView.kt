package com.cloudy.multi.ui.auth

import android.annotation.SuppressLint
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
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
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.cloudy.multi.ui.AppViewModel
import com.cloudy.multi.ui.theme.CloudyColors
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val NETEASE_LOGIN_URL = "https://music.163.com/login"
private const val NETEASE_COOKIE_URL = "https://music.163.com/"
private const val DESKTOP_UA =
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

@SuppressLint("SetJavaScriptEnabled")
@Composable
fun NeteaseVerifyWebView(
    appViewModel: AppViewModel,
    onDismiss: () -> Unit,
) {
    val sc = SaltTheme.colors
    val scope = rememberCoroutineScope()
    var webView by remember { mutableStateOf<WebView?>(null) }
    var loadProgress by remember { mutableIntStateOf(0) }
    var captured by remember { mutableStateOf(false) }
    var syncing by remember { mutableStateOf(false) }
    var statusNotice by remember { mutableStateOf("请在官方页面完成行为验证并登录（默认显示扫码时点击「选择其他登录模式」→「手机号登录 / 密码登录」），成功后自动同步。") }
    var errorText by remember { mutableStateOf<String?>(null) }

    fun inspectCookies() {
        if (captured || syncing) return
        val cm = CookieManager.getInstance()
        cm.flush()
        val cookie = cm.getCookie(NETEASE_COOKIE_URL).orEmpty()
        val hasSession = cookie.split(';').any { part ->
            val trimmed = part.trim()
            trimmed.startsWith("MUSIC_U=") && trimmed.substringAfter("=").isNotBlank()
        }
        if (!hasSession) return
        captured = true
        syncing = true
        errorText = null
        statusNotice = "检测到登录会话，正在同步…"
        scope.launch {
            val result = appViewModel.loginNeteaseCookie(cookie)
            syncing = false
            result.onSuccess {
                statusNotice = "登录成功"
                onDismiss()
            }.onFailure { error ->
                captured = false
                val raw = error.message?.takeIf { it.isNotBlank() } ?: "同步登录状态失败"
                errorText = raw.substringAfter(" · ", raw)
                statusNotice = "登录会话同步失败，可刷新页面重试。"
            }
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
                .fillMaxHeight(0.90f),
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
                        text = "网易云音乐验证",
                        color = sc.text,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Row {
                        TextButton(onClick = { webView?.reload() }) {
                            Text("刷新", color = sc.text)
                        }
                        TextButton(onClick = onDismiss) {
                            Text("取消", color = sc.subText)
                        }
                    }
                }
                Text(
                    text = statusNotice,
                    color = sc.subText,
                    style = MaterialTheme.typography.bodySmall,
                )
                errorText?.let { message ->
                    Text(
                        text = message,
                        color = CloudyColors.DangerRed,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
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
                                setBackgroundColor(android.graphics.Color.TRANSPARENT)
                                val cm = CookieManager.getInstance()
                                cm.setAcceptCookie(true)
                                cm.setAcceptThirdPartyCookies(this, true)
                                settings.userAgentString = DESKTOP_UA
                                settings.javaScriptEnabled = true
                                settings.domStorageEnabled = true
                                settings.loadsImagesAutomatically = true
                                settings.mixedContentMode = WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
                                settings.useWideViewPort = true
                                settings.loadWithOverviewMode = true
                                settings.setSupportZoom(true)
                                settings.builtInZoomControls = true
                                settings.displayZoomControls = false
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
                                        inspectCookies()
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
                                }
                                loadUrl(NETEASE_LOGIN_URL)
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
            }
        }
    }

    LaunchedEffect(webView) {
        while (webView != null) {
            inspectCookies()
            delay(700)
        }
    }
}
