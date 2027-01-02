package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import dev.margbug.mydouyin.tv.ui.saveUiCapture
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

/** #1969: a live room met in 抖音推荐 has its chat on screen and no comments; its 评论 key only brought up the site's error. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveRoomNoComments1969Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(
                        FeedPage(
                            items = listOf(
                                MediaCard(Mode.DOUYIN, "live:1", "直播标题", author = "主播", authorId = "sec-1", aspect = Aspect.VERTICAL, isVertical = true, isLive = true),
                                MediaCard(Mode.DOUYIN, "d1", "抖音短片", author = "作者", authorId = "sec-2", aspect = Aspect.VERTICAL, isVertical = true),
                            ),
                        ),
                    ),
                )
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val live = r.id.startsWith("live:")
                    PhoneTestCore.json(
                        CoreJson.encodeToString(
                            PlaySession(
                                "s-${r.id}", Mode.DOUYIN, r.id, title = if (live) "直播标题" else "抖音短片", author = if (live) "主播" else "作者", authorId = "sec",
                                streamUrl = core.server.url("/v.mp4").toString(), isVertical = true, isLive = live, durationSec = if (live) 0 else 15,
                                danmaku = DanmakuInfo(supported = true, mode = if (live) DanmakuMode.LIVE else DanmakuMode.VOD),
                                actions = if (live) PlayActions(canFollow = true) else PlayActions(canLike = true, canCollect = true, likeCount = 1947, commentCount = 23),
                            ),
                        ),
                    )
                }
                path.endsWith("/comments") -> PhoneTestCore.json("""{"error":{"code":"upstream","message":"dy: /aweme/v1/web/comment/list/: status 5"}}""", 502)
                path.endsWith(".mp4") -> PhoneTestCore.json("", 404)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun open(setup: (AppViewModel) -> Unit = {}) {
        vm = core.readyVm(Mode.DOUYIN).also(setup)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        settle("live:1")
    }

    private fun settle(id: String) {
        core.await { vm.playback.session?.id == id }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
    }

    private fun keys(label: String) = compose.onAllNodesWithContentDescription(label).fetchSemanticsNodes().size

    @Test fun aLiveRoomsRailLeavesOutCommentsAndAVideosKeepsThem() {
        open()
        compose.saveUiCapture("1969-live")
        assertEquals("the room's rail", listOf(0, 0, 1, 1), listOf("评论", "弹幕", "分享和更多", "作者主页").map(::keys))

        compose.runMain { vm.stepShortFeed(1) }
        settle("d1")
        compose.saveUiCapture("1969-video")
        assertEquals(1, keys("评论"))
        compose.onNodeWithContentDescription("评论").performClick()
        core.await { core.paths().any { it.endsWith("/comments") } }
    }

    /** 四象限自定义手势's 打开评论 asked for a room's comments just the same. */
    @Test fun theCommentsGestureDoesNotAskForARoomsComments() {
        open {
            it.phoneOverlay.updateGestures { g -> g.copy(enabled = true).with(GestureSlot(Quadrant.TOP_RIGHT, QuadrantGesture.DOUBLE_TAP), GestureAction.COMMENTS) }
        }
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.7f, height * 0.35f)) }
        compose.mainClock.advanceTimeBy(1_000)
        compose.mainClock.autoAdvance = true
        compose.idleMain()
        assertEquals("直播间没有评论", vm.toast?.message)
        assertTrue(compose.onAllNodes(hasText("status 5", substring = true)).fetchSemanticsNodes().isEmpty())
        assertTrue(core.paths().none { it.endsWith("/comments") })
    }
}
