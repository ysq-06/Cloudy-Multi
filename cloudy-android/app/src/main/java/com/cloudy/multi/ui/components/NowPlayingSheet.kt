@file:OptIn(
    androidx.compose.material3.ExperimentalMaterial3Api::class,
    androidx.compose.foundation.ExperimentalFoundationApi::class,
)
package com.cloudy.multi.ui.components

import android.content.Intent
import androidx.compose.material.icons.automirrored.rounded.PlaylistAdd
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import android.graphics.Bitmap
import android.graphics.Color as Pixel
import android.graphics.RuntimeShader
import android.graphics.drawable.BitmapDrawable
import android.media.audiofx.AudioEffect
import android.os.Build
import android.widget.Toast
import androidx.annotation.RequiresApi
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.animateScrollBy
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.FormatAlignLeft
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.rounded.QueueMusic
import androidx.compose.material.icons.rounded.Album
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ChatBubbleOutline
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Equalizer
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Favorite
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material.icons.rounded.FormatAlignCenter
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.HighQuality
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Repeat
import androidx.compose.material.icons.rounded.RepeatOne
import androidx.compose.material.icons.rounded.Sensors
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material.icons.rounded.SkipPrevious
import androidx.compose.material.icons.rounded.Speaker
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material.icons.rounded.WbSunny
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.BlurredEdgeTreatment
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.media3.common.Player
import coil.compose.AsyncImage
import coil.request.ImageRequest
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import com.cloudy.multi.data.SourceQualityOption
import com.cloudy.multi.ui.STANDARD_QUALITY_TIERS
import com.cloudy.multi.ui.groupQualityOptionsByTier
import com.cloudy.multi.ui.normalizeQualityTier
import com.cloudy.multi.data.LyricLine
import com.cloudy.multi.data.LyricWord
import com.cloudy.multi.data.Track
import com.cloudy.multi.ui.PlayerUiState
import com.cloudy.multi.ui.theme.UiAppearanceState
import com.moriafly.salt.ui.SaltTheme
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlin.math.abs

@Composable
fun NowPlayingSheet(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>? = null,
    appearance: UiAppearanceState = UiAppearanceState(),
    fluidBackground: Boolean = appearance.fluidBackground,
    onDismiss: () -> Unit,
    onTogglePlay: () -> Unit,
    onNext: () -> Unit,
    onPrevious: () -> Unit,
    onSeek: (Long) -> Unit,
    onSwitchSource: () -> Unit,
    onCycleRepeat: () -> Unit,
    onSelectQueueIndex: (Int) -> Unit = {},
    onToggleKeepScreenOn: (Boolean) -> Unit = {},
    onToggleHideControls: (Boolean) -> Unit = {},
    onToggleLyricAlign: (() -> Unit)? = null,
    onSetPlaybackSpeed: (Float) -> Unit = {},
    onArtistClick: (Track) -> Unit = {},
    isLiked: Boolean = false,
    canLike: Boolean = false,
    onAdd: () -> Unit = {},
    onToggleLike: () -> Unit = {},
    onOpenComments: () -> Unit = {},
    onStartHeartMode: () -> Unit = {},
) {
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            decorFitsSystemWindows = false,
        ),
    ) {
        NowPlayingOverlayContent(
            playerState = playerState,
            positionMsFlow = positionMsFlow,
            appearance = appearance,
            fluidBackground = fluidBackground,
            onDismiss = onDismiss,
            onTogglePlay = onTogglePlay,
            onNext = onNext,
            onPrevious = onPrevious,
            onSeek = onSeek,
            onSwitchSource = onSwitchSource,
            onCycleRepeat = onCycleRepeat,
            onSelectQueueIndex = onSelectQueueIndex,
            onToggleKeepScreenOn = onToggleKeepScreenOn,
            onToggleHideControls = onToggleHideControls,
            onToggleLyricAlign = onToggleLyricAlign,
            onSetPlaybackSpeed = onSetPlaybackSpeed,
            isLiked = isLiked,
            canLike = canLike,
            onAdd = onAdd,
            onToggleLike = onToggleLike,
            onOpenComments = onOpenComments,
            onStartHeartMode = onStartHeartMode,
        )
    }
}

@Composable
fun NowPlayingOverlayContent(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>? = null,
    appearance: UiAppearanceState = UiAppearanceState(),
    fluidBackground: Boolean = appearance.fluidBackground,
    onDismiss: () -> Unit,
    onTogglePlay: () -> Unit,
    onNext: () -> Unit,
    onPrevious: () -> Unit,
    onSeek: (Long) -> Unit,
    onSwitchSource: () -> Unit,
    onSelectQualityTier: (String) -> Unit = {},
    onSelectQualityOption: (SourceQualityOption) -> Unit = {},
    onRefreshQualities: () -> Unit = {},
    onCycleRepeat: () -> Unit,
    onSelectQueueIndex: (Int) -> Unit = {},
    onToggleKeepScreenOn: (Boolean) -> Unit = {},
    onToggleHideControls: (Boolean) -> Unit = {},
    onToggleLyricAlign: (() -> Unit)? = null,
    onSetPlaybackSpeed: (Float) -> Unit = {},
    onArtistClick: (Track) -> Unit = {},
    isLiked: Boolean = false,
    canLike: Boolean = false,
    onAdd: () -> Unit = {},
    onToggleLike: () -> Unit = {},
    onOpenComments: () -> Unit = {},
    onStartHeartMode: () -> Unit = {},
) {
    val view = LocalView.current
    DisposableEffect(appearance.keepScreenOn) {
        view.keepScreenOn = appearance.keepScreenOn
        onDispose { view.keepScreenOn = false }
    }

    var queueOpen by rememberSaveable { mutableStateOf(false) }
    var effectsOpen by rememberSaveable { mutableStateOf(false) }
    var outputDetailOpen by rememberSaveable { mutableStateOf(false) }
    var moreOpen by rememberSaveable { mutableStateOf(false) }
    var qualityOpen by rememberSaveable { mutableStateOf(false) }

    NowPlayingContent(
        playerState = playerState,
        positionMsFlow = positionMsFlow,
        appearance = appearance,
        fluidBackground = fluidBackground,
        onDismiss = onDismiss,
        onTogglePlay = onTogglePlay,
        onNext = onNext,
        onPrevious = onPrevious,
        onSeek = onSeek,
        onSwitchSource = onSwitchSource,
        onCycleRepeat = onCycleRepeat,
        onOpenQuality = {
            if (playerState.trackQualities.isEmpty() && !playerState.qualitiesLoading) {
                onRefreshQualities()
            }
            qualityOpen = true
        },
        onOpenQueue = { queueOpen = true },
        onOpenEffects = { effectsOpen = true },
        onOpenOutputDetail = { outputDetailOpen = true },
        onOpenMore = { moreOpen = true },
        onToggleKeepScreenOn = onToggleKeepScreenOn,
        onToggleLyricAlign = onToggleLyricAlign,
        onArtistClick = onArtistClick,
        isLiked = isLiked,
        canLike = canLike,
        onAdd = onAdd,
        onToggleLike = onToggleLike,
        onOpenComments = onOpenComments,
        onStartHeartMode = onStartHeartMode,
    )
    if (qualityOpen) {
        QualityPickerDialog(
            playerState = playerState,
            onSelectTier = { tier ->
                qualityOpen = false
                onSelectQualityTier(tier)
            },
            onSelectOption = { opt ->
                qualityOpen = false
                onSelectQualityOption(opt)
            },
            onRefresh = onRefreshQualities,
            onDismiss = { qualityOpen = false },
        )
    }
    if (queueOpen) {
        NowPlayingQueueDialog(
            queue = playerState.queue,
            currentIndex = playerState.queueIndex,
            onDismiss = { queueOpen = false },
        ) { index ->
            queueOpen = false
            onSelectQueueIndex(index)
        }
    }
    if (effectsOpen) {
        AudioEffectsDialog(
            playerState = playerState,
            onSelectSpeed = onSetPlaybackSpeed,
            onOpenOutputDetail = {
                effectsOpen = false
                outputDetailOpen = true
            },
            onDismiss = { effectsOpen = false },
        )
    }
    if (outputDetailOpen) {
        AudioOutputDetailDialog(
            playerState = playerState,
            onDismiss = { outputDetailOpen = false },
        )
    }
    if (moreOpen) {
        NowPlayingMoreDialog(
            playerState = playerState,
            appearance = appearance,
            onToggleKeepScreenOn = onToggleKeepScreenOn,
            onToggleHideControls = onToggleHideControls,
            onOpenEffects = {
                moreOpen = false
                effectsOpen = true
            },
            onOpenOutputDetail = {
                moreOpen = false
                outputDetailOpen = true
            },
            onSwitchSource = {
                moreOpen = false
                onSwitchSource()
            },
            onStartHeartMode = {
                moreOpen = false
                onStartHeartMode()
            },
            onDismissNowPlaying = {
                moreOpen = false
                onDismiss()
            },
            onDismiss = { moreOpen = false },
        )
    }
}

@Composable
private fun NowPlayingContent(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>?,
    appearance: UiAppearanceState,
    fluidBackground: Boolean,
    onDismiss: () -> Unit,
    onTogglePlay: () -> Unit,
    onNext: () -> Unit,
    onPrevious: () -> Unit,
    onSeek: (Long) -> Unit,
    onSwitchSource: () -> Unit,
    onCycleRepeat: () -> Unit,
    onOpenQuality: () -> Unit,
    onOpenQueue: () -> Unit,
    onOpenEffects: () -> Unit,
    onOpenOutputDetail: () -> Unit,
    onOpenMore: () -> Unit,
    onToggleKeepScreenOn: (Boolean) -> Unit,
    onToggleLyricAlign: (() -> Unit)? = null,
    onArtistClick: (Track) -> Unit,
    isLiked: Boolean = false,
    canLike: Boolean = false,
    onAdd: () -> Unit = {},
    onToggleLike: () -> Unit = {},
    onOpenComments: () -> Unit = {},
    onStartHeartMode: () -> Unit = {},
) {
    val track = playerState.currentTrack
    val scope = rememberCoroutineScope()
    val pagerState = rememberPagerState(initialPage = 1, pageCount = { 3 })
    val widePagerState = rememberPagerState(pageCount = { 2 })
    var lyricMode by rememberSaveable { mutableStateOf("trans") }
    var immersive by rememberSaveable { mutableStateOf(false) }
    val playerView = LocalView.current
    DisposableEffect(playerView, immersive) {
        val window = (playerView.context as? android.app.Activity)?.window
        val bars = window?.let { WindowCompat.getInsetsController(it, playerView) }
        val status = WindowInsetsCompat.Type.statusBars()
        val wasVisible = androidx.core.view.ViewCompat.getRootWindowInsets(playerView)?.isVisible(status) != false
        if (immersive) bars?.hide(status)
        onDispose { if (immersive && wasVisible) bars?.show(status) }
    }
    var controlsTemporarilyShown by remember { mutableStateOf(true) }
    LaunchedEffect(pagerState.currentPage, appearance.hideLyricControls) {
        controlsTemporarilyShown = !(pagerState.currentPage == 0 && appearance.hideLyricControls)
    }

    val density = LocalDensity.current
    val verticalThresholdPx = with(density) { 110.dp.toPx() }
    var rawDragY by remember { mutableFloatStateOf(0f) }
    var draggingSheet by remember { mutableStateOf(false) }
    val offsetY by animateFloatAsState(
        targetValue = if (rawDragY >= 0f) {
            rawDragY.coerceAtMost(320f)
        } else {
            (rawDragY * 0.20f).coerceAtLeast(-36f)
        },
        animationSpec = if (draggingSheet) tween(0) else spring(stiffness = Spring.StiffnessMediumLow),
        label = "sheetVerticalDragY",
    )

    val verticalSheetGestureModifier = Modifier.pointerInput(verticalThresholdPx) {
        detectVerticalDragGestures(
            onDragStart = {
                draggingSheet = true
                rawDragY = 0f
            },
            onVerticalDrag = { _, amount ->
                rawDragY += amount
            },
            onDragEnd = {
                draggingSheet = false
                if (rawDragY > verticalThresholdPx) {
                    onDismiss()
                } else if (rawDragY < -verticalThresholdPx) {
                    onOpenQueue()
                }
                rawDragY = 0f
            },
            onDragCancel = {
                draggingSheet = false
                rawDragY = 0f
            },
        )
    }

    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .graphicsLayer {
                translationY = offsetY
            }
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = {},
            ),
    ) {
        val isWide = maxWidth >= 720.dp
        val short = maxHeight < 560.dp
        val palette = NowPlayingBackground(
            picUrl = track?.picUrl.orEmpty(),
            fluidEnabled = fluidBackground,
            reduceFlowingLight = appearance.reduceFlowingLight,
        )

        if (isWide) {
            val coverWidth = minOf(maxWidth * 0.34f, maxHeight * 0.44f, 340.dp).coerceAtLeast(200.dp)
            Box(modifier = Modifier.fillMaxSize()) {
                HorizontalPager(
                    state = widePagerState,
                    modifier = Modifier.fillMaxSize(),
                    beyondViewportPageCount = 1,
                ) { pageIndex ->
                    if (pageIndex == 0) {
                        Row(
                            modifier = Modifier
                                .fillMaxSize()
                                .statusBarsPadding()
                                .navigationBarsPadding()
                                .padding(horizontal = 44.dp, vertical = if (short) 10.dp else 20.dp)
                                .then(verticalSheetGestureModifier),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(
                                modifier = Modifier
                                    .weight(0.44f)
                                    .fillMaxHeight(),
                                contentAlignment = Alignment.Center,
                            ) {
                                Column(
                                    modifier = Modifier.width(coverWidth),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    TrackHeaderRow(
                                        playerState = playerState,
                                        onSwitchSource = onSwitchSource,
                                        onArtistClick = onArtistClick,
                                        isLiked = isLiked,
                                        canLike = canLike,
                                        onAdd = onAdd,
                                        onToggleLike = onToggleLike,
                                    )
                                    Spacer(Modifier.height(if (short) 8.dp else 14.dp))
                                    CoverArtworkBox(
                                        playerState = playerState,
                                        palette = palette,
                                        coverStyle = appearance.coverStyle,
                                        coverSize = coverWidth,
                                        onTapCover = onOpenOutputDetail,
                                    )
                                    Spacer(Modifier.height(if (short) 8.dp else 12.dp))
                                    AudioSpecLine(playerState = playerState)
                                    Spacer(Modifier.height(if (short) 6.dp else 10.dp))
                                    SaltProgressBar(
                                        playerState = playerState,
                                        positionMsFlow = positionMsFlow,
                                        onSeek = onSeek,
                                    )
                                    Spacer(Modifier.height(if (short) 6.dp else 10.dp))
                                    PrimaryTransportRow(
                                        onToggleImmersion = { immersive = !immersive },
                                        playerState = playerState,
                                        onTogglePlay = onTogglePlay,
                                        onNext = onNext,
                                        onPrevious = onPrevious,
                                    )
                                    Spacer(Modifier.height(if (short) 4.dp else 8.dp))
                                    if (!immersive) SecondaryActionRow(
                                        playerState = playerState,
                                        onCycleRepeat = onCycleRepeat,
                                        onOpenQuality = onOpenQuality,
                                        onOpenEffects = onOpenEffects,
                                        onOpenQueue = onOpenQueue,
                                        onOpenMore = onOpenMore,
                                        onOpenComments = onOpenComments,
                                    )
                                }
                            }

                            Spacer(Modifier.width(28.dp))

                            RightLyricsColumn(
                                playerState = playerState,
                                positionMsFlow = positionMsFlow,
                                appearance = appearance,
                                onSeek = onSeek,
                                isLyricsVisible = true,
                                lyricMode = lyricMode,
                                onLyricModeChange = { lyricMode = it },
                                onToggleLyricAlign = onToggleLyricAlign,
                                modifier = Modifier
                                    .weight(0.56f)
                                    .fillMaxHeight(),
                            )
                        }
                    } else {
                        Box(
                            modifier = Modifier
                                .fillMaxSize()
                                .statusBarsPadding()
                                .navigationBarsPadding()
                                .then(verticalSheetGestureModifier),
                        ) {
                            TrackDetailsPage(
                                playerState = playerState,
                                appearance = appearance,
                                onToggleKeepScreenOn = { onToggleKeepScreenOn(!appearance.keepScreenOn) },
                                immersive = immersive,
                                onToggleImmersion = { immersive = !immersive },
                                onOpenEffects = onOpenEffects,
                                onSwitchSource = onSwitchSource,
                                onOpenOutputDetail = onOpenOutputDetail,
                            )
                        }
                    }
                }
                Row(
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .statusBarsPadding()
                        .padding(top = 10.dp),
                    horizontalArrangement = Arrangement.spacedBy(16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    listOf("歌词", "详情").forEachIndexed { idx, label ->
                        val active = widePagerState.currentPage == idx
                        Text(
                            text = label,
                            color = if (active) Color.White else Color.White.copy(alpha = 0.42f),
                            fontSize = 11.sp,
                            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                            modifier = Modifier
                                .clickable(
                                    interactionSource = remember { MutableInteractionSource() },
                                    indication = null,
                                ) { scope.launch { widePagerState.animateScrollToPage(idx) } }
                                .padding(horizontal = 6.dp, vertical = 2.dp),
                        )
                    }
                }
            }
        } else {
            val coverLimit = minOf(maxWidth - 48.dp, maxHeight * 0.46f, 480.dp)
            val hideControls = pagerState.currentPage == 0 && appearance.hideLyricControls && !controlsTemporarilyShown
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .statusBarsPadding()
                    .navigationBarsPadding()
                    .padding(horizontal = 24.dp, vertical = if (short) 8.dp else 14.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Box(modifier = verticalSheetGestureModifier) {
                    TrackHeaderRow(
                        playerState = playerState,
                        onSwitchSource = onSwitchSource,
                        onArtistClick = onArtistClick,
                        isLiked = isLiked,
                        canLike = canLike,
                        onAdd = onAdd,
                        onToggleLike = onToggleLike,
                    )
                }
                Spacer(Modifier.height(6.dp))
                Row(
                    horizontalArrangement = Arrangement.spacedBy(16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    listOf("歌词", "封面", "详情").forEachIndexed { idx, label ->
                        val activeTab = pagerState.currentPage == idx
                        Text(
                            text = label,
                            color = if (activeTab) Color.White else Color.White.copy(alpha = 0.42f),
                            fontSize = 11.sp,
                            fontWeight = if (activeTab) FontWeight.SemiBold else FontWeight.Normal,
                            modifier = Modifier
                                .clickable(
                                    interactionSource = remember { MutableInteractionSource() },
                                    indication = null,
                                ) { scope.launch { pagerState.animateScrollToPage(idx) } }
                                .padding(horizontal = 6.dp, vertical = 2.dp),
                        )
                    }
                }
                Spacer(Modifier.height(if (short) 6.dp else 10.dp))

                HorizontalPager(
                    state = pagerState,
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f),
                    beyondViewportPageCount = 1,
                ) { pageIndex ->
                    when (pageIndex) {
                        0 -> RightLyricsColumn(
                            playerState = playerState,
                            positionMsFlow = positionMsFlow,
                            appearance = appearance,
                            onSeek = onSeek,
                            isLyricsVisible = pagerState.currentPage == 0 || abs(pagerState.currentPageOffsetFraction) > 0.01f,
                            lyricMode = lyricMode,
                            onLyricModeChange = { lyricMode = it },
                            onToggleLyricAlign = onToggleLyricAlign,
                            onTapEmpty = {
                                if (appearance.hideLyricControls) {
                                    controlsTemporarilyShown = !controlsTemporarilyShown
                                } else {
                                    scope.launch { pagerState.animateScrollToPage(1) }
                                }
                            },
                            modifier = Modifier.fillMaxSize(),
                        )
                        1 -> Column(
                            modifier = Modifier
                                .fillMaxSize()
                                .then(verticalSheetGestureModifier),
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .weight(1f),
                                contentAlignment = Alignment.Center,
                            ) {
                                CoverArtworkBox(
                                    playerState = playerState,
                                    palette = palette,
                                    coverStyle = appearance.coverStyle,
                                    coverSize = coverLimit,
                                    onTapCover = { scope.launch { pagerState.animateScrollToPage(0) } },
                                )
                            }
                            val activeLine = playerState.lyrics.getOrNull(playerState.activeLyricIndex)
                            val nextLine = playerState.lyrics.getOrNull(playerState.activeLyricIndex + 1)
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable(
                                        interactionSource = remember { MutableInteractionSource() },
                                        indication = null,
                                        onClick = { scope.launch { pagerState.animateScrollToPage(0) } },
                                    )
                                    .padding(vertical = 8.dp),
                                horizontalAlignment = Alignment.Start,
                            ) {
                                Text(
                                    text = activeLine?.text.orEmpty().ifBlank {
                                        if (playerState.lyrics.isEmpty()) "右滑查看歌词 · 左滑查看详情 · 上滑队列 · 下滑返回" else "右滑查看滚动歌词"
                                    },
                                    color = Color.White,
                                    fontSize = 14.sp,
                                    lineHeight = 19.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                val second = when (lyricMode) {
                                    "trans" -> activeLine?.trans?.takeIf { it.isNotBlank() }
                                    "roman" -> activeLine?.roman?.takeIf { it.isNotBlank() }
                                    else -> null
                                } ?: nextLine?.text.orEmpty()
                                if (second.isNotBlank()) {
                                    Spacer(Modifier.height(2.dp))
                                    Text(
                                        text = second,
                                        color = Color.White.copy(alpha = 0.42f),
                                        fontSize = 13.sp,
                                        lineHeight = 18.sp,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                        else -> TrackDetailsPage(
                            playerState = playerState,
                            appearance = appearance,
                            onToggleKeepScreenOn = { onToggleKeepScreenOn(!appearance.keepScreenOn) },
                            immersive = immersive,
                            onToggleImmersion = { immersive = !immersive },
                            onOpenEffects = onOpenEffects,
                            onSwitchSource = onSwitchSource,
                            onOpenOutputDetail = onOpenOutputDetail,
                        )
                    }
                }

                AnimatedVisibility(
                    visible = !hideControls,
                    enter = expandVertically(tween(220)) + fadeIn(tween(180)),
                    exit = shrinkVertically(tween(200)) + fadeOut(tween(150)),
                ) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        Spacer(Modifier.height(6.dp))
                        SaltProgressBar(
                            playerState = playerState,
                            positionMsFlow = positionMsFlow,
                            onSeek = onSeek,
                        )
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .then(verticalSheetGestureModifier),
                            horizontalAlignment = Alignment.CenterHorizontally,
                        ) {
                            Spacer(Modifier.height(8.dp))
                            PrimaryTransportRow(
                                onToggleImmersion = { immersive = !immersive },
                                playerState = playerState,
                                onTogglePlay = onTogglePlay,
                                onNext = onNext,
                                onPrevious = onPrevious,
                            )
                            Spacer(Modifier.height(6.dp))
                            if (!immersive) SecondaryActionRow(
                                playerState = playerState,
                                onCycleRepeat = onCycleRepeat,
                                onOpenQuality = onOpenQuality,
                                onOpenEffects = onOpenEffects,
                                onOpenQueue = onOpenQueue,
                                onOpenMore = onOpenMore,
                                onOpenComments = onOpenComments,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TrackHeaderRow(
    playerState: PlayerUiState,
    onSwitchSource: () -> Unit,
    onArtistClick: (Track) -> Unit,
    isLiked: Boolean = false,
    canLike: Boolean = false,
    onAdd: () -> Unit = {},
    onToggleLike: () -> Unit = {},
) {
    val track = playerState.currentTrack
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = track?.name.orEmpty().ifBlank { "暂无播放" },
                color = Color.White,
                fontSize = 20.sp,
                lineHeight = 25.sp,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(2.dp))
            Text(
                text = track?.artists.orEmpty().ifBlank { "选择一首歌开始播放" },
                color = if (track != null && track.artists.isNotBlank()) {
                    Color.White.copy(alpha = 0.72f)
                } else {
                    Color.White.copy(alpha = 0.56f)
                },
                fontSize = 13.sp,
                lineHeight = 18.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = if (track != null && track.artists.isNotBlank()) {
                    Modifier.clickable { onArtistClick(track) }
                } else {
                    Modifier
                },
            )
        }
        Spacer(Modifier.width(8.dp))
        IconButton(onClick = onAdd, modifier = Modifier.size(40.dp)) {
            Icon(Icons.AutoMirrored.Rounded.PlaylistAdd, "加入歌单", tint = Color.White.copy(alpha = 0.85f))
        }
        if (canLike) {
            IconButton(
                onClick = onToggleLike,
                modifier = Modifier.size(40.dp),
            ) {
                Icon(
                    imageVector = if (isLiked) Icons.Rounded.Favorite else Icons.Rounded.FavoriteBorder,
                    contentDescription = if (isLiked) "取消喜欢" else "喜欢",
                    tint = if (isLiked) Color(0xFFFF6B81) else Color.White.copy(alpha = 0.78f),
                    modifier = Modifier.size(20.dp),
                )
            }
        }
        IconButton(
            onClick = onSwitchSource,
            modifier = Modifier.size(40.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.Sensors,
                contentDescription = "换下一音源",
                tint = Color.White.copy(alpha = 0.78f),
                modifier = Modifier.size(20.dp),
            )
        }
    }
}

@Composable
private fun AudioSpecLine(playerState: PlayerUiState) {
    val route = playerState.currentRoute
    val specText = if (route != null) {
        buildString {
            append("AudioTrack")
            val fmt = route.format.ifBlank { "STREAM" }.uppercase()
            append("   ").append(fmt)
            if (route.level.isNotBlank()) append(" · ").append(route.level)
            if (route.sourceName.isNotBlank()) append("   ").append(route.sourceName)
        }
    } else {
        "AudioTrack   STREAM"
    }
    Text(
        text = specText,
        color = Color.White.copy(alpha = 0.48f),
        fontSize = 11.sp,
        lineHeight = 14.sp,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        textAlign = TextAlign.Center,
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun RightLyricsColumn(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>?,
    appearance: UiAppearanceState,
    onSeek: (Long) -> Unit,
    modifier: Modifier = Modifier,
    isLyricsVisible: Boolean = true,
    lyricMode: String = "trans",
    onLyricModeChange: (String) -> Unit = {},
    onToggleLyricAlign: (() -> Unit)? = null,
    onTapEmpty: (() -> Unit)? = null,
) {
    val hasYrc = remember(playerState.lyrics) { playerState.lyrics.any { it.timed } }
    Column(modifier = modifier) {
        LyricsPane(
            playerState = playerState,
            positionMsFlow = if (isLyricsVisible) positionMsFlow else null,
            onSeek = onSeek,
            alignStart = !appearance.lyricCenterAlign,
            lyricFontSize = appearance.lyricFontSize,
            lyricFontWeight = appearance.lyricFontWeight,
            blurEnabled = appearance.lyricBlurEnabled,
            lyricMode = lyricMode,
            onTapEmpty = onTapEmpty,
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f),
        )
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 8.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            listOf("original" to "原文", "trans" to "意译", "roman" to "音译").forEach { (key, label) ->
                val active = lyricMode == key
                Box(
                    modifier = Modifier
                        .heightIn(min = 30.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(
                            if (active) Color.White.copy(alpha = 0.16f) else Color.Transparent,
                        )
                        .clickable { onLyricModeChange(key) }
                        .padding(horizontal = 12.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = label,
                        color = if (active) Color.White else Color.White.copy(alpha = 0.5f),
                        fontSize = 11.sp,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                    )
                }
                Spacer(Modifier.width(4.dp))
            }
            Spacer(Modifier.weight(1f))
            if (onToggleLyricAlign != null) {
                IconButton(
                    onClick = onToggleLyricAlign,
                    modifier = Modifier.size(28.dp),
                ) {
                    Icon(
                        imageVector = if (appearance.lyricCenterAlign) {
                            Icons.Rounded.FormatAlignCenter
                        } else {
                            Icons.AutoMirrored.Rounded.FormatAlignLeft
                        },
                        contentDescription = if (appearance.lyricCenterAlign) "切换为左对齐" else "切换为居中对齐",
                        tint = Color.White.copy(alpha = 0.65f),
                        modifier = Modifier.size(15.dp),
                    )
                }
                Spacer(Modifier.width(4.dp))
            }
            Text(
                text = when {
                    playerState.lyrics.isEmpty() -> "暂无歌词"
                    hasYrc -> "YRC 逐字"
                    else -> "LRC 逐行"
                },
                color = Color.White.copy(alpha = 0.52f),
                fontSize = 11.sp,
                lineHeight = 15.sp,
                maxLines = 1,
            )
        }
    }
}

private data class FluidPalette(
    val topLeft: Color,
    val topRight: Color,
    val bottomLeft: Color,
    val bottomRight: Color,
)

private val defaultFluidPalette = FluidPalette(
    topLeft = Color(0xFF2B351E),
    topRight = Color(0xFF3E3522),
    bottomLeft = Color(0xFF1F2B1D),
    bottomRight = Color(0xFF382B36),
)

private fun sampleQuadrantColor(
    pixels: IntArray,
    width: Int,
    startX: Int,
    endX: Int,
    startY: Int,
    endY: Int,
    fallback: Color,
): Color {
    var rSum = 0L
    var gSum = 0L
    var bSum = 0L
    var count = 0L
    for (y in startY until endY) {
        val row = y * width
        for (x in startX until endX) {
            val p = pixels[row + x]
            if (Pixel.alpha(p) < 128) continue
            rSum += Pixel.red(p)
            gSum += Pixel.green(p)
            bSum += Pixel.blue(p)
            count++
        }
    }
    if (count == 0L) return fallback
    val avg = Pixel.rgb((rSum / count).toInt(), (gSum / count).toInt(), (bSum / count).toInt())
    val hsv = FloatArray(3)
    Pixel.colorToHSV(avg, hsv)
    hsv[1] = (hsv[1] * 1.40f).coerceIn(0.24f, 0.85f)
    hsv[2] = hsv[2].coerceIn(0.20f, 0.46f)
    return Color(Pixel.HSVToColor(hsv))
}

private fun extractFluidPalette(bitmap: Bitmap): FluidPalette {
    val size = 24
    val sample = Bitmap.createScaledBitmap(bitmap, size, size, true)
    val pixels = IntArray(size * size)
    sample.getPixels(pixels, 0, size, 0, 0, size, size)
    if (sample !== bitmap) sample.recycle()
    val half = size / 2
    return FluidPalette(
        topLeft = sampleQuadrantColor(pixels, size, 0, half, 0, half, defaultFluidPalette.topLeft),
        topRight = sampleQuadrantColor(pixels, size, half, size, 0, half, defaultFluidPalette.topRight),
        bottomLeft = sampleQuadrantColor(pixels, size, 0, half, half, size, defaultFluidPalette.bottomLeft),
        bottomRight = sampleQuadrantColor(pixels, size, half, size, half, size, defaultFluidPalette.bottomRight),
    )
}

@Composable
private fun NowPlayingBackground(
    picUrl: String,
    fluidEnabled: Boolean,
    reduceFlowingLight: Boolean = false,
): FluidPalette {
    val context = LocalContext.current
    var palette by remember(picUrl) { mutableStateOf(defaultFluidPalette) }
    val request = remember(context, picUrl) {
        ImageRequest.Builder(context)
            .data(normalizedCoverUrl(picUrl))
            .allowHardware(false)
            .size(32, 32)
            .crossfade(true)
            .listener(
                onSuccess = { _, result ->
                    val bitmap = (result.drawable as? BitmapDrawable)?.bitmap
                    if (bitmap != null) palette = extractFluidPalette(bitmap)
                },
            )
            .build()
    }
    val tlState = animateColorAsState(palette.topLeft, tween(900), label = "fluidTL")
    val trState = animateColorAsState(palette.topRight, tween(1100), label = "fluidTR")
    val blState = animateColorAsState(palette.bottomLeft, tween(1000), label = "fluidBL")
    val brState = animateColorAsState(palette.bottomRight, tween(1200), label = "fluidBR")

    Box(modifier = Modifier.fillMaxSize().background(Color(0xFF0A0B0E))) {
        if (picUrl.isNotBlank()) {
            // Downsampled 32x32 bitmap scales with bilinear filtering without per-frame RenderEffect blur.
            AsyncImage(
                model = request,
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer {
                        scaleX = 1.35f
                        scaleY = 1.35f
                        alpha = if (fluidEnabled) 0.42f else 0.72f
                    },
            )
        }
        if (fluidEnabled) {
            when {
                reduceFlowingLight -> {
                    FluidBackdropCanvas(
                        tlState = tlState,
                        trState = trState,
                        blState = blState,
                        brState = brState,
                        phaseAState = remember { mutableFloatStateOf(0.5f) },
                        phaseBState = remember { mutableFloatStateOf(0.5f) },
                    )
                }
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU -> {
                    AgslFluidBackdropCanvas(
                        tlState = tlState,
                        trState = trState,
                        blState = blState,
                        brState = brState,
                    )
                }
                else -> {
                    val infinite = rememberInfiniteTransition(label = "fluidDrift")
                    val phaseAState = infinite.animateFloat(
                        initialValue = 0f,
                        targetValue = 1f,
                        animationSpec = infiniteRepeatable(tween(12000, easing = LinearEasing), RepeatMode.Reverse),
                        label = "phaseA",
                    )
                    val phaseBState = infinite.animateFloat(
                        initialValue = 1f,
                        targetValue = 0f,
                        animationSpec = infiniteRepeatable(tween(15000, easing = LinearEasing), RepeatMode.Reverse),
                        label = "phaseB",
                    )
                    FluidBackdropCanvas(
                        tlState = tlState,
                        trState = trState,
                        blState = blState,
                        brState = brState,
                        phaseAState = phaseAState,
                        phaseBState = phaseBState,
                    )
                }
            }
        }
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.verticalGradient(
                        listOf(
                            Color(0xFF060709).copy(alpha = 0.26f),
                            Color(0xFF060709).copy(alpha = 0.34f),
                            Color(0xFF060709).copy(alpha = 0.56f),
                        ),
                    ),
                ),
        )
    }
    return FluidPalette(tlState.value, trState.value, blState.value, brState.value)
}

private const val FLUID_AGSL_SHADER = """
uniform float2 uResolution;
uniform float uTime;
uniform float4 uColor0;
uniform float4 uColor1;
uniform float4 uColor2;
uniform float4 uColor3;

half4 main(float2 fragCoord) {
    float2 uv = fragCoord / max(uResolution, float2(1.0, 1.0));
    float t = uTime * 0.28;

    float2 p0 = float2(0.24 + 0.16 * sin(t * 0.9), 0.26 + 0.14 * cos(t * 0.7));
    float2 p1 = float2(0.76 + 0.14 * cos(t * 0.8), 0.28 + 0.16 * sin(t * 1.1));
    float2 p2 = float2(0.26 + 0.15 * cos(t * 1.0), 0.74 + 0.14 * sin(t * 0.6));
    float2 p3 = float2(0.74 + 0.16 * sin(t * 0.7), 0.76 + 0.15 * cos(t * 0.9));

    float2 aspect = float2(uResolution.x / max(uResolution.y, 1.0), 1.0);
    float d0 = dot((uv - p0) * aspect, (uv - p0) * aspect);
    float d1 = dot((uv - p1) * aspect, (uv - p1) * aspect);
    float d2 = dot((uv - p2) * aspect, (uv - p2) * aspect);
    float d3 = dot((uv - p3) * aspect, (uv - p3) * aspect);

    float w0 = exp(-d0 * 2.6);
    float w1 = exp(-d1 * 2.4);
    float w2 = exp(-d2 * 2.5);
    float w3 = exp(-d3 * 2.3);
    float sum = max(w0 + w1 + w2 + w3, 0.001);

    float4 col = (uColor0 * w0 + uColor1 * w1 + uColor2 * w2 + uColor3 * w3) / sum;
    return half4(col.rgb, 0.88);
}
"""

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
@Composable
private fun AgslFluidBackdropCanvas(
    tlState: State<Color>,
    trState: State<Color>,
    blState: State<Color>,
    brState: State<Color>,
) {
    val shader = remember {
        runCatching { RuntimeShader(FLUID_AGSL_SHADER) }.getOrNull()
    }
    if (shader == null) {
        FluidBackdropCanvas(
            tlState = tlState,
            trState = trState,
            blState = blState,
            brState = brState,
            phaseAState = remember { mutableFloatStateOf(0.5f) },
            phaseBState = remember { mutableFloatStateOf(0.5f) },
        )
        return
    }
    val brush = remember(shader) { ShaderBrush(shader) }
    var timeSec by remember { mutableFloatStateOf(0f) }
    LaunchedEffect(Unit) {
        val startNanos = withFrameNanos { it }
        while (true) {
            withFrameNanos { now ->
                timeSec = ((now - startNanos) / 1_000_000_000f) % 600f
            }
        }
    }
    Box(
        modifier = Modifier
            .fillMaxSize()
            .drawBehind {
                shader.setFloatUniform("uResolution", size.width, size.height)
                shader.setFloatUniform("uTime", timeSec)
                val c0 = tlState.value
                val c1 = trState.value
                val c2 = blState.value
                val c3 = brState.value
                shader.setFloatUniform("uColor0", c0.red, c0.green, c0.blue, 1f)
                shader.setFloatUniform("uColor1", c1.red, c1.green, c1.blue, 1f)
                shader.setFloatUniform("uColor2", c2.red, c2.green, c2.blue, 1f)
                shader.setFloatUniform("uColor3", c3.red, c3.green, c3.blue, 1f)
                drawRect(brush = brush)
            },
    )
}

@Composable
private fun FluidBackdropCanvas(
    tlState: State<Color>,
    trState: State<Color>,
    blState: State<Color>,
    brState: State<Color>,
    phaseAState: State<Float>,
    phaseBState: State<Float>,
) {
    Box(
        modifier = Modifier
            .fillMaxSize()
            .graphicsLayer {
                val a = phaseAState.value - 0.5f
                val b = phaseBState.value - 0.5f
                scaleX = 1.16f + 0.04f * phaseAState.value
                scaleY = 1.16f + 0.04f * phaseBState.value
                translationX = a * size.width * 0.08f
                translationY = b * size.height * 0.08f
            }
            .drawWithCache {
                val tl = tlState.value
                val tr = trState.value
                val bl = blState.value
                val br = brState.value
                val r1 = size.maxDimension * 0.80f
                val c1 = Offset(size.width * 0.22f, size.height * 0.24f)
                val brush1 = Brush.radialGradient(
                    listOf(tl.copy(alpha = 0.94f), tl.copy(alpha = 0f)),
                    center = c1,
                    radius = r1,
                )
                val r2 = size.maxDimension * 0.74f
                val c2 = Offset(size.width * 0.78f, size.height * 0.28f)
                val brush2 = Brush.radialGradient(
                    listOf(tr.copy(alpha = 0.90f), tr.copy(alpha = 0f)),
                    center = c2,
                    radius = r2,
                )
                val r3 = size.maxDimension * 0.76f
                val c3 = Offset(size.width * 0.24f, size.height * 0.78f)
                val brush3 = Brush.radialGradient(
                    listOf(bl.copy(alpha = 0.88f), bl.copy(alpha = 0f)),
                    center = c3,
                    radius = r3,
                )
                val r4 = size.maxDimension * 0.74f
                val c4 = Offset(size.width * 0.80f, size.height * 0.74f)
                val brush4 = Brush.radialGradient(
                    listOf(br.copy(alpha = 0.88f), br.copy(alpha = 0f)),
                    center = c4,
                    radius = r4,
                )
                onDrawBehind {
                    drawCircle(brush = brush1, radius = r1, center = c1)
                    drawCircle(brush = brush2, radius = r2, center = c2)
                    drawCircle(brush = brush3, radius = r3, center = c3)
                    drawCircle(brush = brush4, radius = r4, center = c4)
                }
            },
    )
}

@Composable
private fun CoverArtworkBox(
    playerState: PlayerUiState,
    palette: FluidPalette,
    coverStyle: String,
    coverSize: Dp,
    onTapCover: (() -> Unit)?,
) {
    val coverScale by animateFloatAsState(
        targetValue = if (playerState.playing) 1f else 0.90f,
        animationSpec = spring(
            dampingRatio = Spring.DampingRatioMediumBouncy,
            stiffness = Spring.StiffnessMediumLow,
        ),
        label = "coverScale",
    )
    val coverShadow by animateDpAsState(
        targetValue = if (playerState.playing) 24.dp else 12.dp,
        animationSpec = tween(durationMillis = 360),
        label = "coverShadow",
    )
    val coverUrl = playerState.currentTrack?.picUrl.orEmpty()

    val vinyl = coverStyle == "vinyl"
    val frame = if (vinyl || coverStyle == "circle") CircleShape else RoundedCornerShape(10.dp)
    Surface(
        modifier = Modifier
            .size(coverSize)
            .graphicsLayer {
                scaleX = coverScale
                scaleY = coverScale
            }
            .shadow(
                elevation = coverShadow,
                shape = frame,
                clip = false,
                ambientColor = palette.topLeft,
                spotColor = palette.bottomRight,
            )
            .then(
                if (onTapCover != null) {
                    Modifier.clickable(onClick = onTapCover)
                } else {
                    Modifier
                },
            ),
        shape = frame,
        color = Color.Transparent,
    ) {
        Crossfade(
            targetState = coverUrl,
            animationSpec = tween(320),
            label = "coverCrossfade",
        ) { targetUrl ->
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                if (vinyl) androidx.compose.foundation.Canvas(Modifier.fillMaxSize()) {
                    drawCircle(Brush.sweepGradient(listOf(Color(0xff13151b), Color(0xff464753),
                        Color(0xff111218), Color(0xff373943), Color(0xff13151b))))
                    for (ring in 30..48) drawCircle(
                        Color.White.copy(alpha = 0.09f), radius = size.minDimension * ring / 100f,
                        style = androidx.compose.ui.graphics.drawscope.Stroke(1.dp.toPx()),
                    )
                }
                if (vinyl && targetUrl.isBlank()) {
                    Column(
                        Modifier.fillMaxSize(0.56f).clip(CircleShape)
                            .background(Brush.linearGradient(listOf(Color(0xffdec19a), Color(0xffad7352)))),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.SpaceEvenly,
                    ) {
                        Text("CLOUDY", color = Color(0xff372a28), fontWeight = FontWeight.Black,
                            letterSpacing = 2.sp, fontSize = 14.sp)
                        Text("33 ⅓ RPM", color = Color(0xff422f27), fontSize = 10.sp)
                    }
                } else {
                    CloudyCover(
                        url = targetUrl,
                        modifier = Modifier.fillMaxSize(if (vinyl) 0.56f else 1f).clip(frame),
                        cornerRadius = if (coverStyle == "square") 10 else 0,
                        imageSizePx = if (vinyl) 720 else 1200,
                    )
                }
                if (vinyl) Box(Modifier.size(12.dp).background(Color(0xff191a20), CircleShape))
            }
        }
    }
}

@Composable
private fun InterludeDots(alignStart: Boolean) {
    val infinite = rememberInfiniteTransition(label = "interludeDots")
    val phaseState = infinite.animateFloat(
        initialValue = 0f,
        targetValue = 3f,
        animationSpec = infiniteRepeatable(tween(1800, easing = LinearEasing), RepeatMode.Restart),
        label = "dotsPhase",
    )
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 8.dp, vertical = 10.dp),
        horizontalArrangement = if (alignStart) Arrangement.Start else Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for (i in 0 until 3) {
            Box(
                modifier = Modifier
                    .padding(end = if (i < 2) 10.dp else 0.dp)
                    .size(10.dp)
                    .graphicsLayer {
                        val delta = abs(phaseState.value - i).coerceAtMost(1.5f)
                        val pulse = (1f - delta / 1.5f).coerceIn(0f, 1f)
                        val s = 0.8f + 0.3f * pulse
                        scaleX = s
                        scaleY = s
                        alpha = 0.28f + 0.64f * pulse
                    }
                    .clip(CircleShape)
                    .background(Color.White),
            )
        }
    }
}

private val sungWordSpanStyle = SpanStyle(
    color = Color.White,
    shadow = Shadow(color = Color.White.copy(alpha = 0.62f), blurRadius = 14f),
)

private val unsungWordSpanStyle = SpanStyle(
    color = Color.White.copy(alpha = 0.34f),
)

private fun buildTimedWordsGlowText(words: List<LyricWord>, positionMs: Long): AnnotatedString {
    return buildAnnotatedString {
        val sungBuf = StringBuilder()
        val unsungBuf = StringBuilder()

        fun flushSung() {
            if (sungBuf.isNotEmpty()) {
                withStyle(sungWordSpanStyle) { append(sungBuf.toString()) }
                sungBuf.clear()
            }
        }

        fun flushUnsung() {
            if (unsungBuf.isNotEmpty()) {
                withStyle(unsungWordSpanStyle) { append(unsungBuf.toString()) }
                unsungBuf.clear()
            }
        }

        for (word in words) {
            val text = word.text
            if (text.isEmpty()) continue
            val wordDur = (word.endMs - word.startMs).coerceAtLeast(40L)
            val wordProg = ((positionMs - word.startMs).toFloat() / wordDur.toFloat()).coerceIn(0f, 1f)
            when {
                wordProg >= 0.99f -> {
                    flushUnsung()
                    sungBuf.append(text)
                }
                wordProg <= 0.01f -> {
                    flushSung()
                    unsungBuf.append(text)
                }
                else -> {
                    flushSung()
                    flushUnsung()
                    val codePoints = text.codePointCount(0, text.length).coerceAtLeast(1)
                    if (codePoints == 1) {
                        val alpha = 0.34f + 0.66f * wordProg
                        withStyle(
                            SpanStyle(
                                color = Color.White.copy(alpha = alpha),
                                shadow = if (wordProg > 0.04f) {
                                    Shadow(
                                        color = Color.White.copy(alpha = 0.62f * wordProg),
                                        blurRadius = 14f * wordProg,
                                    )
                                } else {
                                    null
                                },
                            ),
                        ) {
                            append(text)
                        }
                    } else {
                        var offset = 0
                        var glyphIdx = 0
                        while (offset < text.length) {
                            val charCount = Character.charCount(text.codePointAt(offset))
                            val slice = text.substring(offset, offset + charCount)
                            val glyphProg = (wordProg * codePoints - glyphIdx).coerceIn(0f, 1f)
                            val alpha = 0.34f + 0.66f * glyphProg
                            withStyle(
                                SpanStyle(
                                    color = Color.White.copy(alpha = alpha),
                                    shadow = if (glyphProg > 0.04f) {
                                        Shadow(
                                            color = Color.White.copy(alpha = 0.62f * glyphProg),
                                            blurRadius = 14f * glyphProg,
                                        )
                                    } else {
                                        null
                                    },
                                ),
                            ) {
                                append(slice)
                            }
                            offset += charCount
                            glyphIdx++
                        }
                    }
                }
            }
        }
        flushSung()
        flushUnsung()
    }
}

@Composable
private fun ActiveTimedLyricText(
    words: List<LyricWord>,
    positionMsFlow: StateFlow<Long>?,
    fallbackPositionMs: Long,
    alignStart: Boolean,
    fontSizeSp: Int,
    fontWeightValue: Int,
) {
    val livePos = positionMsFlow?.collectAsState()?.value ?: fallbackPositionMs
    Text(
        text = buildTimedWordsGlowText(words, livePos),
        fontSize = fontSizeSp.sp,
        lineHeight = (fontSizeSp + 9).sp,
        letterSpacing = (-0.3).sp,
        fontWeight = FontWeight(fontWeightValue),
        textAlign = if (alignStart) TextAlign.Start else TextAlign.Center,
    )
}

private val LyricEase = CubicBezierEasing(0.22f, 1.0f, 0.36f, 1.0f)

@Composable
private fun LyricRowItem(
    line: LyricLine,
    active: Boolean,
    isPast: Boolean,
    distance: Int,
    hasActiveLine: Boolean,
    alignStart: Boolean,
    lyricFontSize: Int,
    lyricFontWeight: Int,
    blurEnabled: Boolean,
    lyricMode: String = "trans",
    positionMsFlow: StateFlow<Long>?,
    fallbackPositionMs: Long,
    onSeek: (Long) -> Unit,
) {
    val targetAlpha = when {
        active -> 1f
        !hasActiveLine -> when (distance) {
            1 -> 0.42f
            2 -> 0.24f
            3 -> 0.12f
            4 -> 0.05f
            else -> 0.02f
        }
        isPast -> when (distance) {
            1 -> 0.28f
            2 -> 0.14f
            3 -> 0.06f
            else -> 0.02f
        }
        else -> when (distance) {
            1 -> 0.44f
            2 -> 0.25f
            3 -> 0.13f
            4 -> 0.05f
            else -> 0.02f
        }
    }
    // Static quantized blur on neighbors lets RenderNode cache blur layers across frames without sharpness inversion.
    val staticBlurDp = if (!blurEnabled) {
        0.dp
    } else {
        when {
            active -> 0.dp
            distance == 1 -> 1.5.dp
            else -> 3.dp
        }
    }

    val activeSize = if (alignStart) lyricFontSize else (lyricFontSize - 2).coerceAtLeast(18)
    val inactiveRatio = ((activeSize - 5).coerceAtLeast(16).toFloat() / activeSize.toFloat()).coerceIn(0.76f, 0.90f)

    // Animate opacity, scale, and float lift in RenderNode graphicsLayer to keep transitions gentle without relayout.
    val alphaState = animateFloatAsState(
        targetValue = targetAlpha,
        animationSpec = tween(durationMillis = 560, easing = LyricEase),
        label = "lyricAlpha",
    )
    val scaleState = animateFloatAsState(
        targetValue = if (active) 1.0f else inactiveRatio,
        animationSpec = tween(durationMillis = 640, easing = LyricEase),
        label = "lyricScale",
    )
    val floatLiftState = animateDpAsState(
        targetValue = if (active) (-4).dp else 0.dp,
        animationSpec = tween(durationMillis = 640, easing = LyricEase),
        label = "lyricFloat",
    )

    val blurModifier = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S && staticBlurDp > 0.dp) {
        Modifier.blur(staticBlurDp, edgeTreatment = BlurredEdgeTreatment.Unbounded)
    } else {
        Modifier
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .graphicsLayer {
                val scale = scaleState.value
                scaleX = scale
                scaleY = scale
                translationY = floatLiftState.value.toPx()
                alpha = if (active) 1f else alphaState.value
                transformOrigin = if (alignStart) {
                    TransformOrigin(0f, 0.5f)
                } else {
                    TransformOrigin.Center
                }
            }
            .then(blurModifier)
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = { onSeek(line.timeMs) },
            )
            .padding(horizontal = 8.dp, vertical = 5.dp),
        horizontalAlignment = if (alignStart) Alignment.Start else Alignment.CenterHorizontally,
    ) {
        val displayText = line.text.ifBlank { "···" }
        val lineHeightSp = (activeSize + 9).sp
        if (active) {
            if (line.timed && line.words.isNotEmpty()) {
                ActiveTimedLyricText(
                    words = line.words,
                    positionMsFlow = positionMsFlow,
                    fallbackPositionMs = fallbackPositionMs,
                    alignStart = alignStart,
                    fontSizeSp = activeSize,
                    fontWeightValue = lyricFontWeight,
                )
            } else {
                Text(
                    text = displayText,
                    color = Color.White,
                    style = TextStyle(
                        shadow = Shadow(
                            color = Color.White.copy(alpha = 0.55f),
                            blurRadius = 16f,
                        ),
                    ),
                    fontSize = activeSize.sp,
                    lineHeight = lineHeightSp,
                    letterSpacing = (-0.3).sp,
                    fontWeight = FontWeight(lyricFontWeight),
                    textAlign = if (alignStart) TextAlign.Start else TextAlign.Center,
                )
            }
        } else {
            Text(
                text = displayText,
                color = Color.White,
                fontSize = activeSize.sp,
                lineHeight = lineHeightSp,
                letterSpacing = (-0.3).sp,
                fontWeight = FontWeight((lyricFontWeight - 100).coerceIn(400, 800)),
                textAlign = if (alignStart) TextAlign.Start else TextAlign.Center,
            )
        }
        val secondaryText = when (lyricMode) {
            "trans" -> line.trans
            "roman" -> line.roman
            else -> ""
        }
        if (secondaryText.isNotBlank()) {
            // Keep the translation visually subordinate to the main line and in step with the user's lyric size.
            val secondarySize = (activeSize * 0.58f).coerceIn(13f, 16f)
            Spacer(Modifier.height(5.dp))
            Text(
                text = secondaryText,
                color = Color.White.copy(alpha = if (active) 0.84f else 0.72f),
                fontSize = secondarySize.sp,
                lineHeight = (secondarySize + 6f).sp,
                fontWeight = FontWeight.Medium,
                textAlign = if (alignStart) TextAlign.Start else TextAlign.Center,
            )
        }
    }
}

@Composable
private fun LyricsPane(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>?,
    onSeek: (Long) -> Unit,
    alignStart: Boolean,
    lyricFontSize: Int = 27,
    lyricFontWeight: Int = 800,
    blurEnabled: Boolean = true,
    lyricMode: String = "trans",
    onTapEmpty: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val lyrics: List<LyricLine> = playerState.lyrics
    val activeIndex = playerState.activeLyricIndex
    val listState = rememberLazyListState()
    var hasAnchoredInitial by remember(lyrics) { mutableStateOf(false) }
    LaunchedEffect(lyrics, activeIndex) {
        if (activeIndex < 0 || activeIndex >= lyrics.size) return@LaunchedEffect
        val targetKey = "$activeIndex-${lyrics[activeIndex].timeMs}"
        val layout = listState.layoutInfo
        val visible = layout.visibleItemsInfo.firstOrNull { it.key == targetKey || it.index == activeIndex }
        if (!hasAnchoredInitial) {
            hasAnchoredInitial = true
            listState.scrollToItem(index = activeIndex)
            return@LaunchedEffect
        }
        if (visible != null && abs(visible.offset) <= layout.viewportSize.height) {
            val delta = visible.offset.toFloat()
            if (abs(delta) > 2f) {
                listState.animateScrollBy(
                    value = delta,
                    animationSpec = tween(durationMillis = 720, easing = LyricEase),
                )
            }
        } else {
            listState.animateScrollToItem(index = activeIndex)
        }
    }
    BoxWithConstraints(
        modifier = modifier.then(
            if (onTapEmpty != null) {
                Modifier.clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = onTapEmpty,
                )
            } else {
                Modifier
            },
        ),
        contentAlignment = if (alignStart) Alignment.CenterStart else Alignment.Center,
    ) {
        if (lyrics.isEmpty()) {
            Text(
                text = "暂无滚动歌词",
                color = Color.White.copy(alpha = 0.42f),
                style = MaterialTheme.typography.titleMedium,
            )
        } else {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxSize()
                    .clipToBounds(),
                verticalArrangement = Arrangement.spacedBy(if (alignStart) 18.dp else 15.dp),
                contentPadding = PaddingValues(top = maxHeight * 0.38f, bottom = maxHeight * 0.56f),
            ) {
                if (activeIndex < 0) {
                    item(key = "interlude_dots") {
                        InterludeDots(alignStart = alignStart)
                    }
                }
                itemsIndexed(lyrics, key = { index, line -> "$index-${line.timeMs}" }) { index, line ->
                    val effectiveAnchor = if (activeIndex >= 0) activeIndex else -1
                    LyricRowItem(
                        line = line,
                        active = index == activeIndex,
                        isPast = activeIndex >= 0 && index < activeIndex,
                        distance = abs(index - effectiveAnchor),
                        hasActiveLine = activeIndex >= 0,
                        alignStart = alignStart,
                        lyricFontSize = lyricFontSize,
                        lyricFontWeight = lyricFontWeight,
                        blurEnabled = blurEnabled,
                        lyricMode = lyricMode,
                        positionMsFlow = positionMsFlow,
                        fallbackPositionMs = playerState.positionMs,
                        onSeek = onSeek,
                    )
                }
            }
        }
    }
}

private fun formatPaddedDuration(ms: Long): String {
    val totalSec = (ms / 1000).coerceAtLeast(0)
    val min = totalSec / 60
    val sec = totalSec % 60
    return "%02d:%02d".format(min, sec)
}

@Composable
private fun SaltProgressBar(
    playerState: PlayerUiState,
    positionMsFlow: StateFlow<Long>?,
    onSeek: (Long) -> Unit,
) {
    var dragging by remember { mutableStateOf(false) }
    var dragFraction by remember { mutableFloatStateOf(0f) }

    val positionMs = positionMsFlow?.collectAsState()?.value ?: playerState.positionMs
    val duration = playerState.durationMs.coerceAtLeast(1)
    val liveFraction = (positionMs.toFloat() / duration.toFloat()).coerceIn(0f, 1f)
    val fraction = if (dragging) dragFraction else liveFraction
    val barHeight by animateDpAsState(targetValue = if (dragging) 5.dp else 2.5.dp, label = "barHeight")
    val thumbSize by animateDpAsState(targetValue = if (dragging) 10.dp else 0.dp, label = "thumbSize")

    Column(modifier = Modifier.fillMaxWidth()) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(22.dp)
                .semantics {
                    progressBarRangeInfo = ProgressBarRangeInfo(fraction, 0f..1f)
                    setProgress { value ->
                        onSeek((value.coerceIn(0f, 1f) * duration).toLong())
                        true
                    }
                }
                .pointerInput(duration) {
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false)
                        val start = (down.position.x / size.width).coerceIn(0f, 1f)
                        dragging = true
                        dragFraction = start
                        val pointer = down.id
                        while (true) {
                            val event = awaitPointerEvent()
                            val change = event.changes.firstOrNull { it.id == pointer } ?: break
                            if (!change.pressed) break
                            dragFraction = (change.position.x / size.width).coerceIn(0f, 1f)
                            change.consume()
                        }
                        dragging = false
                        onSeek((dragFraction * duration).toLong())
                    }
                }
                .drawBehind {
                    val trackH = barHeight.toPx()
                    val y = (size.height - trackH) / 2f
                    val radius = CornerRadius(trackH / 2f, trackH / 2f)
                    drawRoundRect(
                        color = Color.White.copy(alpha = 0.20f),
                        topLeft = Offset(0f, y),
                        size = Size(size.width, trackH),
                        cornerRadius = radius,
                    )
                    val fillW = size.width * fraction
                    if (fillW > 0f) {
                        drawRoundRect(
                            color = Color.White.copy(alpha = 0.88f),
                            topLeft = Offset(0f, y),
                            size = Size(fillW, trackH),
                            cornerRadius = radius,
                        )
                    }
                    val thumbR = thumbSize.toPx() / 2f
                    if (thumbR > 0f) {
                        drawCircle(
                            color = Color.White,
                            radius = thumbR,
                            center = Offset(fillW.coerceIn(thumbR, (size.width - thumbR).coerceAtLeast(thumbR)), size.height / 2f),
                        )
                    }
                },
        )
        Row(modifier = Modifier.fillMaxWidth()) {
            val previewMs = if (dragging) (dragFraction * duration).toLong() else positionMs
            val tabularStyle: TextStyle = MaterialTheme.typography.labelSmall.copy(
                fontSize = 11.sp,
                fontFeatureSettings = "tnum",
            )
            Text(
                text = formatPaddedDuration(previewMs),
                color = Color.White.copy(alpha = 0.52f),
                style = tabularStyle,
            )
            Spacer(Modifier.weight(1f))
            Text(
                text = formatPaddedDuration(playerState.durationMs),
                color = Color.White.copy(alpha = 0.52f),
                style = tabularStyle,
            )
        }
    }
}

@Composable
private fun PrimaryTransportRow(
    onToggleImmersion: () -> Unit,
    playerState: PlayerUiState,
    onTogglePlay: () -> Unit,
    onNext: () -> Unit,
    onPrevious: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceEvenly,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(onClick = onPrevious) {
            Icon(
                imageVector = Icons.Rounded.SkipPrevious,
                contentDescription = "上一首",
                tint = Color.White,
                modifier = Modifier.size(30.dp),
            )
        }
        Box(
            modifier = Modifier.size(56.dp).clip(CircleShape).combinedClickable(
                onClick = onTogglePlay, onLongClick = onToggleImmersion,
                onLongClickLabel = "切换沉浸模式", role = androidx.compose.ui.semantics.Role.Button,
            ),
            contentAlignment = Alignment.Center,
        ) {
            if (playerState.buffering) {
                CircularProgressIndicator(
                    modifier = Modifier.size(28.dp),
                    strokeWidth = 2.8.dp,
                    color = Color.White,
                )
            } else {
                Icon(
                    imageVector = if (playerState.playing) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                    contentDescription = if (playerState.playing) "暂停" else "播放",
                    tint = Color.White,
                    modifier = Modifier.size(44.dp),
                )
            }
        }
        IconButton(onClick = onNext) {
            Icon(
                imageVector = Icons.Rounded.SkipNext,
                contentDescription = "下一首",
                tint = Color.White,
                modifier = Modifier.size(30.dp),
            )
        }
    }
}

@Composable
private fun SecondaryActionRow(
    playerState: PlayerUiState,
    onCycleRepeat: () -> Unit,
    onOpenQuality: () -> Unit,
    onOpenEffects: () -> Unit,
    onOpenQueue: () -> Unit,
    onOpenMore: () -> Unit,
    onOpenComments: () -> Unit = {},
) {
    val sc = SaltTheme.colors
    val activeTier = playerState.currentRoute?.level?.takeIf { it.isNotBlank() }?.let(::normalizeQualityTier)
    val qualityHighlighted = activeTier in listOf("lossless", "hires", "jymaster")
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(onClick = onCycleRepeat, modifier = Modifier.size(36.dp)) {
            Icon(
                imageVector = if (playerState.repeatMode == Player.REPEAT_MODE_ONE) {
                    Icons.Rounded.RepeatOne
                } else {
                    Icons.Rounded.Repeat
                },
                contentDescription = "播放顺序",
                tint = if (playerState.repeatMode == Player.REPEAT_MODE_OFF) {
                    Color.White.copy(alpha = 0.72f)
                } else {
                    sc.highlight
                },
                modifier = Modifier.size(20.dp),
            )
        }
        IconButton(onClick = onOpenQuality, modifier = Modifier.size(36.dp)) {
            Icon(
                imageVector = Icons.Rounded.HighQuality,
                contentDescription = "音质",
                tint = if (qualityHighlighted) sc.highlight else Color.White.copy(alpha = 0.72f),
                modifier = Modifier.size(20.dp),
            )
        }
        IconButton(onClick = onOpenEffects, modifier = Modifier.size(36.dp)) {
            Icon(
                imageVector = Icons.Rounded.GraphicEq,
                contentDescription = "音效",
                tint = if (abs(playerState.playbackSpeed - 1.0f) > 0.01f) sc.highlight else Color.White.copy(alpha = 0.72f),
                modifier = Modifier.size(20.dp),
            )
        }
        IconButton(onClick = onOpenComments, modifier = Modifier.size(36.dp)) {
            Icon(
                imageVector = Icons.Rounded.ChatBubbleOutline,
                contentDescription = "评论",
                tint = Color.White.copy(alpha = 0.72f),
                modifier = Modifier.size(20.dp),
            )
        }
        IconButton(onClick = onOpenQueue, modifier = Modifier.size(36.dp)) {
            Icon(
                imageVector = Icons.AutoMirrored.Rounded.QueueMusic,
                contentDescription = "播放列表",
                tint = Color.White.copy(alpha = 0.72f),
                modifier = Modifier.size(20.dp),
            )
        }
        IconButton(onClick = onOpenMore, modifier = Modifier.size(36.dp)) {
            Icon(
                imageVector = Icons.Rounded.MoreHoriz,
                contentDescription = "更多",
                tint = Color.White.copy(alpha = 0.72f),
                modifier = Modifier.size(22.dp),
            )
        }
    }
}

@Composable
private fun TrackDetailsPage(
    playerState: PlayerUiState,
    appearance: UiAppearanceState,
    onToggleKeepScreenOn: () -> Unit,
    immersive: Boolean,
    onToggleImmersion: () -> Unit,
    onOpenEffects: () -> Unit,
    onSwitchSource: () -> Unit,
    onOpenOutputDetail: () -> Unit,
) {
    val track = playerState.currentTrack
    val route = playerState.currentRoute
    val sc = SaltTheme.colors
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            DetailToggleTile(
                icon = Icons.Rounded.WbSunny,
                label = "播放界面保持屏幕唤醒",
                active = appearance.keepScreenOn,
                highlight = sc.highlight,
                onClick = onToggleKeepScreenOn,
                modifier = Modifier.weight(1f),
            )
            DetailToggleTile(
                icon = Icons.Rounded.VisibilityOff,
                label = "沉浸模式",
                active = immersive,
                highlight = sc.highlight,
                onClick = onToggleImmersion,
                modifier = Modifier.weight(1f),
            )
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            DetailToggleTile(
                icon = Icons.Rounded.Equalizer,
                label = "音频效果 (${String.format(java.util.Locale.ROOT, "%.2fx", playerState.playbackSpeed)})",
                active = abs(playerState.playbackSpeed - 1.0f) > 0.01f,
                highlight = sc.highlight,
                onClick = onOpenEffects,
                modifier = Modifier.weight(1f),
            )
            DetailToggleTile(
                icon = Icons.Rounded.SwapHoriz,
                label = "切换播放音源",
                active = false,
                highlight = sc.highlight,
                onClick = onSwitchSource,
                modifier = Modifier.weight(1f),
            )
        }

        GlassDetailCard(onClick = onOpenOutputDetail) {
            Text(
                text = "音频信息",
                color = Color.White,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(6.dp))
            val fmt = route?.format?.ifBlank { "STREAM" }?.uppercase() ?: "STREAM"
            val level = route?.level?.ifBlank { "未知" } ?: "未加载"
            val srcName = route?.sourceName?.ifBlank { track?.source?.uppercase() } ?: "在线流媒体"
            Text(
                text = "$fmt audio stream · $level",
                color = Color.White.copy(alpha = 0.58f),
                fontSize = 12.sp,
            )
            Text(
                text = "来源：$srcName   点击查看输出链路",
                color = Color.White.copy(alpha = 0.52f),
                fontSize = 12.sp,
            )
        }

        GlassDetailCard(onClick = null) {
            Text(
                text = "出自专辑",
                color = Color.White,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(10.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                CloudyCover(
                    url = track?.picUrl.orEmpty(),
                    modifier = Modifier.size(46.dp),
                    cornerRadius = 8,
                )
                Spacer(Modifier.width(12.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = track?.album.orEmpty().ifBlank { track?.name.orEmpty().ifBlank { "未知专辑" } },
                        color = Color.White,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = track?.artists.orEmpty().ifBlank { "未知专辑艺术家" },
                        color = Color.White.copy(alpha = 0.54f),
                        fontSize = 12.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        GlassDetailCard(onClick = null) {
            Text(
                text = "参与创作的艺术家",
                color = Color.White,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(10.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                CloudyCover(
                    url = track?.picUrl.orEmpty(),
                    modifier = Modifier.size(44.dp).clip(CircleShape),
                    cornerRadius = 22,
                )
                Spacer(Modifier.width(12.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = track?.artists.orEmpty().ifBlank { "未知艺术家" },
                        color = Color.White,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = track?.source?.uppercase()?.let { "$it · 在线曲库" } ?: "在线曲库",
                        color = Color.White.copy(alpha = 0.54f),
                        fontSize = 12.sp,
                    )
                }
            }
        }
    }
}

@Composable
private fun DetailToggleTile(
    icon: ImageVector,
    label: String,
    active: Boolean,
    highlight: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier.height(50.dp),
        shape = RoundedCornerShape(14.dp),
        color = if (active) highlight.copy(alpha = 0.24f) else Color.White.copy(alpha = 0.08f),
        border = BorderStroke(0.5.dp, if (active) highlight.copy(alpha = 0.5f) else Color.White.copy(alpha = 0.06f)),
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = label,
                tint = if (active) highlight else Color.White.copy(alpha = 0.86f),
                modifier = Modifier.size(18.dp),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                text = label,
                color = Color.White,
                fontSize = 12.sp,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun GlassDetailCard(
    onClick: (() -> Unit)?,
    content: @Composable () -> Unit,
) {
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = Color.White.copy(alpha = 0.08f),
        border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.06f)),
        onClick = onClick ?: {},
        enabled = onClick != null,
    ) {
        Column(modifier = Modifier.fillMaxWidth().padding(14.dp)) {
            content()
        }
    }
}

@Composable
private fun AudioEffectsDialog(
    playerState: PlayerUiState,
    onSelectSpeed: (Float) -> Unit,
    onOpenOutputDetail: () -> Unit,
    onDismiss: () -> Unit,
) {
    val sc = SaltTheme.colors
    val context = LocalContext.current
    val speeds = listOf(0.25f, 0.50f, 0.75f, 0.80f, 0.90f, 0.95f, 1.00f, 1.05f, 1.10f, 1.25f, 1.50f, 2.00f)

    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 560.dp),
            shape = RoundedCornerShape(24.dp),
            color = Color(0xF5141418),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.14f)),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "音频效果",
                        color = Color.White,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.weight(1f),
                    )
                    Surface(
                        shape = CircleShape,
                        color = Color.White.copy(alpha = 0.08f),
                        modifier = Modifier.size(34.dp),
                        onClick = onDismiss,
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(Icons.Rounded.Close, "关闭", tint = Color.White, modifier = Modifier.size(18.dp))
                        }
                    }
                }

                Surface(
                    shape = RoundedCornerShape(18.dp),
                    color = Color(0xFF1B1B20),
                    border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.08f)),
                ) {
                    Column(modifier = Modifier.fillMaxWidth().padding(14.dp)) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            speeds.forEach { spd ->
                                val selected = abs(playerState.playbackSpeed - spd) < 0.01f
                                Surface(
                                    shape = RoundedCornerShape(10.dp),
                                    color = if (selected) sc.highlight else Color.White.copy(alpha = 0.06f),
                                    onClick = { onSelectSpeed(spd) },
                                ) {
                                    Text(
                                        text = String.format(java.util.Locale.ROOT, "x%.2f", spd),
                                        color = if (selected) Color.White else Color.White.copy(alpha = 0.80f),
                                        fontSize = 12.sp,
                                        fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
                                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 9.dp),
                                    )
                                }
                            }
                        }

                        Spacer(Modifier.height(14.dp))
                        EffectsActionItem(
                            icon = Icons.Rounded.Equalizer,
                            iconTint = sc.highlight,
                            title = "系统均衡器",
                            sub = "Android Audio Effect",
                            onClick = {
                                val intent = Intent(AudioEffect.ACTION_DISPLAY_AUDIO_EFFECT_CONTROL_PANEL).apply {
                                    putExtra(AudioEffect.EXTRA_PACKAGE_NAME, context.packageName)
                                    putExtra(AudioEffect.EXTRA_CONTENT_TYPE, AudioEffect.CONTENT_TYPE_MUSIC)
                                }
                                runCatching {
                                    context.startActivity(intent)
                                }.onFailure {
                                    Toast.makeText(context, "当前设备未提供系统均衡器面板", Toast.LENGTH_SHORT).show()
                                }
                            },
                        )
                        HorizontalDivider(color = Color.White.copy(alpha = 0.07f))
                        EffectsActionItem(
                            icon = Icons.Rounded.GraphicEq,
                            iconTint = Color.White,
                            title = "音频输出链路详情",
                            sub = "查看解码采样率、声道与核心输出",
                            onClick = onOpenOutputDetail,
                        )
                        HorizontalDivider(color = Color.White.copy(alpha = 0.07f))
                        EffectsActionItem(
                            icon = Icons.Rounded.Refresh,
                            iconTint = Color.White,
                            title = "恢复原速播放 (x1.00)",
                            sub = "当前倍速：${String.format(java.util.Locale.ROOT, "x%.2f", playerState.playbackSpeed)}",
                            onClick = { onSelectSpeed(1.0f) },
                        )

                        Spacer(Modifier.height(10.dp))
                        Text(
                            text = "已适配 Media3 音频会话与系统/第三方均衡器（如 Poweramp Equalizer）接入。",
                            color = Color.White.copy(alpha = 0.45f),
                            fontSize = 11.sp,
                            lineHeight = 15.sp,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun EffectsActionItem(
    icon: ImageVector,
    iconTint: Color,
    title: String,
    sub: String,
    onClick: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 11.dp, horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, contentDescription = null, tint = iconTint, modifier = Modifier.size(21.dp))
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(text = title, color = Color.White, fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Text(text = sub, color = Color.White.copy(alpha = 0.52f), fontSize = 11.sp)
        }
        Icon(
            Icons.AutoMirrored.Rounded.KeyboardArrowRight,
            contentDescription = null,
            tint = Color.White.copy(alpha = 0.45f),
            modifier = Modifier.size(18.dp),
        )
    }
}

@Composable
private fun AudioOutputDetailDialog(
    playerState: PlayerUiState,
    onDismiss: () -> Unit,
) {
    val track = playerState.currentTrack
    val route = playerState.currentRoute
    val fmt = route?.format?.ifBlank { "STREAM" }?.uppercase() ?: "STREAM"
    val level = route?.level?.ifBlank { "未知" } ?: "未加载"
    val srcName = route?.sourceName?.ifBlank { track?.source?.uppercase() } ?: "聚合引擎"
    fun measurement(value: Int, unit: String) = if (value > 0) "$value $unit" else "未知"

    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 560.dp),
            shape = RoundedCornerShape(24.dp),
            color = Color(0xF5121216),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.14f)),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "输出",
                        color = Color.White,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.weight(1f),
                    )
                    Surface(
                        shape = CircleShape,
                        color = Color.White.copy(alpha = 0.08f),
                        modifier = Modifier.size(34.dp),
                        onClick = onDismiss,
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Icon(Icons.Rounded.Close, "关闭", tint = Color.White, modifier = Modifier.size(18.dp))
                        }
                    }
                }

                OutputTimelineRow(
                    title = "源音频信息",
                    icon = Icons.Rounded.Album,
                    lines = listOf(
                        "曲目 ${track?.name.orEmpty().ifBlank { "未知曲目" }}",
                        "音源 $srcName",
                        "编码 $fmt · $level",
                    ),
                )
                OutputTimelineRow(
                    title = "CLOUDY CORE",
                    icon = Icons.Rounded.GraphicEq,
                    lines = listOf(
                        "核心版本 "+playerState.coreVersion.ifBlank { "未知" },
                        "解码引擎 Media3 ExoPlayer 1.5.1",
                        "变速设置 ${String.format(java.util.Locale.ROOT, "x%.2f", playerState.playbackSpeed)}",
                        "状态 ${if (playerState.playing) "正在输出音频流" else "已暂停"}",
                    ),
                )
                OutputTimelineRow(
                    title = "流通道信息",
                    icon = Icons.Rounded.Equalizer,
                    lines = listOf(
                        "采样率 " + measurement(playerState.sampleRate, "Hz"),
                        "音轨码率 " + measurement(playerState.bitrate / 1000, "kbps"),
                        "声道 " + measurement(playerState.channels, "ch"),
                    ),
                )
                OutputTimelineRow(
                    title = "数字信号输出",
                    icon = Icons.Rounded.Speaker,
                    isLast = true,
                    lines = listOf(
                        "音频输出模式 AudioTrack (USAGE_MEDIA)",
                        "音频焦点管理 已启用",
                    ),
                )
            }
        }
    }
}

@Composable
private fun OutputTimelineRow(
    title: String,
    icon: ImageVector,
    lines: List<String>,
    isLast: Boolean = false,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min),
        verticalAlignment = Alignment.Top,
    ) {
        Text(
            text = title,
            color = Color.White,
            fontSize = 13.sp,
            fontWeight = FontWeight.Medium,
            textAlign = TextAlign.End,
            modifier = Modifier.width(86.dp).padding(top = 10.dp),
        )
        Spacer(Modifier.width(12.dp))
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.fillMaxHeight(),
        ) {
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .clip(CircleShape)
                    .border(1.dp, Color.White.copy(alpha = 0.25f), CircleShape)
                    .background(Color.White.copy(alpha = 0.05f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(icon, contentDescription = null, tint = Color.White, modifier = Modifier.size(19.dp))
            }
            if (!isLast) {
                Box(
                    modifier = Modifier
                        .width(1.dp)
                        .weight(1f)
                        .background(Color.White.copy(alpha = 0.18f)),
                )
            }
        }
        Spacer(Modifier.width(12.dp))
        Column(
            modifier = Modifier
                .weight(1f)
                .padding(top = 2.dp, bottom = 10.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            lines.forEach { line ->
                Text(
                    text = line,
                    color = Color.White.copy(alpha = 0.72f),
                    fontSize = 12.sp,
                    lineHeight = 17.sp,
                )
            }
        }
    }
}

@Composable
private fun NowPlayingMoreDialog(
    playerState: PlayerUiState,
    appearance: UiAppearanceState,
    onToggleKeepScreenOn: (Boolean) -> Unit,
    onToggleHideControls: (Boolean) -> Unit,
    onOpenEffects: () -> Unit,
    onOpenOutputDetail: () -> Unit,
    onSwitchSource: () -> Unit,
    onStartHeartMode: () -> Unit = {},
    onDismissNowPlaying: () -> Unit,
    onDismiss: () -> Unit,
) {
    val track = playerState.currentTrack
    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 520.dp),
            shape = RoundedCornerShape(22.dp),
            color = Color(0xF5191920),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.14f)),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth().padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CloudyCover(track?.picUrl.orEmpty(), Modifier.size(44.dp), 8)
                    Spacer(Modifier.width(12.dp))
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = track?.name.orEmpty().ifBlank { "暂无播放" },
                            color = Color.White,
                            fontSize = 15.sp,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = track?.artists.orEmpty().ifBlank { "Cloudy Multi" },
                            color = Color.White.copy(alpha = 0.56f),
                            fontSize = 12.sp,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, "关闭", tint = Color.White.copy(alpha = 0.75f))
                    }
                }
                HorizontalDivider(color = Color.White.copy(alpha = 0.08f))
                EffectsActionItem(
                    icon = Icons.Rounded.Equalizer,
                    iconTint = SaltTheme.colors.highlight,
                    title = "音频效果与倍速",
                    sub = "当前 ${String.format(java.util.Locale.ROOT, "x%.2f", playerState.playbackSpeed)} · 系统均衡器",
                    onClick = onOpenEffects,
                )
                EffectsActionItem(
                    icon = Icons.Rounded.Speaker,
                    iconTint = Color.White,
                    title = "音频输出信息",
                    sub = "查看源编码、码率与输出链路",
                    onClick = onOpenOutputDetail,
                )
                EffectsActionItem(
                    icon = Icons.Rounded.SwapHoriz,
                    iconTint = Color.White,
                    title = "切换下一播放音源",
                    sub = playerState.currentRoute?.sourceName.orEmpty().ifBlank { "跨源自动换源" },
                    onClick = onSwitchSource,
                )
                EffectsActionItem(
                    icon = Icons.Rounded.Favorite,
                    iconTint = Color(0xFFFF6B81),
                    title = "心动模式",
                    sub = "从喜欢的歌曲出发，持续推荐相似歌曲",
                    onClick = onStartHeartMode,
                )
                Row(
                    modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp, horizontal = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.Rounded.WbSunny, null, tint = Color.White, modifier = Modifier.size(20.dp))
                    Spacer(Modifier.width(12.dp))
                    Text("播放页保持屏幕常亮", color = Color.White, fontSize = 14.sp, modifier = Modifier.weight(1f))
                    Switch(checked = appearance.keepScreenOn, onCheckedChange = onToggleKeepScreenOn)
                }
                Row(
                    modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp, horizontal = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.Rounded.VisibilityOff, null, tint = Color.White, modifier = Modifier.size(20.dp))
                    Spacer(Modifier.width(12.dp))
                    Text("隐藏歌词控制面板", color = Color.White, fontSize = 14.sp, modifier = Modifier.weight(1f))
                    Switch(checked = appearance.hideLyricControls, onCheckedChange = onToggleHideControls)
                }
                HorizontalDivider(color = Color.White.copy(alpha = 0.08f))
                EffectsActionItem(
                    icon = Icons.Rounded.ExpandMore,
                    iconTint = Color.White.copy(alpha = 0.8f),
                    title = "收起播放页",
                    sub = "返回主界面",
                    onClick = onDismissNowPlaying,
                )
            }
        }
    }
}

@Composable
private fun QualityPickerDialog(
    playerState: PlayerUiState,
    onSelectTier: (String) -> Unit,
    onSelectOption: (SourceQualityOption) -> Unit,
    onRefresh: () -> Unit,
    onDismiss: () -> Unit,
) {
    val sc = SaltTheme.colors
    val haptic = LocalHapticFeedback.current
    val grouped = remember(playerState.trackQualities) { groupQualityOptionsByTier(playerState.trackQualities) }
    val activeRoute = playerState.currentRoute
    val activeTier = activeRoute?.level?.takeIf { it.isNotBlank() }?.let(::normalizeQualityTier)
    var expandedTier by remember(playerState.currentTrack?.id) { mutableStateOf<String?>(null) }

    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .widthIn(max = 520.dp),
            shape = RoundedCornerShape(22.dp),
            color = Color(0xF5191920),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.14f)),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth().padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = "音质选择",
                            color = Color.White,
                            fontSize = 17.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = when {
                                playerState.qualitiesLoading -> "正在探测可用音源…"
                                grouped.isEmpty() -> "暂未探测到音源，可点右侧刷新"
                                else -> "点击按优先级切换，长按指定音源"
                            },
                            color = Color.White.copy(alpha = 0.56f),
                            fontSize = 11.5.sp,
                        )
                    }
                    IconButton(onClick = onRefresh) {
                        if (playerState.qualitiesLoading) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(16.dp),
                                color = Color.White,
                                strokeWidth = 2.dp,
                            )
                        } else {
                            Icon(Icons.Rounded.Refresh, "重新探测音质", tint = Color.White.copy(alpha = 0.78f))
                        }
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, "关闭", tint = Color.White.copy(alpha = 0.78f))
                    }
                }
                HorizontalDivider(color = Color.White.copy(alpha = 0.08f))

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    STANDARD_QUALITY_TIERS.forEach { tier ->
                        val tierOpts = grouped[tier.level].orEmpty()
                        if (tierOpts.isEmpty() && activeTier != tier.level) return@forEach
                        val best = tierOpts.firstOrNull()
                        val isActiveTier = activeTier == tier.level
                        val activeOpt = tierOpts.firstOrNull { opt ->
                            opt.active || (activeRoute != null &&
                                activeRoute.sourceId == opt.sourceId &&
                                activeRoute.level.equals(opt.level, ignoreCase = true))
                        }
                        val expanded = expandedTier == tier.level && tierOpts.isNotEmpty()

                        Surface(
                            shape = RoundedCornerShape(14.dp),
                            color = if (isActiveTier) sc.highlight.copy(alpha = 0.16f) else Color.White.copy(alpha = 0.06f),
                            border = BorderStroke(
                                0.5.dp,
                                if (isActiveTier) sc.highlight.copy(alpha = 0.5f) else Color.White.copy(alpha = 0.08f),
                            ),
                        ) {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .combinedClickable(
                                            enabled = tierOpts.isNotEmpty(),
                                            onClick = { onSelectTier(tier.level) },
                                            onLongClick = {
                                                if (tierOpts.isNotEmpty()) {
                                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                                    expandedTier = if (expandedTier == tier.level) null else tier.level
                                                }
                                            },
                                        )
                                        .padding(horizontal = 14.dp, vertical = 12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = tier.label,
                                            color = if (isActiveTier) sc.highlight else Color.White,
                                            fontSize = 14.5.sp,
                                            fontWeight = FontWeight.Medium,
                                        )
                                        val sub = when {
                                            activeOpt != null -> "${activeOpt.sourceName} · 长按选源"
                                            tierOpts.size > 1 -> "默认 ${best?.sourceName.orEmpty()} · 长按选 ${tierOpts.size} 个源"
                                            tierOpts.size == 1 -> "${best?.sourceName.orEmpty()} · 长按查看源"
                                            playerState.qualitiesLoading -> "探测可用音源中…"
                                            else -> activeRoute?.sourceName?.ifBlank { "当前音源" } ?: "当前音源"
                                        }
                                        Text(
                                            text = sub,
                                            color = Color.White.copy(alpha = 0.54f),
                                            fontSize = 11.5.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (tierOpts.size > 1) {
                                        Text(
                                            text = "${tierOpts.size}源",
                                            color = Color.White.copy(alpha = 0.65f),
                                            fontSize = 11.sp,
                                            modifier = Modifier.padding(end = 8.dp),
                                        )
                                    }
                                    if (isActiveTier) {
                                        Icon(
                                            imageVector = Icons.Rounded.Check,
                                            contentDescription = "当前音质",
                                            tint = sc.highlight,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    }
                                }
                                if (expanded) {
                                    HorizontalDivider(color = Color.White.copy(alpha = 0.08f))
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 10.dp, vertical = 6.dp),
                                        verticalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        tierOpts.forEach { opt ->
                                            val optActive = opt.active || (activeRoute != null &&
                                                activeRoute.sourceId == opt.sourceId &&
                                                activeRoute.level.equals(opt.level, ignoreCase = true))
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .clip(RoundedCornerShape(10.dp))
                                                    .background(
                                                        if (optActive) sc.highlight.copy(alpha = 0.18f) else Color.White.copy(alpha = 0.04f),
                                                    )
                                                    .clickable { onSelectOption(opt) }
                                                    .padding(horizontal = 12.dp, vertical = 9.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                            ) {
                                                Text(
                                                    text = opt.sourceName.ifBlank { opt.sourceId },
                                                    color = if (optActive) sc.highlight else Color.White,
                                                    fontSize = 13.sp,
                                                    fontWeight = if (optActive) FontWeight.SemiBold else FontWeight.Normal,
                                                    modifier = Modifier.weight(1f),
                                                )
                                                val badgeText = if (opt.sourceId == "qq" && normalizeQualityTier(opt.level) == "lossless") {
                                                    "SQ FLAC"
                                                } else {
                                                    opt.format.ifBlank { opt.level }.uppercase()
                                                }
                                                Text(
                                                    text = badgeText,
                                                    color = Color.White.copy(alpha = 0.58f),
                                                    fontSize = 11.sp,
                                                    modifier = Modifier.padding(end = 8.dp),
                                                )
                                                if (optActive) {
                                                    Icon(
                                                        imageVector = Icons.Rounded.Check,
                                                        contentDescription = null,
                                                        tint = sc.highlight,
                                                        modifier = Modifier.size(16.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
fun NowPlayingQueueDialog(queue: List<Track>, currentIndex: Int, onDismiss: () -> Unit, onSelect: (Int) -> Unit) {
    val sc = SaltTheme.colors
    val listState = rememberLazyListState()
    var entered by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { entered = true }
    LaunchedEffect(currentIndex, queue.size) {
        if (currentIndex in queue.indices) listState.animateScrollToItem(currentIndex)
    }
    val sheetAlpha by animateFloatAsState(if (entered) 1f else 0f, tween(200), label = "queueAlpha")
    val sheetSlide by animateDpAsState(if (entered) 0.dp else 28.dp, tween(240, easing = FastOutSlowInEasing), label = "queueSlide")

    Dialog(onDismissRequest = onDismiss) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .height(520.dp)
                .widthIn(max = 560.dp)
                .graphicsLayer {
                    alpha = sheetAlpha
                    translationY = sheetSlide.toPx()
                },
            shape = RoundedCornerShape(22.dp),
            color = Color(0xF51D1D24),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.14f)),
        ) {
            Column(Modifier.fillMaxSize().padding(horizontal = 16.dp, vertical = 12.dp)) {
                Box(
                    Modifier
                        .align(Alignment.CenterHorizontally)
                        .width(34.dp)
                        .height(4.dp)
                        .clip(CircleShape)
                        .background(Color.White.copy(alpha = 0.30f)),
                )
                Row(
                    Modifier.fillMaxWidth().padding(top = 12.dp, bottom = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text("播放队列", color = Color.White, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                        Text("${queue.size} 首歌曲", color = Color.White.copy(alpha = 0.56f), style = MaterialTheme.typography.labelMedium)
                    }
                    IconButton(onClick = onDismiss) {
                        Icon(Icons.Rounded.Close, "关闭", tint = Color.White.copy(alpha = 0.75f))
                    }
                }
                if (queue.isEmpty()) {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        Text("队列为空", color = Color.White.copy(alpha = 0.58f))
                    }
                } else {
                    LazyColumn(state = listState, verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        itemsIndexed(queue, key = { i, t -> "$i-${t.source}-${t.id}" }) { index, track ->
                            val selected = index == currentIndex
                            Row(
                                Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(12.dp))
                                    .background(if (selected) sc.highlight.copy(alpha = 0.18f) else Color.Transparent)
                                    .clickable { onSelect(index) }
                                    .padding(horizontal = 10.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                if (selected) {
                                    Icon(Icons.Rounded.GraphicEq, "正在播放", Modifier.size(17.dp), tint = sc.highlight)
                                } else {
                                    Text(
                                        text = "${index + 1}",
                                        modifier = Modifier.width(22.dp),
                                        color = Color.White.copy(alpha = 0.42f),
                                        style = MaterialTheme.typography.labelMedium,
                                        textAlign = TextAlign.Center,
                                    )
                                }
                                Spacer(Modifier.width(10.dp))
                                CloudyCover(track.picUrl, Modifier.size(42.dp), 8)
                                Spacer(Modifier.width(10.dp))
                                Column(Modifier.weight(1f)) {
                                    Text(
                                        text = track.name.ifBlank { "未知曲目" },
                                        color = if (selected) sc.highlight else Color.White,
                                        style = MaterialTheme.typography.bodyMedium,
                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = track.artists.ifBlank { "未知歌手" },
                                        color = Color.White.copy(alpha = 0.58f),
                                        style = MaterialTheme.typography.bodySmall,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
