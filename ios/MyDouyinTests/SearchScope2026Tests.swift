import UIKit
import XCTest
@testable import MyDouyin

/// 搜索默认范围 (#2026): where a search starts when 搜索 is come to from another tab.
@MainActor
final class SearchScope2026Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private func open(_ harness: DouyinHarness) throws -> (MainShellController, SearchViewController) {
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        MockURLProtocol.route("/api/v1/search/suggest", 200, Data(#"{"suggestions":["联想词"],"hot":["热词"],"recent":["搜过的"]}"#.utf8))
        MockURLProtocol.route("/api/v1/search", 200, Data(#"{"sections":[]}"#.utf8))
        harness.store.selectMode(.douyin)
        let shell = MainShellController(store: harness.store, router: harness.router, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        harness.router.shell = shell
        if #available(iOS 17.0, *) { shell.traitOverrides.horizontalSizeClass = .compact }
        window = harness.show(shell)
        window?.layoutIfNeeded() // the home is there first, as in the app
        return (shell, try XCTUnwrap(shell.searchController))
    }

    private func chips(_ search: SearchViewController) -> [UIButton] {
        search.view.shown(UIButton.self).filter { ["全部", ModeID.douyin.label, ModeID.youtube.label, ModeID.bili.label].contains(title($0)) }
    }

    private func title(_ button: UIButton) -> String { button.configuration?.attributedTitle.map { String($0.characters) } ?? "" }

    private func scope(_ search: SearchViewController) -> [String] {
        chips(search).filter { $0.accessibilityTraits.contains(.selected) }.map(title)
    }

    private func asked(_ path: String, _ query: String) -> String? {
        MockURLProtocol.captured(path: path).compactMap(\.request.url).last { $0.absoluteString.removingPercentEncoding?.contains(query) ?? false }
            .flatMap { URLComponents(url: $0, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "mode" }?.value }
    }

    func testItStartsInThePlatformBrowsedAndAllIsATapAway() async throws {
        let harness = try DouyinHarness()
        let (shell, search) = try open(harness)
        // The platform was changed before search was ever opened.
        harness.store.selectMode(.youtube)
        shell.selectTab(.search)
        window?.layoutIfNeeded()
        XCTAssertEqual(scope(search), [ModeID.youtube.label])

        let field = try XCTUnwrap(search.view.shown(UITextField.self).first)
        field.text = "猫"
        field.sendActions(for: .editingChanged)
        await waitFor("YouTube's completions", in: window) { self.asked("/api/v1/search/suggest", "猫") == "youtube" }
        search.openSearch(query: "猫")
        await waitFor("YouTube searched", in: window) { self.asked("/api/v1/search", "猫") == "youtube" }

        try XCTUnwrap(chips(search).first { title($0) == "全部" }).sendActions(for: .touchUpInside)
        await waitFor("all searched", in: window) { self.scope(search) == ["全部"] && self.asked("/api/v1/search", "猫") != "youtube" }

        shell.selectTab(.discover)
        harness.store.selectMode(.bili)
        shell.selectTab(.search)
        XCTAssertEqual(scope(search), [ModeID.bili.label])
        XCTAssertEqual(field.text, "")
        window.map(putOnScreen)
        await saveScreen(window, "2026-search-bili")
    }

    func testGlobalStartsInAllWhateverWasPickedLast() async throws {
        let harness = try DouyinHarness()
        harness.store.settings.searchScope = .all
        let (shell, search) = try open(harness)
        shell.selectTab(.search)
        XCTAssertEqual(scope(search), ["全部"])
        try XCTUnwrap(chips(search).first { title($0) == ModeID.bili.label }).sendActions(for: .touchUpInside)
        XCTAssertEqual(scope(search), [ModeID.bili.label])
        shell.selectTab(.library)
        shell.selectTab(.search)
        XCTAssertEqual(scope(search), ["全部"])

        // Words that name a platform still go to it.
        harness.router.search("大家都在搜", on: .douyin)
        XCTAssertEqual(scope(search), [ModeID.douyin.label])

        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertEqual(relaunched.settings.searchScope, .all)
    }

    func testSettingsOffersBoth() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let settings = SettingsViewController(store: harness.store, router: harness.router)
        window = harness.show(UINavigationController(rootViewController: settings))
        window.map(putOnScreen)
        try await Task.sleepCompat(seconds: 1) // what it asks the core for reloads the list
        let row = try XCTUnwrap(settings.scrollToRow("搜索默认范围"))
        XCTAssertTrue(row.shows("当前所在平台"))
        await saveScreen(window, "2026-settings")
        let table = try XCTUnwrap(settings.view.shown(UITableView.self).first)
        let shown = try XCTUnwrap(settings.scrollToRow("搜索默认范围"))
        table.delegate?.tableView?(table, didSelectRowAt: try XCTUnwrap(table.indexPath(for: shown)))
        let sheet = try XCTUnwrap(settings.presentedViewController as? UIAlertController)
        XCTAssertEqual(sheet.actions.map(\.title), ["全局搜索", "当前所在平台 ✓", "取消"])
    }
}
