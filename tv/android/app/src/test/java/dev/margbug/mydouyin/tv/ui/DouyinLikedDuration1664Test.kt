package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #1664: 抖音 → 我的 shows a video's length once, at the cover's bottom right; 图文 keeps its badge. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinLikedDuration1664Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun showLiked(vararg cards: MediaCard) {
        core.start()
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"mine","title":"我的","kind":"mine"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = cards.toList())))
                else -> null
            }
        }
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.feeds["douyin/mine"]?.load is Load.Ready }
    }

    private fun count(text: String, n: Int) = compose.onAllNodesWithText(text, useUnmergedTree = true).assertCountEquals(n)

    // The core's shortCard sends the length as the badge too ("%d:%02d"), which the TV card shows.
    @Test fun uprightCardsShowTheLengthOnceAndKeepOtherBadges() {
        showLiked(
            MediaCard(Mode.DOUYIN, "v1", "竖屏视频", aspect = Aspect.VERTICAL, isVertical = true, badge = "1:15", durationSec = 75),
            MediaCard(Mode.DOUYIN, "p1", "一组图文", aspect = Aspect.VERTICAL, isVertical = true, badge = "图文 3"),
        )
        count("1:15", 0)
        count("01:15", 1)
        count("图文 3", 1)
    }

    @Test fun wideCardsShowTheLengthOnce() {
        showLiked(MediaCard(Mode.DOUYIN, "w1", "横屏视频", author = "作者甲", badge = "61:05", durationSec = 3665))
        count("61:05", 0)
        count("1:01:05", 1)
    }
}
