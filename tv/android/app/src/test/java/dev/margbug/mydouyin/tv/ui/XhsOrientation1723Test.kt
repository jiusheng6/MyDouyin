package dev.margbug.mydouyin.tv.ui

import android.content.pm.ActivityInfo
import android.content.res.Configuration
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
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
import org.robolectric.shadows.ShadowLooper

/** #1723: a wide 小红书 video leaves the phone upright; 横屏 turns it for that one, and the switch 抖音 has turns it by itself. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "sw390dp-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class XhsOrientation1723Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val xhs = Mode.of("xhs")
    private val vms = mutableListOf<AppViewModel>()
    private val original = ActivityInfo.SCREEN_ORIENTATION_USER_PORTRAIT
    private val landscape = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
    private var orientation by mutableStateOf(Configuration.ORIENTATION_PORTRAIT)
    private val notes = (0..4).map { MediaCard(xhs, "n$it", "笔记 $it", author = "博主") }

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/xhs/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"发现","kind":"grid"}]}""")
                path == "/api/v1/modes/xhs/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = notes)))
                path == "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-$id", xhs, id, title = id, streamUrl = core.server.url("/$id.mp4").toString())))
                }
                path.endsWith(".mp4") -> PhoneTestCore.json("", 404)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun play(set: (AppViewModel) -> Unit = {}): AppViewModel {
        val vm = core.readyVm(xhs).also { vms += it }
        compose.runMain {
            vm.updateSettings { it.copy(danmakuEnabled = false) }
            set(vm)
            compose.activity.requestedOrientation = original
        }
        compose.setContent {
            val config = Configuration(LocalConfiguration.current).also { it.orientation = orientation }
            CompositionLocalProvider(LocalIsTv provides false, LocalConfiguration provides config) { AppRoot(vm) }
        }
        core.await { vm.feeds["xhs/home"]?.load is Load.Ready }
        core.setState(vm, "modes", listOf(ModeInfo(xhs, layout = "waterfall", isPlugin = true)))
        compose.runMain { vm.openCard(notes[0], notes, "xhs/home") }
        shows(vm, "n0", 1920, 1080)
        assertTrue(vm.remote is RemoteState.ShortFeed)
        return vm
    }

    private fun shows(vm: AppViewModel, id: String, width: Int, height: Int) {
        core.await { vm.playback.session?.id == id }
        compose.runMain { vm.playback.onVideoSize(VideoSize(width, height)) }
        compose.idleMain()
    }

    private fun swipeTo(vm: AppViewModel, id: String, width: Int, height: Int) {
        compose.runMain { vm.stepShortFeed(1) }
        shows(vm, id, width, height)
    }

    private fun requested() = compose.runMain { compose.activity.requestedOrientation }

    @Test fun aWideNoteStaysUprightAndHengPingTurnsItForOneVideo() {
        val vm = play()
        assertEquals("a wide video plays upright", original, requested())
        swipeTo(vm, "n1", 1080, 1920)
        swipeTo(vm, "n2", 1920, 1080)
        assertEquals("and so does the next", original, requested())

        compose.onNodeWithText("横屏").performClick()
        assertEquals(landscape, requested())
        compose.runMain { orientation = Configuration.ORIENTATION_LANDSCAPE }
        swipeTo(vm, "n3", 1920, 1080)
        assertEquals("the video after is upright again", original, requested())
    }

    @Test fun theSwitchTurnsForAWideNoteUnlessTheScreenIsKeptUpright() {
        val vm = play { it.updateFeedAutoLandscape(true) }
        assertEquals(landscape, requested())
        swipeTo(vm, "n1", 1080, 1920)
        assertEquals(original, requested())
        swipeTo(vm, "n2", 1920, 1080)
        assertEquals(landscape, requested())
        compose.runMain { vm.chooseTouchOrientation(TouchScreenOrientation.PORTRAIT) }
        compose.idleMain()
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, requested())
    }

    @Test fun theSwitchShowsForEitherOfItsPlatforms() {
        val infos = listOf(ModeInfo(Mode.DOUYIN), ModeInfo(xhs))
        assertTrue(platformSettingsVisibility(setOf(Mode.DOUYIN), infos).showFeedAutoLandscape)
        assertTrue(platformSettingsVisibility(setOf(xhs), infos).showFeedAutoLandscape)
        assertFalse(platformSettingsVisibility(setOf(Mode.DOUYIN, xhs), infos).showFeedAutoLandscape)
    }
}
