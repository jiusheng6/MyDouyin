package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.net.URLDecoder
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

/** #1988: a dead site in MyTV's 片库 leaves the remote its 站点 row, 片源管理 and the rail, not 重试 alone. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@OptIn(androidx.compose.ui.test.ExperimentalTestApi::class)
class TvboxDeadSite1988Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val sites = FilterGroup("site", "站点", listOf("甲站", "乙站", "坏站").map { FilterOption(it, it) })
    private val asked = java.util.concurrent.CopyOnWriteArrayList<Map<String, String>>()

    /** The site shown when none is picked. */
    private var default = "甲站"

    @Before fun setUp() {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/tvbox/channels" -> PhoneTestCore.json(
                    """{"channels":[{"id":"library","title":"片库","kind":"grid"},{"id":"sources","title":"片源","kind":"sources"}]}""",
                )
                "/api/v1/modes/tvbox/feed" -> {
                    val filter = url.queryParameter("filter").orEmpty().split("&").filter { it.isNotEmpty() }
                        .associate { it.substringBefore("=") to URLDecoder.decode(it.substringAfter("="), "UTF-8") }
                    asked += filter
                    val site = filter["site"] ?: default
                    if (site == "坏站") {
                        PhoneTestCore.json(
                            """{"error":{"code":"upstream","message":"这个站点没有返回影片内容","action":"retry","filters":[${CoreJson.encodeToString(sites)}]}}""", 502,
                        )
                    } else {
                        val types = FilterGroup("type", "分类", listOf("电影", "剧集").map { FilterOption("$site-$it", "$site$it") })
                        PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(8) { MediaCard(Mode.TVBOX, "$site-$it", "${site}影片$it") }, filters = listOf(sites, types))))
                    }
                }
                "/api/v1/search/suggest" -> PhoneTestCore.json(
                    if (url.queryParameter("q").isNullOrEmpty()) """{"suggestions":[],"hot":["三体","流浪地球","狂飙"],"recent":[]}""" else """{"suggestions":[],"hot":[],"recent":[]}""",
                )
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() = core.stop()

    private fun library(): AppViewModel {
        val vm = core.readyVm(Mode.TVBOX)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        core.await { vm.channelId == "library" && load(vm).let { it != null && it !is Load.Loading } }
        settle()
        return vm
    }

    private fun load(vm: AppViewModel) = vm.feeds[vm.feedKey(Mode.TVBOX, "library")]?.load
    private fun settle() = repeat(6) { compose.idleMain() }
    private fun pill(label: String): SemanticsNodeInteraction = compose.onNode(hasText(label) and hasClickAction())

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        settle()
    }

    private fun focused(): String = compose.onAllNodes(isFocused()).fetchSemanticsNodes().lastOrNull()
        ?.config?.getOrNull(SemanticsProperties.Text).orEmpty().joinToString("")

    @Test fun pickingADeadSiteKeepsTheSitesTheRailAndBackInReach() {
        val vm = library()
        pill("甲站剧集").performSemanticsAction(SemanticsActions.RequestFocus)
        press(Key.DirectionCenter)
        core.await { asked.last()["type"] == "甲站-剧集" && load(vm) is Load.Ready }
        pill("坏站").performSemanticsAction(SemanticsActions.RequestFocus)
        press(Key.DirectionCenter)
        core.await { load(vm) is Load.Failed }
        settle()
        compose.saveUiCapture("1988-dead-site")
        pill("坏站").assertIsFocused()
        pill("片源管理").assertIsDisplayed()
        pill("甲站电影").assertDoesNotExist()

        press(Key.DirectionDown)
        assertEquals("重试", focused())
        press(Key.DirectionLeft)
        assertEquals(RemoteState.BrowseRail, vm.remote)
        assertTrue(focused(), "片库" in focused())
        press(Key.DirectionRight)
        assertEquals("重试", focused())
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        settle()
        assertEquals(RemoteState.BrowseRail, vm.remote)

        // Another site opens, without the category of the one left.
        press(Key.DirectionRight)
        press(Key.DirectionDown)
        press(Key.DirectionUp)
        assertEquals("坏站", focused())
        press(Key.DirectionLeft)
        assertEquals("乙站", focused())
        press(Key.DirectionCenter)
        core.await { load(vm) is Load.Ready }
        assertEquals(mapOf("site" to "乙站"), asked.last())
        compose.onNodeWithText("乙站影片0").assertIsDisplayed()
    }

    @Test fun aSiteDeadFromTheStartStillOffersTheOthersAfterRetry() {
        default = "坏站"
        val vm = library()
        assertTrue(load(vm) is Load.Failed)
        pill("重试").performSemanticsAction(SemanticsActions.RequestFocus)
        val before = asked.size
        press(Key.DirectionCenter)
        core.await { asked.size > before && load(vm) is Load.Failed }
        settle()
        compose.saveUiCapture("1988-dead-retry")
        // The remote is not left without a focus once 重试 goes and comes back.
        assertEquals("重试", focused())
        press(Key.DirectionUp)
        assertEquals("坏站", focused())
        press(Key.DirectionLeft)
        press(Key.DirectionCenter)
        core.await { load(vm) is Load.Ready }
    }

    /** MyTV's words are matched by the initials typed on the nine-key pad. */
    @Test fun searchOffersTitlesByTheirInitials() {
        val vm = library()
        compose.runMain { vm.openModeSearch() }
        core.await { vm.search.suggest.hot.isNotEmpty() }
        compose.runMain { "LLDQ".forEach { vm.pickLetter(it.toString()) } }
        settle()
        compose.saveUiCapture("1988-initials")
        pill("流浪地球").assertIsDisplayed()
        pill("三体").assertDoesNotExist()
    }
}
