package com.cloudy.multi.ui.theme

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import com.moriafly.salt.ui.SaltDynamicColors
import com.moriafly.salt.ui.SaltTheme
import com.moriafly.salt.ui.darkSaltColors
import com.moriafly.salt.ui.lightSaltColors
import com.moriafly.salt.ui.saltConfigs

@Immutable
data class CloudyExtendedColors(
    val background: Color,
    val card: Color,
    val capsule: Color,
    val outline: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textTertiary: Color,
    val coral: Color,
    val vipGold: Color,
    val smoothGreen: Color,
    val danger: Color,
    val isDark: Boolean,
)

val CloudyDarkExtendedColors = CloudyExtendedColors(
    background = CloudyColors.Dark.Background,
    card = CloudyColors.Dark.Surface,
    capsule = CloudyColors.Dark.Capsule,
    outline = CloudyColors.Dark.Outline,
    textPrimary = CloudyColors.Dark.TextPrimary,
    textSecondary = CloudyColors.Dark.TextSecondary,
    textTertiary = CloudyColors.Dark.TextTertiary,
    coral = CloudyColors.CoralRed,
    vipGold = CloudyColors.VipGold,
    smoothGreen = CloudyColors.SmoothGreen,
    danger = CloudyColors.DangerRed,
    isDark = true,
)

val CloudyLightExtendedColors = CloudyExtendedColors(
    background = CloudyColors.Light.Background,
    card = CloudyColors.Light.Surface,
    capsule = CloudyColors.Light.Capsule,
    outline = CloudyColors.Light.Outline,
    textPrimary = CloudyColors.Light.TextPrimary,
    textSecondary = CloudyColors.Light.TextSecondary,
    textTertiary = CloudyColors.Light.TextTertiary,
    coral = CloudyColors.CoralRed,
    vipGold = CloudyColors.VipGold,
    smoothGreen = CloudyColors.SmoothGreen,
    danger = CloudyColors.DangerRed,
    isDark = false,
)

private val CloudyTypography = Typography(
    headlineMedium = TextStyle(fontSize = 28.sp, lineHeight = 36.sp, letterSpacing = (-0.5).sp, fontWeight = FontWeight.Bold),
    headlineSmall = TextStyle(fontSize = 22.sp, lineHeight = 29.sp, letterSpacing = (-0.3).sp, fontWeight = FontWeight.Bold),
    titleMedium = TextStyle(fontSize = 17.sp, lineHeight = 24.sp, fontWeight = FontWeight.SemiBold),
    titleSmall = TextStyle(fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold),
    bodyMedium = TextStyle(fontSize = 14.sp, lineHeight = 20.sp),
    labelMedium = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Medium),
)

val LocalCloudyColors = staticCompositionLocalOf { CloudyDarkExtendedColors }

object CloudyTheme {
    val colors: CloudyExtendedColors
        @Composable
        get() = LocalCloudyColors.current
}

@Composable
fun CloudyTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    accentColor: Color = CloudyColors.SaltBlue,
    content: @Composable () -> Unit,
) {
    val targetBase = if (darkTheme) {
        darkSaltColors(
            highlight = accentColor,
            background = Color(0xFF000000),
            subBackground = Color(0xFF161618),
            popup = Color(0xFF1C1C20),
            stroke = Color(0xFF28282C),
        )
    } else {
        lightSaltColors(highlight = accentColor)
    }

    val animSpec = tween<Color>(durationMillis = 280)
    val animHighlight by animateColorAsState(targetBase.highlight, animSpec, label = "saltHighlight")
    val animText by animateColorAsState(targetBase.text, animSpec, label = "saltText")
    val animSubText by animateColorAsState(targetBase.subText, animSpec, label = "saltSubText")
    val animBackground by animateColorAsState(targetBase.background, animSpec, label = "saltBackground")
    val animSubBackground by animateColorAsState(targetBase.subBackground, animSpec, label = "saltSubBackground")
    val animPopup by animateColorAsState(targetBase.popup, animSpec, label = "saltPopup")
    val animStroke by animateColorAsState(targetBase.stroke, animSpec, label = "saltStroke")
    val animOnHighlight by animateColorAsState(targetBase.onHighlight, animSpec, label = "saltOnHighlight")

    val animatedSaltColors = if (darkTheme) {
        darkSaltColors(
            highlight = animHighlight,
            text = animText,
            subText = animSubText,
            background = animBackground,
            subBackground = animSubBackground,
            popup = animPopup,
            stroke = animStroke,
            onHighlight = animOnHighlight,
        )
    } else {
        lightSaltColors(
            highlight = animHighlight,
            text = animText,
            subText = animSubText,
            background = animBackground,
            subBackground = animSubBackground,
            popup = animPopup,
            stroke = animStroke,
            onHighlight = animOnHighlight,
        )
    }

    val saltColors = SaltDynamicColors(
        light = animatedSaltColors,
        dark = animatedSaltColors,
    )

    SaltTheme(
        configs = saltConfigs(isDarkTheme = darkTheme),
        dynamicColors = saltColors,
    ) {
        val sc = SaltTheme.colors
        val extended = CloudyExtendedColors(
            background = sc.background,
            card = sc.subBackground,
            capsule = if (darkTheme) Color(0xFF26262C) else Color(0xFFEAEAEF),
            outline = sc.stroke,
            textPrimary = sc.text,
            textSecondary = sc.subText,
            textTertiary = sc.subText.copy(alpha = 0.72f),
            coral = sc.highlight,
            vipGold = CloudyColors.VipGold,
            smoothGreen = CloudyColors.SmoothGreen,
            danger = CloudyColors.DangerRed,
            isDark = darkTheme,
        )
        val colorScheme = if (darkTheme) {
            darkColorScheme(
                primary = sc.highlight,
                onPrimary = sc.onHighlight,
                primaryContainer = extended.capsule,
                onPrimaryContainer = sc.text,
                secondary = CloudyColors.VipGold,
                onSecondary = Color(0xFF1A1408),
                tertiary = CloudyColors.SmoothGreen,
                onTertiary = Color.White,
                error = CloudyColors.DangerRed,
                onError = Color.White,
                background = sc.background,
                onBackground = sc.text,
                surface = sc.subBackground,
                onSurface = sc.text,
                surfaceVariant = extended.capsule,
                onSurfaceVariant = sc.subText,
                outline = sc.stroke,
                outlineVariant = sc.stroke,
            )
        } else {
            lightColorScheme(
                primary = sc.highlight,
                onPrimary = sc.onHighlight,
                primaryContainer = extended.capsule,
                onPrimaryContainer = sc.text,
                secondary = CloudyColors.VipGold,
                onSecondary = Color.White,
                tertiary = CloudyColors.SmoothGreen,
                onTertiary = Color.White,
                error = CloudyColors.DangerRed,
                onError = Color.White,
                background = sc.background,
                onBackground = sc.text,
                surface = sc.subBackground,
                onSurface = sc.text,
                surfaceVariant = extended.capsule,
                onSurfaceVariant = sc.subText,
                outline = sc.stroke,
                outlineVariant = sc.stroke,
            )
        }

        CompositionLocalProvider(LocalCloudyColors provides extended) {
            MaterialTheme(
                colorScheme = colorScheme,
                typography = CloudyTypography,
                content = content,
            )
        }
    }
}
