package com.cloudy.multi.ui.theme

import android.content.Context
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

@Immutable
data class AccentOption(
    val key: String,
    val label: String,
    val color: Color,
)

val SaltAccentOptions: List<AccentOption> = listOf(
    AccentOption("salt_blue", "椒盐蓝", Color(0xFF3E8BF5)),
    AccentOption("coral", "珊瑚红", Color(0xFFFA3E58)),
    AccentOption("mint", "薄荷绿", Color(0xFF2EB872)),
    AccentOption("violet", "星云紫", Color(0xFF7B61FF)),
    AccentOption("amber", "琥珀金", Color(0xFFE59524)),
)

val ThemeModeOptions: List<Pair<String, String>> = listOf(
    "system" to "跟随系统",
    "light" to "浅色模式",
    "dark" to "深色模式",
)

@Immutable
data class UiAppearanceState(
    val themeMode: String = "system",
    val accentKey: String = "salt_blue",
    val fluidBackground: Boolean = true,
    val lyricFontSize: Int = 27,
    val lyricCenterAlign: Boolean = false,
    val lyricFontWeight: Int = 800,
    val lyricBlurEnabled: Boolean = true,
    val hideLyricControls: Boolean = false,
    val keepScreenOn: Boolean = false,
    val searchHistory: List<String> = emptyList(),
) {
    val accentColor: Color
        get() = SaltAccentOptions.firstOrNull { it.key == accentKey }?.color
            ?: SaltAccentOptions.first().color

    val accentLabel: String
        get() = SaltAccentOptions.firstOrNull { it.key == accentKey }?.label
            ?: SaltAccentOptions.first().label

    val themeModeLabel: String
        get() = ThemeModeOptions.firstOrNull { it.first == themeMode }?.second
            ?: "跟随系统"
}

class UiPreferences(context: Context) {
    private val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    private val _state = MutableStateFlow(
        UiAppearanceState(
            themeMode = prefs.getString(KEY_THEME_MODE, "system") ?: "system",
            accentKey = prefs.getString(KEY_ACCENT_KEY, "salt_blue") ?: "salt_blue",
            fluidBackground = prefs.getBoolean(KEY_FLUID_BG, true),
            lyricFontSize = prefs.getInt(KEY_LYRIC_FONT_SIZE, 27).coerceIn(20, 34),
            lyricCenterAlign = prefs.getBoolean(KEY_LYRIC_CENTER_ALIGN, false),
            lyricFontWeight = prefs.getInt(KEY_LYRIC_FONT_WEIGHT, 800).coerceIn(400, 900),
            lyricBlurEnabled = prefs.getBoolean(KEY_LYRIC_BLUR, true),
            hideLyricControls = prefs.getBoolean(KEY_HIDE_LYRIC_CONTROLS, false),
            keepScreenOn = prefs.getBoolean(KEY_KEEP_SCREEN_ON, false),
            searchHistory = decodeHistory(prefs.getString(KEY_SEARCH_HISTORY, "").orEmpty()),
        ),
    )
    val state: StateFlow<UiAppearanceState> = _state.asStateFlow()

    fun setThemeMode(mode: String) {
        val valid = ThemeModeOptions.any { it.first == mode }
        val resolved = if (valid) mode else "system"
        prefs.edit().putString(KEY_THEME_MODE, resolved).apply()
        _state.update { it.copy(themeMode = resolved) }
    }

    fun toggleQuickLightDark(currentlyDark: Boolean) {
        setThemeMode(if (currentlyDark) "light" else "dark")
    }

    fun setAccentKey(key: String) {
        val valid = SaltAccentOptions.any { it.key == key }
        val resolved = if (valid) key else "salt_blue"
        prefs.edit().putString(KEY_ACCENT_KEY, resolved).apply()
        _state.update { it.copy(accentKey = resolved) }
    }

    fun setFluidBackground(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_FLUID_BG, enabled).apply()
        _state.update { it.copy(fluidBackground = enabled) }
    }

    fun setLyricFontSize(sizeSp: Int) {
        val clamped = sizeSp.coerceIn(20, 34)
        prefs.edit().putInt(KEY_LYRIC_FONT_SIZE, clamped).apply()
        _state.update { it.copy(lyricFontSize = clamped) }
    }

    fun setLyricCenterAlign(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_LYRIC_CENTER_ALIGN, enabled).apply()
        _state.update { it.copy(lyricCenterAlign = enabled) }
    }

    fun setLyricFontWeight(weight: Int) {
        val clamped = ((weight + 50) / 100 * 100).coerceIn(400, 900)
        prefs.edit().putInt(KEY_LYRIC_FONT_WEIGHT, clamped).apply()
        _state.update { it.copy(lyricFontWeight = clamped) }
    }

    fun setLyricBlurEnabled(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_LYRIC_BLUR, enabled).apply()
        _state.update { it.copy(lyricBlurEnabled = enabled) }
    }

    fun setHideLyricControls(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_HIDE_LYRIC_CONTROLS, enabled).apply()
        _state.update { it.copy(hideLyricControls = enabled) }
    }

    fun setKeepScreenOn(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_KEEP_SCREEN_ON, enabled).apply()
        _state.update { it.copy(keepScreenOn = enabled) }
    }

    fun addSearchHistory(query: String) {
        val clean = query.trim().replace('\n', ' ')
        if (clean.isEmpty()) return
        val next = (listOf(clean) + _state.value.searchHistory.filterNot { it.equals(clean, ignoreCase = false) })
            .take(MAX_HISTORY)
        prefs.edit().putString(KEY_SEARCH_HISTORY, next.joinToString("\n")).apply()
        _state.update { it.copy(searchHistory = next) }
    }

    fun removeSearchHistory(query: String) {
        val next = _state.value.searchHistory.filterNot { it == query }
        prefs.edit().putString(KEY_SEARCH_HISTORY, next.joinToString("\n")).apply()
        _state.update { it.copy(searchHistory = next) }
    }

    fun clearSearchHistory() {
        prefs.edit().remove(KEY_SEARCH_HISTORY).apply()
        _state.update { it.copy(searchHistory = emptyList()) }
    }

    private fun decodeHistory(raw: String): List<String> = raw
        .split('\n')
        .map { it.trim() }
        .filter { it.isNotEmpty() }
        .distinct()
        .take(MAX_HISTORY)

    private companion object {
        const val MAX_HISTORY = 16
        const val PREFS_NAME = "cloudy_ui_prefs"
        const val KEY_THEME_MODE = "theme_mode"
        const val KEY_ACCENT_KEY = "accent_key"
        const val KEY_FLUID_BG = "fluid_background"
        const val KEY_LYRIC_FONT_SIZE = "lyric_font_size"
        const val KEY_LYRIC_CENTER_ALIGN = "lyric_center_align"
        const val KEY_LYRIC_FONT_WEIGHT = "lyric_font_weight"
        const val KEY_LYRIC_BLUR = "lyric_blur_enabled"
        const val KEY_HIDE_LYRIC_CONTROLS = "hide_lyric_controls"
        const val KEY_KEEP_SCREEN_ON = "keep_screen_on"
        const val KEY_SEARCH_HISTORY = "search_history"
    }
}
