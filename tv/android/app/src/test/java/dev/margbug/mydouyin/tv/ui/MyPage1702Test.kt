package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextReplacement
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.Mode
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1702: 我的 shows the user's own page, edits it, and offers only the privacy settings the core says can be changed. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class MyPage1702Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @After fun stop() = core.stop()

    private fun posted(path: String) = core.requests.filter { it.first.method == "POST" && it.first.requestUrl!!.encodedPath == path }.map { it.second }

    private fun open(): AppViewModel {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/modes/douyin/me" -> PhoneTestCore.json(
                    if (req.method == "POST") """{"note":"审核通过后展示"}"""
                    else """{"id":"MS4","name":"阿岚","handle":"alan_sea","signature":"在海边拍日落的人\n偶尔写点东西","place":"浙江","followers":12800,"following":36,"likes":985000,"maxName":20,"maxSignature":242}""",
                )
                "/api/v1/modes/tiktok/me" -> PhoneTestCore.json("""{"id":"MS5","name":"Alan by the sea","handle":"alan.sea","followers":52,"following":8,"likes":301,"maxName":30,"maxSignature":80}""")
                "/api/v1/modes/douyin/privacy" -> PhoneTestCore.json(
                    if (req.method == "POST") """{"key":"online_status","value":4}"""
                    else """{"settings":[{"key":"online_status","value":1,"options":[1,4]},{"key":"recommend_visibility","value":0,"options":[0,1]},
                        {"key":"view_history_permission","value":1,"options":[1,0]},{"key":"freq_visit_perm","value":0,"options":[1,0]},{"key":"webcast_records","value":1,"options":[1,0]}]}""",
                )
                "/api/v1/modes/tiktok/privacy" -> PhoneTestCore.json(
                    """{"settings":[{"key":"private_account","value":0,"options":[1,0]},{"key":"comment","value":2,"options":[0,1,3]},{"key":"dm_setting_others","value":2,"options":[1,2,3]}]}""",
                )
                "/api/v1/modes/douyin/feed", "/api/v1/modes/tiktok/feed" -> {
                    val list = url.queryParameter("channel")
                    PhoneTestCore.json("""{"items":[${(1..7).joinToString { """{"source":"${url.pathSegments[3]}","id":"$list-$it","title":"$list 第 $it 条","aspect":"9:16","extra":{"likes":${it * 1370}}}""" }}]}""")
                }
                else -> null
            }
        }
        core.start()
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        core.setState(vm, "auth", AuthStatus(mapOf("douyin" to AuthModeStatus(signedIn = true, multiAccount = true), "tiktok" to AuthModeStatus(signedIn = true))))
        compose.onAllNodesWithText("我的").onLast().performClick()
        compose.onNodeWithText(Mode.DOUYIN.fallbackLabel).performClick()
        core.await { vm.myPage.profiles[Mode.DOUYIN] is Load.Ready && vm.feeds["douyin/me:posts"]?.load is Load.Ready }
        return vm
    }

    @Test fun theirPageShowsAndSavesOnlyWhatChanged() {
        val vm = open()
        compose.onNodeWithText("阿岚").assertExists()
        compose.onNodeWithText("抖音号：alan_sea · IP：浙江").assertExists()
        compose.saveUiCapture("1702-me")
        compose.onNodeWithText("喜欢").performClick()
        core.await { vm.feeds["douyin/me:likes"]?.load is Load.Ready }

        compose.onNodeWithText("编辑资料").performClick()
        compose.waitForIdle()
        compose.saveUiCapture("1702-edit")
        compose.onNode(hasSetTextAction() and hasText("阿岚")).performTextReplacement("岚")
        compose.onNodeWithText("保存").performClick()
        core.await { vm.toast?.message == "审核通过后展示" }
        assertEquals(listOf("""{"name":"岚"}"""), posted("/api/v1/modes/douyin/me"))
    }

    @Test fun privacyListsWhatThePlatformOffersOnEach() {
        val vm = open()
        compose.onNodeWithText("隐私设置").performClick()
        core.await { vm.myPage.privacy[Mode.DOUYIN] is Load.Ready }
        compose.onNodeWithText("谁可以评论").assertDoesNotExist()
        compose.saveUiCapture("1702-privacy-douyin")
        compose.onNodeWithText("在线状态").performClick()
        compose.onNodeWithText("不展示").performClick()
        core.await { posted("/api/v1/modes/douyin/privacy").isNotEmpty() }
        assertEquals("""{"key":"online_status","value":4}""", posted("/api/v1/modes/douyin/privacy").single())
        core.await { (vm.myPage.privacy[Mode.DOUYIN] as Load.Ready).value.first().value == 4 }

        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithText(Mode.TIKTOK.fallbackLabel).performClick()
        core.await { vm.myPage.profiles[Mode.TIKTOK] is Load.Ready && vm.feeds["tiktok/me:posts"]?.load is Load.Ready }
        compose.saveUiCapture("1702-me-tiktok")
        compose.onNodeWithText("隐私设置").performClick()
        core.await { vm.myPage.privacy[Mode.TIKTOK] is Load.Ready }
        compose.onNodeWithText("谁可以评论").assertExists()
        compose.onAllNodesWithText("其他").onFirst().assertExists() // a value the page has no name for
        assertTrue(core.paths().none { it == "/api/v1/modes/bili/me" })
        compose.saveUiCapture("1702-privacy-tiktok")
    }
}
