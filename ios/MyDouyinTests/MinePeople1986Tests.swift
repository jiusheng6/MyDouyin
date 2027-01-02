import UIKit
import XCTest
@testable import MyDouyin

/// #1986: the counts of 我的 open what is behind them, and 观看历史 stands beside 收藏.
@MainActor
final class MinePeople1986Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.rootViewController?.presentedViewController?.dismiss(animated: false)
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private func person(_ id: String, _ name: String, badge: String = "", extra: String = "") -> String {
        #"{"source":"douyin","id":"user:\#(id)","title":"\#(name)","author":"\#(name)","authorId":"\#(id)","subtitle":"3.2万粉丝","badge":"\#(badge)","extra":{"kind":"user"\#(extra)}}"#
    }

    private func open() async throws -> (UINavigationController, MineViewController) {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/modes", 200, Data(#"{"modes":[{"id":"douyin","label":"抖音"}]}"#.utf8))
        MockURLProtocol.route("/api/v1/auth/status", 200, Data(#"{"modes":{"douyin":{"signedIn":true}}}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/douyin/me", 200, Data(#"{"id":"MS4","name":"阿岚","handle":"alan","followers":7,"following":95,"likes":985000}"#.utf8))
        let people = [person("sec-c", "夜航的船长", badge: "直播中", extra: #","liveId":"live:77""#), person("sec-a", "山野食堂")]
        MockURLProtocol.route("/api/v1/modes/douyin/feed", 200, Data(#"{"items":[\#(people.joined(separator: ","))]}"#.utf8))
        await harness.store.refreshModeStatuses()
        harness.store.selectMode(.douyin)
        let page = MineViewController(store: harness.store, router: harness.router)
        let nav = UINavigationController(rootViewController: page)
        router = harness.router
        window = harness.show(nav)
        await waitFor("the profile", in: window) { page.view.button(titled: "95 关注") != nil }
        return (nav, page)
    }

    private var router: AppRouter?

    private func people(_ count: String) async throws -> (UINavigationController, UICollectionView) {
        let (nav, page) = try await open()
        try XCTUnwrap(page.view.button(titled: count)).sendActions(for: .touchUpInside)
        await waitFor("the accounts", in: window) { nav.topViewController is MinePeopleViewController && nav.topViewController!.view.shows("山野食堂") }
        return (nav, try XCTUnwrap(nav.topViewController?.view.shown(UICollectionView.self).first))
    }

    private func asked(_ channel: String) -> Bool {
        MockURLProtocol.captured(path: "/api/v1/modes/douyin/feed").contains { $0.request.url?.absoluteString.contains(channel) == true }
    }

    func testFollowingOpensARoomOrAPage() async throws {
        let (nav, list) = try await people("95 关注")
        XCTAssertTrue(asked("me:following") || asked("me%3Afollowing"))
        XCTAssertTrue(list.shows("直播"))
        await saveScreen(window, "1986-ios-following")
        list.delegate?.collectionView?(list, didSelectItemAt: IndexPath(item: 1, section: 0))
        await waitFor("the page", in: window) { nav.topViewController is CreatorProfileViewController }
        nav.popViewController(animated: false)

        list.delegate?.collectionView?(list, didSelectItemAt: IndexPath(item: 0, section: 0))
        await waitFor("the room", in: window) { MockURLProtocol.captured(path: "/api/v1/play").contains { String(decoding: $0.body, as: UTF8.self).contains("live:77") } }
    }

    func testFollowersLikesAndHistory() async throws {
        let (nav, _) = try await people("7 粉丝")
        XCTAssertTrue(asked("me:followers") || asked("me%3Afollowers"))
        nav.popToRootViewController(animated: false)
        let page = try XCTUnwrap(nav.topViewController as? MineViewController)
        await waitFor("我的 again", in: window) { page.view.window != nil && page.view.button(titled: "98.5万 获赞") != nil }

        let lists = try XCTUnwrap(page.view.shown(UISegmentedControl.self).first { $0.numberOfSegments == 4 })
        XCTAssertEqual(lists.titleForSegment(at: 3), "观看历史")
        lists.selectedSegmentIndex = 3
        lists.sendActions(for: .valueChanged)
        await waitFor("the history", in: window) { self.asked("me:history") || self.asked("me%3Ahistory") }
        await saveScreen(window, "1986-ios-history")
        await waitFor("likes button", in: window) { page.view.button(titled: "98.5万 获赞") != nil }

        try XCTUnwrap(page.view.button(titled: "98.5万 获赞")).sendActions(for: .touchUpInside)
        await waitFor("the total", in: window) { (page.presentedViewController as? UIAlertController)?.title == "「阿岚」共获得 98.5万 个赞" }
        await saveScreen(window, "1986-ios-likes")
    }
}
