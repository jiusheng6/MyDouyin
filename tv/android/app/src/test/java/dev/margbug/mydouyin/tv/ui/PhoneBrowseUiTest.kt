package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.performScrollToIndex
import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.rules.ActivityScenarioRule
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SHELF_HERO
import dev.margbug.mydouyin.tv.core.SHELF_TOP10
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.DramaPosterCard
import dev.margbug.mydouyin.tv.ui.phone.HongguoCompactRow
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseSection
import dev.margbug.mydouyin.tv.ui.phone.PhoneCardStyle
import dev.margbug.mydouyin.tv.ui.phone.phoneBrowseSections
import dev.margbug.mydouyin.tv.ui.phone.phoneGridColumns
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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

/** A mock core on MockWebServer and a view model wired to it, shared by the phone screen tests. */
internal class PhoneTestCore(private val compose: AndroidComposeTestRule<ActivityScenarioRule<ComponentActivity>, ComponentActivity>) {
    val server = MockWebServer()
    val requests = CopyOnWriteArrayList<Pair<RecordedRequest, String>>()
    private val clients = CopyOnWriteArrayList<CoreClient>()

    /** Answers by path; null falls back to `{}`. */
    var route: (RecordedRequest, String) -> MockResponse? = { _, _ -> null }

    fun start() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = request.body.readUtf8()
                requests += request to body
                return (route(request, body) ?: json("{}"))
                    .apply { if (headers["Connection"] == null) addHeader("Connection", "close") }
            }
        }
        server.start()
    }

    fun stop() {
        clients.forEach { c ->
            runCatching { c.http.dispatcher.cancelAll() }
            runCatching { c.http.connectionPool.evictAll() }
            runCatching { c.http.dispatcher.executorService.shutdown() }
        }
        clients.clear()
        // Give cancelled loopback calls a moment to close their sockets before MockWebServer shuts down.
        runCatching { server.shutdown() }.onFailure {
            Thread.sleep(30)
            runCatching { server.shutdown() }
        }
    }

    fun await(ready: () -> Boolean) = compose.awaitMain(ready = ready)

    fun paths(): List<String> = requests.map { it.first.requestUrl!!.encodedPath }

    /** Sets a view-model state property whose setter is private (`auth`, `modes`), as a core reply would. */
    @Suppress("UNCHECKED_CAST")
    fun <T> setState(vm: AppViewModel, property: String, value: T) {
        val field = AppViewModel::class.java.getDeclaredField("$property\$delegate").apply { isAccessible = true }
        compose.runMain { (field.get(vm) as androidx.compose.runtime.MutableState<T>).value = value }
    }

    fun readyVm(mode: Mode): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        connect(vm, mode)
        return vm
    }

    /** Wires [vm], whose own core did not start, to the mock one. */
    fun connect(vm: AppViewModel, mode: Mode) {
        compose.awaitMain { vm.core != CoreUi.Starting }
        val c = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")).also { clients += it }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, c)
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.runMain { vm.selectMode(mode) }
    }

    companion object {
        fun json(body: String, code: Int = 200): MockResponse = MockResponse().setResponseCode(code).setBody(body)
    }
}

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneBrowseUiTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before fun setUp() = core.start()

    @After fun tearDown() = core.stop()

    private fun cards(mode: Mode, n: Int, aspect: Aspect = Aspect.PORTRAIT, score: (Int) -> String = { "" }) =
        List(n) { MediaCard(mode, "${mode.id}$it", "${mode.fallbackLabel}作品$it", aspect = aspect, score = score(it)) }

    private fun ids(section: PhoneBrowseSection): List<String> = when (section) {
        is PhoneBrowseSection.Hero -> section.items.map { it.id }
        is PhoneBrowseSection.Top10 -> section.items.map { it.id }
        is PhoneBrowseSection.Grid -> section.items.map { it.id }
        is PhoneBrowseSection.MultiLive -> emptyList()
        is PhoneBrowseSection.Rail -> section.shelf.items.map { it.id }
        PhoneBrowseSection.Resume -> emptyList()
    }

    @Test
    fun hongguoPrimaryTabStacksBannerResumeTop10AndGridWithoutRepeats() {
        val channels = listOf(ChannelTab("recommend", "推荐", ChannelKind.GRID), ChannelTab("live", "真人剧", ChannelKind.GRID), ChannelTab("rank", "榜单", ChannelKind.GRID))
        val page = FeedPage(items = cards(Mode.HONGGUO, 20))
        // 推荐 is Hongguo's swipe channel (刷剧), so 真人剧 is the primary editorial tab.
        val sections = phoneBrowseSections(Mode.HONGGUO, channels[1], channels, page, firstPageCount = 20, hongguoList = false)

        assertTrue(sections[0] is PhoneBrowseSection.Hero)
        assertEquals(PhoneBrowseSection.Resume, sections[1])
        assertEquals("Top 10 热播榜", (sections[2] as PhoneBrowseSection.Top10).title)
        val grid = sections.last() as PhoneBrowseSection.Grid
        assertEquals(PhoneCardStyle.DRAMA_POSTER, grid.style)
        val all = sections.flatMap(::ids)
        assertEquals(20, all.size)
        assertEquals(all.size, all.toSet().size)

        val rank = phoneBrowseSections(Mode.HONGGUO, channels[2], channels, page, firstPageCount = 20, hongguoList = true)
        assertFalse(rank.any { it is PhoneBrowseSection.Hero || it is PhoneBrowseSection.Resume })
        assertEquals("Top 10 飙升热榜", rank.filterIsInstance<PhoneBrowseSection.Top10>().single().title)
        assertEquals(PhoneCardStyle.HONGGUO_ROW, rank.filterIsInstance<PhoneBrowseSection.Grid>().single().style)
    }

    /** #1658: 我的 → 关注的人 is accounts only, which every other channel leaves out. */
    @Test
    fun douyinMineListsTheAccountsFollowed() {
        val mine = ChannelTab("mine", "我的", ChannelKind.MINE)
        val picks = ChannelTab("picks", "精选", ChannelKind.GRID)
        val page = FeedPage(items = List(13) { MediaCard(Mode.DOUYIN, "user:sec$it", "创作者$it") })
        fun shown(tab: ChannelTab) = phoneBrowseSections(Mode.DOUYIN, tab, listOf(picks, mine), page, 13, false)
            .filterIsInstance<PhoneBrowseSection.Grid>().flatMap { it.items }

        assertEquals(page.items, shown(mine))
        assertTrue(shown(picks).isEmpty())
    }

    @Test
    fun top10RanksRenrenByScoreAndNeedsMoreThanTenCards() {
        val tab = ChannelTab("hot", "热播", ChannelKind.GRID)
        val page = FeedPage(items = cards(Mode.RENREN, 16, Aspect.POSTER) { "${it % 10}.${it}" })
        val top = phoneBrowseSections(Mode.RENREN, tab, listOf(ChannelTab("home", "首页"), tab), page, 16, false)
            .filterIsInstance<PhoneBrowseSection.Top10>().single()
        val scores = top.items.map { it.score.toDouble() }
        assertEquals(scores.sortedDescending(), scores)

        val short = FeedPage(items = cards(Mode.RENREN, 8, Aspect.POSTER))
        assertTrue(phoneBrowseSections(Mode.RENREN, tab, listOf(tab), short, 8, false).none { it is PhoneBrowseSection.Top10 })
    }

    /** #1828: any plugin's home names its banner and a ranked rail by the sections' type; elsewhere they are plain rails. */
    @Test
    fun aPluginsHomeNamesItsBannerAndRanking() {
        val box = Mode.of("thirdparty")
        val home = ChannelTab("home", "首页", ChannelKind.SHELVES)
        val all = cards(box, 9, Aspect.POSTER)
        val page = FeedPage(shelves = listOf(
            Shelf("h", "大屏", items = all.take(3), type = SHELF_HERO), Shelf("t", "本周榜", items = all.drop(3).take(3), type = SHELF_TOP10), Shelf("r", "最近更新", items = all.drop(6)),
        ))
        val sections = phoneBrowseSections(box, home, listOf(home), page, 0, false)
        assertEquals(all.take(3), (sections.first() as PhoneBrowseSection.Hero).items)
        assertEquals("本周榜", sections.filterIsInstance<PhoneBrowseSection.Top10>().single().title)
        assertEquals(listOf("r"), sections.filterIsInstance<PhoneBrowseSection.Rail>().map { it.shelf.id })

        val second = phoneBrowseSections(box, home, listOf(ChannelTab("first", "先"), home), page, 0, false)
        assertEquals(listOf("h", "r"), second.filterIsInstance<PhoneBrowseSection.Rail>().map { it.shelf.id })
    }

    @Test
    @Config(qualifiers = "w1100dp-h800dp-land-xhdpi")
    fun tabletLivePlatformCategories() = checkLivePlatformCategories()

    @Test
    fun livePlatformCategoriesResetWhenChangingGroup() = checkLivePlatformCategories()

    private fun checkLivePlatformCategories() {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/live/channels" -> PhoneTestCore.json("""{"channels":[{"id":"live","title":"关注","kind":"live"},{"id":"rec_huya","title":"虎牙","kind":"live"},{"id":"rec_douyu","title":"斗鱼","kind":"live"}]}""")
                "/api/v1/modes/live/feed" -> if (url.queryParameter("channel") != "rec_huya") PhoneTestCore.json("""{"items":[]}""") else {
                    val filter = url.queryParameter("filter").orEmpty()
                    val title = when (filter) {
                        "area0=games&area1=2" -> "穿越火线赛事"
                        "area0=show" -> "音乐现场"
                        else -> "峡谷对决"
                    }
                    val child = if ("area0=games" in filter) """,{"key":"area1","label":"游戏","options":[{"value":"1","label":"英雄联盟"},{"value":"2","label":"穿越火线"}]}""" else ""
                    PhoneTestCore.json("""{"filters":[{"key":"area0","label":"分类","options":[{"value":"","label":"推荐"},{"value":"games","label":"网游竞技"},{"value":"show","label":"娱乐天地"}]}$child],"items":[{"source":"live","id":"huya:1","title":"$title","author":"主播","aspect":"16:9","isLive":true}]}""")
                }
                else -> null
            }
        }
        val vm = core.readyVm(Mode.LIVE)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.currentChannel()?.id == "live" }
        fun click(label: String) {
            core.await { compose.onAllNodesWithText(label).fetchSemanticsNodes().isNotEmpty() }
            compose.onNodeWithText(label).assertIsDisplayed().performClick()
        }
        click("虎牙")
        click("网游竞技")
        click("穿越火线")
        fun title() = vm.feeds[vm.feedKey(Mode.LIVE, "rec_huya")]?.load?.valueOrNull?.items?.firstOrNull()?.title
        core.await { title() == "穿越火线赛事" }
        compose.onNodeWithText("穿越火线赛事").assertIsDisplayed()
        click("娱乐天地")
        core.await { title() == "音乐现场" }
    }

    @Test
    fun tvboxLivePickerJumpsToAnySource() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/tvbox/channels" -> PhoneTestCore.json("""{"channels":[{"id":"live","title":"直播","kind":"live"}]}""")
                "/api/v1/tvbox/live/groups" -> PhoneTestCore.json(
                    """{"groups":[{"name":"源一","channels":[{"id":"one","name":"一台"}]},{"name":"源二","channels":[{"id":"two","name":"二台"}]}]}""",
                )
                else -> null
            }
        }
        val vm = core.readyVm(Mode.TVBOX)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.liveGroups is Load.Ready && vm.currentChannel()?.id == "live" }

        compose.onNodeWithText("一台").assertIsDisplayed()
        compose.onNodeWithText("源二").assertIsDisplayed().performClick()
        compose.onNodeWithText("二台").assertIsDisplayed()
    }

    @Test
    fun liveChannelsLeadWithTheMultiLiveCalloutAndUseLiveRooms() {
        val tab = ChannelTab("live", "直播", ChannelKind.LIVE)
        val page = FeedPage(items = List(6) { MediaCard(Mode.BILI, "l$it", "直播间$it", isLive = true) })
        val sections = phoneBrowseSections(Mode.BILI, tab, listOf(ChannelTab("home", "推荐"), tab), page, 6, false)
        assertTrue(sections.first() is PhoneBrowseSection.MultiLive)
        assertEquals(PhoneCardStyle.LIVE_ROOM, sections.filterIsInstance<PhoneBrowseSection.Grid>().single().style)
    }

    @Test
    fun phoneGridsKeepIosColumnsAndWideWindowsAdapt() {
        assertEquals(2, phoneGridColumns(PhoneCardStyle.LANDSCAPE, 358.dp))
        assertEquals(3, phoneGridColumns(PhoneCardStyle.DRAMA_POSTER, 358.dp))
        assertEquals(1, phoneGridColumns(PhoneCardStyle.BOOK_ROW, 358.dp))
        assertTrue(phoneGridColumns(PhoneCardStyle.DRAMA_POSTER, 900.dp) > 3)
    }

    @Test fun xhsPosterAllowsThreeTitleLines() {
        val title = "小红书发现页很长的帖子标题".repeat(5)
        compose.setContent { DramaPosterCard(MediaCard(Mode.of("xhs"), "note", title), "", Modifier.width(108.dp)) }
        val layouts = mutableListOf<TextLayoutResult>()
        compose.onNodeWithText(title).performSemanticsAction(SemanticsActions.GetTextLayoutResult) { it(layouts) }
        assertEquals(3, layouts.single().lineCount)
    }

    private val seriesTitles = listOf("持械入宋：第十季", "全球终考第四季", "非遗游神：我扮神明的那些年重生归来后我无敌于天下第三季")

    private fun seasonCard(i: Int) = MediaCard(Mode.HONGGUO, "s$i", seriesTitles[i], subtitle = "TOP ${i + 14} · 全104集", totalEpisodes = 104)

    /** #1753: a 红果 title shows its season whole on two lines, or on the line below when even those cut it; the row stays level. */
    @Test fun hongguoPostersAlwaysNameTheirSeason() {
        compose.setContent {
            Row { seriesTitles.indices.forEach { DramaPosterCard(seasonCard(it), "", Modifier.width(108.dp)) } }
        }
        val meta = compose.onAllNodesWithText("全104集", substring = true, useUnmergedTree = true).fetchSemanticsNodes()
            .filter { "TOP" in it.config[SemanticsProperties.Text].single().text }
        compose.saveUiCapture("1753-phone")
        assertEquals(listOf("TOP 14 · 全104集", "TOP 15 · 全104集", "第三季 · TOP 16 · 全104集"), meta.map { it.config[SemanticsProperties.Text].single().text })
        assertLevel(meta)
    }

    /** The line under each title starts at one height, within a pixel's rounding. */
    private fun assertLevel(nodes: List<SemanticsNode>) {
        val tops = nodes.map { it.positionInRoot.y }
        assertEquals("$tops", tops.min(), tops.max(), 1f)
    }

    @Config(qualifiers = "w960dp-h540dp-land-television-xhdpi")
    @Test fun hongguoPostersAlwaysNameTheirSeasonOnTv() {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Row { seriesTitles.indices.forEach { MediaCardView(seasonCard(it), Aspect.PORTRAIT, onClick = {}, restoreFocus = it == 2) } }
            }
        }
        compose.saveUiCapture("1753-tv")
        // The third is focused, so its title scrolls; its season stays put below.
        assertLevel(listOf("TOP 14 · 全104集", "TOP 15 · 全104集", "第三季 · TOP 16 · 全104集").map { compose.onNodeWithText(it).fetchSemanticsNode() })
    }

    /** #1707: what a followed drama or 出品方 has new shows on its card, in either 红果 layout. */
    @Test fun followedHongguoCardsSayWhatIsNew() {
        val card = MediaCard(Mode.HONGGUO, "1", "幻漫剧场", extra = buildJsonObject { put("update", "上新2部") })
        compose.setContent {
            Column {
                DramaPosterCard(card, "", Modifier.width(108.dp))
                HongguoCompactRow(card, "")
            }
        }
        compose.onAllNodesWithText("上新2部").assertCountEquals(2)
    }

    @Test fun longPressRemovesOnlyTheSelectedRecentBook() = removeRecentBook(tv = false)

    @Config(qualifiers = "w960dp-h540dp-land-television-xhdpi")
    @Test fun tvMenuRemovesOnlyTheSelectedRecentBook() = removeRecentBook(tv = true)

    /** #1679: 红果's 最近观看 deletes a record from the phone's long-press sheet, as the TV's menu does. */
    @Test fun longPressDeletesADramaFromHongguoRecent() {
        val dramas = listOf(MediaCard(Mode.HONGGUO, "1", "春风"), MediaCard(Mode.HONGGUO, "2", "夏雨"))
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"track","title":"追剧","kind":"grid"}]}""")
                "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = dramas)))
                else -> null
            }
        }
        val vm = core.readyVm(Mode.HONGGUO)
        val key = vm.feedKey(Mode.HONGGUO, "track")
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.feeds[key]?.load is Load.Ready }
        compose.runMain { vm.setFilter("track", "recent") }
        core.await { vm.isHongguoRecent(key) && vm.feeds[key]?.load is Load.Ready }
        compose.onNodeWithText("春风").performTouchInput { longClick() }
        compose.onNodeWithText("从历史记录移除").performClick()
        core.await { vm.feeds[key]?.load?.valueOrNull?.items == dramas.drop(1) }
        val sent = core.requests.single { it.first.method == "DELETE" }.first.requestUrl!!
        assertEquals("hongguo" to "1", sent.queryParameter("source") to sent.queryParameter("id"))
    }

    private fun removeRecentBook(tv: Boolean) {
        val books = listOf(MediaCard(Mode.FANQIE, "1", "春风"), MediaCard(Mode.FANQIE, "2", "夏雨"))
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/fanqie/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recent","title":"最近在读","kind":"grid"}]}""")
                "/api/v1/modes/fanqie/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = books)))
                else -> null
            }
        }
        val vm = core.readyVm(Mode.FANQIE)
        val key = vm.feedKey(Mode.FANQIE, "recent")
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        core.await { vm.feeds[key]?.load is Load.Ready }
        if (tv) {
            compose.runMain {
                vm.intent(UiIntent.EnterContent)
                vm.openCardMenu(books.first(), "recent/1", books, key)
            }
        } else {
            compose.onNodeWithText("春风").performTouchInput { longClick() }
        }
        val label = compose.activity.getString(dev.margbug.mydouyin.tv.R.string.fanqie_remove_recent)
        compose.onNodeWithText(label).assertIsDisplayed()
        compose.saveUiCapture(if (tv) "recent-tv" else "recent-phone")
        compose.onNodeWithText(label).performClick()
        core.await { vm.feeds[key]?.load?.valueOrNull?.items == books.drop(1) }
        val body = core.requests.single { it.first.requestUrl!!.encodedPath == "/api/v1/play/interact" }.second
        assertTrue(body, body.contains("\"action\":\"removeRecent\"") && body.contains("\"id\":\"1\""))
    }

    @Test
    fun touchBrowseRendersEditorialCardsAndLongPressCollectsRemotely() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(FeedPage(items = List(8) { MediaCard(Mode.BILI, "BV$it", "B站视频$it", author = "UP$it", aspect = Aspect.LANDSCAPE) })),
                )
                "/api/v1/play/interact" -> PhoneTestCore.json("""{"canCollect":true,"collected":true}""")
                else -> null
            }
        }
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.feeds[vm.feedKey(Mode.BILI, "home")]?.load is Load.Ready }

        // The primary tab opens on the banner; the next cards fill the 2-column grid.
        compose.onAllNodesWithText("B站视频0").onFirst().assertIsDisplayed()
        compose.onNodeWithText("B站视频5").assertIsDisplayed()

        compose.onNodeWithText("B站视频5").performTouchInput { longClick() }
        compose.onNodeWithText("加入收藏").performClick()
        core.await { vm.isCardCollected(MediaCard(Mode.BILI, "BV5")) && vm.toast?.message == "已加入收藏「B站视频5」" }
        val interact = core.requests.single { it.first.requestUrl!!.encodedPath == "/api/v1/play/interact" }.second
        assertTrue(interact, interact.contains("\"action\":\"collect\"") && interact.contains("\"id\":\"BV5\""))
        assertEquals("已加入收藏「B站视频5」", vm.toast?.message)
    }

    @Test
    fun biliHomePullReloadsAndDiscoverTapOpensTheSwitcher() {
        val feedCalls = AtomicInteger()
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> {
                    feedCalls.incrementAndGet()
                    PhoneTestCore.json(
                        CoreJson.encodeToString(
                            FeedPage(items = List(20) { MediaCard(Mode.BILI, "BV$it", "B站视频$it", aspect = Aspect.LANDSCAPE) }),
                        ),
                    )
                }
                else -> null
            }
        }
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { feedCalls.get() >= 1 && vm.feeds[vm.feedKey(Mode.BILI, "home")]?.load is Load.Ready }

        val verticalScroll = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
        compose.onNode(hasScrollToIndexAction() and verticalScroll).performScrollToNode(hasText("B站视频10"))
        compose.onNode(hasScrollToIndexAction() and verticalScroll).performScrollToIndex(0).performTouchInput { swipeDown() }
        core.await { feedCalls.get() >= 2 && !vm.browseRefreshing }
        compose.onNodeWithText("B站视频0").assertIsDisplayed()

        // 发现 again goes back to the top and reloads, from anywhere in the list (#1755).
        compose.onNode(hasScrollToIndexAction() and verticalScroll).performScrollToNode(hasText("B站视频10"))
        compose.onNodeWithText("发现").performClick()
        core.await { feedCalls.get() >= 3 && !vm.browseRefreshing }
        compose.onNodeWithText("B站视频0").assertIsDisplayed()
        compose.onNodeWithText("切换平台").assertDoesNotExist()
    }

    @Test
    fun swipeChannelsUseTheEmbeddedFeedUnderImmersiveChromeAndFallBackToTheGrid() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(FeedPage(items = List(4) { MediaCard(Mode.DOUYIN, "d$it", "抖音短片$it", aspect = Aspect.VERTICAL) })),
                )
                else -> null
            }
        }
        val vm = core.readyVm(Mode.DOUYIN)
        var embedded by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                PhoneBrowseScreen(
                    vm,
                    embeddedShortFeed = if (embedded) { { _, items -> androidx.tv.material3.Text("嵌入刷视频 ${items.size}") } } else null,
                )
            }
        }
        core.await { vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        compose.onNodeWithText("嵌入刷视频 4").assertIsDisplayed()
        assertTrue(vm.immersiveBrowseChrome)

        embedded = false
        compose.idleMain()
        assertFalse(vm.immersiveBrowseChrome)
        compose.onNodeWithText("抖音短片3").assertIsDisplayed()
    }

    /** #1860: 同城's city is searched for in a sheet, and the next launch opens on it. */
    @Test
    fun nearbyCityIsSearchedPickedAndKept() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"nearby","title":"同城","kind":"grid"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(
                    """{"items":[{"source":"douyin","id":"n1","title":"本地作品","aspect":"9:16"}],"filters":[{"key":"city","label":"城市","options":[
                        {"value":"","label":"自动定位（安庆市）"},{"value":"310000","label":"上海市"},{"value":"340800","label":"安庆市"}]}]}""",
                )
                else -> null
            }
        }
        fun cities() = core.requests.map { it.first.requestUrl!! }.filter { it.encodedPath == "/api/v1/modes/douyin/feed" }.map { it.toString() }
        val vm = core.readyVm(Mode.DOUYIN)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.feeds[vm.feedKey(Mode.DOUYIN, "nearby")]?.load is Load.Ready }
        compose.onNodeWithContentDescription("切换同城城市").performClick()
        compose.onNode(hasSetTextAction()).performTextInput("上海")
        compose.onNodeWithText("安庆市").assertDoesNotExist()
        compose.onNodeWithText("上海市").performClick()
        core.await { cities().lastOrNull()?.contains("310000") == true }

        val asked = cities().size
        core.readyVm(Mode.DOUYIN)
        core.await { cities().size > asked }
        assertTrue(cities().last(), "310000" in cities().last())
    }

    /** #1777: a swipe channel that failed to load read as one without videos, with nothing to press. */
    @Test
    fun swipeChannelThatFailsToLoadSaysWhyAndOffersTheLogin() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"app","title":"App 推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json("""{"error":{"code":"need_login","message":"抖音说没登录","action":"login"}}""", 401)
                else -> null
            }
        }
        val vm = core.readyVm(Mode.DOUYIN)
        vm.listWebLogins()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                PhoneBrowseScreen(vm, embeddedShortFeed = { _, items -> androidx.tv.material3.Text("嵌入刷视频 ${items.size}") })
            }
        }
        core.await { vm.feeds[vm.feedKey(Mode.DOUYIN, "app")]?.load is Load.Failed }
        compose.onNodeWithText("抖音说没登录").assertIsDisplayed()
        compose.onNodeWithText("网页登录").assertIsDisplayed()
        compose.onNodeWithText("嵌入刷视频 0").assertDoesNotExist()
    }
}
