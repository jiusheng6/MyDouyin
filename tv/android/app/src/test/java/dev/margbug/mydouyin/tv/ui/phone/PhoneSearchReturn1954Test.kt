package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasSetTextAction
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
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import dev.margbug.mydouyin.tv.ui.saveUiCapture
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.Rule
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1954: Back from a result finds the search where it was left; search opened from another page starts clean. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h892dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneSearchReturn1954Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private fun card(mode: Mode, i: Int) = MediaCard(
        mode, when (mode) {
            Mode.LIVE -> "huya:$i"
            Mode.BILI -> "BV1xx411c%03d".format(i)
            else -> "$i"
        },
        "结果$i", author = "作者$i", isLive = mode == Mode.LIVE, durationSec = 60,
        aspect = if (mode == Mode.DOUYIN) Aspect.VERTICAL else Aspect.LANDSCAPE, isVertical = mode == Mode.DOUYIN,
    )

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/search" -> {
                    val mode = Mode.fromId(url.queryParameter("mode").orEmpty()) ?: Mode.BILI
                    PhoneTestCore.json(CoreJson.encodeToString(SearchResponse(listOf(SearchSection(mode, label = mode.id, items = List(60) { card(mode, it) })))))
                }
                "/api/v1/search/suggest" -> PhoneTestCore.json("""{"hot":["热搜词"]}""")
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${r.id}", r.source, r.id, title = "在播", streamUrl = core.server.url("/v.mp4").toString(), isLive = r.source == Mode.LIVE,
                        isVertical = r.source == Mode.DOUYIN, durationSec = 60,
                    )))
                }
                "/v.mp4" -> PhoneTestCore.json("", 404)
                else -> if (!url.encodedPath.endsWith("/detail")) null else {
                    val mode = Mode.fromId(url.pathSegments[3])!!
                    PhoneTestCore.json(CoreJson.encodeToString(Detail(
                        card = card(mode, url.queryParameter("id")!!.filter(Char::isDigit).takeLast(2).toInt()),
                        routes = listOf(Route("r", "线路", listOf(Episode(0), Episode(1)))),
                    )))
                }
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    private fun open(mode: Mode) {
        vm = core.readyVm(mode)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.idleMain()
    }

    private fun search(mode: Mode?, word: String) {
        compose.runMain {
            if (mode == null) vm.openSearchTab() else vm.openModeSearch(mode)
            vm.setSearchText(word)
            vm.submitSearch(word, allSources = mode == null)
        }
        core.await { vm.search.submission?.load is Load.Ready }
        compose.idleMain()
    }

    private fun scrollTo(title: String) {
        compose.onAllNodes(hasScrollToNodeAction()).onLast().performScrollToNode(hasText(title))
        compose.idleMain()
    }

    /** Opens the result well down the list, comes Back, and checks nothing moved. */
    private fun leavesAndReturns(mode: Mode) {
        scrollTo("结果41")
        val before = compose.onNodeWithText("结果40").getUnclippedBoundsInRoot()
        val submission = vm.search.submission
        compose.onNodeWithText("结果40").performClick()
        core.await { vm.remote !is RemoteState.Browse }
        compose.idleMain()
        // The player's controls, or the detail a player opened over, may take a Back of their own.
        for (i in 0 until 3) {
            if (vm.remote is RemoteState.Browse) break
            compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
            compose.idleMain()
        }
        assertTrue(mode.id, vm.remote is RemoteState.Browse)
        compose.idleMain()
        assertEquals(mode.id, Page.SEARCH, vm.page)
        assertEquals(mode.id, "剑来" to submission, vm.search.text to vm.search.submission)
        compose.onNodeWithText("结果40").assertIsDisplayed()
        assertEquals(mode.id, before, compose.onNodeWithText("结果40").getUnclippedBoundsInRoot())
    }

    private fun returnsInPlace(mode: Mode) {
        open(mode)
        search(mode, "剑来")
        leavesAndReturns(mode)
    }

    @Test fun douyinReturnsInPlace() = returnsInPlace(Mode.DOUYIN)
    @Test fun hongguoReturnsInPlace() = returnsInPlace(Mode.HONGGUO)
    @Test fun liveReturnsInPlace() = returnsInPlace(Mode.LIVE)
    @Test fun tvboxReturnsInPlace() = returnsInPlace(Mode.TVBOX)
    @Test fun biliReturnsInPlace() {
        returnsInPlace(Mode.BILI)
        compose.saveUiCapture("1954-returned-in-place")
    }

    private fun assertClean(what: String) {
        compose.idleMain()
        assertEquals(what, Page.SEARCH, vm.page)
        assertEquals(what, "", vm.search.text)
        assertNull(what, vm.search.submission)
        compose.onNode(hasSetTextAction() and hasText("剑来")).assertDoesNotExist()
        assertTrue(what, compose.onAllNodesWithText("结果", substring = true).fetchSemanticsNodes().isEmpty())
    }

    @Test fun searchComesBackCleanFromEveryOtherPageAndEntrance() {
        open(Mode.BILI)
        for (page in listOf(Page.FEED, Page.HISTORY, Page.ME, Page.SETTINGS)) {
            for (mode in listOf(null, Mode.BILI, Mode.LIVE)) {
                search(mode, "剑来")
                compose.runMain { vm.showPage(page) }
                compose.idleMain()
                compose.onAllNodesWithText("搜索").onFirst().performClick()
                assertClean("$page from ${mode?.id ?: "全部"}")
            }
        }
        // Back from a platform's search, and a switch of platform, leave it as well.
        search(Mode.BILI, "剑来")
        compose.runMain { vm.exitModeSearch(); vm.openGlobalSearch() }
        assertClean("back")
        search(Mode.BILI, "剑来")
        compose.runMain { vm.chooseMode(Mode.LIVE); vm.openModeSearch() }
        assertClean("platform")
        compose.saveUiCapture("1954-clean-search")
    }

    @Test fun anAnswerStillOnItsWayDoesNotFillTheCleanPage() {
        open(Mode.BILI)
        compose.runMain {
            vm.openSearchTab()
            vm.setSearchText("剑来")
            vm.submitSearch("剑来", allSources = true)
            vm.showPage(Page.FEED)
            vm.openSearchTab()
        }
        repeat(10) {
            Thread.sleep(20)
            compose.idleMain()
        }
        assertClean("in flight")
    }

    @Test fun theTabTappedAgainOnTheSearchPageKeepsIt() {
        open(Mode.BILI)
        search(null, "剑来")
        compose.runMain { vm.selectShellTab(ShellTab.SEARCH) }
        compose.idleMain()
        assertEquals("剑来", vm.search.text)
        compose.onNodeWithText("结果0").assertIsDisplayed()
    }

    /** #2026: with 搜索默认范围 on the platform, the tab starts in the one browsed; 全部 is a chip away, and off by default. */
    @Test fun theTabStartsInThePlatformBrowsedWhenAskedTo() {
        open(Mode.BILI)
        fun tab() {
            compose.runMain { vm.showPage(Page.FEED); vm.selectShellTab(ShellTab.SEARCH) }
            compose.idleMain()
        }
        tab()
        assertNull(vm.search.lockedMode)

        compose.runMain { searchScopePicker(vm).onSelect("mode") }
        tab()
        assertEquals(Mode.BILI, vm.search.lockedMode)
        compose.saveUiCapture("2026-android-search-bili")
        compose.onNodeWithText("全部").performClick()
        compose.idleMain()
        assertNull(vm.search.lockedMode)
        compose.runMain { vm.selectShellTab(ShellTab.SEARCH) }
        assertNull("tapped again, it stays in 全部", vm.search.lockedMode)

        compose.runMain { vm.chooseMode(Mode.DOUYIN) }
        tab()
        assertEquals(Mode.DOUYIN, vm.search.lockedMode)
        assertEquals("mode", searchScopePicker(vm).selected)

        compose.runMain { searchScopePicker(vm).onSelect("all") }
        tab()
        assertNull(vm.search.lockedMode)
    }
}
