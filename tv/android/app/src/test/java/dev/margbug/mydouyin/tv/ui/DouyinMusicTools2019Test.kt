package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performTextInput
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.serialization.encodeToString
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

/** #2019: 同音乐作品 sorts by date, searches its posts, and goes on with more like the video it was opened from. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinMusicTools2019Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    /** Every read of the music's posts, as its filter. */
    private fun filters() = core.requests.map { it.first.requestUrl!! }.filter { it.queryParameter("channel") == "music:9" }.map { it.queryParameter("filter").orEmpty() }

    private fun card(id: String) = MediaCard(
        Mode.DOUYIN, id, "作品 $id", author = "作者", authorId = "sec", aspect = Aspect.VERTICAL, isVertical = true,
        extra = buildJsonObject { put("musicId", "9"); put("musicTitle", "偶像万万岁"); put("likes", 132_000) },
    )

    @Before fun setUp() {
        core.start()
        val hero = MediaCard(Mode.DOUYIN, "music:9", "偶像万万岁", author = "孔舒航", extra = buildJsonObject { put("users", 27) })
        core.route = { req, body ->
            val url = req.requestUrl!!
            val filter = url.queryParameter("filter").orEmpty()
            when {
                url.encodedPath == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                url.encodedPath == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(when (url.queryParameter("channel")) {
                    "music:9" -> when {
                        "q=" in filter && "momo" in filter -> FeedPage(hero = hero, items = listOf(card("m2")))
                        "q=" in filter -> FeedPage(hero = hero)
                        "sort=new" in filter -> FeedPage(hero = hero, items = listOf(card("m2"), card("m1")))
                        else -> FeedPage(hero = hero, items = listOf(card("m1"), card("m2")))
                    }
                    "related:d0" -> if (url.queryParameter("cursor").isNullOrEmpty()) {
                        FeedPage(items = listOf(card("m1")) + (1..9).map { card("r$it") }, nextCursor = "r2", hasMore = true)
                    } else {
                        FeedPage(items = (10..12).map { card("r$it") })
                    }
                    else -> FeedPage(items = listOf(card("d0"), card("d1")))
                }))
                url.encodedPath == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-${r.id}", Mode.DOUYIN, r.id, streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 15)))
                }
                url.encodedPath.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun openMusic(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val cards = listOf(card("d0"), card("d1"))
        compose.runMain { vm.openCard(cards[0], cards, null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "d0" }
        compose.runMain { vm.openMusic(cards[0]) }
        awaitWorks(vm, "m1", "m2")
        return vm
    }

    private fun awaitWorks(vm: AppViewModel, vararg ids: String) {
        core.await { (vm.feeds["douyin/music:9"]?.load as? Load.Ready)?.value?.items?.map { it.id } == ids.toList() }
        compose.idleMain()
    }

    @Test fun fewPostsAreFollowedByMoreOfTheKindWhichPlaysAsAFeed() {
        val vm = openMusic()
        core.await { vm.feeds["douyin/related:d0"]?.load is Load.Ready }
        compose.waitForIdle()
        compose.onNodeWithText("同类型推荐").assertExists()
        compose.saveUiCapture("2019-related")
        compose.onNodeWithText("作品 r1").performClick()
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "r1" }
        assertEquals("douyin/related:d0", vm.playbackQueue?.feedKey)
        assertFalse("a post shown above is not shown twice", vm.playbackQueue!!.cards.any { it.id == "m1" })
        repeat(8) { compose.runMain { vm.shortStep(1) } }
        core.await { vm.playbackQueue?.cards?.any { it.id == "r12" } == true }
    }

    @Test fun latestAndSearchAskForThemAndTheNextVisitStartsOver() {
        val vm = openMusic()
        compose.onNodeWithText("最新").performClick()
        awaitWorks(vm, "m2", "m1")
        assertEquals("sort=new", filters().last())
        compose.saveUiCapture("2019-latest")

        compose.onNodeWithContentDescription("搜文案、作者、抖音号或 ID").performTextInput("momo")
        assertEquals("typing asks nothing", 2, filters().size)
        compose.onNodeWithContentDescription("搜文案、作者、抖音号或 ID").performImeAction()
        awaitWorks(vm, "m2")
        assertTrue(filters().last(), "q=momo" in filters().last() && "sort=new" in filters().last())
        compose.onNodeWithText("同类型推荐").assertDoesNotExist()
        compose.saveUiCapture("2019-search")

        compose.onNodeWithContentDescription("清空搜索").performClick()
        awaitWorks(vm, "m2", "m1")
        compose.onNodeWithContentDescription("搜文案、作者、抖音号或 ID").performTextInput("没有")
        compose.onNodeWithContentDescription("搜文案、作者、抖音号或 ID").performImeAction()
        awaitWorks(vm)
        compose.onNodeWithText("没有找到「没有」的同音乐作品").assertExists()

        compose.onNodeWithContentDescription("返回").performClick()
        core.await { vm.remote is RemoteState.ShortFeed }
        compose.runMain { vm.openMusic(card("d0")) }
        awaitWorks(vm, "m1", "m2")
        assertEquals("", filters().last())
    }
}
