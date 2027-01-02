package dev.margbug.mydouyin.tv.core

import android.webkit.CookieManager
import dev.margbug.mydouyin.tv.ui.douyinWebLogin
import dev.margbug.mydouyin.tv.ui.douyuWebLogin
import dev.margbug.mydouyin.tv.ui.huyaWebLogin
import dev.margbug.mydouyin.tv.ui.renrenWebLogin
import dev.margbug.mydouyin.tv.ui.xhsWebLogin
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class WebLoginTest {
    private val xhs = Mode.of("xhs")
    private val twitter = Mode.of("twitter")
    private val twitterLogin = WebLogin(
        url = "https://x.com/i/flow/login", domains = listOf("x.com", "twitter.com"), popupHosts = listOf("google.com"),
        sessionCookies = listOf("auth_token"), requiredCookies = listOf("auth_token", "ct0"), nativeUserAgent = true,
    )
    private val manager = CookieManager.getInstance()

    private fun set(domain: String, vararg pairs: String) =
        pairs.forEach { manager.setCookie("https://www.$domain/", "$it; Domain=.$domain; Path=/") }

    private fun WebSession?.values() = this?.cookies?.associate { it.name to it.value }

    @After fun clear() = manager.removeAllCookies(null)

    @Test
    fun thePageStaysOnTheSiteAndItsSignInsHttpsHosts() {
        for (url in listOf("https://x.com/", "https://api.x.com/1", "https://mobile.twitter.com/login", "https://accounts.google.com/o")) {
            assertTrue(url, twitterLogin.allowsNavigation(url))
        }
        assertFalse(twitterLogin.ownsUrl("https://accounts.google.com/o"))
        // Cloudflare's challenge iframe must not be mistaken for an off-site login page.
        assertTrue(twitterLogin.allowsNavigation("https://challenges.cloudflare.com/cdn-cgi/challenge-platform/x"))
        assertTrue(twitterLogin.allowsNavigation("about:blank"))
        assertTrue(twitterLogin.allowsNavigation("about:srcdoc"))
        for (url in listOf(
            "http://x.com/", "https://fakex.com/", "https://x.com.evil.test/", "https://evil.test@x.com/",
            "https://x.com:8443/", "http://accounts.google.com/", "https://google.com.evil.test/", "https://www.facebook.com/",
        )) assertFalse(url, twitterLogin.allowsNavigation(url))
    }

    @Test
    fun aLoginNeedsASessionCookieAndEveryRequiredOne() {
        set("x.com", "ct0=guest", "gt=1")
        assertNull(twitterLogin.cookieLogin(twitter, twitterLogin.url))
        set("x.com", "auth_token=abc")
        val first = twitterLogin.cookieLogin(twitter, twitterLogin.url)
        assertEquals(mapOf("ct0" to "guest", "gt" to "1", "auth_token" to "abc"), first.values())
        // ct0 is renewed once signed in: a login of its own, tried again.
        set("x.com", "ct0=renewed")
        assertNotEquals(first?.key, twitterLogin.cookieLogin(twitter, twitterLogin.url)?.key)
    }

    @Test
    fun cookiesOfOtherSitesAreNotRead() {
        set("google.com", "SID=google")
        set("douyin.com", "sessionid=me", "ttwid=t")
        val session = douyinWebLogin.cookieLogin(Mode.DOUYIN, "https://accounts.google.com/")
        assertEquals(mapOf("sessionid" to "me", "ttwid" to "t"), session.values())
    }

    /** 小红书 gives a visitor a web_session on either edition; the one signed in to is the one on screen. */
    @Test
    fun theDomainOnScreenGivesTheLoginUnmixed() {
        set("xiaohongshu.com", "web_session=visitor", "a1=china")
        assertEquals("visitor", xhsWebLogin.cookieLogin(xhs, xhsWebLogin.url).values()?.get("web_session"))
        set("rednote.com", "web_session=user", "webId=intl")
        assertEquals(
            mapOf("web_session" to "user", "webId" to "intl"),
            xhsWebLogin.cookieLogin(xhs, "https://www.rednote.com/explore").values(),
        )
        assertEquals(
            mapOf("web_session" to "visitor", "a1" to "china"),
            xhsWebLogin.cookieLogin(xhs, "https://www.xiaohongshu.com/explore").values(),
        )
    }

    /** A plugin's login page and its API may be on two domains, each with a part of the login. */
    @Test
    fun aLoginSpreadOverTwoDomainsIsPutTogether() {
        val page = WebLogin(
            url = "https://id.notes.example/login", domains = listOf("notes.example", "notes.test"),
            sessionCookies = listOf("session"), requiredCookies = listOf("csrf"),
        )
        set("notes.example", "session=s", "lang=page")
        assertNull(page.cookieLogin(Mode.of("notes"), page.url))
        set("notes.test", "csrf=c", "lang=api")
        assertEquals(mapOf("csrf" to "c", "lang" to "page", "session" to "s"), page.cookieLogin(Mode.of("notes"), page.url).values())
    }

    @Test
    fun aSiteNamingNoSessionCookieLeavesItToTheUser() {
        val page = WebLogin(url = "https://notes.example/login", domains = listOf("notes.example"))
        assertFalse(page.detectsLogin)
        assertTrue(renrenWebLogin.detectsLogin)
        assertNull(page.cookieLogin(Mode.of("notes"), page.url))
        set("notes.example", "anything=1")
        assertNotNull(page.cookieLogin(Mode.of("notes"), page.url))
    }

    @Test
    fun theUserAgentIsTheSitesElseADesktopOne() {
        val system = "Mozilla/5.0 (Linux; Android 15; wv) Chrome/140.0.0.0 Mobile"
        assertEquals("Notes/1.0", WebLogin(userAgent = "Notes/1.0").userAgentFor(Mode.of("notes"), system))
        assertTrue(twitterLogin.userAgentFor(twitter, system).contains("Windows NT 10.0"))
        assertEquals(WebLoginSite.DOUYIN.desktopUserAgent(system), douyinWebLogin.userAgentFor(Mode.DOUYIN, system))
    }

    /** What internal/core parseLiveCookiePayload needs: neither login here has a cookie it knows by name. */
    @Test
    fun myLiveLoginsSayWhichPlatformTheyAre() {
        set("huya.com", "udb_l=1")
        set("douyu.com", "wan_auth37wan=2")
        for ((page, domain) in listOf(huyaWebLogin to ".huya.com", douyuWebLogin to ".douyu.com")) {
            val cookies = requireNotNull(page.cookieLogin(Mode.LIVE, page.url)).cookies
            assertEquals(listOf(domain), cookies.map { it.domain })
        }
    }

    private fun posted(send: suspend (CoreClient) -> AuthModeStatus): Pair<String?, String> = runBlocking {
        MockWebServer().use { server ->
            server.start()
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody("""{"signedIn":true,"account":"test account","canImport":true}"""))
            val result = send(CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "core-token")))
            assertTrue(result.signedIn)
            assertEquals("test account", result.account)
            val request = requireNotNull(server.takeRequest(1, TimeUnit.SECONDS))
            assertEquals("POST", request.method)
            assertEquals("Bearer core-token", request.getHeader("Authorization"))
            assertTrue(request.getHeader("Content-Type").orEmpty().startsWith("application/json"))
            request.path to request.body.readUtf8()
        }
    }

    @Test
    fun importPostsBrowserCookiesAsTheAuthenticatedCoreContractArray() {
        set("douyin.com", "ttwid=browser", "sessionid=abc==")
        val (path, body) = posted { it.importAuth(Mode.DOUYIN, douyinWebLogin.cookieLogin(Mode.DOUYIN, douyinWebLogin.url)!!.cookies) }
        assertEquals("/api/v1/auth/douyin/import", path)
        // Only a Douyin login made here is marked: the core signs its reads with this device's keys.
        assertEquals(
            CoreJson.parseToJsonElement("""[{"name":"ttwid","value":"browser"},{"name":"sessionid","value":"abc==","localWeb":true}]"""),
            CoreJson.parseToJsonElement(body),
        )
        set("x.com", "auth_token=a", "ct0=c")
        val (_, plain) = posted { it.importAuth(twitter, twitterLogin.cookieLogin(twitter, twitterLogin.url)!!.cookies) }
        assertEquals(CoreJson.parseToJsonElement("""[{"name":"auth_token","value":"a"},{"name":"ct0","value":"c"}]"""), CoreJson.parseToJsonElement(plain))
    }

    @Test
    fun aTokenIsImportedAsTheCoreTakesIt() {
        val (path, body) = posted { it.importAuthToken(Mode.RENREN, "jwt") }
        assertEquals("/api/v1/auth/renren/import", path)
        assertEquals("""{"token":"jwt"}""", body)
    }

    @Test
    fun importNeverFollowsARedirectToAnotherServer() = runBlocking {
        MockWebServer().use { server ->
            MockWebServer().use { other ->
                server.start()
                other.start()
                other.enqueue(MockResponse().addHeader("Connection", "close").setBody("""{"signedIn":true}"""))
                server.enqueue(MockResponse().addHeader("Connection", "close").setResponseCode(307).setHeader("Location", other.url("/collect")))
                val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "core-token"))
                val error = runCatching { client.importAuth(Mode.DOUYIN, listOf(WebAuthCookie("sessionid", "test"))) }.exceptionOrNull()

                assertEquals(307, (error as? CoreException)?.status)
                assertEquals(0, other.requestCount)
            }
        }
    }
}
