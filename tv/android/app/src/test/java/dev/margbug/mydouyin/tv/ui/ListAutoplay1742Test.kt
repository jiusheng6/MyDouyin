package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** B 站 and YouTube go on to the next video of the list at the end of one, on the TV and on a phone (#1742). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class ListAutoplay1742Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun cards(source: Mode, n: Int = 4) = List(n) { MediaCard(source, "v$it", "视频$it") }

    @Before fun start() {
        core.start()
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/youtube/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = cards(Mode.YOUTUBE))))
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString<PlayRequest>(body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${r.id}-${r.episodeIndex}", r.source, r.id, streamUrl = core.server.url("/v.mp4").toString(), durationSec = 60,
                        episodes = if (r.id == "v1") List(2) { Episode(index = it, id = "p$it", title = "P$it") } else emptyList(),
                        currentEpisodeIndex = r.episodeIndex,
                    )))
                }
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                "/v.mp4" -> PhoneTestCore.json("", 404)
                else -> null
            }
        }
    }

    @After fun stop() {
        compose.runMain { vms.forEach { it.playback.close() } }
        core.stop()
    }

    private fun open(source: Mode, at: Int, touch: Boolean = false, shuffle: Boolean = false, autoplay: Boolean = true): AppViewModel {
        val vm = core.readyVm(source).also { vms += it }
        compose.runMain {
            vm.setTouchRouting(touch)
            vm.updateSettings { it.copy(autoplayNext = autoplay, autoNextShuffle = shuffle) }
            vm.openCard(cards(source)[at], cards(source))
        }
        playing(vm, "v$at")
        return vm
    }

    private fun playing(vm: AppViewModel, id: String, episode: Int = 0) =
        core.await { !vm.playback.switching && vm.playback.session?.let { it.id == id && it.currentEpisodeIndex == episode } == true }

    private fun end(vm: AppViewModel) = compose.runMain { vm.onPlaybackEnded() }

    @Test fun aVideosPartsPlayFirstThenTheListGoesOnInOrder() {
        for (touch in listOf(false, true)) for (source in listOf(Mode.BILI, Mode.YOUTUBE)) {
            val vm = open(source, at = 0, touch = touch)
            end(vm)
            playing(vm, "v1")
            end(vm)
            playing(vm, "v1", episode = 1)
            end(vm)
            playing(vm, "v2")
            assertTrue(vm.remote is RemoteState.LongPlayer)
            assertEquals(cards(source)[2], vm.playOrigin)
        }
    }

    @Test fun shuffleReachesTheCardsAboveTheOneOpened() {
        val vm = open(Mode.YOUTUBE, at = 3, shuffle = true)
        val played = mutableSetOf("v3")
        while (played.size < 4) {
            val ended = vm.playback.session?.sessionId
            end(vm)
            core.await { !vm.playback.switching && vm.playback.session?.sessionId != ended }
            played += vm.playback.session!!.id
        }
        assertEquals(setOf("v0", "v1", "v2", "v3"), played)
    }

    @Test fun itStaysWithAutoplayOffAndForFilms() {
        for (vm in listOf(open(Mode.BILI, at = 0, autoplay = false), open(Mode.TVBOX, at = 0, touch = true))) {
            end(vm)
            compose.idleMain()
            assertTrue(!vm.playback.switching)
            assertEquals("v0", vm.playback.session?.id)
        }
    }
}
