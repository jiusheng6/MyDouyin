package dev.margbug.mydouyin.tv.ui

import android.content.pm.ShortcutManager
import android.content.Context
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.AppActivity
import dev.margbug.mydouyin.tv.DeepLink
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.CoreStart
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.ModesResponse
import dev.margbug.mydouyin.tv.parseDeepLink
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.modeShortcut
import dev.margbug.mydouyin.tv.ui.phone.modeShortcutIcon
import dev.margbug.mydouyin.tv.ui.phone.pinModeShortcut
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File

/** #1998: 桌面快捷方式 opens the app on its platform, started by it or already running. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ModeShortcut1998Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val plugin = Mode.of("niuniu")
    private val modes = (Mode.entries.map { ModeInfo(it) } + ModeInfo(plugin, label = "牛牛视频", group = "short_video", isPlugin = true))
    @Volatile private var settings = """{"defaultMode":"douyin"}"""
    private val app get() = compose.activity.application

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes" -> PhoneTestCore.json(CoreJson.encodeToString(ModesResponse(modes)))
                "/api/v1/settings" -> PhoneTestCore.json(settings)
                else -> null
            }
        }
    }

    @After fun tearDown() = core.stop()

    private fun icon() = Bitmap.createBitmap(8, 8, Bitmap.Config.ARGB_8888)

    /** The app started by [mode]'s shortcut, which comes before the core can tell of plugins and settings. */
    private fun coldStart(mode: Mode, then: (AppViewModel) -> Unit) {
        val vm = AppViewModel(app, startRuntime = { _, _ -> CoreStart.Ready(CoreEndpoint(apiBaseUrl = core.server.url("/").toString())) })
        try {
            compose.runMain { vm.openDeepLink(parseDeepLink(modeShortcut(app, mode, "x", icon()).intent.data)!!) }
            core.await { vm.core == CoreUi.Ready }
            then(vm)
        } finally {
            vm.viewModelScope.cancel()
        }
    }

    @Test fun aColdStartLandsOnThePlatformNotTheDefault() {
        coldStart(Mode.BILI) { assertEquals(Mode.BILI, it.mode) }
        coldStart(plugin) { assertEquals(plugin, it.mode) }
    }

    @Test fun aHiddenPlatformOpensTheDefaultAndSaysWhy() {
        settings = """{"defaultMode":"douyin","hiddenModes":["bili"]}"""
        coldStart(Mode.BILI) {
            assertEquals(Mode.DOUYIN, it.mode)
            assertEquals("这个平台已隐藏或卸载，可在「设置」里恢复", it.toast?.message)
        }
    }

    @Test fun theActivityTakesTheShortcutStartedOrRunning() {
        val controller = Robolectric.buildActivity(AppActivity::class.java, modeShortcut(app, Mode.BILI, "哔哩哔哩", icon()).intent).setup()
        try {
            val vm = AppActivity::class.java.getDeclaredMethod("getVm").apply { isAccessible = true }.invoke(controller.get()) as AppViewModel
            compose.runMain { assertEquals(Mode.BILI, vm.mode) }
            compose.runMain { controller.newIntent(modeShortcut(app, Mode.HONGGUO, "红果", icon()).intent) }
            compose.runMain { assertEquals(Mode.HONGGUO, vm.mode) }
        } finally {
            controller.pause().stop().destroy()
        }
    }

    @Test fun theDeckAndSettingsPinAPlatformWithItsNameAndLink() {
        val manager = app.getSystemService(ShortcutManager::class.java)
        Shadows.shadowOf(manager).setIsRequestPinShortcutSupported(true)
        val vm = core.readyVm(Mode.DOUYIN)
        compose.runMain { vm.reloadModes() }
        core.await { vm.modes.size == modes.size }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.intent(UiIntent.OpenModePicker) }
        compose.waitForIdle()
        compose.saveUiCapture("1998-deck")
        compose.onNodeWithText("添加到桌面").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("桌面快捷方式").assertIsDisplayed()
        compose.onNodeWithText("哔哩哔哩").performClick()
        core.await { manager.pinnedShortcuts.isNotEmpty() && vm.toast != null }
        compose.waitForIdle()
        compose.saveUiCapture("1998-page")
        val pinned = manager.pinnedShortcuts.single()
        assertEquals("哔哩哔哩", pinned.shortLabel)
        assertEquals(DeepLink.ModeTab(Mode.BILI), parseDeepLink(pinned.intent!!.data))
        assertEquals("请在系统弹窗里确认添加「哔哩哔哩」", vm.toast?.message)

        Shadows.shadowOf(manager).setIsRequestPinShortcutSupported(false)
        compose.runMain { vm.addModeShortcut(Mode.LIVE) }
        core.await { vm.toast?.message == "当前桌面不支持添加快捷方式" }
        assertEquals(1, manager.pinnedShortcuts.size)
    }

    /** Before Android 8 there is no ShortcutManager to pin with, and a TV's launcher takes none. */
    @Test
    @Config(sdk = [Config.OLDEST_SDK])
    fun anOldSystemIsToldRatherThanCrashed() {
        val shortcut = modeShortcut(app, Mode.BILI, "哔哩哔哩", runBlocking { modeShortcutIcon(app, Mode.BILI, ModeInfo(Mode.BILI), null, null) })
        assertEquals("mode-bili", shortcut.id)
        assertFalse(pinModeShortcut(app, shortcut))
    }

    @Test fun iconsFillWhatTheLauncherShows() = runBlocking {
        for (m in listOf(Mode.BILI, Mode.XIMALAYA, plugin)) {
            val art = modeShortcutIcon(app, m, modes.first { it.id == m }, null, null)
            assertEquals(255, android.graphics.Color.alpha(art.getPixel(0, 0)))
            System.getenv("MYDOUYIN_SHOTS")?.let { dir -> File(dir, "1998-icon-${m.id}.png").outputStream().use { art.compress(Bitmap.CompressFormat.PNG, 100, it) } }
        }
    }
}
