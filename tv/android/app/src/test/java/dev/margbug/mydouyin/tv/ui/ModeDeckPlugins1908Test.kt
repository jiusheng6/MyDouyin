package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.ModesResponse
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.MODE_DECK_GRID_TAG
import dev.margbug.mydouyin.tv.ui.phone.MODE_DECK_TRASH_TAG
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

/** #1908: 切换平台 opens the plugin market, and a plugin held and dropped on the trash is uninstalled once confirmed. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ModeDeckPlugins1908Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private val builtIns = listOf(Mode.DOUYIN, Mode.TIKTOK, Mode.HONGGUO, Mode.BILI, Mode.YOUTUBE, Mode.FANQIE, Mode.XIMALAYA, Mode.RENREN, Mode.TVBOX, Mode.LIVE).map { ModeInfo(it) }
    @Volatile private var plugins = listOf("牛牛视频", "看剧AI", "独播库", "糖心Vlog", "火龙漫剧", "喜番短剧").mapIndexed { i, label ->
        ModeInfo(Mode.fromId("plug$i")!!, label = label, group = "short_video", isPlugin = true)
    }

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            val path = req.requestUrl!!.encodedPath
            when {
                req.method == "DELETE" && path.startsWith("/api/v1/plugins/") -> {
                    plugins = plugins.filterNot { path.endsWith("/" + it.id.id) }
                    null
                }
                path == "/api/v1/modes" -> PhoneTestCore.json(CoreJson.encodeToString(ModesResponse(builtIns + plugins)))
                else -> null
            }
        }
        vm = core.readyVm(Mode.HONGGUO)
        compose.runMain { vm.reloadModes() }
        core.await { vm.modes.size == builtIns.size + plugins.size }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.intent(UiIntent.OpenModePicker) }
        compose.waitForIdle()
    }

    @After fun tearDown() = core.stop()

    private fun deletes() = core.requests.filter { it.first.method == "DELETE" }.map { it.first.requestUrl!!.encodedPath }

    private fun card(name: String) = compose.onNode(hasText(name) and hasAnyAncestor(hasTestTag(MODE_DECK_GRID_TAG)))

    /** Holds [name]'s card, takes the finger to [to] in the root, and lets go once [then] has looked. */
    private fun drag(name: String, to: Offset, then: () -> Unit = {}) {
        val from = card(name).fetchSemanticsNode().boundsInRoot.center
        val way = to - from
        compose.mainClock.autoAdvance = false // a card held past the grid's edge asks for frames without end
        card(name).performTouchInput {
            down(center)
            advanceEventTime(viewConfiguration.longPressTimeoutMillis + 100)
            repeat(10) { moveBy(way / 10f) }
        }
        compose.mainClock.advanceTimeBy(500)
        then()
        card(name).performTouchInput { up() }
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
    }

    private fun headerCenter() = compose.onNodeWithText("切换平台").fetchSemanticsNode().boundsInRoot.center

    @Test fun plusOpensThePluginMarket() {
        compose.saveUiCapture("1908-1-normal")
        compose.onNodeWithText("安装插件").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("插件市场").assertIsDisplayed()
        compose.onNodeWithText("从本地文件安装（.zip）").assertIsDisplayed()
        compose.onNodeWithText("切换平台").assertDoesNotExist()
    }

    @Test fun aPluginDroppedOnTheTrashIsUninstalledOnceConfirmed() {
        drag("看剧AI", headerCenter()) {
            compose.onNodeWithText("松手卸载").assertIsDisplayed()
            compose.saveUiCapture("1908-3-over-trash")
        }
        compose.onNodeWithText("确认卸载「看剧AI」？").assertIsDisplayed()
        compose.saveUiCapture("1908-4-confirm")
        assertEquals("nothing goes before the answer", emptyList<String>(), deletes())
        compose.onNodeWithText("取消").performClick()
        compose.waitForIdle()
        assertEquals(emptyList<String>(), deletes())
        card("看剧AI").assertIsDisplayed()

        drag("看剧AI", headerCenter())
        compose.onNodeWithText("卸载").performClick()
        core.await { vm.modes.none { it.label == "看剧AI" } }
        compose.waitForIdle()
        assertEquals(listOf("/api/v1/plugins/plug1"), deletes())
        card("看剧AI").assertDoesNotExist()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
        assertEquals("the active platform stays", Mode.HONGGUO, vm.mode)
    }

    @Test fun aPluginDroppedElsewhereStays() {
        val beside = card("看剧AI").fetchSemanticsNode().boundsInRoot.center + Offset(0f, -60f)
        drag("看剧AI", beside) {
            compose.onNodeWithText("拖到这里卸载").assertIsDisplayed()
            compose.saveUiCapture("1908-2-dragging")
        }
        compose.onNodeWithText("确认卸载「看剧AI」？").assertDoesNotExist()
        compose.onNodeWithTag(MODE_DECK_TRASH_TAG).assertDoesNotExist()
        assertEquals(emptyList<String>(), deletes())
        card("看剧AI").assertIsDisplayed()
    }

    @Test fun aBuiltInPlatformGetsNoTrash() {
        drag("抖音", headerCenter()) { compose.onNodeWithTag(MODE_DECK_TRASH_TAG).assertDoesNotExist() }
        compose.onNodeWithText("确认卸载", substring = true).assertDoesNotExist()
        assertEquals(emptyList<String>(), deletes())
    }
}
