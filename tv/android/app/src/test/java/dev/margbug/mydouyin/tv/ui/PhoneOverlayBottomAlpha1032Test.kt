package dev.margbug.mydouyin.tv.ui

import android.graphics.Color as AndroidColor
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.OverlayAppearance
import dev.margbug.mydouyin.tv.ui.phone.SHORT_DRAMA_BAR_TAG
import dev.margbug.mydouyin.tv.ui.phone.SHORT_PILLS_TAG
import dev.margbug.mydouyin.tv.ui.phone.SHORT_PROGRESS_TAG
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

/**
 * #1032 post-release regression test:
 * Verifies bottom-left 弹幕 (弹), 全屏/横屏 pill, bottom/bottom-right progress bar & time, and
 * Hongguo drama bar all dim cleanly when the user lowers overlay opacity (both via controlsAlpha
 * and via captionAlpha).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneOverlayBottomAlpha1032Test {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun douyin(i: Int) = MediaCard(
        Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", authorId = "sec-$i",
        aspect = Aspect.VERTICAL, isVertical = true,
    )

    private fun hongguo(i: Int) = MediaCard(
        Mode.HONGGUO, "h$i", "热播短剧$i", author = "短剧出品$i",
        aspect = Aspect.PORTRAIT, isVertical = true, totalEpisodes = 20,
    )

    @Before
    fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 2).map(::douyin))))
                path == "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"刷剧","kind":"short_feed"}]}""")
                path == "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 2).map(::hongguo))))
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s = if (r.source == Mode.HONGGUO) {
                        PlaySession(
                            "s-${r.id}", Mode.HONGGUO, r.id, title = "热播短剧", author = "短剧出品",
                            streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 45,
                            danmaku = DanmakuInfo(supported = true),
                            episodes = listOf(Episode(0, "e0", "第1集"), Episode(1, "e1", "第2集")),
                            actions = PlayActions(canCollect = true, favoriteCount = 12),
                        )
                    } else {
                        PlaySession(
                            "s-${r.id}", Mode.DOUYIN, r.id, title = "抖音短片", author = "作者", authorId = "sec-${r.id}",
                            streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 30,
                            danmaku = DanmakuInfo(supported = true),
                            actions = PlayActions(canLike = true, canCollect = true, likeCount = 5),
                        )
                    }
                    PhoneTestCore.json(CoreJson.encodeToString(s))
                }
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    @After
    fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun brightest(node: SemanticsNodeInteraction): Int {
        val bmp = node.captureToImage().asAndroidBitmap()
        return try {
            val pixels = IntArray(bmp.width * bmp.height)
            bmp.getPixels(pixels, 0, bmp.width, 0, 0, bmp.width, bmp.height)
            var max = 0
            for (c in pixels) {
                max = maxOf(max, AndroidColor.red(c), AndroidColor.green(c), AndroidColor.blue(c))
            }
            max
        } finally {
            bmp.recycle()
        }
    }

    @Test
    fun effectiveControlsAlphaFollowsBothControlsAndCaptionOpacity() {
        assertEquals(1f, OverlayAppearance().effectiveControlsAlpha(), 0.001f)
        assertEquals(0.2f, OverlayAppearance(controlsAlpha = 0.2f).effectiveControlsAlpha(), 0.001f)
        assertEquals(0.15f, OverlayAppearance(captionAlpha = 0.15f).effectiveControlsAlpha(), 0.001f)
        assertEquals(0.2f, OverlayAppearance(captionAlpha = 0.4f, controlsAlpha = 0.2f).effectiveControlsAlpha(), 0.001f)
        assertEquals(0.8f, OverlayAppearance(captionShown = false, captionAlpha = 0.1f, controlsAlpha = 0.8f).effectiveControlsAlpha(), 0.001f)
    }

    private fun advanceFrames(ms: Long = 0L) {
        if (ms > 0L) {
            compose.mainClock.advanceTimeBy(ms)
            ShadowLooper.idleMainLooper()
        }
        repeat(3) {
            compose.mainClock.advanceTimeByFrame()
            ShadowLooper.idleMainLooper()
        }
    }

    @Test
    fun danmakuFullscreenPillsAndBottomRightProgressDimWithCaptionAndControlsOpacity() {
        // DanmakuLayer runs an infinite per-frame loop while danmaku is active; drive frames manually so idleMain never spins.
        compose.mainClock.autoAdvance = false
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await {
            compose.mainClock.advanceTimeByFrame()
            vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0"
        }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        // Let PhoneShell's AnimatedVisibility exit animation for PhoneFloatingDock (300ms) finish cleanly before sampling.
        advanceFrames(ms = 600L)

        // All three controls from the #1032 report are present: 弹幕 toggle, 横屏 (fullscreen) pill, progress+time.
        compose.onNodeWithContentDescription("弹幕").assertExists()
        compose.onNodeWithText("横屏").assertExists()
        compose.onNodeWithTag(SHORT_PROGRESS_TAG).assertExists()

        val danmakuFull = brightest(compose.onNodeWithContentDescription("弹幕"))
        val pillsFull = brightest(compose.onNodeWithTag(SHORT_PILLS_TAG))
        val progressFull = brightest(compose.onNodeWithTag(SHORT_PROGRESS_TAG))

        // Lowering captionAlpha alone (the #1032 workflow) dims bottom-left 弹幕/横屏 AND bottom-right progress+time.
        compose.runMain { vm.phoneOverlay.updateAppearance { it.copy(captionAlpha = 0.1f) } }
        advanceFrames()
        val danmakuFaintByCaption = brightest(compose.onNodeWithContentDescription("弹幕"))
        val pillsFaintByCaption = brightest(compose.onNodeWithTag(SHORT_PILLS_TAG))
        val progressFaintByCaption = brightest(compose.onNodeWithTag(SHORT_PROGRESS_TAG))
        assertTrue("弹幕 toggle dims with captionAlpha: $danmakuFull → $danmakuFaintByCaption", danmakuFull > 200 && danmakuFaintByCaption < danmakuFull / 2)
        assertTrue("横屏/锁屏 pills dim with captionAlpha: $pillsFull → $pillsFaintByCaption", pillsFull > 200 && pillsFaintByCaption < pillsFull / 2)
        assertTrue("progress bar & time dim with captionAlpha: $progressFull → $progressFaintByCaption", progressFull > 200 && progressFaintByCaption < progressFull / 2)

        // Resetting restores brightness, and lowering controlsAlpha also dims all of them.
        compose.runMain { vm.phoneOverlay.resetAppearance() }
        advanceFrames()
        compose.runMain { vm.phoneOverlay.updateAppearance { it.copy(controlsAlpha = 0.1f) } }
        advanceFrames()
        val danmakuFaintByControls = brightest(compose.onNodeWithContentDescription("弹幕"))
        val progressFaintByControls = brightest(compose.onNodeWithTag(SHORT_PROGRESS_TAG))
        assertTrue("弹幕 toggle dims with controlsAlpha: $danmakuFull → $danmakuFaintByControls", danmakuFaintByControls < danmakuFull / 2)
        assertTrue("progress bar & time dim with controlsAlpha: $progressFull → $progressFaintByControls", progressFaintByControls < progressFull / 2)
    }

    @Test
    fun hongguoDramaBarDimsWithOverlayOpacity() {
        compose.mainClock.autoAdvance = false
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await {
            compose.mainClock.advanceTimeByFrame()
            vm.embeddedFeedKey == "hongguo/recommend" && vm.playback.session?.id == "h0"
        }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        advanceFrames(ms = 600L)

        compose.onNodeWithTag(SHORT_DRAMA_BAR_TAG).assertExists()
        val dramaFull = brightest(compose.onNodeWithTag(SHORT_DRAMA_BAR_TAG))

        compose.runMain { vm.phoneOverlay.updateAppearance { it.copy(controlsAlpha = 0.1f) } }
        advanceFrames()
        val dramaFaint = brightest(compose.onNodeWithTag(SHORT_DRAMA_BAR_TAG))
        assertTrue("Hongguo drama bar dims: $dramaFull → $dramaFaint", dramaFull > 200 && dramaFaint < dramaFull / 2)
    }
}
