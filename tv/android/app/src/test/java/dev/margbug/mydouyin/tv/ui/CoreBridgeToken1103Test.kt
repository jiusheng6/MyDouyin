package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.phone.PhoneSettingsScreen
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * #1103, #1123: on 0.4.5 the bridge check and the update check went out unsigned, so a core that checks its token, as
 * the real one does, answered 「token 无效」: 内核桥接状态 read 异常, 检查更新 failed and 重置内核连接 was never 就绪.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class CoreBridgeToken1103Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    @Before fun start() {
        core.start()
        // internal/core/server.go auth(): every /api/v1 call without the core's token gets a 401.
        core.route = { req, _ ->
            if (req.getHeader("Authorization") != "Bearer t") {
                PhoneTestCore.json("""{"error":{"code":"unauthorized","message":"token 无效","action":"none"}}""", code = 401)
            } else {
                when (req.requestUrl!!.encodedPath) {
                    "/api/v1/health" -> PhoneTestCore.json("""{"ok":true,"version":"0.4.5"}""")
                    "/api/v1/update" -> PhoneTestCore.json("""{"current":"0.4.5","latest":"0.4.5"}""")
                    else -> null
                }
            }
        }
    }

    @After fun stop() {
        compose.runOnIdle { vms.forEach { it.playback.close() } }
        core.stop()
    }

    @Test fun bridgeStatusUpdateCheckAndResetAreSignedWithTheCoresToken() {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }

        compose.setContent { PhoneSettingsScreen(vm) }
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("内核桥接状态"))
        core.await { compose.onAllNodes(hasText("正常")).fetchSemanticsNodes().isNotEmpty() }

        compose.onNodeWithText("检查更新").performClick()
        core.await { vm.update !is UpdateUi.Checking && vm.update !is UpdateUi.Idle }
        assertTrue("${vm.update}", vm.update is UpdateUi.Latest)

        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("重置内核连接"))
        compose.onNodeWithText("重置内核连接").performClick()
        core.await { vm.toast != null }
        assertEquals("内核连接已重置并恢复正常", vm.toast?.message)
    }
}
