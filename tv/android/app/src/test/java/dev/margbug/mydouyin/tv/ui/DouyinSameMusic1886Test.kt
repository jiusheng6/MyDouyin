package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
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
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #1886: 听抖音 and 更多 open the posts that use a video's music, which play as a feed of their own. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinSameMusic1886Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun card(id: String) = MediaCard(
        Mode.DOUYIN, id, "作品 $id", author = "作者", authorId = "sec", aspect = Aspect.VERTICAL, isVertical = true,
        extra = buildJsonObject { put("musicId", "9"); put("musicTitle", "偶像万万岁"); put("likes", 132_000) },
    )

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when {
                url.encodedPath == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                url.encodedPath == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(when {
                    url.queryParameter("channel") != "music:9" -> FeedPage(items = listOf(card("d0"), card("d1")))
                    url.queryParameter("cursor").isNullOrEmpty() -> FeedPage(
                        hero = MediaCard(Mode.DOUYIN, "music:9", "偶像万万岁", author = "孔舒航", extra = buildJsonObject { put("users", 240_316) }),
                        items = (1..12).map { card("m$it") }, nextCursor = "p2", hasMore = true,
                    )
                    else -> FeedPage(items = (13..16).map { card("m$it") })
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

    private fun open(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val cards = listOf(card("d0"), card("d1"))
        compose.runMain { vm.openCard(cards[0], cards, null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "d0" }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
        return vm
    }

    private fun awaitMusicPage(vm: AppViewModel) {
        core.await { vm.remote == RemoteState.CreatorSheet && (vm.feeds["douyin/music:9"]?.load as? Load.Ready)?.value?.items?.isNotEmpty() == true }
        compose.idleMain()
    }

    @Test fun listeningOffersThePostsOfTheMusicWhichPlayAsAFeed() {
        val vm = open()
        compose.onNodeWithContentDescription("听抖音").performClick()
        compose.waitForIdle()
        compose.saveUiCapture("1886-listen")
        compose.onNodeWithText("查看同音乐作品").performClick()
        awaitMusicPage(vm)
        compose.onNodeWithText("偶像万万岁").assertExists()
        compose.onNodeWithText("孔舒航").assertExists()
        compose.onNodeWithText("24.0万人使用").assertExists()
        compose.saveUiCapture("1886-music-page")

        compose.onNodeWithText("作品 m2").performClick()
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "m2" }
        assertEquals("douyin/music:9", vm.playbackQueue?.feedKey)
        compose.runMain { vm.shortStep(1) }
        core.await { vm.playback.session?.id == "m3" }
        // Near the end of what is loaded the feed reads on.
        repeat(8) { compose.runMain { vm.shortStep(1) } }
        core.await { vm.playbackQueue?.cards?.size == 16 }
    }

    @Test fun moreOpensItAndBackReturnsToTheVideo() {
        val vm = open()
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        compose.saveUiCapture("1886-more")
        compose.onNodeWithText("同音乐作品").performClick()
        awaitMusicPage(vm)
        compose.onNodeWithContentDescription("返回").performClick()
        core.await { vm.remote is RemoteState.ShortFeed && vm.playbackQueue?.current?.id == "d0" }
    }

    @Test
    @Config(qualifiers = "zh-rCN-w1024dp-h768dp-land-xhdpi")
    fun aTabletGetsTheSamePage() {
        val vm = open()
        compose.runMain { vm.openMusic(card("d0")) }
        awaitMusicPage(vm)
        compose.onNodeWithText("孔舒航").assertExists()
        compose.saveUiCapture("1886-music-tablet")
    }
}
