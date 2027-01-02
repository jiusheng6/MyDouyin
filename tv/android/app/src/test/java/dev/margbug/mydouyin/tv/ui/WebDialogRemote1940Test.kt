package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.graphics.Insets
import android.graphics.Rect
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.view.inputmethod.InputMethodManager
import android.webkit.CookieManager
import android.webkit.WebView
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import dev.margbug.mydouyin.tv.core.ComicSourceMeta
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.VerifyChallenge
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.annotation.Implementation
import org.robolectric.annotation.Implements
import org.robolectric.annotation.RealObject
import org.robolectric.shadows.ShadowDialog
import org.robolectric.shadows.ShadowWebView
import org.robolectric.util.ReflectionHelpers
import org.robolectric.util.ReflectionHelpers.ClassParameter

/** A page that takes the focus and scrolls with the arrows, so that they never lead out of it; other keys it leaves. */
@Implements(WebView::class)
class ScrollingPage : ShadowWebView() {
    @RealObject private lateinit var view: WebView

    // The provider that would hand these back to the view is Chromium's, which is not here.
    private fun plainView(method: String, vararg args: ClassParameter<*>): Boolean = ReflectionHelpers.callInstanceMethod(
        ReflectionHelpers.callConstructor(Class.forName("android.webkit.WebView\$PrivateAccess"), ClassParameter.from(WebView::class.java, view)),
        method, *args,
    )

    @Implementation
    fun requestFocus(direction: Int, rect: Rect?): Boolean =
        plainView("super_requestFocus", int(direction), ClassParameter.from(Rect::class.java, rect))

    @Implementation
    fun setFrame(left: Int, top: Int, right: Int, bottom: Int): Boolean =
        plainView("super_setFrame", int(left), int(top), int(right), int(bottom))

    private fun int(value: Int) = ClassParameter.from(Int::class.javaPrimitiveType, value)

    @Implementation
    fun dispatchKeyEvent(event: KeyEvent): Boolean = event.keyCode in KeyEvent.KEYCODE_DPAD_UP..KeyEvent.KEYCODE_DPAD_CENTER
}

/** #1940: with nothing but a remote, every dialog holding a web page can be left for its buttons, and gone back into. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi", shadows = [ScrollingPage::class])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class WebDialogRemote1940Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var refuseImport = false

    @Before fun setUp() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/auth/douyin/import" ->
                    if (refuseImport) PhoneTestCore.json("""{"error":{"code":"bad_request","message":"登录已失效"}}""", 400)
                    else PhoneTestCore.json("""{"signedIn":true}""")
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() {
        core.stop()
        CookieManager.getInstance().removeAllCookies(null)
    }

    private fun open(): AppViewModel {
        val vm = core.readyVm(Mode.BILI)
        vm.listWebLogins()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        return vm
    }

    private fun openDouyinLogin(): AppViewModel = open().also { vm ->
        compose.runMain { vm.startLogin(Mode.DOUYIN, page = douyinWebLogin) }
        compose.idleMain()
        standInPage()
    }

    private fun webViewIn(view: View): WebView? = when (view) {
        is WebView -> view
        is ViewGroup -> (0 until view.childCount).firstNotNullOfOrNull { webViewIn(view.getChildAt(it)) }
        else -> null
    }

    private fun page(): WebView = requireNotNull(webViewIn(ShadowDialog.getLatestDialog().window!!.decorView))

    /** The remote's focus goes into the page, as when a field in it is picked. */
    private fun standInPage() {
        compose.runMain {
            page().isFocusableInTouchMode = true
            assertTrue(page().requestFocus())
        }
        compose.idleMain()
    }

    /** A press as the window gets it from a remote. */
    private fun press(code: Int) {
        for (action in listOf(KeyEvent.ACTION_DOWN, KeyEvent.ACTION_UP)) {
            compose.runMain { ShadowDialog.getLatestDialog().window!!.decorView.rootView.dispatchKeyEvent(KeyEvent(action, code)) }
        }
        compose.idleMain()
    }

    /** Back to the buttons, ↑ into the same page, Back again, then Back closes. */
    private fun walk(first: String, isOpen: () -> Boolean) {
        val page = page()
        compose.onNodeWithText("按返回键选择下方按钮").assertIsDisplayed()
        press(KeyEvent.KEYCODE_BACK)
        assertTrue("the first Back keeps the page", isOpen())
        compose.onNodeWithText(first).assertIsFocused()
        assertFalse(page.isFocused)

        press(KeyEvent.KEYCODE_DPAD_UP)
        assertTrue("↑ goes back into the page", page.isFocused)
        assertSame(page, page())
        press(KeyEvent.KEYCODE_BACK)
        compose.onNodeWithText(first).assertIsFocused()
        assertTrue(isOpen())
        press(KeyEvent.KEYCODE_BACK)
        assertFalse("Back on the buttons closes", isOpen())
    }

    @Test fun aLoginPageIsLeftForItsButtonsAndClosedFromThem() {
        val vm = openDouyinLogin()
        walk("完成登录") { vm.webLogin != null }
    }

    @Test fun theArrowsChooseAndOnlyOkActs() {
        val vm = openDouyinLogin()
        press(KeyEvent.KEYCODE_BACK)
        compose.onNodeWithText("完成登录").assertIsFocused()
        compose.saveUiCapture("1940-login-actions") { compose.onNode(isDialog()) }
        press(KeyEvent.KEYCODE_DPAD_LEFT)
        compose.onNodeWithText("关闭").assertIsFocused()
        press(KeyEvent.KEYCODE_DPAD_RIGHT)
        compose.onNodeWithText("完成登录").assertIsFocused()
        assertNotNull(vm.webLogin)
        press(KeyEvent.KEYCODE_DPAD_LEFT)
        press(KeyEvent.KEYCODE_DPAD_CENTER)
        assertNull(vm.webLogin)
    }

    /** Signed in by a scan, then OK on 完成登录; a login turned down leaves the remote on the buttons. */
    @Test fun aScannedLoginIsFinishedByRemote() {
        val vm = openDouyinLogin()
        CookieManager.getInstance().setCookie("https://www.douyin.com/", "sessionid=1; Domain=.douyin.com; Path=/")
        refuseImport = true
        press(KeyEvent.KEYCODE_BACK)
        press(KeyEvent.KEYCODE_DPAD_CENTER)
        core.await { vm.webLogin?.importing == false && vm.webLogin?.error?.isNotEmpty() == true }
        compose.idleMain()
        compose.onNodeWithText("完成登录").assertIsFocused()

        refuseImport = false
        press(KeyEvent.KEYCODE_DPAD_CENTER)
        core.await { vm.webLogin == null }
        assertEquals(2, core.requests.count { it.first.requestUrl!!.encodedPath == "/api/v1/auth/douyin/import" })
    }

    @Test fun backPutsTheKeyboardAwayBeforeLeavingThePage() {
        val vm = openDouyinLogin()
        val keyboard = shadowOf(compose.activity.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager)
        fun keyboardShown(shown: Boolean) = compose.runMain {
            val root = ReflectionHelpers.callInstanceMethod<Any>(page(), "getViewRootImpl")
            val insets = WindowInsets.Builder().setInsets(WindowInsets.Type.ime(), Insets.of(0, 0, 0, if (shown) 400 else 0))
                .setVisible(WindowInsets.Type.ime(), shown).build()
            ReflectionHelpers.setField(root, "mLastWindowInsets", insets)
        }
        compose.runMain { (compose.activity.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager).showSoftInput(page(), 0) }
        keyboardShown(true)
        press(KeyEvent.KEYCODE_BACK)
        assertFalse(keyboard.isSoftInputVisible)
        assertTrue("still in the field", page().isFocused)
        keyboardShown(false)
        press(KeyEvent.KEYCODE_BACK)
        compose.onNodeWithText("完成登录").assertIsFocused()
        assertNotNull(vm.webLogin)
    }

    @Test fun aVerificationPageWorksTheSame() {
        val vm = open()
        compose.runMain { vm.startVerification(Mode.DOUYIN, VerifyChallenge("https://www.douyin.com/user/self", "https://www.douyin.com/x")) {} }
        compose.idleMain()
        standInPage()
        compose.saveUiCapture("1940-verify-page") { compose.onNode(isDialog()) }
        walk("关闭") { vm.verification != null }
    }

    @Test fun aComicSourcesLoginPageWorksTheSame() {
        var open = true
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                MyDouyinTvTheme(accentOf(Mode.BILI, null)) {
                    ComicWebViewDialog(ComicSourceMeta(key = "k", name = "漫源"), "https://comic.example/login", { open = false }, {}, { _, _, _ -> })
                }
            }
        }
        compose.idleMain()
        standInPage()
        compose.saveUiCapture("1940-comic-page") { compose.onNode(isDialog()) }
        walk("导入 Cookie 并完成") { open }
    }
}
