package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.shouldHideTouchStatusBar
import dev.margbug.mydouyin.tv.ui.phone.MIN_OVERLAY_ALPHA
import dev.margbug.mydouyin.tv.ui.phone.OverlayAppearance
import dev.margbug.mydouyin.tv.ui.phone.OverlayTopBar
import dev.margbug.mydouyin.tv.ui.phone.PhoneOverlayPrefs
import dev.margbug.mydouyin.tv.ui.phone.PhoneOverlaySettingsPage
import dev.margbug.mydouyin.tv.ui.phone.ProgressColor
import dev.margbug.mydouyin.tv.ui.phone.SHORT_PILLS_TAG
import dev.margbug.mydouyin.tv.ui.phone.SHORT_PROGRESS_TAG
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

/**
 * #1120 on the phone swipe feed: 隐藏手机状态栏 hides the status bar while a feed is on top and nowhere else; the
 * 弹 / 横屏 pills, the time and the progress bar fade with 按钮、时间与进度条, and the bar's played part takes a
 * dimmer colour. All of it is kept on this device and goes back with 恢复默认.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneOverlay1120Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun douyin(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", authorId = "sec-$i", aspect = Aspect.VERTICAL, isVertical = true)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 3).map(::douyin))))
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s = PlaySession(
                        "s-${r.id}", Mode.DOUYIN, r.id, author = "作者", authorId = "sec-${r.id}",
                        streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 20,
                        actions = PlayActions(canLike = true, canCollect = true, likeCount = 3),
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(s))
                }
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runOnIdle { vms.forEach { it.playback.close() } }
        repeat(20) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(10)
        }
        core.stop()
    }

    private fun recommend(setup: (AppViewModel) -> Unit = {}): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        setup(vm)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" }
        compose.runOnIdle { vm.playback.onFirstFrameRendered() }
        compose.waitForIdle()
        return vm
    }

    /** The brightest channel of [node]'s pixels: white at full strength is near 255, faded far below. */
    private fun brightest(node: SemanticsNodeInteraction): Int = node.captureToImage().toPixelMap().let { map ->
        var max = 0
        for (x in 0 until map.width) for (y in 0 until map.height) {
            val p = map[x, y]
            max = maxOf(max, (maxOf(p.red, p.green, p.blue) * 255).toInt())
        }
        max
    }

    /** How many of [node]'s pixels are clearly red rather than white or grey. */
    private fun reddish(node: SemanticsNodeInteraction): Int = node.captureToImage().toPixelMap().let { map ->
        var n = 0
        for (x in 0 until map.width) for (y in 0 until map.height) {
            val p = map[x, y]
            if (p.red > 0.5f && p.green < 0.3f && p.blue < 0.3f) n++
        }
        n
    }

    @Test fun newSettingsStartOffAreKeptClampedAndReset() {
        val prefs = ApplicationProvider.getApplicationContext<Context>().getSharedPreferences("overlay1120", Context.MODE_PRIVATE)
        prefs.edit().clear().putString("overlay.topBar", OverlayTopBar.SEARCH_ONLY.name).commit()
        val upgraded = PhoneOverlayPrefs(prefs).appearance
        assertEquals("a #1032 setup keeps what it chose", OverlayTopBar.SEARCH_ONLY, upgraded.topBar)
        assertFalse(upgraded.statusBarHidden)
        assertEquals(1f, upgraded.controlsAlpha)
        assertEquals(ProgressColor.WHITE, upgraded.progressColor)

        val p = PhoneOverlayPrefs(prefs)
        p.updateAppearance { it.copy(statusBarHidden = true, controlsAlpha = 0.3f, progressColor = ProgressColor.RED) }
        val kept = PhoneOverlayPrefs(prefs).appearance
        assertTrue(kept.statusBarHidden)
        assertEquals(0.3f, kept.controlsAlpha)
        assertEquals(ProgressColor.RED, kept.progressColor)

        p.updateAppearance { it.copy(controlsAlpha = 0f) }
        assertEquals("no fade below 10%", MIN_OVERLAY_ALPHA, PhoneOverlayPrefs(prefs).appearance.controlsAlpha)

        p.resetAppearance()
        assertEquals(OverlayAppearance(), PhoneOverlayPrefs(prefs).appearance)
    }

    @Test fun statusBarHidesOnlyWhileAFeedIsOnTop() {
        assertFalse("off by default", shouldHideTouchStatusBar(isTv = false, statusBarHidden = false, feedOnScreen = true))
        assertFalse("TV keeps its own fullscreen", shouldHideTouchStatusBar(isTv = true, statusBarHidden = true, feedOnScreen = true))
        assertFalse("settings and lists keep the clock", shouldHideTouchStatusBar(isTv = false, statusBarHidden = true, feedOnScreen = false))
        assertTrue(shouldHideTouchStatusBar(isTv = false, statusBarHidden = true, feedOnScreen = true))

        val vm = recommend { it.phoneOverlay.updateAppearance { a -> a.copy(statusBarHidden = true) } }
        compose.runOnIdle { assertTrue("推荐 is a feed on top", vm.phoneOverlay.feedOnScreen) }

        compose.runOnIdle { vm.showPage(Page.SETTINGS) }
        compose.waitForIdle()
        compose.runOnIdle { assertFalse("settings bring the status bar back", vm.phoneOverlay.feedOnScreen) }

        compose.runOnIdle { vm.showPage(Page.FEED) }
        core.await { vm.embeddedFeedKey == "douyin/recommend" }
        compose.waitForIdle()
        compose.runOnIdle { assertTrue("back on 推荐 it hides again", vm.phoneOverlay.feedOnScreen) }
    }

    @Test fun pillsTimeAndProgressFadeAndTheBarTakesItsColour() {
        val vm = recommend()
        compose.onNodeWithTag(SHORT_PILLS_TAG).assertExists()
        compose.onNodeWithTag(SHORT_PROGRESS_TAG).assertExists()
        val pillsFull = brightest(compose.onNodeWithTag(SHORT_PILLS_TAG))
        val timeFull = brightest(compose.onNodeWithTag(SHORT_PROGRESS_TAG))

        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(controlsAlpha = 0.1f) } }
        compose.waitForIdle()
        val pillsFaint = brightest(compose.onNodeWithTag(SHORT_PILLS_TAG))
        val timeFaint = brightest(compose.onNodeWithTag(SHORT_PROGRESS_TAG))
        assertTrue("横屏 pill fades: $pillsFull → $pillsFaint", pillsFull > 200 && pillsFaint < pillsFull / 2)
        assertTrue("time and bar fade: $timeFull → $timeFaint", timeFull > 200 && timeFaint < timeFull / 2)

        compose.runOnIdle {
            vm.phoneOverlay.resetAppearance()
            vm.playback.seekTo(10_000)
        }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        assertEquals("white by default", 0, reddish(compose.onNodeWithTag(SHORT_PROGRESS_TAG)))
        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(progressColor = ProgressColor.RED) } }
        compose.waitForIdle()
        assertTrue("暗红 paints the played half", reddish(compose.onNodeWithTag(SHORT_PROGRESS_TAG)) > 50)
    }

    @Test fun settingsPageSetsAndPreviewsTheNewRows() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { PhoneOverlaySettingsPage(vm, onBack = {}, openPicker = {}) }
        compose.onNodeWithText("隐藏手机状态栏").performClick()
        compose.runOnIdle { assertTrue(vm.phoneOverlay.appearance.statusBarHidden) }
        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(controlsAlpha = 0.5f, progressColor = ProgressColor.AMBER) } }
        compose.onNode(hasContentDescription("预览：顶部栏显示 100%，操作栏100%，简介100%，按钮与进度条50%，进度条琥珀，状态栏隐藏")).assertExists()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("进度条颜色"))
        compose.onNodeWithText("琥珀").assertExists()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("恢复默认"))
        compose.onNodeWithText("恢复默认").performClick()
        compose.runOnIdle { assertEquals(OverlayAppearance(), vm.phoneOverlay.appearance) }
    }
}
