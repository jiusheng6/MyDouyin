package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onPlaced

/**
 * A hold over buttons that would otherwise take it (#1070): the short feed's right rail covers the side of the
 * picture, and its buttons are hit before the stage, so a hold there never reached the stage's 2×. Watched before
 * the buttons and taking nothing until the finger has stayed still past the long-press timeout, so their taps
 * still click; then [onHold] gets where it is in the window and the rest of the press is taken from them, so the
 * button under the finger never clicks. [onRelease] runs when that press lifts or is cancelled.
 */
@Composable
internal fun Modifier.holdOverButtons(enabled: Boolean, onHold: (window: Offset) -> Unit, onRelease: () -> Unit): Modifier {
    val hold by rememberUpdatedState(onHold)
    val release by rememberUpdatedState(onRelease)
    val bounds = remember { PlacedBounds() }
    if (!enabled) return this
    return onPlaced { bounds.coords = it }.pointerInput(Unit) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            val slop = viewConfiguration.touchSlop
            val endedEarly = withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    val change = event.changes.firstOrNull { it.id == down.id } ?: break
                    if (!change.pressed || event.changes.count { it.pressed } > 1) break
                    if ((change.position - down.position).getDistance() > slop) break
                }
                true
            }
            if (endedEarly != null) return@awaitEachGesture
            hold(bounds.toWindow(down.position))
            try {
                do {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    event.changes.forEach { it.consume() }
                } while (event.changes.any { it.pressed })
            } finally {
                release()
            }
        }
    }
}
