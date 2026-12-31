package dev.margbug.mydouyin.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SkipRule
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.runMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1745: a film source's intro and outro are set with the remote, in the player's drawer. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class TvSkip1745Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    @Before fun start() {
        core.start()
        core.route = { req, body -> if (req.requestUrl!!.encodedPath == "/api/v1/modes/dongpian/skip") PhoneTestCore.json(body) else null }
        vm = core.readyVm(Mode.DONGPIAN)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) } }
            }
        }
    }

    @After fun stop() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    private val session = PlaySession("s1", Mode.DONGPIAN, "dp-1", streamUrl = "http://127.0.0.1:1/v.mp4", durationSec = 2700, canSetSkip = true)

    private fun press(key: Key, times: Int = 1) = repeat(times) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun saved() = core.requests.filter { it.first.requestUrl!!.encodedPath.endsWith("/skip") }.map { CoreJson.decodeFromString<SkipRule>(it.second) }

    @Test fun theRemoteStepsTheIntroAndPicksAnOutro() {
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(Mode.DONGPIAN, "dp-1"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        compose.waitForIdle()
        fun focused(text: String) = compose.onAllNodes(hasText(text, substring = true) and hasClickAction()).fetchSemanticsNodes()
            .any { it.config.getOrElseNullable(SemanticsProperties.Focused) { false } == true }
        repeat(20) { if (!focused("片头片尾")) press(Key.DirectionRight) }
        compose.onNode(hasText("片头片尾") and hasClickAction()).assertIsFocused()

        press(Key.DirectionDown, times = 2)
        repeat(8) { if (!focused("片头 +5秒")) press(Key.DirectionRight) }
        press(Key.DirectionCenter, times = 2)
        assertEquals("quick presses add up", 10, vm.playback.session?.skipIntroSec)

        press(Key.DirectionDown)
        repeat(8) { if (!focused("片尾 60秒")) press(Key.DirectionRight) }
        press(Key.DirectionCenter)
        core.await { saved().size == 3 }
        assertEquals(listOf(SkipRule("dp-1", 5, 0), SkipRule("dp-1", 10, 0), SkipRule("dp-1", 10, 60)), saved())
        assertEquals("the drawer stays open", LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)
        assertTrue(focused("片尾 60秒"))
    }

    @Test fun onlyWhatTheCoreSaysCanBeSetHasTheTab() {
        assertTrue(DrawerTab.SKIP in drawerTabs(session))
        assertFalse(DrawerTab.SKIP in drawerTabs(session.copy(canSetSkip = false)))
        assertTrue("a length the site gives still has its switch", DrawerTab.SKIP in drawerTabs(session.copy(canSetSkip = false, skipIntroSec = 90)))
    }
}
