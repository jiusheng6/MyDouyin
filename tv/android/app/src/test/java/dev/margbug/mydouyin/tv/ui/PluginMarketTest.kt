package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.contract.ActivityResultContract
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.text.TextLayoutResult
import androidx.core.app.ActivityOptionsCompat
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.PluginMarketItem
import dev.margbug.mydouyin.tv.core.PluginMarketResponse
import dev.margbug.mydouyin.tv.ui.phone.PhonePluginMarketScreen
import dev.margbug.mydouyin.tv.ui.phone.PluginAction
import dev.margbug.mydouyin.tv.ui.phone.PluginFilter
import dev.margbug.mydouyin.tv.ui.phone.PluginState
import dev.margbug.mydouyin.tv.ui.phone.filterPlugins
import dev.margbug.mydouyin.tv.ui.phone.pluginCapabilityLabels
import dev.margbug.mydouyin.tv.ui.phone.pluginState
import dev.margbug.mydouyin.tv.ui.phone.primaryAction
import dev.margbug.mydouyin.tv.ui.phone.statusLabel
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** 设置 → 插件市场: entry states and labels, filtering, and install / update / uninstall against the core. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PluginMarketTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val longName = "懂片帝 · 全网影视秒开与 AI 找片插件（含全量弹幕与秒开切线）"
    private val plugins = ConcurrentHashMap<String, PluginMarketItem>()
    private val requests = CopyOnWriteArrayList<String>()
    private lateinit var server: MockWebServer
    @Volatile private var failMarket = false
    @Volatile private var saved = ""

    @Before
    fun setUp() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        listOf(
            PluginMarketItem("dongpian", longName, "影视聚合插件", "MyDouyin", "1.2.0", "1.2.0", "installed", capabilities = listOf("ai_search", "danmaku", "home"), official = true),
            PluginMarketItem("radio", "网络电台", "收听全国电台直播", "社区", "0.3.0", capabilities = listOf("home", "search")),
            PluginMarketItem("calendar", "追剧日历", "新剧更新提醒", "社区", "1.1.0", "1.0.0", "update_available", capabilities = listOf("calendar")),
        ).forEach { plugins[it.id] = it }
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                val segments = path.removePrefix("/api/v1/").split('/')
                if (failMarket && path == "/api/v1/plugins/market") return MockResponse().addHeader("Connection", "close").setResponseCode(503)
                val body = when {
                    request.method == "PUT" && path == "/api/v1/settings" -> request.body.readUtf8().also { saved = it }
                    path == "/api/v1/modes" -> {
                        requests.add("modes")
                        "{}"
                    }
                    request.method == "POST" && path == "/api/v1/plugins" -> {
                        requests.add("file ${request.body.readUtf8()}")
                        plugins["mine"] = PluginMarketItem("mine", "我的插件", version = "1.0.0", installedVersion = "1.0.0", state = "installed")
                        """{"ok":true,"plugin":{"id":"mine","label":"我的插件","version":"1.0.0"}}"""
                    }
                    path == "/api/v1/plugins/market" -> CoreJson.encodeToString(
                        PluginMarketResponse.serializer(),
                        PluginMarketResponse(listOf("dongpian", "radio", "calendar", "mine", "s1", "s2", "fake").mapNotNull { plugins[it] }),
                    )
                    request.method == "POST" && segments.size == 4 && segments[3] == "install" -> {
                        requests.add("install ${segments[2]}")
                        plugins.computeIfPresent(segments[2]) { _, p -> p.copy(state = "installed", installedVersion = p.version) }
                        "{}"
                    }
                    request.method == "DELETE" && segments.size == 2 && segments[0] == "plugins" -> {
                        requests.add("uninstall ${segments[1]}")
                        plugins.computeIfPresent(segments[1]) { _, p -> p.copy(state = "not_installed", installedVersion = "") }
                        "{}"
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun entryStateDecidesItsStatusAndAction() {
        val (installed, fresh, outdated) = listOf("dongpian", "radio", "calendar").map { plugins.getValue(it) }
        assertEquals(PluginState.INSTALLED, installed.pluginState)
        assertEquals(PluginAction.UNINSTALL, installed.primaryAction)
        assertEquals("已安装 v1.2.0", installed.statusLabel)
        assertEquals(PluginAction.INSTALL, fresh.primaryAction)
        assertEquals("v0.3.0", fresh.statusLabel)
        assertEquals(PluginAction.UPDATE, outdated.primaryAction)
        assertEquals("可更新 v1.0.0 → v1.1.0", outdated.statusLabel)
        // Capabilities every plugin has get no chip.
        assertEquals(listOf("AI 找片", "弹幕"), pluginCapabilityLabels(installed.capabilities))
        assertEquals(emptyList<String>(), pluginCapabilityLabels(listOf("home", "detail")))
    }

    @Test
    fun filterMatchesStateAndText() {
        val all = plugins.values.sortedBy { it.id }
        assertEquals(listOf("calendar", "dongpian"), filterPlugins(all, "", PluginFilter.INSTALLED).map { it.id })
        assertEquals(listOf("calendar"), filterPlugins(all, "", PluginFilter.UPDATES).map { it.id })
        assertEquals(listOf("radio"), filterPlugins(all, "", PluginFilter.NOT_INSTALLED).map { it.id })
        assertEquals(listOf("radio"), filterPlugins(all, "电台", PluginFilter.ALL).map { it.id })
        assertEquals(listOf("dongpian"), filterPlugins(all, "AI", PluginFilter.ALL).map { it.id })
        assertEquals(emptyList<String>(), filterPlugins(all, "电台", PluginFilter.INSTALLED).map { it.id })
    }

    @Test
    fun marketInstallsAndUninstallsFromSettings() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.showPage(Page.SETTINGS) }
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("插件市场"))
        compose.onNodeWithText("插件市场").performClick()
        awaitCondition { compose.onAllNodesWithText(longName).fetchSemanticsNodes().isNotEmpty() }

        // The full name wraps instead of being cut off.
        val layouts = mutableListOf<TextLayoutResult>()
        compose.onNodeWithText(longName).performSemanticsAction(SemanticsActions.GetTextLayoutResult) { it(layouts) }
        val layout = layouts.single()
        assertFalse("lines=${layout.lineCount}", layout.hasVisualOverflow)
        assertTrue("lines=${layout.lineCount}", layout.lineCount > 1)
        compose.onNodeWithText("AI 找片").assertExists()
        compose.onNodeWithText("可更新 v1.0.0 → v1.1.0").assertExists()

        val list = compose.onNode(hasScrollToIndexAction())
        list.performScrollToNode(hasText("网络电台"))
        compose.onNodeWithText("安装").performClick()
        awaitCondition { "install radio" in requests && vm.toast?.message == "已安装「网络电台」" }
        list.performScrollToNode(hasText("网络电台"))
        awaitCondition { compose.onAllNodesWithText("已安装 v0.3.0").fetchSemanticsNodes().isNotEmpty() }

        list.performScrollToNode(hasText(longName))
        compose.onAllNodesWithText("卸载")[0].performClick()
        compose.onNodeWithText("卸载「$longName」？").assertExists()
        compose.onAllNodesWithText("卸载").onLast().performClick()
        awaitCondition { "uninstall dongpian" in requests && vm.toast?.message == "已卸载「$longName」" }

        // Search and the state chips narrow the list.
        compose.onNodeWithText("可更新").performClick()
        awaitCondition { compose.onAllNodesWithText("网络电台").fetchSemanticsNodes().isEmpty() }
        compose.onNodeWithText("追剧日历").assertExists()
        compose.onNodeWithText("全部").performClick()
        compose.onNode(hasSetTextAction()).performTextInput("电台")
        awaitCondition { compose.onAllNodesWithText("追剧日历").fetchSemanticsNodes().isEmpty() }
        compose.onNodeWithText("网络电台").assertExists()
    }

    /** #1828: a subscription added by its link installs all it carries at once, but never over an official plugin. */
    @Test
    fun aSubscriptionInstallsAllItCarriesButNotOverAnOfficialPlugin() {
        val url = "https://me.example/index.json"
        listOf("s1", "s2", "fake").forEach { plugins[it] = PluginMarketItem(it, "订阅插件$it", version = "1.0.0", source = url, replacesOfficial = it == "fake") }
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { PhonePluginMarketScreen(vm) {} } }
        awaitCondition { compose.onAllNodesWithText("插件订阅").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("插件订阅").performClick()
        compose.onAllNodes(hasSetTextAction()).onLast().performTextInput("{\"pluginMarketURLs\":[\"$url\"]}")
        compose.onNodeWithText("添加订阅").performClick()
        awaitCondition { compose.onAllNodesWithText("安装全部（2）").fetchSemanticsNodes().isNotEmpty() }
        assertTrue(saved, "\"pluginMarketURLs\":[\"$url\"]" in saved)

        compose.onNodeWithText("安装全部（2）").performClick()
        awaitCondition { vm.toast?.message == "已安装 2 个插件" }
        assertEquals(listOf("install s1", "install s2"), requests.filter { it.startsWith("install") })
    }

    @Test
    fun installsAPluginFromALocalFile() {
        val vm = createReadyVm()
        val uri = Uri.parse("content://files/mine.zip")
        shadowOf(compose.activity.contentResolver).registerInputStream(uri, "PK-package".byteInputStream())
        val picker = object : ActivityResultRegistryOwner {
            override val activityResultRegistry = object : ActivityResultRegistry() {
                override fun <I, O> onLaunch(requestCode: Int, contract: ActivityResultContract<I, O>, input: I, options: ActivityOptionsCompat?) {
                    dispatchResult(requestCode, uri)
                }
            }
        }
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalActivityResultRegistryOwner provides picker) { PhonePluginMarketScreen(vm, onBack = {}) }
        }
        compose.onNodeWithText("从本地文件安装（.zip）").performClick()
        awaitCondition { vm.toast?.message == "已安装「我的插件」" && "modes" in requests }
        assertTrue("file PK-package" in requests)
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("我的插件"))
        compose.onNodeWithText("我的插件").assertExists()
    }

    @OptIn(ExperimentalTestApi::class)
    @Test @Config(qualifiers = "w1280dp-h720dp-land-xhdpi")
    fun tvRemoteInstallsUpdatesAndUninstallsFromPlatformAccounts() {
        val vm = createReadyVm()
        vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { SettingsPane(vm) } }
        compose.onNodeWithText("插件市场").performClick()
        awaitCondition { compose.onAllNodesWithText("网络电台").fetchSemanticsNodes().isNotEmpty() }
        fun press(key: Key) {
            compose.onNode(isDialog()).performKeyInput { pressKey(key) }
            compose.idleMain()
        }
        fun hasTextNow(text: String) = compose.onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isNotEmpty()
        compose.onNodeWithText("全部").assertIsFocused()
        val before = requests.count { it == "modes" }
        press(Key.DirectionDown)
        press(Key.DirectionDown)
        compose.onNodeWithText("网络电台").assertIsFocused()
        press(Key.DirectionCenter)
        awaitCondition { hasTextNow("已安装 v0.3.0") && requests.count { it == "modes" } > before }
        assertEquals("已安装「网络电台」", vm.toast?.message)
        press(Key.DirectionCenter)
        compose.onNodeWithText("再次按确定卸载").assertExists()
        press(Key.DirectionCenter)
        awaitCondition { "uninstall radio" in requests && requests.count { it == "modes" } >= before + 2 && !hasTextNow("已安装 v0.3.0") }
        press(Key.DirectionUp)
        press(Key.DirectionUp)
        compose.onNodeWithText("可更新").performClick()
        compose.onNodeWithText("网络电台").assertDoesNotExist()
        compose.onNodeWithText("更新").performClick()
        awaitCondition { "install calendar" in requests && hasTextNow("暂无符合条件的插件") }
        compose.onNodeWithText("可更新").assertIsFocused()
        press(Key.DirectionRight)
        compose.onNodeWithText("未安装").assertIsFocused()
        press(Key.DirectionLeft)
        compose.onNodeWithText("可更新").assertIsFocused()
        press(Key.Back)
        awaitCondition { !hasTextNow("可更新") }
        compose.onNodeWithText("插件市场").assertIsFocused()
    }

    @Test @Config(qualifiers = "w960dp-h540dp-land-xhdpi")
    fun tvMarketCanRetryAFailedLoad() {
        val vm = createReadyVm()
        failMarket = true
        vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { SettingsPane(vm) } }
        compose.onNodeWithText("插件市场").performClick()
        awaitCondition { compose.onAllNodesWithText("重试").fetchSemanticsNodes().isNotEmpty() }
        failMarket = false
        compose.onNodeWithText("重试").performClick()
        awaitCondition { compose.onAllNodesWithText(longName).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("全部").assertIsFocused()
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun createReadyVm(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        awaitCondition { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }
}
