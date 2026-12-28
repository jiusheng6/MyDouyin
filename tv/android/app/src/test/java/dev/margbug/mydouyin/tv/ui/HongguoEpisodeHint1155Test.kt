package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedback
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_MS
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.phone.EPISODE_HINT_TAG
import dev.margbug.mydouyin.tv.ui.phone.EpisodeSwitchCue
import dev.margbug.mydouyin.tv.ui.phone.PhoneSettingsScreen
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.SocketPolicy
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

/** #1155: 切集显示集数提示 turns the 第 N 集 pill off on its own, keeps the tick, and persists. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class HongguoEpisodeHint1155Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private val haptics = Ticks()
    private val drama = MediaCard(Mode.HONGGUO, "1155", "集数提示测试剧", cover = "", isVertical = true, totalEpisodes = 3)

    /** Holds episode 2's play reply (index 1) until released, as a slow resolve. */
    @Volatile private var hold: CountDownLatch? = null

    private class Ticks : HapticFeedback {
        val types = mutableListOf<HapticFeedbackType>()
        override fun performHapticFeedback(hapticFeedbackType: HapticFeedbackType) {
            types += hapticFeedbackType
        }
        val ticks get() = types.count { it == HapticFeedbackType.SegmentTick }
    }

    @Before fun start() {
        core.start()
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString<PlayRequest>(body)
                    if (r.episodeIndex == 1) hold?.await(5, TimeUnit.SECONDS)
                    val session = PlaySession(
                        sessionId = "s-${r.episodeIndex}", source = r.source, id = r.id, title = drama.title,
                        streamUrl = core.server.url("/video.mp4").toString(), isVertical = true, aspectRatio = 9f / 16f,
                        episodes = List(3) { Episode(index = it, id = "ep$it", title = "第${it + 1}集") },
                        currentEpisodeIndex = r.episodeIndex,
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(session))
                }
                // The stream never answers: no player error lands in the middle of a test.
                "/video.mp4" -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                else -> null
            }
        }
    }

    @After fun stop() {
        hold?.countDown()
        compose.runMain { vms.forEach { it.playback.close() } }
        core.stop()
    }

    private fun openBinge(episode: Int): AppViewModel {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalHapticFeedback provides haptics) { AppRoot(vm) }
        }
        val card = drama.copy(episode = episode + 1)
        compose.runMain { vm.openCard(card, listOf(card), null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.currentEpisodeIndex == episode }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
        assertTrue(vm.swipeStepsEpisodes)
        compose.mainClock.autoAdvance = false
        return vm
    }

    /** Holds a vertical drag of [dy] px from the middle, past the touch slop, without lifting. */
    private fun holdDrag(dy: Float) {
        compose.onRoot().performTouchInput {
            down(center)
            moveBy(Offset(0f, dy / 4))
            moveBy(Offset(0f, dy * 3 / 4))
        }
        compose.mainClock.advanceTimeByFrame()
    }

    private fun lift() {
        compose.onRoot().performTouchInput { up() }
        compose.mainClock.advanceTimeByFrame()
    }

    private fun frames(ms: Long) {
        compose.mainClock.advanceTimeBy(ms)
        compose.idleMain()
    }

    private fun hint() = compose.onAllNodesWithTag(EPISODE_HINT_TAG).fetchSemanticsNodes()

    @Test fun theHintIsOnByDefault() {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        assertTrue(vm.episodeSwitch.hint)
    }

    @Test fun switchingTheHintOffHidesThePillButKeepsTheTick() {
        val vm = openBinge(0)
        compose.runMain { vm.episodeSwitch.updateHint(false) }
        val prefs = compose.activity.getSharedPreferences("browsing", Context.MODE_PRIVATE)
        assertFalse("persists", EpisodeSwitchCue(prefs).hint)

        holdDrag(-300f)
        lift()
        frames(SHORT_SLIDE_MS / 3L)
        assertEquals(1, vm.episodeSwitch.hop?.index)
        assertTrue("no 第 N 集 pill while sliding", hint().isEmpty())
        core.await { vm.playback.session?.currentEpisodeIndex == 1 }
        frames(SHORT_SLIDE_MS * 2L)
        assertTrue("none once landed", hint().isEmpty())
        assertEquals("the tick is its own switch", 1, haptics.ticks)

        // Auto-play to episode 3 stays quiet too.
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.runMain { vm.onPlaybackEnded() }
        compose.mainClock.advanceTimeByFrame()
        frames(SHORT_SLIDE_MS / 3L)
        assertTrue(hint().isEmpty())
        core.await { vm.playback.session?.currentEpisodeIndex == 2 }
        assertEquals(2, haptics.ticks)
    }

    @Test fun switchingTheHintOffMidShowHidesItAtOnce() {
        val vm = openBinge(0)
        compose.runMain { vm.onPlaybackEnded() }
        compose.mainClock.advanceTimeByFrame()
        frames(SHORT_SLIDE_MS / 3L)
        assertEquals(1, hint().size)
        compose.runMain { vm.episodeSwitch.updateHint(false) }
        frames(400L)
        assertTrue(hint().isEmpty())
    }

    @Test fun settingsTurnTheHintOffAndOnAgain() {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent { PhoneSettingsScreen(vm) }
        val prefs = compose.activity.getSharedPreferences("browsing", Context.MODE_PRIVATE)
        for (on in listOf(false, true)) {
            compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("切集显示集数提示"))
            compose.onNodeWithText("切集显示集数提示").performClick()
            core.await { vm.episodeSwitch.hint == on }
            assertEquals(on, EpisodeSwitchCue(prefs).hint)
        }
        assertTrue("the tick is untouched", vm.episodeSwitch.haptics)
    }
}
