import UIKit
import XCTest
@testable import MyDouyin

/// #2034: 红果's controls show the clock and battery over the bar, and take them along when they hide.
@MainActor
final class HongguoPortraitStatus2034Tests: XCTestCase {
    private var window: UIWindow?
    private var clip: URL?

    override func tearDown() async throws {
        if let clip { try? FileManager.default.removeItem(at: clip) }
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    /// The simulator has no battery: this one is at 85%.
    private func withBattery() -> () -> Void {
        let level = class_getInstanceMethod(UIDevice.self, #selector(getter: UIDevice.batteryLevel))!
        let fake: @convention(block) (UIDevice) -> Float = { _ in 0.85 }
        let old = method_setImplementation(level, imp_implementationWithBlock(fake))
        return { method_setImplementation(level, old) }
    }

    private func status(in feed: ShortFeedViewController) -> UILabel? {
        let middle = CGPoint(x: feed.view.bounds.midX, y: feed.view.bounds.midY)
        return feed.view.shown(UICollectionViewCell.self).first { $0.convert($0.bounds, to: feed.view).contains(middle) }?
            .shown(UILabel.self).first { $0.accessibilityIdentifier == "shortFeed.deviceStatus" }
    }

    private func opacity(_ view: UIView?) -> CGFloat {
        sequence(first: view, next: { $0?.superview }).reduce(1) { $0 * ($1?.alpha ?? 1) }
    }

    private func shown(_ id: String, in feed: ShortFeedViewController) -> CGRect? {
        feed.view.shown(UIView.self).first { $0.accessibilityIdentifier == id }.map { $0.convert($0.bounds, to: feed.view) }
    }

    private func openFeed(embedded: Bool) async throws -> ShortFeedViewController {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let file = try await DouyinHarness.clip()
        clip = file
        let feed = harness.dramaFeed(["a"], clip: file, embedded: embedded)
        window = harness.show(feed)
        window.map(putOnScreen)
        await waitFor("the drama playing", in: window) { feed.isPlayingOnScreen }
        feed.view.layoutIfNeeded()
        return feed
    }

    func testItSitsOverTheBarClearOfTheCaptionAndHidesWithTheControls() async throws {
        let restore = withBattery()
        defer { restore() }
        let feed = try await openFeed(embedded: true)
        let label = try XCTUnwrap(status(in: feed))
        XCTAssertNotNil(label.text?.range(of: #"^\d{2}:\d{2} · (电量|充电中) 85%$"#, options: .regularExpression), label.text ?? "nil")
        XCTAssertEqual(opacity(label), 1)
        let at = label.convert(label.bounds, to: feed.view)
        let bar = try XCTUnwrap(shown("shortFeed.dramaControlBar", in: feed))
        let whole = try XCTUnwrap(shown("shortFeed.wholeDrama", in: feed))
        XCTAssertLessThanOrEqual(at.maxY, bar.minY)
        XCTAssertGreaterThanOrEqual(at.minY, whole.maxY)
        await saveScreen(window, "2034-ios-feed-visible")

        try feed.tapPicture(at: CGPoint(x: 60, y: 200))
        await waitFor("the controls gone", in: window) { feed.isDramaControlsHidden }
        XCTAssertEqual(opacity(label), 0)
        await saveScreen(window, "2034-ios-feed-hidden")
        try feed.tapPicture(at: CGPoint(x: 60, y: 200))
        await waitFor("the controls back", in: window) { !feed.isDramaControlsHidden }
        XCTAssertEqual(opacity(label), 1)
    }

    func testCleanScreenTakesItAway() async throws {
        let restore = withBattery()
        defer { restore() }
        let feed = try await openFeed(embedded: false)
        let label = try XCTUnwrap(status(in: feed))
        XCTAssertEqual(opacity(label), 1)
        feed.view.shown(UIControl.self).first { $0.accessibilityLabel == "切换清屏模式" }?.sendActions(for: .touchUpInside)
        await waitFor("the clean screen", in: window) { self.opacity(label) == 0 }
        await saveScreen(window, "2034-ios-drama-clean")
    }

    /// On its side an iPhone hides its own clock.
    func testLandscapeHasItClearOfTheTitle() async throws {
        let restore = withBattery()
        defer { restore() }
        let feed = try await openFeed(embedded: false)
        window?.frame = CGRect(x: 0, y: 0, width: 844, height: 390)
        window?.layoutIfNeeded()
        await waitFor("the page turned", in: window) { self.status(in: feed) != nil && feed.view.bounds.width > feed.view.bounds.height }
        feed.view.layoutIfNeeded()
        let label = try XCTUnwrap(status(in: feed))
        let at = label.convert(label.bounds, to: feed.view)
        let bar = try XCTUnwrap(shown("shortFeed.dramaControlBar", in: feed))
        XCTAssertEqual(opacity(label), 1)
        XCTAssertTrue(feed.view.bounds.contains(at) && at.maxY <= bar.minY, "\(at)")
        await saveScreen(window, "2034-ios-landscape-visible")
    }

    func testOtherVideosHaveNone() async throws {
        let harness = try DouyinHarness()
        let feed = ShortFeedViewController(items: [harness.card("1")], embedded: true, store: harness.store, router: harness.router)
        window = harness.show(feed)
        window?.layoutIfNeeded()
        XCTAssertNil(status(in: feed))
    }
}
