package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreJson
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

/** #1701: a TikTok creator's avatar and name open their page and its works. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TikTokCreator1701Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private fun card(id: String) = MediaCard(Mode.TIKTOK, id, "video $id", author = "Khaby", authorId = "MS4wSec", isVertical = true)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/tiktok/channels" -> PhoneTestCore.json("""{"channels":[{"id":"foryou","title":"For You","kind":"short_feed"}]}""")
                "/api/v1/modes/tiktok/feed" -> {
                    val author = url.queryParameter("channel") == "author:MS4wSec"
                    val hero = MediaCard(Mode.TIKTOK, "author:MS4wSec", "Khaby", authorId = "MS4wSec").takeIf { author }
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(hero = hero, items = if (author) listOf(card("w1"), card("w2")) else listOf(card("t1")))))
                }
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    PhoneTestCore.json(
                        CoreJson.encodeToString(
                            PlaySession("s-$id", Mode.TIKTOK, id, author = "Khaby", authorId = "MS4wSec", streamUrl = core.server.url("/$id.mp4").toString(), isVertical = true),
                        ),
                    )
                }
                else -> if (url.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
        vm = core.readyVm(Mode.TIKTOK)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == "t1" }
        compose.idleMain()
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun awaitWorks() {
        core.await { vm.remote == RemoteState.CreatorSheet && vm.feeds["tiktok/author:MS4wSec"]?.load is Load.Ready }
        compose.idleMain()
        assertEquals(listOf("w1", "w2"), vm.feeds["tiktok/author:MS4wSec"]?.load?.valueOrNull?.items?.map { it.id })
    }

    @Test fun theAvatarAndTheNameOpenTheCreatorsWorks() {
        compose.onNodeWithContentDescription("作者主页").performClick()
        awaitWorks()
        compose.saveUiCapture("1701-android-creator")
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.Browse && vm.playback.session?.id == "t1" }
        compose.idleMain()

        compose.onNodeWithText("@Khaby").performClick()
        awaitWorks()
    }
}
