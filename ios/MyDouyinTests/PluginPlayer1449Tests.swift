import AVFoundation
import UIKit
import XCTest
@testable import MyDouyin

/// A plugin's `player` block decides how its works open and look, until the user picks otherwise (#1449).
@MainActor
final class PluginPlayer1449Tests: XCTestCase {
    private let site = ModeID(rawValue: "site")
    private var window: UIWindow?

    override func setUp() async throws {
        ModeRegistry.shared.update(plugins: [CoreModeInfo(
            id: site, label: "站点", isPlugin: true, player: CorePluginPlayer(flow: "vertical", fit: "cover", title: "hidden")
        )]) { _ in nil }
    }

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        ModeRegistry.shared.reset()
        MockURLProtocol.reset()
    }

    func testBatchRangeSkipsAlreadyQueuedRowsInEitherDirection() {
        var selection = EpisodeBatchSelection(available: [0, 2, 3], ranging: true)
        selection.tap(3)
        selection.tap(0)
        XCTAssertEqual(selection.picked, [0, 2, 3])
    }

    func testWorksAndTheirRelatedOnesOpenInTheSwipeFeed() throws {
        let repository = try DouyinHarness().repository
        let detail = repository.detail(try CoreJSON.decoder().decode(CoreDetail.self, from: Data(#"""
        {"card":{"source":"site","id":"a","title":"甲"},"routes":[],"related":[{"source":"site","id":"b","title":"乙"}]}
        """#.utf8)))
        XCTAssertEqual(detail.related.map(\.id), ["b"])
        XCTAssertEqual(detail.card.destination, .player(.shortFeed))
        XCTAssertEqual(detail.related[0].destination, .player(.shortFeed))
        let live = repository.card(CoreMediaCard(source: site, id: "l", isLive: true))
        XCTAssertEqual(live.destination, .player(.longPlayer), "a live channel keeps the live page")
    }

    func testItsFeedTakesItsFitAndTitleAndKeepsThePickToItself() async throws {
        let harness = try DouyinHarness()
        let store = harness.store
        MockURLProtocol.route("/api/v1/play", 200, Data("{}".utf8))
        MockURLProtocol.delay("/api/v1/play", 60)
        let cards = ["a", "b"].map {
            harness.repository.card(CoreMediaCard(source: site, id: $0, title: "站点标题\($0)", subtitle: "说明\($0)", isVertical: true))
        }
        let feed = ShortFeedViewController(items: cards, startIndex: 0, kind: .shortVideo, embedded: false, store: store, router: harness.router)
        window = harness.show(feed)
        await waitFor("the feed", in: window) { feed.view.shown(PlayerVideoView.self).first != nil }
        XCTAssertEqual(window?.shows("说明a"), true)
        XCTAssertEqual(window?.shows("站点标题a"), false)
        XCTAssertEqual(store.videoScale(for: site), .cropZoom)
        XCTAssertEqual(store.videoScale(for: .douyin), .fitCenter)

        feed.pickVideoScale(.stretchFill)
        XCTAssertEqual(feed.view.shown(PlayerVideoView.self).first?.playerLayer.videoGravity, .resize)
        XCTAssertEqual(store.videoScale(for: site), .stretchFill)
        XCTAssertEqual(store.settings.shortVideoScale, .fitCenter, "the setting the other modes share is as it was")
    }
}
