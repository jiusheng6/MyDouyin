package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.os.BatteryManager
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.PLAYER_STATUS_TAG
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.phone.SHORT_DRAMA_BAR_TAG
import dev.margbug.mydouyin.tv.ui.phone.SHORT_RAIL_TAG
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #2034: upright, 红果's controls show the clock and battery over the bar, as its landscape header does (#882). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w360dp-h740dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoPortraitStatus2034Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    @Before fun start() {
        val battery = RuntimeEnvironment.getApplication().getSystemService(Context.BATTERY_SERVICE) as BatteryManager
        shadowOf(battery).setIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY, 85)
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" && req.method == "POST" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${r.id}", Mode.HONGGUO, r.id, title = "短剧 ${r.id}", streamUrl = core.server.url("/v.mp4").toString(),
                        isVertical = true, durationSec = 60, currentEpisodeIndex = r.episodeIndex,
                        episodes = List(3) { Episode(index = it, id = "e$it", title = "第${it + 1}集") },
                    )))
                }
                path == "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""")
                path == "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(2) {
                    MediaCard(Mode.HONGGUO, "h$it", "短剧$it", aspect = Aspect.VERTICAL, isVertical = true, totalEpisodes = 3)
                })))
                path == "/api/v1/settings" && req.method == "PUT" -> PhoneTestCore.json(body)
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    @After fun stop() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun feed(): AppViewModel {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == "h0" }
        compose.idleMain()
        return vm
    }

    private fun status() = compose.onNodeWithTag(PLAYER_STATUS_TAG)

    private fun tapPicture() {
        compose.onRoot().performTouchInput { click(Offset(width * 0.3f, height * 0.3f)) }
        compose.mainClock.advanceTimeBy(400)
        compose.idleMain()
    }

    @Test fun theFeedShowsItOverTheBarClearOfTheCaptionAndRail() {
        feed()
        status().assertIsDisplayed().assertTextContains("电量 85%", substring = true)
        val at = status().getBoundsInRoot()
        assertTrue("over the bar", at.bottom <= compose.onNodeWithTag(SHORT_DRAMA_BAR_TAG).getBoundsInRoot().top)
        assertTrue("under 看完整", at.top >= compose.onNodeWithText("看完整 · 共 3 集 ›").getBoundsInRoot().bottom)
        assertTrue("under the rail", at.top >= compose.onNodeWithTag(SHORT_RAIL_TAG).getBoundsInRoot().bottom)
        compose.saveUiCapture("2034-android-feed-visible")

        tapPicture()
        status().assertDoesNotExist()
        compose.saveUiCapture("2034-android-feed-hidden")
        tapPicture()
        status().assertIsDisplayed()
    }

    @Test fun theDramaAloneShowsItUntilCleanScreen() {
        val vm = feed()
        compose.runMain { vm.openDramaBinge() }
        core.await { vm.remote is RemoteState.ShortFeed }
        compose.idleMain()
        status().assertIsDisplayed().assertTextContains("电量 85%", substring = true)
        compose.saveUiCapture("2034-android-drama-visible")

        compose.onNodeWithContentDescription("播放设置").performClick()
        compose.onNodeWithText("清屏").performClick()
        compose.idleMain()
        status().assertDoesNotExist()
        compose.saveUiCapture("2034-android-drama-clean")
    }
}
