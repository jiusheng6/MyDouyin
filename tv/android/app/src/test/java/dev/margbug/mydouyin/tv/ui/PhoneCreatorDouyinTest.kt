package dev.margbug.mydouyin.tv.ui

import android.content.ClipboardManager
import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.TextLayoutResult
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.phone.creatorHeroInfo
import dev.margbug.mydouyin.tv.ui.phone.creatorStatText
import dev.margbug.mydouyin.tv.ui.phone.creatorUsesNameSearch
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.add
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneCreatorDouyinTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val searches = CopyOnWriteArrayList<String>()

    /** Douyin's author hero sends Android's names only (`liked`, `works`): the page must still show them. */
    private val douyinHero = MediaCard(
        source = Mode.DOUYIN,
        id = "user:sec1",
        title = "姜姜是也",
        authorId = "sec1",
        extra = buildJsonObject {
            put("handle", "dy123")
            put("place", "IP属地：上海")
            put("signature", "记录生活")
            put("followers", 718_000)
            put("liked", 4_608_000)
            put("works", 12)
            put("following", 37)
            put("canFollow", true)
            put("followed", false)
        },
    )

    /** #1977: a signature naming two accounts, one with brackets in its nickname, over an indented second line. */
    private val mentionHero = MediaCard(
        source = Mode.DOUYIN,
        id = "user:sec2",
        title = "林",
        authorId = "sec2",
        extra = buildJsonObject {
            put("handle", "52451718156")
            put("place", "河南")
            put("signature", "女孩子嘛 她想要你就给她吧\n恩师@小臭鱼香rose（恩师SHUE） 恋人@不可思议达尔文")
            putJsonArray("signatureSegments") {
                addJsonObject { put("kind", "text"); put("text", "女孩子嘛 她想要你就给她吧\n恩师") }
                addJsonObject { put("kind", "mention"); put("text", "@小臭鱼香rose（恩师SHUE）"); put("authorId", "sec1") }
                addJsonObject { put("kind", "text"); put("text", " 恋人") }
                addJsonObject { put("kind", "mention"); put("text", "@不可思议达尔文"); put("authorId", "sec3") }
            }
            putJsonArray("profileTags") { add("女·20岁"); add("河南·郑州"); add("郑州大学"); add("认证：中国内地舞蹈类短视频创作者、某某舞蹈工作室创始人、某某艺术节特邀嘉宾") }
            put("followers", 55_000)
            put("liked", 301_000)
            put("works", 34)
            put("following", 1287)
            put("canFollow", true)
            put("followed", true)
        },
    )

    private val douyinWorks = List(12) { i ->
        MediaCard(
            source = Mode.DOUYIN,
            id = "d$i",
            title = "抖音作品 $i",
            aspect = Aspect.VERTICAL,
            isVertical = true,
            extra = buildJsonObject {
                put("likes", 32_000 + i)
                if (i == 0) put("pinned", true)
            },
        )
    }

    @Before
    fun setUp() {
        searches.clear()
        val app = compose.activity.application
        app.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val channel = url.queryParameter("channel").orEmpty()
                val body = when (url.encodedPath) {
                    "/api/v1/modes/bili/channels" -> """{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}"""
                    "/api/v1/modes/bili/feed" -> CoreJson.encodeToString(FeedPage.serializer(), FeedPage())
                    "/api/v1/modes/douyin/feed" -> CoreJson.encodeToString(
                        FeedPage.serializer(),
                        when (channel) {
                            "author:sec1" -> FeedPage(hero = douyinHero, items = douyinWorks)
                            "author:sec2" -> FeedPage(hero = mentionHero, items = douyinWorks)
                            else -> FeedPage()
                        },
                    )
                    "/api/v1/modes/youtube/feed" -> CoreJson.encodeToString(
                        FeedPage.serializer(),
                        FeedPage(
                            hero = MediaCard(Mode.YOUTUBE, "author:UC1", "科技频道", author = "科技频道", authorId = "UC1", extra = buildJsonObject {
                                put("followers", "1.2M subscribers")
                                put("likes", 0)
                                put("worksCount", 3)
                                put("canFollow", true)
                                put("followed", false)
                            }),
                            items = List(3) { MediaCard(Mode.YOUTUBE, "yt$it", "YouTube 视频 $it", aspect = Aspect.LANDSCAPE, durationSec = 600) },
                        ),
                    )
                    "/api/v1/play/interact" -> {
                        val req = CoreJson.decodeFromString(InteractRequest.serializer(), request.body.readUtf8())
                        """{"canFollow":true,"followed":${req.on}}"""
                    }
                    "/api/v1/search" -> {
                        searches.add("${url.queryParameter("mode")}|${url.queryParameter("q")}")
                        CoreJson.encodeToString(
                            SearchResponse.serializer(),
                            SearchResponse(listOf(SearchSection(Mode.RENREN, items = listOf(MediaCard(Mode.RENREN, "r1", "张三主演的剧", aspect = Aspect.PORTRAIT))))),
                        )
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun readyVm(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        awaitCondition { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.runMain { vm.selectMode(Mode.BILI) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }
        return vm
    }

    private fun openCreator(vm: AppViewModel, source: Mode, authorId: String, name: String) {
        compose.runMain { vm.openCreator(source, authorId, name) }
        awaitCondition {
            val ui = vm.creator
            ui != null && vm.feeds[vm.feedKey(ui.source, ui.channel)]?.load is Load.Ready
        }
    }

    @Test
    fun heroStatsReadBothCoreKeyNamesAsNumbersOrText() {
        val android = buildJsonObject { put("liked", 4_608_000); put("works", 12) }
        val ios = buildJsonObject { put("likes", 4_608_000.0); put("worksCount", "12") }
        for (extra in listOf(android, ios)) {
            assertEquals("460.8万", creatorStatText(extra, "likes", "liked"))
            assertEquals("12", creatorStatText(extra, "worksCount", "works"))
        }
        assertEquals("1.2M subscribers", creatorStatText(buildJsonObject { put("followers", "1.2M subscribers") }, "followers"))
        assertNull(creatorStatText(buildJsonObject { put("other", 1) }, "following"))

        val info = creatorHeroInfo(douyinHero)
        assertEquals("上海", info.place)
        assertEquals("37", info.following)
        assertEquals("71.8万", info.followers)
        assertTrue(info.canFollow)

        assertTrue(creatorUsesNameSearch(CreatorUi(Mode.RENREN, "x")))
        assertTrue(creatorUsesNameSearch(CreatorUi(Mode.DOUYIN, "cast:张三")))
        assertFalse(creatorUsesNameSearch(CreatorUi(Mode.DOUYIN, "sec1")))
    }

    @Test
    fun douyinOfficialLayoutCopiesHandleFollowsAndKeepsItsNavBarOnScroll() {
        val vm = readyVm()
        openCreator(vm, Mode.DOUYIN, "sec1", "姜姜是也")

        compose.onNodeWithText("460.8万").assertIsDisplayed()
        compose.onNodeWithText("71.8万").assertIsDisplayed()
        compose.onNodeWithText("37").assertIsDisplayed()
        compose.onNodeWithText("IP：上海").assertIsDisplayed()
        // This account hides its gender, age and the rest: no label stands empty for them.
        assertTrue(creatorHeroInfo(douyinHero).tags.isEmpty())
        compose.onAllNodesWithText("岁", substring = true).assertCountEquals(0)
        compose.onNodeWithText(" 12").assertIsDisplayed()
        compose.onNodeWithText("置顶").assertExists()

        compose.onNodeWithText("抖音号：dy123").performClick()
        compose.idleMain()
        val clipboard = compose.activity.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals("dy123", clipboard.primaryClip?.getItemAt(0)?.text?.toString())
        assertEquals("已复制抖音号：dy123", vm.toast?.message)

        compose.onNodeWithText("+ 关注").assertIsDisplayed().performClick()
        awaitCondition { vm.creator?.followedOverride == true }
        // The toast says 已关注 too; the button is the clickable one.
        compose.onNode(hasText("已关注") and hasClickAction()).assertIsDisplayed()

        // Scrolled to the last tile, the back button and the creator's name stay on screen in the solid bar.
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(2 + douyinWorks.lastIndex)
        compose.idleMain()
        compose.onNodeWithContentDescription("返回").assertIsDisplayed()
        val nameInBar = compose.onAllNodesWithText("姜姜是也").fetchSemanticsNodes().any { node ->
            node.boundsInRoot.top >= 0f && node.boundsInRoot.bottom < 120f * compose.activity.resources.displayMetrics.density
        }
        assertTrue("the creator's name shows in the nav bar after scrolling", nameInBar)
    }

    /** Touches the middle of [part] in the signature, as a finger would. */
    private fun tapInSignature(part: String) {
        val node = compose.onNodeWithText("女孩子嘛", substring = true)
        val layouts = mutableListOf<TextLayoutResult>()
        compose.runMain { node.fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action!!(layouts) }
        val layout = layouts.single()
        val at = layout.layoutInput.text.text.indexOf(part)
        assertTrue("$part is in the signature", at >= 0)
        val box = layout.getBoundingBox(at + part.length / 2)
        node.performTouchInput { click(box.center) }
        compose.idleMain()
    }

    private fun assertSignatureMentionsOpen(theme: AppThemeMode, shot: String) {
        val vm = readyVm()
        compose.runMain { vm.chooseThemeMode(theme) }
        openCreator(vm, Mode.DOUYIN, "sec2", "林")
        compose.onNodeWithText("女孩子嘛", substring = true).assertIsDisplayed()
        for (tag in listOf("IP：河南", "女·20岁", "河南·郑州", "郑州大学")) compose.onNodeWithText(tag).assertIsDisplayed()
        // However long, a label stays one line, inside the window.
        val verified = compose.onNodeWithText("认证：", substring = true).assertIsDisplayed().fetchSemanticsNode().boundsInRoot
        val place = compose.onNodeWithText("IP：河南").fetchSemanticsNode().boundsInRoot
        assertEquals(place.height, verified.height, 1f)
        assertTrue(verified.right <= compose.activity.window.decorView.width)
        compose.saveUiCapture(shot)

        tapInSignature("女孩子嘛") // right over the first mention
        tapInSignature("恋人")
        assertEquals("text beside the mentions opens nobody", "sec2", vm.creator?.authorId)

        tapInSignature("@不可思议达尔文")
        assertEquals("sec3" to "不可思议达尔文", vm.creator?.let { it.authorId to it.initialName })
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        awaitCondition { vm.creator?.authorId == "sec2" }
        compose.idleMain()

        tapInSignature("（恩师SHUE）")
        awaitCondition { compose.onAllNodesWithText("姜姜是也").fetchSemanticsNodes().isNotEmpty() }
        assertEquals("sec1" to "小臭鱼香rose（恩师SHUE）", vm.creator?.let { it.authorId to it.initialName })
    }

    @Test
    fun signatureMentionsOpenTheirAuthors() = assertSignatureMentionsOpen(AppThemeMode.LIGHT, "creator-phone-light")

    @Test
    fun signatureMentionsOpenTheirAuthorsInDark() = assertSignatureMentionsOpen(AppThemeMode.DARK, "creator-phone-dark")

    @Test
    @Config(qualifiers = "w840dp-h1100dp-port-xhdpi")
    fun signatureMentionsOpenTheirAuthorsOnATablet() = assertSignatureMentionsOpen(AppThemeMode.LIGHT, "creator-tablet-light")

    @Test
    fun youtubeCreatorSubscribesInsteadOfFollowing() {
        val vm = readyVm()
        openCreator(vm, Mode.YOUTUBE, "UC1", "科技频道")
        compose.onNodeWithText("1.2M subscribers").assertIsDisplayed()
        compose.onNodeWithText("订阅").assertIsDisplayed().performClick()
        awaitCondition { vm.creator?.followedOverride == true }
        compose.onNode(hasText("已订阅") and hasClickAction()).assertIsDisplayed()
        compose.onNodeWithText("YouTube 视频 0").assertIsDisplayed()
    }

    @Test
    fun castMemberWithoutCreatorFeedListsWorksFromANameSearch() {
        val vm = readyVm()
        compose.runMain { vm.openCreator(Mode.RENREN, "cast:张三", "张三") }
        awaitCondition { searches.isNotEmpty() }
        assertEquals("renren|张三", searches.single())
        awaitCondition { compose.onAllNodesWithText("张三主演的剧").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("张三主演的剧").assertIsDisplayed()
    }
}
