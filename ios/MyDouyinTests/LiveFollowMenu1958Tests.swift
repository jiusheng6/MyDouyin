import UIKit
import XCTest
@testable import MyDouyin

/// A followed room off the air can be unfollowed from MyLive's list, where no player opens to do it in (#1958).
@MainActor
final class LiveFollowMenu1958Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    func testARoomOffTheAirIsUnfollowedFromTheList() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/modes/live/channels", 200, Data(#"{"channels":[{"id":"live","title":"关注","kind":"live"}]}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/live/feed", 200, Data("""
        {"items":[{"source":"live","id":"bilibili:1","title":"开着","author":"甲","isLive":true,"extra":{"state":"live","followed":true}},
                  {"source":"live","id":"bilibili:2","title":"没开","author":"乙","extra":{"state":"offline","followed":true}}]}
        """.utf8))
        MockURLProtocol.route("/api/v1/play/interact", 200, Data(#"{"canFollow":true,"followed":false}"#.utf8))
        harness.store.selectMode(.live)
        let browse = BrowseViewController(store: harness.store, router: harness.router)
        window = harness.show(browse)
        func cells() -> [LiveRoomCardCell] { browse.view.shown(LiveRoomCardCell.self) }
        await waitFor("both rooms", in: window) { cells().count == 2 }
        let pair = cells().map(\.frame)
        XCTAssertEqual(pair[0].minY, pair[1].minY, accuracy: 1, "two across")

        let off = try XCTUnwrap(cells().first { $0.shows("没开") })
        XCTAssertTrue(off.shows("未开播"))
        let grid = try XCTUnwrap(off.superview as? UICollectionView)
        grid.delegate?.collectionView?(grid, didSelectItemAt: try XCTUnwrap(grid.indexPath(for: off)))
        let menu = try XCTUnwrap(browse.presentedViewController as? UIAlertController)
        XCTAssertEqual(menu.actions.compactMap(\.title), ["取消关注", "仍要进入直播间", "取消"])

        typealias Handler = @convention(block) (UIAlertAction) -> Void
        let block = try XCTUnwrap(menu.actions[0].value(forKey: "handler"))
        unsafeBitCast(block as AnyObject, to: Handler.self)(menu.actions[0])
        await waitFor("the room gone", in: window) { cells().count == 1 && !browse.view.shows("没开") }
        let sent = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/play/interact").first)
        let body = try XCTUnwrap(JSONSerialization.jsonObject(with: sent.body) as? [String: Any])
        XCTAssertEqual(body["id"] as? String, "bilibili:2")
        XCTAssertEqual(body["action"] as? String, "follow")
        XCTAssertEqual(body["on"] as? Bool, false)
    }
}
