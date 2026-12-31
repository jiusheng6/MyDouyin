import UIKit
import XCTest
@testable import MyDouyin

/// A 200-page volume keeps the page being read, and goes to one typed in.
@MainActor
final class ComicPageJumpTests: XCTestCase {
    private var window: UIWindow!
    private var reader: ComicReaderViewController!
    private var savedMode: String?
    private let modeKey = "MyDouyin.local.comicReadingMode"

    override func setUp() async throws {
        savedMode = UserDefaults.standard.string(forKey: modeKey)
    }

    override func tearDown() async throws {
        UserDefaults.standard.set(savedMode, forKey: modeKey)
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
        ModeRegistry.shared.reset()
    }

    /// Opens the volume, left at page 42, in `mode`.
    private func open(_ mode: ComicReadingMode) async throws {
        let harness = try DouyinHarness()
        let pages = (0..<200).map { #"{"index":\#($0),"url":"","width":800,"height":1200}"# }.joined(separator: ",")
        MockURLProtocol.route(
            "/api/v1/modes/comic/comic/chapter", 200,
            Data(#"{"bookId":"a::1","bookTitle":"长卷","chapterId":"v1","title":"第1卷","pageIndex":41,"pages":[\#(pages)]}"#.utf8)
        )
        MockURLProtocol.route("/api/v1/modes/comic/comic/progress", 200, Data("{}".utf8))
        UserDefaults.standard.set(mode.rawValue, forKey: modeKey)
        let card = harness.repository.card(CoreMediaCard(source: ModeID(rawValue: "comic"), id: "a::1", title: "长卷"))
        reader = ComicReaderViewController(comic: card, initialChapterId: "v1", detail: nil, store: harness.store)
        window = harness.show(reader)
        await waitFor("the volume at its page", in: window) { shows(42) }
    }

    private func shows(_ page: Int) -> Bool { reader.view.shows("· \(page)/200") }

    private func turn(_ size: CGSize) {
        window.frame = CGRect(origin: .zero, size: size)
        window.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
    }

    /// Turning the phone, or the pictures iOS takes of an iPad app both ways round as it leaves, lays the pages out anew.
    func testTurningKeepsThePage() async throws {
        for mode in ComicReadingMode.allCases {
            try await open(mode)
            for round in 1...3 {
                turn(CGSize(width: 844, height: 390))
                XCTAssertTrue(shows(42), "\(mode) turned sideways, round \(round): \(labels())")
                turn(CGSize(width: 390, height: 844))
                XCTAssertTrue(shows(42), "\(mode) turned back, round \(round): \(labels())")
            }
        }
    }

    func testATypedPageOpensInEveryMode() async throws {
        for mode in ComicReadingMode.allCases {
            try await open(mode)
            let button = try XCTUnwrap(reader.view.button(titled: "第1卷   42 / 200 页"))
            button.sendActions(for: .touchUpInside)
            await waitFor("the page box", in: window) { (reader.presentedViewController as? UIAlertController)?.textFields?.count == 1 }
            XCTAssertEqual((reader.presentedViewController as? UIAlertController)?.textFields?.first?.keyboardType, .numberPad)
            reader.dismiss(animated: false)
            for (number, page) in [(100, 100), (999, 200), (0, 1)] {
                reader.goToPage(number: number)
                window.layoutIfNeeded()
                XCTAssertTrue(shows(page), "\(mode) to \(number): \(labels())")
                XCTAssertTrue(shownPages().contains(page), "\(mode) to \(number) is on \(shownPages())")
            }
        }
    }

    func testLeavingTheAppSavesThePage() async throws {
        try await open(.webtoon)
        reader.goToPage(number: 100)
        NotificationCenter.default.post(name: UIApplication.willResignActiveNotification, object: nil)
        func saved() -> [Int] {
            MockURLProtocol.captured(path: "/api/v1/modes/comic/comic/progress").compactMap {
                (try? JSONSerialization.jsonObject(with: $0.body) as? [String: Any])?["pageIndex"] as? Int
            }
        }
        await waitFor("the page saved at once", in: window, timeout: 1) { saved().contains(99) }
    }

    /// The pages on screen, by the number each shows until its picture is in.
    private func shownPages() -> [Int] {
        reader.view.shown(UICollectionViewCell.self)
            .filter { !$0.convert($0.bounds, to: window).intersection(window.bounds).insetBy(dx: 1, dy: 1).isEmpty }
            .flatMap { $0.shown(UILabel.self) }.compactMap(\.text)
            .compactMap { Int($0.replacingOccurrences(of: "第 ", with: "").replacingOccurrences(of: " 页", with: "")) }
    }

    private func labels() -> [String] { reader.view.shown(UILabel.self).compactMap(\.text).filter { $0.contains("/200") } }
}
