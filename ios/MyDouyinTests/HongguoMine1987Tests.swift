import UIKit
import XCTest
@testable import MyDouyin

/// #1987: 红果's 我的 has the lists of its own app, and they open.
@MainActor
final class HongguoMine1987Tests: XCTestCase {
    private var window: UIWindow?
    private var harness: DouyinHarness?

    override func tearDown() async throws {
        window?.isHidden = true
        window?.rootViewController = nil
        window = nil
        harness?.router.shell = nil
        harness = nil
        try? await Task.sleepCompat(seconds: 0.05)
        MockURLProtocol.reset()
    }

    private func serve(_ items: String) {
        MockURLProtocol.route("/api/v1/modes/hongguo/feed", 200, Data(#"{"items":[\#(items)]}"#.utf8))
    }

    private func drama(_ id: String, _ title: String, _ episode: Int) -> String {
        #"{"source":"hongguo","id":"\#(id)","title":"\#(title)","subtitle":"看到第\#(episode)集","aspect":"3:4","isVertical":true,"episode":\#(episode),"totalEpisodes":194}"#
    }

    private func open(signedIn: Bool = true) async throws -> MineViewController {
        let harness = try DouyinHarness()
        self.harness = harness
        MockURLProtocol.route("/api/v1/modes", 200, Data(#"{"modes":[{"id":"hongguo","label":"红果"}]}"#.utf8))
        MockURLProtocol.route("/api/v1/auth/status", 200, Data(#"{"modes":{"hongguo":{"signedIn":\#(signedIn)}}}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/hongguo/me", 200, Data(#"{"id":"1","name":"追剧的阿岚"}"#.utf8))
        serve([drama("h1", "雪山来信", 1), drama("h2", "边关旧事", 3), drama("h3", "听风的茶馆", 194)].joined(separator: ","))
        await harness.store.refreshModeStatuses()
        harness.store.selectMode(.hongguo)
        let shell = MainShellController(store: harness.store, router: harness.router, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        harness.router.shell = shell
        if #available(iOS 17.0, *) { shell.traitOverrides.horizontalSizeClass = .compact }
        window = harness.show(shell)
        shell.selectTab(.mine)
        let page = try XCTUnwrap(shell.activeNavigationController.viewControllers.first as? MineViewController)
        await waitFor("the history", in: window) { page.view.shows("雪山来信") }
        return page
    }

    private func asked(_ text: String) -> Bool {
        MockURLProtocol.captured(path: "/api/v1/modes/hongguo/feed").contains { ($0.request.url?.absoluteString.removingPercentEncoding ?? "").contains(text) }
    }

    private func pick(_ title: String, in page: MineViewController) throws {
        window?.layoutIfNeeded()
        page.view.layoutIfNeeded()
        let control = try XCTUnwrap(page.view.shown(UISegmentedControl.self).first { c in (0..<c.numberOfSegments).contains { c.titleForSegment(at: $0) == title } })
        control.selectedSegmentIndex = (0..<control.numberOfSegments).first { control.titleForSegment(at: $0) == title }!
        control.sendActions(for: .valueChanged)
    }

    private func tap(_ title: String, in page: MineViewController) throws {
        let list = try XCTUnwrap(page.view.shown(UICollectionView.self).first)
        let cell = try XCTUnwrap(list.visibleCells.first { $0.shows(title) })
        list.delegate?.collectionView?(list, didSelectItemAt: try XCTUnwrap(list.indexPath(for: cell)))
    }

    func testTheAccountAndEveryListShow() async throws {
        let page = try await open()
        await waitFor("the account", in: window) { page.view.shows("追剧的阿岚") }
        XCTAssertNotNil(page.view.button(titled: "账号管理"))
        await saveScreen(window, "1987-ios-history")
        await waitFor("status segment", in: window) {
            page.view.shown(UISegmentedControl.self).contains { c in (0..<c.numberOfSegments).contains { c.titleForSegment(at: $0) == "已看完" } }
        }
        try pick("已看完", in: page)
        await waitFor("those finished", in: window) { self.asked("status=done") }
        for (title, id) in [("收藏", "favorites"), ("追更", "updates"), ("出品方", "producers"), ("预约", "reservations")] {
            serve(#"{"source":"hongguo","id":"r-\#(id)","title":"\#(title)里的剧","aspect":"3:4"}"#)
            await waitFor("list segment \(title)", in: window) {
                page.view.shown(UISegmentedControl.self).contains { c in (0..<c.numberOfSegments).contains { c.titleForSegment(at: $0) == title } }
            }
            try pick(title, in: page)
            await waitFor(title, in: window) { self.asked("me:\(id)") && page.view.shows("\(title)里的剧") }
        }
        await saveScreen(window, "1987-ios-reservations")
    }

    @available(iOS 16.0, *) // performWithSender
    func testADramaPlaysAndRecordsAreDeleted() async throws {
        let page = try await open()
        await waitFor("profile settled", in: window) { page.view.shows("追剧的阿岚") }
        page.navigationItem.rightBarButtonItems?.first?.primaryAction?.performWithSender(nil, target: nil)
        await waitFor("editing", in: window) { page.navigationItem.rightBarButtonItems?.first?.title == "完成" }
        window?.layoutIfNeeded()
        try tap("雪山来信", in: page)
        try tap("听风的茶馆", in: page)
        await saveScreen(window, "1987-ios-edit")
        page.navigationItem.rightBarButtonItems?.last?.primaryAction?.performWithSender(nil, target: nil)
        await waitFor("the records gone", in: window) { !page.view.shows("雪山来信") && !page.view.shows("听风的茶馆") && page.view.shows("边关旧事") }
        XCTAssertEqual(MockURLProtocol.captured(path: "/api/v1/hub/history").filter { $0.request.httpMethod == "DELETE" }.count, 2)

        try tap("边关旧事", in: page)
        await waitFor("the drama", in: window) { page.presentedViewController != nil || page.navigationController?.topViewController !== page }
    }

    func testSignedOutThisDevicesHistoryStillShows() async throws {
        let page = try await open(signedIn: false)
        XCTAssertNotNil(page.view.button(titled: "登录"))
        XCTAssertTrue(MockURLProtocol.captured(path: "/api/v1/modes/hongguo/me").isEmpty)
    }
}
