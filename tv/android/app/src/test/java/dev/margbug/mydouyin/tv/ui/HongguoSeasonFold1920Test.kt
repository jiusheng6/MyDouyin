package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.UiIntent
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1920: 追剧 has one card a drama, not one a season, and removing its record removes every season's. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoSeasonFold1920Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    /** The core's answers with and without `fold` (internal/core foldedTrackCard). */
    private val seasons = """
        {"source":"hongguo","id":"2","title":"长安诡事 第二季","subtitle":"看到第3集","cover":"c2"},
        {"source":"hongguo","id":"1","title":"长安诡事 第一季","subtitle":"看到第5集","cover":"c1"}"""
    private val folded = """
        {"source":"hongguo","id":"2","title":"长安诡事","subtitle":"第2季 · 继续观看 · 第3集","badge":"共2季","cover":"c2",
         "extra":{"seasonCount":2,"trackedSeasons":[{"id":"1","label":"第1季"},{"id":"2","label":"第2季"}]}}"""

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"track","title":"追剧","kind":"grid"}]}""")
                "/api/v1/modes/hongguo/feed" ->
                    PhoneTestCore.json("""{"items":[${if ("fold=1" in url.queryParameter("filter").orEmpty()) folded else seasons}]}""")
                else -> null
            }
        }
    }

    @After fun tearDown() = core.stop()

    @Test fun theTvListsADramaOnceAndRemovesAllItsSeasons() {
        val vm = core.readyVm(Mode.HONGGUO)
        val key = vm.feedKey(Mode.HONGGUO, "track")
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        core.await { vm.feeds[key]?.load is Load.Ready }
        assertEquals(listOf("2"), vm.feeds[key]?.load?.valueOrNull?.items?.map { it.id })
        compose.idleMain()
        compose.saveUiCapture("1920-tv")
        compose.onNodeWithText("共2季").assertIsDisplayed()

        compose.runMain { vm.setFilter("track", "recent") }
        core.await { vm.isHongguoRecent(key) && vm.feeds[key]?.load is Load.Ready }
        val items = vm.feeds[key]?.load?.valueOrNull!!.items
        compose.runMain {
            vm.intent(UiIntent.EnterContent)
            vm.openCardMenu(items.single(), "$key/grid/0", items, key)
        }
        compose.onNodeWithText("从历史记录移除").performClick()
        core.await { vm.feeds[key]?.load?.valueOrNull?.items?.isEmpty() == true }
        assertEquals(listOf("1", "2"), core.requests.filter { it.first.method == "DELETE" }.map { it.first.requestUrl!!.queryParameter("id") })
    }
}
