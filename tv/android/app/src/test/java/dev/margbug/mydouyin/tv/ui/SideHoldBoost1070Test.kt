package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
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
 * #1070: in Douyin and 红果 on a phone a hold on either side of the picture plays at 2× with 「▶▶ 2× 倍速中」, and
 * lifting hands back the speed it had. The right side is mostly the action rail, whose buttons took the hold from the
 * stage; a hold there is 2× now, and a tap on them still does what it did.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class SideHoldBoost1070Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun douyin(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", authorId = "sec-$i", aspect = Aspect.VERTICAL, isVertical = true)
    private fun drama(i: Int) = MediaCard(Mode.HONGGUO, "h$i", "短剧$i", aspect = Aspect.VERTICAL, isVertical = true, totalEpisodes = 3)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 3).map(::douyin))))
                path == "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""")
                path == "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 3).map(::drama))))
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s = if (r.source == Mode.HONGGUO) PlaySession(
                        sessionId = "s-${r.id}-${r.episodeIndex}", source = Mode.HONGGUO, id = r.id, title = "短剧 ${r.id}",
                        streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 60,
                        episodes = List(3) { Episode(index = it, id = "${r.id}-ep$it", title = "第${it + 1}集") },
                        currentEpisodeIndex = r.episodeIndex,
                        actions = PlayActions(canFollow = true),
                    ) else PlaySession(
                        "s-${r.id}", Mode.DOUYIN, r.id, author = "作者", authorId = "sec-${r.id}",
                        streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 15,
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

    private fun ready(vm: AppViewModel): AppViewModel {
        compose.runOnIdle {
            vm.playback.onFirstFrameRendered()
            vm.playback.setPlaybackSpeed(1.25f)
        }
        compose.waitForIdle()
        return vm
    }

    private fun recommend(mode: Mode, first: String): AppViewModel {
        val vm = core.readyVm(mode).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == first }
        return ready(vm)
    }

    private fun pushed(card: MediaCard, cards: List<MediaCard>): AppViewModel {
        val vm = core.readyVm(card.source).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle { vm.openCard(card, cards, null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == card.id }
        return ready(vm)
    }

    /** Holds [node] at [at] (fractions of its size) for 800 ms, checks 2× and its badge, lifts and checks 1.25× is back. */
    private fun holdBoosts(vm: AppViewModel, where: String, node: SemanticsNodeInteraction = compose.onRoot(), at: Offset = Offset(0.5f, 0.5f)) {
        node.performTouchInput { down(Offset(width * at.x, height * at.y)) }
        compose.mainClock.advanceTimeBy(800)
        compose.runOnIdle {
            assertTrue("a hold on $where plays at 2×", vm.playback.boosted)
            assertEquals(2f, vm.playback.rate)
        }
        compose.onNodeWithText("▶▶ 2× 倍速中").assertExists()
        node.performTouchInput { up() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        compose.runOnIdle {
            assertTrue("lifting on $where ends 2×", !vm.playback.boosted)
            assertEquals("lifting on $where hands back the speed it had", 1.25f, vm.playback.rate)
        }
        compose.onNodeWithText("▶▶ 2× 倍速中").assertDoesNotExist()
    }

    private fun holdBothSides(vm: AppViewModel) {
        holdBoosts(vm, "the left edge", at = Offset(0.02f, 0.45f))
        holdBoosts(vm, "the left side", at = Offset(0.1f, 0.6f))
        holdBoosts(vm, "the right edge above the rail", at = Offset(0.98f, 0.25f))
        holdBoosts(vm, "the rail's comment button", compose.onNodeWithContentDescription("评论"))
        holdBoosts(vm, "the rail's share button", compose.onNodeWithContentDescription("分享和更多"))
    }

    private fun phase(vm: AppViewModel) = (vm.remote as? RemoteState.ShortFeed)?.phase

    @Test fun douyinRecommendHoldsOnBothSides() = holdBothSides(recommend(Mode.DOUYIN, "d0"))

    @Test fun hongguoRecommendHoldsOnBothSides() = holdBothSides(recommend(Mode.HONGGUO, "h0"))

    @Test fun douyinPushedHoldsOnBothSidesAndTheRailStillTaps() {
        val cards = (0 until 3).map(::douyin)
        val vm = pushed(cards[0], cards)
        holdBothSides(vm)
        assertEquals("a hold on 评论 never opens the comments", ShortPhase.FEED_PLAYING, phase(vm))
        compose.onNodeWithContentDescription("评论").performClick()
        compose.waitForIdle()
        assertEquals("a tap on 评论 still opens them", ShortPhase.SIDE_DRAWER, phase(vm))
    }

    @Test fun douyinSideDoubleTapStillLikes() {
        val cards = (0 until 3).map(::douyin)
        val vm = pushed(cards[0], cards)
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.04f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(100)
        assertEquals("liked before the site answers", true, vm.playback.session?.actions?.liked)
        assertTrue("a double tap is no hold", !vm.playback.boosted)
        compose.mainClock.autoAdvance = true
    }

    @Test fun hongguoBingeHoldsOnBothSidesAndTheRailStillTaps() {
        val d = drama(7)
        val vm = pushed(d, listOf(d))
        holdBothSides(vm)
        holdBoosts(vm, "the rail's 选集 button", compose.onNodeWithContentDescription("选集"))
        assertEquals("a hold on 选集 never opens the episodes", ShortPhase.FEED_PLAYING, phase(vm))
        compose.onNodeWithContentDescription("选集").performClick()
        compose.waitForIdle()
        assertEquals(ShortPhase.SIDE_DRAWER, phase(vm))
    }

    /** Landscape keeps #1081's brightness and volume pans at the sides; a still hold there is 2×. */
    @Test
    @Config(qualifiers = "w844dp-h390dp-land-xhdpi")
    fun hongguoLandscapeHoldsOnBothSides() {
        val d = drama(7)
        val vm = pushed(d, listOf(d))
        holdBoosts(vm, "the left side", at = Offset(0.05f, 0.5f))
        holdBoosts(vm, "the right side", at = Offset(0.95f, 0.2f))
        holdBoosts(vm, "the rail's comment button", compose.onNodeWithContentDescription("评论"))
    }
}
