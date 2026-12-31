package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.ComicChapter
import dev.margbug.mydouyin.tv.core.ComicPage
import dev.margbug.mydouyin.tv.core.ComicProgress
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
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

/** A 200-page volume keeps the page being read, and goes to one typed in. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h892dp-port-xhdpi")
class ComicPageJumpTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private lateinit var vm: AppViewModel
    private val saved = CopyOnWriteArrayList<ComicProgress>()
    private var window by mutableStateOf(DpSize(412.dp, 892.dp))

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl!!
                val body = when {
                    url.encodedPath.endsWith("/comic/chapter") -> {
                        val id = url.queryParameter("ep").orEmpty().ifEmpty { "vol1" }
                        CoreJson.encodeToString(
                            ComicChapter(
                                bookId = "a::1", chapterId = id, title = id,
                                prevId = if (id == "vol2") "vol1" else "", nextId = if (id == "vol1") "vol2" else "",
                                pageIndex = if (id == "vol1") 41 else 0,
                                pages = List(200) { ComicPage(index = it, url = "", width = 800, height = 800) },
                            ),
                        )
                    }
                    url.encodedPath.endsWith("/comic/progress") -> {
                        saved += CoreJson.decodeFromString<ComicProgress>(request.body.readUtf8())
                        "{}"
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app)
        waitUntil { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
    }

    @After
    fun tearDown() = server.shutdown()

    private fun waitUntil(done: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 30_000
        while (!done()) {
            assertTrue("timed out at page ${vm.comicReader?.currentPageIndex}", System.currentTimeMillis() < deadline)
            Thread.sleep(5)
            ShadowLooper.idleMainLooper()
        }
    }

    private fun settle() = repeat(4) {
        compose.idleMain()
        ShadowLooper.idleMainLooper()
    }

    private val page get() = vm.comicReader!!.currentPageIndex + 1

    private fun open(isTv: Boolean = false): StateRestorationTester {
        val tester = StateRestorationTester(compose)
        tester.setContent {
            CompositionLocalProvider(LocalIsTv provides isTv) {
                Box(Modifier.requiredSize(window)) { ComicReaderScreen(vm) }
            }
        }
        compose.runMain { vm.openComicReader(MediaCard(Mode.of("comic"), "a::1", title = "长卷")) }
        waitForChapter("vol1")
        return tester
    }

    private fun waitForChapter(id: String) {
        waitUntil { compose.idleMain(); vm.comicReader?.chapter?.valueOrNull?.chapterId == id }
        settle()
    }

    private fun jump(to: Int) {
        compose.runMain { vm.jumpComicPage(to - 1) }
        settle()
    }

    private fun assertShows(page: Int) {
        val top = compose.onNodeWithContentDescription("第 $page 页").fetchSemanticsNode().positionInRoot.y
        assertTrue("page $page begins at $top", top >= 0 && top < compose.onRoot().fetchSemanticsNode().size.height)
    }

    /** Turned, resized, recreated or shown another way, the reader is where it was read to and not where the slider last went. */
    @Test
    fun theReaderKeepsItsPage() {
        val tester = open()
        assertEquals("resumed", 42, page)
        jump(1)
        assertEquals(1, page)
        val modes = ComicReadingMode.entries
        for (mode in modes) {
            compose.runMain { vm.setComicReadingMode(mode) }
            settle()
            compose.onNode(hasScrollToIndexAction()).performScrollToIndex(99) // read on to page 100
            settle()
            val next = modes[(mode.ordinal + 1) % modes.size]
            compose.runMain { vm.setComicReadingMode(next) }
            settle()
            assertEquals("$mode to $next", 100, page)
            window = DpSize(892.dp, 412.dp)
            settle()
            assertEquals("$next turned", 100, page)
            window = DpSize(412.dp, 892.dp)
            settle()
            tester.emulateSavedInstanceStateRestore()
            settle()
            assertEquals("$next recreated", 100, page)
            compose.runMain { vm.setComicReadingMode(mode) }
            settle()
            jump(1)
        }
    }

    @Test
    fun anotherChapterStartsAtItsOwnPage() {
        open()
        jump(100)
        compose.runMain { vm.turnComicChapter(+1) }
        waitForChapter("vol2")
        assertEquals("not the page jumped to in the one before", 1, page)
    }

    @Test
    fun aTypedPageOpensInEveryMode() {
        open()
        compose.runMain { vm.setComicHudVisible(true) }
        settle()
        for (mode in ComicReadingMode.entries) {
            compose.runMain { vm.setComicReadingMode(mode) }
            settle()
            for ((typed, to) in listOf("100" to 100, "999" to 200, "0" to 1)) {
                compose.onNodeWithText("$page / 200 页 · 跳转").performClick()
                settle()
                compose.onNode(hasSetTextAction()).performTextInput(typed)
                compose.onNode(hasText("跳转") and hasClickAction()).performClick()
                compose.mainClock.advanceTimeBy(1_000)
                settle()
                assertEquals("$typed in $mode", to, page)
                assertShows(to)
                compose.onNode(hasSetTextAction()).assertDoesNotExist()
            }
        }
    }

    @Test
    fun leavingTheAppSavesThePage() {
        open()
        jump(100)
        saved.clear()
        compose.runMain { vm.onStop() }
        waitUntil { saved.isNotEmpty() }
        assertEquals(99, saved.last().pageIndex)
    }

    @Test
    @Config(qualifiers = "w960dp-h540dp-land-television-xhdpi")
    fun aRemoteGoesToAPage() {
        window = DpSize(960.dp, 540.dp)
        open(isTv = true)
        for (mode in listOf(ComicReadingMode.LTR, ComicReadingMode.WEBTOON)) {
            compose.runMain {
                vm.setComicReadingMode(mode)
                vm.setComicHudVisible(true)
            }
            settle()
            compose.onNodeWithText("跳转到指定页").performClick()
            settle()
            compose.onNodeWithText("1").assertIsFocused().performKeyInput { pressKey(Key.DirectionCenter) }
            compose.onRoot().performKeyInput { pressKey(Key.Zero); pressKey(Key.Zero) }
            settle()
            compose.onNodeWithText("100 / 200").assertExists()
            compose.onNodeWithText("跳转").performClick()
            settle()
            assertEquals("$mode", 100, page)
            assertShows(100)
            jump(1)
        }
    }
}
