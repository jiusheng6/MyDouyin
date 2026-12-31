package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.atomic.AtomicInteger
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

/** OK on the rail's channel already showing loads it again and goes in to its first card (#1795). */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TvChannelRefresh1795Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val loads = AtomicInteger()

    @Before fun setUp() = core.start()

    @After fun tearDown() = core.stop()

    private fun exercise(mode: Mode) {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/${mode.id}/channels" ->
                    PhoneTestCore.json("""{"channels":[{"id":"one","title":"频道一","kind":"grid"},{"id":"two","title":"频道二","kind":"grid"}]}""")
                "/api/v1/modes/${mode.id}/feed" -> {
                    val n = loads.incrementAndGet()
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(3) { MediaCard(mode, "v$n-$it", "第${n}批$it") })))
                }
                else -> null
            }
        }
        val vm = core.readyVm(mode)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        fun batch(n: Int) = core.await { compose.onAllNodes(hasText("第${n}批0")).fetchSemanticsNodes().isNotEmpty() }
        batch(1)

        // Back to the rail, whose selected channel names the key.
        compose.runMain { vm.intent(UiIntent.EnterContent) }
        compose.idleMain()
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        compose.idleMain()
        repeat(12) {
            if (compose.onAllNodes(hasText("按 OK 刷新", substring = true)).fetchSemanticsNodes().isEmpty()) {
                compose.onRoot().performKeyInput { pressKey(if (it < 6) Key.DirectionDown else Key.DirectionUp) }
                compose.idleMain()
            }
        }
        compose.onNodeWithText("按 OK 刷新", substring = true).assertExists()
        compose.saveUiCapture("1795-${mode.id}-rail")
        compose.onNode(isFocused()).performClick()
        batch(2)
        fun focusedCard(): String? {
            repeat(4) { compose.idleMain() }
            return (vm.focusedTarget as? FocusedTarget.Card)?.card?.id
        }
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertEquals("v2-0", focusedCard())
        compose.saveUiCapture("1795-${mode.id}-list")

        // 菜单 › 刷新当前列表 from a card: the page it stood on goes, and the focus finds the new one.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
        compose.idleMain()
        compose.onNodeWithText("刷新当前列表").performClick()
        batch(3)
        assertEquals("v3-0", focusedCard())

        // The button over the list does the same.
        compose.onNode(hasText("刷新") and hasClickAction()).performClick()
        batch(4)

        // Another channel only opens.
        val other = vm.channels.valueOrNull!!.last()
        compose.runMain { vm.pressChannel(other) }
        batch(5)
        assertEquals("two", vm.channelId)
        assertEquals(5, loads.get())
    }

    /**
     * #1836: holding OK on a drama opens its menu and letting go picks nothing in it; Back from the detail page
     * or the player finds the drama again, though 追剧 is read again and now lists it first.
     */
    @Test fun aDramaKeepsTheFocusOverItsMenuDetailAndPlayer() {
        var dramas = List(30) { MediaCard(Mode.HONGGUO, "h$it", "短剧$it", cover = "http://x/$it.jpg", isVertical = true) }
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"track","title":"追剧","kind":"grid"}]}""")
                "/api/v1/modes/hongguo/feed" -> {
                    loads.incrementAndGet()
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = dramas)))
                }
                "/api/v1/play" -> PhoneTestCore.json(
                    CoreJson.encodeToString(PlaySession("s", Mode.HONGGUO, "h20", streamUrl = core.server.url("/a.mp4").toString())),
                )
                else -> null
            }
        }
        val vm = core.readyVm(Mode.HONGGUO)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        fun settle() = repeat(6) { compose.idleMain() }
        core.await { compose.onAllNodes(hasText("短剧0")).fetchSemanticsNodes().isNotEmpty() }
        compose.runMain { vm.intent(UiIntent.EnterContent) }
        settle()
        repeat(4) {
            compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
            settle()
        }
        val stoodOn = (vm.focusedTarget as FocusedTarget.Card).card
        fun back() {
            compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
            settle()
        }
        fun assertFocusBack() {
            settle()
            assertEquals(RemoteState.BrowseContent, vm.remote)
            assertEquals(stoodOn.id, (vm.focusedTarget as? FocusedTarget.Card)?.card?.id)
            compose.onNode(isFocused()).assertIsDisplayed()
        }

        compose.onRoot().performKeyInput {
            keyDown(Key.DirectionCenter)
            advanceEventTime(700)
        }
        settle()
        compose.onRoot().performKeyInput { keyUp(Key.DirectionCenter) }
        settle()
        assertEquals(RemoteState.Modal(ModalKind.CONTEXT_MENU, RemoteState.BrowseContent), vm.remote)
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        settle()
        compose.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        settle()
        assertEquals(RemoteState.DetailSheet, vm.remote)
        back()
        assertFocusBack()

        compose.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        core.await { vm.playback.session != null }
        dramas = listOf(stoodOn) + (dramas - stoodOn)
        val before = loads.get()
        back()
        core.await { loads.get() > before && vm.feeds["hongguo/track"]?.load?.valueOrNull?.items?.first() == stoodOn }
        assertFocusBack()
    }

    @Test fun douyin() = exercise(Mode.DOUYIN)
    @Test fun liveRooms() = exercise(Mode.LIVE)
}
