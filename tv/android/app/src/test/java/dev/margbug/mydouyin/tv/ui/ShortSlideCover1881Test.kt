package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.core.view.drawToBitmap
import coil3.ImageLoader
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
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

/** #1881: in the light theme a page whose cover has not come slid over the black stage as a near-white one. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "sw568dp-w568dp-h960dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ShortSlideCover1881Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var vm: AppViewModel? = null

    @Before fun setUp() {
        core.start()
        val cards = List(3) { MediaCard(Mode.DOUYIN, "d$it", "片$it", cover = "https://x/$it.png", aspect = Aspect.LANDSCAPE) }
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = cards)))
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-$id", Mode.DOUYIN, id, streamUrl = core.server.url("/$id.mp4").toString())))
                }
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                else -> PhoneTestCore.json("", code = 404)
            }
        }
    }

    @After fun tearDown() {
        compose.mainClock.autoAdvance = true
        compose.runMain { vm?.playback?.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    /** The brightest pixel down a line clear of the text and buttons over the picture, to above the tab bar. */
    private fun assertStageBlack(moment: String) {
        val bitmap = (compose.onRoot().fetchSemanticsNode().root as ViewRootForTest).view.drawToBitmap()
        val x = bitmap.width * 45 / 100
        val brightest = (0 until bitmap.height * 9 / 10).maxOf { Color(bitmap.getPixel(x, it)).luminance() }
        assertTrue("$moment: luminance $brightest on the black stage", brightest < 0.1f)
    }

    @Test fun aPageWithoutItsCoverYetSlidesInBlackInTheLightTheme() {
        val vm = core.readyVm(Mode.DOUYIN).also { this.vm = it }
        core.setState<ImageLoader?>(vm, "imageLoader", ImageLoader.Builder(compose.activity).build())
        compose.runMain {
            vm.chooseThemeMode(AppThemeMode.LIGHT)
            vm.updateSettings { it.copy(danmakuEnabled = false) }
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == "d0" }
        compose.idleMain()
        compose.mainClock.autoAdvance = false
        assertStageBlack("at rest")

        compose.onRoot().performTouchInput {
            down(Offset(centerX, height * 0.75f))
            repeat(10) { moveBy(Offset(0f, -height * 0.041f)) }
        }
        repeat(2) { compose.mainClock.advanceTimeByFrame() }
        assertStageBlack("the next page under the finger")

        compose.onRoot().performTouchInput { up() }
        repeat(3) { compose.mainClock.advanceTimeByFrame() }
        assertEquals(1, vm.playbackQueue?.index)
        assertStageBlack("the page left behind after the lift")
    }
}
