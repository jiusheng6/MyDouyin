import UIKit
import WebKit
import XCTest
@testable import MyDouyin

/// The phone's side of #1583, #1507, #1582 and #1664, as Android has them.
@MainActor
final class PhoneParity1507To1583Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private func page(_ path: String, _ cards: [String], next: String? = nil, filters: String = "[]") {
        let more = next.map { #","nextCursor":"\#($0)","hasMore":true"# } ?? ""
        MockURLProtocol.route(path, 200, Data(#"{"items":[\#(cards.joined(separator: ","))],"filters":\#(filters)\#(more)}"#.utf8))
    }

    /// #1583: 推荐 fetches ahead from its first video, past pages that bring one video each, until five wait.
    func testTheSwipeFeedFetchesAheadBeforeAnySwipe() async throws {
        let harness = try DouyinHarness()
        harness.stubChannels()
        let feed = "/api/v1/modes/douyin/feed"
        func video(_ i: Int) -> String { #"{"source":"douyin","id":"v\#(i)","title":"作品 \#(i)","author":"作者","aspect":"9:16","isVertical":true}"# }
        for i in 0..<9 { page("\(feed)?cursor=\(i == 0 ? "" : "\(i)")", [video(i)], next: "\(i + 1)") }
        harness.store.selectMode(.douyin)
        let browse = BrowseViewController(store: harness.store, router: harness.router)
        window = harness.show(browse)

        func swipe() -> ShortFeedViewController? { browse.children.compactMap { $0 as? ShortFeedViewController }.first }
        await waitFor("five videos after the first", in: window) { swipe()?.view.shown(UICollectionView.self).first?.numberOfItems(inSection: 0) == 6 }
        try await Task.sleepCompat(milliseconds: 200)
        XCTAssertEqual(swipe()?.currentPageIndex, 0)
        XCTAssertEqual(swipe()?.view.shown(UICollectionView.self).first?.numberOfItems(inSection: 0), 6, "and no further")
    }

    /// #1664: the core sends a video's length as its badge too; the cover shows it once.
    func testALengthIsNotAlsoTheCoversBadge() throws {
        let repository = try DouyinHarness().repository
        func badge(_ text: String, _ seconds: Int) -> String {
            repository.card(CoreMediaCard(source: .douyin, id: "v", badge: text, durationSec: seconds)).coverBadge
        }
        XCTAssertEqual([badge("1:15", 75), badge("61:05", 3665), badge("图文 3", 0), badge("1080P", 75)], ["", "", "图文 3", "1080P"])
    }

    /// #1507: in the captcha's frame a finger pans nothing; Douyin's page around it scrolls as ever.
    func testTheCaptchasFrameIsNotPanned() async throws {
        let configuration = WKWebViewConfiguration()
        _ = WebLoginViewController.configure(configuration, for: CoreWebLogin(), mode: .douyin)
        XCTAssertEqual(configuration.userContentController.userScripts.map(\.isForMainFrameOnly), [false])
        let web = WKWebView(frame: CGRect(x: 0, y: 0, width: 390, height: 600), configuration: configuration)
        func touchAction(at url: String) async throws -> String? {
            web.loadHTMLString("<title>\(url)</title><body>", baseURL: URL(string: url))
            let read = "document.readyState === 'complete' ? document.title + ' ' + getComputedStyle(document.documentElement).touchAction : ''"
            for _ in 0..<200 {
                if let got = try? await web.evaluateJavaScript(read) as? String, got.hasPrefix(url) { return String(got.dropFirst(url.count + 1)) }
                try await Task.sleepCompat(milliseconds: 20)
            }
            return nil
        }
        let captcha = try await touchAction(at: "https://rmc.bytedance.com/verifycenter/captcha/v2")
        XCTAssertEqual(captcha, "pinch-zoom")
        let around = try await touchAction(at: "https://www.douyin.com/user/self")
        XCTAssertEqual(around, "auto")
    }

    /// #1582: 分类 is the library under the rows picked, page after page, with no 热播榜 made of its first ten.
    func testHongguoCategoryFiltersAndPagesWithoutATop10() async throws {
        let harness = try DouyinHarness()
        let feed = "/api/v1/modes/hongguo/feed"
        MockURLProtocol.route("/api/v1/modes/hongguo/channels", 200, Data("""
        {"channels":[{"id":"discover","title":"推荐","kind":"grid"},{"id":"category","title":"分类","kind":"grid"}]}
        """.utf8))
        func dramas(_ range: Range<Int>) -> [String] { range.map { #"{"source":"hongguo","id":"d\#($0)","title":"短剧\#($0)","aspect":"3:4","totalEpisodes":60}"# } }
        page("\(feed)?cursor=", dramas(0..<18), next: "2", filters: """
        [{"key":"genre","label":"体裁","options":[{"value":"","label":"全部体裁"},{"value":"comic_series","label":"漫剧"}]},
         {"key":".category_dim_theme","label":"主题","options":[{"value":"","label":"全部主题"},{"value":"cate_5000","label":"爱情"}]},
         {"key":"sort","label":"推荐","options":[{"value":"","label":"全部推荐"},{"value":"online_time","label":"最新上架"}]}]
        """)
        page("\(feed)?cursor=2", dramas(18..<30))
        harness.store.selectMode(.hongguo)
        let browse = BrowseViewController(store: harness.store, router: harness.router)
        window = harness.show(browse)
        await waitFor("tabs", in: window) { harness.store.channels(for: .hongguo).count == 2 }

        harness.store.selectChannel("category", for: .hongguo)
        browse.syncWithStoreIfNeeded()
        await waitFor("分类", in: window) { browse.view.shows("全部剧场") && browse.view.shows("短剧0") }
        XCTAssertFalse(browse.view.shows("Top 10 热播榜"))

        try XCTUnwrap(browse.view.button(titled: "筛选")).sendActions(for: .touchUpInside)
        func chip(_ title: String) -> UIControl? { browse.view.shown(UIControl.self).last { $0.shows(title) } }
        await waitFor("every row", in: window) { chip("爱情") != nil && chip("最新上架") != nil }
        try XCTUnwrap(chip("爱情")).sendActions(for: .touchUpInside)
        func asked() -> [String] {
            MockURLProtocol.captured(path: feed).compactMap { captured in
                URLComponents(url: captured.request.url!, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "filter" }?.value
            }
        }
        await waitFor("爱情", in: window) { asked().last == ".category_dim_theme=cate_5000" && browse.view.shows("短剧0") }
        let list = try XCTUnwrap(browse.view.shown(UICollectionView.self).first { $0.contentSize.height > 1000 })
        await waitFor("the second page", in: window) {
            list.setContentOffset(CGPoint(x: 0, y: max(0, list.contentSize.height - list.bounds.height)), animated: false)
            return browse.view.shows("短剧29")
        }
        XCTAssertEqual(asked().last, ".category_dim_theme=cate_5000", "the next page is under the same filter")
    }
}
