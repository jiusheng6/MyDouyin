package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.Mode
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #2009: 我的 opens on the platform being browsed, and not always on Douyin. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MyPageFollowsPlatform2009Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @After fun stop() = core.stop()

    private fun open(mode: Mode): AppViewModel {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json(
                    """{"channels":[{"id":"home","title":"首页","kind":"grid"},{"id":"hot","title":"热门","kind":"grid"},{"id":"mine","title":"我的","kind":"mine"}]}""",
                )
                "/api/v1/modes/tvbox/channels" -> PhoneTestCore.json(
                    """{"channels":[{"id":"discover","title":"影视首页","kind":"shelves"},{"id":"library","title":"全部影片","kind":"grid"},{"id":"sources","title":"片源","kind":"sources"}]}""",
                )
                "/api/v1/modes/tiktok/channels" -> PhoneTestCore.json("""{"channels":[{"id":"following","title":"关注","kind":"grid"}]}""")
                "/api/v1/modes/tiktok/me" -> PhoneTestCore.json("""{"id":"MS5","name":"Alan by the sea","handle":"alan.sea","followers":52,"following":8,"likes":301}""")
                "/api/v1/hub/history" -> PhoneTestCore.json(
                    """{"items":[{"source":"bili","id":"BV1","title":"山里的早餐","author":"阿木","aspect":"16:9","durationSec":600,"progressSec":200},
                        {"source":"youtube","id":"yt1","title":"别的平台看过的","aspect":"16:9"},{"source":"bili","id":"BV2","title":"修一台老相机","author":"老陈","aspect":"16:9","durationSec":900}]}""",
                )
                else -> null
            }
        }
        core.start()
        val vm = core.readyVm(mode)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        core.setState(
            vm, "auth",
            AuthStatus(mapOf("bili" to AuthModeStatus(signedIn = true, account = "海边的阿岚"), "tiktok" to AuthModeStatus(signedIn = true), "douyin" to AuthModeStatus(signedIn = true))),
        )
        return vm
    }

    private fun tapMe() {
        compose.onAllNodesWithText("我的").onLast().performClick()
        compose.waitForIdle()
    }

    @Test fun bilisOwnContentAndHistoryAreThereWithBiliBrowsed() {
        val vm = open(Mode.BILI)
        tapMe()
        core.await { vm.history.valueOrNull?.size == 3 }
        compose.onNodeWithText("海边的阿岚").assertIsDisplayed()
        compose.onNodeWithText("账号管理").assertIsDisplayed()
        compose.onNodeWithText("山里的早餐").assertIsDisplayed()
        compose.onNodeWithText("别的平台看过的").assertDoesNotExist()
        compose.onNodeWithText("热门").assertDoesNotExist()
        compose.saveUiCapture("2009-me-bili")

        compose.onNodeWithText("收藏与记录").performClick()
        compose.waitForIdle()
        assertEquals(Page.FEED to "mine", vm.page to vm.channelId)
    }

    @Test fun aWholePageShowsForTikTokAndItFollowsTheNextPlatform() {
        val vm = open(Mode.TIKTOK)
        tapMe()
        core.await { vm.myPage.profiles[Mode.TIKTOK] is Load.Ready }
        compose.onNodeWithText("Alan by the sea").assertIsDisplayed()
        compose.saveUiCapture("2009-me-tiktok")
        compose.onNodeWithText(Mode.DOUYIN.fallbackLabel).performClick() // a look at another one
        assertEquals(Mode.DOUYIN, vm.myPage.mode)

        compose.runOnUiThread { vm.selectMode(Mode.TVBOX) }
        core.await { vm.channels is Load.Ready }
        tapMe()
        assertEquals(Mode.TVBOX, vm.myPage.mode)
        compose.onNodeWithText("这个平台不需要登录").assertIsDisplayed()
        compose.onNodeWithText("片源").assertIsDisplayed()
        compose.onNodeWithText("全部影片").assertDoesNotExist()
        compose.saveUiCapture("2009-me-tvbox")
    }
}
