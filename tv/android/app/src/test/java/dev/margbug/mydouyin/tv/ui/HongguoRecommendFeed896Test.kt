package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.media3.common.Player
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.DramaInfo
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_MS
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_NEIGHBOR_TAG
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * #896: Hongguo's 推荐 feed (iOS `.dramaRecommend`) swipes from drama to drama with the slide, every drama
 * having many episodes; its bar's 选集(n) opens the drama on its own (iOS `.dramaBinge`), where swipes step the
 * episodes, and back lands on the feed at the same drama.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoRecommendFeed896Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private val cards = List(4) {
        MediaCard(Mode.HONGGUO, "h$it", "短剧$it", aspect = Aspect.VERTICAL, isVertical = true, totalEpisodes = 3)
    }

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" && req.method == "POST" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(drama(r.id, r.episodeIndex)))
                }
                path == "/api/v1/modes/hongguo/channels" ->
                    PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""")
                path == "/api/v1/settings" && req.method == "PUT" -> PhoneTestCore.json(body)
                path == "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = cards)))
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun drama(id: String, episode: Int) = PlaySession(
        sessionId = "s-$id-$episode", source = Mode.HONGGUO, id = id, title = "短剧 $id",
        streamUrl = core.server.url("/$id-$episode.mp4").toString(), isVertical = true, durationSec = 60,
        episodes = List(3) { Episode(index = it, id = "$id-ep$it", title = "第${it + 1}集") },
        currentEpisodeIndex = episode,
    )

    private fun recommendFeed(): AppViewModel {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == "h0" }
        assertEquals("hongguo/recommend", vm.embeddedFeedKey)
        return vm
    }

    private fun plays(id: String) =
        core.requests.count { it.first.requestUrl!!.encodedPath == "/api/v1/play" && it.second.contains("\"id\":\"$id\"") }

    private fun feedLoads() = core.paths().count { it == "/api/v1/modes/hongguo/feed" }

    private fun neighbors() = compose.onAllNodesWithTag(SHORT_SLIDE_NEIGHBOR_TAG).fetchSemanticsNodes().size

    private fun swipe(up: Boolean) = compose.onRoot().performTouchInput {
        val (from, to) = if (up) 0.7f to 0.3f else 0.3f to 0.7f
        swipe(Offset(centerX, height * from), Offset(centerX, height * to), durationMillis = 200)
    }

    private fun episode(vm: AppViewModel) = vm.playback.session?.currentEpisodeIndex

    private fun autoplay(vm: AppViewModel, on: Boolean) {
        compose.runMain { vm.updateHongguoAutoplayNext(on) }
        compose.idleMain()
    }

    @Test fun withAutoplayOnTheFeedPlaysTheNextEpisodeThenTheNextDrama() {
        val vm = recommendFeed()
        assertTrue("红果's 自动连播 is on by default", vm.hongguoAutoplayNext)
        core.await { vm.playback.player != null }

        compose.runMain { vm.onPlaybackEnded() }
        core.await { episode(vm) == 1 && vm.playback.player != null }
        assertEquals("the same drama plays on (#1144)", "h0", vm.playback.session?.id)
        assertEquals(0, vm.playbackQueue?.index)
        assertEquals(Player.REPEAT_MODE_OFF, vm.playback.player?.repeatMode)

        compose.runMain { vm.playEpisode(2) }
        core.await { episode(vm) == 2 }
        compose.runMain { vm.onPlaybackEnded() }
        core.await { vm.playback.session?.id == "h1" }
        assertEquals("after its last episode the feed goes on to the next drama", 1, vm.playbackQueue?.index)
        assertEquals("hongguo/recommend", vm.embeddedFeedKey)
    }

    @Test fun recommendFeedSwipesFromDramaToDramaWithTheSlideAndLoopsEachOne() {
        val vm = recommendFeed()
        // The next drama warms before the swipe, and the warm pool and the prefetch share its one /play.
        core.await { plays("h1") == 1 }

        compose.mainClock.autoAdvance = false
        swipe(up = true)
        compose.mainClock.advanceTimeByFrame()
        assertEquals("a swipe up steps to the next drama, not to episode 2", 1, vm.playbackQueue?.index)
        compose.mainClock.advanceTimeBy(SHORT_SLIDE_MS / 3L)
        assertTrue("the next drama slides in with the finger", neighbors() > 0)
        compose.mainClock.advanceTimeBy(SHORT_SLIDE_MS * 2L)
        compose.mainClock.autoAdvance = true
        core.await { vm.playback.session?.id == "h1" }
        assertEquals(0, episode(vm))
        assertEquals(1, plays("h1"))

        swipe(up = false)
        core.await { vm.playback.session?.id == "h0" }
        assertEquals("a swipe down goes back a drama", 0, vm.playbackQueue?.index)
        assertNotEquals("已经是第一集", vm.toast?.message)

        val loads = feedLoads()
        swipe(up = false)
        core.await { feedLoads() > loads }
        assertEquals("a swipe down on the first drama reloads the feed", 0, vm.playbackQueue?.index)

        // With 自动连播 off a drama's end loops in the feed (iOS `playbackEnded`): no episode 2, no next drama.
        core.await { vm.playback.player != null }
        autoplay(vm, false)
        compose.runMain { vm.onPlaybackEnded() }
        compose.idleMain()
        assertEquals(Player.REPEAT_MODE_ONE, vm.playback.player?.repeatMode)
        assertEquals("h0", vm.playback.session?.id)
        assertEquals(0, episode(vm))
        assertEquals(0, vm.playbackQueue?.index)
    }

    @Test fun dramaBarOpensTheDramaAloneWhereSwipesStepEpisodesAndBackReturnsToTheFeed() {
        val vm = recommendFeed()
        compose.runMain { vm.stepShortFeed(1) }
        core.await { vm.playback.session?.id == "h1" && vm.playback.player != null }
        val playing = vm.playback.session?.sessionId

        // Even after the drama looped once in the feed, opening binge clears REPEAT_MODE_ONE so episode end advances.
        autoplay(vm, false)
        compose.runMain { vm.onPlaybackEnded() }
        compose.idleMain()
        assertEquals(Player.REPEAT_MODE_ONE, vm.playback.player?.repeatMode)
        autoplay(vm, true)

        compose.onNodeWithText("选集(3)").performClick()
        core.await { vm.remote is RemoteState.ShortFeed }
        assertEquals("the drama keeps playing as it opens on its own", playing, vm.playback.session?.sessionId)
        assertEquals(Player.REPEAT_MODE_OFF, vm.playback.player?.repeatMode)
        compose.onNodeWithText("第 1 / 3 集").assertExists()

        swipe(up = true)
        core.await { episode(vm) == 1 }
        assertEquals("h1", vm.playback.session?.id)
        compose.onNodeWithText("第 2 / 3 集").assertExists()

        swipe(up = false)
        core.await { episode(vm) == 0 }
        assertEquals("h1", vm.playback.session?.id)

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.Browse && vm.playbackQueue?.feedKey == "hongguo/recommend" && vm.playback.session?.id == "h1" }
        assertEquals("back lands on the feed at the same drama", 1, vm.playbackQueue?.index)
    }

    @Test fun anEpisodePickedInTheFeedOpensTheDramaAloneAtThatEpisode() {
        val vm = recommendFeed()
        compose.onNodeWithContentDescription("选集").performClick()
        compose.onNodeWithContentDescription("第3集").performClick()
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "h0" && episode(vm) == 2 }
        compose.onNodeWithText("第 3 / 3 集").assertExists()

        swipe(up = false)
        core.await { episode(vm) == 1 }

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.Browse && vm.playbackQueue?.feedKey == "hongguo/recommend" && vm.playback.session?.id == "h0" }
        assertEquals(0, vm.playbackQueue?.index)
    }

    @Test fun backFromTheDramaAlonePlaysOnAtTheEpisodeItWasLeftAt() {
        val vm = recommendFeed()
        compose.runMain { vm.stepShortFeed(1) }
        core.await { vm.playback.session?.id == "h1" && vm.playback.player != null }
        compose.runMain { vm.openDramaBinge() }
        compose.runMain { vm.onPlaybackEnded() }
        core.await { episode(vm) == 1 && vm.playback.player != null }
        compose.runMain { vm.onPlaybackEnded() }
        core.await { episode(vm) == 2 }

        val before = plays("h1")
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.Browse && vm.playbackQueue?.feedKey == "hongguo/recommend" && plays("h1") > before && vm.playback.session?.id == "h1" }
        assertEquals("the feed goes on at episode 3, not from the first (#1654)", 2, episode(vm))
        assertEquals(1, vm.playbackQueue?.index)
        assertEquals("the next drama still starts at its first episode", 0, vm.playbackQueue?.cards?.get(2)?.episode)
    }

    /** #2031: 看完整 opens the drama's own page, and back from it the feed plays on where it was. */
    @Test fun 看完整OpensTheDramaAndBackFindsTheFeedAsLeft() {
        val feed = core.route
        core.route = { req, body ->
            if (!req.requestUrl!!.encodedPath.endsWith("/hongguo/detail")) feed(req, body)
            else PhoneTestCore.json(CoreJson.encodeToString(Detail(card = cards[1], routes = listOf(Route("r", "选集", List(3) { Episode(it, "h1-ep$it", "第${it + 1}集") })))))
        }
        val vm = recommendFeed()
        compose.runMain { vm.stepShortFeed(1) }
        core.await { vm.playback.session?.id == "h1" && vm.playback.player != null }
        compose.saveUiCapture("2031-android-feed")
        compose.runMain { vm.phoneOverlay.updateAppearance { it.copy(captionShown = false) } }
        compose.idleMain()
        val loads = feedLoads()
        // Still there with 隐藏作者与标题 on.
        compose.onNodeWithText("看完整 · 共 3 集", substring = true).performClick()
        core.await { vm.remote == RemoteState.DetailSheet && vm.detail?.card?.id == "h1" }
        compose.idleMain()
        compose.saveUiCapture("2031-android-detail")

        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.Browse && vm.playbackQueue?.feedKey == "hongguo/recommend" && vm.playback.session?.id == "h1" }
        assertEquals("the same place in the same list", 1, vm.playbackQueue?.index)
        assertEquals(loads, feedLoads())
        swipe(up = true)
        core.await { vm.playback.session?.id == "h2" }

        // On its own the drama has 选集 and is being watched whole already.
        compose.runMain { vm.openDramaBinge() }
        compose.idleMain()
        compose.onNodeWithText("看完整", substring = true).assertDoesNotExist()
    }

    /** #1825: a plugin's short drama gets 红果's player: its episodes arrive after it starts, and no 评论 where it has none. */
    @Test fun aPluginsDramaPlaysAsAHongguoOneDoes() {
        val box = Mode.of("shortbox")
        val card = MediaCard(box, "d1", "插件短剧", extra = buildJsonObject { put("contentKind", "short_drama"); put("token", "t0"); put("episodeId", "e0") })
        val hongguo = core.route
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" && req.method == "POST" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s = drama("d1", r.episodeIndex).copy(source = box, drama = DramaInfo())
                    PhoneTestCore.json(CoreJson.encodeToString(if (r.episodeId.isEmpty()) s.copy(episodes = emptyList()) else s))
                }
                path == "/api/v1/modes/shortbox/channels" -> PhoneTestCore.json("""{"channels":[{"id":"short","title":"短剧","kind":"short_feed"}]}""")
                path == "/api/v1/modes/shortbox/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = listOf(card))))
                path == "/api/v1/modes/shortbox/detail" -> PhoneTestCore.json(CoreJson.encodeToString(Detail(routes = listOf(Route("auto", episodes = List(3) {
                    Episode(index = it, id = "t$it|e$it", title = "第${it + 1}集", extra = buildJsonObject { put("episodeId", "e$it") })
                })))))
                else -> hongguo(req, body)
            }
        }
        val vm = core.readyVm(box).also { vms += it }
        core.setState(vm, "modes", listOf(ModeInfo(box, isPlugin = true, capabilities = listOf("short_drama", "danmaku"))))
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.episodes?.size == 3 }

        compose.onNodeWithText("倍速").assertExists()
        assertEquals("no 评论 on a site without them", 0, compose.onAllNodesWithContentDescription("评论").fetchSemanticsNodes().size)
        compose.onNodeWithContentDescription("选集").performClick()
        compose.onNodeWithContentDescription("第3集").performClick()
        core.await { vm.remote is RemoteState.ShortFeed && episode(vm) == 2 }
        compose.onNodeWithText("第 3 / 3 集").assertExists()
        assertEquals(PhoneCardRoute.SHORT_FEED, phoneCardRouteFor(card, vm.modeInfo(box)))
        assertEquals("a plugin's film stays in the long player", PhoneCardRoute.LONG_PLAYER, phoneCardRouteFor(MediaCard(Mode.DONGPIAN, "m1")))
    }
}
