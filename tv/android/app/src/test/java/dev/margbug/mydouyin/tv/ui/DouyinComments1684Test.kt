package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.SHORT_STAGE_TAG
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** The comments sheet of the Douyin feed, opened from the feed itself. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class DouyinComments1684Test {
    @get:Rule val compose = createComposeRule()
    private lateinit var server: MockWebServer
    private lateinit var vm: AppViewModel
    private val fetched = CopyOnWriteArrayList<String>()

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl!!
                val body = if (url.encodedPath == "/api/v1/modes/douyin/comments") {
                    val id = url.queryParameter("id").orEmpty()
                    fetched += id
                    CoreJson.encodeToString(CommentPage((1..40).map { Comment("$id-$it", author = "网友$it", text = "$id 评论$it") }, searchWord = if (id == "v1") "小米SU7" else ""))
                } else "{}"
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        waitFor { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle { vm.intent(UiIntent.PlayShort) }
    }

    @After fun tearDown() {
        vm.playback.close()
        server.shutdown()
    }

    private fun waitFor(predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 20_000
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
        }
        assertTrue(predicate())
    }

    private fun play(id: String) = compose.runOnIdle {
        val session = PlaySession(
            sessionId = "s-$id", source = Mode.DOUYIN, id = id, streamUrl = server.url("/video.mp4").toString(),
            author = "作者甲", authorId = "sec-author", isVertical = true, aspectRatio = 9f / 16f,
        )
        vm.playback.applyOpenedState(session, PlayRequest(Mode.DOUYIN, id), startAtSec = 0)
    }

    private fun openComments() {
        compose.runOnIdle { vm.openShortDrawer(ShortDrawerTab.COMMENTS) }
        compose.waitForIdle()
    }

    private fun closeComments() {
        compose.onNodeWithContentDescription("关闭评论").performClick()
        waitFor { compose.waitForIdle(); (vm.remote as? RemoteState.ShortFeed)?.phase == ShortPhase.FEED_PLAYING }
    }

    private fun shows(text: String) = runCatching { compose.onNodeWithText(text).assertIsDisplayed() }.isSuccess

    @Test fun reopenedCommentsStayWhereTheyWereUntilTheVideoChanges() {
        play("v1")
        openComments()
        waitFor { shows("v1 评论2") }
        compose.onRoot().performTouchInput { swipeUp(startY = height * 0.8f, endY = height * 0.45f, durationMillis = 300) }
        compose.waitForIdle()
        val seen = (5..40).first { shows("v1 评论$it") }
        assertTrue("still at the top", !shows("v1 评论1"))

        closeComments()
        openComments()
        assertTrue(shows("v1 评论$seen") && !shows("v1 评论1"))
        assertEquals(listOf("v1"), fetched)

        closeComments()
        play("v2")
        openComments()
        waitFor { shows("v2 评论1") }
    }

    /** #1683: 大家都在搜 shows where Douyin suggests a word, and a tap leaves the video to search it. */
    @Test fun theSuggestedWordIsSearchedOnDouyin() {
        play("v2")
        openComments()
        waitFor { shows("v2 评论1") }
        assertTrue(!shows("大家都在搜："))
        closeComments()

        play("v1")
        openComments()
        waitFor { shows("大家都在搜：") }
        compose.onNodeWithText("小米SU7").performClick()
        waitFor { compose.waitForIdle(); vm.page == Page.SEARCH }
        assertTrue(vm.remote is RemoteState.Browse)
        assertEquals("小米SU7" to Mode.DOUYIN, vm.search.submission?.let { it.query to it.mode })
        assertEquals("小米SU7", vm.search.text)
    }

    /** #1686: the video moves up clear of the comments, follows the sheet as it is dragged, and comes back. */
    @Test fun theVideoStaysInViewAboveTheComments() {
        play("v1")
        compose.waitForIdle()
        fun stage() = compose.onNodeWithTag(SHORT_STAGE_TAG, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot
        val full = stage()
        openComments()
        waitFor { shows("v1 评论1") }
        val sheetTop = compose.onNodeWithContentDescription("关闭评论").fetchSemanticsNode().boundsInRoot.top
        val lifted = stage()
        assertTrue("$lifted under $sheetTop", lifted.bottom <= sheetTop && lifted.height > full.height * 0.2f)

        compose.onRoot().performTouchInput {
            down(Offset(centerX, sheetTop + 10f))
            repeat(5) { moveBy(Offset(0f, 30f), delayMillis = 60) }
        }
        compose.waitForIdle()
        assertTrue(stage().bottom > lifted.bottom + 60f)
        compose.onRoot().performTouchInput { up() }
        compose.waitForIdle()

        closeComments()
        assertEquals(full, stage())
    }
}
