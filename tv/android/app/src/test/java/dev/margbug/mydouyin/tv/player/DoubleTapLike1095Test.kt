package dev.margbug.mydouyin.tv.player

import androidx.compose.runtime.MutableState
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.AppViewModel
import org.junit.Assert.assertEquals
import org.junit.Test

/** Sets 双击点赞 the way a saved setting would, without a round trip through the core. */
internal fun AppViewModel.pinDoubleTapLike(on: Boolean) {
    @Suppress("UNCHECKED_CAST")
    val state = AppViewModel::class.java.getDeclaredField("settings\$delegate")
        .apply { isAccessible = true }.get(this) as MutableState<TvSettings>
    state.value = state.value.copy(doubleTapLike = on)
}

/** #1095: with 双击点赞 off, a video with likes follows 暂停手势 like any other. */
class DoubleTapLike1095Test {
    @Test fun doubleTapPauseWithoutTheLikePausesOnADoubleTapAndTogglesOnATap() {
        assertEquals(StageTap.PLAY_PAUSE, shortFeedTap(double = true, TapToPause.DOUBLE, live = false, canLike = true, likes = false))
        assertEquals(StageTap.TOGGLE_CONTROLS, shortFeedTap(double = false, TapToPause.DOUBLE, live = false, canLike = true, likes = false))
    }

    @Test fun singleTapPauseWithoutTheLikePausesOnATapAndTogglesOnADoubleTap() {
        assertEquals(StageTap.PLAY_PAUSE, shortFeedTap(double = false, TapToPause.SINGLE, live = false, canLike = true, likes = false))
        assertEquals(StageTap.TOGGLE_CONTROLS, shortFeedTap(double = true, TapToPause.SINGLE, live = false, canLike = true, likes = false))
    }

    @Test fun liveWithoutTheLikeIgnoresTheDoubleTap() {
        for (mode in TapToPause.entries) {
            assertEquals(StageTap.TOGGLE_CONTROLS, shortFeedTap(double = false, mode, live = true, canLike = true, likes = false))
            assertEquals(StageTap.NONE, shortFeedTap(double = true, mode, live = true, canLike = true, likes = false))
        }
    }
}
