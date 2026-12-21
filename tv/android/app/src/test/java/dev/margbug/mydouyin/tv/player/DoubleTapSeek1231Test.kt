package dev.margbug.mydouyin.tv.player

import androidx.compose.runtime.MutableState
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.phone.doubleTapSeekDelta
import org.junit.Assert.assertEquals
import org.junit.Test

/** Changes settings the way a saved setting would, without a round trip through the core. */
internal fun AppViewModel.pinSettings(change: (TvSettings) -> TvSettings) {
    @Suppress("UNCHECKED_CAST")
    val state = AppViewModel::class.java.getDeclaredField("settings\$delegate")
        .apply { isAccessible = true }.get(this) as MutableState<TvSettings>
    state.value = change(state.value)
}

/** #1231: with 双击快进/后退 off, a tap at either side of a long video is never taken for a seek. */
class DoubleTapSeek1231Test {
    private val sides = listOf(0.1f, 0.9f)

    @Test fun offUnderSingleTapPauseASideTapPausesWithNoDoubleTapToWaitFor() {
        for (x in sides) {
            val delta = doubleTapSeekDelta(x, seeks = false)
            assertEquals(StageTap.PLAY_PAUSE, longStageTap(double = false, TapToPause.SINGLE, delta))
            assertEquals(StageTap.NONE, longStageTap(double = true, TapToPause.SINGLE, delta))
        }
    }

    @Test fun offUnderDoubleTapPauseASideDoubleTapPausesAsTheMiddleDoes() {
        for (x in sides) {
            val delta = doubleTapSeekDelta(x, seeks = false)
            assertEquals(StageTap.PLAY_PAUSE, longStageTap(double = true, TapToPause.DOUBLE, delta))
            assertEquals(StageTap.TOGGLE_CONTROLS, longStageTap(double = false, TapToPause.DOUBLE, delta))
        }
    }
}
