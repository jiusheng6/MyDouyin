package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.tvPostedText
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.text.SimpleDateFormat
import java.util.Locale
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** The line along the bottom of the TV swipe feed: when a video was posted (#1792), and how the line leaves (#1797). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TvInfoLineTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel
    private val session = PlaySession(
        "s1", Mode.DOUYIN, "d1", title = "傍晚的海边，风把云吹成了橘子味的棉花糖 #日落 #海边", author = "橘子海", authorId = "sec",
        pubTime = "2024-05-03", ipLabel = "广东", streamUrl = "", isVertical = true, aspectRatio = 9f / 16f, durationSec = 60,
        actions = PlayActions(canLike = true, likeCount = 12000, canCollect = true, canFollow = true, commentCount = 345),
    )

    @Before fun setUp() = core.start()

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    private fun set(name: String, on: Boolean) = compose.runMain {
        val field = PlaybackController::class.java.getDeclaredField("$name\$delegate").apply { isAccessible = true }
        @Suppress("UNCHECKED_CAST")
        (field.get(vm.playback) as MutableState<Boolean>).value = on
    }

    private fun pass(ms: Long) = repeat((ms / 100).toInt()) { compose.mainClock.advanceTimeBy(100) }

    private fun shown() = compose.onAllNodesWithText("2024-05-03 · 广东").fetchSemanticsNodes().isNotEmpty()

    private fun press(key: RemoteKey) = compose.runMain {
        vm.onKey(KeyInput(key))
        vm.onKey(KeyInput(key, KeyPhase.UP))
    }

    @Test fun theLineLeavesAfterFourSecondsAndAStallDoesNotBringItBack() {
        vm = core.readyVm(Mode.DOUYIN)
        compose.mainClock.autoAdvance = false
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        compose.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session, PlayRequest(Mode.DOUYIN, session.id))
            vm.playback.onFirstFrameRendered()
        }
        set("isPlaying", true)
        pass(3_000)
        assertEquals(true, shown())
        compose.saveUiCapture("1797-line")
        pass(2_000)
        assertEquals("hidden by itself", false, shown())
        compose.saveUiCapture("1797-clear")

        set("isPlaying", false)
        set("buffering", true)
        pass(1_000)
        assertEquals("a stall is no pause", false, shown())
        set("buffering", false)
        set("isPlaying", true)
        pass(1_000)
        assertEquals(false, shown())

        press(RemoteKey.RIGHT)
        pass(1_000)
        assertEquals("a key shows it again", true, shown())
        pass(4_000)
        assertEquals(false, shown())
        set("isPlaying", false)
        pass(6_000)
        assertEquals("it stays while paused", true, shown())

        press(RemoteKey.MENU)
        pass(1_000)
        compose.saveUiCapture("736-panel")
    }

    @Test fun postedTextSaysHowLongAgoForAMonth() {
        vm = core.readyVm(Mode.DOUYIN)
        val now = SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.ROOT).parse("2026-12-29 15:45")!!.time
        fun at(day: String, region: String = "广东") = tvPostedText(session.copy(pubTime = day, ipLabel = region), now)
        assertEquals("今天 · 2026-12-29 · 广东", at("2026-12-29"))
        assertEquals("昨天 · 2026-12-28", at("2026-12-28", region = ""))
        assertEquals("3天前 · 2026-12-26 · 广东", at("2026-12-26"))
        assertEquals("2026-11-28 · 广东", at("2026-11-28"))
        assertEquals("a plugin's own words stay as they are", "刚刚", at("刚刚", region = ""))
        assertEquals("", at("", region = ""))
    }
}
