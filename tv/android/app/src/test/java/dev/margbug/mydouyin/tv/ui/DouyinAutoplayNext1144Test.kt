package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.media3.common.Player
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import kotlinx.serialization.encodeToString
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

/** #1144: on a phone, 自动连播下一集 moves Douyin 推荐 on to the next video at a video's end; off, the video loops. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinAutoplayNext1144Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun video(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", aspect = Aspect.VERTICAL, isVertical = true, durationSec = 15)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/douyin/channels" ->
                    PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(4, ::video))))
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s = PlaySession(
                        "s-${r.id}", Mode.DOUYIN, r.id, streamUrl = core.server.url("/${r.id}.mp4").toString(),
                        isVertical = true, durationSec = 15,
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(s))
                }
                else -> if (url.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun recommendFeed(autoplayNext: Boolean): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" && vm.playback.player != null }
        if (vm.settings.autoplayNext != autoplayNext) {
            compose.runMain { vm.updateSettings { it.copy(autoplayNext = autoplayNext) } }
            core.await { core.requests.any { it.first.method == "PUT" && it.first.requestUrl!!.encodedPath == "/api/v1/settings" } }
            compose.idleMain()
        }
        assertEquals(autoplayNext, vm.settings.autoplayNext)
        return vm
    }

    @Test fun withAutoplayOnAVideoEndPlaysTheNextVideo() {
        val vm = recommendFeed(autoplayNext = true)
        compose.runMain { vm.onPlaybackEnded() }
        core.await { vm.playback.session?.id == "d1" && vm.playback.player != null }
        assertEquals(1, vm.playbackQueue?.index)
        assertEquals(Player.REPEAT_MODE_OFF, vm.playback.player?.repeatMode)
    }

    @Test fun withAutoplayOffAVideoEndLoopsIt() {
        val vm = recommendFeed(autoplayNext = false)
        compose.runMain { vm.onPlaybackEnded() }
        compose.idleMain()
        assertEquals(Player.REPEAT_MODE_ONE, vm.playback.player?.repeatMode)
        assertEquals("d0", vm.playback.session?.id)
        assertEquals(0, vm.playbackQueue?.index)
    }

    /** #1820: 播完暂停 turned on while a video loops stops it at its next end, and wins over 自动连播. */
    @Test fun pauseAtEndStopsALoopingVideoAndDoesNotGoOn() {
        val vm = recommendFeed(autoplayNext = false)
        compose.runMain { vm.onPlaybackEnded() }
        assertEquals(Player.REPEAT_MODE_ONE, vm.playback.player?.repeatMode)
        compose.runMain { vm.updateSettings { it.copy(autoplayNext = true, douyinPauseAtEnd = true) } }
        core.await { vm.playback.player?.repeatMode == Player.REPEAT_MODE_OFF }
        compose.runMain { vm.onPlaybackEnded() }
        compose.idleMain()
        assertEquals(false, vm.playback.player?.playWhenReady)
        assertEquals("d0", vm.playback.session?.id)
        assertEquals(0, vm.playbackQueue?.index)
        compose.runMain { vm.playback.togglePlayPause() }
        assertEquals(true, vm.playback.player?.playWhenReady)
    }
}
