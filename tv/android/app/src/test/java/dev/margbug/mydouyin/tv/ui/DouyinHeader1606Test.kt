package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.phone.PHONE_DOCK_TAG
import dev.margbug.mydouyin.tv.ui.phone.SettingsSubpage
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * An upright phone's header is one row: the platform switch (#1699), then the channel strip, which no refresh or
 * search button squeezes (#1606, #1646). 抖音's feed keeps the dock, whose 搜索 took over from the header.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinHeader1606Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            if (req.requestUrl!!.encodedPath == "/api/v1/modes/hongguo/channels") PhoneTestCore.json(
                """{"channels":[{"id":"binge","title":"刷剧","kind":"grid"},{"id":"recommend","title":"推荐","kind":"grid"},
                    {"id":"live_action","title":"真人","kind":"grid"}]}""",
            )
            else if (req.requestUrl!!.encodedPath != "/api/v1/modes/douyin/channels") null
            else PhoneTestCore.json(
                """{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"app","title":"App 推荐","kind":"short_feed"},
                    {"id":"picks","title":"精选","kind":"grid"},{"id":"follow","title":"关注","kind":"grid"}]}""",
            )
        }
    }

    @After fun tearDown() = core.stop()

    private fun tab(title: String) = compose.onNodeWithText(title).getUnclippedBoundsInRoot()

    private fun open(mode: Mode): AppViewModel {
        val vm = core.readyVm(mode)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { (vm.channels.valueOrNull?.size ?: 0) >= 3 }
        return vm
    }

    private fun assertOneRow(titles: List<String>) {
        val switch = compose.onNodeWithContentDescription("切换平台", substring = true).assertIsDisplayed().getUnclippedBoundsInRoot()
        assertTrue("the switch leads the row", switch.left < 16.dp && switch.right <= tab(titles.first()).left)
        assertTrue("two tabs fit whole beside it", tab(titles[1]).right <= 300.dp)
        titles.zipWithNext { a, b -> assertTrue("$a then $b on one row", tab(a).right <= tab(b).left && tab(a).top == tab(b).top) }
    }

    @Test
    @Config(sdk = [35], qualifiers = "w360dp-h800dp-port-xxhdpi")
    fun hongguoTabsShareOneRow() {
        open(Mode.HONGGUO)
        assertOneRow(listOf("刷剧", "推荐", "真人"))
    }

    @Test
    @Config(sdk = [35], qualifiers = "w375dp-h812dp-port-xhdpi")
    fun douyinPutsTheInboxBesideRecommendAndKeepsTheDockUnderItsFeed() {
        open(Mode.DOUYIN)
        assertOneRow(listOf("推荐", "私信", "App 推荐", "精选"))
        compose.onNodeWithTag(PHONE_DOCK_TAG).assertExists()
    }

    /** #1708: 设置 arranges 私信 as it does the core's own tabs, and the strip follows. */
    @Test
    @Config(sdk = [35], qualifiers = "w375dp-h812dp-port-xhdpi")
    fun settingsMovesAndHidesTheInbox() {
        val vm = open(Mode.DOUYIN)
        fun list() = compose.onNode(hasScrollToIndexAction())
        fun openTabs() {
            compose.onNodeWithText("设置").performClick()
            list().performScrollToNode(hasText(SettingsSubpage.TABS.title))
            compose.onNodeWithText(SettingsSubpage.TABS.title).performClick()
            core.await { vm.tabCatalog[Mode.DOUYIN] is Load.Ready }
        }
        openTabs()
        list().performScrollToNode(hasContentDescription("上移私信"))
        compose.onNodeWithContentDescription("上移私信").performClick()
        compose.runMain { vm.showPage(Page.FEED) }
        assertOneRow(listOf("私信", "推荐", "App 推荐"))

        openTabs()
        list().performScrollToNode(hasText("私信"))
        compose.onNodeWithText("私信").performClick()
        compose.runMain { vm.showPage(Page.FEED) }
        assertOneRow(listOf("推荐", "App 推荐"))
        compose.onNodeWithText("私信").assertDoesNotExist()
    }
}
