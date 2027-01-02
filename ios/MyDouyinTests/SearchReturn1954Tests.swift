import UIKit
import XCTest
@testable import MyDouyin

/// Search keeps its place under a page opened from its results, and starts blank when come to from another tab (#1954).
@MainActor
final class SearchReturn1954Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    func testBackFindsTheListAsLeftAndAnotherTabClearsIt() async throws {
        let harness = try DouyinHarness()
        let items = (1...60).map { #"{"source":"douyin","id":"\#($0)","title":"结果\#($0)","author":"作者","aspect":"9:16"}"# }
        MockURLProtocol.route("/api/v1/search", 200, Data(#"{"sections":[{"source":"douyin","label":"视频","kind":"video","items":[\#(items.joined(separator: ","))]}]}"#.utf8))
        harness.store.selectMode(.douyin)
        let shell = MainShellController(store: harness.store, router: harness.router, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        harness.router.shell = shell
        if #available(iOS 17.0, *) { shell.traitOverrides.horizontalSizeClass = .compact }
        window = harness.show(shell)
        shell.selectTab(.search)
        let search = try XCTUnwrap(shell.searchController)
        search.openSearch(query: "美食")
        func list() -> UICollectionView? { search.view.shown(UICollectionView.self).first { $0.contentSize.height > 2000 } }
        await waitFor("the results", in: window) { list() != nil }
        let grid = try XCTUnwrap(list())
        grid.setContentOffset(CGPoint(x: 0, y: 1500), animated: false)

        harness.router.openCreator(authorId: "sec-u1", name: "作者", source: .douyin, from: search)
        let nav = try XCTUnwrap(search.navigationController)
        await waitFor("the author", in: window) { nav.topViewController !== search && nav.transitionCoordinator == nil }
        // A look at another tab does not lose what the page covers.
        shell.selectTab(.library)
        shell.selectTab(.search)
        nav.popViewController(animated: false)
        await waitFor("search again", in: window) { search.view.window != nil }
        XCTAssertEqual(grid.contentOffset.y, 1500, accuracy: 1)
        let field = try XCTUnwrap(search.view.shown(UITextField.self).first)
        XCTAssertEqual(field.text, "美食")

        shell.selectTab(.search)
        XCTAssertEqual(field.text, "美食", "the tab it is on already")
        shell.selectTab(.library)
        shell.selectTab(.search)
        XCTAssertEqual(field.text, "")
        window?.layoutIfNeeded()
        XCTAssertFalse(search.view.shows("结果"))
    }
}
