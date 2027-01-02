package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.RouteOption
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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
import org.robolectric.shadows.ShadowLooper

/** #1687: the bar under a 合集 video's caption lists the episodes; a pick plays on through them, and back returns to the video left. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinMix1687Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun card(id: String, title: String, episode: Int = 0) = MediaCard(
        Mode.DOUYIN, id, title, author = "作者", authorId = "sec", aspect = Aspect.VERTICAL, isVertical = true, durationSec = 75,
        extra = buildJsonObject { if (episode > 0) put("mixEpisode", episode) },
    )

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when {
                url.encodedPath == "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    val episode = id.removePrefix("ep").toIntOrNull()
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-$id", Mode.DOUYIN, id, title = "标题 $id", author = "作者", authorId = "sec",
                        streamUrl = core.server.url("/$id.mp4").toString(), isVertical = true, durationSec = 75,
                        routes = listOfNotNull(episode?.let { RouteOption("mix:9", "长篇故事", episode = it) }),
                    )))
                }
                url.encodedPath == "/api/v1/modes/douyin/feed" && url.queryParameter("channel") == "mix:9" ->
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (1..30).map { card("ep$it", "故事 $it", it) })))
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

    private fun playing(vm: AppViewModel, id: String) {
        core.await { vm.playback.session?.id == id }
        compose.idleMain()
    }

    @Test fun theBarOpensTheEpisodesAndAPickPlaysOnThroughThem() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val list = listOf(card("a", "别的"), card("ep12", "故事 12"))
        compose.runMain { vm.openCard(list[1], list, null) }
        playing(vm, "ep12")
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
        compose.saveUiCapture("1687-android-bar")
        compose.onNodeWithText("合集 · 长篇故事 · 第12集").performClick()
        core.await { compose.onAllNodes(androidx.compose.ui.test.hasText("第12集 · 01:15 · 正在播放")).fetchSemanticsNodes().isNotEmpty() }
        compose.idleMain()
        compose.saveUiCapture("1687-android-sheet")

        compose.onNodeWithText("故事 13").performClick()
        playing(vm, "ep13")
        compose.runMain { vm.stepShortFeed(1) }
        playing(vm, "ep14")

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        playing(vm, "ep12")
        assertTrue(vm.remote is RemoteState.ShortFeed)
        assertEquals(listOf("a", "ep12"), vm.playbackQueue?.cards?.map { it.id })
        compose.runMain { vm.stepShortFeed(-1) }
        playing(vm, "a")
        compose.onNodeWithText("合集", substring = true).assertDoesNotExist()
    }

    /** #1927: a TV's 长按 OK panel lists the 合集 too; the remote walks it, OK plays on from there, and back returns. */
    @OptIn(ExperimentalTestApi::class)
    @Config(qualifiers = "w960dp-h540dp-land-television-xhdpi")
    @Test fun theTvPanelOpensTheEpisodesForTheRemote() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        val list = listOf(card("a", "别的"), card("ep12", "故事 12"))
        compose.runMain { vm.openCard(list[1], list, null) }
        playing(vm, "ep12")
        compose.runMain { vm.playback.onFirstFrameRendered(); vm.onKey(KeyInput(RemoteKey.MENU)) }
        compose.idleMain()
        compose.saveUiCapture("1927-tv-panel")
        compose.onNodeWithText("合集：长篇故事（合集列表）").performClick()
        core.await { compose.onAllNodes(isFocused() and hasText("故事 12")).fetchSemanticsNodes().isNotEmpty() }
        compose.saveUiCapture("1927-tv-list")

        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        compose.onNode(hasText("故事 13")).assertIsFocused()
        compose.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        playing(vm, "ep13")
        assertEquals(RemoteState.ShortFeed::class, vm.remote::class)
        compose.runMain { vm.stepShortFeed(1) }
        playing(vm, "ep14")

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        playing(vm, "ep12")
        assertEquals(listOf("a", "ep12"), vm.playbackQueue?.cards?.map { it.id })
    }
}
