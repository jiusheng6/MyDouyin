package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Load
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

/** #1956: B 站's banner and 继续观看 each hide from 设置, and one switch hides 热搜 on every platform's search. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h892dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HideRecommendations1956Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var vm by mutableStateOf<AppViewModel?>(null)

    private fun card(i: Int) = MediaCard(Mode.BILI, "BV$i", "视频$i", author = "UP主$i", aspect = Aspect.LANDSCAPE, durationSec = 60)

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"首页","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(
                        FeedPage(
                            items = List(12, ::card),
                            filters = listOf(FilterGroup("zone", "分区", listOf(FilterOption("", "推荐"), FilterOption("1", "动画"), FilterOption("2", "游戏")))),
                        ),
                    ),
                )
                "/api/v1/hub/history" -> PhoneTestCore.json("""{"items":[{"source":"bili","id":"BVseen","title":"看到一半的视频","progressSec":20,"durationSec":60}]}""")
                "/api/v1/search/suggest" -> when (url.queryParameter("mode")) {
                    "douyin" -> PhoneTestCore.json("""{"hot":["抖热1","抖热2"]}""")
                    "bili" -> PhoneTestCore.json("""{"hot":["B热1","B热2"],"recent":["搜过的词"]}""")
                    else -> PhoneTestCore.json("""{"hot":[]}""")
                }
                else -> null
            }
        }
    }

    @After fun tearDown() = core.stop()

    private fun launch() {
        val first = vm == null
        vm = core.readyVm(Mode.BILI).also { compose.runMain { it.refreshHistory() } }
        if (first) compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { vm?.let { AppRoot(it) } } }
        core.await { vm!!.feeds[vm!!.feedKey(Mode.BILI, "home")]?.load is Load.Ready && vm!!.history is Load.Ready }
        compose.idleMain()
    }

    private fun dock(tab: String) {
        compose.onAllNodesWithText(tab).onLast().performClick()
        compose.idleMain()
    }

    private fun scrollTo(text: String) {
        compose.onAllNodes(hasScrollToNodeAction()).onLast().performScrollToNode(hasText(text))
        compose.idleMain()
    }

    private fun press(text: String) {
        scrollTo(text)
        compose.onNodeWithText(text).performClick()
        compose.idleMain()
    }

    private fun shows(text: String) = compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()
    private fun resumes() = compose.onAllNodesWithText("继续观看", substring = true).fetchSemanticsNodes().isNotEmpty()
    private fun banner() = compose.onAllNodes(hasContentDescription("播放视频0")).fetchSemanticsNodes().isNotEmpty()
    private fun top(text: String) = compose.onAllNodesWithText(text).onFirst().getUnclippedBoundsInRoot().top

    @Test fun biliHomeStartsAtItsVideosOnceBothAreHidden() {
        launch()
        assertTrue(banner() && resumes())
        compose.saveUiCapture("1956-bili-before")

        dock("设置")
        press("平台账号与代理")
        press("B 站隐藏顶部推荐")
        press("B 站隐藏继续观看")
        compose.saveUiCapture("1956-settings-bili")
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        dock("发现")

        assertTrue("the banner and 继续观看 are gone", !banner() && !resumes())
        // The banner's four go back to the grid, in the order the site gave them.
        assertTrue(shows("视频0") && top("视频0") == top("视频1") && top("视频0") < top("视频2"))
        assertTrue("the channel's own filters stay", shows("动画"))
        compose.saveUiCapture("1956-bili-after")

        // The next launch keeps them hidden.
        launch()
        assertTrue(!banner() && !resumes() && shows("视频0"))
    }

    @Test fun eachOfTheTwoHidesAlone() {
        launch()
        dock("设置")
        press("平台账号与代理")
        press("B 站隐藏继续观看")
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        dock("发现")
        assertTrue(banner() && !resumes())
    }

    @Test fun noPlatformsSearchShowsHotWordsOnceHidden() {
        launch()
        dock("搜索")
        core.await { shows("抖音热搜") && shows("B热1") }
        compose.saveUiCapture("1956-search-before")

        dock("设置")
        press("隐藏搜索热搜")
        compose.saveUiCapture("1956-settings-hot")
        dock("搜索")
        core.await { shows("搜过的词") }
        assertTrue("全部", !shows("抖音热搜") && !shows("B热1") && !shows("抖热1"))
        compose.saveUiCapture("1956-search-after")
        compose.runMain { vm!!.openModeSearch(Mode.DOUYIN) }
        core.await { vm!!.search.suggest.hot.isNotEmpty() }
        compose.idleMain()
        assertTrue("one platform", !shows("抖音热搜榜") && !shows("抖热1"))

        launch()
        dock("搜索")
        core.await { shows("搜过的词") }
        assertEquals("kept by the next launch", false, shows("抖音热搜") || shows("B热1"))
    }
}
