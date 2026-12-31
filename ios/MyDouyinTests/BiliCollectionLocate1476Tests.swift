import XCTest
@testable import MyDouyin

/// 选集 and 合集 open at the episode playing (#1476).
@MainActor
final class BiliCollectionLocate1476Tests: XCTestCase {
    func testEpisodeSheetOpensWithThePlayingEpisodeInView() throws {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        let host = UIViewController()
        window.rootViewController = host
        window.makeKeyAndVisible()
        defer { window.isHidden = true }

        let episodes = (0..<100).map {
            EpisodeItem(index: $0, id: "BV\($0 + 1)", title: "第\($0 + 1)集", durationSec: 60, isCurrent: false, badge: "")
        }
        let sheet = LongPlayerPickerSheetController(
            initialSegment: 1, qualities: ["1080P"], selectedQualityIndex: 0, audioQualities: [], selectedAudioQuality: "",
            routes: [], selectedRouteIndex: 0, episodes: episodes, selectedEpisodeIndex: 55, accent: .systemPink,
            onSelectQuality: { _ in }, onSelectAudioQuality: { _ in }, onSelectRoute: { _ in }, onSelectEpisode: { _ in }
        )
        sheet.sheetPresentationController?.detents = [.medium()]
        host.present(sheet, animated: false)
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))

        let scroll = try XCTUnwrap(descendants(of: sheet.view).compactMap { $0 as? UIScrollView }.first)
        let marked = descendants(of: scroll).filter { $0.accessibilityTraits.contains(.selected) }
        XCTAssertEqual(marked.count, 1)
        let playing = try XCTUnwrap(marked.first as? UIButton)
        XCTAssertEqual(playing.tag, 55)
        XCTAssertGreaterThan(scroll.contentOffset.y, 0)
        XCTAssertTrue(scroll.bounds.contains(playing.convert(playing.bounds, to: scroll)))
    }

    /// #1757: a plugin's 35 lines open at the one playing, marked alone though another goes by the same label.
    func testLinesOpenWithThePlayingOneInView() throws {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        let host = UIViewController()
        window.rootViewController = host
        window.makeKeyAndVisible()
        defer { window.isHidden = true }

        let sheet = LongPlayerPickerSheetController(
            initialSegment: 0, qualities: (0..<35).map { "资源\($0 % 20)" }, selectedQualityIndex: 25, audioQualities: [], selectedAudioQuality: "",
            routes: [], selectedRouteIndex: 0, episodes: [], selectedEpisodeIndex: 0, accent: .systemPink,
            onSelectQuality: { _ in }, onSelectAudioQuality: { _ in }, onSelectRoute: { _ in }, onSelectEpisode: { _ in }
        )
        sheet.sheetPresentationController?.detents = [.medium()]
        host.present(sheet, animated: false)
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))

        let scroll = try XCTUnwrap(descendants(of: sheet.view).compactMap { $0 as? UIScrollView }.first)
        let marked = descendants(of: scroll).filter { $0.accessibilityTraits.contains(.selected) }
        XCTAssertEqual(marked.map(\.tag), [25])
        let playing = try XCTUnwrap(marked.first)
        XCTAssertTrue(scroll.bounds.contains(playing.convert(playing.bounds, to: scroll)))
    }

    private func descendants(of view: UIView) -> [UIView] {
        view.subviews.flatMap { [$0] + descendants(of: $0) }
    }
}
