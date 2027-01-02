package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.media3.common.Player
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #1974: 单视频循环, off at first, plays each Douyin video over until swiped past, whatever 自动连播 says. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinLoopSingle1974Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private fun video(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", aspect = Aspect.VERTICAL, isVertical = true, durationSec = 15)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(4, ::video))))
                path == "/api/v1/settings" && req.method == "PUT" -> PhoneTestCore.json(body)
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(
                        CoreJson.encodeToString(
                            PlaySession("s-${r.id}", Mode.DOUYIN, r.id, title = "抖音短片", author = "作者", streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 15),
                        ),
                    )
                }
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
        vm = core.readyVm(Mode.DOUYIN)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        playing("d0")
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun playing(id: String) {
        core.await { vm.playback.session?.id == id && vm.playback.player != null }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
    }

    private fun saved() = core.requests.count { it.first.method == "PUT" && it.first.requestUrl!!.encodedPath == "/api/v1/settings" }

    /** Presses [label] in 分享和更多, as the issue has it. */
    private fun pick(label: String, shot: String? = null) {
        val before = saved()
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.idleMain()
        compose.onNodeWithText(label).performScrollTo()
        compose.idleMain()
        if (shot != null) compose.saveUiCapture(shot)
        compose.onNodeWithText(label).performClick()
        core.await { saved() > before }
        compose.idleMain()
    }

    private fun end() {
        compose.runMain { vm.onPlaybackEnded() }
        compose.idleMain()
    }

    private fun assertLoops(id: String) {
        assertEquals(id, vm.playback.session?.id)
        assertEquals(Player.REPEAT_MODE_ONE, vm.playback.player?.repeatMode)
        assertEquals(true, vm.playback.player?.playWhenReady)
    }

    @Test fun offAtFirstAVideosEndGoesOn() {
        end()
        playing("d1")
    }

    @Test fun onEachVideoLoopsUntilSwipedPastAndOffGoesOnAgain() {
        pick("单视频循环")
        assertTrue("自动连播 is left as it was", vm.settings.autoplayNext)
        end()
        assertLoops("d0")

        compose.runMain { vm.stepShortFeed(1) }
        playing("d1")
        end()
        assertLoops("d1")

        pick("单视频循环", shot = "1974-sheet-on")
        end()
        playing("d2")
    }

    @Test fun loopingAndPauseAtEndTurnEachOtherOff() {
        pick("播完暂停")
        pick("单视频循环")
        assertEquals(false, vm.settings.douyinPauseAtEnd)
        end()
        assertLoops("d0")

        pick("播完暂停")
        end()
        assertEquals(false, vm.playback.player?.playWhenReady)
        assertEquals("d0", vm.playback.session?.id)
    }

    /** A looping video never ended, so 播完本集 set during it waited for ever. */
    @Test fun theSleepTimerStillStopsALoopingVideoAtItsEnd() {
        pick("单视频循环")
        end()
        assertLoops("d0")
        compose.runMain { vm.selectSleepTimer(SleepTimerPreset.END_OF_EPISODE) }
        assertEquals("it may end once more", Player.REPEAT_MODE_OFF, vm.playback.player?.repeatMode)
        end()
        assertTrue(vm.sleepTimer.state.isExpired)
    }

    @Test fun theSwitchIsInSettingsToo() {
        compose.onAllNodesWithText("设置").onLast().performClick()
        compose.idleMain()
        compose.onAllNodes(hasScrollToNodeAction()).onLast().performScrollToNode(hasText("单视频循环"))
        compose.idleMain()
        compose.saveUiCapture("1974-settings-off")
        compose.onNodeWithText("单视频循环").performClick()
        core.await { core.requests.any { it.first.method == "PUT" && it.second.contains("\"douyinLoopSingle\":true") } }
        compose.idleMain()
        compose.saveUiCapture("1974-settings-on")
    }
}
