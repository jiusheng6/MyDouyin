package dev.margbug.mydouyin.tv.core

import dev.margbug.mydouyin.tv.ui.phone.CookiePaste
import dev.margbug.mydouyin.tv.ui.phone.LoginMethod
import dev.margbug.mydouyin.tv.ui.phone.loginMethodsFor
import dev.margbug.mydouyin.tv.ui.phone.parseCookiePaste
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TwitterWebLoginTest {
    @Test
    fun twitterSiteRegistrationAndNavigationAllowlist() {
        val twitterMode = Mode.of("twitter")
        assertEquals(WebLoginSite.TWITTER, WebLoginSite.forMode(twitterMode))
        assertEquals("x.com", WebLoginSite.TWITTER.domain)
        assertEquals(setOf("twitter.com"), WebLoginSite.TWITTER.extraDomains)
        assertEquals("https://x.com/i/flow/login?redirect_after_login=%2F", WebLoginSite.TWITTER.loginUrl)
        assertEquals("https://x.com/", WebLoginSite.TWITTER.cookieUrl)
        assertEquals(setOf("auth_token", "ct0"), WebLoginSite.TWITTER.requiredCookies)

        assertTrue(WebLoginSite.TWITTER.allowsNavigation("https://x.com/i/flow/login"))
        assertTrue(WebLoginSite.TWITTER.allowsNavigation("https://x.com/"))
        assertTrue(WebLoginSite.TWITTER.allowsNavigation("https://api.x.com/graphql/123/HomeTimeline"))
        assertTrue(WebLoginSite.TWITTER.allowsNavigation("https://twitter.com/login"))
        assertTrue(WebLoginSite.TWITTER.allowsNavigation("https://mobile.twitter.com/i/flow/login"))

        assertFalse(WebLoginSite.TWITTER.allowsNavigation("http://x.com/"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("http://twitter.com/login"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("https://fakex.com/"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("https://x.com.evil.test/"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("https://faketwitter.com/"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("https://twitter.com.evil.test/"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("https://evil.test@x.com/"))
        assertFalse(WebLoginSite.TWITTER.allowsNavigation("https://x.com:8443/i/flow/login"))
    }

    @Test
    fun twitterImportRequiresBothAuthTokenAndCt0() {
        // Guest ct0 before sign-in must not trigger import.
        assertNull(WebLoginSite.TWITTER.cookiesForImport("ct0=guest_csrf; gt=123"))
        assertNull(WebLoginSite.TWITTER.sessionKey("ct0=guest_csrf; gt=123"))

        // auth_token alone without ct0 must not trigger import.
        assertNull(WebLoginSite.TWITTER.cookiesForImport("auth_token=abc"))
        assertNull(WebLoginSite.TWITTER.cookiesForImport("auth_token=abc; ct0="))

        // Both auth_token and ct0 present returns the full parsed cookie list.
        val cookies = requireNotNull(WebLoginSite.TWITTER.cookiesForImport("auth_token=abc; ct0=csrf; twid=u%3D1"))
        assertEquals(listOf("auth_token", "ct0", "twid"), cookies.map { it.name })
        assertEquals(listOf("abc", "csrf", "u%3D1"), cookies.map { it.value })

        // Session key reflects ct0 rotation so auto-login retries if ct0 rotates after auth_token appears.
        val key1 = WebLoginSite.TWITTER.sessionKey("auth_token=abc; ct0=guest_csrf")
        val key2 = WebLoginSite.TWITTER.sessionKey("auth_token=abc; ct0=rotated_csrf")
        assertNotNull(key1)
        assertNotNull(key2)
        assertNotEquals(key1, key2)
    }

    @Test
    fun twitterPluginOffersWebAndCookieLoginMethods() {
        val twitterMode = Mode.of("twitter")
        val info = ModeInfo(
            id = twitterMode,
            name = "MyTwitter",
            label = "推特",
            capabilities = listOf("home", "search", "cookie_auth"),
            isPlugin = true,
        )
        assertEquals(
            listOf(LoginMethod.WEB, LoginMethod.COOKIE, LoginMethod.COMPANION),
            loginMethodsFor(twitterMode, info, AuthModeStatus()),
        )
        assertEquals(
            listOf(LoginMethod.WEB, LoginMethod.COOKIE, LoginMethod.COMPANION),
            loginMethodsFor(twitterMode, info, AuthModeStatus(canImport = true)),
        )
    }

    @Test
    fun parseCookiePasteHandlesNetscapeCookiesTxt() {
        val nowSec = 1_750_000_000L
        val netscape = """
            # Netscape HTTP Cookie File
            #HttpOnly_.x.com	TRUE	/	TRUE	1893456000	auth_token	tok123
            .x.com	TRUE	/	TRUE	1893456000	ct0	csrf456
            .twitter.com	TRUE	/	FALSE	0	twid	u%3D42
            .x.com	TRUE	/	TRUE	1700000000	expired_tok	stale
        """.trimIndent()

        val parsed = parseCookiePaste(netscape, nowSec = nowSec)
        assertTrue(parsed is CookiePaste.Json)
        val cookies = (parsed as CookiePaste.Json).cookies
        assertEquals(3, cookies.size)

        assertEquals("auth_token", cookies[0].name)
        assertEquals("tok123", cookies[0].value)
        assertEquals(".x.com", cookies[0].domain)
        assertEquals("/", cookies[0].path)
        assertEquals(1_893_456_000L, cookies[0].expires)
        assertEquals(true, cookies[0].secure)
        assertEquals(true, cookies[0].httpOnly)

        assertEquals("ct0", cookies[1].name)
        assertEquals("csrf456", cookies[1].value)
        assertEquals(".x.com", cookies[1].domain)
        assertEquals(true, cookies[1].secure)
        assertEquals(false, cookies[1].httpOnly)

        assertEquals("twid", cookies[2].name)
        assertEquals("u%3D42", cookies[2].value)
        assertEquals(".twitter.com", cookies[2].domain)
        assertEquals(0L, cookies[2].expires)
        assertEquals(false, cookies[2].secure)
        assertEquals(false, cookies[2].httpOnly)

        // All-expired cookies.txt must be Invalid rather than falling through to Cookie header parsing.
        val allExpired = "#HttpOnly_.x.com\tTRUE\t/\tTRUE\t1700000000\tauth_token\tabc=def"
        assertEquals(CookiePaste.Invalid, parseCookiePaste(allExpired, nowSec = nowSec))
    }
}
