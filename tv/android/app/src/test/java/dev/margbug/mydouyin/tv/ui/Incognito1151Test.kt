package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.HistoryResponse
import dev.margbug.mydouyin.tv.core.INCOGNITO_HISTORY_NOTE
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.ProgressReport
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.player.AudioLaneKind
import dev.margbug.mydouyin.tv.player.AudioLaneQueue
import dev.margbug.mydouyin.tv.player.AudioTrack
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.EmbeddedPhoneShortFeed
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseScreen
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.job
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #1151: 无痕模式 saved in 设置 empties 继续观看 with a note at once, and turned off brings the records back. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class Incognito1151Test {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val incognito = AtomicBoolean(false)
    private val historyReads = AtomicInteger()
    private val records = CopyOnWriteArrayList(listOf(MediaCard(Mode.BILI, "h1", "旧记录", progressSec = 5, durationSec = 100)))
    private val reports = CopyOnWriteArrayList<String>()
    private val plays = CopyOnWriteArrayList<Pair<String, Boolean>>()
    @Volatile private var onPut: () -> Unit = {}
    @Volatile private var failPrivatePut = false
    @Volatile private var onPlay: (String) -> Unit = {}
    @Volatile private var onFeed: () -> Unit = {}
    private enum class EmbeddedEntry { INITIAL, TAB, REFRESH }
    @Volatile private var embedded: EmbeddedEntry? = null
    @Volatile private var feedItems = listOf(MediaCard(Mode.DOUYIN, "fresh"))

    private val series = MediaCard(Mode.BILI, "series", "番剧", totalEpisodes = 2)
    private val episodes = listOf(Episode(0, "e1"), Episode(1, "e2"))
    private val detailStarted = CountDownLatch(1)
    private val finishDetail = CountDownLatch(1)
    @Volatile private var detailFails = false
    private val rejectedSettings = CopyOnWriteArrayList<Int>()
    private val albumClosed = AtomicInteger()
    private val chapterReads = CountDownLatch(2)

    private val oldRefresh = CountDownLatch(1)
    private val newRefresh = CountDownLatch(1)
    private val finishOld = CountDownLatch(1)
    private val finishNew = CountDownLatch(1)
    @Volatile private var gate: CountDownLatch? = null

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when {
                    url.encodedPath == "/api/v1/settings" && request.method == "PUT" -> {
                        val body = request.body.readUtf8()
                        onPut()
                        val privateMode = body.contains("\"incognito\":true")
                        val status = when {
                            body.contains("\"biliSponsorServer\":\"bad\"") -> 400
                            privateMode && failPrivatePut -> 500
                            else -> 200
                        }
                        if (status != 200) {
                            rejectedSettings += status
                            return MockResponse().setResponseCode(status)
                        }
                        incognito.set(privateMode)
                        MockResponse().addHeader("Connection", "close").setBody(body)
                    }
                    url.encodedPath == "/api/v1/play/progress" -> {
                        val report = CoreJson.decodeFromString(ProgressReport.serializer(), request.body.readUtf8())
                        reports += report.id
                        if (!incognito.get()) records += report.card
                        MockResponse().setBody("{}")
                    }
                    url.encodedPath == "/api/v1/modes/bili/detail" -> {
                        detailStarted.countDown()
                        finishDetail.await(15, TimeUnit.SECONDS)
                        if (detailFails) return MockResponse().setResponseCode(503)
                        MockResponse().setBody(CoreJson.encodeToString(Detail(
                            card = series, routes = listOf(Route("main", episodes = episodes)),
                            resumeRouteId = "main", resumeEpisodeIndex = 1, resumePositionSec = 42,
                        )))
                    }
                    url.encodedPath == "/api/v1/modes/fanqie/chapter" -> {
                        val first = url.queryParameter("item") != "next"
                        if (!first) {
                            chapterReads.countDown()
                            finishNew.await(10, TimeUnit.SECONDS)
                        }
                        MockResponse().setBody(CoreJson.encodeToString(ReadChapter(
                            "book", itemId = if (first) "first" else "next",
                            nextId = if (first) "next" else "", paragraphs = listOf("正文"),
                        )))
                    }
                    url.encodedPath == "/api/v1/play/album-session" && request.method == "DELETE" -> {
                        albumClosed.incrementAndGet()
                        MockResponse().setBody("{}")
                    }
                    url.encodedPath == "/api/v1/play" -> {
                        val r = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                        plays += r.id to incognito.get()
                        onPlay(r.id)
                        if (embedded != null) return MockResponse().setBody(CoreJson.encodeToString(PlaySession(
                            "short-${r.id}", r.source, r.id, streamUrl = server.url("/video.mp4").toString(),
                            isVertical = true, resumePositionSec = 12, durationSec = 60,
                        )))
                        if (r.id == series.id) return MockResponse().setBody(CoreJson.encodeToString(PlaySession(
                            "series-session", r.source, r.id, streamUrl = server.url("/video.mp4").toString(),
                            episodes = episodes, currentEpisodeIndex = r.episodeIndex, durationSec = 600,
                        )))
                        if (r.id != "album") return MockResponse().setResponseCode(500)
                        val s = PlaySession("album-session", r.source, r.id, streamUrl = server.url("/a.m4a").toString())
                        MockResponse().setBody(CoreJson.encodeToString(s))
                    }
                    // The core lists nothing while 无痕模式 is on.
                    url.encodedPath == "/api/v1/hub/history" -> {
                        historyReads.incrementAndGet()
                        val items = if (incognito.get()) emptyList() else records.toList()
                        val response = HistoryResponse(items, items.map { it.source }.distinct())
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(response))
                    }
                    url.encodedPath == "/api/v1/modes/tvbox/channels" ->
                        MockResponse().addHeader("Connection", "close").setBody("""{"channels":[{"id":"discover","title":"发现","kind":"shelves"}]}""")
                    url.encodedPath == "/api/v1/modes/tvbox/feed" -> {
                        val response = MockResponse().addHeader("Connection", "close").setBody(
                            (if (incognito.get()) "" else """{"id":"history","title":"继续观看","items":[{"source":"tvbox","id":"cms::42","title":"旧影片","progressSec":300}]},""")
                                .let { """{"shelves":[$it{"id":"home","title":"站点推荐","items":[{"source":"tvbox","id":"cms::2","title":"推荐的影片"}]}]}""" },
                        )
                        when (gate) {
                            oldRefresh -> {
                                oldRefresh.countDown()
                                finishOld.await(5, TimeUnit.SECONDS)
                            }
                            newRefresh -> {
                                newRefresh.countDown()
                                finishNew.await(5, TimeUnit.SECONDS)
                            }
                        }
                        response
                    }
                    url.encodedPath == "/api/v1/modes/douyin/channels" -> {
                        val first = if (embedded == EmbeddedEntry.TAB) """{"id":"other","title":"其他","kind":"grid"},""" else ""
                        val kind = if (embedded != null) "short_feed" else "grid"
                        MockResponse().addHeader("Connection", "close").setBody("""{"channels":[${first}{"id":"recommend","title":"推荐","kind":"$kind"}]}""")
                    }
                    url.encodedPath == "/api/v1/modes/douyin/feed" -> {
                        onFeed()
                        MockResponse().setBody(CoreJson.encodeToString(FeedPage(items = feedItems)))
                    }
                    url.encodedPath == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"modes":{}}""")
                    url.encodedPath == "/api/v1/update" -> MockResponse().addHeader("Connection", "close").setBody("""{"current":"0.3.0","latest":"0.3.0","newer":false}""")
                    url.encodedPath == "/api/v1/companion/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"paired":false,"online":false}""")
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        finishDetail.countDown()
        finishOld.countDown()
        finishNew.countDown()
        server.shutdown()
    }

    private fun readyVm(selectDouyin: Boolean = true): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t", remoteWebUrl = "http://192.168.1.50:43218/")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        if (selectDouyin) vm.selectMode(Mode.DOUYIN)
        return vm
    }

    private fun awaitHistory(vm: AppViewModel, size: Int) = composeRule.waitUntil(60_000) {
        ShadowLooper.idleMainLooper()
        vm.history.valueOrNull?.size == size
    }

    private fun closeVideo(vm: AppViewModel, id: String) {
        vm.intent(UiIntent.PlayLong(live = false))
        vm.playback.applyOpenedState(PlaySession("s-$id", Mode.BILI, id, streamUrl = ""), PlayRequest(Mode.BILI, id))
        vm.intent(UiIntent.ClosePlayer)
    }

    private fun album(id: String) = AudioLaneQueue(
        AudioLaneKind.ALBUM, listOf(AudioTrack(PlayRequest(Mode.XIMALAYA, id), id)), 0,
    )

    /** Hold the previous settings PUT and the series lookup independently. */
    private fun startPrivateSeries(badServer: Boolean = false): AppViewModel {
        val vm = readyVm()
        onPut = {
            oldRefresh.countDown()
            finishOld.await(15, TimeUnit.SECONDS)
        }
        composeRule.runMain {
            if (badServer) vm.saveBiliSponsorServer("bad")
            else vm.updateSettings { it.copy(danmakuBlock = listOf("剧透")) }
        }
        composeRule.awaitMain { oldRefresh.count == 0L }
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = true) }
            vm.openCardForPhone(series)
        }
        composeRule.awaitMain { detailStarted.count == 0L }
        assertTrue(vm.settings.incognito && !incognito.get())
        return vm
    }

    private fun assertSeriesAborted(vm: AppViewModel) {
        finishDetail.countDown()
        // A stale click must release the empty player, not leave a spinner or open a session.
        composeRule.awaitMain { vm.remote !is RemoteState.LongPlayer || vm.playback.session != null }
        if (vm.playback.session != null) composeRule.runMain { vm.intent(UiIntent.ClosePlayer) }
        assertNoPlaybackOrHistory(vm)
    }

    private fun assertNoPlaybackOrHistory(vm: AppViewModel) {
        composeRule.awaitMain { vm.playback.lastReport?.isCompleted != false }
        assertTrue("plays=$plays reports=$reports records=${records.map { it.id }}", plays.isEmpty())
        assertTrue(reports.isEmpty())
        assertEquals(listOf("h1"), records.map { it.id })
        // Re-open the client against the same store, independent of the first VM's cached history.
        if (vm.settings.incognito) composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        awaitHistory(vm, 1)
        val restarted = readyVm()
        composeRule.runMain { restarted.showPage(Page.HISTORY) }
        awaitHistory(restarted, 1)
        assertEquals("h1", restarted.history.valueOrNull!!.single().id)
    }

    @Test
    fun delayedSeriesDoesNotResumeAfterPrivatePutFails() {
        failPrivatePut = true
        val vm = startPrivateSeries()
        finishOld.countDown()
        awaitHistory(vm, 1)
        assertEquals(listOf(500), rejectedSettings.toList())
        assertSeriesAborted(vm)
    }

    @Test
    fun laterSettingsSuccessCannotReviveAClickWhosePrivatePutFailed() {
        failPrivatePut = true
        val vm = startPrivateSeries()
        onPut = { if (rejectedSettings.isNotEmpty()) failPrivatePut = false }
        composeRule.runMain { vm.updateSettings { it.copy(danmakuBlock = emptyList()) } }
        finishOld.countDown()
        composeRule.awaitMain { incognito.get() }
        assertEquals(listOf(500), rejectedSettings.toList())
        assertSeriesAborted(vm)
    }

    @Test
    fun failedDetailCannotFallBackAfterBothSettingsPutsAreRejected() {
        detailFails = true
        val vm = startPrivateSeries(badServer = true)
        finishOld.countDown()
        awaitHistory(vm, 1)
        assertEquals(listOf(400, 400), rejectedSettings.toList())
        assertSeriesAborted(vm)
    }

    @Test
    fun quickExitBeforeSeriesDetailReturnsDiscardsTheClick() {
        val vm = startPrivateSeries()
        composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        finishOld.countDown()
        awaitHistory(vm, 1)
        assertSeriesAborted(vm)
    }

    @Test
    fun switchingOffAndBackOnInvalidatesEvenTheSamePrivateMode() {
        detailFails = true
        val vm = startPrivateSeries()
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = false) }
            vm.updateSettings { it.copy(incognito = true) }
        }
        finishOld.countDown()
        composeRule.awaitMain { incognito.get() }
        assertSeriesAborted(vm)
    }

    @Test
    fun confirmedPrivateClickStillResumesAfterAnUnrelatedEdit() {
        val vm = startPrivateSeries()
        composeRule.runMain { vm.updateSettings { it.copy(danmakuBlock = emptyList()) } }
        finishDetail.countDown()
        finishOld.countDown()
        composeRule.awaitMain { vm.playback.session != null }
        assertEquals(listOf(series.id to true), plays.toList())
        assertEquals(1, vm.playback.session!!.currentEpisodeIndex)
        assertEquals(42_000L, vm.playback.positionMs())
        composeRule.runMain { vm.intent(UiIntent.ClosePlayer) }
        assertTrue(reports.isEmpty())
    }

    @Test
    fun embeddedFirstPageAfterRollbackCannotAutoplay() = checkEmbedded(EmbeddedEntry.INITIAL)

    @Test
    fun embeddedTabAfterRollbackCannotAutoplay() = checkEmbedded(EmbeddedEntry.TAB)

    @Test
    fun embeddedPullRefreshAfterRollbackCannotAutoplay() = checkEmbedded(EmbeddedEntry.REFRESH)

    @Test
    fun embeddedPageAfterQuickExitCannotAutoplay() = checkEmbedded(EmbeddedEntry.TAB, exit = true)

    @Test
    fun switchingOffAndBackOnRequiresANewRequestEvenForTheSameFirstCard() {
        val vm = startEmbedded(EmbeddedEntry.TAB, badServer = false)
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = false) }
            vm.updateSettings { it.copy(incognito = true) }
        }
        finishOld.countDown()
        composeRule.awaitMain { incognito.get() }
        finishNew.countDown()
        composeRule.awaitMain { vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        composeRule.onNodeWithText("点击重新加载").performClick()
        composeRule.awaitMain { vm.playback.session?.id == "fresh" }
        assertEquals(listOf("fresh" to true), plays.toList())
        composeRule.runMain { vm.showPage(Page.HISTORY) }
        composeRule.awaitMain { vm.embeddedFeedKey == null }
        assertTrue(reports.isEmpty())
    }

    @Test
    fun embeddedPageWaitsForConfirmationAndPlaysOnlyInPrivate() {
        val vm = startEmbedded(EmbeddedEntry.INITIAL, badServer = false)
        finishNew.countDown()
        composeRule.awaitMain { vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        assertEquals(null, vm.embeddedFeedKey)
        assertTrue(plays.isEmpty())
        finishOld.countDown()
        composeRule.awaitMain { vm.playback.session?.id == "fresh" }
        assertEquals(listOf("fresh" to true), plays.toList())
        composeRule.runMain { vm.showPage(Page.HISTORY) }
        composeRule.awaitMain { vm.embeddedFeedKey == null }
        assertTrue(reports.isEmpty())
        assertEquals(listOf("h1"), records.map { it.id })
    }

    @Test
    fun warmPoolCannotFetchAnotherSessionForAPrivateQueueAfterExit() {
        val vm = startEmbedded(EmbeddedEntry.INITIAL, badServer = false)
        feedItems = feedItems + MediaCard(Mode.DOUYIN, "next")
        finishOld.countDown()
        finishNew.countDown()
        composeRule.awaitMain { plays.size >= 2 && vm.playback.session?.id == "fresh" }
        val next = vm.playback.request!!.copy(id = "next")
        composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        awaitHistory(vm, 1)
        val warm = composeRule.runMain { vm.viewModelScope.async { vm.sharedPrefetch(next) } }
        composeRule.awaitMain { warm.isCompleted }
        assertFalse(warm.isCancelled)
        assertEquals(listOf("fresh" to true, "next" to true), plays.sortedBy { it.first })
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = true) }
            vm.showPage(Page.HISTORY)
        }
        composeRule.awaitMain { vm.embeddedFeedKey == null && incognito.get() }
        assertTrue(reports.isEmpty())
    }

    /** Drive the real list -> LaunchedEffect -> dispose path, with the settings PUT and list gated independently. */
    private fun startEmbedded(entry: EmbeddedEntry, badServer: Boolean): AppViewModel {
        embedded = entry
        val items = feedItems
        feedItems = emptyList()
        val vm = readyVm(selectDouyin = entry != EmbeddedEntry.INITIAL)
        val key = vm.feedKey(Mode.DOUYIN, "recommend")
        vm.setTouchRouting(true)
        if (entry != EmbeddedEntry.INITIAL) composeRule.awaitMain {
            vm.channelId?.let { vm.feeds[vm.feedKey(Mode.DOUYIN, it)]?.load is Load.Ready } == true
        }
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                if (vm.page == Page.FEED) PhoneBrowseScreen(vm) { mode, cards -> EmbeddedPhoneShortFeed(vm, mode, cards) }
            }
        }
        onPut = {
            oldRefresh.countDown()
            finishOld.await(15, TimeUnit.SECONDS)
        }
        composeRule.runMain {
            if (badServer) vm.saveBiliSponsorServer("bad")
            else vm.updateSettings { it.copy(danmakuBlock = listOf("剧透")) }
        }
        composeRule.awaitMain { oldRefresh.count == 0L }
        feedItems = items
        onFeed = {
            newRefresh.countDown()
            finishNew.await(15, TimeUnit.SECONDS)
        }
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = true) }
            when (entry) {
                EmbeddedEntry.INITIAL -> vm.selectMode(Mode.DOUYIN)
                EmbeddedEntry.TAB -> vm.selectChannel(vm.channels.valueOrNull!!.last())
                EmbeddedEntry.REFRESH -> vm.refreshEmbeddedShortFeed(key)
            }
        }
        composeRule.awaitMain { newRefresh.count == 0L }
        assertTrue(vm.settings.incognito && !incognito.get())
        return vm
    }

    private fun checkEmbedded(entry: EmbeddedEntry, exit: Boolean = false) {
        val vm = startEmbedded(entry, badServer = !exit)
        val key = vm.feedKey(Mode.DOUYIN, "recommend")
        finishOld.countDown()
        if (exit) {
            composeRule.awaitMain { incognito.get() }
            composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        }
        awaitHistory(vm, 1)
        assertFalse(vm.settings.incognito || incognito.get())
        assertEquals(if (exit) emptyList() else listOf(400, 400), rejectedSettings.toList())
        finishNew.countDown()
        composeRule.awaitMain { vm.feeds[key]?.load?.valueOrNull?.items?.firstOrNull()?.id == "fresh" }
        composeRule.onNodeWithText("点击重新加载").assertExists()
        assertEquals(null, vm.embeddedFeedKey)
        composeRule.runMain { vm.showPage(Page.HISTORY) }
        composeRule.idleMain()
        assertNoPlaybackOrHistory(vm)
    }

    @Test
    fun delayedRecommendationCannotStartAfterSwitchingAwayAndBack() {
        val vm = readyVm()
        composeRule.awaitMain { vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        composeRule.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(PlaySession("old", Mode.DOUYIN, "old", streamUrl = ""), PlayRequest(Mode.DOUYIN, "old"))
        }
        onFeed = {
            oldRefresh.countDown()
            finishOld.await(10, TimeUnit.SECONDS)
        }
        val scope = vm.viewModelScope.coroutineContext.job
        val before = scope.children.toSet()
        composeRule.runMain { vm.refreshDouyinRecommend() }
        composeRule.awaitMain { oldRefresh.count == 0L }
        val lookup = scope.children.single { it !in before }
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = true) }
            vm.updateSettings { it.copy(incognito = false) }
        }
        awaitHistory(vm, 1)
        finishOld.countDown()
        composeRule.awaitMain { lookup.isCompleted }
        assertFalse(lookup.isCancelled)
        assertEquals("old", vm.playback.session?.id)
        assertTrue(plays.isEmpty() && reports.isEmpty())
    }

    @Test
    fun delayedAudioSessionIsReleasedInsteadOfStartingInAnotherMode() {
        val vm = readyVm()
        onPlay = {
            oldRefresh.countDown()
            finishOld.await(10, TimeUnit.SECONDS)
        }
        composeRule.runMain { vm.audio.start(album("album")) }
        composeRule.awaitMain { oldRefresh.count == 0L }
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        composeRule.awaitMain { incognito.get() }
        finishOld.countDown()
        composeRule.awaitMain { vm.audio.error != null || vm.audio.session != null }
        assertTrue(vm.audio.session == null && !vm.audio.isPlaying)
        composeRule.runMain { vm.audio.stop() }
        composeRule.awaitMain { albumClosed.get() == 1 }
        assertTrue(reports.isEmpty())
    }

    @Test
    fun delayedNextChapterDoesNotAdvanceTheReaderOrStartAudioAfterASwitch() {
        checkDelayedChapter(native = false)
    }

    @Test
    fun delayedNativeNarrationCannotAdvanceAfterASwitch() {
        checkDelayedChapter(native = true)
    }

    private fun checkDelayedChapter(native: Boolean) {
        val vm = readyVm()
        composeRule.runMain { vm.openReader(MediaCard(Mode.FANQIE, "book")) }
        composeRule.awaitMain { vm.reader?.chapter?.valueOrNull?.itemId == "first" }
        composeRule.runMain {
            if (native) vm.continueNativeNarration(vm.playbackPrivacy())
            else AppViewModel::class.java.getDeclaredMethod("onReaderAudioChapterFinished").apply {
                isAccessible = true
                invoke(vm)
            }
        }
        // Both the prefetch and the automatic chapter turn are still in flight.
        composeRule.awaitMain { chapterReads.count == 0L }
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        composeRule.awaitMain { incognito.get() }
        finishNew.countDown()
        composeRule.awaitMain { vm.reader?.chapter is Load.Ready }
        assertEquals("first", vm.reader!!.chapter.valueOrNull!!.itemId)
        assertFalse(vm.readerAudio.active)
    }

    @Test
    fun delayedEarlierPutCannotExposeHistoryOrRecordPrivatePlayback() {
        val vm = readyVm()
        composeRule.runMain {
            vm.showPage(Page.HISTORY)
            vm.audio.start(album("album"))
        }
        composeRule.awaitMain { vm.history.valueOrNull?.size == 1 && vm.audio.session != null }
        val reads = historyReads.get()
        onPut = {
            oldRefresh.countDown()
            finishOld.await(10, TimeUnit.SECONDS)
        }
        composeRule.runMain { vm.updateSettings { it.copy(danmakuBlock = listOf("剧透")) } }
        composeRule.awaitMain { oldRefresh.count == 0L }
        val scope = vm.viewModelScope.coroutineContext.job
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        val before = scope.children.toSet()
        composeRule.runMain {
            vm.showPage(Page.HISTORY)
            vm.filterHistory(Mode.BILI)
            vm.audio.stop()
            closeVideo(vm, "private")
        }
        val readsAndFlushes = scope.children.filterNot { it in before }.toList()
        composeRule.awaitMain { readsAndFlushes.all { it.isCompleted } }
        assertTrue(vm.settings.incognito)
        assertFalse(incognito.get())
        assertEquals(reads, historyReads.get())
        assertTrue(vm.history.valueOrNull!!.isEmpty() && vm.filteredHistory.valueOrNull!!.isEmpty())
        assertTrue(vm.historyModes.isEmpty())
        assertTrue(reports.toString(), reports.isEmpty())

        // /play itself can change Hongguo resume state. It must reach the core only after the PUT.
        composeRule.runMain { vm.play(PlayRequest(Mode.HONGGUO, "drama"), live = false) }
        finishOld.countDown()
        composeRule.awaitMain { plays.size == 2 && vm.remote !is RemoteState.LongPlayer }
        assertEquals("drama" to true, plays.last())
        composeRule.runMain {
            closeVideo(vm, "still-private")
            vm.updateSettings { it.copy(incognito = false) }
        }
        composeRule.awaitMain { vm.history.valueOrNull?.size == 1 && vm.filteredHistory.valueOrNull?.size == 1 }
        assertEquals("h1", vm.history.valueOrNull!!.single().id)
        assertTrue(reports.toString(), reports.isEmpty())
        composeRule.runMain { closeVideo(vm, "public") }
        composeRule.awaitMain { vm.history.valueOrNull?.size == 2 }
        assertEquals(listOf("public"), reports.toList())
    }

    @Test
    fun failedPrivatePutNeverReplaysTheWaitingRequestInPublic() {
        val vm = readyVm()
        failPrivatePut = true
        composeRule.runMain {
            vm.updateSettings { it.copy(incognito = true) }
            vm.play(PlayRequest(Mode.HONGGUO, "private"), live = false)
        }
        composeRule.awaitMain { !vm.settings.incognito && vm.remote !is RemoteState.LongPlayer }
        assertTrue(plays.toString(), plays.isEmpty())
        awaitHistory(vm, 1)
    }

    @Test
    fun rapidExitDoesNotSendPrivateAudioOrFlushUntilTheCoreCatchesUp() {
        val vm = readyVm()
        onPut = {
            oldRefresh.countDown()
            finishOld.await(10, TimeUnit.SECONDS)
        }
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        composeRule.awaitMain { oldRefresh.count == 0L }
        composeRule.runMain {
            vm.audio.start(album("private"))
            vm.updateSettings { it.copy(incognito = false) }
            closeVideo(vm, "closing")
            vm.showPage(Page.HISTORY)
        }
        finishOld.countDown()
        composeRule.awaitMain { !vm.audio.buffering && vm.history.valueOrNull?.isNotEmpty() == true }
        assertTrue(plays.toString(), plays.isEmpty())
        assertTrue(reports.toString(), reports.isEmpty())
        assertEquals("h1", vm.history.valueOrNull!!.single().id)
        composeRule.runMain { vm.audio.stop() }
    }

    @Test
    fun queuedReportIsDiscardedEvenIfItsPredecessorFinishesAfterExit() {
        val vm = readyVm()
        val predecessor = Job()
        vm.playback.javaClass.getDeclaredField("lastReport").apply {
            isAccessible = true
            set(vm.playback, predecessor)
        }
        composeRule.runMain { closeVideo(vm, "queued") }
        val queued = checkNotNull(vm.playback.lastReport)
        assertTrue(queued !== predecessor && !queued.isCompleted)
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        composeRule.awaitMain { incognito.get() }
        composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        awaitHistory(vm, 1)
        predecessor.complete()
        composeRule.awaitMain { queued.isCompleted }
        assertTrue(reports.toString(), reports.isEmpty())
    }

    @Test
    fun successfulLocalT3RetrySurvivesANewerSettingsWrite() {
        val vm = readyVm()
        var retries = 0
        onPut = {
            oldRefresh.countDown()
            finishOld.await(5, TimeUnit.SECONDS)
        }
        composeRule.runMain { vm.enableLocalT3 { retries++ } }
        composeRule.awaitMain { oldRefresh.count == 0L }
        composeRule.runMain { vm.updateSettings { it.copy(danmakuBlock = listOf("剧透")) } }
        finishOld.countDown()
        composeRule.awaitMain { retries == 1 }
        assertTrue(vm.settings.tvboxLocalT3)
        assertEquals(listOf("剧透"), vm.settings.danmakuBlock)
    }

    @Test
    fun lateHttpErrorDoesNotFailTheNextAudioTrack() {
        val vm = readyVm()
        onPlay = { id ->
            if (id == "B") finishOld.await(10, TimeUnit.SECONDS) else finishNew.await(10, TimeUnit.SECONDS)
        }
        val scope = vm.viewModelScope.coroutineContext.job
        val before = scope.children.toSet()
        composeRule.runMain { vm.audio.start(album("B")) }
        composeRule.awaitMain { plays.size == 1 }
        val old = scope.children.filterNot { it in before }.toList()
        assertTrue(old.isNotEmpty())
        composeRule.runMain { vm.audio.start(album("C")) }
        composeRule.awaitMain { plays.size == 2 }
        finishOld.countDown()
        composeRule.awaitMain { old.all { it.isCompleted } }
        assertTrue(vm.audio.buffering && vm.audio.error == null)
        finishNew.countDown()
        composeRule.awaitMain { !vm.audio.buffering && vm.audio.error != null }
        composeRule.runMain { vm.audio.stop() }
    }

    @Test
    fun oldDiscoveryCannotCompleteANewerPrivateRefresh() {
        val vm = readyVm()
        val key = vm.feedKey(Mode.TVBOX, "discover")
        composeRule.runMain { vm.selectMode(Mode.TVBOX) }
        composeRule.awaitMain { vm.feeds[key]?.load?.valueOrNull?.shelves?.isNotEmpty() == true }
        val scope = vm.viewModelScope.coroutineContext.job
        val before = scope.children.toSet()
        gate = oldRefresh
        composeRule.runMain { vm.reloadFeed() }
        composeRule.awaitMain { oldRefresh.count == 0L }
        val oldJobs = scope.children.filterNot { it in before }.toList()
        assertTrue(oldJobs.isNotEmpty())
        gate = null
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        composeRule.awaitMain { vm.feeds[key]?.load?.valueOrNull?.shelves?.none { it.id == "history" } == true }
        gate = newRefresh
        composeRule.runMain { vm.reloadFeed() }
        composeRule.awaitMain { newRefresh.count == 0L }
        finishOld.countDown()
        composeRule.awaitMain { oldJobs.all { it.isCompleted } }
        assertTrue(vm.feeds.getValue(key).refreshing)
        assertTrue(vm.feeds.getValue(key).load.valueOrNull!!.shelves.none { it.id == "history" })
        finishNew.countDown()
        composeRule.awaitMain { !vm.feeds.getValue(key).refreshing }
        assertTrue(vm.feeds.getValue(key).load.valueOrNull!!.shelves.none { it.id == "history" })
    }

    @Test
    fun changingIncognitoRefreshesCachedTvBoxDiscovery() {
        val vm = readyVm()
        val key = vm.feedKey(Mode.TVBOX, "discover")
        fun awaitDiscovery(privateMode: Boolean) = composeRule.awaitMain {
            val page = vm.feeds[key]?.load?.valueOrNull ?: return@awaitMain false
            val history = page.shelves.firstOrNull { it.id == "history" }
            if (privateMode) history == null else history?.items?.singleOrNull()?.title == "旧影片"
        }
        composeRule.runMain { vm.selectMode(Mode.TVBOX) }
        awaitDiscovery(false)
        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        awaitDiscovery(true)
        composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        awaitDiscovery(false)
    }

    @Test
    fun incognitoHidesContinueWatchingWithANoteAndTurningItOffBringsItBack() {
        val vm = readyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        composeRule.runMain {
            vm.showPage(Page.HISTORY)
            vm.intent(UiIntent.EnterContent)
        }
        awaitHistory(vm, 1)
        composeRule.onNodeWithText("旧记录").assertExists()

        composeRule.runMain { vm.updateSettings { it.copy(incognito = true) } }
        awaitHistory(vm, 0)
        composeRule.idleMain()
        composeRule.onNodeWithText(INCOGNITO_HISTORY_NOTE).assertExists()
        assertTrue(vm.settings.incognito)

        composeRule.runMain { vm.updateSettings { it.copy(incognito = false) } }
        awaitHistory(vm, 1)
        composeRule.idleMain()
        composeRule.onNodeWithText("旧记录").assertExists()
    }

    /** MyTV's 发现 was loaded before the switch: it drops its 继续观看 without being opened again, and gets it back. */
    @Test
    fun incognitoTakesContinueWatchingOutOfTheLoadedDiscoverPage() {
        val vm = readyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        fun discoverShows(watched: Boolean) {
            composeRule.waitUntil(3_000) {
                ShadowLooper.idleMainLooper()
                vm.feeds["tvbox/discover"]?.load?.valueOrNull?.shelves?.any { it.id == "history" } == watched
            }
            composeRule.runMain { vm.showPage(Page.FEED) }
            composeRule.idleMain()
            composeRule.onAllNodesWithText("推荐的影片").onFirst().assertExists()
            composeRule.onAllNodesWithText("旧影片").run { if (watched) onFirst().assertExists() else assertCountEquals(0) }
        }
        composeRule.runMain { vm.selectMode(Mode.TVBOX) }
        discoverShows(watched = true)
        listOf(true, false).forEach { on ->
            composeRule.runMain {
                vm.showPage(Page.SETTINGS)
                vm.updateSettings { it.copy(incognito = on) }
            }
            discoverShows(watched = !on)
        }
    }
}
