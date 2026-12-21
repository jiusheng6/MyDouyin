import XCTest
@testable import MyDouyin

/// Comment posting, offline downloads and companion QR pairing: the wire shapes shared with the
/// Go core, where offline playback reads its file from, and every QR form a desktop may show.
final class FeatureContractTests: XCTestCase {

    func testIOSUpdateUsesPublishedIPAInsteadOfAndroidVersion() throws {
        let digest = String(repeating: "a", count: 64)
        let data = Data("""
        {"version":"0.5.0","assets":{
          "mydouyin-tv-0.5.0-universal.apk":{"sha256":"\(digest)"},
          "mydouyin-ios-0.4.9-unsigned.ipa":{"sha256":"\(digest)"},
          "mydouyin-ios-0.4.10-unsigned.ipa":{"sha256":"\(digest)"},
          "mydouyin-ios-0.6.0-unsigned.ipa":{"sha256":"bad"}
        }}
        """.utf8)
        let manifest = try JSONDecoder().decode(MobileReleaseManifest.self, from: data)
        XCTAssertEqual(manifest.iosVersion, "0.4.10")
        XCTAssertNil(MobileReleaseManifest(assets: [:]).iosVersion)
    }

    // MARK: - Companion pairing QR

    func testPairQRParsesEveryForm() {
        let full = CompanionPairQRPayload(host: "192.168.1.10", port: 43220, code: "123456", name: "书房电脑")
        XCTAssertEqual(CompanionPairQRParser.parse("mydouyin://pair?host=192.168.1.10&port=43220&code=123456&name=%E4%B9%A6%E6%88%BF%E7%94%B5%E8%84%91"), full)
        XCTAssertEqual(CompanionPairQRParser.parse(#"{"host":"192.168.1.10","port":43220,"code":"123456","name":"书房电脑"}"#), full)
        XCTAssertEqual(CompanionPairQRParser.parse(#" {"host":"192.168.1.10","port":"43220","code":123456,"name":"书房电脑"} "#), full)

        let plain = CompanionPairQRPayload(host: "192.168.1.10", port: 43221, code: "654321")
        XCTAssertEqual(CompanionPairQRParser.parse("http://192.168.1.10:43221/pair?code=654321"), plain)
        XCTAssertEqual(CompanionPairQRParser.parse("https://example.com/pair?host=192.168.1.10&port=43221&code=654321"), plain)
        XCTAssertEqual(CompanionPairQRParser.parse("192.168.1.10:43221/654321"), plain)
        XCTAssertEqual(CompanionPairQRParser.parse("192.168.1.10:43221?code=654321"), plain)
        XCTAssertEqual(CompanionPairQRParser.parse("192.168.1.10:43221#654321"), plain)

        XCTAssertEqual(CompanionPairQRParser.parse("[fd7a:115c::1]:43221/654321"), CompanionPairQRPayload(host: "fd7a:115c::1", port: 43221, code: "654321"))
        XCTAssertEqual(CompanionPairQRParser.parse("nas.local/654321"), CompanionPairQRPayload(host: "nas.local", port: 43220, code: "654321"), "the port defaults to 43220")
        XCTAssertEqual(CompanionPairQRParser.parse("mydouyin://pair?host=nas.local&code=654321")?.port, 43220)
    }

    func testPairQRBareCodeLeavesThePeerOpen() throws {
        let payload = try XCTUnwrap(CompanionPairQRParser.parse("\n012345 "))
        XCTAssertTrue(payload.isCodeOnly)
        XCTAssertEqual(payload.code, "012345")
        XCTAssertEqual(payload.port, 43220)
        XCTAssertFalse(try XCTUnwrap(CompanionPairQRParser.parse("10.0.0.2:43220/012345")).isCodeOnly)
    }

    func testPairQRRejectsWhatIsNotAPairingCode() {
        for raw in [
            "", "12345", "1234567", "12345a", "１２３４５６",
            "https://www.douyin.com/video/7300000000000000000",
            "mydouyin://pair?host=10.0.0.2&code=12345",
            "mydouyin://pair?code=123456",
            "ftp://10.0.0.2/123456",
            "10.0.0.2:99999/123456",
            "10.0.0.2:43220",
            #"{"host":"10.0.0.2","port":43220}"#,
            #"{"code":"123456"}"#,
            "bad host!:43220/123456",
        ] {
            XCTAssertNil(CompanionPairQRParser.parse(raw), raw)
        }
    }

    // MARK: - Opening a card

    func testTappedCardsPlayAtOnce() {
        XCTAssertEqual(card(.bili).destination, .player(.longPlayer))
        XCTAssertEqual(card(.bili, id: "ugc_season:42", totalEpisodes: 30).destination, .player(.longPlayer), "a collection plays its first video")
        XCTAssertEqual(card(.renren, totalEpisodes: 24).destination, .player(.longPlayer))
        XCTAssertEqual(card(.tvbox).destination, .player(.longPlayer))
        XCTAssertEqual(card(.hongguo, totalEpisodes: 80).destination, .player(.dramaBinge))
        XCTAssertEqual(card(.douyin).destination, .player(.shortFeed))
        XCTAssertEqual(card(.fanqie).destination, .player(.reader))
        XCTAssertEqual(card(.ximalaya).destination, .player(.audio))
    }

    func testCardsWithNothingToPlayGoElsewhere() {
        let user = card(.douyin, id: "user:MS4w")
        XCTAssertEqual(user.destination, .creator)
        XCTAssertEqual(user.creatorId, "MS4w")
        XCTAssertEqual(card(.bili, extra: ["kind": .string("user")]).destination, .creator)
        XCTAssertEqual(card(.bili, id: "dyn:9").destination, .post)
        let note = card(.dongpian, extra: ["contentKind": .string("gallery"), "authorToken": .string("tk")])
        XCTAssertEqual(note.destination, .post, "a plugin's photo note opens its post, not a player")
        XCTAssertEqual(note.authorToken, "tk")
        XCTAssertEqual(card(.dongpian, extra: ["contentKind": .string("video")]).destination, .player(.longPlayer))
        XCTAssertEqual(card(.hongguo, extra: ["reservationOnly": .bool(true)]).destination, .upcoming)
    }

    func testStartEpisodeLeavesASeriesToItsResumePoint() {
        XCTAssertEqual(card(.bili).startEpisodeIndex, 0, "a single video starts at once")
        XCTAssertNil(card(.renren, totalEpisodes: 24).startEpisodeIndex, "the detail names the episode left off at")
        XCTAssertEqual(card(.renren, episode: 5, totalEpisodes: 24).startEpisodeIndex, 4, "a history card knows its episode")
    }

    func testSeasonCardPlaysThatSeason() {
        let show = card(.renren, id: "s1", totalEpisodes: 10)
        let detail = MediaDetailData(
            card: show, seriesTitle: "", seriesMeta: "", studioName: "", description: "", year: "", area: "",
            tags: [], actors: [], castMembers: [], seasons: [], activeSeasonIndex: 0, originalNovelCard: nil,
            routes: [], resumeRouteId: "", resumeEpisodeIndex: 0, resumePositionSec: 0,
            collected: false, followed: false, related: [], comments: []
        )
        let second = SeasonItem(
            seasonNumber: 2, label: "第 2 季", title: "", episodeCount: 12, score: "", ratingCountText: "",
            heatValueText: "", heatLabel: "", collectCountText: "", description: "", mood: .inkPorcelain,
            monogram: "", episodes: [], seriesId: "s2"
        )
        XCTAssertEqual(detail.card(for: second).id, "s2")
        XCTAssertEqual(detail.card(for: second).totalEpisodes, 12)
        var first = second
        first.seriesId = "s1"
        XCTAssertEqual(detail.card(for: first), show, "the detail's own season is its own card")
    }

    // MARK: - Opening a drama (#1148)

    /// The core's answer for drama `id`: six episodes, left off at the fifth.
    private func dramaDetailJSON(_ id: String) -> Data {
        let episodes = (0..<6).map { #"{"index":\#($0),"id":"\#(id)-e\#($0)","title":"第\#($0 + 1)集"}"# }.joined(separator: ",")
        return Data(#"{"card":{"source":"hongguo","id":"\#(id)","title":"剧"},"routes":[{"id":"route-0","name":"选集","episodes":[\#(episodes)]}],"resumeRouteId":"route-0","resumeEpisodeIndex":4,"resumePositionSec":30}"#.utf8)
    }

    @MainActor
    private func dramaPlayer() throws -> (store: AppStore, router: AppRouter, presenter: UIViewController, window: UIWindow) {
        MockURLProtocol.reset()
        let suite = "FeatureContractTests.drama"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defaults.removePersistentDomain(forName: suite)
        let client = try makeClient()
        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        store.attachCore(state: .stopped, client: client, repository: CoreMediaRepository(client: client))
        let presenter = UIViewController()
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 820, height: 1180))
        window.rootViewController = presenter
        window.makeKeyAndVisible()
        return (store, AppRouter(store: store), presenter, window)
    }

    /// The bodies of POST /api/v1/play so far, as (id, episodeIndex, episodeId): the episode shown
    /// and, in no set order, the neighbours warmed beside it.
    private func playRequests() throws -> [(String, Int, String)] {
        try MockURLProtocol.captured(path: "/api/v1/play").map {
            let body = try CoreJSON.decoder().decode(CorePlayRequest.self, from: $0.body)
            return (body.id, body.episodeIndex, body.episodeId)
        }
    }

    @MainActor
    private func waitUntil(_ timeout: TimeInterval = 3, _ condition: () throws -> Bool) async rethrows {
        let deadline = Date().addingTimeInterval(timeout)
        while try !condition(), Date() < deadline {
            try? await Task.sleep(for: .milliseconds(20))
        }
    }

    /// A tapped 红果 card shows its player before the core answers; the player asks for the episodes
    /// alone and then plays the one the series was left off at.
    @MainActor
    func testDramaCardOpensItsPlayerAtOnceAndPlaysWhereLeftOff() async throws {
        let (_, router, presenter, window) = try dramaPlayer()
        defer { window.isHidden = true; MockURLProtocol.reset() }
        MockURLProtocol.route("/api/v1/modes/hongguo/detail", 200, dramaDetailJSON("71001"))
        MockURLProtocol.delay("/api/v1/modes/hongguo/detail", 0.5)

        router.openCard(card(.hongguo, id: "71001", totalEpisodes: 6), playlist: [], from: presenter)
        XCTAssertTrue(presenter.presentedViewController is ShortFeedViewController, "the player is on screen before the core answers")
        XCTAssertTrue(try playRequests().isEmpty, "nothing plays a stand-in episode")

        try await waitUntil { try !playRequests().isEmpty }
        let details = MockURLProtocol.captured(path: "/api/v1/modes/hongguo/detail")
        XCTAssertEqual(details.count, 1, "the episodes are asked for once")
        XCTAssertEqual(details.first.flatMap { URLComponents(url: $0.request.url!, resolvingAgainstBaseURL: false) }?
            .queryItems?.first { $0.name == "episodesOnly" }?.value, "1")
        try await waitUntil { try playRequests().contains { $0.2 == "71001-e4" } }
        let played = try playRequests()
        XCTAssertTrue(played.contains { $0 == ("71001", 4, "71001-e4") }, "plays the episode the series was left off at: \(played)")
        XCTAssertFalse(played.contains { $0.1 == 0 }, "not the first episode: \(played)")
    }

    /// Another drama opened in the player before the first one's episodes came is the one that plays.
    @MainActor
    func testDramaSwitchedToBeforeItsEpisodesComeIsTheOneThatPlays() async throws {
        let (_, router, presenter, window) = try dramaPlayer()
        defer { window.isHidden = true; MockURLProtocol.reset() }
        MockURLProtocol.route("/api/v1/modes/hongguo/detail", 200, dramaDetailJSON("shared"))
        MockURLProtocol.delay("/api/v1/modes/hongguo/detail", 0.4)

        router.openCard(card(.hongguo, id: "first", totalEpisodes: 6), playlist: [], from: presenter)
        let player = try XCTUnwrap(presenter.presentedViewController as? ShortFeedViewController)
        let second = card(.hongguo, id: "second", totalEpisodes: 6)
        player.reload(items: [second], kind: .dramaBinge(card: second, detail: nil, startEpisode: 1))

        try await waitUntil { try !playRequests().isEmpty }
        try await Task.sleep(for: .milliseconds(600))
        let played = try playRequests()
        XCTAssertFalse(played.contains { $0.0 == "first" }, "the first drama's late answer plays nothing: \(played)")
        XCTAssertTrue(played.contains { $0.0 == "second" && $0.1 == 1 }, "the episode asked for: \(played)")
        XCTAssertFalse(played.contains { $0.1 == 4 }, "not the resume point: \(played)")
    }

    /// A detail page that has the episodes hands them over: the player plays without asking again.
    @MainActor
    func testDramaPlayedFromItsDetailPageDoesNotAskForTheEpisodesAgain() async throws {
        let (store, router, presenter, window) = try dramaPlayer()
        defer { window.isHidden = true; MockURLProtocol.reset() }
        let drama = card(.hongguo, id: "71001", totalEpisodes: 6)
        let detail = try XCTUnwrap(store.coreRepository).detail(
            try CoreJSON.decoder().decode(CoreDetail.self, from: dramaDetailJSON("71001"))
        )

        router.play(drama, episodeIndex: 2, playlist: [], detail: detail, from: presenter)
        try await waitUntil { try playRequests().contains { $0.2 == "71001-e2" } }
        let played = try playRequests()
        XCTAssertTrue(played.contains { $0.2 == "71001-e2" }, "plays the episode picked: \(played)")
        XCTAssertTrue(MockURLProtocol.captured(path: "/api/v1/modes/hongguo/detail").isEmpty)
    }

    private func card(
        _ source: ModeID, id: String = "1", episode: Int = 0, totalEpisodes: Int = 0, extra: [String: JSONValue] = [:]
    ) -> MediaCard {
        MediaCard(
            id: id, source: source, title: "标题", subtitle: "", author: "", authorId: "", aspect: .landscape,
            badge: "", categoryTag: "", score: "", durationSec: 0, progressSec: 0, episode: episode,
            totalEpisodes: totalEpisodes, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "",
            commentCountText: "", publishedText: "", artworkMood: .inkPorcelain, artworkMonogram: "", coverURL: nil,
            extra: extra
        )
    }

    // MARK: - Reader pages

    @MainActor
    func testChapterPagesCoverTheTextOnceInOrder() {
        let font = UIFont.systemFont(ofSize: 18)
        let paragraphs = (0..<40).map { "第\($0)段" + String(repeating: "这是一段用来分页的正文。", count: 6) }
        var starts: [Int] = []
        let text = NSMutableAttributedString()
        for paragraph in paragraphs {
            if text.length > 0 { text.append(NSAttributedString(string: "\n")) }
            starts.append(text.length)
            text.append(NSAttributedString(string: paragraph, attributes: [.font: font]))
        }
        let pages = ChapterPages(text: text, paragraphStarts: starts, pageSize: CGSize(width: 340, height: 600), background: .white)

        XCTAssertGreaterThan(pages.count, 3, "40 long paragraphs do not fit one phone page")
        var next = 0
        for page in 0..<pages.count {
            let range = pages.characterRange(of: page)
            XCTAssertEqual(range.location, next, "page \(page) starts where page \(page - 1) stopped")
            XCTAssertGreaterThan(range.length, 0)
            next = NSMaxRange(range)
        }
        XCTAssertEqual(next, text.length, "the pages end on the chapter's last character")

        let middle = pages.characterRange(of: 2).location + 3
        XCTAssertEqual(pages.index(for: .character(middle)), 2)
        XCTAssertEqual(pages.index(for: .last), pages.count - 1)
        let resumePage = pages.index(for: .paragraph(30))
        XCTAssertTrue(NSLocationInRange(starts[30], pages.characterRange(of: resumePage)), "a resume paragraph opens on its page")
        XCTAssertEqual(pages.paragraph(containing: starts[30] + 5), 30)
    }

    // MARK: - Comments

    func testCommentPageCanPostDefaultsToReadOnly() throws {
        let open = try CoreJSON.decoder().decode(CoreCommentPage.self, from: Data(#"{"items":null,"canPost":true}"#.utf8))
        XCTAssertTrue(open.canPost)
        XCTAssertEqual(open.items, [])
        let old = try CoreJSON.decoder().decode(CoreCommentPage.self, from: Data(#"{"items":[],"nextCursor":"c","hasMore":true}"#.utf8))
        XCTAssertFalse(old.canPost, "a core without canPost reads as read-only")
    }

    func testPostCommentSendsTheReplyTargetOnly() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, Data(#"{"id":"c9","author":"我","text":"好看","replies":null}"#.utf8))
        let posted = try await client.postComment(mode: "douyin", id: "7300", text: "好看", replyId: "c1")
        XCTAssertEqual(posted.id, "c9")
        XCTAssertEqual(posted.replies, [])

        let captured = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertEqual(captured.request.url?.path(), "/api/v1/modes/douyin/comments")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: captured.body) as? [String: Any])
        XCTAssertEqual(body["id"] as? String, "7300")
        XCTAssertEqual(body["text"] as? String, "好看")
        XCTAssertEqual(body["replyId"] as? String, "c1")
        XCTAssertNil(body["replyToReplyId"], "an unset reply target is left out")
    }

    // MARK: - Downloads

    func testDownloadItemDecodesAndDefaultsMissingFields() throws {
        let items = try CoreJSON.decoder().decode(CoreDownloadsResponse.self, from: Data("""
        {"items":[
          {"jobId":"j1","source":"bili","id":"BV1","title":"第一集","episodeIndex":2,"episodeId":"ep3",
           "mediaType":"video","streamType":"hls","status":"downloading","progress":0.42,
           "bytesDone":4200,"bytesTotal":10000,"filePath":"","fileUrl":"/api/v1/downloads/j1/index.m3u8",
           "error":null,"createdAt":"2026-12-14T10:00:00Z","updatedAt":"2026-12-14T10:01:00Z"},
          {"jobId":"j2","status":"completed"},
          {"jobId":"j3","status":"canceled"},
          {"jobId":"j4","status":"failed","error":"403"}
        ]}
        """.utf8)).items
        let first = items[0]
        XCTAssertEqual(first.source.rawValue, "bili")
        XCTAssertEqual(first.episodeIndex, 2)
        XCTAssertEqual(first.progress, 0.42)
        XCTAssertEqual(first.bytesTotal, 10000)
        XCTAssertEqual(first.error, "", "null reads as empty")
        XCTAssertEqual(items[1].title, "", "missing fields read as empty")
        XCTAssertEqual(items.map(\.phase), [.active, .completed, .failed, .failed])
    }

    func testDownloadRoutes() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, Data(#"{"jobId":"j1","status":"queued"}"#.utf8))
        let queued = try await client.enqueueDownload(CoreDownloadRequest(source: "youtube", id: "v1", episodeIndex: 1, quality: "1080"))
        XCTAssertEqual(queued.jobId, "j1")
        var captured = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual(captured.request.httpMethod, "POST")
        XCTAssertEqual(captured.request.url?.path(), "/api/v1/downloads")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: captured.body) as? [String: Any])
        XCTAssertEqual(body["source"] as? String, "youtube")
        XCTAssertEqual(body["episodeIndex"] as? Int, 1)
        XCTAssertEqual(body["quality"] as? String, "1080")

        MockURLProtocol.respond(200, Data(#"{"items":null}"#.utf8))
        let listed = try await client.downloads()
        XCTAssertEqual(listed, [])
        XCTAssertEqual(MockURLProtocol.last?.request.url?.path(), "/api/v1/downloads")

        MockURLProtocol.respond(200, Data())
        try await client.cancelDownload(jobId: "j1")
        captured = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual("\(captured.request.httpMethod ?? "") \(captured.request.url?.path() ?? "")", "POST /api/v1/downloads/j1/cancel")
        try await client.retryDownload(jobId: "j1")
        captured = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual("\(captured.request.httpMethod ?? "") \(captured.request.url?.path() ?? "")", "POST /api/v1/downloads/j1/retry")
        try await client.deleteDownload(jobId: "j1")
        captured = try XCTUnwrap(MockURLProtocol.last)
        XCTAssertEqual("\(captured.request.httpMethod ?? "") \(captured.request.url?.path() ?? "")", "DELETE /api/v1/downloads/j1")
    }

    func testDownloadSendsTheSiteCoverNotTheCoreProxy() throws {
        let client = try makeClient()
        let site = "https://p3.douyinpic.com/a.heic?x=1&y=2"
        XCTAssertEqual(client.rawImageURL(client.imageURL(for: site, source: "douyin")), site)
        XCTAssertEqual(client.rawImageURL(URL(string: site)), site)
        XCTAssertEqual(client.rawImageURL(nil), "")
    }

    // MARK: - Offline playback

    func testOfflinePlaybackPrefersTheFileOnDisk() throws {
        let file = FileManager.default.temporaryDirectory.appending(path: "offline-\(UUID().uuidString).mp4")
        try Data("mp4".utf8).write(to: file)
        defer { try? FileManager.default.removeItem(at: file) }
        let repository = CoreMediaRepository(client: try makeClient())

        var item = CoreDownloadItem(jobId: "j1", source: "bili", id: "BV1", title: "第一集", mediaType: "video",
                                    streamType: "progressive", status: "completed", filePath: file.path,
                                    fileUrl: "/api/v1/downloads/j1/file")
        let session = try XCTUnwrap(repository.offlineSession(item))
        XCTAssertEqual(session.streamURL, file)
        XCTAssertEqual(session.streamKind, .progressive)
        XCTAssertEqual(session.sessionId, "", "no core play session to close")
        XCTAssertEqual(session.card.extra["offlineJobId"], .string("j1"))
        XCTAssertNotNil(item.localFile(), "a progressive file on disk can be exported")

        item.filePath = file.path + ".gone"
        let fallback = try XCTUnwrap(repository.offlineSession(item)?.streamURL)
        XCTAssertEqual(fallback.path(), "/api/v1/downloads/j1/file", "a missing file falls back to the core's copy")
        XCTAssertEqual(fallback.host(), "127.0.0.1")
        XCTAssertTrue(fallback.query()?.contains("token=test-token") ?? false)
        XCTAssertNil(item.localFile(), "nothing to export once the file is gone")
    }

    func testOfflinePlaybackOfAnHLSBundleUsesTheCoreURL() throws {
        let repository = CoreMediaRepository(client: try makeClient())
        let hls = CoreDownloadItem(jobId: "j2", source: "youtube", id: "v1", mediaType: "video", streamType: "hls",
                                   status: "completed", fileUrl: "/api/v1/downloads/j2/index.m3u8")
        let session = try XCTUnwrap(repository.offlineSession(hls))
        XCTAssertEqual(session.streamURL?.path(), "/api/v1/downloads/j2/index.m3u8")
        XCTAssertEqual(session.streamKind, .hls)

        XCTAssertNil(repository.offlineSession(CoreDownloadItem(jobId: "j3", streamType: "hls", status: "downloading", fileUrl: "/x.m3u8")),
                     "an unfinished job does not play")
        XCTAssertNil(repository.offlineSession(CoreDownloadItem(jobId: "j4", streamType: "progressive", status: "completed", filePath: "/nope.mp4")),
                     "nothing on disk and no core copy")
    }

    // MARK: - Launch page (#1112)

    @MainActor
    func testLaunchPageSurvivesRelaunchAndOpensOnTheChosenTab() throws {
        let suite = "MyDouyinTests.launch.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }

        let fresh = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        fresh.attachCore(state: .unavailable, client: nil, repository: nil)
        XCTAssertEqual(fresh.activeMode, .douyin, "a fresh install opens on 抖音 as before")
        XCTAssertEqual(fresh.activeChannelId(for: .douyin), "recommend", "on its first tab as before")
        XCTAssertEqual(fresh.activeChannelId(for: .hongguo), "recommend")

        fresh.setLaunchMode(.hongguo)
        fresh.setLaunchChannel("theater", for: .hongguo)
        fresh.setLaunchChannel("picks", for: .douyin)
        XCTAssertEqual(fresh.settings.defaultMode, .hongguo, "the core's default mode follows")

        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        relaunched.attachCore(state: .unavailable, client: nil, repository: nil)
        XCTAssertEqual(relaunched.activeMode, .hongguo, "the chosen platform opens")
        XCTAssertEqual(relaunched.activeChannelId(for: .hongguo), "theater")
        let opened = try XCTUnwrap(relaunched.channels(for: .hongguo).first { $0.id == "theater" })
        XCTAssertFalse(opened.kind.isImmersiveSwipe, "a browse tab: no swipe feed starts playing on open")
        XCTAssertEqual(relaunched.activeChannelId(for: .douyin), "picks")

        relaunched.selectChannel("recommend", for: .douyin)
        XCTAssertEqual(relaunched.activeChannelId(for: .douyin), "recommend", "a tab picked this session wins")

        relaunched.setLaunchChannel("gone", for: .tiktok)
        XCTAssertEqual(relaunched.activeChannelId(for: .tiktok), "foryou", "a tab the mode no longer has falls back to its first")
        relaunched.setLaunchChannel(nil, for: .hongguo)
        XCTAssertEqual(AppStore(repository: MockMediaRepository.shared, defaults: defaults).launchChannels[.hongguo], nil)
    }

    // MARK: - MyLive (#1111)

    @MainActor
    func testLiveFollowsAPastedLinkAndOpensOnOneRoom() async throws {
        let suite = "MyDouyinTests.live.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let client = try makeClient()
        MockURLProtocol.route("/api/v1/live/follows", 200, Data(#"{"card":{"source":"live","id":"huya:660000","author":"TheShy","isLive":true},"added":true}"#.utf8))
        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        store.attachCore(state: .stopped, client: client, repository: CoreMediaRepository(client: client))

        let (card, added) = try await store.followLive(input: "https://www.huya.com/660000")
        XCTAssertTrue(added)
        XCTAssertEqual(card.id, "huya:660000")
        XCTAssertEqual(card.author, "TheShy")
        XCTAssertTrue(card.isLive)
        let sent = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/live/follows").first)
        XCTAssertEqual(sent.request.httpMethod, "POST")
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: sent.body) as? [String: Any])
        XCTAssertEqual(body["input"] as? String, "https://www.huya.com/660000")

        XCTAssertEqual(store.liveGridLayout, .single, "a room opens on its own, not in a 2×2 grid")
        store.setLiveGridLayout(.quad)
        XCTAssertEqual(AppStore(repository: MockMediaRepository.shared, defaults: defaults).liveGridLayout, .quad, "a layout picked in the player is kept")
    }

    // MARK: - Backup files (#1110)

    @MainActor
    func testBackupFilesPassThroughToTheCoreAsTheDesktopWroteThem() async throws {
        let client = try makeClient()
        MockURLProtocol.respond(200, Data("{}".utf8))
        let liveFile = Data(#"{"schema":"mylive-follows","channels":[{"platform":"huya","roomId":"660000"}]}"#.utf8)
        MockURLProtocol.route("/api/v1/live/follows/backup", 200, liveFile)
        MockURLProtocol.route("/api/v1/hongguo/backup", 200, Data(#"{"added":1,"updated":2,"skipped":0}"#.utf8))
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .stopped, client: client, repository: CoreMediaRepository(client: client))

        let exported = try await store.exportBackup(.liveFollows)
        XCTAssertEqual(exported, liveFile, "the core's file is handed on byte for byte")

        let hongguoFile = Data(#"{"kind":"mydouyin-hongguo-history","version":1,"entries":[]}"#.utf8)
        let refreshed = XCTNSNotificationExpectation(name: .myDouyinHongguoDidSync, object: store)
        let result = try await store.importBackup(.hongguoTrack, data: hongguoFile)
        XCTAssertEqual(result, CoreBackupImportResult(added: 1, updated: 2, skipped: 0))
        let sent = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/hongguo/backup").last)
        XCTAssertEqual(sent.request.httpMethod, "POST")
        XCTAssertEqual(sent.body, hongguoFile, "the picked file goes to the core as it is")
        await fulfillment(of: [refreshed], timeout: 5)
        XCTAssertEqual(BackupTransfer.summary(result, file: .hongguoTrack), "已导入红果追剧：新增 1 部，更新进度 2 部")
    }

    // MARK: - Helpers

    override func tearDown() {
        MockURLProtocol.reset()
        super.tearDown()
    }

    private func makeClient() throws -> CoreClient {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: configuration
        )
    }
}
