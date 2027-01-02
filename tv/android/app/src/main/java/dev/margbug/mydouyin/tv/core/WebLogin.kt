package dev.margbug.mydouyin.tv.core

import android.net.Uri
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import kotlinx.serialization.Serializable

/**
 * A site's own login page and how to tell that the user has signed in there (internal/core/web_login.go WebLogin).
 * The core lists a mode's in [ModeInfo.webLogins], so a platform or plugin signs in here without a table of ours.
 */
@Serializable
data class WebLogin(
    val title: String = "",
    val hint: String = "",
    val url: String = "",
    /** The site's own, the main one first: only their cookies are read. */
    val domains: List<String> = emptyList(),
    /** Where else its page may go: Google, QQ and other sign-ins. */
    val popupHosts: List<String> = emptyList(),
    /** Any of these means signed in. With neither them nor [tokenJs], only the user can say the login is done. */
    val sessionCookies: List<String> = emptyList(),
    val requiredCookies: List<String> = emptyList(),
    /** Visitors get a session cookie too, which the import turns down. */
    val visitorSession: Boolean = false,
    /** How long after the session cookie the site goes on writing others the core needs. */
    val settleSec: Int = 0,
    /** Reads the login of a site that keeps a token in its page's storage, "" while signed out. */
    val tokenJs: String = "",
    val userAgent: String = "",
    /**
     * Not followed here: it is for Google, which turns a WebView away by the "; wv" in its own user agent, so the
     * native one is the worse of the two. 𝕏 signs in with the desktop one, and Reddit is shown the same.
     */
    val nativeUserAgent: Boolean = false,
    /** Nothing to do here: the overseas proxy is set on every WebView of the app at once. */
    val proxied: Boolean = false,
) {
    /** Whether the page tells by itself that the user has signed in. */
    val detectsLogin: Boolean get() = sessionCookies.isNotEmpty() || tokenJs.isNotEmpty()

    fun ownsUrl(url: String): Boolean = domains.any { httpsUrlIsOn(url, it) }

    /** Cloudflare's challenges run in an iframe on their own host; embedded browsers must not block it. */
    private val cloudflareChallengeHosts = listOf("challenges.cloudflare.com")

    fun allowsNavigation(url: String): Boolean {
        if (url == "about:blank" || url == "about:srcdoc") return true
        return ownsUrl(url) ||
            popupHosts.any { httpsUrlIsOn(url, it) } ||
            cloudflareChallengeHosts.any { httpsUrlIsOn(url, it) }
    }

    /**
     * What to answer [request] with instead of its server, null for the server's own answer. Meta's pages open a captcha
     * in a frame that starts at this blank page of the site's. Instagram may send that one to its login page, which no
     * frame may show: the captcha never came, and no login got past it (#1983).
     */
    fun localAnswer(request: WebResourceRequest): WebResourceResponse? {
        val uri: Uri = request.url
        if (request.isForMainFrame || uri.path != "/common/referer_frame.php" || !ownsUrl(uri.toString())) return null
        return WebResourceResponse("text/html", "utf-8", BLANK_FRAME.byteInputStream())
    }

    fun userAgentFor(mode: Mode, systemUserAgent: String): String = userAgent.ifEmpty {
        WebLoginSite.forMode(mode)?.desktopUserAgent(systemUserAgent) ?: WebLoginSite.desktopUserAgent()
    }

    /**
     * The login in the WebViews' cookies, with the page at [pageUrl], or null while signed out. Each domain's cookies
     * are read apart, those of the page's own first: 小红书 and its international edition keep a login each under the
     * same names. Only a login no single domain holds whole is put together from all of them.
     */
    internal fun cookieLogin(
        mode: Mode,
        pageUrl: String,
        manager: CookieManager? = runCatching { CookieManager.getInstance() }.getOrNull(),
    ): WebSession? {
        if (manager == null) return null
        runCatching { manager.flush() }
        val jars = domains.sortedByDescending { httpsUrlIsOn(pageUrl, it) }.map { domain ->
            val urls = listOf(url, pageUrl).filter { httpsUrlIsOn(it, domain) } + "https://$domain/" + "https://www.$domain/"
            cookiesAt(manager, urls.distinct()).mapNotNull { (name, pair) ->
                val value = pair.substringAfter('=').trim()
                if (value.isEmpty()) null else name to WebAuthCookie(
                    name, value,
                    localWeb = if (mode == Mode.DOUYIN && name == "sessionid") true else null,
                    // The core tells 虎牙's login from 斗鱼's by it: not every cookie of theirs has a telling name.
                    domain = if (mode == Mode.LIVE) ".$domain" else null,
                )
            }.toMap()
        }
        val cookies = jars.takeIf { sessionCookies.isNotEmpty() }?.firstOrNull(::signedIn)
            ?: jars.asReversed().fold(emptyMap<String, WebAuthCookie>()) { all, jar -> all + jar }.takeIf(::signedIn)
            ?: return null
        val key = cookies.values.filter { it.name in sessionCookies || it.name in requiredCookies }
            .sortedBy { it.name }.joinToString("; ") { "${it.name}=${it.value}" }
        return WebSession(key, cookies.values.toList())
    }

    private fun signedIn(jar: Map<String, WebAuthCookie>): Boolean =
        jar.isNotEmpty() && (sessionCookies.isEmpty() || sessionCookies.any { it in jar }) && requiredCookies.all { it in jar }
}

private const val BLANK_FRAME = """<!DOCTYPE html><html><head></head><body style="margin: 0"></body></html>"""

/** One of a mode's QR logins, for a mode with one per site: [id] is the site to start it with. */
@Serializable
data class QrLogin(val id: String = "", val title: String = "")

/**
 * A login read from a [WebLogin] page. [key] is only what makes it that login, since the page rotates its other
 * cookies (msToken, ttwid, s_v_web_id…) on every load and they say nothing about one.
 */
internal class WebSession(val key: String, val cookies: List<WebAuthCookie> = emptyList(), val token: String = "")
