package com.cloudy.multi.ui.auth

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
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
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.cloudy.multi.ui.AppViewModel
import com.cloudy.multi.ui.theme.CloudyColors
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private val commonEmailDomains = listOf("163.com", "126.com", "qq.com", "gmail.com", "outlook.com")

private fun needsVerification(message: String): Boolean =
    message.contains("行为验证") ||
        message.contains("网络环境存在风险") ||
        message.contains("请切换其他登录方式") ||
        message.contains("8821") ||
        message.contains("-462")

@Composable
fun NeteaseLoginDialog(
    appViewModel: AppViewModel,
    onDismiss: () -> Unit,
) {
    val state by appViewModel.state.collectAsState()
    val sc = SaltTheme.colors
    val scope = rememberCoroutineScope()
    var smsMode by remember { mutableStateOf(true) }
    var phone by remember { mutableStateOf("") }
    var smsCode by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var cooldown by remember { mutableIntStateOf(0) }
    var smsSent by remember { mutableStateOf(false) }
    var account by remember { mutableStateOf("") }
    var emailDomain by remember { mutableStateOf<String?>(null) }
    var password by remember { mutableStateOf("") }
    var showPassword by remember { mutableStateOf(false) }
    var showCookieImport by remember { mutableStateOf(false) }
    var cookieInput by remember { mutableStateOf("") }
    var submitting by remember { mutableStateOf(false) }
    var errorText by remember { mutableStateOf<String?>(null) }
    var showVerify by remember { mutableStateOf(false) }

    fun errorMessage(error: Throwable?): String {
        val raw = error?.message?.takeIf { it.isNotBlank() } ?: "登录失败，请检查账号或密码"
        return raw.substringAfter(" · ", raw).ifBlank { raw }
    }

    fun handleFailure(error: Throwable) {
        val message = errorMessage(error)
        if (needsVerification(message)) {
            errorText = "需要行为验证码验证，请在验证窗口完成登录"
            showVerify = true
        } else {
            errorText = message
        }
    }

    LaunchedEffect(cooldown) {
        if (cooldown > 0) {
            delay(1000)
            cooldown -= 1
        }
    }

    LaunchedEffect(state.authStatus.neteaseSignedIn) {
        if (state.authStatus.neteaseSignedIn) {
            delay(450)
            onDismiss()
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
                .fillMaxWidth(0.92f)
                .widthIn(max = 480.dp),
            shape = RoundedCornerShape(22.dp),
            color = sc.popup,
            border = BorderStroke(0.5.dp, sc.stroke),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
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

                if (!showCookieImport) {
                    if (smsMode) {
                        Text(
                            text = "使用网易云绑定手机号接收短信验证码登录，无需密码。",
                            color = sc.subText,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        OutlinedTextField(
                            value = phone,
                            onValueChange = {
                                phone = it
                                errorText = null
                            },
                            modifier = Modifier.fillMaxWidth(),
                            label = { Text("手机号") },
                            placeholder = { Text("例如 13800000000 或 +8613800000000", fontSize = 13.sp) },
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone),
                            singleLine = true,
                        )
                        OutlinedTextField(
                            value = smsCode,
                            onValueChange = {
                                smsCode = it.filter { ch -> ch.isDigit() }
                                errorText = null
                            },
                            modifier = Modifier.fillMaxWidth(),
                            label = { Text("短信验证码") },
                            placeholder = { Text("请输入验证码", fontSize = 13.sp) },
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                            trailingIcon = {
                                TextButton(
                                    onClick = {
                                        if (sending || cooldown > 0) return@TextButton
                                        val value = phone.trim()
                                        if (value.isEmpty()) {
                                            errorText = "请输入手机号"
                                            return@TextButton
                                        }
                                        sending = true
                                        errorText = null
                                        scope.launch {
                                            val result = appViewModel.sendNeteaseCaptcha(value)
                                            sending = false
                                            result.onSuccess {
                                                smsSent = true
                                                cooldown = 60
                                            }.onFailure { handleFailure(it) }
                                        }
                                    },
                                    enabled = !sending && cooldown == 0 && phone.isNotBlank(),
                                ) {
                                    Text(
                                        text = when {
                                            sending -> "发送中…"
                                            cooldown > 0 -> "${cooldown}s"
                                            smsSent -> "重新获取"
                                            else -> "获取验证码"
                                        },
                                        color = if (sending || cooldown > 0 || phone.isBlank()) {
                                            sc.subText.copy(alpha = 0.5f)
                                        } else {
                                            sc.highlight
                                        },
                                        fontSize = 12.sp,
                                    )
                                }
                            },
                            singleLine = true,
                        )
                    } else {
                        Text(
                            text = "直接使用网易云手机号或邮箱账号密码登录，无需网页或扫码。",
                            color = sc.subText,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        OutlinedTextField(
                            value = account,
                            onValueChange = { value ->
                                account = value
                                if (value.contains("@")) emailDomain = null
                                errorText = null
                            },
                            modifier = Modifier.fillMaxWidth(),
                            label = { Text("手机号 / 邮箱") },
                            placeholder = {
                                Text(
                                    if (emailDomain != null) "输入邮箱用户名" else "例如 13800000000 或 name@163.com",
                                    fontSize = 13.sp,
                                )
                            },
                            trailingIcon = {
                                if (emailDomain != null && !account.contains("@")) {
                                    Text(
                                        text = "@$emailDomain",
                                        color = sc.subText,
                                        fontSize = 13.sp,
                                        modifier = Modifier.padding(end = 12.dp),
                                    )
                                }
                            },
                            singleLine = true,
                        )
                        Text(
                            text = "常用邮箱（点击补全后缀）",
                            color = sc.subText,
                            style = MaterialTheme.typography.labelMedium,
                        )
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            commonEmailDomains.forEach { domain ->
                                EmailDomainChip(
                                    label = "@$domain",
                                    selected = emailDomain == domain && !account.contains("@"),
                                    onClick = {
                                        account = account.substringBefore("@").trim()
                                        emailDomain = domain
                                        errorText = null
                                    },
                                )
                            }
                            EmailDomainChip(
                                label = "自定义邮箱",
                                selected = emailDomain == null && account.contains("@"),
                                onClick = {
                                    if (emailDomain != null && account.isNotBlank() && !account.contains("@")) {
                                        account = "${account.trim()}@$emailDomain"
                                    }
                                    emailDomain = null
                                    errorText = null
                                },
                            )
                        }
                        if (emailDomain != null && account.isNotBlank() && !account.contains("@")) {
                            Text(
                                text = "将使用 ${account.trim()}@$emailDomain 登录",
                                color = sc.subText,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        OutlinedTextField(
                            value = password,
                            onValueChange = {
                                password = it
                                errorText = null
                            },
                            modifier = Modifier.fillMaxWidth(),
                            label = { Text("密码") },
                            singleLine = true,
                            visualTransformation = if (showPassword) {
                                VisualTransformation.None
                            } else {
                                PasswordVisualTransformation()
                            },
                            trailingIcon = {
                                TextButton(onClick = { showPassword = !showPassword }) {
                                    Text(
                                        text = if (showPassword) "隐藏" else "显示",
                                        color = sc.subText,
                                        fontSize = 12.sp,
                                    )
                                }
                            },
                        )
                    }
                    errorText?.let { message ->
                        Text(
                            text = message,
                            color = CloudyColors.DangerRed,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    Button(
                        onClick = {
                            if (submitting) return@Button
                            if (smsMode) {
                                val value = phone.trim()
                                val code = smsCode.trim()
                                if (value.isEmpty()) {
                                    errorText = "请输入手机号"
                                    return@Button
                                }
                                if (code.isEmpty()) {
                                    errorText = "请输入验证码"
                                    return@Button
                                }
                                submitting = true
                                errorText = null
                                scope.launch {
                                    val result = appViewModel.loginNeteaseCaptcha(value, code)
                                    submitting = false
                                    result.onFailure { handleFailure(it) }
                                }
                            } else {
                                val fullAccount = if (emailDomain != null && account.isNotBlank() && !account.contains("@")) {
                                    "${account.trim()}@$emailDomain"
                                } else {
                                    account.trim()
                                }
                                submitting = true
                                errorText = null
                                scope.launch {
                                    val result = appViewModel.loginNeteasePassword(fullAccount, password)
                                    submitting = false
                                    result.onFailure { handleFailure(it) }
                                }
                            }
                        },
                        enabled = if (smsMode) {
                            !submitting && phone.isNotBlank() && smsCode.isNotBlank()
                        } else {
                            !submitting && account.isNotBlank() && password.isNotBlank()
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = sc.highlight),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(if (submitting) "登录中…" else "登录", color = sc.onHighlight)
                    }
                    Text(
                        text = if (smsMode) {
                            "验证码仅用于向网易云换取登录会话，不会保存在本地。"
                        } else {
                            "密码仅用于向网易云换取登录会话，不会保存在本地。"
                        },
                        color = sc.subText.copy(alpha = 0.72f),
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        TextButton(onClick = {
                            smsMode = !smsMode
                            errorText = null
                        }) {
                            Text(
                                text = if (smsMode) "使用账号密码登录" else "使用手机验证码登录",
                                color = sc.highlight,
                                fontSize = 12.sp,
                            )
                        }
                        TextButton(onClick = {
                            showCookieImport = true
                            errorText = null
                        }) {
                            Text("使用 Cookie 登录（备用）", color = sc.subText, fontSize = 12.sp)
                        }
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.End,
                    ) {
                        TextButton(onClick = {
                            showVerify = true
                            errorText = null
                        }) {
                            Text("打开验证窗口", color = sc.subText, fontSize = 12.sp)
                        }
                    }
                } else {
                    Text(
                        text = "手动导入登录凭证（备用方式，非网页登录）：",
                        color = sc.text,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    OutlinedTextField(
                        value = cookieInput,
                        onValueChange = {
                            cookieInput = it
                            errorText = null
                        },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("Cookie 或 MUSIC_U") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                    )
                    errorText?.let { message ->
                        Text(
                            text = message,
                            color = CloudyColors.DangerRed,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    Button(
                        onClick = {
                            if (submitting) return@Button
                            submitting = true
                            errorText = null
                            scope.launch {
                                val result = appViewModel.loginNeteaseCookie(cookieInput)
                                submitting = false
                                result.onFailure { errorText = errorMessage(it) }
                            }
                        },
                        enabled = !submitting && cookieInput.isNotBlank(),
                        colors = ButtonDefaults.buttonColors(containerColor = sc.highlight),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(if (submitting) "验证中…" else "验证并登录", color = sc.onHighlight)
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.End,
                    ) {
                        TextButton(onClick = {
                            showCookieImport = false
                            errorText = null
                        }) {
                            Text("返回账号登录", color = sc.highlight)
                        }
                    }
                }
                Spacer(Modifier.padding(2.dp))
            }
        }
    }

    if (showVerify) {
        NeteaseVerifyWebView(
            appViewModel = appViewModel,
            onDismiss = { showVerify = false },
        )
    }
}

@Composable
private fun EmailDomainChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val sc = SaltTheme.colors
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        color = if (selected) sc.highlight else Color.Transparent,
        border = BorderStroke(0.5.dp, if (selected) sc.highlight else sc.stroke),
    ) {
        Text(
            text = label,
            color = if (selected) sc.onHighlight else sc.subText,
            style = MaterialTheme.typography.labelMedium,
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
        )
    }
}
