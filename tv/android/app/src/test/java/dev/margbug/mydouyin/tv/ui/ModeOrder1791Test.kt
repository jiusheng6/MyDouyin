package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.ui.phone.PhoneModeDeckSheet
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1791: holding a card of 切换平台 and dragging it arranges the platforms, for good. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class ModeOrder1791Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before fun setUp() = core.start()
    @After fun tearDown() = core.stop()

    private fun left(name: String) = compose.onNodeWithText(name).fetchSemanticsNode().positionInRoot

    /** The built-ins as the sheet lays them out, row by row. */
    private fun shown() = listOf("抖音", "TikTok", "红果", "B 站").sortedWith(compareBy({ left(it).y }, { left(it).x }))

    @Test fun draggingACardMovesItForGoodAndTheDefaultComesBack() {
        val vm = core.readyVm(Mode.BILI)
        var dismissed = false
        compose.setContent { PhoneModeDeckSheet(vm) { dismissed = true } }
        compose.waitForIdle()
        assertEquals(listOf("抖音", "TikTok", "红果", "B 站"), shown())

        val way = left("抖音") - left("B 站")
        compose.onNodeWithText("B 站").performTouchInput {
            down(center)
            advanceEventTime(viewConfiguration.longPressTimeoutMillis + 100)
            repeat(10) { moveBy(Offset(way.x / 10, way.y / 10)) }
            up()
        }
        compose.waitForIdle()
        assertEquals(listOf("B 站", "抖音", "TikTok", "红果"), shown())
        assertTrue("letting go opens nothing", !dismissed && vm.mode == Mode.BILI)
        val again = ModeOrder(compose.activity.application.getSharedPreferences("browsing", 0))
        assertEquals(listOf(Mode.BILI, Mode.DOUYIN), again.sorted(listOf(Mode.DOUYIN, Mode.BILI)))

        compose.onNodeWithText("恢复默认顺序").performClick()
        compose.waitForIdle()
        assertEquals(listOf("抖音", "TikTok", "红果", "B 站"), shown())
        compose.onNodeWithText("长按拖动排序").assertIsDisplayed()
    }

    @Test fun aNewPluginGoesLastAndHiddenPlatformsKeepTheirPlaces() {
        val order = ModeOrder(compose.activity.getSharedPreferences("order-1791", 0))
        fun plugin(id: String) = ModeInfo(Mode.fromId(id)!!, group = "short_video", isPlugin = true)
        val (a, b, c) = listOf(plugin("a"), plugin("b"), plugin("c"))
        order.add(listOf(a, c))
        order.add(listOf(a, b, c)) // the core lists plugins by id
        assertEquals(listOf(a.id, c.id, b.id), order.sorted(listOf(a.id, b.id, c.id)))

        order.arrange(listOf(b.id, a.id)) // c is hidden
        assertEquals(listOf(b.id, c.id, a.id), order.sorted(listOf(a.id, b.id, c.id)))
    }
}
