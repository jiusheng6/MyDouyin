import XCTest
@testable import MyDouyin

@MainActor
final class LiveGroupDeletionTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        MockURLProtocol.reset()
        suiteName = "LiveGroupDeletionTests.\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)!
        defaults.removePersistentDomain(forName: suiteName)
    }

    override func tearDown() {
        MockURLProtocol.reset()
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        suiteName = nil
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

    private func makeLiveStore() async throws -> AppStore {
        let client = try makeClient()
        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        store.attachCore(state: .stopped, client: client, repository: CoreMediaRepository(client: client))
        _ = try await store.loadChannels(for: .live)
        return store
    }

    func testHideBuiltInAndImportedLiveGroupsPersistsAcrossReloadAndRestart() async throws {
        let channelsJSON = Data("""
        {
          "channels": [
            {"id": "live", "title": "开播中", "kind": "live"},
            {"id": "all", "title": "全部关注", "kind": "live"},
            {"id": "rec_bili", "title": "B站热门", "kind": "live"},
            {"id": "rec_dy", "title": "抖音热门", "kind": "live"},
            {"id": "group:LOL", "title": "LOL", "kind": "live"},
            {"id": "group:综合", "title": "综合", "kind": "live"}
          ]
        }
        """.utf8)
        MockURLProtocol.route("/api/v1/modes/live/channels", 200, channelsJSON)

        let store = try await makeLiveStore()
        store.selectChannel("rec_bili", for: .live)

        // Delete built-in tabs ("B站热门", "抖音热门") and imported desktop groups ("LOL", "综合").
        XCTAssertTrue(store.hideLiveChannel("rec_bili"))
        XCTAssertTrue(store.hideLiveChannel("rec_dy"))
        XCTAssertTrue(store.hideLiveChannel("group:LOL"))
        XCTAssertTrue(store.hideLiveChannel("group:综合"))

        // Active tab switched away from the deleted "rec_bili" tab.
        XCTAssertEqual(store.activeChannelId(for: .live), "live")
        XCTAssertEqual(store.channels(for: .live).map(\.id), ["live", "all"])

        // Reloading channels from core must NOT resurrect deleted built-in or imported groups.
        let reloadedTabs = try await store.loadChannels(for: .live)
        XCTAssertEqual(reloadedTabs.map(\.id), ["live", "all"])

        // Simulated restart (fresh AppStore with same UserDefaults) preserves the deletions.
        let restarted = try await makeLiveStore()
        XCTAssertEqual(restarted.channels(for: .live).map(\.id), ["live", "all"])
        XCTAssertEqual(restarted.hiddenLiveChannels, Set(["rec_bili", "rec_dy", "group:LOL", "group:综合"]))

        // Cannot delete the final remaining visible tab.
        XCTAssertTrue(restarted.hideLiveChannel("all"))
        XCTAssertEqual(restarted.channels(for: .live).map(\.id), ["live"])
        XCTAssertFalse(restarted.hideLiveChannel("live"))
        XCTAssertEqual(restarted.channels(for: .live).map(\.id), ["live"])

        // Restoring brings all hidden tabs back and persists the reset.
        restarted.restoreHiddenLiveChannels()
        XCTAssertEqual(
            restarted.channels(for: .live).map(\.id),
            ["live", "all", "rec_bili", "rec_dy", "group:LOL", "group:综合"]
        )
        let afterRestore = try await makeLiveStore()
        XCTAssertEqual(
            afterRestore.channels(for: .live).map(\.id),
            ["live", "all", "rec_bili", "rec_dy", "group:LOL", "group:综合"]
        )
    }
}
