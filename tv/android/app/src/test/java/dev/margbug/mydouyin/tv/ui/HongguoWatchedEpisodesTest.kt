package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createComposeRule
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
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

/** #773: 红果's 选集 marks the episodes played through, and one played through here at once. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class HongguoWatchedEpisodesTest {
    @get:Rule
    val composeRule = createComposeRule()

    private val server = MockWebServer()
    private val progressReceived = AtomicBoolean()
    private val detailReads = AtomicInteger()
    private val card = MediaCard(Mode.HONGGUO, "s773", "已看剧", isVertical = true, totalEpisodes = 3)
    private val episodes = listOf(Episode(0, "e1", "第1集"), Episode(1, "e2", "第2集"), Episode(2, "e3", "第3集"))

    @Before
    fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = when (request.requestUrl?.encodedPath) {
                    "/api/v1/settings" -> request.body.readUtf8()
                    "/api/v1/play/progress" -> {
                        progressReceived.set(true)
                        "{}"
                    }
                    "/api/v1/modes/hongguo/detail" -> CoreJson.encodeToString(
                        Detail(
                            card = card,
                            description = if (detailReads.incrementAndGet() > 1) "刷新后" else "首次加载",
                            routes = listOf(Route("route-0", "选集", episodes.map { if (it.id == "e1") it.copy(watched = true) else it })),
                            resumeRouteId = "route-0",
                        ),
                    )
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() = server.shutdown()

    private fun createReadyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }

    private fun waitFor(predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
            composeRule.waitForIdle()
        }
        assertTrue("progress received=${progressReceived.get()}, requests=${server.requestCount}", predicate())
    }

    private val watchedTile = SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, WATCHED_LABEL)

    private fun session(current: Int) = PlaySession(
        sessionId = "hg-$current", source = Mode.HONGGUO, id = card.id, isVertical = true,
        streamUrl = server.url("/v.mp4").toString(), episodes = episodes, currentEpisodeIndex = current,
    )

    @Test
    fun episodesPlayedThroughShowWatchedOnTheDetailPage() = checkWatchedAfterClose(privateMode = false)

    @Test
    fun privatePlaybackDoesNotLeaveALocalWatchedMark() = checkWatchedAfterClose(privateMode = true)

    private fun checkWatchedAfterClose(privateMode: Boolean) {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            if (privateMode) vm.updateSettings { it.copy(incognito = true) }
            vm.openDetail(card)
        }
        waitFor { vm.detail?.load is Load.Ready }
        composeRule.onNode(hasContentDescription("第1集") and watchedTile).assertExists()
        composeRule.onNode(hasContentDescription("第2集") and watchedTile).assertDoesNotExist()

        // Episode 2 plays to its end; episode 3, resolved before that, comes without it.
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session(1), PlayRequest(Mode.HONGGUO, card.id, episodeIndex = 1), startAtSec = 0)
            vm.playback.markEpisodeWatched()
            vm.playback.applyOpenedState(session(2), PlayRequest(Mode.HONGGUO, card.id, episodeIndex = 2), startAtSec = 0)
        }
        assertEquals(listOf(false, !privateMode, false), vm.playback.session!!.episodes.map { it.watched })

        composeRule.runOnIdle { vm.intent(UiIntent.ClosePlayer) }
        // The refreshed server snapshot still knows only about episode 1.
        // Assert after it lands, not in the gap between close and refresh.
        waitFor { vm.playback.session == null && vm.detail?.load?.valueOrNull?.description == "刷新后" }
        assertEquals(!privateMode, progressReceived.get())
        composeRule.onNode(hasContentDescription("第1集") and watchedTile).assertExists()
        val second = composeRule.onNode(hasContentDescription("第2集") and watchedTile)
        if (privateMode) {
            second.assertDoesNotExist()
        } else {
            second.assertExists()
            composeRule.runOnIdle { vm.updateSettings { it.copy(incognito = true) } }
            second.assertDoesNotExist()
            composeRule.onNode(hasContentDescription("第1集") and watchedTile).assertExists()
        }
        assertTrue(vm.detail!!.locallyWatched.isEmpty())
        composeRule.onNode(hasContentDescription("第3集") and watchedTile).assertDoesNotExist()
    }
}
