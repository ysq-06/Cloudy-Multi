@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    com.moriafly.salt.ui.UnstableSaltUiApi::class,
)
package com.cloudy.multi.ui

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.PowerManager
import androidx.compose.runtime.DisposableEffect
import com.cloudy.multi.ui.components.RecentTracksSheet
import com.cloudy.multi.ui.components.PlaylistPickerSheet
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.ExitToApp
import androidx.compose.material.icons.automirrored.rounded.QueueMusic
import androidx.compose.material.icons.rounded.DarkMode
import androidx.compose.material.icons.rounded.Explore
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.LibraryMusic
import androidx.compose.material.icons.rounded.LightMode
import androidx.compose.material.icons.rounded.Menu
import androidx.compose.material.icons.rounded.Palette
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.Player
import com.cloudy.multi.data.Playlist
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.auth.NeteaseLoginDialog
import com.cloudy.multi.ui.auth.QQLoginWebView
import com.cloudy.multi.ui.components.CommentsSheet
import com.cloudy.multi.ui.components.MiniPlayerBar
import com.cloudy.multi.ui.components.NowPlayingOverlayContent
import com.cloudy.multi.ui.components.NowPlayingQueueDialog
import com.cloudy.multi.ui.screens.AboutScreen
import com.cloudy.multi.ui.screens.AppearanceScreen
import com.cloudy.multi.ui.screens.ArtistDetailScreen
import com.cloudy.multi.ui.screens.HomeScreen
import com.cloudy.multi.ui.screens.LXSourcesScreen
import com.cloudy.multi.ui.screens.LibraryScreen
import com.cloudy.multi.ui.screens.PlaylistDetailScreen
import com.cloudy.multi.ui.screens.SearchScreen
import com.cloudy.multi.ui.screens.SettingsScreen
import com.cloudy.multi.ui.theme.CloudyTheme
import com.cloudy.multi.ui.theme.UiAppearanceState
import com.cloudy.multi.ui.theme.UiPreferences
import com.moriafly.salt.ui.ItemDivider
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.launch

private data class ScreenRoute(
    val openDetail: Boolean,
    val openArtist: Boolean,
    val showSearch: Boolean,
    val tab: CloudyTab,
    val playlistId: Long?,
    val artistId: Long?,
)

private enum class CloudyTab(val label: String, val icon: ImageVector, val tint: Color) {
    Home("发现", Icons.Rounded.Explore, Color(0xFF30C86B)),
    Library("歌单", Icons.Rounded.LibraryMusic, Color(0xFFE9A825)),
    LXSources("音源设置", Icons.Rounded.Tune, Color(0xFF7B61FF)),
    Appearance("个性化", Icons.Rounded.Palette, Color(0xFFF0A030)),
    Settings("设置", Icons.Rounded.Settings, Color(0xFF2EB872)),
    About("关于", Icons.Rounded.Info, Color(0xFF3E8BF5)),
}

@Composable
fun CloudyApp(
    appViewModel: AppViewModel,
    playerViewModel: PlayerViewModel,
    uiPreferences: UiPreferences,
    onReturnToDesktop: () -> Unit,
    onExitApp: () -> Unit,
    openLXTabNonce: Int = 0,
) {
    val state by appViewModel.state.collectAsStateWithLifecycle()
    val playerState by playerViewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(state.settings, state.lxEntries, state.authStatus) {
        playerViewModel.updateRouting(state.settings.crossSourceFallback)
    }
    val appearance by uiPreferences.state.collectAsStateWithLifecycle()
    val colors = CloudyTheme.colors
    val sc = SaltTheme.colors
    val snackbarHostState = remember { SnackbarHostState() }
    val drawerState = rememberDrawerState(DrawerValue.Closed)
    val scope = rememberCoroutineScope()
    val context = LocalContext.current

    var selectedTab by remember { mutableStateOf(CloudyTab.Home) }
    var showSearch by remember { mutableStateOf(false) }
    var showNowPlaying by remember { mutableStateOf(false) }
    var showRecent by remember { mutableStateOf(false) }
    var adding by remember { mutableStateOf<Track?>(null) }
    val power = remember(context) { context.getSystemService(PowerManager::class.java) }
    var saving by remember { mutableStateOf(power.isPowerSaveMode) }
    DisposableEffect(context) {
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(ctx: Context, intent: Intent) { saving = power.isPowerSaveMode }
        }
        context.registerReceiver(receiver, IntentFilter(PowerManager.ACTION_POWER_SAVE_MODE_CHANGED))
        onDispose { context.unregisterReceiver(receiver) }
    }
    var showQueueFromMini by remember { mutableStateOf(false) }
    var showNeteaseLogin by remember { mutableStateOf(false) }
    var showQQLogin by remember { mutableStateOf(false) }
    var showDetail by remember { mutableStateOf(false) }
    var openedPlaylistId by remember { mutableStateOf<Long?>(null) }
    var showArtistDetail by remember { mutableStateOf(false) }
    var openedArtistId by remember { mutableStateOf<Long?>(null) }
    var lastBackPressMs by remember { mutableLongStateOf(0L) }

    LaunchedEffect(Unit) {
        appViewModel.messages.collect { message ->
            if (showNowPlaying) android.widget.Toast.makeText(context, message.text, android.widget.Toast.LENGTH_SHORT).show()
            else snackbarHostState.showSnackbar(message.text)
        }
    }
    LaunchedEffect(playerState.toastMessage) {
        playerState.toastMessage?.let {
            if (showNowPlaying) android.widget.Toast.makeText(context, it, android.widget.Toast.LENGTH_SHORT).show()
            else snackbarHostState.showSnackbar(it)
        }
    }
    LaunchedEffect(openLXTabNonce) {
        if (openLXTabNonce > 0) {
            selectedTab = CloudyTab.LXSources
            showSearch = false
            showDetail = false
            showNowPlaying = false
        }
    }

    val openDetail = showDetail

    fun playTracks(tracks: List<Track>, index: Int) {
        if (tracks.isEmpty()) return
        playerViewModel.playQueue(tracks, index.coerceIn(tracks.indices))
    }

    fun openPlaylist(id: Long) {
        openedPlaylistId = id
        showSearch = false
        showArtistDetail = false
        showDetail = true
        appViewModel.openPlaylist(id)
    }

    fun openArtistPage(id: Long) {
        openedArtistId = id
        showDetail = false
        showSearch = false
        showArtistDetail = true
        appViewModel.openArtist(id)
    }

    fun selectTab(tab: CloudyTab) {
        selectedTab = tab
        showSearch = false
        showDetail = false
        showArtistDetail = false
    }

    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .background(sc.background),
    ) {
        val isWide = maxWidth >= 720.dp

        val mainScaffold: @Composable () -> Unit = {
            Scaffold(
                modifier = Modifier.fillMaxSize(),
                containerColor = sc.background,
                snackbarHost = {
                    SnackbarHost(snackbarHostState) { data ->
                        Snackbar(
                            snackbarData = data,
                            shape = RoundedCornerShape(14.dp),
                            containerColor = if (colors.isDark) Color(0xFF23232E) else Color(0xFF1E1E24),
                            contentColor = Color.White,
                            actionColor = sc.highlight,
                        )
                    }
                },
            ) { padding ->
                Row(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(padding),
                ) {
                    if (isWide && appearance.showSidebar) {
                        SaltTwoCardSidebar(
                            selectedTab = selectedTab,
                            openDetail = openDetail || showArtistDetail,
                            showSearch = showSearch,
                            openedPlaylistId = openedPlaylistId,
                            localPlaylists = state.localPlaylists,
                            qqPlaylists = state.qqPlaylists,
                            neteasePlaylists = state.neteasePlaylists,
                            isDark = colors.isDark,
                            hasCurrentTrack = playerState.currentTrack != null,
                            showBadges = appearance.sidebarShowBadges,
                            showLocalPlaylists = appearance.sidebarShowLocalPlaylists,
                            showNeteasePlaylists = appearance.sidebarShowNeteasePlaylists,
                            showQQPlaylists = appearance.sidebarShowQQPlaylists,
                            showLXSources = appearance.sidebarShowLXSources,
                            showAppearance = appearance.sidebarShowAppearance,
                            showAbout = appearance.sidebarShowAbout,
                            onSelectTab = ::selectTab,
                            onOpenPlaylist = ::openPlaylist,
                            onReturnToDesktop = onReturnToDesktop,
                            onExitApp = onExitApp,
                            onToggleTheme = { uiPreferences.toggleQuickLightDark(colors.isDark) },
                            onOpenNowPlayingOrSettings = {
                                if (playerState.currentTrack != null) {
                                    showNowPlaying = true
                                } else {
                                    selectTab(CloudyTab.Settings)
                                }
                            },
                            modifier = Modifier
                                .width(appearance.sidebarWidth.dp)
                                .fillMaxHeight(),
                        )
                    }

                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    ) {
                        Column(modifier = Modifier.fillMaxSize()) {
                            if ((!isWide || !appearance.showSidebar || showSearch) && !openDetail && !showArtistDetail) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 12.dp, vertical = 2.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Surface(
                                        shape = CircleShape,
                                        color = sc.subBackground,
                                        border = BorderStroke(0.5.dp, sc.stroke),
                                        modifier = Modifier.size(34.dp),
                                        onClick = {
                                            when {
                                                showSearch -> showSearch = false
                                                isWide && !appearance.showSidebar -> uiPreferences.setShowSidebar(true)
                                                else -> scope.launch { drawerState.open() }
                                            }
                                        },
                                    ) {
                                        Box(contentAlignment = Alignment.Center) {
                                            Icon(
                                                imageVector = if (showSearch) Icons.AutoMirrored.Rounded.ArrowBack else Icons.Rounded.Menu,
                                                contentDescription = when {
                                                    showSearch -> "返回"
                                                    isWide && !appearance.showSidebar -> "展开侧边栏"
                                                    else -> "打开菜单"
                                                },
                                                tint = sc.text,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        }
                                    }
                                    Spacer(Modifier.width(10.dp))
                                    Text(
                                        text = if (showSearch) "搜索" else selectedTab.label,
                                        color = sc.text,
                                        style = MaterialTheme.typography.titleMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                            }

                            Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
                                MainScreenContent(
                                    openDetail = openDetail,
                                    openArtist = showArtistDetail,
                                    showSearch = showSearch,
                                    selectedTab = selectedTab,
                                    openedPlaylistId = openedPlaylistId,
                                    openedArtistId = openedArtistId,
                                    state = state,
                                    playerState = playerState,
                                    appearance = appearance,
                                    appViewModel = appViewModel,
                                    uiPreferences = uiPreferences,
                                    isDark = colors.isDark,
                                    onBackFromDetail = { showDetail = false },
                                    onBackFromArtist = { showArtistDetail = false },
                                    onOpenPlaylist = ::openPlaylist,
                                    onOpenArtist = ::openArtistPage,
                                    onOpenSearch = {
                                        showDetail = false
                                        showArtistDetail = false
                                        showSearch = true
                                    },
                                    onPlayTracks = ::playTracks,
                                    onOpenRecent = { showRecent = true },
                                    onSwitchCurrentSource = playerViewModel::switchTrackSource,
                                    onSelectTab = ::selectTab,
                                    onOpenNeteaseLogin = { showNeteaseLogin = true },
                                    onOpenQQLogin = { showQQLogin = true },
                                )
                            }
                        }

                        Box(
                            modifier = Modifier
                                .align(Alignment.BottomCenter)
                                .navigationBarsPadding()
                                .padding(horizontal = if (isWide) 24.dp else 14.dp, vertical = 12.dp),
                        ) {
                            androidx.compose.animation.AnimatedVisibility(
                                visible = playerState.currentTrack != null,
                                enter = slideInVertically(tween(280, easing = FastOutSlowInEasing)) { it } + fadeIn(tween(220)),
                                exit = slideOutVertically(tween(220)) { it } + fadeOut(tween(180)),
                            ) {
                                MiniPlayerBar(
                                    playerState = playerState,
                                    positionMsFlow = playerViewModel.positionMs,
                                    onTogglePlay = playerViewModel::togglePlayPause,
                                    onNext = playerViewModel::next,
                                    onOpen = { showNowPlaying = true },
                                    onOpenQueue = { showQueueFromMini = true },
                                )
                            }
                        }
                    }
                }
            }
        }

        if (isWide) {
            mainScaffold()
        } else {
            ModalNavigationDrawer(
                drawerState = drawerState,
                gesturesEnabled = !showNowPlaying,
                drawerContent = {
                    ModalDrawerSheet(
                        drawerContainerColor = sc.background,
                        modifier = Modifier.width((appearance.sidebarWidth + 28).coerceIn(208, 340).dp),
                    ) {
                        SaltTwoCardSidebar(
                            selectedTab = selectedTab,
                            openDetail = openDetail,
                            showSearch = showSearch,
                            openedPlaylistId = openedPlaylistId,
                            localPlaylists = state.localPlaylists,
                            qqPlaylists = state.qqPlaylists,
                            neteasePlaylists = state.neteasePlaylists,
                            isDark = colors.isDark,
                            hasCurrentTrack = playerState.currentTrack != null,
                            showBadges = appearance.sidebarShowBadges,
                            showLocalPlaylists = appearance.sidebarShowLocalPlaylists,
                            showNeteasePlaylists = appearance.sidebarShowNeteasePlaylists,
                            showQQPlaylists = appearance.sidebarShowQQPlaylists,
                            showLXSources = appearance.sidebarShowLXSources,
                            showAppearance = appearance.sidebarShowAppearance,
                            showAbout = appearance.sidebarShowAbout,
                            onSelectTab = { tab ->
                                selectTab(tab)
                                scope.launch { drawerState.close() }
                            },
                            onOpenPlaylist = { id ->
                                openPlaylist(id)
                                scope.launch { drawerState.close() }
                            },
                            onReturnToDesktop = {
                                scope.launch { drawerState.close() }
                                onReturnToDesktop()
                            },
                            onExitApp = onExitApp,
                            onToggleTheme = { uiPreferences.toggleQuickLightDark(colors.isDark) },
                            onOpenNowPlayingOrSettings = {
                                scope.launch { drawerState.close() }
                                if (playerState.currentTrack != null) {
                                    showNowPlaying = true
                                } else {
                                    selectTab(CloudyTab.Settings)
                                }
                            },
                            modifier = Modifier
                                .fillMaxSize()
                                .statusBarsPadding()
                                .navigationBarsPadding(),
                        )
                    }
                },
                content = mainScaffold,
            )
        }
        BackHandler(enabled = showNeteaseLogin) {
            showNeteaseLogin = false
        }
        BackHandler(enabled = showQQLogin) {
            showQQLogin = false
        }
        BackHandler(enabled = showNowPlaying && !showNeteaseLogin && !showQQLogin) {
            showNowPlaying = false
        }
        BackHandler(enabled = !showNowPlaying && !showNeteaseLogin && !showQQLogin) {
            when {
                drawerState.isOpen -> scope.launch { drawerState.close() }
                showArtistDetail -> showArtistDetail = false
                showSearch -> showSearch = false
                openDetail -> showDetail = false
                selectedTab != CloudyTab.Home -> selectedTab = CloudyTab.Home
                else -> {
                    val now = System.currentTimeMillis()
                    if (now - lastBackPressMs <= 2000L) {
                        (context as? Activity)?.finish()
                    } else {
                        lastBackPressMs = now
                        scope.launch { snackbarHostState.showSnackbar("再按一次返回退出应用") }
                    }
                }
            }
        }

        AnimatedVisibility(
            visible = showNowPlaying,
            enter = slideInVertically(tween(340, easing = FastOutSlowInEasing)) { it } + fadeIn(tween(220)),
            exit = slideOutVertically(tween(280, easing = FastOutSlowInEasing)) { it } + fadeOut(tween(200)),
        ) {
            NowPlayingOverlayContent(
                playerState = playerState,
                positionMsFlow = playerViewModel.positionMs,
                appearance = appearance.copy(reduceFlowingLight = saving || appearance.reduceFlowingLight),
                onAdd = { adding = playerState.currentTrack },
                fluidBackground = appearance.fluidBackground,
                onDismiss = { showNowPlaying = false },
                onTogglePlay = playerViewModel::togglePlayPause,
                onNext = playerViewModel::next,
                onPrevious = playerViewModel::previous,
                onSeek = playerViewModel::seekTo,
                onSwitchSource = playerViewModel::switchTrackSource,
                onArtistClick = { track ->
                    showNowPlaying = false
                    appViewModel.openArtistFromTrack(track) { id ->
                        openedArtistId = id
                        showDetail = false
                        showSearch = false
                        showArtistDetail = true
                    }
                },
                onSelectQualityTier = playerViewModel::selectQualityTier,
                onSelectQualityOption = playerViewModel::selectQualityOption,
                onRefreshQualities = { playerViewModel.loadTrackQualities(refresh = true) },
                onCycleRepeat = {
                    val next = when (playerState.repeatMode) {
                        Player.REPEAT_MODE_OFF -> Player.REPEAT_MODE_ALL
                        Player.REPEAT_MODE_ALL -> Player.REPEAT_MODE_ONE
                        else -> Player.REPEAT_MODE_OFF
                    }
                    playerViewModel.setRepeatMode(next)
                },
                onSelectQueueIndex = { index -> playerViewModel.playQueue(playerState.queue, index) },
                onToggleKeepScreenOn = uiPreferences::setKeepScreenOn,
                onToggleHideControls = uiPreferences::setHideLyricControls,
                onToggleLyricAlign = { uiPreferences.setLyricCenterAlign(!appearance.lyricCenterAlign) },
                onSetPlaybackSpeed = playerViewModel::setPlaybackSpeed,
                isLiked = playerState.currentTrack?.let { track ->
                    track.source == "netease" && track.id in state.likedIds
                } ?: false,
                canLike = playerState.currentTrack?.let { it.source == "netease" } ?: false,
                onToggleLike = { playerState.currentTrack?.let { appViewModel.toggleLike(it) } },
                onOpenComments = { playerState.currentTrack?.let { appViewModel.openComments(it) } },
                onStartHeartMode = {
                    playerViewModel.startHeartMode(playerState.currentTrack?.takeIf { it.source == "netease" })
                },
            )
        }

        state.commentsTrack?.let { track ->
            CommentsSheet(
                track = track,
                hot = state.commentsHot,
                comments = state.comments,
                total = state.commentsTotal,
                more = state.commentsMore,
                loading = state.commentsLoading,
                loadingMore = state.commentsLoadingMore,
                error = state.commentsError,
                onLoadMore = appViewModel::loadMoreComments,
                onRetry = { appViewModel.openComments(track) },
                onDismiss = appViewModel::closeComments,
            )
        }

        if (showNeteaseLogin) {
            NeteaseLoginDialog(
                appViewModel = appViewModel,
                onDismiss = { showNeteaseLogin = false },
            )
        }
        if (showQQLogin) {
            QQLoginWebView(
                appViewModel = appViewModel,
                onDismiss = { showQQLogin = false },
            )
        }
    }

    if (showRecent) {
        RecentTracksSheet(playerState.recent, onDismiss = { showRecent = false },
            onClear = playerViewModel::clearRecent,
            onPlay = { index -> playTracks(playerState.recent, index); showRecent = false })
    }
    adding?.let { track ->
        PlaylistPickerSheet(track, state.localPlaylists + state.qqPlaylists,
            onDismiss = { adding = null },
            onAdd = { id -> adding = null; appViewModel.addToLocalPlaylist(id, track) })
    }

    if (showQueueFromMini) {
        NowPlayingQueueDialog(
            queue = playerState.queue,
            currentIndex = playerState.queueIndex,
            onDismiss = { showQueueFromMini = false },
            onSelect = { index ->
                showQueueFromMini = false
                playerViewModel.playQueue(playerState.queue, index)
            },
        )
    }
}

@Composable
private fun SaltTwoCardSidebar(
    selectedTab: CloudyTab,
    openDetail: Boolean,
    showSearch: Boolean,
    openedPlaylistId: Long?,
    localPlaylists: List<Playlist>,
    qqPlaylists: List<Playlist> = emptyList(),
    neteasePlaylists: List<Playlist> = emptyList(),
    isDark: Boolean,
    hasCurrentTrack: Boolean,
    showBadges: Boolean = true,
    showLocalPlaylists: Boolean = true,
    showNeteasePlaylists: Boolean = true,
    showQQPlaylists: Boolean = true,
    showLXSources: Boolean = true,
    showAppearance: Boolean = true,
    showAbout: Boolean = true,
    onSelectTab: (CloudyTab) -> Unit,
    onOpenPlaylist: (Long) -> Unit,
    onToggleTheme: () -> Unit,
    onOpenNowPlayingOrSettings: () -> Unit,
    onReturnToDesktop: () -> Unit,
    onExitApp: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val sc = SaltTheme.colors
    Column(
        modifier = modifier
            .background(sc.background)
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 14.dp, vertical = 14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(bottom = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            SidebarExitMenu(onReturnToDesktop, onExitApp)
            Spacer(Modifier.weight(1f))
            Surface(
                shape = CircleShape,
                color = sc.subBackground,
                border = BorderStroke(0.5.dp, sc.stroke),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(onClick = onToggleTheme, modifier = Modifier.size(34.dp)) {
                        Icon(
                            imageVector = if (isDark) Icons.Rounded.LightMode else Icons.Rounded.DarkMode,
                            contentDescription = "切换浅色深色",
                            tint = Color(0xFFE9A825),
                            modifier = Modifier.size(18.dp),
                        )
                    }
                    IconButton(onClick = onOpenNowPlayingOrSettings, modifier = Modifier.size(34.dp)) {
                        Icon(
                            imageVector = Icons.Rounded.GraphicEq,
                            contentDescription = if (hasCurrentTrack) "打开播放页" else "音源与音效",
                            tint = sc.highlight,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }
            }
        }

        // Card 1: Core navigation + aggregated playlists
        Surface(
            shape = RoundedCornerShape(16.dp),
            color = sc.subBackground,
            border = BorderStroke(0.5.dp, sc.stroke),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(modifier = Modifier.padding(6.dp)) {
                listOf(CloudyTab.Home, CloudyTab.Library).forEach { tab ->
                    SaltSidebarItem(
                        icon = tab.icon,
                        iconTint = tab.tint,
                        label = tab.label,
                        selected = !openDetail && !showSearch && selectedTab == tab,
                        onClick = { onSelectTab(tab) },
                    )
                }
                if (showLocalPlaylists && localPlaylists.isNotEmpty()) {
                    ItemDivider(color = sc.stroke)
                    localPlaylists.forEach { playlist ->
                        SaltSidebarItem(
                            icon = Icons.AutoMirrored.Rounded.QueueMusic,
                            iconTint = sc.highlight,
                            label = playlist.name.ifBlank { "聚合收藏" },
                            badge = if (showBadges && playlist.trackCount > 0) playlist.trackCount.toString() else null,
                            selected = openDetail && openedPlaylistId == playlist.id,
                            onClick = { onOpenPlaylist(playlist.id) },
                        )
                    }
                }
                if (showNeteasePlaylists && neteasePlaylists.isNotEmpty()) {
                    ItemDivider(color = sc.stroke)
                    neteasePlaylists.forEach { playlist ->
                        SaltSidebarItem(
                            icon = Icons.AutoMirrored.Rounded.QueueMusic,
                            iconTint = Color(0xFFE60026),
                            label = playlist.name.ifBlank { "网易云歌单" },
                            badge = if (showBadges && playlist.trackCount > 0) playlist.trackCount.toString() else null,
                            selected = openDetail && openedPlaylistId == playlist.id,
                            onClick = { onOpenPlaylist(playlist.id) },
                        )
                    }
                }
                if (showQQPlaylists && qqPlaylists.isNotEmpty()) {
                    ItemDivider(color = sc.stroke)
                    qqPlaylists.forEach { playlist ->
                        SaltSidebarItem(
                            icon = Icons.AutoMirrored.Rounded.QueueMusic,
                            iconTint = Color(0xFF2EA96C),
                            label = playlist.name.ifBlank { "QQ 歌单" },
                            badge = if (showBadges && playlist.trackCount > 0) playlist.trackCount.toString() else null,
                            selected = openDetail && openedPlaylistId == playlist.id,
                            onClick = { onOpenPlaylist(playlist.id) },
                        )
                    }
                }
            }
        }

        val toolTabs = buildList {
            if (showLXSources) add(CloudyTab.LXSources)
            if (showAppearance) add(CloudyTab.Appearance)
            add(CloudyTab.Settings)
            if (showAbout) add(CloudyTab.About)
        }
        if (toolTabs.isNotEmpty()) {
            Spacer(Modifier.height(12.dp))

            // Card 2: Dedicated tool/config pages
            Surface(
                shape = RoundedCornerShape(16.dp),
                color = sc.subBackground,
                border = BorderStroke(0.5.dp, sc.stroke),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(modifier = Modifier.padding(6.dp)) {
                    toolTabs.forEach { tab ->
                        SaltSidebarItem(
                            icon = tab.icon,
                            iconTint = tab.tint,
                            label = tab.label,
                            badge = if (tab == CloudyTab.About) "v" + com.cloudy.multi.BuildConfig.VERSION_NAME.substringBefore("/") else null,
                            selected = !openDetail && !showSearch && selectedTab == tab,
                            onClick = { onSelectTab(tab) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SidebarExitMenu(onReturnToDesktop: () -> Unit, onExitApp: () -> Unit) {
    var expanded by remember { mutableStateOf(false) }
    val sc = SaltTheme.colors
    Box {
        Surface(
            shape = CircleShape,
            color = sc.subBackground,
            border = BorderStroke(0.5.dp, sc.stroke),
            modifier = Modifier.size(38.dp),
            onClick = { expanded = true },
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(
                    Icons.AutoMirrored.Rounded.ExitToApp,
                    contentDescription = "退出菜单",
                    tint = Color(0xFFFF5951),
                    modifier = Modifier.size(19.dp),
                )
            }
        }
        DropdownMenu(
            expanded = expanded,
            onDismissRequest = { expanded = false },
            modifier = Modifier.width(180.dp),
            shape = RoundedCornerShape(20.dp),
            containerColor = sc.popup,
        ) {
            DropdownMenuItem(
                text = { Text("返回桌面", color = sc.text) },
                onClick = {
                    expanded = false
                    onReturnToDesktop()
                },
            )
            DropdownMenuItem(
                text = { Text("退出", color = sc.text) },
                onClick = {
                    expanded = false
                    onExitApp()
                },
            )
        }
    }
}

@Composable
private fun SaltSidebarItem(
    icon: ImageVector,
    iconTint: Color,
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    badge: String? = null,
) {
    val sc = SaltTheme.colors
    val itemBg by animateColorAsState(
        targetValue = if (selected) sc.highlight.copy(alpha = 0.14f) else Color.Transparent,
        animationSpec = tween(200),
        label = "sidebarBg",
    )
    val labelColor by animateColorAsState(
        targetValue = if (selected) sc.highlight else sc.text,
        animationSpec = tween(200),
        label = "sidebarLabel",
    )
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = itemBg,
        modifier = Modifier.fillMaxWidth(),
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 11.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = label,
                tint = iconTint,
                modifier = Modifier.size(20.dp),
            )
            Spacer(Modifier.width(12.dp))
            Text(
                text = label,
                color = labelColor,
                fontSize = 14.sp,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (!badge.isNullOrBlank()) {
                Text(
                    text = badge,
                    color = sc.subText,
                    fontSize = 11.sp,
                )
            }
        }
    }
}

@Composable
private fun MainScreenContent(
    openDetail: Boolean,
    openArtist: Boolean,
    showSearch: Boolean,
    selectedTab: CloudyTab,
    openedPlaylistId: Long?,
    openedArtistId: Long?,
    state: AppUiState,
    playerState: PlayerUiState,
    appearance: UiAppearanceState,
    appViewModel: AppViewModel,
    uiPreferences: UiPreferences,
    isDark: Boolean,
    onBackFromDetail: () -> Unit,
    onBackFromArtist: () -> Unit,
    onOpenPlaylist: (Long) -> Unit,
    onOpenArtist: (Long) -> Unit,
    onOpenSearch: () -> Unit,
    onOpenRecent: () -> Unit,
    onPlayTracks: (List<Track>, Int) -> Unit,
    onSwitchCurrentSource: () -> Unit,
    onSelectTab: (CloudyTab) -> Unit,
    onOpenNeteaseLogin: () -> Unit,
    onOpenQQLogin: () -> Unit,
) {
    val route = ScreenRoute(
        openDetail = openDetail,
        openArtist = openArtist,
        showSearch = showSearch,
        tab = selectedTab,
        playlistId = if (openDetail) openedPlaylistId else null,
        artistId = if (openArtist) openedArtistId else null,
    )
    AnimatedContent(
        targetState = route,
        transitionSpec = {
            val pushChild = (!initialState.openDetail && targetState.openDetail) ||
                (!initialState.openArtist && targetState.openArtist) ||
                (!initialState.showSearch && targetState.showSearch)
            val popChild = (initialState.openDetail && !targetState.openDetail) ||
                (initialState.openArtist && !targetState.openArtist) ||
                (initialState.showSearch && !targetState.showSearch)
            when {
                pushChild -> {
                    (slideInHorizontally(tween(260, easing = FastOutSlowInEasing)) { it / 4 } +
                        fadeIn(tween(220)))
                        .togetherWith(
                            scaleOut(tween(220), targetScale = 0.96f) + fadeOut(tween(180)),
                        )
                }
                popChild -> {
                    (scaleIn(tween(240), initialScale = 0.96f) + fadeIn(tween(220)))
                        .togetherWith(
                            slideOutHorizontally(tween(240, easing = FastOutSlowInEasing)) { it / 3 } +
                                fadeOut(tween(200)),
                        )
                }
                else -> {
                    (fadeIn(tween(220)) + scaleIn(tween(220), initialScale = 0.985f))
                        .togetherWith(fadeOut(tween(140)))
                }
            }
        },
        label = "mainScreenRoute",
    ) { target ->
        if (target.openArtist) {
            ArtistDetailScreen(
                state = state,
                playingTrackId = playerState.currentTrack?.id,
                playingSource = playerState.currentTrack?.source,
                onBack = onBackFromArtist,
                onSelectTab = appViewModel::setArtistTab,
                onLoadMoreLatest = appViewModel::loadMoreArtistLatest,
                onPlayAll = { list, index -> onPlayTracks(list, index) },
                onAddToPlaylist = { track, playlistId ->
                    appViewModel.addToLocalPlaylist(playlistId, track)
                },
                onSwitchSource = {
                    val displayed = if (state.artistTab == "latest") state.artistLatestTracks else state.openedArtist?.songs.orEmpty()
                    if (playerState.currentTrack?.id == it.id) {
                        onSwitchCurrentSource()
                    } else {
                        val index = displayed.indexOfFirst { t -> t.id == it.id && t.source == it.source }
                        onPlayTracks(displayed, if (index >= 0) index else 0)
                    }
                },
            )
            return@AnimatedContent
        }

        if (target.openDetail) {
            val playlist = state.openedPlaylist
            val tracks = playlist?.tracks.orEmpty()
            val isLocal = playlist != null && state.localPlaylists.any { it.id == playlist.id }
            val isQQ = playlist != null && state.qqPlaylists.any { it.id == playlist.id }
            PlaylistDetailScreen(
                state = state,
                isLocal = isLocal,
                isQQPlaylist = isQQ,
                playingTrackId = playerState.currentTrack?.id,
                playingSource = playerState.currentTrack?.source,
                onBack = onBackFromDetail,
                onPlayAll = { list, index -> onPlayTracks(list, index) },
                onPlayTrack = { track ->
                    val index = tracks.indexOfFirst { it.id == track.id && it.source == track.source }
                    onPlayTracks(tracks, if (index >= 0) index else 0)
                },
                onAddToPlaylist = { track, playlistId ->
                    appViewModel.addToLocalPlaylist(playlistId, track)
                },
                onSwitchSource = {
                    if (playerState.currentTrack?.id == it.id) {
                        onSwitchCurrentSource()
                    } else {
                        val index = tracks.indexOfFirst { t -> t.id == it.id && t.source == it.source }
                        onPlayTracks(tracks, if (index >= 0) index else 0)
                    }
                },
                onRemoveTrack = appViewModel::removeFromLocalPlaylist,
                onRenamePlaylist = { id, newName ->
                    if (isQQ) appViewModel.renameQQPlaylist(id, newName) else appViewModel.renameLocalPlaylist(id, newName)
                },
                onSetPlaylistCover = appViewModel::setLocalPlaylistCover,
                onResolvePlaylistLink = appViewModel::resolvePlaylistLink,
                onImportResolvedTracks = appViewModel::importResolvedTracksToLocalPlaylist,
                onOpenPlaylist = onOpenPlaylist,
            )
            return@AnimatedContent
        }

        if (target.showSearch) {
            SearchScreen(
                state = state,
                searchHistory = appearance.searchHistory,
                onQueryChange = { q ->
                    appViewModel.setSearchQuery(q)
                    if (q.isNotBlank()) appViewModel.fetchSuggestions(q)
                },
                onSubmitSearch = { q ->
                    if (q.isNotBlank()) uiPreferences.addSearchHistory(q)
                    appViewModel.search(q)
                },
                onSuggestionClick = { suggestion ->
                    uiPreferences.addSearchHistory(suggestion)
                    appViewModel.setSearchQuery(suggestion)
                    appViewModel.search(suggestion)
                },
                onHistoryClick = { history ->
                    uiPreferences.addSearchHistory(history)
                    appViewModel.setSearchQuery(history)
                    appViewModel.search(history)
                },
                onRemoveHistory = uiPreferences::removeSearchHistory,
                onClearHistory = uiPreferences::clearSearchHistory,
                onSearchModeChange = appViewModel::setSearchMode,
                onSearchKindChange = appViewModel::setSearchKind,
                onLoadMore = { appViewModel.loadMoreSearch() },
                onOpenArtist = onOpenArtist,
                onPlay = { track ->
                    val index = state.searchResults.indexOfFirst {
                        it.id == track.id && it.source == track.source
                    }
                    onPlayTracks(state.searchResults, if (index >= 0) index else 0)
                },
                onAddToPlaylist = { track, playlistId ->
                    appViewModel.addToLocalPlaylist(playlistId, track)
                },
                onSwitchSource = {
                    if (playerState.currentTrack?.id == it.id) {
                        onSwitchCurrentSource()
                    } else {
                        val index = state.searchResults.indexOfFirst { t ->
                            it.id == t.id && it.source == t.source
                        }
                        onPlayTracks(state.searchResults, if (index >= 0) index else 0)
                    }
                },
                currentTrack = playerState.currentTrack,
            )
            return@AnimatedContent
        }

        when (target.tab) {
            CloudyTab.Home -> HomeScreen(
                state = state,
                onOpenPlaylist = onOpenPlaylist,
                onRetry = appViewModel::loadHome,
                onPlayDaily = { index -> onPlayTracks(state.dailyTracks, index) },
                onSearchClick = onOpenSearch,
                onOpenRecent = onOpenRecent,
                onOpenLibrary = { onSelectTab(CloudyTab.Library) },
                onOpenSettings = { onSelectTab(CloudyTab.Settings) },
                onOpenLX = { onSelectTab(CloudyTab.LXSources) },
                onOpenAppearance = { onSelectTab(CloudyTab.Appearance) },
                onToggleTheme = { uiPreferences.toggleQuickLightDark(isDark) },
            )
            CloudyTab.Library -> LibraryScreen(
                state = state,
                onOpenPlaylist = onOpenPlaylist,
                onOpenAuth = { onSelectTab(CloudyTab.Settings) },
                onOpenNeteaseLogin = onOpenNeteaseLogin,
                onExportPlaylists = appViewModel::exportLocalPlaylistsJson,
                onImportPlaylists = appViewModel::importLocalPlaylistsJson,
                onCreateLocalPlaylist = appViewModel::createLocalPlaylist,
                onRenameLocalPlaylist = appViewModel::renameLocalPlaylist,
                onDeleteLocalPlaylist = appViewModel::deleteLocalPlaylist,
                onResolvePlaylistLink = appViewModel::resolvePlaylistLink,
                onImportResolvedTracks = appViewModel::importResolvedTracksToLocalPlaylist,
                onCreateQQPlaylist = appViewModel::createQQPlaylist,
                onRenameQQPlaylist = appViewModel::renameQQPlaylist,
                onDeleteQQPlaylist = appViewModel::deleteQQPlaylist,
                onOpenQQLogin = onOpenQQLogin,
                onRefreshNeteasePlaylists = appViewModel::refreshNeteasePlaylists,
            )
            CloudyTab.LXSources -> LXSourcesScreen(
                state = state,
                appViewModel = appViewModel,
            )
            CloudyTab.Appearance -> AppearanceScreen(
                uiPreferences = uiPreferences,
            )
            CloudyTab.Settings -> SettingsScreen(
                state = state,
                appViewModel = appViewModel,
                onOpenNeteaseLogin = onOpenNeteaseLogin,
                onOpenQQLogin = onOpenQQLogin,
                onOpenLX = { onSelectTab(CloudyTab.LXSources) },
                onOpenAppearance = { onSelectTab(CloudyTab.Appearance) },
                onOpenAbout = { onSelectTab(CloudyTab.About) },
            )
            CloudyTab.About -> AboutScreen()
        }
    }
}
