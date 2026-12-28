import UIKit
import XCTest
@testable import MyDouyin

@MainActor
final class StartupAndHongguoPillTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!
    private var tempCacheDir: URL!

    override func setUp() {
        super.setUp()
        MockURLProtocol.reset()
        suiteName = "StartupAndHongguoPillTests.\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)!
        defaults.removePersistentDomain(forName: suiteName)
        tempCacheDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("MyDouyinStartupTests-\(UUID().uuidString)", isDirectory: true)
    }

    override func tearDown() {
        MockURLProtocol.reset()
        defaults.removePersistentDomain(forName: suiteName)
        try? FileManager.default.removeItem(at: tempCacheDir)
        defaults = nil
        suiteName = nil
        tempCacheDir = nil
        super.tearDown()
    }

    private func mockSessionConfiguration() -> URLSessionConfiguration {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockURLProtocol.self]
        return config
    }

    private func makeClient(apiBaseUrl: String = "http://127.0.0.1:43210", token: String = "test-token") throws -> CoreClient {
        try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: apiBaseUrl, token: token),
            configuration: mockSessionConfiguration()
        )
    }

    // MARK: - 1. bootTask unblocks media()/client() immediately after attachCore

    func testBootstrapUnblocksMediaBeforeSlowRefreshAllFinishes() async throws {
        let endpoint = CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "boot-token")
        MockURLProtocol.respond(200, Data("{}".utf8))
        MockURLProtocol.route("/api/v1/modes", 200, Data(#"{"modes":[]}"#.utf8))
        MockURLProtocol.route("/api/v1/auth/status", 200, Data(#"{"modes":{}}"#.utf8))
        MockURLProtocol.delay("/api/v1/modes", 2.0)
        MockURLProtocol.delay("/api/v1/auth/status", 2.0)
        MockURLProtocol.route("/api/v1/modes/douyin/channels", 200, Data(#"{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}"#.utf8))

        let store = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir,
            startRuntime: { .running(endpoint) },
            coreClientConfiguration: mockSessionConfiguration()
        )

        let startedAt = ProcessInfo.processInfo.systemUptime
        store.bootstrapCore()
        let repo = try await store.media()
        let tabs = try await repo.channels(for: .douyin)
        let elapsed = ProcessInfo.processInfo.systemUptime - startedAt

        XCTAssertEqual(tabs.map(\.id), ["recommend"])
        XCTAssertLessThan(
            elapsed,
            1.2,
            "media() must unblock right after attachCore without waiting for slow refreshAll() endpoints"
        )
        store.shutdown()
    }

    // MARK: - 2. Built-in channel seeds, disk channel persistence, dark frame-0 chrome & parallel load

    func testBuiltinSeedsAndPersistedChannelsEliminateEmptyLaunchAndParallelizeFeed() async throws {
        let store = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir
        )

        // All 10 built-in modes must synchronously expose non-empty channels before any network call.
        for mode in ModeID.builtins {
            XCTAssertFalse(store.channels(for: mode).isEmpty, "built-in mode \(mode.rawValue) must have seed channels")
        }
        XCTAssertEqual(store.channels(for: .douyin).first?.id, "recommend")
        XCTAssertEqual(store.channels(for: .douyin).first?.kind, .shortFeed)
        XCTAssertEqual(store.channels(for: .tiktok).first?.id, "foryou")
        XCTAssertEqual(store.channels(for: .hongguo).first?.id, "recommend")
        XCTAssertEqual(store.channels(for: .hongguo).first?.kind, .dramaFeed)
        XCTAssertTrue(store.opensImmersive(for: .douyin))
        XCTAssertTrue(store.opensImmersive(for: .tiktok))
        XCTAssertTrue(store.opensImmersive(for: .hongguo))
        XCTAssertFalse(store.opensImmersive(for: .bili))

        // Persist plugin channels across relaunch via UserDefaults.
        let pluginMode = ModeID(rawValue: "xhs")
        let client = try makeClient()
        store.attachCore(state: .running(client.endpoint), client: client, repository: CoreMediaRepository(client: client))
        MockURLProtocol.route(
            "/api/v1/modes/xhs/channels",
            200,
            Data(#"{"channels":[{"id":"home","title":"发现","kind":"grid"},{"id":"fashion","title":"穿搭","kind":"grid"}]}"#.utf8)
        )
        let loadedPluginTabs = try await store.loadChannels(for: pluginMode)
        XCTAssertEqual(loadedPluginTabs.map(\.id), ["home", "fashion"])

        let relaunched = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir
        )
        XCTAssertEqual(
            relaunched.channels(for: pluginMode).map(\.id),
            ["home", "fashion"],
            "relaunch must immediately restore persisted plugin channels before network fetch"
        )

        // BrowseViewController cold launch on Douyin must open dark immersive chrome on frame 0
        // and fire channels + feed in parallel without waiting for channels to finish first.
        MockURLProtocol.reset()
        MockURLProtocol.route("/api/v1/modes/douyin/channels", 200, Data(#"{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}"#.utf8))
        MockURLProtocol.delay("/api/v1/modes/douyin/channels", 1.5)
        MockURLProtocol.route("/api/v1/modes/douyin/feed", 200, Data(#"{"items":[],"hasMore":false}"#.utf8))

        let launchStore = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir
        )
        let launchClient = try makeClient()
        launchStore.attachCore(state: .running(launchClient.endpoint), client: launchClient, repository: CoreMediaRepository(client: launchClient))

        let browseVC = BrowseViewController(store: launchStore, router: AppRouter(store: launchStore))
        browseVC.loadViewIfNeeded()

        XCTAssertTrue(browseVC.isImmersiveChromeVisible, "Douyin cold launch must open directly in dark immersive chrome, never white browse header")
        XCTAssertEqual(browseVC.view.backgroundColor, .black)

        // Wait briefly for the async Task to dispatch HTTP requests while channels is still delayed (1.5s).
        let deadline = ProcessInfo.processInfo.systemUptime + 0.8
        while MockURLProtocol.captured(path: "/api/v1/modes/douyin/feed").isEmpty && ProcessInfo.processInfo.systemUptime < deadline {
            try await Task.sleepCompat(milliseconds: 25)
        }
        XCTAssertFalse(
            MockURLProtocol.captured(path: "/api/v1/modes/douyin/feed").isEmpty,
            "feed request must fire in parallel using seeded channels instead of waiting for slow /channels"
        )
    }

    // MARK: - 3. Disk/memory feed snapshot cache + stale-while-revalidate

    func testFeedSnapshotCacheRoundTripsAcrossCoreRestartAndRehydratesImageURLs() async throws {
        let oldClient = try makeClient(apiBaseUrl: "http://127.0.0.1:41111", token: "old-token")
        let oldStore = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir
        )
        oldStore.attachCore(state: .running(oldClient.endpoint), client: oldClient, repository: CoreMediaRepository(client: oldClient))

        let proxiedCover = try XCTUnwrap(oldClient.imageURL(for: "https://cdn.example.com/poster.jpg", source: "bili"))
        let card = MediaCard(
            id: "BV1TEST",
            source: .bili,
            title: "缓存视频标题",
            subtitle: "UP主",
            author: "测试UP",
            authorId: "u1",
            aspect: .landscape,
            badge: "4K",
            categoryTag: "",
            score: "",
            durationSec: 120,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: false,
            viewerCountText: "1.2万",
            likeCountText: "888",
            commentCountText: "12",
            publishedText: "1小时前",
            artworkMood: .slateCobalt,
            artworkMonogram: "缓",
            coverURL: proxiedCover
        )
        let snapshot = FeedSnapshot(mode: .bili, channelId: "home", hero: nil, filterChips: [], shelves: [], gridItems: [card])
        let page = PagedFeedResult(snapshot: snapshot, filters: [], nextCursor: "page2", hasMore: true)

        oldStore.saveFeedSnapshot(page, mode: .bili, channelId: "home")

        // Wait for the background disk write to flush.
        let diskFile = tempCacheDir.appendingPathComponent("bili__home.json", isDirectory: false)
        let writeDeadline = ProcessInfo.processInfo.systemUptime + 2.0
        while !FileManager.default.fileExists(atPath: diskFile.path) && ProcessInfo.processInfo.systemUptime < writeDeadline {
            try await Task.sleepCompat(milliseconds: 20)
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: diskFile.path), "snapshot should persist to disk")

        // Raw disk file must not bake in stale ephemeral port or bearer token.
        let diskText = try String(contentsOf: diskFile, encoding: .utf8)
        XCTAssertFalse(diskText.contains("41111"))
        XCTAssertFalse(diskText.contains("old-token"))
        XCTAssertTrue(diskText.contains("https://cdn.example.com/poster.jpg"))

        // Fresh AppStore attached to a new core endpoint rehydrates image URLs to the new port & token.
        let newClient = try makeClient(apiBaseUrl: "http://127.0.0.1:42222", token: "new-token")
        let newStore = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir
        )
        newStore.attachCore(state: .running(newClient.endpoint), client: newClient, repository: CoreMediaRepository(client: newClient))

        let restored = try XCTUnwrap(newStore.cachedFeedSnapshot(mode: .bili, channelId: "home"))
        XCTAssertEqual(restored.snapshot.gridItems.map(\.id), ["BV1TEST"])
        XCTAssertEqual(restored.snapshot.gridItems.first?.title, "缓存视频标题")
        XCTAssertEqual(restored.nextCursor, "page2")
        let restoredCover = try XCTUnwrap(restored.snapshot.gridItems.first?.coverURL?.absoluteString)
        XCTAssertTrue(restoredCover.contains("127.0.0.1:42222"))
        XCTAssertTrue(restoredCover.contains("new-token"))
    }

    // MARK: - 4. Hongguo top-left mode pill stays "红果" across 刷剧 and 推荐/grid tabs

    func testHongguoModePillStaysShortLabelAcrossSwipeAndBrowseTabs() throws {
        let store = AppStore(
            repository: MockMediaRepository.shared,
            defaults: defaults,
            feedCacheDirectory: tempCacheDir
        )
        let client = try makeClient()
        store.attachCore(state: .running(client.endpoint), client: client, repository: CoreMediaRepository(client: client))
        store.selectMode(.hongguo)

        let browseVC = BrowseViewController(store: store, router: AppRouter(store: store))
        browseVC.loadViewIfNeeded()

        // Default Hongguo tab: 刷剧 (immersive swipe)
        XCTAssertTrue(browseVC.isImmersiveChromeVisible)
        XCTAssertEqual(browseVC.immersiveModePillTitle, "红果")
        XCTAssertEqual(browseVC.browseModePillTitle, "红果")

        // Switch across every non-swipe Hongguo browse tab: 推荐 / 真人剧 / 漫剧 / 榜单 / 追剧.
        let browseTabs = ["discover", "live_action", "comic", "rank", "track"]
        for tabId in browseTabs {
            store.selectChannel(tabId, for: .hongguo)
            browseVC.syncWithStoreIfNeeded()
            XCTAssertFalse(browseVC.isImmersiveChromeVisible, "Hongguo tab \(tabId) uses browse chrome")
            XCTAssertEqual(
                browseVC.browseModePillTitle,
                "红果",
                "Hongguo top-left pill on \(tabId) must stay '红果' instead of jumping to '红果短剧'"
            )
            XCTAssertEqual(browseVC.immersiveModePillTitle, "红果")
        }

        // Non-Hongguo browse-only mode keeps its standard full label.
        store.selectMode(.bili)
        browseVC.syncWithStoreIfNeeded()
        XCTAssertEqual(browseVC.browseModePillTitle, "哔哩哔哩")
    }
}
