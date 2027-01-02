import UIKit
import XCTest
@testable import MyDouyin

/// #2009: 我的 is a tab of its own and opens on the platform being browsed.
@MainActor
final class MinePage2009Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private func open(_ mode: ModeID) async throws -> (DouyinHarness, MainShellController, MineViewController) {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/modes", 200, Data(#"{"modes":[{"id":"bili","label":"B 站"},{"id":"tiktok","label":"TikTok"},{"id":"douyin","label":"抖音"}]}"#.utf8))
        MockURLProtocol.route("/api/v1/auth/status", 200, Data(#"{"modes":{"bili":{"signedIn":true,"account":"海边的阿岚"},"tiktok":{"signedIn":true}}}"#.utf8))
        MockURLProtocol.route("/api/v1/hub/history", 200, Data(#"{"items":[{"source":"bili","id":"BV1","title":"山里的早餐","aspect":"16:9"},{"source":"youtube","id":"y1","title":"别的平台看过的","aspect":"16:9"}]}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/tiktok/me", 200, Data(#"{"id":"MS5","name":"Alan by the sea","handle":"alan.sea","followers":52,"following":8,"likes":12800}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/tiktok/feed", 200, Data(#"{"items":[{"source":"tiktok","id":"t1","title":"海边第一条","aspect":"9:16"}]}"#.utf8))
        await harness.store.refreshModeStatuses()
        harness.store.selectMode(mode)
        let shell = MainShellController(store: harness.store, router: harness.router, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        harness.router.shell = shell
        if #available(iOS 17.0, *) { shell.traitOverrides.horizontalSizeClass = .compact }
        window = harness.show(shell)
        shell.selectTab(.mine)
        return (harness, shell, try XCTUnwrap(shell.activeNavigationController.viewControllers.first as? MineViewController))
    }

    func testBilisAccountChannelsAndHistoryShowWithBiliBrowsed() async throws {
        let (harness, shell, page) = try await open(.bili)
        await waitFor("the history", in: window) { page.view.shows("山里的早餐") }
        XCTAssertTrue(page.view.shows("海边的阿岚"))
        XCTAssertNotNil(page.view.button(titled: "账号管理"))
        XCTAssertFalse(page.view.shows("别的平台看过的"))
        await saveScreen(window, "2009-ios-bili")

        let list = try XCTUnwrap(page.view.shown(UICollectionView.self).first)
        let row = try XCTUnwrap(list.visibleCells.compactMap { $0 as? MineRowCell }.first { $0.accessibilityLabel == "收藏与记录" })
        list.delegate?.collectionView?(list, didSelectItemAt: try XCTUnwrap(list.indexPath(for: row)))
        XCTAssertTrue(shell.activeNavigationController.viewControllers.first is BrowseViewController)
        XCTAssertEqual(harness.store.activeChannelId(for: .bili), "mine")
    }

    func testItFollowsTheNextPlatform() async throws {
        let (harness, shell, page) = try await open(.tiktok)
        await waitFor("the page", in: window) { page.view.shows("@alan.sea") && page.view.shows("海边第一条") }
        XCTAssertTrue(page.view.shows("1.3万"))
        await saveScreen(window, "2009-ios-tiktok")

        shell.selectTab(.discover)
        harness.store.selectMode(.tvbox)
        shell.selectTab(.mine)
        XCTAssertEqual(page.mode, .tvbox)
        await waitFor("MyTV", in: window) { page.view.shows("这个平台不需要登录") }
        XCTAssertFalse(page.view.shows("@alan.sea"))
    }
}
