package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.PhoneSettingsScreen
import kotlinx.serialization.encodeToString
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
import org.robolectric.annotation.GraphicsMode

/** #2027: on a phone 红果's dramas go on to the next episode by a switch of their own, not by 自动连播. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoAutoplay2027Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    @Before fun start() {
        core.start()
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString<PlayRequest>(body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${r.id}-${r.episodeIndex}", r.source, r.id, streamUrl = core.server.url("/v.mp4").toString(), durationSec = 60,
                        isVertical = r.source == Mode.HONGGUO, currentEpisodeIndex = r.episodeIndex,
                        episodes = List(3) { Episode(index = it, id = "e$it", title = "第${it + 1}集") },
                    )))
                }
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                "/v.mp4" -> PhoneTestCore.json("", 404)
                else -> null
            }
        }
    }

    @After fun stop() {
        compose.runMain { vms.forEach { it.playback.close() } }
        core.stop()
    }

    private fun ready(mode: Mode) = core.readyVm(mode).also { vms += it }

    private fun open(source: Mode, all: Boolean, hongguo: Boolean): AppViewModel {
        val vm = ready(source)
        compose.runMain {
            vm.setTouchRouting(true)
            vm.updateSettings { it.copy(autoplayNext = all) }
            vm.updateHongguoAutoplayNext(hongguo)
            vm.openCard(MediaCard(source, "v", "剧", totalEpisodes = 3))
        }
        core.await { !vm.playback.switching && vm.playback.session?.id == "v" && vm.settings.autoplayNext == all }
        compose.runMain { vm.onPlaybackEnded() }
        compose.idleMain()
        return vm
    }

    private fun episode(vm: AppViewModel) = vm.playback.session?.currentEpisodeIndex

    @Test fun with自动连播OffADramaStillGoesOn() {
        val vm = open(Mode.HONGGUO, all = false, hongguo = true)
        core.await { episode(vm) == 1 }
    }

    @Test fun itsOwnSwitchStopsTheDramaAlone() {
        val drama = open(Mode.HONGGUO, all = true, hongguo = false)
        assertFalse(drama.playback.switching)
        assertEquals(0, episode(drama))
        val video = open(Mode.BILI, all = true, hongguo = false)
        core.await { episode(video) == 1 }
    }

    @Test fun settingsHasBothAndKeepsThem() {
        val vm = ready(Mode.DOUYIN)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { PhoneSettingsScreen(vm) } }
        assertTrue("on until turned off", vm.hongguoAutoplayNext)
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("随机连播"))
        compose.onNodeWithText("短视频播完自动划到下一条", substring = true).assertExists()
        compose.saveUiCapture("2027-android-settings")
        compose.onNodeWithText("红果短剧自动连播下一集").performSemanticsAction(SemanticsActions.OnClick)
        compose.idleMain()
        assertFalse(vm.hongguoAutoplayNext)
        assertTrue(vm.settings.autoplayNext)
        assertFalse("kept across launches", ready(Mode.HONGGUO).hongguoAutoplayNext)
    }
}
