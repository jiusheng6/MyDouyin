import AVFoundation
import Network
import UIKit
import XCTest
@testable import MyDouyin

/// A real HTTP server on the loopback that never answers `/api/v1/danmaku` and answers the rest at once.
private final class HalfStuckServer: @unchecked Sendable {
    private let listener: NWListener
    private let queue = DispatchQueue(label: "HalfStuckServer")
    private var held: [NWConnection] = []

    init() throws { listener = try NWListener(using: .tcp, on: .any) }

    func start() async -> UInt16 {
        await withCheckedContinuation { ready in
            listener.stateUpdateHandler = { [listener] state in
                if case .ready = state { ready.resume(returning: listener.port!.rawValue) }
            }
            listener.newConnectionHandler = { [self] connection in
                held.append(connection)
                connection.start(queue: queue)
                connection.receive(minimumIncompleteLength: 1, maximumLength: 65536) { data, _, _, _ in
                    guard let data, !String(decoding: data, as: UTF8.self).contains("/danmaku") else { return }
                    let body = #"{"friends":[{"id":"sec-1","name":"阿明"}]}"#
                    let reply = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: \(body.utf8.count)\r\n\r\n\(body)"
                    connection.send(content: Data(reply.utf8), completion: .contentProcessed { _ in })
                }
            }
            listener.start(queue: queue)
        }
    }

    func stuck() -> Int { queue.sync { held.count } }

    func stop() {
        queue.sync { held.forEach { $0.cancel() } }
        listener.cancel()
    }
}

/// #1962: 抖音's feed goes on by itself, and its share sheet does not wait on everything else the app asks the core.
@MainActor
final class DouyinAutoplayAndShare1962Tests: XCTestCase {
    private var window: UIWindow?
    private var clip: URL?

    override func tearDown() async throws {
        if let clip { try? FileManager.default.removeItem(at: clip) }
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    func testSlowReadsDoNotHoldUpTheFriends() async throws {
        let server = try HalfStuckServer()
        let port = await server.start()
        defer { server.stop() }
        let client = try CoreClient(endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:\(port)", token: "t"))
        let slow = (0..<8).map { n in Task { try? await client.danmaku(endpoint: "/api/v1/danmaku?n=\(n)", segment: 1) } }
        defer { slow.forEach { $0.cancel() } }
        try await Task.sleepCompat(milliseconds: 500)
        XCTAssertEqual(server.stuck(), 8, "every slow read reached the core")

        var friends: [CoreDouyinShareFriend] = []
        let read = Task { friends = (try? await client.douyinShareFriends()) ?? [] }
        defer { read.cancel() }
        await waitFor("the friends, beside eight reads still waiting", in: nil) { !friends.isEmpty }
    }

    /// Opened a second time the sheet has last time's friends to tap, however long the new list takes.
    func testTheSheetOpensWithTheFriendsItLastHad() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/douyin/share/friends", 200, Data(#"{"friends":[{"id":"sec-1","uid":"1","name":"阿明"}]}"#.utf8))
        _ = try await harness.store.loadShareFriends()
        let sheet = DouyinShareSheetController(
            card: harness.card("7345678901234567890"), isSignedIn: true, knownFriends: harness.store.knownShareFriends,
            loadFriends: { try await Task.sleepCompat(seconds: 60); return [] },
            sendShare: { _, _ in throw CancellationError() }, onSystemShare: {}, onRequestSignIn: {}
        )
        window = harness.show(sheet)
        await waitFor("阿明", in: window) { sheet.view.shows("阿明") }
        XCTAssertFalse(sheet.view.shows("正在加载抖音好友"))
    }

    // MARK: - 连播

    private func openFeed(_ harness: DouyinHarness) async throws -> ShortFeedViewController {
        let file = try await DouyinHarness.clip()
        clip = file
        for id in ["a", "b", "c"] {
            MockURLProtocol.route("/api/v1/play?id=\(id)", 200, Data(#"{"sessionId":"s-\#(id)","source":"douyin","id":"\#(id)","streamUrl":"\#(file.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        }
        let feed = ShortFeedViewController(items: ["a", "b", "c"].map { harness.card($0) }, embedded: false, store: harness.store, router: harness.router)
        window = harness.show(feed)
        await waitFor("the video", in: window) { self.player(in: feed)?.currentItem != nil }
        return feed
    }

    private func player(in feed: ShortFeedViewController) -> AVPlayer? {
        feed.view.shown(PlayerVideoView.self).compactMap(\.playerLayer.player).first { $0.currentItem != nil && $0.timeControlStatus != .paused }
    }

    /// The video on screen comes to its end.
    private func end(_ feed: ShortFeedViewController) async {
        await waitFor("a video playing", in: window) { self.player(in: feed) != nil }
        NotificationCenter.default.post(name: AVPlayerItem.didPlayToEndTimeNotification, object: player(in: feed)?.currentItem)
    }

    func testAVideoGoesOnToTheNextWhile连播IsOn() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let feed = try await openFeed(harness)
        await end(feed)
        await waitFor("the next video", in: window) { feed.currentPageIndex == 1 }

        // The switch is in the share sheet, and the comments of a video keep it on screen.
        feed.triggerShareForCurrentPageForTesting()
        let sheet = try XCTUnwrap(feed.presentedViewController as? DouyinShareSheetController)
        XCTAssertTrue(sheet.utilityActionTitles.prefix(5).contains("关闭连播"), "\(sheet.utilityActionTitles)")
        await end(feed)
        XCTAssertEqual(feed.currentPageIndex, 1)
        await waitFor("the sheet on screen", in: window) { !sheet.isBeingPresented }
        XCTAssertTrue(sheet.triggerUtilityAction(id: "autoplay"))
        await waitFor("连播 off", in: window) { !harness.store.settings.autoplayNext && feed.presentedViewController == nil }
        await end(feed)
        XCTAssertEqual(feed.currentPageIndex, 1, "off, the video plays again")
        await waitFor("the same video again", in: window) { self.player(in: feed) != nil }
    }

    /// #1974: each 抖音 video plays over, the one swiped to as well, though 连播 is on; 连播 turned on from the sheet ends it.
    func test单视频循环PlaysEveryVideoOver() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let feed = try await openFeed(harness)
        XCTAssertFalse(harness.store.settings.douyinLoopSingle, "off until asked for")
        harness.store.settings.douyinLoopSingle = true
        await end(feed)
        XCTAssertEqual(feed.currentPageIndex, 0)
        feed.scrollToPage(1, animated: false)
        await end(feed)
        XCTAssertEqual(feed.currentPageIndex, 1, "the next one loops too")
        XCTAssertTrue(harness.store.settings.autoplayNext, "连播 is left as it was")

        feed.triggerShareForCurrentPageForTesting()
        let sheet = try XCTUnwrap(feed.presentedViewController as? DouyinShareSheetController)
        XCTAssertTrue(sheet.utilityActionTitles.contains("开启连播") && sheet.utilityActionTitles.contains("关闭循环"))
        await waitFor("the sheet on screen", in: window) { !sheet.isBeingPresented }
        XCTAssertTrue(sheet.triggerUtilityAction(id: "autoplay"))
        await waitFor("the loop over", in: window) { !harness.store.settings.douyinLoopSingle && feed.presentedViewController == nil }
        await end(feed)
        await waitFor("the next video", in: window) { feed.currentPageIndex == 2 }
    }

    func test单视频循环IsKeptByTheCoreAndExcludes播完暂停() {
        var base = CoreSettings()
        base.douyinPauseAtEnd = true
        XCTAssertTrue(CoreMediaRepository.coreSettings(from: AppSettings(), base: base).douyinPauseAtEnd)
        var app = AppSettings()
        app.douyinLoopSingle = true
        let saved = CoreMediaRepository.coreSettings(from: app, base: base)
        XCTAssertTrue(saved.douyinLoopSingle && !saved.douyinPauseAtEnd)
        XCTAssertTrue(CoreMediaRepository.appSettings(from: saved, local: AppSettings()).douyinLoopSingle)
    }
}
