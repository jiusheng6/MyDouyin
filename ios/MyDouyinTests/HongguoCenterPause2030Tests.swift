import AVFoundation
import UIKit
import XCTest
@testable import MyDouyin

/// A tap at a place of the test's choosing.
final class TapAt: UITapGestureRecognizer {
    var point = CGPoint.zero
    override func location(in view: UIView?) -> CGPoint { point }
}

@MainActor
extension DouyinHarness {
    func drama(_ id: String) -> MediaCard {
        repository.card(CoreMediaCard(source: .hongguo, id: id, title: "短剧\(id)", aspect: "9:16", durationSec: 60, totalEpisodes: 60, isVertical: true))
    }

    /// 红果's 刷剧 over `ids`, each playing `clip`.
    func dramaFeed(_ ids: [String], clip: URL, embedded: Bool = false) -> ShortFeedViewController {
        for id in ids {
            MockURLProtocol.route("/api/v1/play?id=\(id)", 200, Data(#"{"sessionId":"s-\#(id)","source":"hongguo","id":"\#(id)","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        }
        return ShortFeedViewController(items: ids.map(drama), kind: .dramaRecommend, embedded: embedded, store: store, router: router)
    }
}

@MainActor
extension ShortFeedViewController {
    /// The player of the page on screen, playing or not.
    var shownPlayer: AVPlayer? {
        let middle = CGPoint(x: view.bounds.midX, y: view.bounds.midY)
        return view.shown(PlayerVideoView.self).first { $0.convert($0.bounds, to: view).contains(middle) }?.playerLayer.player
    }

    var isPlayingOnScreen: Bool { shownPlayer.map { $0.currentItem != nil && $0.timeControlStatus != .paused } ?? false }

    func tapPicture(at point: CGPoint) throws {
        let middle = CGPoint(x: view.bounds.midX, y: view.bounds.midY)
        let cell = try XCTUnwrap(view.shown(UICollectionViewCell.self).first { $0.convert($0.bounds, to: view).contains(middle) })
        let tap = TapAt()
        tap.point = point
        cell.perform(NSSelectorFromString("handleStageTap:"), with: tap)
    }
}

/// A window in no scene is never composed.
@MainActor
func putOnScreen(_ window: UIWindow) {
    guard window.windowScene == nil else { return }
    window.windowScene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
    window.makeKeyAndVisible()
}

/// Like `saveShot`, but as the screen composes it: the feed's chrome is over blurs and video, which a layer alone leaves blank.
@MainActor
func saveScreen(_ window: UIWindow?, _ name: String) async {
    guard let dir = ProcessInfo.processInfo.environment["MYDOUYIN_SHOTS"], let window else { return }
    putOnScreen(window)
    try? await Task.sleepCompat(seconds: 1)
    let image = UIGraphicsImageRenderer(bounds: window.bounds).image { _ in window.drawHierarchy(in: window.bounds, afterScreenUpdates: true) }
    try? image.pngData()?.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
}

/// #2030: the triangle in the middle of a 红果 drama pauses and plays on, as the key at the bottom left does.
@MainActor
final class HongguoCenterPause2030Tests: XCTestCase {
    private var window: UIWindow?
    private var clip: URL?
    private var store: AppStore?

    override func tearDown() async throws {
        if let clip { try? FileManager.default.removeItem(at: clip) }
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private func open() async throws -> ShortFeedViewController {
        let harness = try DouyinHarness()
        store = harness.store
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let file = try await DouyinHarness.clip()
        clip = file
        let feed = harness.dramaFeed(["a", "b"], clip: file)
        window = harness.show(feed)
        await waitFor("the drama playing", in: window) { feed.isPlayingOnScreen }
        return feed
    }

    private func key(in feed: ShortFeedViewController) -> String? {
        feed.view.shown(UIButton.self).first { $0.accessibilityIdentifier == "shortFeed.dramaPlayPause" }?.accessibilityLabel
    }

    func testTheMiddlePausesAndPlaysOnWithTheKeyInStep() async throws {
        let feed = try await open()
        let middle = CGPoint(x: feed.view.bounds.midX, y: feed.view.bounds.midY)
        try feed.tapPicture(at: middle)
        await waitFor("the pause", in: window) { feed.isCurrentPagePaused && !feed.isPlayingOnScreen && self.key(in: feed) == "播放" }
        XCTAssertFalse(feed.isDramaControlsHidden)
        await saveScreen(window, "2030-paused")
        try feed.tapPicture(at: middle)
        await waitFor("it playing on", in: window) { !feed.isCurrentPagePaused && feed.isPlayingOnScreen && self.key(in: feed) == "暂停" }
        XCTAssertFalse(feed.isDramaControlsHidden)
    }

    /// Away from the middle a tap still shows and hides the controls (#1304), unless the drama is paused.
    func testElsewhereATapHidesTheControlsOrEndsAPause() async throws {
        let feed = try await open()
        let side = CGPoint(x: 60, y: 200)
        try feed.tapPicture(at: side)
        await waitFor("the controls gone", in: window) { feed.isDramaControlsHidden }
        XCTAssertFalse(feed.isCurrentPagePaused)
        try feed.tapPicture(at: CGPoint(x: feed.view.bounds.midX, y: feed.view.bounds.midY))
        await waitFor("the pause", in: window) { feed.isCurrentPagePaused }
        try feed.tapPicture(at: side)
        await waitFor("it playing on", in: window) { !feed.isCurrentPagePaused && feed.isPlayingOnScreen }
    }

    /// #1960: with 暂停时显示居中播放图标 off a paused drama is the picture alone, and every way to play on stays.
    func testWithoutThePauseIconEveryWayToPlayOnStays() async throws {
        let feed = try await open()
        let store = try XCTUnwrap(store)
        XCTAssertTrue(store.settings.showsPauseIcon, "shown by default")
        let middle = CGPoint(x: feed.view.bounds.midX, y: feed.view.bounds.midY)
        let icon = { feed.view.shown(UIImageView.self).contains { $0.accessibilityIdentifier == "shortFeed.pauseIcon" && $0.alpha > 0 } }
        try feed.tapPicture(at: middle)
        await waitFor("the icon", in: window) { feed.isCurrentPagePaused && icon() }
        await saveScreen(window, "1960-ios-icon-on")
        store.settings.showsPauseIcon = false
        await waitFor("the icon gone", in: window) { !icon() }
        XCTAssertTrue(feed.isCurrentPagePaused)
        await saveScreen(window, "1960-ios-icon-off")
        try feed.tapPicture(at: middle)
        await waitFor("it playing on", in: window) { !feed.isCurrentPagePaused && feed.isPlayingOnScreen }
        try feed.tapPicture(at: middle)
        await waitFor("the pause", in: window) { feed.isCurrentPagePaused }
        XCTAssertFalse(icon())
        try XCTUnwrap(feed.view.shown(UIButton.self).first { $0.accessibilityIdentifier == "shortFeed.dramaPlayPause" })
            .sendActions(for: .touchUpInside)
        await waitFor("it playing on", in: window) { !feed.isCurrentPagePaused && feed.isPlayingOnScreen }
        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertFalse(relaunched.settings.showsPauseIcon)
    }

    func testADoubleTapInTheMiddleDoesNotPause() async throws {
        let feed = try await open()
        let middle = CGPoint(x: feed.view.bounds.midX, y: feed.view.bounds.midY)
        try feed.tapPicture(at: middle)
        try feed.tapPicture(at: middle)
        try await Task.sleepCompat(milliseconds: 500)
        XCTAssertTrue(feed.isPlayingOnScreen && !feed.isCurrentPagePaused)
    }
}
