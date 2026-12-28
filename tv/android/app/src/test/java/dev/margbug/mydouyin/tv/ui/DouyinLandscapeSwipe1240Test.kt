package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.content.pm.ActivityInfo
import android.media.AudioManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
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
import org.robolectric.shadows.ShadowLooper

/**
 * #1240: Douyin turned to landscape on a phone steps videos with a vertical swipe over the middle half of the picture,
 * as upright does; brightness stays on the left quarter and volume on the right.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "sw390dp-w844dp-h390dp-land-xhdpi")
class DouyinLandscapeSwipe1240Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun card(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", aspect = Aspect.VERTICAL, isVertical = true, durationSec = 15)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 4).map(::card))))
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-$id", Mode.DOUYIN, id, streamUrl = core.server.url("/$id.mp4").toString(), durationSec = 15)))
                }
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                else -> if (url.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", 404) else null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private val audio get() = compose.activity.getSystemService(Context.AUDIO_SERVICE) as AudioManager
    private fun volume() = audio.getStreamVolume(AudioManager.STREAM_MUSIC)
    private fun brightness() = compose.runMain { compose.activity.window.attributes.screenBrightness }

    private fun open(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.runMain {
            vm.updateSettings { it.copy(danmakuEnabled = false) }
            compose.activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_USER_PORTRAIT
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" }
        compose.runMain {
            compose.activity.window.attributes = compose.activity.window.attributes.apply { screenBrightness = 0.3f }
            audio.setStreamVolume(AudioManager.STREAM_MUSIC, 5, 0)
        }
        compose.idleMain()
        return vm
    }

    /** A swipe up a third of the stage's height from [xFraction] across, low on the picture. */
    private fun swipeUp(xFraction: Float) {
        compose.onRoot().performTouchInput {
            down(Offset(width * xFraction, height * 0.7f))
            moveBy(Offset(0f, -height / 12f))
            moveBy(Offset(0f, -height / 4f))
            up()
        }
        compose.idleMain()
    }

    @Test fun theMiddleHalfStepsVideosAndTheSideQuartersSetBrightnessAndVolume() {
        val vm = open()

        swipeUp(0.15f)
        assertTrue("brightness rose from 0.3 to ${brightness()}", brightness() > 0.3f)
        swipeUp(0.85f)
        assertTrue("volume rose from 5 to ${volume()}", volume() > 5)
        assertEquals("neither side pan steps", "d0", vm.playback.session?.id)

        val brightnessBefore = brightness()
        swipeUp(0.3f)
        core.await { vm.playbackQueue?.index == 1 }
        swipeUp(0.7f)
        core.await { vm.playbackQueue?.index == 2 }
        assertEquals("the middle swipes leave brightness", brightnessBefore, brightness())
    }
}
