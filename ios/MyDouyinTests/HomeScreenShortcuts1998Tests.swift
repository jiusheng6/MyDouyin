import UIKit
import XCTest
@testable import MyDouyin

/// #1998: a platform opens from the home screen, by a long press on the app's icon or a `mydouyin://mode/<id>` link.
@MainActor
final class HomeScreenShortcuts1998Tests: XCTestCase {
    private var window: UIWindow?

    override func setUp() async throws { ModeRegistry.shared.reset() }

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        ModeRegistry.shared.reset()
        MockURLProtocol.reset()
    }

    func testTheSystemKnowsTheLink() throws {
        let types = try XCTUnwrap(Bundle.main.object(forInfoDictionaryKey: "CFBundleURLTypes") as? [[String: Any]])
        XCTAssertTrue(types.contains { ($0["CFBundleURLSchemes"] as? [String])?.contains("mydouyin") == true })
    }

    func testTheIconOffersTheFourLastUsedAndEachOpensItsPlatform() throws {
        let harness = try DouyinHarness()
        for mode in [ModeID.bili, .hongguo, .youtube, .fanqie, .bili] { harness.store.selectMode(mode) }
        let items = HomeScreenShortcuts.items(for: harness.store)
        XCTAssertEqual(items.map(\.localizedTitle), [ModeID.bili, .fanqie, .youtube, .hongguo].map(\.label))
        XCTAssertTrue(items.allSatisfy { $0.icon != nil })
        XCTAssertTrue(harness.router.handleIncomingURL(try XCTUnwrap(URL(string: items[3].type))))
        XCTAssertEqual(harness.store.activeMode, .hongguo)

        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertEqual(relaunched.recentModes.first, .hongguo, "kept for the next run")
        relaunched.settings.hiddenModes = [.hongguo]
        XCTAssertFalse(HomeScreenShortcuts.items(for: relaunched).contains { $0.type.hasSuffix("hongguo") })
    }

    /// Started by a plugin's link, the app opens it once the core has listed the plugins.
    func testAColdStartWaitsForThePlugin() async throws {
        let harness = try DouyinHarness()
        XCTAssertTrue(harness.router.handleIncomingURL(HomeScreenShortcuts.link(to: "niuniu")))
        XCTAssertEqual(harness.store.activeMode, .douyin)
        MockURLProtocol.route("/api/v1/modes", 200, Data(#"{"modes":[{"id":"niuniu","label":"牛牛视频","group":"short_video","isPlugin":true}]}"#.utf8))
        MockURLProtocol.route("/api/v1/auth/status", 200, Data(#"{"modes":{}}"#.utf8))
        await harness.store.refreshModeStatuses()
        XCTAssertEqual(harness.store.activeMode, "niuniu")
        XCTAssertFalse(harness.router.handleIncomingURL(HomeScreenShortcuts.link(to: "gone")))
        XCTAssertEqual(harness.store.activeMode, "niuniu")
    }

    func testAHeldPlatformGivesItsLink() async throws {
        let harness = try DouyinHarness()
        let deck = ModeDeckSheetController(store: harness.store, router: harness.router)
        window = harness.show(deck)
        let grid = try XCTUnwrap(deck.view.shown(UICollectionView.self).first)
        XCTAssertNotNil(deck.collectionView(grid, contextMenuConfigurationForItemAt: IndexPath(item: 0, section: 0), point: .zero))
        deck.copyLink(to: .bili)
        await waitFor("the hint", in: window) { deck.view.window?.shows("快捷指令") == true }
        await saveScreen(window, "1998-ios-link")
    }
}
