package dev.margbug.mydouyin.tv.ui.phone

import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/** 顶部导航栏 over the swipe feed (#1032): the whole bar, its search button alone, or nothing. */
internal enum class OverlayTopBar(val label: String) {
    SHOW("显示"),
    SEARCH_ONLY("仅保留搜索"),
    HIDDEN("全部隐藏"),
}

/**
 * What the phone swipe feed shows over the picture and how strongly (#1032): an OLED screen showing the same white
 * bars for hours burns them in, so each one can be hidden or faded down to [MIN_OVERLAY_ALPHA].
 */
internal data class OverlayAppearance(
    val topBar: OverlayTopBar = OverlayTopBar.SHOW,
    val topAlpha: Float = 1f,
    val railShown: Boolean = true,
    val railAlpha: Float = 1f,
    val captionShown: Boolean = true,
    val captionAlpha: Float = 1f,
) {
    val isDefault: Boolean get() = this == OverlayAppearance()

    fun normalized(): OverlayAppearance = copy(
        topAlpha = topAlpha.coerceIn(MIN_OVERLAY_ALPHA, 1f),
        railAlpha = railAlpha.coerceIn(MIN_OVERLAY_ALPHA, 1f),
        captionAlpha = captionAlpha.coerceIn(MIN_OVERLAY_ALPHA, 1f),
    )
}

/** Faint enough to stop burning in, still enough to find the control. */
internal const val MIN_OVERLAY_ALPHA = 0.1f

internal const val SHORT_RAIL_TAG = "short_rail"
internal const val SHORT_CAPTION_TAG = "short_caption"

/**
 * The feed's overlay appearance and quadrant gestures, kept on this device. [topPeek] is not kept: it is the header
 * a back press brings back over a feed whose header the user hid, so hiding it never leaves them without a way out.
 */
internal class PhoneOverlayPrefs(private val prefs: SharedPreferences) {
    var appearance by mutableStateOf(readAppearance())
        private set

    var gestures by mutableStateOf(readGestures())
        private set

    var topPeek by mutableStateOf(false)

    fun updateAppearance(transform: (OverlayAppearance) -> OverlayAppearance) {
        val next = transform(appearance).normalized()
        if (next == appearance) return
        appearance = next
        prefs.edit()
            .putString(KEY_TOP_BAR, next.topBar.name)
            .putFloat(KEY_TOP_ALPHA, next.topAlpha)
            .putBoolean(KEY_RAIL_SHOWN, next.railShown)
            .putFloat(KEY_RAIL_ALPHA, next.railAlpha)
            .putBoolean(KEY_CAPTION_SHOWN, next.captionShown)
            .putFloat(KEY_CAPTION_ALPHA, next.captionAlpha)
            .apply()
    }

    fun resetAppearance() = updateAppearance { OverlayAppearance() }

    fun updateGestures(transform: (QuadrantGestures) -> QuadrantGestures) {
        val next = transform(gestures)
        if (next == gestures) return
        gestures = next
        prefs.edit().apply {
            putBoolean(KEY_GESTURES_ON, next.enabled)
            for (slot in GestureSlot.all) putString(slotKey(slot), next.actionFor(slot).name)
        }.apply()
    }

    fun resetGestures() = updateGestures { QuadrantGestures() }

    private fun readAppearance() = OverlayAppearance(
        topBar = OverlayTopBar.entries.firstOrNull { it.name == prefs.getString(KEY_TOP_BAR, null) } ?: OverlayTopBar.SHOW,
        topAlpha = prefs.getFloat(KEY_TOP_ALPHA, 1f),
        railShown = prefs.getBoolean(KEY_RAIL_SHOWN, true),
        railAlpha = prefs.getFloat(KEY_RAIL_ALPHA, 1f),
        captionShown = prefs.getBoolean(KEY_CAPTION_SHOWN, true),
        captionAlpha = prefs.getFloat(KEY_CAPTION_ALPHA, 1f),
    ).normalized()

    private fun readGestures() = QuadrantGestures(
        enabled = prefs.getBoolean(KEY_GESTURES_ON, false),
        slots = GestureSlot.all.associateWith { slot ->
            GestureAction.entries.firstOrNull { it.name == prefs.getString(slotKey(slot), null) }
                ?.takeIf { slot.gesture.offers(it) } ?: GestureAction.DEFAULT
        },
    )

    private companion object {
        const val KEY_TOP_BAR = "overlay.topBar"
        const val KEY_TOP_ALPHA = "overlay.topAlpha"
        const val KEY_RAIL_SHOWN = "overlay.railShown"
        const val KEY_RAIL_ALPHA = "overlay.railAlpha"
        const val KEY_CAPTION_SHOWN = "overlay.captionShown"
        const val KEY_CAPTION_ALPHA = "overlay.captionAlpha"
        const val KEY_GESTURES_ON = "quadrant.enabled"

        fun slotKey(slot: GestureSlot) = "quadrant.${slot.quadrant.name}.${slot.gesture.name}"
    }
}
