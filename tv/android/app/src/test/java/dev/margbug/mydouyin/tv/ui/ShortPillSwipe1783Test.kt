package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.SHORT_RAIL_TAG
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #1783, #1844: a swipe that starts on 弹 / 锁 / 横屏, on the rail or on the author steps the feed as one on the picture does; a tap still clicks. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class ShortPillSwipe1783Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private val ACTIONS = PlayActions(canLike = true, canCollect = true, canFollow = true, likeCount = 7170, commentCount = 142, favoriteCount = 173, shareCount = 234)

    private fun card(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", authorId = "sec$i", aspect = Aspect.VERTICAL, isVertical = true, durationSec = 15)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 4).map(::card))))
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-$id", Mode.DOUYIN, id, streamUrl = core.server.url("/$id.mp4").toString(), durationSec = 15, danmaku = DanmakuInfo(supported = true), actions = ACTIONS)))
                }
                "/api/v1/play/interact" -> PhoneTestCore.json(CoreJson.encodeToString(ACTIONS.copy(liked = true)))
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

    private fun open(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.runMain { vm.updateSettings { it.copy(danmakuEnabled = false) } } // flying danmaku never idle
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" }
        compose.idleMain()
        return vm
    }

    private fun SemanticsNodeInteraction.swipeUp() {
        performTouchInput {
            down(center)
            repeat(6) { moveBy(Offset(0f, -60f)) }
            up()
        }
        compose.idleMain()
    }

    @Test fun aSwipeFromThePillsOrTheRailStepsTheFeedAndClicksNothing() {
        val vm = open()
        val starts = listOf(
            { compose.onNodeWithContentDescription("弹幕") },
            { compose.onNodeWithContentDescription("锁定屏幕") },
            { compose.onNodeWithTag(SHORT_RAIL_TAG) },
        )
        starts.forEachIndexed { i, start ->
            start().swipeUp()
            core.await { vm.playbackQueue?.index == i + 1 && vm.playback.session?.id == "d${i + 1}" }
            compose.idleMain()
        }
        assertFalse("弹 stays off", vm.settings.danmakuEnabled)
        compose.onNodeWithContentDescription("锁定屏幕").assertExists()
    }

    @Test fun aSwipeFromTheAuthorStepsTheFeedAndATapOpensTheirPage() {
        val vm = open()
        compose.onNodeWithText("@作者0").swipeUp()
        core.await { vm.playbackQueue?.index == 1 && vm.playback.session?.id == "d1" }
        compose.idleMain()
        assertNull("the swipe opened no page", vm.creator)
        compose.onNodeWithText("@作者1").performClick()
        core.await { vm.creator?.authorId == "sec1" }
    }

    /** #1845: 精简右侧栏 leaves four keys; 互动 opens the other three, and a swipe that starts on it steps the feed. */
    @Test fun theCompactRailKeepsThreeKeysBehindOne() {
        val vm = open()
        compose.onNodeWithContentDescription("听抖音").assertExists()
        compose.runMain { vm.updateSettings { it.copy(douyinCompactRail = true) } }
        compose.idleMain()
        listOf("作者主页", "评论", "分享和更多").forEach { compose.onNodeWithContentDescription(it).assertExists() }
        listOf("点赞", "收藏", "听抖音").forEach { compose.onNodeWithContentDescription(it).assertDoesNotExist() }

        val menu = compose.onNodeWithContentDescription(compose.activity.getString(R.string.dy_rail_menu_open))
        menu.swipeUp()
        core.await { vm.playbackQueue?.index == 1 && vm.playback.session?.id == "d1" }
        compose.idleMain()
        menu.performClick()
        compose.idleMain()
        listOf("收藏", "听抖音").forEach { compose.onNodeWithContentDescription(it).assertExists() }
        compose.onNodeWithContentDescription("点赞").performClick()
        core.await { vm.playback.session?.actions?.liked == true }
        compose.idleMain()
        compose.onNodeWithContentDescription("收藏").assertDoesNotExist()
        menu.assertIsSelected()
    }

    @Test fun aTapOnAPillClicksItAndNeverReachesThePicture() {
        val vm = open()
        val playing = compose.runMain { vm.playback.player?.playWhenReady }
        compose.onNodeWithContentDescription("锁定屏幕").performClick()
        core.await { vm.toast?.message == "已锁定屏幕" }
        assertEquals(playing, compose.runMain { vm.playback.player?.playWhenReady })
        assertEquals("d0", vm.playback.session?.id)
    }
}
