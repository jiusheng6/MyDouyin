package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreEvent
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** 预约 on the TV (#1942), by remote, against a core that keeps the account's 我的预约. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoReserve1942Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private var shown by mutableStateOf<AppViewModel?>(null)

    @Volatile private var signedIn = true
    private val upcoming = CopyOnWriteArrayList<MediaCard>()
    private val online = CopyOnWriteArrayList<MediaCard>()
    private val played = CopyOnWriteArrayList<String>()

    private val first = MediaCard(Mode.HONGGUO, "7001", "霜华记", totalEpisodes = 40, isVertical = true)
    private val second = MediaCard(
        Mode.HONGGUO, "7002", "霜华记", subtitle = "同系列 · 预计1月8日上线", badge = "待上线", isVertical = true,
        extra = buildJsonObject { put("adaptationKind", "season"); put("seasonLabel", "第2季"); put("reservationOnly", true) },
    )
    private val detail = Detail(
        card = first, description = "一场大雪埋下的旧案。", canCollect = true, related = listOf(second),
        routes = listOf(Route("route-0", "选集", List(40) { Episode(index = it, id = "e$it", title = "第${it + 1}集") })),
    )

    private fun listed(id: String, title: String, out: Boolean) = MediaCard(
        Mode.HONGGUO, id, title, subtitle = if (out) "" else "预计1月8日上线", badge = if (out) "已上线" else "已预约", isVertical = true,
        extra = buildJsonObject {
            put("isReservation", true); put("reservationOnline", out); put("subscribeItemId", id)
            if (!out) put("reservationOnly", true)
        },
    )

    /** 红果 releases what the account reserved. */
    private fun release() {
        online += upcoming.map { listed(it.id, it.title, out = true) }
        upcoming.clear()
    }

    @Before fun setUp() {
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"rank","title":"榜单","kind":"grid"},{"id":"track","title":"追剧","kind":"grid"}]}""")
                "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = if (url.queryParameter("channel") == "track") upcoming.toList() else listOf(first))))
                "/api/v1/modes/hongguo/detail" -> PhoneTestCore.json(CoreJson.encodeToString(detail))
                "/api/v1/play" -> {
                    played += CoreJson.decodeFromString<PlayRequest>(body).id
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s", Mode.HONGGUO, played.last(), streamUrl = "")))
                }
                "/api/v1/auth/status" -> PhoneTestCore.json(CoreJson.encodeToString(auth()))
                "/api/v1/hongguo/reservations" -> when {
                    !signedIn -> PhoneTestCore.json("""{"error":{"code":"need_login","message":"登录红果后才能预约","action":"login"}}""", 401)
                    req.method == "POST" -> {
                        if (second.id in body) upcoming += listed(second.id, second.title, out = false)
                        PhoneTestCore.json("""{"ok":true}""")
                    }
                    req.method == "DELETE" -> {
                        upcoming.removeAll { it.id == url.queryParameter("itemId") }
                        PhoneTestCore.json("""{"ok":true}""")
                    }
                    else -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = online + upcoming)))
                }
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun auth() = AuthStatus(modes = mapOf(Mode.HONGGUO.id to AuthModeStatus(signedIn = signedIn, account = "测试号")))

    /** The app started over on what it kept on the TV, in 红果; its first check of 我的预约 is in. */
    private fun launchApp(): AppViewModel {
        val asked = lists()
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        core.setState(vm, "auth", auth())
        if (shown == null) {
            shown = vm
            compose.setContent { shown?.let { key(it) { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(it) } } } }
        } else {
            compose.runMain { shown = vm }
        }
        core.await { vm.feeds["hongguo/rank"]?.load is Load.Ready && lists() > asked }
        settle()
        return vm
    }

    private fun lists() = core.requests.count { it.first.method == "GET" && it.first.requestUrl!!.encodedPath == "/api/v1/hongguo/reservations" }

    private fun settle() = repeat(6) {
        Thread.sleep(20)
        compose.idleMain()
    }

    private fun has(text: String) = compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        repeat(3) { compose.idleMain() }
    }

    private fun ok(label: String) {
        compose.onNode(hasText(label) and hasClickAction()).performSemanticsAction(SemanticsActions.RequestFocus)
        repeat(3) { compose.idleMain() }
        press(Key.DirectionCenter)
    }

    private fun openFirstSeason(vm: AppViewModel) {
        compose.runMain { vm.openDetail(first) }
        core.await { vm.detail?.load is Load.Ready }
        repeat(4) { compose.idleMain() }
    }

    @Test fun theNextSeasonIsReservedAndCancelledFromTheDetailPage() {
        val vm = launchApp()
        openFirstSeason(vm)
        compose.saveUiCapture("1942-detail")
        ok("第2季 · 预约上线提醒")
        assertTrue(has("霜华记 第2季") && has("上线时间：预计1月8日上线"))
        compose.onNode(hasText("确认预约") and hasClickAction()).assertIsFocused()
        compose.saveUiCapture("1942-reserve")

        press(Key.DirectionCenter)
        core.await { has("取消预约") }
        settle()
        assertEquals(listOf("7002"), upcoming.map { it.id })
        // One more OK by reflex leaves the dialog, not the reservation.
        compose.onNode(hasText("关闭") and hasClickAction()).assertIsFocused()
        core.await { has("已同步到红果「我的预约」，上线后会在电视上提醒你") }
        compose.saveUiCapture("1942-reserved")
        press(Key.DirectionCenter)
        assertEquals(RemoteState.DetailSheet, vm.remote)
        compose.saveUiCapture("1942-detail-reserved")

        ok("第2季 · 已预约")
        ok("取消预约")
        core.await { has("确认预约") }
        assertTrue(upcoming.isEmpty())
        press(Key.Back)
        assertTrue(has("第2季 · 预约上线提醒"))
    }

    @Test fun aReleaseWhileTheTvWasOffIsAnnouncedOnceAndPlaysOnOk() {
        val before = launchApp()
        openFirstSeason(before)
        ok("第2季 · 预约上线提醒")
        press(Key.DirectionCenter)
        core.await { has("取消预约") }
        settle()

        release()
        online += listed("6000", "早就上线的剧", out = true)
        val vm = launchApp()
        core.await { has("预约的短剧上线了") }
        settle()
        assertTrue("the drama and its season", has("霜华记 第2季"))
        assertTrue(!has("早就上线的剧"))
        compose.onNode(hasText("立即观看") and hasClickAction()).assertIsFocused()
        compose.saveUiCapture("1942-release")
        press(Key.DirectionCenter)
        core.await { "7002" in played }
        assertTrue(vm.remote is RemoteState.ShortFeed)

        launchApp()
        assertTrue("told once", !has("预约的短剧上线了"))
    }

    @Test fun severalReleasesShareOneReminderThatBackPutsAway() {
        upcoming += listOf(listed("7002", "霜华记 第二季", out = false), listed("7003", "长夜灯", out = false))
        launchApp()
        release()
        val vm = launchApp()
        core.await { has("预约的短剧上线了") }
        settle()
        assertTrue(has("霜华记 第二季") && has("长夜灯"))
        compose.saveUiCapture("1942-releases")
        press(Key.Back)
        assertTrue(!has("预约的短剧上线了"))
        assertTrue(vm.remote is RemoteState.Browse)
        launchApp()
        assertTrue(!has("预约的短剧上线了"))
    }

    @Test fun aReleaseWaitsForThePlayerToClose() {
        upcoming += listed("7003", "长夜灯", out = false)
        val vm = launchApp()
        compose.runMain { vm.intent(UiIntent.PlayShort) }
        release()
        val asked = lists()
        compose.runMain { vm.onResumed() }
        core.await { lists() > asked }
        settle()
        assertTrue(!has("预约的短剧上线了"))
        compose.runMain { vm.intent(UiIntent.ClosePlayer) }
        core.await { has("预约的短剧上线了") }
    }

    @Test fun aCancelledReservationIsNotAnnounced() {
        val card = listed("7003", "长夜灯", out = false)
        upcoming += card
        val vm = launchApp()
        compose.runMain { vm.deleteHongguoReservation(card) }
        core.await { upcoming.isEmpty() && vm.toast?.message == "已取消预约「长夜灯」" }
        online += listed("7003", "长夜灯", out = true)
        launchApp()
        assertTrue(!has("预约的短剧上线了"))
    }

    @Test fun okInMyReservationsCancelsAndTheRemoteStaysOnTheList() {
        upcoming += listOf(listed("7003", "长夜灯", out = false), listed("7004", "春山渡", out = false))
        val vm = launchApp()
        compose.runMain {
            vm.selectChannel(vm.channels.valueOrNull!!.first { it.id == "track" })
            vm.setFilter("track", "reservations")
            vm.intent(UiIntent.EnterContent)
        }
        core.await { has("长夜灯") }
        settle()
        fun stoodOn() = (vm.focusedTarget as? FocusedTarget.Card)?.card?.id
        repeat(4) { if (stoodOn() == null) press(Key.DirectionDown) }
        repeat(2) { if (stoodOn() != "7003") press(Key.DirectionLeft) }
        assertEquals("7003", stoodOn())
        press(Key.DirectionCenter)
        compose.onNode(hasText("取消预约") and hasClickAction()).assertIsFocused()
        press(Key.DirectionCenter)
        core.await { upcoming.size == 1 && !has("长夜灯") && vm.remote is RemoteState.Browse }
        settle()
        compose.onNode(isFocused()).assertExists()
        assertEquals("7004", stoodOn())
    }

    @Test fun fromThePlayerTheLoginComesBackToTheDramasPage() {
        signedIn = false
        val vm = launchApp()
        compose.runMain { vm.openCard(first) }
        core.await { "7001" in played }
        settle()
        compose.runMain { vm.playRelatedCard(second) }
        settle()
        assertTrue(vm.remote.let { it is RemoteState.Modal && it.returnTo is RemoteState.ShortFeed })
        ok("扫码登录红果")
        assertEquals(Mode.HONGGUO, vm.login?.mode)
        press(Key.Back)
        assertTrue(has("扫码登录红果"))
        press(Key.Back)
        assertEquals(RemoteState.DetailSheet, vm.remote)
        assertEquals("7001", vm.detail?.card?.id)
    }

    @Test fun signedOutTheDialogLeadsToTheLoginAndBack() {
        signedIn = false
        val vm = launchApp()
        openFirstSeason(vm)
        ok("第2季 · 预约上线提醒")
        compose.saveUiCapture("1942-signed-out")
        compose.onNode(hasText("扫码登录红果") and hasClickAction()).assertIsFocused()
        press(Key.DirectionCenter)
        assertEquals(Mode.HONGGUO, vm.login?.mode)

        signedIn = true
        compose.runMain {
            AppViewModel::class.java.getDeclaredMethod("onEvent", CoreEvent::class.java).apply { isAccessible = true }
                .invoke(vm, CoreEvent.AuthUpdated(Mode.HONGGUO, signedIn = true, account = "测试号"))
        }
        core.await { has("确认预约") && vm.detail?.load is Load.Ready }
        settle()
        compose.onNode(isFocused()).assertIsFocused()
        press(Key.DirectionCenter)
        core.await { upcoming.isNotEmpty() }
        settle()
        press(Key.Back)
        assertTrue("the page is still under it", has("第2季 · 已预约"))
    }
}
