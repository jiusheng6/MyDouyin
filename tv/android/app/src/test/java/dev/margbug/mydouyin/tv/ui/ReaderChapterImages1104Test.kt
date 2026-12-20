package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadImage
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.TestScope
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
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #1104: a 微信读书 chapter's pictures show in the reader, scrolled or paged, each where its paragraph stands. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h840dp-port-xhdpi")
class ReaderChapterImages1104Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val book = MediaCard(Mode.of("weread"), "b1", title = "插图本")

    private val chapter = ReadChapter(
        bookId = "b1", itemId = "101", title = "第一章 插图", index = 0, total = 1,
        paragraphs = listOf("", "画面下面的正文。", ""),
        images = listOf(
            ReadImage(0, "http://127.0.0.1:9/api/v1/image?url=a.jpg", ratio = 0.75),
            ReadImage(2, "http://127.0.0.1:9/api/v1/image?url=b.jpg"),
        ),
    )

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = requireNotNull(request.requestUrl).encodedPath
                return MockResponse().setBody(if (path == "/api/v1/modes/weread/chapter") CoreJson.encodeToString(chapter) else "{}")
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = TestScope())
        await { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.selectReaderAntiMistouch(false)
        vm.selectReaderAutoScrollSpeed(ReaderAutoScrollSpeed.OFF)
    }

    @After fun tearDown() {
        vm.viewModelScope.cancel()
        vm.playback.close()
        vm.client?.http?.connectionPool?.evictAll()
        server.shutdown()
    }

    private fun await(condition: () -> Boolean) = compose.waitUntil(5_000) {
        ShadowLooper.idleMainLooper()
        condition()
    }

    private fun openIn(mode: ReaderMode): Int {
        vm.selectReaderMode(mode)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                (vm.remote as? RemoteState.Reader)?.let { ReaderScreen(vm, it) }
            }
        }
        compose.runOnIdle { vm.openReader(book, "101") }
        await { compose.onAllNodes(hasText("画面下面的正文。", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        compose.waitForIdle()
        return compose.onAllNodes(hasContentDescription("插图")).fetchSemanticsNodes().size
    }

    @Test fun scrollModeDrawsEveryPicture() {
        assertEquals(2, openIn(ReaderMode.SCROLL))
    }

    @Test fun pagedModeDrawsThePictureOnItsPage() {
        assertTrue("the first page shows the opening picture", openIn(ReaderMode.PAGED) >= 1)
    }

    @Test fun aPictureThatDoesNotFitStartsTheNextPage() {
        val line = { text: String -> listOf(MeasuredLine(0, text.length, 50f)) }
        fun paginate(imageH: Float) = paginateChapter(
            paragraphs = listOf("短文", "", "尾段"), viewportHeightPx = 1000f, headerHeightPx = 100f, paraGapPx = 10f,
            endFooterHeightPx = 0f, imageHeightPx = { if (it == 1) imageH else null }, measureLines = line,
        )

        val fits = paginate(600f)
        assertEquals(1, fits.size)
        assertEquals(listOf(0, 1, 2), fits[0].slices.map { it.paragraphIndex })

        val moves = paginate(900f)
        assertEquals(2, moves.size)
        assertEquals(listOf(0), moves[0].slices.map { it.paragraphIndex })
        assertEquals(listOf(1, 2), moves[1].slices.map { it.paragraphIndex })
        assertEquals(1, findPageForAnchor(moves, ReaderAnchor(1, 0)))

        val tall = paginate(5000f)
        assertEquals("a picture taller than the page is held to one page", listOf(1), tall[1].slices.map { it.paragraphIndex })
        assertEquals(listOf(2), tall[2].slices.map { it.paragraphIndex })
    }
}
