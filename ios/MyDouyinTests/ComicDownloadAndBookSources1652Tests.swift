import UIKit
import XCTest
@testable import MyDouyin

/// #1652 on iOS, as on Android.
@MainActor
final class ComicDownloadAndBookSources1652Tests: XCTestCase {
    private var window: UIWindow?
    private let comic = ModeID(rawValue: "comic")

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
        ModeRegistry.shared.reset()
    }

    /// A comic's chapters are ticked and downloaded together, one saved already left out, and a saved one opens in the reader.
    func testChaptersDownloadTogetherAndOpenInTheReader() async throws {
        let harness = try DouyinHarness()
        ModeRegistry.shared.update(plugins: [CoreModeInfo(
            id: comic, name: "MyComic", label: "漫画", group: "read_listen", accentColor: "#F97316",
            ready: true, capabilities: ["detail", "comic", "comic_sources"], isPlugin: true
        )]) { _ in nil }
        let saved = #"{"jobId":"j0","source":"comic","id":"src::c1","title":"晴天","subtitle":"第1话","episodeIndex":0,"episodeId":"e0","mediaType":"comic","status":"completed"}"#
        MockURLProtocol.route("/api/v1/downloads", 200, Data(#"{"items":[\#(saved)]}"#.utf8))
        await harness.store.refreshDownloads()
        let card = harness.repository.card(CoreMediaCard(source: comic, id: "src::c1", title: "晴天"))
        let chapters = ["第1话", "第1.5话", "番外"].enumerated().map {
            EpisodeItem(index: $0.offset, id: "e\($0.offset)", title: $0.element, durationSec: 0, isCurrent: false, badge: "")
        }
        let picker = ChapterDownloadViewController(comic: card, chapters: chapters, routeId: "auto", store: harness.store)
        window = harness.show(UINavigationController(rootViewController: picker))
        await waitFor("the chapters", in: window) { picker.view.shows("已下载") && picker.view.shows("番外") }

        MockURLProtocol.route("/api/v1/downloads", 200, Data(saved.utf8))
        guard #available(iOS 16.0, *) else { throw XCTSkip("bar items cannot be pressed") }
        for item in ["全选", "下载"] {
            let button = try XCTUnwrap(picker.navigationItem.rightBarButtonItems?.first { $0.title == item })
            button.primaryAction?.performWithSender(nil, target: nil)
        }
        func posted() -> [[String: Any]] {
            MockURLProtocol.captured(path: "/api/v1/downloads").filter { $0.request.httpMethod == "POST" }
                .compactMap { try? JSONSerialization.jsonObject(with: $0.body) as? [String: Any] }
        }
        await waitFor("both downloads", in: window) { posted().count == 2 }
        XCTAssertEqual(posted().map { $0["episodeId"] as? String }, ["e1", "e2"])
        XCTAssertEqual(posted().map { $0["subtitle"] as? String }, ["第1.5话", "番外"])

        let host = UIViewController()
        window = harness.show(host)
        harness.router.openOfflineDownload(try XCTUnwrap(harness.store.downloads.first), from: host)
        await waitFor("the reader", in: window) { host.presentedViewController is ComicReaderViewController }
    }

    func testBookSourcesImportAndTurnOff() async throws {
        let harness = try DouyinHarness()
        func answer(_ enabled: Bool, added: Int = 0) -> Data {
            Data(#"{"sources":[{"id":"demo","name":"演示书源","baseUrl":"https://books.example","enabled":\#(enabled),"readable":true}],"added":\#(added)}"#.utf8)
        }
        MockURLProtocol.route("/api/v1/fanqie/sources", 200, Data(#"{"sources":[]}"#.utf8))
        let page = FanqieSourcesViewController(client: try XCTUnwrap(harness.store.coreClient))
        window = harness.show(UINavigationController(rootViewController: page))
        await waitFor("the empty list", in: window) { !MockURLProtocol.captured(path: "/api/v1/fanqie/sources").isEmpty }

        MockURLProtocol.route("/api/v1/fanqie/sources", 200, answer(true, added: 1))
        page.importSources("https://books.example/s.json")
        await waitFor("the source", in: window) { page.view.shows("演示书源") }
        MockURLProtocol.route("/api/v1/fanqie/sources/demo", 200, answer(false))
        let toggle = try XCTUnwrap(page.view.shown(UISwitch.self).first)
        toggle.isOn = false
        toggle.sendActions(for: .valueChanged)
        await waitFor("the source off", in: window) { page.view.shown(UISwitch.self).first?.isOn == false && !MockURLProtocol.captured(path: "/api/v1/fanqie/sources/demo").isEmpty }
        XCTAssertEqual(MockURLProtocol.captured(path: "/api/v1/fanqie/sources/demo").first?.request.httpMethod, "PUT")
    }
}
