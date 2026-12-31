package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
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
 * #987: in Douyin 推荐 on a phone, a sideways swipe in the top quarter of the video steps the top tabs, as the
 * browse list's swipe does (#755), and one in the middle opens the author's page. The pushed feed, without top
 * tabs, and the bottom quarter's seek are in PhoneShortFeedTest.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinSideways987Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun card(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", authorId = "sec-$i", aspect = Aspect.VERTICAL, isVertical = true)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 4).map(::card))))
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    val s = PlaySession(
                        "s-$id", Mode.DOUYIN, id, author = "作者", authorId = "sec-$id",
                        streamUrl = core.server.url("/$id.mp4").toString(), isVertical = true, durationSec = 15,
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(s))
                }
                else -> if (url.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun openRecommend(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" }
        return vm
    }

    private fun swipeLeftAt(y: Float) = compose.onRoot().performTouchInput {
        swipe(Offset(width * 0.75f, height * y), Offset(width * 0.2f, height * y), durationMillis = 200)
    }

    @Test fun leftSwipeInTheTopQuarterStepsToTheNextTab() {
        val vm = openRecommend()
        swipeLeftAt(0.2f)
        core.await { vm.channelId == "hot" }
        assertNull("the top quarter steps tabs, not to the author", vm.creator)
    }

    @Test fun leftSwipeInTheMiddleOpensTheAuthorAndKeepsTheTab() {
        val vm = openRecommend()
        swipeLeftAt(0.5f)
        core.await { vm.creator != null }
        assertEquals("sec-d0", vm.creator?.authorId)
        assertEquals("recommend", vm.channelId)
    }

    /** #1755: 发现 tapped over the swipe feed starts it over from the first video and reloads it. */
    @Test fun tappingDiscoverAgainStartsTheFeedOver() {
        val vm = openRecommend()
        compose.runMain { vm.stepShortFeed(2) }
        core.await { vm.playback.session?.id == "d2" }
        compose.onNodeWithText("发现").performClick()
        assertTrue(vm.browseRefreshing)
        core.await { !vm.browseRefreshing && vm.playback.session?.id == "d0" }
        assertEquals(0, vm.playbackQueue?.index)
        compose.onNodeWithText("切换平台").assertDoesNotExist()
    }

    /** #1689: without 左滑进入作者主页 the top quarter still steps the tabs, and the middle leaves both alone. */
    @Test fun withTheAuthorSwipeOffOnlyTheTopQuarterStepsTabs() {
        val vm = openRecommend()
        compose.runMain { vm.updateLeftSwipeOpensAuthor(false) }
        swipeLeftAt(0.5f)
        compose.waitForIdle()
        assertNull(vm.creator)
        assertEquals("recommend", vm.channelId)
        swipeLeftAt(0.2f)
        core.await { vm.channelId == "hot" }
        compose.runMain { vm.updateLeftSwipeOpensAuthor(true) }
    }

    /** #1660: the author's page follows the finger over the video, which plays on until the page covers it. */
    @Test fun theAuthorsPageFollowsTheFingerAndSpringsBackWhenLetGoEarly() {
        val vm = openRecommend()
        fun pageLeft() = compose.onNodeWithContentDescription("返回").fetchSemanticsNode().positionInRoot.x
        compose.onRoot().performTouchInput {
            down(Offset(width * 0.75f, centerY))
            repeat(6) { moveBy(Offset(-width * 0.05f, 0f)) }
        }
        compose.waitForIdle()
        val width = compose.onRoot().fetchSemanticsNode().size.width
        compose.saveUiCapture("creator-push")
        assertEquals("the page is as far in as the finger went", width * 0.7f, pageLeft(), width * 0.06f)
        assertNull("the player is still there", vm.creator)
        assertEquals("d0", vm.playback.session?.id)

        compose.onRoot().performTouchInput { moveBy(Offset(width * 0.28f, 0f)); up() }
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription("返回").assertCountEquals(0)
        assertNull(vm.creator)

        swipeLeftAt(0.5f)
        core.await { vm.remote == RemoteState.CreatorSheet }
        compose.waitForIdle()
        assertTrue("the page has come to rest", pageLeft() < width * 0.1f)

        compose.onNodeWithContentDescription("返回").performClick()
        core.await { vm.remote is RemoteState.Browse && vm.playback.session?.id == "d0" }
        compose.onAllNodesWithContentDescription("返回").assertCountEquals(0)
    }

    /** #1593: back from the author's page goes to the video it was opened from, where it was, then to the search. */
    @Test fun backFromTheAuthorReturnsToTheVideoThenTheSearch() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.runMain { vm.showPage(Page.SEARCH) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val results = (0 until 4).map(::card)
        compose.runMain { vm.openCard(results[2], results) }
        core.await { vm.playback.session?.id == "d2" }
        compose.runMain { vm.playback.seekTo(9_000) }

        swipeLeftAt(0.5f)
        core.await { vm.creator?.authorId == "sec-d2" && vm.remote == RemoteState.CreatorSheet }
        assertNull(vm.playback.session)

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "d2" }
        assertEquals(results, vm.playbackQueue?.cards)
        assertEquals(9_000L, vm.playback.positionMs())

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertEquals(Page.SEARCH, vm.page)
    }
}
