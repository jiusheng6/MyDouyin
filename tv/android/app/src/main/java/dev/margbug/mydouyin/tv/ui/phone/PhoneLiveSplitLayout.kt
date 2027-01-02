package dev.margbug.mydouyin.tv.ui.phone

import android.content.Context
import android.content.SharedPreferences
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent

internal const val PHONE_LIVE_LAYOUT_PREFS = "phone_live_layout"

internal const val LIVE_PORTRAIT_DIVIDER_TAG = "phone_live_portrait_divider"
internal const val LIVE_LANDSCAPE_DIVIDER_TAG = "phone_live_landscape_divider"
internal const val LIVE_SIDEBAR_TAG = "phone_live_sidebar"
internal const val LIVE_SIDEBAR_TOGGLE_TAG = "phone_live_sidebar_toggle"
internal const val LIVE_SIDEBAR_CLOSE_TAG = "phone_live_sidebar_close"

internal const val LIVE_PORTRAIT_MIN_RATIO = 0.25f
internal const val LIVE_PORTRAIT_MAX_RATIO = 0.75f
internal val LIVE_PORTRAIT_DIVIDER_HEIGHT = 18.dp
internal val LIVE_PORTRAIT_MIN_STAGE_DP = 140.dp
internal val LIVE_PORTRAIT_MIN_PANEL_DP = 160.dp

internal const val LIVE_LANDSCAPE_DEFAULT_SIDEBAR_RATIO = 0.30f
internal const val LIVE_LANDSCAPE_MIN_SIDEBAR_RATIO = 0.24f
internal const val LIVE_LANDSCAPE_MAX_SIDEBAR_RATIO = 0.45f
internal val LIVE_LANDSCAPE_DEFAULT_MAX_DP = 360.dp
internal val LIVE_LANDSCAPE_MIN_SIDEBAR_DP = 256.dp
internal val LIVE_LANDSCAPE_MAX_SIDEBAR_DP = 440.dp
internal val LIVE_LANDSCAPE_MIN_STAGE_DP = 260.dp
internal val LIVE_LANDSCAPE_DIVIDER_WIDTH = 14.dp
internal val LIVE_SIDE_BY_SIDE_MIN_WIDTH = 540.dp
internal val VIDEO_SIDE_BY_SIDE_MIN_WIDTH = 700.dp

/**
 * The PC-style split when wide enough: a live room's chat beside it on any landscape screen (#1247), a video's 简介 and
 * 评论 on a tablet alone (#1937, iOS `.landscapeSplit`), since a landscape phone shows the video full screen.
 */
internal fun isSideBySide(live: Boolean, station: Boolean, tablet: Boolean, width: Dp, height: Dp): Boolean =
    !station && width > height && if (live) width >= LIVE_SIDE_BY_SIDE_MIN_WIDTH else tablet && width >= VIDEO_SIDE_BY_SIDE_MIN_WIDTH

internal fun clampPortraitLiveRatio(ratio: Float): Float =
    if (ratio.isFinite()) ratio.coerceIn(LIVE_PORTRAIT_MIN_RATIO, LIVE_PORTRAIT_MAX_RATIO) else 0.5f

internal fun clampLandscapeSidebarRatio(ratio: Float): Float =
    if (ratio.isFinite()) ratio.coerceIn(LIVE_LANDSCAPE_MIN_SIDEBAR_RATIO, LIVE_LANDSCAPE_MAX_SIDEBAR_RATIO)
    else LIVE_LANDSCAPE_DEFAULT_SIDEBAR_RATIO

/** Portrait stage height for live rooms: default aspect until dragged, then clamped ratio with safe min heights. */
internal fun livePortraitStageHeight(
    width: Dp,
    totalHeight: Dp,
    videoAspect: Float,
    grid: Boolean,
    customRatio: Float?,
): Dp {
    if (customRatio == null) return phoneLongStageHeight(width, totalHeight, videoAspect, grid)
    val clamped = clampPortraitLiveRatio(customRatio)
    val maxAllowed = (totalHeight - LIVE_PORTRAIT_DIVIDER_HEIGHT - LIVE_PORTRAIT_MIN_PANEL_DP)
        .coerceAtLeast(LIVE_PORTRAIT_MIN_STAGE_DP)
    val minAllowed = LIVE_PORTRAIT_MIN_STAGE_DP.coerceAtMost(maxAllowed)
    return (totalHeight * clamped).coerceIn(minAllowed, maxAllowed)
}

/** Width of the right chat/info sidebar in landscape live mode, clamped so the video stays generous. */
internal fun liveLandscapeSidebarWidth(totalWidth: Dp, customRatio: Float?): Dp {
    val ratio = clampLandscapeSidebarRatio(customRatio ?: LIVE_LANDSCAPE_DEFAULT_SIDEBAR_RATIO)
    val cap = if (customRatio == null) LIVE_LANDSCAPE_DEFAULT_MAX_DP else LIVE_LANDSCAPE_MAX_SIDEBAR_DP
    val maxByStage = (totalWidth - LIVE_LANDSCAPE_DIVIDER_WIDTH - LIVE_LANDSCAPE_MIN_STAGE_DP)
        .coerceAtLeast(LIVE_LANDSCAPE_MIN_SIDEBAR_DP)
    val maxAllowed = minOf(cap, maxByStage)
    val minAllowed = LIVE_LANDSCAPE_MIN_SIDEBAR_DP.coerceAtMost(maxAllowed)
    return (totalWidth * ratio).coerceIn(minAllowed, maxAllowed)
}

/** Persisted split proportions and sidebar visibility for Android phone/tablet live rooms (#1247) and tablet videos (#1937). */
internal class PhoneLiveLayoutPrefs(private val prefs: SharedPreferences) {
    var portraitStageRatio by mutableStateOf(readRatio(KEY_PORTRAIT_RATIO, ::clampPortraitLiveRatio))
        private set
    var landscapeSidebarRatio by mutableStateOf(readRatio(KEY_LANDSCAPE_SIDEBAR_RATIO, ::clampLandscapeSidebarRatio))
        private set
    var landscapeSidebarOpen by mutableStateOf(prefs.getBoolean(KEY_LANDSCAPE_SIDEBAR_OPEN, true))
        private set

    /** A video's own, so that folding away a live room's chat leaves 简介 and 评论 beside videos (#1937). */
    var videoSidebarOpen by mutableStateOf(prefs.getBoolean(KEY_VIDEO_SIDEBAR_OPEN, true))
        private set

    fun updatePortraitRatio(ratio: Float) {
        val clamped = clampPortraitLiveRatio(ratio)
        portraitStageRatio = clamped
        prefs.edit().putFloat(KEY_PORTRAIT_RATIO, clamped).apply()
    }

    fun resetPortraitRatio() {
        portraitStageRatio = null
        prefs.edit().remove(KEY_PORTRAIT_RATIO).apply()
    }

    fun updateLandscapeSidebarRatio(ratio: Float) {
        val clamped = clampLandscapeSidebarRatio(ratio)
        landscapeSidebarRatio = clamped
        prefs.edit().putFloat(KEY_LANDSCAPE_SIDEBAR_RATIO, clamped).apply()
    }

    fun resetLandscapeSidebarRatio() {
        landscapeSidebarRatio = null
        prefs.edit().remove(KEY_LANDSCAPE_SIDEBAR_RATIO).apply()
    }

    fun updateLandscapeSidebarOpen(open: Boolean) {
        if (landscapeSidebarOpen == open) return
        landscapeSidebarOpen = open
        prefs.edit().putBoolean(KEY_LANDSCAPE_SIDEBAR_OPEN, open).apply()
    }

    fun updateVideoSidebarOpen(open: Boolean) {
        if (videoSidebarOpen == open) return
        videoSidebarOpen = open
        prefs.edit().putBoolean(KEY_VIDEO_SIDEBAR_OPEN, open).apply()
    }

    private fun readRatio(key: String, clamp: (Float) -> Float): Float? {
        if (!prefs.contains(key)) return null
        val raw = prefs.getFloat(key, -1f)
        return if (raw.isFinite() && raw > 0f) clamp(raw) else null
    }

    companion object {
        private const val KEY_PORTRAIT_RATIO = "portrait_stage_ratio"
        private const val KEY_LANDSCAPE_SIDEBAR_RATIO = "landscape_sidebar_ratio"
        private const val KEY_LANDSCAPE_SIDEBAR_OPEN = "landscape_sidebar_open"
        private const val KEY_VIDEO_SIDEBAR_OPEN = "video_sidebar_open"

        fun from(context: Context): PhoneLiveLayoutPrefs =
            PhoneLiveLayoutPrefs(context.applicationContext.getSharedPreferences(PHONE_LIVE_LAYOUT_PREFS, Context.MODE_PRIVATE))
    }
}

@Composable
internal fun rememberPhoneLiveLayoutPrefs(context: Context): PhoneLiveLayoutPrefs =
    remember(context.applicationContext) { PhoneLiveLayoutPrefs.from(context) }

/** Draggable split divider shared by portrait (top/bottom) and landscape (left/right) layouts. */
@Composable
internal fun LiveSplitHandle(
    verticalDrag: Boolean,
    currentRatio: Float,
    range: ClosedFloatingPointRange<Float>,
    tag: String,
    description: String,
    dragging: Boolean,
    onDragStart: () -> Unit,
    onDragDeltaPx: (Float) -> Unit,
    onDragEnd: () -> Unit,
    onSetRatio: (Float) -> Unit,
    onReset: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val bg = when {
        verticalDrag -> if (tokens.isDark) tokens.canvas else tokens.surface
        tokens.isDark -> Color(0xFF0E0E10)
        else -> tokens.well
    }
    val pillColor = if (dragging) accent else tokens.textTertiary.copy(alpha = 0.48f)
    val start by rememberUpdatedState(onDragStart)
    val delta by rememberUpdatedState(onDragDeltaPx)
    val end by rememberUpdatedState(onDragEnd)
    val reset by rememberUpdatedState(onReset)
    val setRatio by rememberUpdatedState(onSetRatio)

    val sizeMod = if (verticalDrag) {
        Modifier.fillMaxWidth().height(LIVE_PORTRAIT_DIVIDER_HEIGHT)
    } else {
        Modifier.width(LIVE_LANDSCAPE_DIVIDER_WIDTH).fillMaxHeight()
    }
    val dragMod = if (verticalDrag) {
        Modifier.pointerInput(Unit) {
            detectVerticalDragGestures(
                onDragStart = { start() },
                onDragEnd = { end() },
                onDragCancel = { end() },
                onVerticalDrag = { change, amount -> change.consume(); delta(amount) },
            )
        }
    } else {
        Modifier.pointerInput(Unit) {
            detectHorizontalDragGestures(
                onDragStart = { start() },
                onDragEnd = { end() },
                onDragCancel = { end() },
                onHorizontalDrag = { change, amount -> change.consume(); delta(amount) },
            )
        }
    }

    Box(
        modifier
            .then(sizeMod)
            .background(bg)
            .testTag(tag)
            .semantics {
                contentDescription = description
                progressBarRangeInfo = ProgressBarRangeInfo(currentRatio.coerceIn(range.start, range.endInclusive), range)
                setProgress { value -> setRatio(value.coerceIn(range.start, range.endInclusive)); true }
            }
            .pointerInput(Unit) { detectTapGestures(onDoubleTap = { reset() }) }
            .then(dragMod),
        contentAlignment = Alignment.Center,
    ) {
        if (verticalDrag) {
            Box(Modifier.align(Alignment.TopCenter).fillMaxWidth().height(0.5.dp).background(tokens.hairline))
        }
        val pillMod = if (verticalDrag) {
            Modifier.size(width = if (dragging) 48.dp else 36.dp, height = 4.dp)
        } else {
            Modifier.size(width = 4.dp, height = if (dragging) 48.dp else 36.dp)
        }
        Box(pillMod.clip(CircleShape).background(pillColor))
    }
}
