import XCTest
@testable import MyDouyin

@MainActor
final class ComicPluginTests: XCTestCase {

    private let comic = ModeID(rawValue: "comic")

    nonisolated private static let comicModeInfo = CoreModeInfo(
        id: ModeID(rawValue: "comic"),
        name: "MyComic",
        label: "漫画",
        group: "read_listen",
        accentColor: "#F97316",
        ready: true,
        capabilities: ["home", "catalog", "detail", "search", "interact", "comic", "comic_sources"],
        iconUrl: "/api/v1/modes/comic/icon",
        isPlugin: true
    )

    override func setUp() {
        super.setUp()
        ModeRegistry.shared.update(plugins: [Self.comicModeInfo]) { URL(string: "http://127.0.0.1:43210" + $0) }
    }

    override func tearDown() {
        ModeRegistry.shared.reset()
        MockURLProtocol.reset()
        super.tearDown()
    }

    // MARK: - Capabilities & ModeRegistry

    func testComicCapabilitiesAndLabels() {
        let parsed = PluginCapability.parse(["comic", "comic_sources", "interact", "search"])
        XCTAssertTrue(parsed.contains(.comic))
        XCTAssertTrue(parsed.contains(.comicSources))
        XCTAssertEqual(PluginCapability.comic.rawValue, "comic")
        XCTAssertEqual(PluginCapability.comic.marketLabel, "漫画")
        XCTAssertEqual(PluginCapability.comicSources.rawValue, "comic_sources")
        XCTAssertEqual(PluginCapability.comicSources.marketLabel, "漫源扩展")

        let labels = PluginCapability.marketLabels(parsed)
        XCTAssertEqual(labels, ["漫画", "漫源扩展", "搜索", "互动"])
    }

    func testModeRegistryIdentifiesComicModeAndRoutesToComicReader() {
        XCTAssertTrue(comic.isComicMode)
        XCTAssertFalse(comic.isAudioMode)
        XCTAssertFalse(comic.isReaderMode)
        XCTAssertTrue(comic.supportsComicSources)
        XCTAssertEqual(comic.content, .comic)
        XCTAssertEqual(comic.group, .readListen)
        XCTAssertEqual(ModeDescriptor.fallbackGroup(content: .comic, layout: .standard), .readListen)

        let card = MediaCard(
            id: "jm::422866",
            source: comic,
            title: "示例漫画",
            subtitle: "第 12 话",
            author: "作者A",
            authorId: "",
            aspect: .poster,
            badge: "连载",
            categoryTag: "",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 2,
            totalEpisodes: 12,
            isLive: false,
            isVertical: false,
            viewerCountText: "",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: .warmOchre,
            artworkMonogram: "示",
            coverURL: nil
        )
        XCTAssertEqual(card.destination, .player(.comic))
        XCTAssertEqual(card.player, .comic)
        XCTAssertEqual(card.presentation, .poster)
        XCTAssertEqual(BrowseViewController.BrowseStyle.of(comic, firstAspect: .poster), .poster)
        XCTAssertEqual(CoreMediaRepository.channelKind("shelves", mode: comic), .shelves)
        XCTAssertEqual(CoreMediaRepository.channelKind("grid", mode: comic), .grid)

        let bookshelf = LibraryViewController.remoteShelves(
            for: .bookshelf,
            plugins: [comic],
            channels: { _ in [ChannelTab(id: "shelf", title: "书架", kind: .shelves)] }
        )
        XCTAssertTrue(bookshelf.contains(where: { $0.mode == comic && $0.channelId == "shelf" && $0.style == .poster }))
    }

    // MARK: - Contract Fixture Decoding

    func testComicChapterAndComicSourcesFixturesDecode() throws {
        let chapter = try decode(ComicChapterData.self, "comicChapter")
        XCTAssertEqual(chapter.bookId, "jm::422866")
        XCTAssertEqual(chapter.bookTitle, "示例漫画")
        XCTAssertEqual(chapter.chapterId, "ep-2")
        XCTAssertEqual(chapter.title, "第2话")
        XCTAssertEqual(chapter.index, 1)
        XCTAssertEqual(chapter.total, 12)
        XCTAssertEqual(chapter.prevId, "ep-1")
        XCTAssertEqual(chapter.nextId, "ep-3")
        XCTAssertEqual(chapter.pageIndex, 3)
        XCTAssertEqual(chapter.pages.count, 1)
        XCTAssertEqual(chapter.pages[0].index, 0)
        XCTAssertEqual(chapter.pages[0].width, 800)
        XCTAssertEqual(chapter.pages[0].height, 1200)
        XCTAssertTrue(chapter.pages[0].url.contains("/api/v1/modes/comic/comic/image?ticket="))

        let sources = try decode(ComicSourcesData.self, "comicSources")
        XCTAssertEqual(sources.repos.count, 1)
        XCTAssertEqual(sources.repos[0].name, "example/venera-configs")
        XCTAssertEqual(sources.repos[0].url, "https://example.com/venera-configs/index.json")
        XCTAssertEqual(sources.repos[0].sources.first?.key, "jm")
        XCTAssertEqual(sources.repos[0].sources.first?.fileName, "jm.js")

        XCTAssertEqual(sources.sources.count, 1)
        let jm = sources.sources[0]
        XCTAssertEqual(jm.key, "jm")
        XCTAssertEqual(jm.name, "示例漫源")
        XCTAssertEqual(jm.siteUrl, "https://jm.example.com")
        XCTAssertEqual(jm.networkMode, "custom")
        XCTAssertEqual(jm.proxyUrl, "http://127.0.0.1:7890")
        XCTAssertTrue(jm.enabled)
        XCTAssertTrue(jm.hasAccount)
        XCTAssertTrue(jm.hasAccountLogin)
        XCTAssertTrue(jm.hasExplore)
        XCTAssertTrue(jm.hasCategory)
        XCTAssertTrue(jm.hasSearch)
        XCTAssertEqual(jm.settings["quality"], .string("hd"))
        XCTAssertEqual(jm.settingsSchema.count, 1)
        XCTAssertEqual(jm.settingsSchema[0].key, "quality")
        XCTAssertEqual(jm.settingsSchema[0].type, "select")
        XCTAssertEqual(jm.settingsSchema[0].options.first, ComicSettingOptionData(value: "hd", text: "高清"))
        XCTAssertEqual(jm.settingsSchema[0].defaultValue, .string("hd"))
        XCTAssertEqual(jm.exploreTabs.first?.title, "推荐")

        // Legacy payloads without siteUrl/networkMode/proxyUrl still decode cleanly.
        let legacy = try CoreJSON.decoder().decode(
            ComicSourceMetaData.self,
            from: Data(#"{"key":"legacy","name":"旧漫源","enabled":true}"#.utf8)
        )
        XCTAssertEqual(legacy.key, "legacy")
        XCTAssertEqual(legacy.siteUrl, "")
        XCTAssertEqual(legacy.networkMode, "")
        XCTAssertEqual(legacy.proxyUrl, "")
        XCTAssertEqual(ComicNetworkRouteMode(rawOrEmpty: legacy.networkMode), .global)
    }

    func testComicPromptsAndReplyContractFixtures() throws {
        let promptsResp = try decode(ComicPromptsResponse.self, "comicPrompts")
        XCTAssertEqual(promptsResp.prompts.count, 2)

        let inputPrompt = promptsResp.prompts[0]
        XCTAssertEqual(inputPrompt.id, "prompt-1")
        XCTAssertEqual(inputPrompt.sourceKey, "jm")
        XCTAssertEqual(inputPrompt.sourceName, "示例漫源")
        XCTAssertEqual(inputPrompt.kind, "input")
        XCTAssertEqual(inputPrompt.title, "请输入验证码")
        XCTAssertEqual(inputPrompt.message, "验证码错误，请重试")
        XCTAssertEqual(inputPrompt.imageDataUrl, "data:image/png;base64,iVBORw0KGgo=")
        XCTAssertEqual(inputPrompt.options, [])
        XCTAssertEqual(inputPrompt.initialIndex, 0)
        XCTAssertEqual(inputPrompt.createdAt, "2026-12-03T18:00:00Z")

        let selectPrompt = promptsResp.prompts[1]
        XCTAssertEqual(selectPrompt.id, "prompt-2")
        XCTAssertEqual(selectPrompt.kind, "select")
        XCTAssertEqual(selectPrompt.title, "选择线路")
        XCTAssertEqual(selectPrompt.options, ["主线路", "备用线路"])
        XCTAssertEqual(selectPrompt.initialIndex, 1)

        XCTAssertEqual(promptsResp.notices.count, 1)
        XCTAssertEqual(promptsResp.notices[0].id, "notice-1")
        XCTAssertEqual(promptsResp.notices[0].sourceKey, "jm")
        XCTAssertEqual(promptsResp.notices[0].title, "提示")
        XCTAssertEqual(promptsResp.notices[0].message, "登录成功")

        let decodedReply = try decode(CoreComicPromptReplyRequest.self, "comicPromptReply")
        XCTAssertFalse(decodedReply.cancelled)
        XCTAssertEqual(decodedReply.value, "ABCD")
        XCTAssertEqual(decodedReply.index, 1)

        let encoded = try CoreJSON.encoder().encode(CoreComicPromptReplyRequest(cancelled: true, value: "XYZ", index: 2))
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: encoded) as? [String: Any])
        XCTAssertEqual(json["cancelled"] as? Bool, true)
        XCTAssertEqual(json["value"] as? String, "XYZ")
        XCTAssertEqual(json["index"] as? Int, 2)
    }

    // MARK: - CoreClient Comic Endpoints

    func testCoreClientComicRoutesAndPayloads() async throws {
        let client = try makeClient()

        MockURLProtocol.respond(200, try fixtureData("comicChapter"))
        let ch = try await client.comicChapter(mode: comic, bookId: "jm::422866", chapterId: "ep-2")
        XCTAssertEqual(ch.chapterId, "ep-2")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "GET")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/chapter")
        let chQuery = try queryItems(MockURLProtocol.last?.request.url)
        XCTAssertEqual(chQuery["id"], "jm::422866")
        XCTAssertEqual(chQuery["ep"], "ep-2")

        MockURLProtocol.respond(200, Data(#"{"ok":true}"#.utf8))
        try await client.saveComicProgress(mode: comic, ComicProgressRequest(
            bookId: "jm::422866",
            chapterId: "ep-2",
            chapterTitle: "第2话",
            chapterIndex: 1,
            pageIndex: 4,
            totalPages: 20,
            scrollFraction: 0.25
        ))
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/progress")
        let progBody = try XCTUnwrap(JSONSerialization.jsonObject(with: try XCTUnwrap(MockURLProtocol.last?.body)) as? [String: Any])
        XCTAssertEqual(progBody["bookId"] as? String, "jm::422866")
        XCTAssertEqual(progBody["chapterId"] as? String, "ep-2")
        XCTAssertEqual(progBody["pageIndex"] as? Int, 4)

        MockURLProtocol.respond(200, try fixtureData("comicSources"))
        let src = try await client.comicSources(mode: comic)
        XCTAssertEqual(src.sources.map(\.key), ["jm"])
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/sources")

        MockURLProtocol.respond(200, Data(#"{"url":"https://example.com/index.json","name":"repo","sources":[]}"#.utf8))
        _ = try await client.addComicRepo(mode: comic, url: "https://example.com/index.json")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/repos")

        _ = try await client.refreshComicRepo(mode: comic, url: "https://example.com/index.json")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/repos/refresh")

        MockURLProtocol.respond(200, Data(#"{"ok":true}"#.utf8))
        try await client.removeComicRepo(mode: comic, url: "https://example.com/index.json")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "DELETE")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/repos")
        XCTAssertEqual(try queryItems(MockURLProtocol.last?.request.url)["url"], "https://example.com/index.json")

        MockURLProtocol.respond(200, Data(#"{"key":"jm","name":"示例","enabled":true}"#.utf8))
        _ = try await client.installComicSource(mode: comic, url: "https://example.com/jm.js", repoUrl: "https://example.com/index.json")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/sources")

        _ = try await client.updateComicSource(
            mode: comic,
            key: "jm",
            enabled: false,
            allowLocal: true,
            networkMode: "custom",
            proxyUrl: "socks5://127.0.0.1:1080",
            settings: ["quality": .string("sd")],
            callbackKey: "switch_domain"
        )
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "PUT")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/sources/jm")
        XCTAssertEqual(MockURLProtocol.last?.request.timeoutInterval, 125)
        let updateBody = try XCTUnwrap(JSONSerialization.jsonObject(with: try XCTUnwrap(MockURLProtocol.last?.body)) as? [String: Any])
        XCTAssertEqual(updateBody["networkMode"] as? String, "custom")
        XCTAssertEqual(updateBody["proxyUrl"] as? String, "socks5://127.0.0.1:1080")
        XCTAssertEqual(updateBody["callbackKey"] as? String, "switch_domain")

        MockURLProtocol.respond(200, Data(#"{"ok":true}"#.utf8))
        try await client.removeComicSource(mode: comic, key: "jm")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "DELETE")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/sources/jm")

        MockURLProtocol.respond(200, Data(#"{"ok":true,"signedIn":true,"message":"登录成功"}"#.utf8))
        let auth = try await client.authComicSource(mode: comic, key: "jm", action: "login", username: "u", password: "p")
        XCTAssertTrue(auth.signedIn)
        XCTAssertEqual(auth.message, "登录成功")
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/sources/jm/auth")
        XCTAssertEqual(MockURLProtocol.last?.request.timeoutInterval, 125)

        MockURLProtocol.respond(200, Data(#"{"ok":true,"signedIn":false,"message":"Cookie 已导入"}"#.utf8))
        let webAuth = try await client.authComicSource(
            mode: comic,
            key: "jm",
            action: "webview",
            cookie: "cf_clearance=abc; sid=123",
            url: "https://www.baozimh.com/comics",
            userAgent: "Mozilla/5.0 TestUA"
        )
        XCTAssertEqual(webAuth.message, "Cookie 已导入")
        let webAuthBody = try XCTUnwrap(JSONSerialization.jsonObject(with: try XCTUnwrap(MockURLProtocol.last?.body)) as? [String: Any])
        XCTAssertEqual(webAuthBody["action"] as? String, "webview")
        XCTAssertEqual(webAuthBody["cookie"] as? String, "cf_clearance=abc; sid=123")
        XCTAssertEqual(webAuthBody["url"] as? String, "https://www.baozimh.com/comics")
        XCTAssertEqual(webAuthBody["userAgent"] as? String, "Mozilla/5.0 TestUA")

        MockURLProtocol.respond(200, try fixtureData("comicPrompts"))
        let prompts = try await client.comicPrompts(mode: comic)
        XCTAssertEqual(prompts.prompts.count, 2)
        XCTAssertEqual(prompts.notices.count, 1)
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "GET")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/prompts")

        _ = try await client.comicPrompts(mode: comic, drain: true, source: "jm")
        let promptQuery = try queryItems(MockURLProtocol.last?.request.url)
        XCTAssertEqual(promptQuery["drain"], "1")
        XCTAssertEqual(promptQuery["source"], "jm")

        MockURLProtocol.respond(200, Data(#"{"ok":true}"#.utf8))
        try await client.respondComicPrompt(
            mode: comic,
            id: "prompt-1",
            reply: CoreComicPromptReplyRequest(cancelled: false, value: "ABCD", index: 0)
        )
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/prompts/prompt-1")
        let replyBody = try XCTUnwrap(JSONSerialization.jsonObject(with: try XCTUnwrap(MockURLProtocol.last?.body)) as? [String: Any])
        XCTAssertEqual(replyBody["cancelled"] as? Bool, false)
        XCTAssertEqual(replyBody["value"] as? String, "ABCD")
        XCTAssertEqual(replyBody["index"] as? Int, 0)

        MockURLProtocol.respond(200, Data(#"{"items":[{"sourceKey":"jm","comicId":"422866","title":"示例漫画","hasUpdate":true}]}"#.utf8))
        let shelf = try await client.comicShelf(mode: comic)
        XCTAssertEqual(shelf.first?.comicId, "422866")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/shelf")

        let checked = try await client.checkComicShelfUpdates(mode: comic)
        XCTAssertEqual(checked.first?.hasUpdate, true)
        XCTAssertEqual(MockURLProtocol.last?.request.httpMethod, "POST")
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path, "/api/v1/modes/comic/comic/shelf/check-updates")
    }

    // MARK: - Dynamic Filter Reset & Expansion

    func testComicFilterResetOnSourceAndCategoryChange() {
        let initial: [String: String] = [
            "source": "mycomic",
            "tab": "2",
            "category": "action",
            "opt0": "jp",
            "opt1": "completed",
        ]

        // Switching source clears tab, category, and all opt* keys.
        let afterSource = BrowseViewController.updatedFilter(initial, selecting: "baozi", forKey: "source", mode: comic)
        XCTAssertEqual(afterSource, ["source": "baozi"])

        // Switching category clears all opt* keys while keeping source.
        let afterCategory = BrowseViewController.updatedFilter(
            ["source": "mycomic", "category": "action", "opt0": "jp", "opt1": "completed"],
            selecting: "romance",
            forKey: "category",
            mode: comic
        )
        XCTAssertEqual(afterCategory, ["source": "mycomic", "category": "romance"])

        // Switching opt0 preserves source, category, and sibling opt1.
        let afterOpt = BrowseViewController.updatedFilter(
            ["source": "mycomic", "category": "action", "opt0": "jp", "opt1": "completed"],
            selecting: "cn",
            forKey: "opt0",
            mode: comic
        )
        XCTAssertEqual(afterOpt, ["source": "mycomic", "category": "action", "opt0": "cn", "opt1": "completed"])

        // Non-comic modes keep unrelated filter keys intact.
        let nonComic = BrowseViewController.updatedFilter(
            ["source": "a", "category": "drama", "opt0": "2026"],
            selecting: "b",
            forKey: "source",
            mode: .renren
        )
        XCTAssertEqual(nonComic, ["source": "b", "category": "drama", "opt0": "2026"])

        // 番茄's categories go by 频道, and a category's own filters do not fit another (#1718).
        let fanqie = ["gender": "1", "category": "7", "status": "0", "score": "9.0", "sub_category": "262"]
        XCTAssertEqual(BrowseViewController.updatedFilter(fanqie, selecting: "1", forKey: "category", mode: .fanqie),
                       ["gender": "1", "category": "1", "status": "0", "score": "9.0"])
        XCTAssertEqual(BrowseViewController.updatedFilter(fanqie, selecting: "0", forKey: "gender", mode: .fanqie),
                       ["gender": "0", "status": "0", "score": "9.0"])

        // Comic explore & category expand multi-row filters by default; shelf & other modes stay folded.
        XCTAssertTrue(BrowseViewController.defaultFiltersExpanded(mode: comic, channelId: "explore"))
        XCTAssertTrue(BrowseViewController.defaultFiltersExpanded(mode: comic, channelId: "category"))
        XCTAssertFalse(BrowseViewController.defaultFiltersExpanded(mode: comic, channelId: "shelf"))
        XCTAssertFalse(BrowseViewController.defaultFiltersExpanded(mode: .renren, channelId: "category"))
    }

    // MARK: - WebView Cookie Filtering & CAPTCHA Image Decoding

    func testComicWebAuthHelperCookieFilteringAndCaptchaDecoding() throws {
        XCTAssertEqual(ComicWebAuthHelper.rootDomain(for: "cn.baozimh.com"), "baozimh.com")
        XCTAssertEqual(ComicWebAuthHelper.rootDomain(for: "www.mycomic.com.tw"), "mycomic.com.tw")
        XCTAssertEqual(ComicWebAuthHelper.rootDomain(for: "192.168.1.5"), "192.168.1.5")

        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let makeCookie: (String, String, String, Date?) -> HTTPCookie = { name, value, domain, expires in
            var props: [HTTPCookiePropertyKey: Any] = [
                .name: name,
                .value: value,
                .domain: domain,
                .path: "/",
            ]
            if let expires { props[.expires] = expires }
            return HTTPCookie(properties: props)!
        }

        let cookies: [HTTPCookie] = [
            makeCookie("cf_clearance", "root-val", ".baozimh.com", now.addingTimeInterval(3600)),
            makeCookie("sid", "parent-sid", ".baozimh.com", nil),
            makeCookie("sid", "host-sid", "cn.baozimh.com", nil),
            makeCookie("cdn_key", "sub-val", "static-tw.baozimh.com", nil),
            makeCookie("expired", "old", ".baozimh.com", now.addingTimeInterval(-60)),
            makeCookie("other_site", "nope", ".example.org", nil),
        ]

        let result = ComicWebAuthHelper.filterAndFormatCookies(
            cookies,
            for: URL(string: "https://cn.baozimh.com/comics"),
            now: now
        )
        XCTAssertEqual(result.count, 3)
        XCTAssertEqual(result.header, "cf_clearance=root-val; sid=host-sid; cdn_key=sub-val")

        // Valid 1x1 transparent PNG data URL decodes into a UIImage.
        let oneByOnePNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="
        XCTAssertNotNil(ComicWebAuthHelper.decodeImageDataURL(oneByOnePNG))
        XCTAssertNil(ComicWebAuthHelper.decodeImageDataURL("not-a-valid-image"))
    }

    // MARK: - Helpers

    private func makeClient() throws -> CoreClient {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: configuration
        )
    }

    private func fixtureData(_ key: String) throws -> Data {
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "contract_fixtures", withExtension: "json"))
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        return try JSONSerialization.data(withJSONObject: try XCTUnwrap(root[key], "fixture \(key)"))
    }

    private func decode<T: Decodable>(_ type: T.Type, _ key: String) throws -> T {
        try CoreJSON.decoder().decode(type, from: fixtureData(key))
    }

    private func queryItems(_ url: URL?) throws -> [String: String] {
        let components = try XCTUnwrap(url.flatMap { URLComponents(url: $0, resolvingAgainstBaseURL: false) })
        return Dictionary(uniqueKeysWithValues: (components.queryItems ?? []).map { ($0.name, $0.value ?? "") })
    }
}
