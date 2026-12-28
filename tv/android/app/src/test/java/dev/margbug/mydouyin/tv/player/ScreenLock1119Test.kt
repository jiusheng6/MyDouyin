package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 锁定屏幕 (#1119) on the phone long player and the Ximalaya audio player: back while locked stays and shows the unlock key. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class ScreenLock1119Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private lateinit var vm: AppViewModel

    @After fun close() {
        if (::vm.isInitialized) vm.playback.close()
    }

    private fun newVm(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        return AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") }).also { vm = it }
    }

    private fun advance(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        compose.idleMain()
    }

    private fun back() {
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.idleMain()
    }

    private fun unlockKeyShown() = compose.onAllNodes(androidx.compose.ui.test.hasContentDescription("解锁屏幕")).fetchSemanticsNodes().isNotEmpty()

    @Test fun lockedLongPlayerTakesBackAsATapAndUnlocks() {
        val vm = newVm()
        val cards = (0..2).map { MediaCard(Mode.BILI, "$it") }
        vm.openCard(cards[1], cards)
        vm.playback.applyOpenedState(PlaySession("s", Mode.BILI, "1", streamUrl = "", durationSec = 120), PlayRequest(Mode.BILI, "1"))
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { LongPlayerScreen(vm, vm.remote as RemoteState.LongPlayer) } }

        compose.onNodeWithContentDescription("锁定屏幕").performClick()
        advance(TouchLock.ICON_MS + 500)
        assertTrue("the key goes after a while", !unlockKeyShown())

        back()
        assertTrue("back while locked stays in the player", vm.remote is RemoteState.LongPlayer)
        assertTrue("and brings up the unlock key", unlockKeyShown())
        compose.onNodeWithContentDescription("解锁屏幕").performClick()
        compose.onNodeWithContentDescription("锁定屏幕").assertIsDisplayed()
    }

    @Test fun lockedAudioPlayerHidesItsControlsAndKeepsBackFromLeaving() {
        val vm = newVm()
        val audio = PlaySession(
            sessionId = "xm-1", source = Mode.XIMALAYA, id = "album-42", title = "三体广播剧", streamUrl = "",
            episodes = listOf(Episode(index = 0, title = "第 1 集", id = "ep-1")),
        )
        vm.intent(UiIntent.PlayLong(live = false))
        vm.playback.applyOpenedState(audio, PlayRequest(Mode.XIMALAYA, "album-42"), startAtSec = 0)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { LongPlayerScreen(vm, vm.remote as RemoteState.LongPlayer) } }
        compose.onNodeWithText("喜马拉雅 · 后台播放中").assertIsDisplayed()

        compose.onNodeWithContentDescription("锁定屏幕").performClick()
        compose.idleMain()
        compose.onNodeWithText("喜马拉雅 · 后台播放中").assertDoesNotExist()
        compose.onNodeWithContentDescription("收起播放").assertDoesNotExist()
        compose.onNodeWithText("三体广播剧").assertIsDisplayed()
        advance(TouchLock.ICON_MS + 500)
        assertTrue(!unlockKeyShown())

        // A tap anywhere only brings the key up; back does the same instead of leaving.
        compose.onRoot().performTouchInput { click(center) }
        compose.idleMain()
        assertTrue(unlockKeyShown())
        advance(TouchLock.ICON_MS + 500)
        back()
        assertTrue("back while locked stays in the player", vm.remote is RemoteState.LongPlayer)
        assertTrue(unlockKeyShown())

        compose.onNodeWithContentDescription("解锁屏幕").performClick()
        compose.onNodeWithText("喜马拉雅 · 后台播放中").assertIsDisplayed()
    }
}
