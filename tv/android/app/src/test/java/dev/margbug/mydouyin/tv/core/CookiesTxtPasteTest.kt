package dev.margbug.mydouyin.tv.core

import dev.margbug.mydouyin.tv.ui.phone.CookiePaste
import dev.margbug.mydouyin.tv.ui.phone.parseCookiePaste
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class CookiesTxtPasteTest {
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
