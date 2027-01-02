package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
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

/** #1987: 红果's 我的 has the lists of its own app, and every one of them opens. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoMe1987Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val deleted = mutableSetOf<String>()

    @After fun stop() = core.stop()

    private fun drama(id: String, title: String, episode: Int, total: Int, extra: String = "") =
        """{"source":"hongguo","id":"$id","title":"$title","subtitle":"看到第${episode}集","aspect":"3:4","isVertical":true,"episode":$episode,"totalEpisodes":$total,"extra":{"contentTypeLabel":"漫剧"$extra}}"""

    private fun open(signedIn: Boolean = true): AppViewModel {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"category","title":"分类","kind":"grid"}]}""")
                "/api/v1/modes/hongguo/me" -> PhoneTestCore.json("""{"id":"1","name":"追剧的阿岚"}""")
                "/api/v1/hub/history" -> {
                    if (req.method == "DELETE") deleted += url.queryParameter("id").orEmpty()
                    PhoneTestCore.json("""{"items":[]}""")
                }
                "/api/v1/modes/hongguo/feed" -> {
                    val done = url.query.orEmpty().contains("done")
                    val items = when (url.queryParameter("channel")) {
                        "me:history" -> listOf(drama("h1", "雪山来信", 1, 200), drama("h2", "边关旧事", 3, 192), drama("h3", "听风的茶馆", 194, 194)).filterIndexed { i, _ -> !done || i == 2 }
                            .filterNot { card -> deleted.any { "\"id\":\"$it\"" in card } }
                        "me:favorites" -> listOf(drama("f1", "收藏的剧", 2, 80))
                        "me:updates" -> listOf(drama("u1", "有更新的剧", 40, 45, ""","update":"更新至45集""""))
                        "me:reservations" -> listOf("""{"source":"hongguo","id":"reservation:5","title":"还没上线的剧","badge":"已预约","subtitle":"1月8日上线","aspect":"3:4","extra":{"isReservation":true,"reservationOnly":true,"subscribeItemId":"5"}}""")
                        "me:producers" -> listOf("""{"source":"hongguo","id":"author:producer:9","title":"晨光影业","author":"晨光影业","authorId":"producer:9","aspect":"1:1","extra":{"kind":"user","followed":true}}""")
                        else -> emptyList()
                    }
                    PhoneTestCore.json("""{"items":[${items.joinToString()}]}""")
                }
                else -> null
            }
        }
        core.start()
        val vm = core.readyVm(Mode.HONGGUO)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        core.setState(vm, "auth", AuthStatus(mapOf("hongguo" to AuthModeStatus(signedIn = signedIn, multiAccount = true))))
        compose.onAllNodesWithText("我的").onLast().performClick()
        ready(vm, "history")
        return vm
    }

    private fun ready(vm: AppViewModel, list: String) {
        core.await { vm.feeds["hongguo/me:$list"]?.let { it.load is Load.Ready && !it.refreshing } == true }
        compose.waitForIdle()
    }

    @Test fun theAccountAndEveryListShowAndOpen() {
        val vm = open()
        core.await { vm.myPage.profiles[Mode.HONGGUO] is Load.Ready }
        compose.waitForIdle()
        compose.onNodeWithText("追剧的阿岚").assertIsDisplayed()
        compose.onNodeWithText("账号管理").assertIsDisplayed()
        compose.onNodeWithText("雪山来信").assertIsDisplayed()
        compose.saveUiCapture("1987-history")

        compose.onNodeWithText("收藏").performClick()
        ready(vm, "favorites")
        compose.onNodeWithText("收藏的剧").assertIsDisplayed()
        compose.onNodeWithText("追更").performClick()
        ready(vm, "updates")
        compose.onNodeWithText("有更新的剧").assertIsDisplayed()
        compose.saveUiCapture("1987-updates")
        compose.onNodeWithText("预约").performClick()
        ready(vm, "reservations")
        compose.onNodeWithText("还没上线的剧").assertIsDisplayed()
        compose.saveUiCapture("1987-reservations")
        compose.onNodeWithText("出品方").performClick()
        ready(vm, "producers")
        compose.onNodeWithText("晨光影业").performClick()
        compose.waitForIdle()
        assertEquals("producer:9", vm.creator?.authorId)
    }

    @Test fun aDramaPlaysFromTheHistory() {
        open()
        compose.onNodeWithText("边关旧事").performClick()
        core.await { core.requests.any { it.first.requestUrl!!.encodedPath == "/api/v1/play" && "\"h2\"" in it.second } }
    }

    @Test fun statusSearchAndEditNarrowTheHistory() {
        val vm = open()
        compose.onNodeWithText("已看完").performClick()
        ready(vm, "history")
        compose.onNodeWithText("听风的茶馆").assertIsDisplayed()
        compose.onNodeWithText("雪山来信").assertDoesNotExist()
        compose.onNodeWithText("全部").performClick()
        ready(vm, "history")

        compose.onNodeWithContentDescription("搜这个列表里的剧名").performClick()
        compose.onNode(hasSetTextAction()).performTextInput("边关")
        compose.waitForIdle()
        compose.onNodeWithText("雪山来信").assertDoesNotExist()
        compose.onNodeWithContentDescription("搜这个列表里的剧名").performClick()
        compose.waitForIdle()

        compose.onNodeWithText("编辑").performClick()
        compose.onNodeWithText("雪山来信").performClick()
        compose.onNodeWithText("听风的茶馆").performClick()
        compose.waitForIdle()
        compose.saveUiCapture("1987-edit")
        compose.onNodeWithText("删除 2 条记录").performClick()
        core.await { deleted.size == 2 }
        ready(vm, "history")
        assertEquals(setOf("h1", "h3"), deleted)
        core.await { vm.feeds["hongguo/me:history"]?.load?.valueOrNull?.items?.map { it.id } == listOf("h2") }
    }

    @Test fun signedOutThisDevicesHistoryStillShows() {
        open(signedIn = false)
        compose.onNodeWithText("登录").assertIsDisplayed()
        compose.onNodeWithText("雪山来信").assertIsDisplayed()
        assertTrue(core.paths().none { it == "/api/v1/modes/hongguo/me" })
        compose.saveUiCapture("1987-signed-out")
    }
}
