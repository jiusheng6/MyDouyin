package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1582: the phone browses 红果's library in 分类, its rows of filters one tap away, with no 热播榜 over its order. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoCategory1582Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private fun group(key: String, label: String, vararg options: String) =
        FilterGroup(key, label, options.mapIndexed { i, name -> FilterOption(if (i == 0) "" else "$key$i", name) })

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    @Test fun categoryListsTheLibraryUnderTheFiltersPicked() {
        core.start()
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json(
                    """{"channels":[{"id":"discover","title":"推荐","kind":"grid"},{"id":"category","title":"分类","kind":"grid"},{"id":"rank","title":"榜单","kind":"grid"}]}""",
                )
                "/api/v1/modes/hongguo/feed" -> {
                    val filter = url.queryParameter("filter").orEmpty()
                    val page = FeedPage(
                        items = List(18) { MediaCard(Mode.HONGGUO, "$filter$it", "短剧$it$filter", isVertical = true, totalEpisodes = 60) },
                        filters = listOf(
                            group("genre", "体裁", "全部体裁", "真人剧", "漫剧", "AI剧"),
                            group(".category_dim_theme", "主题", "全部主题", "动作", "冒险", "魔幻", "爱情"),
                            group("sort", "推荐", "全部推荐", "最新上架", "最高热度", "最高收藏"),
                        ),
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(page))
                }
                else -> null
            }
        }
        vm = core.readyVm(Mode.HONGGUO)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        fun loaded(filter: Map<String, String>) = core.await { vm.feeds["hongguo/category"]?.let { it.load is Load.Ready && it.filter == filter } == true }

        core.await { vm.feeds["hongguo/discover"]?.load is Load.Ready }
        compose.onNodeWithText("分类").performClick()
        loaded(emptyMap())
        compose.idleMain()
        compose.onNodeWithText("Top 10 热播榜").assertDoesNotExist()
        compose.onNodeWithText("筛选").performClick()
        compose.idleMain()
        compose.onNodeWithText("爱情").performScrollTo().performClick()
        loaded(mapOf(".category_dim_theme" to ".category_dim_theme4"))
        compose.idleMain()
        compose.onNodeWithText("最新上架").performClick()
        loaded(mapOf(".category_dim_theme" to ".category_dim_theme4", "sort" to "sort1"))
        assertEquals(
            ".category_dim_theme=.category_dim_theme4&sort=sort1",
            core.requests.last { it.first.requestUrl!!.queryParameter("channel") == "category" }.first.requestUrl!!.queryParameter("filter"),
        )
    }
}
