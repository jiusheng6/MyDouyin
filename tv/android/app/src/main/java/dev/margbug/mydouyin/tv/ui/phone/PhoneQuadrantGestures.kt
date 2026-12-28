package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.findRootCoordinates
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.unit.IntSize

/** The four quarters of the feed's picture, split at its middle both ways (#1032). */
internal enum class Quadrant(val label: String) {
    TOP_LEFT("左上"),
    TOP_RIGHT("右上"),
    BOTTOM_LEFT("左下"),
    BOTTOM_RIGHT("右下"),
}

/** Which quadrant of a picture [size] px big the point [at] is in; the middle lines belong to the right and the bottom. */
internal fun quadrantAt(at: Offset, size: IntSize): Quadrant {
    val right = at.x >= size.width / 2f
    val bottom = at.y >= size.height / 2f
    return when {
        bottom && right -> Quadrant.BOTTOM_RIGHT
        bottom -> Quadrant.BOTTOM_LEFT
        right -> Quadrant.TOP_RIGHT
        else -> Quadrant.TOP_LEFT
    }
}

internal enum class QuadrantGesture(val label: String) {
    DOUBLE_TAP("双击"),
    LONG_PRESS("长按");

    /** 2× lasts while the finger stays down, so only a hold offers it. */
    fun offers(action: GestureAction): Boolean = this == LONG_PRESS || action != GestureAction.BOOST
}

/** What a quadrant's double tap or hold does. [DEFAULT] is what the feed always did: a double tap likes, a hold is 2×. */
internal enum class GestureAction(val label: String) {
    DEFAULT("默认行为"),
    NONE("无"),
    LIKE("点赞"),
    COMMENTS("打开评论"),
    COLLECT("收藏"),
    SHARE("分享"),
    CREATOR("作者主页"),
    BOOST("2× 倍速（长按有效）"),
    CLEAN("清屏切换"),
    PLAY_PAUSE("播放/暂停"),
    NEXT("下一条"),
    PREVIOUS("上一条"),
}

internal data class GestureSlot(val quadrant: Quadrant, val gesture: QuadrantGesture) {
    val label: String get() = "${quadrant.label}${gesture.label}"

    companion object {
        val all: List<GestureSlot> = Quadrant.entries.flatMap { q -> QuadrantGesture.entries.map { GestureSlot(q, it) } }
    }
}

/**
 * 四象限自定义手势 (#1032): off by default, and every slot starts as [GestureAction.DEFAULT], so until the user both
 * turns it on and binds a slot the feed's double tap and hold are exactly what they were.
 */
internal data class QuadrantGestures(
    val enabled: Boolean = false,
    val slots: Map<GestureSlot, GestureAction> = emptyMap(),
) {
    val isDefault: Boolean get() = !enabled && GestureSlot.all.all { actionFor(it) == GestureAction.DEFAULT }

    fun actionFor(slot: GestureSlot): GestureAction = slots[slot] ?: GestureAction.DEFAULT

    fun with(slot: GestureSlot, action: GestureAction): QuadrantGestures =
        if (slot.gesture.offers(action)) copy(slots = slots + (slot to action)) else this

    /** What [gesture] at [at] on a picture [size] px big does; [GestureAction.DEFAULT] while the feature is off. */
    fun resolve(gesture: QuadrantGesture, at: Offset, size: IntSize): GestureAction =
        if (!enabled) GestureAction.DEFAULT else actionFor(GestureSlot(quadrantAt(at, size), gesture))
}

/** Where a layout sits in the window, so a hold on the rail finds its quadrant of the picture under it. */
internal class PlacedBounds {
    var coords: LayoutCoordinates? = null
    val size: IntSize get() = coords?.size ?: IntSize.Zero

    /** How far its bottom is above the root's. */
    val below: Float
        get() = coords?.takeIf { it.isAttached }?.let { it.findRootCoordinates().size.height - it.positionInRoot().y - it.size.height } ?: 0f

    fun toWindow(local: Offset): Offset = coords?.takeIf { it.isAttached }?.localToWindow(local) ?: local
    fun fromWindow(window: Offset): Offset? = coords?.takeIf { it.isAttached }?.windowToLocal(window)
}

/** The feed's side of a bound gesture: each action it can run, wired by the feed. */
internal class QuadrantActions(
    val like: (Offset) -> Unit,
    val comments: () -> Unit,
    val collect: () -> Unit,
    val share: () -> Unit,
    val creator: () -> Unit,
    val clean: () -> Unit,
    val playPause: () -> Unit,
    val step: (Int) -> Unit,
) {
    /**
     * Runs [action] for a gesture at [at]. False for [GestureAction.DEFAULT] and [GestureAction.BOOST], which the
     * caller handles as its own default (the like, or 2× while held).
     */
    fun run(action: GestureAction, at: Offset): Boolean {
        when (action) {
            GestureAction.DEFAULT, GestureAction.BOOST -> return false
            GestureAction.NONE -> Unit
            GestureAction.LIKE -> like(at)
            GestureAction.COMMENTS -> comments()
            GestureAction.COLLECT -> collect()
            GestureAction.SHARE -> share()
            GestureAction.CREATOR -> creator()
            GestureAction.CLEAN -> clean()
            GestureAction.PLAY_PAUSE -> playPause()
            GestureAction.NEXT -> step(1)
            GestureAction.PREVIOUS -> step(-1)
        }
        return true
    }
}
