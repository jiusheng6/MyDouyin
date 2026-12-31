package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.RouteOption
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1759: a B 站 video opens on its own 分P, and 上一集, 下一集 and 自动连播 go on into the 合集 beside them. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class BiliCollectionStep1759Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private val collection = List(4) { Episode(it, "BV$it", "合集第${it + 1}集", ref = 100L + it) }
    /** BV1 has two 分P, the others one. */
    private fun partsOf(id: String) = List(if (id == "BV1") 2 else 1) { Episode(it, "$id-p$it", "P${it + 1}") }

    /** Answers as the core's playVideo does: the route not playing carries its list, and the session keeps the id asked for. */
    private fun answer(r: PlayRequest): PlaySession {
        val season = r.routeId == "season"
        val playing = if (season) r.episodeId else r.id
        return PlaySession(
            "s-$playing-${r.routeId}-${r.episodeIndex}", Mode.BILI, r.id, title = playing,
            streamUrl = core.server.url("/v.mp4").toString(), durationSec = 60,
            episodes = if (season) collection else partsOf(r.id), currentEpisodeIndex = r.episodeIndex,
            routes = listOf(
                RouteOption("route-0", "选集", active = !season, episodes = if (season) partsOf(playing) else emptyList()),
                RouteOption("season", "合集", active = season, episodes = if (season) emptyList() else collection),
            ),
        )
    }

    @Before fun start() {
        core.start()
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/play" -> PhoneTestCore.json(CoreJson.encodeToString(answer(CoreJson.decodeFromString<PlayRequest>(body))))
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

    private fun open(id: String, touch: Boolean, autoplay: Boolean = true): AppViewModel {
        val vm = core.readyVm(Mode.BILI).also { vms += it }
        val list = listOf(MediaCard(Mode.BILI, id, id), MediaCard(Mode.BILI, "BVlist", "列表里的下一个"))
        compose.runMain {
            vm.setTouchRouting(touch)
            vm.updateSettings { it.copy(autoplayNext = autoplay) }
            vm.openCard(list[0], list)
        }
        playing(vm, id)
        return vm
    }

    private fun playing(vm: AppViewModel, title: String, episode: Int? = null) = core.await {
        !vm.playback.switching && vm.playback.session?.let { it.title == title && (episode == null || it.currentEpisodeIndex == episode) } == true
    }

    @Test fun nextAndPreviousCrossFromThePartsIntoTheCollection() {
        for (touch in listOf(false, true)) {
            val vm = open("BV1", touch)
            compose.runMain { assertNotNull(vm.stepEpisode(+1)) }
            playing(vm, "BV1", episode = 1)
            compose.runMain { assertEquals("BV2", vm.stepEpisode(+1)?.id) }
            playing(vm, "BV2")
            compose.runMain { assertEquals("BV3", vm.stepEpisode(+1)?.id) }
            playing(vm, "BV3")
            compose.runMain { assertNull("the 合集 is through", vm.stepEpisode(+1)) }

            val back = open("BV1", touch)
            compose.runMain { assertEquals("BV0", back.stepEpisode(-1)?.id) }
            playing(back, "BV0")
        }
    }

    @Test fun autoplayGoesThroughTheCollectionBeforeTheList() {
        for (touch in listOf(false, true)) {
            val vm = open("BV2", touch)
            compose.runMain { vm.onPlaybackEnded() }
            playing(vm, "BV3")
            compose.runMain { vm.onPlaybackEnded() }
            playing(vm, "BVlist")
        }
        val off = open("BV2", touch = true, autoplay = false)
        compose.runMain { off.onPlaybackEnded() }
        compose.idleMain()
        assertEquals("BV2", off.playback.session?.title)
    }
}
