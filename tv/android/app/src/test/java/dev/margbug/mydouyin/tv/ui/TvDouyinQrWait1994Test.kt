package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.util.concurrent.TimeUnit
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #1994: while a slow TV loads 抖音's code, the login says to wait, offers 网页登录 and leaves on 返回. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class TvDouyinQrWait1994Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val waiting = "正在加载二维码，较慢的设备可能要一分钟左右，请耐心等待；也可以改用「网页登录」"

    @Before fun setUp() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/auth/douyin/qr/start" -> PhoneTestCore.json("""{"sessionId":"q","expiresInSec":180,"pollIntervalSec":2,"hint":"打开抖音 App，点左上角的扫一扫"}""")
                "/api/v1/auth/douyin/qr/poll" -> PhoneTestCore.json("""{"status":"waiting","message":"$waiting"}""")
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() = core.stop()

    @Test fun theWaitIsExplainedAndBackLeavesIt() {
        val vm = core.readyVm(Mode.DOUYIN)
        core.setState(vm, "modes", vm.modes.filter { it.id != Mode.DOUYIN } + ModeInfo(Mode.DOUYIN, label = "抖音", webLogins = listOf(douyinWebLogin)))
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        compose.runMain { vm.startLogin(Mode.DOUYIN) }
        core.await {
            ShadowLooper.idleMainLooper(500, TimeUnit.MILLISECONDS)
            vm.login?.message == waiting
        }
        compose.onNodeWithText(waiting).assertIsDisplayed()
        compose.onNodeWithText("网页登录").assertIsDisplayed()
        compose.saveUiCapture("1994-waiting")
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.login == null }
        assertTrue(vm.remote is RemoteState.Browse)
    }
}
