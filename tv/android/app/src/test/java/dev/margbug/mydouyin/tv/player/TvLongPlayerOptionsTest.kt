package dev.margbug.mydouyin.tv.player

import android.view.SurfaceView
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import androidx.core.view.allViews
import androidx.media3.common.Player
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SubtitleTrack
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.runMain
import java.time.Duration
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowSystemClock

/** The TV long player's 画面比例 (#1609) and an MKV's own subtitles (#1610), by remote. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w960dp-h540dp-land-mdpi")
class TvLongPlayerOptionsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val movie = PlaySession(sessionId = "movie", source = Mode.TVBOX, id = "pan::1", title = "电影", streamUrl = "")

    private fun viewModel(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        return AppViewModel(app, sleepScope = TestScope()).also { vm -> compose.awaitMain { vm.core != CoreUi.Starting } }
    }

    private fun play(vm: AppViewModel) {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) } }
            }
        }
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(movie, PlayRequest(movie.source, movie.id))
        }
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.waitForIdle()
    }

    /** 菜单, → to [tab], ↓ to its row and to its start, → to [option], 确认. */
    private fun pick(vm: AppViewModel, tab: String, option: String, right: Int) {
        compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
        compose.waitForIdle()
        val tabs = drawerTabs(vm.playback.session!!, embeddedSubtitles = vm.playback.embeddedSubtitles.isNotEmpty())
        repeat(tabs.indexOfFirst { it.label == tab }) { press(Key.DirectionRight) }
        compose.onNode(hasText(tab) and hasClickAction()).assertIsFocused()
        press(Key.DirectionDown)
        repeat(5) { press(Key.DirectionLeft) }
        repeat(right) { press(Key.DirectionRight) }
        compose.onNode(hasText(option) and hasClickAction()).assertIsFocused()
        press(Key.DirectionCenter)
    }

    @Test
    fun scaleAppliesAtOnceAndOutlivesTheApp() {
        val vm = viewModel()
        play(vm)
        compose.runMain { vm.playback.onVideoSize(VideoSize(2560, 1080)) }
        fun size() = compose.runMain {
            compose.activity.window.decorView.allViews.single { it is SurfaceView }.let { it.width to it.height }
        }
        compose.waitForIdle()
        assertEquals(960 to 405, size())
        pick(vm, "画面比例", "铺满裁剪", right = 2)
        assertEquals(1280 to 540, size())
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)
        pick(vm, "画面比例", "拉伸填满", right = 3)
        assertEquals(960 to 540, size())
        assertEquals(VideoScaleMode.STRETCH_FILL, viewModel().tvLongVideoScale)
        assertEquals("short videos keep their own", VideoScaleMode.FIT_CENTER, vm.settings.shortVideoScale)
        assertFalse(DrawerTab.SCALE in drawerTabs(movie.copy(isLive = true)))
    }

    @Test
    @Config(sdk = [35])
    fun mkvSubtitlesSwitchTurnOffAndCarryToTheNextEpisode() {
        MockWebServer().use { server ->
            val mkv = javaClass.getResourceAsStream("/subtitles-srt-ass-pgs.mkv")!!.readBytes()
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse = when (request.requestUrl!!.encodedPath) {
                    "/movie.mkv" -> MockResponse().setBody(Buffer().write(mkv))
                    "/beside.srt" -> MockResponse().setBody("1\n00:00:00,000 --> 00:00:09,000\n外挂字幕\n")
                    "/api/v1/settings" -> MockResponse().setBody(request.body)
                    else -> MockResponse().setBody("{}")
                }
            }
            server.start()
            val vm = viewModel()
            AppViewModel::class.java.getDeclaredField("client").apply {
                isAccessible = true
                set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
            }
            val pb = vm.playback
            play(vm)
            val episode = movie.copy(streamUrl = server.url("/movie.mkv").toString())
            fun open(s: PlaySession) = compose.runMain { pb.open(s, PlayRequest(s.source, s.id)); pb.player!!.pause() }
            // The player's thread waits by the clock, which stands still here.
            fun await(ready: () -> Boolean) = compose.awaitMain(10_000) { ShadowSystemClock.advanceBy(Duration.ofMillis(10)); ready() }
            fun shows(text: String?) = await { pb.embeddedCues.map { it.text?.toString() } == listOf(text) }

            open(episode)
            shows("简体字幕")
            assertEquals(listOf("简体中文 · 中文 (SRT)", "英语 (ASS)", "中文 (PGS)"), pb.embeddedSubtitles.map { it.label })
            pick(vm, "字幕", "英语 (ASS)", right = 2)
            shows("English line")
            compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
            pick(vm, "字幕", "中文 (PGS)", right = 3)
            shows(null)
            assertNotNull("PGS is a picture", pb.embeddedCues.single().bitmap)
            compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }

            // The next episode opens with the pick, though it has a file beside it; picking the file leaves only that.
            val beside = SubtitleTrack(id = "beside", label = "外挂", url = server.url("/beside.srt").toString())
            open(episode.copy(sessionId = "next", id = "pan::2", subtitles = listOf(beside)))
            await { pb.embeddedCues.singleOrNull()?.bitmap != null }
            assertNull(pb.cues)
            pick(vm, "字幕", "外挂", right = 1)
            await { pb.cues != null && pb.embeddedCues.isEmpty() }
            compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }

            pick(vm, "字幕", "关闭", right = 0)
            open(episode)
            await { pb.embeddedSubtitles.size == 3 && pb.player!!.playbackState == Player.STATE_READY }
            assertNull(pb.subtitleId)
            assertTrue(pb.embeddedCues.isEmpty())
            compose.runMain { pb.close() }
        }
    }
}
