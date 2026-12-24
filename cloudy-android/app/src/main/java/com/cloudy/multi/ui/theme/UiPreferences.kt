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
    val coverStyle: String = "square",
    val reduceFlowingLight: Boolean = false,
    val showSidebar: Boolean = true,
    val sidebarWidth: Int = 248,
    val sidebarShowBadges: Boolean = true,
    val sidebarShowLocalPlaylists: Boolean = true,
    val sidebarShowNeteasePlaylists: Boolean = true,
    val sidebarShowQQPlaylists: Boolean = true,
    val sidebarShowLXSources: Boolean = true,
    val sidebarShowAppearance: Boolean = true,
    val sidebarShowAbout: Boolean = true,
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
            coverStyle = prefs.getString("cover_style", "square") ?: "square",
            fluidBackground = prefs.getBoolean(KEY_FLUID_BG, true),
            reduceFlowingLight = prefs.getBoolean(KEY_REDUCE_FLOWING_LIGHT, false),
            showSidebar = prefs.getBoolean(KEY_SHOW_SIDEBAR, true),
            sidebarWidth = prefs.getInt(KEY_SIDEBAR_WIDTH, 248).coerceIn(180, 300),
            sidebarShowBadges = prefs.getBoolean(KEY_SIDEBAR_BADGES, true),
            sidebarShowLocalPlaylists = prefs.getBoolean(KEY_SIDEBAR_LOCAL, true),
            sidebarShowNeteasePlaylists = prefs.getBoolean(KEY_SIDEBAR_NETEASE, true),
            sidebarShowQQPlaylists = prefs.getBoolean(KEY_SIDEBAR_QQ, true),
            sidebarShowLXSources = prefs.getBoolean(KEY_SIDEBAR_LX, true),
            sidebarShowAppearance = prefs.getBoolean(KEY_SIDEBAR_APPEARANCE, true),
            sidebarShowAbout = prefs.getBoolean(KEY_SIDEBAR_ABOUT, true),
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

    fun setCoverStyle(style: String) {
        prefs.edit().putString("cover_style", style).apply()
        _state.update { it.copy(coverStyle = style) }
    }

    fun setFluidBackground(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_FLUID_BG, enabled).apply()
        _state.update { it.copy(fluidBackground = enabled) }
    }

    fun setReduceFlowingLight(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_REDUCE_FLOWING_LIGHT, enabled).apply()
        _state.update { it.copy(reduceFlowingLight = enabled) }
    }

    fun setShowSidebar(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SHOW_SIDEBAR, enabled).apply()
        _state.update { it.copy(showSidebar = enabled) }
    }

    fun setSidebarWidth(widthDp: Int) {
        val clamped = widthDp.coerceIn(180, 300)
        prefs.edit().putInt(KEY_SIDEBAR_WIDTH, clamped).apply()
        _state.update { it.copy(sidebarWidth = clamped) }
    }

    fun setSidebarShowBadges(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_BADGES, enabled).apply()
        _state.update { it.copy(sidebarShowBadges = enabled) }
    }

    fun setSidebarShowLocalPlaylists(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_LOCAL, enabled).apply()
        _state.update { it.copy(sidebarShowLocalPlaylists = enabled) }
    }

    fun setSidebarShowNeteasePlaylists(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_NETEASE, enabled).apply()
        _state.update { it.copy(sidebarShowNeteasePlaylists = enabled) }
    }

    fun setSidebarShowQQPlaylists(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_QQ, enabled).apply()
        _state.update { it.copy(sidebarShowQQPlaylists = enabled) }
    }

    fun setSidebarShowLXSources(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_LX, enabled).apply()
        _state.update { it.copy(sidebarShowLXSources = enabled) }
    }

    fun setSidebarShowAppearance(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_APPEARANCE, enabled).apply()
        _state.update { it.copy(sidebarShowAppearance = enabled) }
    }

    fun setSidebarShowAbout(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_SIDEBAR_ABOUT, enabled).apply()
        _state.update { it.copy(sidebarShowAbout = enabled) }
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
        const val KEY_REDUCE_FLOWING_LIGHT = "reduce_flowing_light"
        const val KEY_SHOW_SIDEBAR = "show_sidebar"
        const val KEY_SIDEBAR_WIDTH = "sidebar_width"
        const val KEY_SIDEBAR_BADGES = "sidebar_show_badges"
        const val KEY_SIDEBAR_LOCAL = "sidebar_show_local_playlists"
        const val KEY_SIDEBAR_NETEASE = "sidebar_show_netease_playlists"
        const val KEY_SIDEBAR_QQ = "sidebar_show_qq_playlists"
        const val KEY_SIDEBAR_LX = "sidebar_show_lx_sources"
        const val KEY_SIDEBAR_APPEARANCE = "sidebar_show_appearance"
        const val KEY_SIDEBAR_ABOUT = "sidebar_show_about"
        const val KEY_LYRIC_FONT_SIZE = "lyric_font_size"
        const val KEY_LYRIC_CENTER_ALIGN = "lyric_center_align"
        const val KEY_LYRIC_FONT_WEIGHT = "lyric_font_weight"
        const val KEY_LYRIC_BLUR = "lyric_blur_enabled"
        const val KEY_HIDE_LYRIC_CONTROLS = "hide_lyric_controls"
        const val KEY_KEEP_SCREEN_ON = "keep_screen_on"
        const val KEY_SEARCH_HISTORY = "search_history"
    }
}
