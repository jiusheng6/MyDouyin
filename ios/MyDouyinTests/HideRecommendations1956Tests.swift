import UIKit
import XCTest
@testable import MyDouyin

/// What B 站's home and search may leave out (#1956).
@MainActor
final class HideRecommendations1956Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    func testTheBannerAndResumeStripGoEachOnItsOwnAndTheVideosStay() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        MockURLProtocol.route("/api/v1/modes/bili/channels", 200, Data(#"{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}"#.utf8))
        let items = (1...10).map { #"{"source":"bili","id":"BV\#($0)","title":"视频\#($0)号","author":"UP","aspect":"16:9","durationSec":100,"progressSec":\#($0 == 7 ? 50 : 0)}"# }
        MockURLProtocol.route("/api/v1/modes/bili/feed", 200, Data(#"{"items":[\#(items.joined(separator: ","))]}"#.utf8))
        harness.store.selectMode(.bili)
        let browse = BrowseViewController(store: harness.store, router: harness.router)
        window = harness.show(browse)
        func banner() -> Bool { !browse.view.shown(CinematicHeroCell.self).isEmpty }
        func resume() -> Bool { browse.view.shown(UIButton.self).contains { $0.accessibilityLabel == "隐藏继续观看" } }
        await waitFor("the home as ever", in: window) { banner() && resume() }

        harness.store.settings.hidesBiliBanner = true
        await waitFor("the banner gone", in: window) { !banner() && resume() && browse.view.shows("视频1号") }
        harness.store.settings.hidesBiliResume = true
        await waitFor("both gone", in: window) { !banner() && !resume() && browse.view.shows("视频1号") }
        harness.store.settings.hidesBiliBanner = false
        await waitFor("the banner back", in: window) { banner() && !resume() }

        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertTrue(relaunched.settings.hidesBiliResume && !relaunched.settings.hidesBiliBanner)
    }

    func testNoHotSearchesShowOrAreAskedFor() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        MockURLProtocol.route("/api/v1/search/suggest", 200, Data(#"{"suggestions":[],"hot":["热词甲"],"recent":["搜过的"]}"#.utf8))
        harness.store.selectMode(.bili)
        harness.store.settings.hidesHotSearch = true
        let search = SearchViewController(store: harness.store, router: harness.router)
        window = harness.show(UINavigationController(rootViewController: search))
        await waitFor("the recent ones", in: window) { search.view.shows("搜过的") }
        XCTAssertFalse(search.view.shows("热词甲") || search.view.shows("没有热搜榜"))
        let asked = MockURLProtocol.captured(path: "/api/v1/search/suggest").compactMap(\.request.url?.query)
        XCTAssertTrue(asked.allSatisfy { $0.contains("mode=live") }, "聚合直播 alone, which has no hot list: \(asked)")

        harness.store.settings.hidesHotSearch = false
        await waitFor("B 站's hot list", in: window) { search.view.shows("热词甲") && search.view.shows("搜过的") }
        harness.store.settings.hidesHotSearch = true
        await waitFor("it gone again", in: window) { !search.view.shows("热词甲") && search.view.shows("搜过的") }
    }
}
