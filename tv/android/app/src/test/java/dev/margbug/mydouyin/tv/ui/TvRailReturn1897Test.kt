package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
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

/** ← out of the page lands on the rail's current item from any row, not on the item level with the card (#1897). */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class TvRailReturn1897Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before fun setUp() = core.start()

    @After fun tearDown() = core.stop()

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        repeat(4) { compose.idleMain() }
    }

    /** The focused item's label, without the one-letter glyph a channel has for an icon. */
    private fun focusedText(): String = compose.onNode(isFocused()).fetchSemanticsNode()
        .config.getOrNull(SemanticsProperties.Text).orEmpty().filter { it.length > 1 }.joinToString("")

    /** [mode] with [channels] channels, on [current], the focus on the first card of its grid. */
    private fun open(mode: Mode, channels: Int, current: Int): AppViewModel {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/${mode.id}/channels" -> PhoneTestCore.json(
                    List(channels) { """{"id":"c$it","title":"频道$it","kind":"grid"}""" }.joinToString(",", """{"channels":[""", "]}"),
                )
                "/api/v1/modes/${mode.id}/feed" -> {
                    val channel = req.requestUrl!!.queryParameter("channel").orEmpty()
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(40) { MediaCard(mode, "$channel-$it", "卡片$it") })))
                }
                else -> null
            }
        }
        val vm = core.readyVm(mode)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        core.await { vm.channels.valueOrNull?.size == channels }
        compose.runMain { vm.pressChannel(vm.channels.valueOrNull!![current]) }
        core.await { compose.onAllNodes(hasText("卡片0")).fetchSemanticsNodes().isNotEmpty() }
        compose.runMain { vm.intent(UiIntent.EnterContent) }
        repeat(6) { compose.idleMain() }
        return vm
    }

    private fun assertLeftFindsTheChannelFromEachRow(mode: Mode) {
        val vm = open(mode, channels = 4, current = 0)
        for (row in 0..3) {
            repeat(row) { press(Key.DirectionDown) }
            assertTrue("row $row is a card", vm.focusedTarget is FocusedTarget.Card)
            press(Key.DirectionLeft)
            assertEquals(RemoteState.BrowseRail, vm.remote)
            assertEquals("from row $row", "频道0  按 OK 刷新", focusedText())
            // OK on the channel goes back in, as on the remote.
            press(Key.DirectionCenter)
            core.await { compose.idleMain(); vm.focusedTarget is FocusedTarget.Card }
        }
    }

    @Test fun douyin() = assertLeftFindsTheChannelFromEachRow(Mode.DOUYIN)
    @Test fun liveRooms() = assertLeftFindsTheChannelFromEachRow(Mode.LIVE)
    @Test fun bili() = assertLeftFindsTheChannelFromEachRow(Mode.BILI)
    @Test fun hongguo() = assertLeftFindsTheChannelFromEachRow(Mode.HONGGUO)

    /** The channel list scrolls: the current channel is brought back into it before ← looks for it. */
    @Test fun aChannelScrolledOutOfTheRailIsFoundToo() {
        val vm = open(Mode.DOUYIN, channels = 40, current = 25)
        press(Key.DirectionDown)
        press(Key.DirectionLeft)
        assertEquals("频道25  按 OK 刷新", focusedText())

        repeat(14) { press(Key.DirectionDown) }
        assertEquals("频道39", focusedText())
        press(Key.DirectionRight)
        assertEquals(RemoteState.BrowseContent, vm.remote)
        press(Key.DirectionDown)
        press(Key.DirectionLeft)
        assertEquals("频道25  按 OK 刷新", focusedText())
        compose.onNode(isFocused()).assertIsDisplayed()
    }

    @Test fun aRailPageIsFoundToo() {
        val vm = open(Mode.DOUYIN, channels = 4, current = 0)
        compose.runMain {
            vm.showPage(Page.SETTINGS)
            vm.intent(UiIntent.EnterContent)
        }
        repeat(6) { compose.idleMain() }
        assertEquals(RemoteState.BrowseContent, vm.remote)
        press(Key.DirectionLeft)
        assertEquals("设置", focusedText())
    }
}
