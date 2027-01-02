package dev.margbug.mydouyin.tv.ui

import android.webkit.CookieManager
import android.net.Uri
import android.webkit.ValueCallback
import android.webkit.WebResourceRequest
import android.webkit.WebView
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.WebLogin
import dev.margbug.mydouyin.tv.ui.phone.LoginMethod
import java.time.Duration
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.Implementation
import org.robolectric.annotation.Implements
import org.robolectric.annotation.RealObject
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowWebView

/** A page that keeps its login as [token] in its storage. */
@Implements(WebView::class)
class TokenPage : ShadowWebView() {
    @RealObject private lateinit var view: WebView

    init {
        last = this
    }

    @Implementation
    override fun evaluateJavascript(script: String, callback: ValueCallback<String>?) {
        callback?.onReceiveValue("\"$token\"")
    }

    fun answerTo(url: String, mainFrame: Boolean = false) = webViewClient.shouldInterceptRequest(view, object : WebResourceRequest {
        override fun getUrl(): Uri = Uri.parse(url)
        override fun isForMainFrame() = mainFrame
        override fun isRedirect() = false
        override fun hasGesture() = false
        override fun getMethod() = "GET"
        override fun getRequestHeaders() = emptyMap<String, String>()
    })

    fun finishLoading() = webViewClient.onPageFinished(view, view.url)

    companion object {
        @Volatile var token = ""
        var last: TokenPage? = null
    }
}

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class WebLoginSheetTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val cookies get() = CookieManager.getInstance()
    private val xhs = Mode.of("xhs")

    @Before fun setUp() {
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/auth/live/qr/start" -> PhoneTestCore.json("""{"sessionId":"huya-1","qrUrl":"https://huya.example/1","expiresInSec":180}""")
                "/api/v1/auth/xhs/import" ->
                    if ("visitor" in body) PhoneTestCore.json("""{"error":{"code":"bad_request","message":"是访客"}}""", 400)
                    else PhoneTestCore.json("""{"signedIn":true}""")
                "/api/v1/auth/live/import", "/api/v1/auth/renren/import", "/api/v1/auth/notes/import" -> PhoneTestCore.json("""{"signedIn":true}""")
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() {
        core.stop()
        cookies.removeAllCookies(null)
    }

    private fun open(isTv: Boolean = false): AppViewModel {
        val vm = core.readyVm(Mode.BILI)
        vm.listWebLogins()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides isTv) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        return vm
    }

    private fun imports(mode: Mode) = core.requests.filter { it.first.requestUrl!!.encodedPath == "/api/v1/auth/${mode.id}/import" }.map { it.second }

    /** Lets the sheet's watch look several times. */
    private fun watch() = repeat(4) {
        compose.mainClock.advanceTimeBy(1_600)
        ShadowLooper.idleMainLooper()
        compose.idleMain()
    }

    @Test fun myLiveListsAWebLoginPerPlatformAndTheCompanionLast() {
        val vm = open()
        core.setState(vm, "auth", AuthStatus(mapOf("live" to AuthModeStatus(canImport = true))))
        compose.runMain { vm.startLogin(Mode.LIVE, preferWeb = true) }
        val rows = listOf("虎牙扫码登录", "斗鱼扫码登录", "虎牙网页登录", "斗鱼网页登录", LoginMethod.COOKIE.label, LoginMethod.COMPANION.label)
        val tops = rows.map { compose.onNodeWithText(it).getUnclippedBoundsInRoot().top }
        assertEquals(tops.sorted(), tops)
        compose.onNodeWithText("斗鱼网页登录").performClick()
        core.await { vm.webLogin != null }
        assertEquals(douyuWebLogin, vm.webLogin?.page)
    }

    @Test @Config(qualifiers = "w960dp-h540dp-land-xhdpi")
    fun aTvSignsInToHuyaByItsOwnQrCode() {
        val vm = open(isTv = true)
        compose.runMain { vm.startLogin(Mode.LIVE) }
        core.await { vm.phoneRemoteLoginMode == Mode.LIVE }
        compose.onNodeWithText("虎牙扫码登录").performClick()
        core.await { vm.login?.start is Load.Ready }
        val starts = core.requests.filter { it.first.requestUrl!!.encodedPath == "/api/v1/auth/live/qr/start" }.map { it.second }
        assertEquals(listOf("""{"site":"huya"}"""), starts)
        assertNull(vm.phoneRemoteLoginMode)
    }

    @Test @Config(qualifiers = "w960dp-h540dp-land-xhdpi")
    fun aTvOffersTheWebLoginsBesideThePhoneImport() {
        val vm = open(isTv = true)
        compose.runMain { vm.startLogin(Mode.LIVE) }
        core.await { vm.phoneRemoteLoginMode == Mode.LIVE }
        compose.onNodeWithText("去桌面伴侣同步").assertExists()
        compose.onNodeWithText("斗鱼网页登录").assertExists()
        compose.onNodeWithText("虎牙网页登录").performClick()
        core.await { vm.webLogin != null }
        assertEquals(huyaWebLogin, vm.webLogin?.page)
        assertNull(vm.phoneRemoteLoginMode)
    }

    @Test fun huyaIsImportedOnceItsOtherCookiesAreThere() {
        val vm = open()
        compose.runMain { vm.startLogin(Mode.LIVE, page = huyaWebLogin) }
        compose.onNodeWithText(huyaWebLogin.hint).assertIsDisplayed()
        watch()
        cookies.setCookie("https://www.huya.com/", "udb_n=1; Domain=.huya.com; Path=/")
        compose.mainClock.advanceTimeBy(1_600)
        compose.idleMain()
        assertEquals(true, vm.webLogin?.importing)
        assertEquals(emptyList<String>(), imports(Mode.LIVE))
        cookies.setCookie("https://www.huya.com/", "yyuid=7; Domain=.huya.com; Path=/")
        shadowOf(android.os.Looper.getMainLooper()).idleFor(Duration.ofSeconds(3))
        core.await { vm.webLogin == null }
        assertTrue(imports(Mode.LIVE).single(), "\"name\":\"yyuid\",\"value\":\"7\",\"domain\":\".huya.com\"" in imports(Mode.LIVE).single())
    }

    @Test fun aVisitorsSessionTurnedDownIsNoErrorAndTheUsersIsImported() {
        val vm = open()
        compose.runMain { vm.startLogin(xhs, preferWeb = true) }
        watch()
        cookies.setCookie("https://www.xiaohongshu.com/", "web_session=visitor; Domain=.xiaohongshu.com; Path=/")
        watch()
        core.await { imports(xhs).size == 1 && vm.webLogin?.importing == false }
        assertEquals("", vm.webLogin?.error)
        watch()
        assertEquals("the same one is not tried again", 1, imports(xhs).size)

        cookies.setCookie("https://www.xiaohongshu.com/", "web_session=user; Domain=.xiaohongshu.com; Path=/")
        watch()
        core.await { vm.webLogin == null }
        assertEquals(2, imports(xhs).size)
    }

    @Test @Config(shadows = [TokenPage::class])
    fun renrensTokenIsImportedOnceThePageHasOne() {
        TokenPage.token = ""
        val vm = open()
        compose.runMain { vm.startLogin(Mode.RENREN, preferWeb = true) }
        compose.idleMain()
        compose.runMain { requireNotNull(TokenPage.last).finishLoading() }
        watch()
        assertEquals(emptyList<String>(), imports(Mode.RENREN))
        TokenPage.token = "jwt"
        watch()
        core.await { vm.webLogin == null }
        assertEquals(listOf("""{"token":"jwt"}"""), imports(Mode.RENREN))
    }

    /** #1983: Instagram answered this blank frame with its login page, which no frame may show, so its captcha never came. */
    private fun metasCaptchaFrameIsAnsweredHere(isTv: Boolean) {
        val vm = open(isTv)
        val page = WebLogin(url = "https://www.instagram.com/accounts/login/", domains = listOf("instagram.com"), sessionCookies = listOf("sessionid"))
        compose.runMain { vm.startLogin(Mode.of("ins"), page = page) }
        compose.idleMain()
        val view = requireNotNull(TokenPage.last)
        val frame = "https://www.instagram.com/common/referer_frame.php?cb=1"
        val answer = requireNotNull(view.answerTo(frame))
        assertEquals("text/html", answer.mimeType)
        assertTrue("<body" in answer.data.reader().readText())
        for (url in listOf("https://www.instagram.com/accounts/login/", "https://www.fbsbx.com/captcha/arkose/iframe/", "https://evil.test/common/referer_frame.php")) {
            assertNull(url, view.answerTo(url))
        }
        assertNull("a page of its own", view.answerTo(frame, mainFrame = true))
    }

    @Test @Config(shadows = [TokenPage::class])
    fun metasCaptchaFrameIsAnsweredOnAPhone() = metasCaptchaFrameIsAnsweredHere(isTv = false)

    @Test @Config(shadows = [TokenPage::class], qualifiers = "w960dp-h540dp-land-xhdpi")
    fun metasCaptchaFrameIsAnsweredOnATv() = metasCaptchaFrameIsAnsweredHere(isTv = true)

    @Test fun aSiteNamingNoSessionCookieIsImportedOnlyWhenTheUserSaysSo() {
        val notes = Mode.of("notes")
        val vm = open()
        compose.runMain { vm.startLogin(notes, page = WebLogin(url = "https://notes.example/login", domains = listOf("notes.example"))) }
        cookies.setCookie("https://notes.example/", "id=1; Path=/")
        watch()
        assertEquals(emptyList<String>(), imports(notes))
        assertNotNull(vm.webLogin)
        compose.onNodeWithText("已完成登录").performClick()
        core.await { vm.webLogin == null }
        assertEquals(listOf("""[{"name":"id","value":"1"}]"""), imports(notes))
    }
}
