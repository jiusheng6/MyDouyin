import UIKit
import XCTest
@testable import MyDouyin

/// #1886 and #2019: 更多 opens the posts that use a video's music, which sort by date, are searched, and end in more
/// of the video's kind.
@MainActor
final class DouyinMusic2019Tests: XCTestCase {
    private var window: UIWindow?
    private var clip: URL?

    override func tearDown() async throws {
        if let clip { try? FileManager.default.removeItem(at: clip) }
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private func answer(_ channel: String, _ filter: [String: String] = [:], with body: Data) {
        MockURLProtocol.route("/api/v1/modes/douyin/feed?channel=\(channel)&filter=\(CoreClient.encodeFilter(filter))", 200, body)
    }

    private func page(_ ids: [String], hero: Bool = false, next: String = "") -> Data {
        let items = ids.map { #"{"source":"douyin","id":"\#($0)","title":"作品 \#($0)","author":"作者","authorId":"sec","aspect":"9:16","isVertical":true,"extra":{"musicId":"9","likes":132000}}"# }
        let music = hero ? #"{"source":"douyin","id":"music:9","title":"偶像万万岁","author":"孔舒航","extra":{"users":240316}}"# : "null"
        return Data(#"{"hero":\#(music),"items":[\#(items.joined(separator: ","))],"nextCursor":"\#(next)","hasMore":\#(!next.isEmpty)}"#.utf8)
    }

    private func titles(_ page: DouyinMusicViewController) -> [String] {
        page.view.shown(DouyinCreatorWorkCell.self).sorted {
            let (a, b) = ($0.convert($0.bounds, to: page.view), $1.convert($1.bounds, to: page.view))
            return a.minY == b.minY ? a.minX < b.minX : a.minY < b.minY
        }.compactMap(\.accessibilityLabel)
    }

    private func notes(_ page: DouyinMusicViewController) -> String {
        page.view.shown(UIButton.self).compactMap { $0.title(for: .normal) }.joined(separator: "|")
    }

    private func open() async throws -> (DouyinHarness, DouyinMusicViewController) {
        let harness = try DouyinHarness()
        answer("music:9", with: page(["m1", "m2"], hero: true))
        answer("music:9", ["sort": "new"], with: page(["m2", "m1"], hero: true))
        answer("music:9", ["q": "momo", "sort": "new"], with: page(["m2"], hero: true))
        answer("music:9", ["q": "没有", "sort": "new"], with: page([], hero: true))
        answer("related:v", with: page(["m1", "r1", "r2", "r3"]))
        let page = DouyinMusicViewController(
            video: harness.card("v", extra: ["musicId": .string("9"), "musicTitle": .string("偶像万万岁")]), store: harness.store, router: harness.router
        )
        window = harness.show(UINavigationController(rootViewController: page))
        await waitFor("the posts", in: window) { self.titles(page) == ["作品 m1", "作品 m2", "作品 r1", "作品 r2", "作品 r3"] }
        return (harness, page)
    }

    func testFewPostsAreFollowedByMoreOfTheKind() async throws {
        let (_, page) = try await open()
        XCTAssertTrue(page.view.shows("偶像万万岁") && page.view.shows("孔舒航") && page.view.shows("24万人使用"))
        XCTAssertTrue(notes(page).contains("同类型推荐"), notes(page))
        await saveScreen(window, "2019-ios-related")
    }

    func testLatestAndSearch() async throws {
        let (_, page) = try await open()
        let sort = try XCTUnwrap(page.view.shown(UISegmentedControl.self).first)
        sort.selectedSegmentIndex = 1
        sort.sendActions(for: .valueChanged)
        await waitFor("the latest first", in: window) { self.titles(page).prefix(2) == ["作品 m2", "作品 m1"] }

        let field = try XCTUnwrap(page.view.shown(UISearchTextField.self).first)
        field.text = "momo"
        _ = field.delegate?.textFieldShouldReturn?(field)
        await waitFor("what was found, alone", in: window) { self.titles(page) == ["作品 m2"] }
        XCTAssertFalse(notes(page).contains("同类型推荐"), notes(page))
        await saveScreen(window, "2019-ios-search")

        field.text = "没有"
        _ = field.delegate?.textFieldShouldReturn?(field)
        await waitFor("nothing found", in: window) { self.titles(page).isEmpty && self.notes(page).contains("没有找到「没有」的同音乐作品") }
        field.text = ""
        _ = field.delegate?.textFieldShouldClear?(field)
        await waitFor("the latest again", in: window) { self.titles(page).prefix(2) == ["作品 m2", "作品 m1"] }
    }

    func testMoreOpensThePage() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let file = try await DouyinHarness.clip()
        clip = file
        MockURLProtocol.route("/api/v1/play?id=v", 200, Data(#"{"sessionId":"s","source":"douyin","id":"v","streamUrl":"\#(file.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        let card = harness.card("v", extra: ["musicId": .string("9"), "musicTitle": .string("偶像万万岁")])
        let feed = ShortFeedViewController(items: [card], embedded: false, store: harness.store, router: harness.router)
        window = harness.show(feed)
        feed.triggerShareForCurrentPageForTesting()
        let sheet = try XCTUnwrap(feed.presentedViewController as? DouyinShareSheetController)
        await waitFor("the sheet on screen", in: window) { !sheet.isBeingPresented }
        XCTAssertTrue(sheet.triggerUtilityAction(id: "same_music"))
        await waitFor("the music's page", in: window) {
            (feed.presentedViewController as? UINavigationController)?.topViewController is DouyinMusicViewController
        }
    }
}
