package dev.margbug.mydouyin.tv.core

import dev.margbug.mydouyin.tv.ui.phone.LoginMethod
import dev.margbug.mydouyin.tv.ui.phone.loginMethodsFor
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class InsWebSignTest {
    @Test
    fun instagramModeResolvesToInstagramWebSiteAndOffersWebMethod() {
        val ins = Mode.of("ins")
        assertEquals(WebLoginSite.INSTAGRAM, WebLoginSite.forMode(ins))
        assertEquals("https://www.instagram.com/", WebLoginSite.INSTAGRAM.cookieUrl)
        assertEquals("https://www.instagram.com/accounts/login/", WebLoginSite.INSTAGRAM.loginUrl)

        val info = ModeInfo(ins, isPlugin = true, capabilities = listOf("cookie_auth"))
        assertEquals(
            listOf(LoginMethod.WEB, LoginMethod.COOKIE, LoginMethod.COMPANION),
            loginMethodsFor(ins, info, AuthModeStatus()),
        )
    }

    @Test
    fun instagramAllowsInstagramAndFacebookHttpsNavigationWhileOwningOnlyInstagram() {
        val site = WebLoginSite.INSTAGRAM
        assertTrue(site.allowsNavigation("https://www.instagram.com/accounts/login/"))
        assertTrue(site.allowsNavigation("https://i.instagram.com/"))
        assertTrue(site.allowsNavigation("https://instagram.com/"))
        assertTrue(site.allowsNavigation("https://www.facebook.com/login.php"))
        assertTrue(site.allowsNavigation("https://m.facebook.com/dialog/oauth"))

        assertTrue(site.ownsUrl("https://www.instagram.com/accounts/login/"))
        assertTrue(site.ownsUrl("https://i.instagram.com/"))
        assertFalse(site.ownsUrl("https://www.facebook.com/login.php"))

        assertFalse(site.allowsNavigation("http://www.instagram.com/"))
        assertFalse(site.allowsNavigation("http://www.facebook.com/login.php"))
        assertFalse(site.allowsNavigation("https://www.instagram.com:8443/accounts/login/"))
        assertFalse(site.allowsNavigation("https://instagram.com.evil.test/"))
        assertFalse(site.allowsNavigation("https://facebook.com.evil.test/"))
        assertFalse(site.allowsNavigation("https://fakefacebook.com/"))
        assertFalse(site.allowsNavigation("https://user@www.instagram.com/"))
        assertFalse(site.allowsNavigation("https://user:pass@www.facebook.com/"))
        assertFalse(site.allowsNavigation("https://example.com/"))
    }

    @Test
    fun instagramImportRequiresSignedInSessionCookieAndPostsToInsEndpoint() = runBlocking {
        val site = WebLoginSite.INSTAGRAM
        assertNull(site.cookiesForImport("csrftoken=abc; mid=xyz; sessionid="))
        assertNull(site.cookiesForImport("csrftoken=abc; ds_user_id=12345"))

        val cookies = requireNotNull(site.cookiesForImport("csrftoken=abc; sessionid=12345%3Axyz; ds_user_id=12345"))
        assertEquals(
            listOf(
                "csrftoken" to "abc",
                "sessionid" to "12345%3Axyz",
                "ds_user_id" to "12345",
            ),
            cookies.map { it.name to it.value },
        )
        assertEquals("sessionid=12345%3Axyz", site.sessionKey("csrftoken=abc; sessionid=12345%3Axyz; ds_user_id=12345"))

        MockWebServer().use { server ->
            server.start()
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody("""{"signedIn":true,"account":"ig_user","canImport":true}"""))
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "core-token"))
            val result = client.importAuth(Mode.of("ins"), cookies)
            assertTrue(result.signedIn)
            assertEquals("ig_user", result.account)

            val request = requireNotNull(server.takeRequest(1, TimeUnit.SECONDS))
            assertEquals("POST", request.method)
            assertEquals("/api/v1/auth/ins/import", request.path)
            assertEquals("Bearer core-token", request.getHeader("Authorization"))
            val expected = CoreJson.parseToJsonElement(
                """[{"name":"csrftoken","value":"abc"},{"name":"sessionid","value":"12345%3Axyz"},{"name":"ds_user_id","value":"12345"}]""",
            )
            assertEquals(expected, CoreJson.parseToJsonElement(request.body.readUtf8()))
        }
    }
}
