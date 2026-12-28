import UIKit
import XCTest
@testable import MyDouyin

/// #1651 on iOS, as on Android.
@MainActor
final class HongguoProducerAndAutoTranslate1651Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    /// With 自动翻译 on, the foreign comments and the replies shown are Chinese without a tap, and back when it goes off.
    func testAutoTranslateShowsForeignCommentsInChinese() async throws {
        let harness = try DouyinHarness()
        let comments = #"{"items":[{"id":"c1","author":"a","text":"So good","translatable":true,"replyCount":1,"replies":[{"id":"r1","author":"b","text":"Agreed","translatable":true}]},{"id":"c2","author":"c","text":"好看"}],"total":2}"#
        MockURLProtocol.route("/api/v1/modes/tiktok/comments", 200, Data(comments.utf8))
        MockURLProtocol.route("/api/v1/modes/tiktok/comments/translate", 200, Data(#"{"texts":["太棒了","同意"]}"#.utf8))
        let sheet = CommentsSheetController(card: harness.repository.card(CoreMediaCard(source: .tiktok, id: "v1", title: "作品")), store: harness.store)
        window = harness.show(sheet)
        await waitFor("the comments", in: window) { sheet.view.shows("So good") }
        XCTAssertTrue(MockURLProtocol.captured(path: "/api/v1/modes/tiktok/comments/translate").isEmpty)

        try XCTUnwrap(sheet.view.button(titled: "自动翻译")).sendActions(for: .touchUpInside)
        await waitFor("the Chinese", in: window) { sheet.view.shows("太棒了") && sheet.view.shows("同意") && !sheet.view.shows("So good") }
        XCTAssertTrue(harness.store.settings.autoTranslate)
        let asked = MockURLProtocol.captured(path: "/api/v1/modes/tiktok/comments/translate")
        XCTAssertEqual(try asked.map { try JSONDecoder().decode([String: [String]].self, from: $0.body) }, [["texts": ["So good", "Agreed"]]], "in one request")

        try XCTUnwrap(sheet.view.button(titled: "自动翻译")).sendActions(for: .touchUpInside)
        await waitFor("the originals", in: window) { sheet.view.shows("So good") && sheet.view.shows("Agreed") }
    }

    /// A drama's page names its 出品方, follows it, and keeps the same-IP works apart from the recommendations (#1626).
    func testDetailNamesAndFollowsTheProducer() async throws {
        let harness = try DouyinHarness()
        let detail = #"{"card":{"source":"hongguo","id":"s1","title":"与君候晴光","author":"演员甲","extra":{"producer":{"id":"producer:麦芽短剧","name":"麦芽短剧"}}},"canFollow":true,"related":[{"source":"hongguo","id":"s2","title":"步步陷爱","badge":"同IP","extra":{"adaptationKind":"same_ip"}},{"source":"hongguo","id":"s3","title":"无关推荐"}]}"#
        MockURLProtocol.route("/api/v1/modes/hongguo/detail", 200, Data(detail.utf8))
        MockURLProtocol.route("/api/v1/play/interact", 200, Data(#"{"canFollow":true,"followed":true}"#.utf8))
        let page = MediaDetailViewController(
            card: harness.repository.card(CoreMediaCard(source: .hongguo, id: "s1", title: "与君候晴光")), store: harness.store, router: harness.router
        )
        window = harness.show(UINavigationController(rootViewController: page))
        await waitFor("the 出品方", in: window) { page.view.shows("出品方 麦芽短剧") }
        XCTAssertTrue(page.view.shows("同 IP 系列") && page.view.shows("同IP") && page.view.shows("相关推荐"))

        let follow = try XCTUnwrap(page.view.shown(UIButton.self).first { $0.accessibilityLabel == "关注 麦芽短剧" })
        follow.sendActions(for: .touchUpInside)
        await waitFor("the follow", in: window) { follow.accessibilityLabel == "取消关注 麦芽短剧" && !MockURLProtocol.captured(path: "/api/v1/play/interact").isEmpty }
        let sent = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/play/interact").last)
        XCTAssertEqual(try JSONDecoder().decode(CoreInteraction.self, from: sent.body).authorId, "producer:麦芽短剧")
    }
}
