import UIKit
import XCTest
@testable import MyDouyin

/// The phone's side of #1583 to #1605, as Android has them.
@MainActor
final class PhoneParity1583To1605Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
        ModeRegistry.shared.update(plugins: []) { _ in nil }
    }

    /// #1605: 翻译 puts a comment or a reply into Chinese in its place, and 查看原文 brings it back.
    func testCommentsTranslateInPlace() async throws {
        let harness = try DouyinHarness()
        let comments = #"{"items":[{"id":"c1","author":"a","text":"So good","translatable":true,"replyCount":1,"replies":[{"id":"r1","author":"b","text":"Agreed","translatable":true}]},{"id":"c2","author":"c","text":"好看"}],"total":2}"#
        for mode in ["tiktok", "youtube"] {
            MockURLProtocol.route("/api/v1/modes/\(mode)/comments", 200, Data(comments.utf8))
            MockURLProtocol.route("/api/v1/modes/\(mode)/comments/translate", 200, Data(#"{"texts":["太棒了"]}"#.utf8))
        }
        func card(_ source: ModeID) -> MediaCard { harness.repository.card(CoreMediaCard(source: source, id: "v1", title: "作品")) }

        let sheet = CommentsSheetController(card: card(.tiktok), store: harness.store)
        window = harness.show(sheet)
        await waitFor("the comments", in: window) { sheet.view.shows("Agreed") }
        XCTAssertEqual(sheet.view.shown(CommentTranslateButton.self).count, 2, "none on the Chinese one")
        try XCTUnwrap(sheet.view.button(titled: "翻译")).sendActions(for: .touchUpInside)
        await waitFor("the Chinese", in: window) { sheet.view.shows("太棒了") && !sheet.view.shows("So good") && sheet.view.shows("Agreed") }
        let asked = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/modes/tiktok/comments/translate").last)
        XCTAssertEqual(try JSONDecoder().decode([String: [String]].self, from: asked.body), ["texts": ["So good"]])
        try XCTUnwrap(sheet.view.button(titled: "查看原文")).sendActions(for: .touchUpInside)
        await waitFor("the original", in: window) { sheet.view.shows("So good") && !sheet.view.shows("太棒了") }

        let player = LongPlayerViewController(card: card(.youtube), episodeIndex: nil, multiLive: false, store: harness.store, router: harness.router, initialTab: 1)
        window = harness.show(player)
        func rows(_ view: UIView) -> [CommentRowView] { ((view as? CommentRowView).map { [$0] } ?? []) + view.subviews.flatMap(rows) }
        await waitFor("the player's comments", in: window) { rows(player.view).contains { $0.shows("So good") } }
        let row = try XCTUnwrap(rows(player.view).first { $0.shows("So good") })
        try XCTUnwrap(row.button(titled: "翻译")).sendActions(for: .touchUpInside)
        await waitFor("the Chinese in the player", in: window) { row.shows("太棒了") && row.button(titled: "查看原文") != nil }
    }

    /// #1586: 懂片帝 keeps no collection, so the detail page and the player save its works to 本地收藏, which 片库 lists.
    func testASiteWithoutCollectingSavesLocally() async throws {
        let harness = try DouyinHarness()
        ModeRegistry.shared.update(plugins: [CoreModeInfo(
            id: .dongpian, name: "MyDongpian", label: "懂片帝", group: ModeGroup.vodDrama.rawValue, accentColor: "#6366F1",
            ready: true, capabilities: ["home", "detail"], isPlugin: true
        )]) { _ in nil }
        let path = "/api/v1/hub/bookmarks"
        let wire = #"{"source":"dongpian","id":"av_1","title":"漫长的季节","totalEpisodes":12}"#
        MockURLProtocol.route("/api/v1/modes/dongpian/detail", 200, Data(#"{"card":\#(wire)}"#.utf8))
        MockURLProtocol.route(path, 200, Data(#"{"ok":true}"#.utf8))
        let card = harness.repository.card(CoreMediaCard(source: .dongpian, id: "av_1", title: "漫长的季节", totalEpisodes: 12))
        func asked() -> [String] { MockURLProtocol.captured(path: path).compactMap(\.request.httpMethod) }
        func star(_ root: UIView, _ label: String) -> UIControl? { root.shown(UIControl.self).first { $0.accessibilityLabel == label } }

        let detail = MediaDetailViewController(card: card, store: harness.store, router: harness.router)
        window = harness.show(UINavigationController(rootViewController: detail))
        await waitFor("the star", in: window) { star(detail.view, "追剧收藏") != nil }
        try await Task.sleepCompat(milliseconds: 200) // the page's own collected: false has come
        try XCTUnwrap(star(detail.view, "追剧收藏")).sendActions(for: .touchUpInside)
        await waitFor("the saved star", in: window) { star(detail.view, "取消追剧收藏") != nil }
        XCTAssertEqual(asked(), ["PUT"])
        XCTAssertTrue(MockURLProtocol.captured(path: "/api/v1/play/interact").isEmpty, "the site is not asked")

        MockURLProtocol.route(path, 200, Data("[\(wire)]".utf8))
        await harness.store.refreshBookmarks()
        let library = LibraryViewController(store: harness.store, router: harness.router)
        window = harness.show(UINavigationController(rootViewController: library))
        let tabs = try XCTUnwrap(library.view.shown(UISegmentedControl.self).first)
        tabs.selectedSegmentIndex = LibraryViewController.LibraryTab.collections.rawValue
        tabs.sendActions(for: .valueChanged)
        await waitFor("本地收藏", in: window) { library.view.shows("本地收藏") && library.view.shows("漫长的季节") }

        let player = LongPlayerViewController(card: card, episodeIndex: nil, multiLive: false, store: harness.store, router: harness.router)
        window = harness.show(player)
        func track(_ title: String) -> UIButton? {
            player.view.shown(UIButton.self).first { $0.configuration?.attributedTitle.map { String($0.characters) } == title }
        }
        await waitFor("the player's saved mark", in: window) { track("已收藏") ?? track("已追剧") != nil }
        try XCTUnwrap(track("已收藏") ?? track("已追剧")).sendActions(for: .touchUpInside)
        await waitFor("taken out", in: window) { asked().last == "DELETE" && !harness.store.isCollected(card) }
    }

    /// #1601: MyTV 直播 names its source in one chip, which opens the list of them all.
    func testTheLiveSourceIsPickedFromAList() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/modes/tvbox/channels", 200, Data(#"{"channels":[{"id":"live","title":"直播","kind":"live"}]}"#.utf8))
        let names = (0..<30).map { "源\($0)" }
        let options = names.map { #"{"value":"\#($0)","label":"\#($0)"}"# }.joined(separator: ",")
        page("/api/v1/modes/tvbox/feed", [#"{"source":"tvbox","id":"live:a","title":"CCTV1","isLive":true}"#], filters: #"[{"key":"group","label":"分组","options":[\#(options)]}]"#)
        let groups = names.map { #"{"name":"\#($0)","channels":[{"id":"a","name":"CCTV1"},{"id":"b","name":"CCTV2"}]}"# }.joined(separator: ",")
        MockURLProtocol.route("/api/v1/tvbox/live/groups", 200, Data(#"{"groups":[\#(groups)]}"#.utf8))
        harness.store.selectMode(.tvbox)
        let browse = BrowseViewController(store: harness.store, router: harness.router)
        window = harness.show(browse)

        func chip(_ title: String) -> UIControl? { browse.view.shown(UIControl.self).last { $0.shows(title) } }
        await waitFor("the source on screen", in: window) { chip("直播源 · 源0（1）▾") != nil }
        XCTAssertFalse(browse.view.shows("源1"), "the others are in the list")
        try XCTUnwrap(chip("直播源 · 源0（1）▾")).sendActions(for: .touchUpInside)
        func list() -> UITableView? { (browse.presentedViewController as? UINavigationController)?.topViewController?.view as? UITableView }
        await waitFor("the list", in: window) { list()?.shows("2 个频道") == true }
        let table = try XCTUnwrap(list())
        XCTAssertEqual(table.numberOfRows(inSection: 0), 30)
        table.delegate?.tableView?(table, didSelectRowAt: IndexPath(row: 27, section: 0))
        await waitFor("the other source", in: window) { chip("直播源 · 源27（1）▾") != nil }
        let asked = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/modes/tvbox/feed").last?.request.url)
        let filter = URLComponents(url: asked, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "filter" }?.value
        XCTAssertEqual(filter?.removingPercentEncoding, "group=源27")
    }

    /// #1599: this device's records show while the sites are still answering, and theirs join them.
    func testHistoryShowsLocalRecordsBeforeTheSitesAnswer() async throws {
        let harness = try DouyinHarness()
        let path = "/api/v1/hub/history"
        page("\(path)?remote=false", [#"{"source":"bili","id":"local","title":"本机看过"}"#])
        page(path, [#"{"source":"bili","id":"site","title":"站点看过"}"#, #"{"source":"bili","id":"local","title":"本机看过"}"#])
        MockURLProtocol.delay(path, 1)
        let library = LibraryViewController(store: harness.store, router: harness.router)
        window = harness.show(UINavigationController(rootViewController: library))
        let refresh = Task { await harness.store.refreshHistory() }
        await waitFor("the local record", in: window, timeout: 0.8) { library.view.shows("本机看过") }
        XCTAssertFalse(library.view.shows("站点看过"))
        await refresh.value
        await waitFor("the site's", in: window) { library.view.shows("站点看过") && library.view.shows("本机看过") }
    }

    /// #1583: 推荐画幅 in 设置 keeps one shape of video in 推荐, going past a page without any; 仅竖屏 asks the core for its own list.
    func testRecommendOrientKeepsOneShape() async throws {
        let harness = try DouyinHarness()
        let store = harness.store
        harness.stubChannels()
        let feed = "/api/v1/modes/douyin/feed"
        func video(_ id: String, _ w: Int, _ h: Int) -> String { #"{"source":"douyin","id":"\#(id)","title":"\#(id)","aspect":"9:16","extra":{"videoWidth":\#(w),"videoHeight":\#(h)}}"# }
        page("\(feed)?cursor=", [video("tall", 720, 1280)], next: "2")
        page("\(feed)?cursor=2", [video("wide", 1280, 720), video("square", 720, 720), video("tall2", 720, 1280)])
        await store.refreshAll()

        let settings = AccountAndProxyViewController(store: store)
        window = harness.show(UINavigationController(rootViewController: settings))
        let table = try XCTUnwrap(settings.view.shown(UITableView.self).first)
        let row = IndexPath(row: store.douyinChannelCatalog.count + 2, section: 1)
        await waitFor("the row", in: window) {
            table.scrollToRow(at: row, at: .middle, animated: false)
            table.layoutIfNeeded()
            return table.cellForRow(at: row).map { $0.shows("推荐画幅") && $0.shows("不限") } == true
        }
        table.delegate?.tableView?(table, didSelectRowAt: row)
        XCTAssertEqual((settings.presentedViewController as? UIAlertController)?.actions.map(\.title), ["不限 ✓", "仅竖屏", "仅横屏", "取消"])

        store.settings.douyinOrient = .landscape
        store.selectMode(.douyin)
        let browse = BrowseViewController(store: store, router: harness.router)
        window = harness.show(browse)
        func works() -> UICollectionView? { browse.children.compactMap { $0 as? ShortFeedViewController }.first?.view.shown(UICollectionView.self).first }
        await waitFor("the wide and the square", in: window) { works()?.numberOfItems(inSection: 0) == 2 && works()?.shows("wide") == true }

        store.settings.douyinOrient = .portrait
        await waitFor("the tall ones and the square", in: window) { works()?.numberOfItems(inSection: 0) == 3 && works()?.shows("tall") == true }
        let asked = MockURLProtocol.captured(path: feed).compactMap { URLComponents(url: $0.request.url!, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "filter" }?.value }
        XCTAssertEqual(Set(asked), ["", "orient=portrait"], "仅横屏 is only filtered here")

        let restarted = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertEqual(restarted.settings.douyinOrient, .portrait)
    }

    private func page(_ path: String, _ cards: [String], next: String? = nil, filters: String = "[]") {
        let more = next.map { #","nextCursor":"\#($0)","hasMore":true"# } ?? ""
        MockURLProtocol.route(path, 200, Data(#"{"items":[\#(cards.joined(separator: ","))],"filters":\#(filters)\#(more)}"#.utf8))
    }
}
