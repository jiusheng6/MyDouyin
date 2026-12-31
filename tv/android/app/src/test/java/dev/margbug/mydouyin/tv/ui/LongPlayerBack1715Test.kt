package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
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

/** #1715: back from an UP 主's page goes to the B站 video it was opened from, where it was, and only then to the list. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LongPlayerBack1715Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private fun video(i: Int) = MediaCard(Mode.BILI, "BV$i", "视频$i", author = "UP$i", authorId = "up$i")

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> {
                    val items = if (url.queryParameter("channel") == "author:up1") listOf(video(2)) else listOf(video(1))
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = items)))
                }
                "/api/v1/play" -> {
                    val asked = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val i = asked.id.removePrefix("BV")
                    PhoneTestCore.json(
                        CoreJson.encodeToString(
                            PlaySession(
                                "s-${asked.id}", Mode.BILI, asked.id, title = "视频$i", author = "UP$i", authorId = "up$i",
                                streamUrl = core.server.url("/$i.mp4").toString(), durationSec = 600, currentEpisodeIndex = asked.episodeIndex,
                                episodes = (0..2).map { Episode(index = it, id = "p$it", title = "P${it + 1}") },
                            ),
                        ),
                    )
                }
                else -> if (url.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
        vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun back() = compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }

    private fun awaitVideo(i: Int) = core.await { vm.remote is RemoteState.LongPlayer && vm.playback.session?.id == "BV$i" }

    @Test fun backFromTheCreatorReturnsToTheVideoWhereItWas() {
        val home = listOf(video(1), video(3))
        compose.runMain { vm.openCard(home[0], home) }
        awaitVideo(1)
        compose.runMain { vm.playEpisode(2) }
        core.await { vm.playback.session?.currentEpisodeIndex == 2 }
        compose.runMain { vm.playback.seekTo(95_000) }
        compose.idleMain()

        compose.onNodeWithContentDescription("作者主页 UP1").performClick()
        core.await { vm.remote == RemoteState.CreatorSheet && vm.creator?.authorId == "up1" }

        // A video of theirs and its own UP 主 stack on top, and unwind one page at a time.
        compose.runMain { vm.openCard(video(2)) }
        awaitVideo(2)
        compose.runMain { vm.openCurrentPlayerCreator() }
        core.await { vm.creator?.authorId == "up2" }
        back()
        awaitVideo(2)
        back()
        assertEquals(RemoteState.CreatorSheet, vm.remote)
        assertEquals("up1", vm.creator?.authorId)

        back()
        awaitVideo(1)
        assertEquals("the same part", 2, vm.playback.session?.currentEpisodeIndex)
        assertEquals("where it was", 95_000L, vm.playback.positionMs())
        assertEquals("the list it came from", home, vm.playbackQueue?.cards)
        back()
        assertEquals(RemoteState.BrowseContent, vm.remote)
    }

    @Test fun backFromTheDetailPageReturnsToTheVideo() {
        compose.runMain { vm.openCard(video(1)) }
        awaitVideo(1)
        compose.runMain { vm.openCurrentPlayerDetail() }
        core.await { vm.remote == RemoteState.DetailSheet }
        back()
        awaitVideo(1)
    }
}
