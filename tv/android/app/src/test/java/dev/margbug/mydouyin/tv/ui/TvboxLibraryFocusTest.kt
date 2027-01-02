package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.RemoteState
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.TimeUnit

/** The remote on MyTV's 片库: its filter rows hold focus while a pick reloads the grid, and 筛选's rows take it. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@OptIn(androidx.compose.ui.test.ExperimentalTestApi::class)
class TvboxLibraryFocusTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun group(key: String, label: String, vararg options: String) =
        FilterGroup(key, label, options.map { FilterOption(it, it) })

    private val filters = listOf(
        group("site", "站点", *Array(12) { "站点$it" }),
        group("type", "分类", "电影", "剧集", "推荐", "综艺"),
        group("class", "类型", "全部", "喜剧", "爱情", "动作"),
        group("year", "年代", "全部", "2026", "2025"),
        group("area", "地区", "全部", "大陆", "香港"),
    )

    @Before fun setUp() {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/tvbox/channels" ->
                    PhoneTestCore.json("""{"channels":[{"id":"library","title":"片库","kind":"grid"}]}""")
                "/api/v1/modes/tvbox/feed" -> {
                    val filter = url.queryParameter("filter").orEmpty().split("&").associate {
                        it.substringBefore("=") to java.net.URLDecoder.decode(it.substringAfter("="), "UTF-8")
                    }
                    val type = filter["type"] ?: "电影"
                    val items = List(8) { MediaCard(Mode.TVBOX, "$type-$it", "$type$it") }
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage.serializer(), FeedPage(items = items, filters = filters)))
                        .setBodyDelay(300, TimeUnit.MILLISECONDS)
                }
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun library(): AppViewModel {
        val vm = core.readyVm(Mode.TVBOX).also { vms += it }
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        core.await { vm.channelId == "library" && vm.feeds[vm.feedKey(Mode.TVBOX, "library")]?.load is Load.Ready }
        return vm
    }

    private fun pill(label: String): SemanticsNodeInteraction = compose.onNode(hasText(label) and hasClickAction())

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        compose.idleMain()
    }

    private fun load(vm: AppViewModel) = vm.feeds[vm.feedKey(Mode.TVBOX, "library")]?.load

    /** #1162: a 分类 pick reloads the grid without the rail's catching focus and widening over it. */
    @Test fun pickingACategoryKeepsFocusOnItsPillAndTheRailFolded() {
        val vm = library()
        pill("推荐").performSemanticsAction(SemanticsActions.RequestFocus)
        compose.idleMain()
        assertEquals(RemoteState.BrowseContent, vm.remote)

        press(Key.DirectionCenter)
        core.await { load(vm) is Load.Loading }
        pill("推荐").assertIsFocused()
        core.await { (load(vm) as? Load.Ready)?.value?.items?.firstOrNull()?.id == "推荐-0" }
        compose.idleMain()
        pill("推荐").assertIsFocused()
        assertEquals(RemoteState.BrowseContent, vm.remote)
        // Folded, the rail shows icons only: its labels are not there to click.
        pill("搜索").assertDoesNotExist()

        // The grid under the rows is still a ↓ away.
        press(Key.DirectionDown)
        val card = (vm.focusedTarget as? FocusedTarget.Card)?.card?.id.orEmpty()
        assertTrue(card, card.startsWith("推荐-"))
    }

    /** The focused pill's label and the filter row it sits in. */
    private fun focused(): Pair<String, String> {
        val node = compose.onNode(androidx.compose.ui.test.isFocused()).fetchSemanticsNode()
        val label = node.config.getOrElseNullable(androidx.compose.ui.semantics.SemanticsProperties.Text) { null }?.joinToString().orEmpty()
        val top = node.boundsInRoot.center.y
        val row = filters.map { it.label }.firstOrNull { title ->
            compose.onAllNodes(hasText(title)).fetchSemanticsNodes().any { kotlin.math.abs(it.boundsInRoot.center.y - top) < 12f }
        }.orEmpty()
        return label to row
    }

    /** #1166: with 筛选 open, the remote walks 类型 / 年代 / 地区 and their pills, never back up to 站点. */
    @Test fun openFiltersTakeTheRemoteRowByRowAndPillByPill() {
        val vm = library()
        pill("剧集").performSemanticsAction(SemanticsActions.RequestFocus)
        press(Key.DirectionCenter)
        core.await { (load(vm) as? Load.Ready)?.value?.items?.firstOrNull()?.id == "剧集-0" }
        compose.idleMain()
        assertEquals("剧集" to "分类", focused())

        press(Key.DirectionLeft)
        press(Key.DirectionLeft)
        assertEquals("筛选" to "分类", focused())
        press(Key.DirectionCenter)
        assertEquals("收起筛选" to "分类", focused())

        press(Key.DirectionDown)
        assertEquals("类型", focused().second)
        press(Key.DirectionRight)
        assertEquals("喜剧" to "类型", focused())
        press(Key.DirectionRight)
        assertEquals("爱情" to "类型", focused())
        press(Key.DirectionLeft)
        assertEquals("喜剧" to "类型", focused())
        press(Key.DirectionDown)
        assertEquals("年代", focused().second)
        press(Key.DirectionRight)
        assertEquals("2026" to "年代", focused())
        press(Key.DirectionDown)
        assertEquals("地区", focused().second)
        // → at the row's end stays on its last pill.
        repeat(4) { press(Key.DirectionRight) }
        assertEquals("香港" to "地区", focused())
        press(Key.DirectionUp)
        assertEquals("年代", focused().second)
        press(Key.DirectionUp)
        assertEquals("类型", focused().second)
        press(Key.DirectionUp)
        assertEquals("分类", focused().second)
        press(Key.DirectionDown)
        assertEquals("类型", focused().second)

        // OK on a pill picks it.
        press(Key.DirectionRight)
        press(Key.DirectionCenter)
        core.await { vm.feeds[vm.feedKey(Mode.TVBOX, "library")]?.filter?.get("class") != null }
        assertEquals("类型", focused().second)

        // ↓ past the last row goes on to the grid.
        core.await { load(vm) is Load.Ready }
        compose.idleMain()
        repeat(3) { press(Key.DirectionDown) }
        assertTrue(vm.focusedTarget is FocusedTarget.Card)
    }
}
