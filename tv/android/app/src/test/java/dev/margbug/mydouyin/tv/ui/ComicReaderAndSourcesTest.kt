package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CAP_COMIC
import dev.margbug.mydouyin.tv.core.CAP_COMIC_SOURCES
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.ComicChapter
import dev.margbug.mydouyin.tv.core.ComicPage
import dev.margbug.mydouyin.tv.core.ComicProgress
import dev.margbug.mydouyin.tv.core.ComicPromptNotice
import dev.margbug.mydouyin.tv.core.ComicPromptReply
import dev.margbug.mydouyin.tv.core.ComicPromptRequest
import dev.margbug.mydouyin.tv.core.ComicPromptsPayload
import dev.margbug.mydouyin.tv.core.ComicSourceMeta
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseSection
import dev.margbug.mydouyin.tv.ui.phone.detailPrimaryLabel
import dev.margbug.mydouyin.tv.ui.phone.isAudioStation
import dev.margbug.mydouyin.tv.ui.phone.phoneBrowseSections
import dev.margbug.mydouyin.tv.ui.phone.pluginCapabilityLabels
import java.util.Base64
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Unit tests for Plan C (MyComic / Venera) Android support:
 * - Plugin market capability labels (`comic`, `comic_sources`)
 * - Mode capability detection & non-misclassification as audio/novel
 * - ComicReaderState + RTL/LTR/WEBTOON page & chapter navigation logic
 * - Dynamic explore/category filter cascading (`source` / `category` / `opt*`)
 * - Per-source network routing, WebView URL/cookie helpers, and prompt reducer/data-URL decoding
 * - CoreClient comic endpoints HTTP contracts & JSON parsing (networkMode/proxyUrl, webview auth, prompts)
 */
class ComicReaderAndSourcesTest {

    @Test
    fun pluginCapabilityLabelsIncludeComicAndComicSources() {
        val labels = pluginCapabilityLabels(listOf("comic", "comic_sources", "interact", "search", "home"))
        assertTrue("comic -> 漫画", "漫画" in labels)
        assertTrue("comic_sources -> 漫源扩展", "漫源扩展" in labels)
        assertTrue("search -> 搜索", "搜索" in labels)
        assertEquals(listOf("搜索", "漫源扩展", "漫画"), labels)
    }

    @Test
    fun comicModeCapabilitiesAndNonMisclassification() {
        val comicMode = Mode.of("comic")
        val comicInfo = ModeInfo(
            id = comicMode,
            name = "MyComic",
            label = "漫画",
            group = "read_listen",
            capabilities = listOf(CAP_COMIC, CAP_COMIC_SOURCES, "interact", "search"),
            isPlugin = true,
        )
        assertTrue(isComicModeInfo(comicInfo))
        assertTrue(supportsComicSourcesInfo(comicInfo))
        assertFalse(isComicModeInfo(ModeInfo(id = Mode.FANQIE, capabilities = listOf("reader"))))
        assertFalse(supportsComicSourcesInfo(ModeInfo(id = Mode.XIMALAYA)))

        val comicCard = MediaCard(
            source = comicMode,
            id = "jm::422866",
            title = "示例漫画",
            extra = buildJsonObject { put("contentKind", "comic") },
        )
        assertFalse("comic card must not be treated as audio station", comicCard.isAudioStation())
        assertFalse("comic card must not be treated as novel reader", isReadableSource(comicCard.source))
        assertFalse("comic card must not be treated as video", comicCard.isVideoContentKind())

        val detail = Detail(
            card = comicCard,
            routes = listOf(Route("r0", "主卷", listOf(Episode(0, "ep-1", "第1话"), Episode(1, "ep-2", "第2话")))),
            resumeRouteId = "",
            resumeEpisodeIndex = 0,
        )
        assertEquals("开始阅读", detailPrimaryLabel(comicMode, detail, detail.routes.single().episodes, upcoming = false, comic = true))
        val resumed = detail.copy(resumeRouteId = "r0", resumeEpisodeIndex = 1)
        assertEquals("继续阅读 第2话", detailPrimaryLabel(comicMode, resumed, detail.routes.single().episodes, upcoming = false, comic = true))
    }

    @Test
    fun comicReaderNavigationHandlesLtrRtlWebtoonAndChapterEdges() {
        // LTR: visual right (+1) moves forward, visual left (-1) moves backward.
        assertEquals(ComicNavOutcome.GoToPage(1), comicStepPage(0, 5, +1, ComicReadingMode.LTR))
        assertEquals(ComicNavOutcome.GoToPage(3), comicStepPage(4, 5, -1, ComicReadingMode.LTR))
        assertEquals(ComicNavOutcome.SwitchChapter(-1, atEnd = true), comicStepPage(0, 5, -1, ComicReadingMode.LTR))
        assertEquals(ComicNavOutcome.SwitchChapter(+1, atEnd = false), comicStepPage(4, 5, +1, ComicReadingMode.LTR))

        // RTL (Japanese manga): visual left (-1) advances forward, visual right (+1) goes backward!
        assertEquals(ComicNavOutcome.GoToPage(1), comicStepPage(0, 5, -1, ComicReadingMode.RTL))
        assertEquals(ComicNavOutcome.GoToPage(3), comicStepPage(4, 5, +1, ComicReadingMode.RTL))
        assertEquals(ComicNavOutcome.SwitchChapter(+1, atEnd = false), comicStepPage(4, 5, -1, ComicReadingMode.RTL))
        assertEquals(ComicNavOutcome.SwitchChapter(-1, atEnd = true), comicStepPage(0, 5, +1, ComicReadingMode.RTL))

        // Logical stepping (Up/Down or Prev/Next buttons) always moves +1 forward / -1 backward.
        assertEquals(ComicNavOutcome.GoToPage(2), comicLogicalStep(1, 3, +1))
        assertEquals(ComicNavOutcome.SwitchChapter(+1, atEnd = false), comicLogicalStep(2, 3, +1))
        assertEquals(ComicNavOutcome.SwitchChapter(-1, atEnd = true), comicLogicalStep(0, 3, -1))
        assertEquals(ComicNavOutcome.SwitchChapter(+1, atEnd = false), comicLogicalStep(0, 0, +1))
        assertEquals(ComicNavOutcome.None, comicStepPage(1, 5, 0, ComicReadingMode.RTL))

        // Default reading mode: TV defaults to low-memory single-page LTR, Phone defaults to WEBTOON.
        assertEquals(ComicReadingMode.LTR, defaultComicReadingMode(isTv = true))
        assertEquals(ComicReadingMode.WEBTOON, defaultComicReadingMode(isTv = false))
        assertEquals(ComicReadingMode.RTL, ComicReadingMode.fromId("rtl", ComicReadingMode.WEBTOON))
        assertEquals(ComicReadingMode.WEBTOON, ComicReadingMode.fromId("unknown", ComicReadingMode.WEBTOON))

        // ComicReaderState active route selection falls back cleanly.
        val book = MediaCard(source = Mode.of("comic"), id = "jm::1", title = "测试漫画")
        val r1 = Route("vol1", "单行本", listOf(Episode(0, "c1", "第1话")))
        val r2 = Route("extra", "番外", listOf(Episode(0, "e1", "番外1")))
        val state = ComicReaderState(book = book, routes = listOf(r1, r2), activeRouteId = "extra")
        assertEquals("番外", state.activeRoute?.name)
        assertEquals("单行本", state.copy(activeRouteId = "missing").activeRoute?.name)
        assertNull(state.copy(routes = emptyList()).activeRoute)
    }

    @Test
    fun comicDynamicFilterCascadingClearsStaleDependentKeys() {
        // Switching source clears tab, category, param, and every opt* key while preserving unrelated keys.
        val start = mapOf(
            "source" to "jm",
            "tab" to "2",
            "category" to "日漫",
            "param" to "p1",
            "opt0" to "hot",
            "opt1" to "finished",
            "custom" to "keep",
        )
        val afterSource = nextComicFilter(start, "source", "copy")
        assertEquals(mapOf("source" to "copy", "custom" to "keep"), afterSource)

        // Switching category preserves source & tab but clears param and opt0 / opt1.
        val catState = mapOf(
            "source" to "jm",
            "category" to "全部",
            "param" to "p1",
            "opt0" to "mv",
            "opt1" to "week",
        )
        val afterCategory = nextComicFilter(catState, "category", "单行本")
        assertEquals(mapOf("source" to "jm", "category" to "单行本"), afterCategory)

        // Switching opt0 keeps source, category, and sibling opt1 intact.
        val afterOpt = nextComicFilter(catState, "opt0", "mr")
        assertEquals(
            mapOf("source" to "jm", "category" to "全部", "param" to "p1", "opt0" to "mr", "opt1" to "week"),
            afterOpt,
        )

        // Phone browse sections do not duplicate a synthetic single explore shelf matching page.items.
        val comicMode = Mode.of("comic")
        val exploreTab = ChannelTab("explore", "发现", ChannelKind.SHELVES)
        val cards = (1..6).map { MediaCard(source = comicMode, id = "jm::$it", title = "漫画 $it", aspect = Aspect.POSTER) }
        val dupPage = FeedPage(
            shelves = listOf(Shelf("explore-jm", "推荐", Aspect.POSTER, cards)),
            items = cards,
        )
        val sections = phoneBrowseSections(comicMode, exploreTab, listOf(exploreTab), dupPage, cards.size, hongguoList = false)
        assertTrue("synthetic duplicate shelf skipped", sections.none { it is PhoneBrowseSection.Rail })
        assertTrue("remaining cards stay in grid", sections.any { it is PhoneBrowseSection.Grid })
    }

    @Test
    fun comicNetworkModeWebUrlAndCookieHelpersWorkAcrossRootDomains() {
        assertEquals(ComicNetworkMode.GLOBAL, ComicNetworkMode.fromWire(""))
        assertEquals(ComicNetworkMode.GLOBAL, ComicNetworkMode.fromWire("global"))
        assertEquals(ComicNetworkMode.DIRECT, ComicNetworkMode.fromWire("direct"))
        assertEquals(ComicNetworkMode.CUSTOM, ComicNetworkMode.fromWire("CUSTOM"))
        assertEquals(ComicNetworkMode.GLOBAL, ComicNetworkMode.fromWire("unknown"))

        val withWebLogin = ComicSourceMeta(
            key = "jm",
            siteUrl = "https://jm.example.com",
            webLoginUrl = "https://jm.example.com/login",
            networkMode = "custom",
            proxyUrl = "http://127.0.0.1:7890",
        )
        assertEquals("https://jm.example.com/login", defaultComicWebUrl(withWebLogin))
        assertEquals("https://jm.example.com", defaultComicWebUrl(withWebLogin.copy(webLoginUrl = "")))
        assertEquals("", defaultComicWebUrl(withWebLogin.copy(webLoginUrl = "", siteUrl = "")))

        assertEquals("https://m.comic.test/login", normalizeComicWebUrl("m.comic.test/login"))
        assertEquals("http://192.168.1.8:8080/a", normalizeComicWebUrl("http://192.168.1.8:8080/a"))
        assertEquals("https://192.168.1.8:8443/a", normalizeComicWebUrl("192.168.1.8:8443/a"))
        assertEquals("", normalizeComicWebUrl("   "))
        assertEquals("", normalizeComicWebUrl("javascript:alert(1)"))
        assertEquals("", normalizeComicWebUrl("file:///etc/passwd"))
        assertEquals("", normalizeComicWebUrl("data:text/html,<h1>x</h1>"))

        assertEquals("example.com", comicRootDomainHost("m.comic.example.com"))
        assertEquals("site.co.jp", comicRootDomainHost("sub.site.co.jp"))
        assertNull(comicRootDomainHost("127.0.0.1"))
        assertNull(comicRootDomainHost("localhost"))

        val cookieStore = mapOf(
            "https://example.com/" to "cf_clearance=root_cf; sid=old_sid",
            "https://m.example.com/" to "sid=fresh_sid; token=abc123",
        )
        val merged = collectComicCookiesForUrl(
            currentUrl = "https://m.example.com/user/home",
            startUrl = "https://m.example.com/login",
            siteUrl = "https://example.com",
            getCookie = { url -> cookieStore[url] },
        )
        assertTrue("root domain cf_clearance preserved", merged.contains("cf_clearance=root_cf"))
        assertTrue("more specific subdomain sid overrides root", merged.contains("sid=fresh_sid"))
        assertFalse("old sid overwritten", merged.contains("sid=old_sid"))
        assertTrue("subdomain token included", merged.contains("token=abc123"))
    }

    @Test
    fun comicPromptReducerAndCaptchaBase64DecodingHandlePromptsNoticesAndErrors() {
        val jvmDecoder: (String) -> ByteArray = { Base64.getMimeDecoder().decode(it) }
        val onePxPng = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
        val pngBytes = decodeDataUrlBase64(onePxPng, jvmDecoder)
        assertNotNull("valid data:image/png;base64 decodes", pngBytes)
        // PNG magic header: 89 50 4E 47
        assertEquals(0x89.toByte(), pngBytes!![0])
        assertEquals(0x50.toByte(), pngBytes[1])
        assertEquals(0x4E.toByte(), pngBytes[2])
        assertEquals(0x47.toByte(), pngBytes[3])

        assertNull("empty dataUrl returns null", decodeDataUrlBase64("", jvmDecoder))
        assertNull("remote URL rejected", decodeDataUrlBase64("https://example.com/captcha.png", jvmDecoder))
        assertNull("non-image data URL rejected", decodeDataUrlBase64("data:text/html;base64,PGgxPg==", jvmDecoder))
        assertNull("malformed base64 caught safely", decodeDataUrlBase64("data:image/png;base64,!!!not-base64!!!", jvmDecoder))

        assertEquals(
            "提示：登录成功",
            formatComicNoticeToast(ComicPromptNotice(id = "n1", title = "提示", message = "登录成功")),
        )
        assertEquals(
            "仅正文",
            formatComicNoticeToast(ComicPromptNotice(id = "n2", title = "", message = "仅正文")),
        )
        assertEquals(
            "同文",
            formatComicNoticeToast(ComicPromptNotice(id = "n3", title = "同文", message = "同文")),
        )

        // Prompt polling state reducer: picks first pending prompt, deduplicates notices by id,
        // preserves promptSubmitting while same prompt stays active, and resets on prompt change.
        val seen = LinkedHashSet<String>()
        val initial = ComicSourcesState(open = true, mode = Mode.of("comic"))
        val p1 = ComicPromptRequest(
            id = "prompt-1",
            sourceKey = "jm",
            sourceName = "示例漫源",
            kind = "input",
            title = "请输入验证码",
            message = "区分大小写",
            imageDataUrl = onePxPng,
        )
        val p2 = ComicPromptRequest(
            id = "prompt-2",
            sourceKey = "jm",
            kind = "select",
            title = "选择线路",
            options = listOf("主线路", "备用线路"),
            initialIndex = 1,
        )
        val n1 = ComicPromptNotice(id = "notice-1", sourceKey = "jm", title = "提示", message = "验证码已刷新")

        val step1 = reduceComicPromptsPayload(initial, ComicPromptsPayload(listOf(p1, p2), listOf(n1)), seen)
        assertEquals(p1, step1.state.activePrompt)
        assertFalse(step1.state.promptSubmitting)
        assertEquals(listOf("提示：验证码已刷新"), step1.toasts)

        // Repeated poll with same notice + same prompt (while submitting) emits no duplicate toast & keeps submitting=true.
        val submittingState = step1.state.copy(promptSubmitting = true)
        val step2 = reduceComicPromptsPayload(submittingState, ComicPromptsPayload(listOf(p1, p2), listOf(n1)), seen)
        assertEquals(p1, step2.state.activePrompt)
        assertTrue(step2.state.promptSubmitting)
        assertTrue(step2.toasts.isEmpty())

        // Follow-up prompt p2 replaces p1 and clears promptSubmitting.
        val step3 = reduceComicPromptsPayload(step2.state, ComicPromptsPayload(listOf(p2), emptyList()), seen)
        assertEquals(p2, step3.state.activePrompt)
        assertFalse(step3.state.promptSubmitting)

        // Empty prompts list clears activePrompt.
        val step4 = reduceComicPromptsPayload(step3.state, ComicPromptsPayload(), seen)
        assertNull(step4.state.activePrompt)
        assertFalse(step4.state.promptSubmitting)
    }

    @Test
    fun coreClientComicEndpointsParseAndSendExpectedPayloads() = runBlocking {
        val server = MockWebServer()
        server.start()
        try {
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "tok-1"))
            val comicMode = Mode.of("comic")

            // 1. GET comic/chapter
            server.enqueue(
                MockResponse().setBody(
                    """{"bookId":"jm::422866","bookTitle":"示例漫画","chapterId":"ep-2","title":"第2话","index":1,"total":12,"prevId":"ep-1","nextId":"ep-3","pageIndex":2,"pages":[{"index":0,"url":"http://127.0.0.1/p0?token=tok-1","width":800,"height":1200}]}""",
                ),
            )
            val chapter: ComicChapter = client.comicChapter(comicMode, "jm::422866", "ep-2")
            val req1 = server.takeRequest()
            assertEquals("GET", req1.method)
            assertEquals("/api/v1/modes/comic/comic/chapter", req1.requestUrl?.encodedPath)
            assertEquals("jm::422866", req1.requestUrl?.queryParameter("id"))
            assertEquals("ep-2", req1.requestUrl?.queryParameter("ep"))
            assertEquals("Bearer tok-1", req1.getHeader("Authorization"))
            assertEquals(ComicPage(0, "http://127.0.0.1/p0?token=tok-1", 800, 1200), chapter.pages.single())

            // 2. POST comic/progress
            server.enqueue(MockResponse().setBody("""{"ok":true}"""))
            client.saveComicProgress(
                comicMode,
                ComicProgress("jm::422866", "ep-2", "第2话", 1, 2, 10, 0.2),
            )
            val req2 = server.takeRequest()
            assertEquals("POST", req2.method)
            assertEquals("/api/v1/modes/comic/comic/progress", req2.requestUrl?.encodedPath)
            assertTrue(req2.body.readUtf8().contains(""""chapterId":"ep-2""""))

            // 3. GET comic/sources (with siteUrl, networkMode, proxyUrl)
            server.enqueue(
                MockResponse().setBody(
                    """{"repos":[{"url":"https://ex.test/index.json","name":"Repo","updatedAt":"2026-12-03T18:00:00Z","sources":[{"key":"jm","name":"JM","fileName":"jm.js","version":"1.0","url":"https://ex.test/jm.js"}]}],"sources":[{"key":"jm","name":"JM","version":"1.0","siteUrl":"https://jm.ex.test","networkMode":"custom","proxyUrl":"http://127.0.0.1:7890","enabled":true,"allowLocal":false,"settingsSchema":[{"key":"q","title":"画质","type":"select","options":[{"value":"hd","text":"高清"}],"default":"hd"}],"settings":{"q":"hd"},"hasAccount":true,"hasAccountLogin":true,"signedIn":false,"hasExplore":true,"hasSearch":true}]}""",
                ),
            )
            val sources = client.comicSources(comicMode)
            val req3 = server.takeRequest()
            assertEquals("GET", req3.method)
            assertEquals("/api/v1/modes/comic/comic/sources", req3.requestUrl?.encodedPath)
            assertEquals("Repo", sources.repos.single().name)
            val src = sources.sources.single()
            assertEquals("jm", src.key)
            assertEquals("https://jm.ex.test", src.siteUrl)
            assertEquals("custom", src.networkMode)
            assertEquals("http://127.0.0.1:7890", src.proxyUrl)

            // 4. POST comic/repos, refresh, DELETE comic/repos
            server.enqueue(MockResponse().setBody("""{"url":"https://ex.test/index.json","name":"Repo","sources":[]}"""))
            assertEquals("Repo", client.addComicRepo(comicMode, "https://ex.test/index.json").name)
            assertEquals("/api/v1/modes/comic/comic/repos", server.takeRequest().requestUrl?.encodedPath)

            server.enqueue(MockResponse().setBody("""{"url":"https://ex.test/index.json","name":"Repo2","sources":[]}"""))
            assertEquals("Repo2", client.refreshComicRepo(comicMode, "https://ex.test/index.json").name)
            assertEquals("/api/v1/modes/comic/comic/repos/refresh", server.takeRequest().requestUrl?.encodedPath)

            server.enqueue(MockResponse().setBody("""{"ok":true}"""))
            client.removeComicRepo(comicMode, "https://ex.test/index.json")
            val reqDelRepo = server.takeRequest()
            assertEquals("DELETE", reqDelRepo.method)
            assertEquals("https://ex.test/index.json", reqDelRepo.requestUrl?.queryParameter("url"))

            // 5. POST / PUT (with networkMode + proxyUrl) / DELETE / auth (with webview url + userAgent) comic/sources
            server.enqueue(MockResponse().setBody("""{"key":"jm","name":"JM","enabled":true}"""))
            assertEquals("jm", client.installComicSource(comicMode, url = "https://ex.test/jm.js", allowLocal = true).key)
            val reqInstall = server.takeRequest()
            assertEquals("POST", reqInstall.method)
            assertTrue(reqInstall.body.readUtf8().contains(""""allowLocal":true"""))

            server.enqueue(
                MockResponse().setBody(
                    """{"key":"jm","name":"JM","enabled":false,"networkMode":"custom","proxyUrl":"socks5://127.0.0.1:1080","settings":{"q":"sd"}}""",
                ),
            )
            val updated = client.updateComicSource(
                comicMode,
                "jm",
                enabled = false,
                networkMode = "custom",
                proxyUrl = "socks5://127.0.0.1:1080",
                settings = mapOf("q" to JsonPrimitive("sd")),
            )
            val reqPut = server.takeRequest()
            assertEquals("PUT", reqPut.method)
            assertEquals("/api/v1/modes/comic/comic/sources/jm", reqPut.requestUrl?.encodedPath)
            val putBody = reqPut.body.readUtf8()
            assertTrue(putBody.contains(""""networkMode":"custom""""))
            assertTrue(putBody.contains(""""proxyUrl":"socks5://127.0.0.1:1080""""))
            assertFalse(updated.enabled)
            assertEquals("custom", updated.networkMode)
            assertEquals("socks5://127.0.0.1:1080", updated.proxyUrl)

            server.enqueue(MockResponse().setBody("""{"ok":true,"signedIn":true,"message":"已通过验证"}"""))
            val authRes = client.authComicSource(
                comicMode,
                "jm",
                action = "webview",
                cookie = "cf_clearance=xyz; sid=1",
                url = "https://jm.ex.test/login",
                userAgent = "Mozilla/5.0 AndroidWebView",
            )
            val reqAuth = server.takeRequest()
            assertEquals("POST", reqAuth.method)
            assertEquals("/api/v1/modes/comic/comic/sources/jm/auth", reqAuth.requestUrl?.encodedPath)
            val authBody = reqAuth.body.readUtf8()
            assertTrue(authBody.contains(""""action":"webview""""))
            assertTrue(authBody.contains(""""url":"https://jm.ex.test/login""""))
            assertTrue(authBody.contains(""""userAgent":"Mozilla/5.0 AndroidWebView""""))
            assertTrue(authRes.ok && authRes.signedIn)
            assertEquals("已通过验证", authRes.message)

            server.enqueue(MockResponse().setBody("""{"ok":true}"""))
            client.removeComicSource(comicMode, "jm")
            val reqDelSrc = server.takeRequest()
            assertEquals("DELETE", reqDelSrc.method)
            assertEquals("/api/v1/modes/comic/comic/sources/jm", reqDelSrc.requestUrl?.encodedPath)

            // 6. GET comic/prompts (default + drain=1) & POST comic/prompts/{id}
            server.enqueue(
                MockResponse().setBody(
                    """{"prompts":[{"id":"p-1","sourceKey":"jm","sourceName":"JM","kind":"input","title":"请输入验证码","message":"输入图中字符","imageDataUrl":"data:image/png;base64,iVBORw0KGgo="}],"notices":[{"id":"n-1","sourceKey":"jm","title":"提示","message":"已发送"}]}""",
                ),
            )
            val promptsPayload: ComicPromptsPayload = client.comicPrompts(comicMode)
            val reqPrompts = server.takeRequest()
            assertEquals("GET", reqPrompts.method)
            assertEquals("/api/v1/modes/comic/comic/prompts", reqPrompts.requestUrl?.encodedPath)
            assertNull(reqPrompts.requestUrl?.queryParameter("drain"))
            assertEquals("p-1", promptsPayload.prompts.single().id)
            assertEquals("input", promptsPayload.prompts.single().kind)
            assertEquals("n-1", promptsPayload.notices.single().id)

            server.enqueue(MockResponse().setBody("""{"prompts":[],"notices":[]}"""))
            client.comicPrompts(comicMode, drain = true)
            val reqDrain = server.takeRequest()
            assertEquals("1", reqDrain.requestUrl?.queryParameter("drain"))

            server.enqueue(MockResponse().setBody("""{"ok":true}"""))
            client.respondComicPrompt(comicMode, "p-1", ComicPromptReply(cancelled = false, value = "ABCD", index = 0))
            val reqReply = server.takeRequest()
            assertEquals("POST", reqReply.method)
            assertEquals("/api/v1/modes/comic/comic/prompts/p-1", reqReply.requestUrl?.encodedPath)
            val replyBody = reqReply.body.readUtf8()
            assertTrue(replyBody.contains(""""value":"ABCD""""))
            assertTrue(replyBody.contains(""""cancelled":false"""))

            // 7. GET comic/shelf & POST comic/shelf/check-updates
            server.enqueue(MockResponse().setBody("""{"items":[{"sourceKey":"jm","comicId":"1","title":"漫画A","hasUpdate":false}]}"""))
            assertEquals("漫画A", client.comicShelf(comicMode).single().title)
            assertEquals("/api/v1/modes/comic/comic/shelf", server.takeRequest().requestUrl?.encodedPath)

            server.enqueue(MockResponse().setBody("""{"items":[{"sourceKey":"jm","comicId":"1","title":"漫画A","hasUpdate":true}]}"""))
            val checked = client.checkComicShelfUpdates(comicMode)
            val reqCheck = server.takeRequest()
            assertEquals("POST", reqCheck.method)
            assertEquals("/api/v1/modes/comic/comic/shelf/check-updates", reqCheck.requestUrl?.encodedPath)
            assertTrue(checked.single().hasUpdate)
        } finally {
            server.shutdown()
        }
    }
}
