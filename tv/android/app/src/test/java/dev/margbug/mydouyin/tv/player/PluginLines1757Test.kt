package dev.margbug.mydouyin.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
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
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.runMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1757: 懂片帝's 35 lines in the TV player's drawer. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class PluginLines1757Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    @Before fun start() {
        core.start()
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

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    private fun focused(text: String) = compose.onAllNodes(hasText(text) and hasClickAction()).fetchSemanticsNodes()
        .any { it.config.getOrElseNullable(SemanticsProperties.Focused) { false } == true }

    @Test fun theRemoteLandsOnTheLinePlayingAndPicksTheNext() {
        val session = PlaySession(
            "s1", Mode.DONGPIAN, "dp-1", streamUrl = "http://127.0.0.1:1/v.mp4", durationSec = 2700,
            qualities = (0 until 35).map { QualityOption("line-$it", "线路$it", active = it == 25) },
        )
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(Mode.DONGPIAN, "dp-1"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        compose.waitForIdle()
        repeat(20) { if (!focused("画质")) press(Key.DirectionRight) }
        assertTrue(focused("画质"))
        press(Key.DirectionDown)
        assertTrue("the line playing", focused("线路25"))
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        fun asked() = core.requests.filter { it.first.requestUrl!!.encodedPath == "/api/v1/play" }
            .map { CoreJson.decodeFromString<PlayRequest>(it.second).quality }
        core.await { asked().isNotEmpty() }
        assertEquals(listOf("line-26"), asked())
    }
}
