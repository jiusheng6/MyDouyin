import XCTest
@testable import MyDouyin

/// The iPad sidebar folds away from its own header button and comes back from the content's
/// button; the fold survives a relaunch and gives the content the whole width (#1073).
@MainActor
final class SidebarCollapseTests: XCTestCase {

    private let windowSize = CGSize(width: 1024, height: 768)

    func testSidebarStartsExpandedBesideTheContent() {
        let shell = makeShell(sizeClass: .regular, defaults: makeDefaults())

        XCTAssertFalse(shell.isSidebarCollapsed)
        XCTAssertFalse(shell.showsSidebarRevealButton)
        XCTAssertEqual(contentFrame(of: shell).minX, MainShellController.sidebarWidth, accuracy: 0.5)
        XCTAssertEqual(contentFrame(of: shell).width, windowSize.width - MainShellController.sidebarWidth, accuracy: 0.5)
        XCTAssertNotNil(visibleControl(labeled: "隐藏侧边栏", in: shell.view))
        XCTAssertNil(visibleControl(labeled: "显示侧边栏", in: shell.view))
    }

    func testHeaderButtonFoldsTheSidebarAndTheContentTakesTheWholeWidth() throws {
        let defaults = makeDefaults()
        let shell = makeShell(sizeClass: .regular, defaults: defaults)

        try XCTUnwrap(visibleControl(labeled: "隐藏侧边栏", in: shell.view)).sendActions(for: .touchUpInside)
        settle(shell)

        XCTAssertTrue(shell.isSidebarCollapsed)
        XCTAssertTrue(defaults.bool(forKey: MainShellController.sidebarCollapsedKey))
        XCTAssertEqual(contentFrame(of: shell).minX, 0, accuracy: 0.5)
        XCTAssertEqual(contentFrame(of: shell).width, windowSize.width, accuracy: 0.5)
        XCTAssertNil(visibleControl(labeled: "隐藏侧边栏", in: shell.view), "the folded sidebar leaves the screen")
    }

    func testDiscoverTopRowBringsTheSidebarBack() throws {
        let defaults = makeDefaults()
        defaults.set(true, forKey: MainShellController.sidebarCollapsedKey)
        let shell = makeShell(sizeClass: .regular, defaults: defaults)

        let reveal = try XCTUnwrap(visibleControl(labeled: "显示侧边栏", in: shell.activeNavigationController.view))
        reveal.sendActions(for: .touchUpInside)
        settle(shell)

        XCTAssertFalse(shell.isSidebarCollapsed)
        XCTAssertFalse(defaults.bool(forKey: MainShellController.sidebarCollapsedKey))
        XCTAssertEqual(contentFrame(of: shell).width, windowSize.width - MainShellController.sidebarWidth, accuracy: 0.5)
        XCTAssertNil(visibleControl(labeled: "显示侧边栏", in: shell.activeNavigationController.view))
    }

    func testFoldIsRememberedAcrossLaunchesAndTabs() throws {
        let defaults = makeDefaults()
        makeShell(sizeClass: .regular, defaults: defaults).setSidebarCollapsed(true, animated: false)

        let relaunched = makeShell(sizeClass: .regular, defaults: defaults)
        XCTAssertTrue(relaunched.isSidebarCollapsed)
        XCTAssertEqual(contentFrame(of: relaunched).width, windowSize.width, accuracy: 0.5)

        relaunched.selectTab(.search)
        settle(relaunched)
        XCTAssertTrue(relaunched.isSidebarCollapsed, "switching tabs never brings the sidebar back")
        XCTAssertEqual(contentFrame(of: relaunched).width, windowSize.width, accuracy: 0.5)
        let item = try XCTUnwrap(relaunched.searchController?.navigationItem.leftBarButtonItems?.first)
        XCTAssertEqual(item.accessibilityLabel, "显示侧边栏")
    }

    func testCompactWidthKeepsTheTabBarWhateverWasFolded() {
        let defaults = makeDefaults()
        defaults.set(true, forKey: MainShellController.sidebarCollapsedKey)
        let shell = makeShell(sizeClass: .compact, defaults: defaults)

        XCTAssertFalse(shell.showsSidebarRevealButton)
        XCTAssertTrue(shell.children.contains { $0 is UITabBarController })
        XCTAssertNil(visibleControl(labeled: "显示侧边栏", in: shell.view))
        XCTAssertNil(shell.searchController?.navigationItem.leftBarButtonItems)
        XCTAssertEqual(contentFrame(of: shell).width, windowSize.width, accuracy: 0.5)
    }

    // MARK: - Helpers

    private func makeShell(sizeClass: UIUserInterfaceSizeClass, defaults: UserDefaults) -> MainShellController {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let shell = MainShellController(store: store, router: AppRouter(store: store), defaults: defaults)
        shell.traitOverrides.horizontalSizeClass = sizeClass
        let window = UIWindow(frame: CGRect(origin: .zero, size: windowSize))
        window.rootViewController = shell
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(shell)
        return shell
    }

    private func settle(_ shell: MainShellController) {
        shell.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.6))
        shell.view.layoutIfNeeded()
    }

    private func contentFrame(of shell: MainShellController) -> CGRect {
        let nav = shell.activeNavigationController.view!
        return nav.convert(nav.bounds, to: shell.view)
    }

    /// A control a user could see and tap: on screen and not hidden along its ancestry.
    private func visibleControl(labeled label: String, in root: UIView) -> UIControl? {
        guard !root.isHidden, root.alpha > 0.01 else { return nil }
        if let control = root as? UIControl, control.accessibilityLabel == label,
           let window = control.window,
           window.bounds.intersects(control.convert(control.bounds, to: window)) {
            return control
        }
        for subview in root.subviews {
            if let found = visibleControl(labeled: label, in: subview) { return found }
        }
        return nil
    }

    private func makeDefaults() -> UserDefaults {
        let suite = "SidebarCollapseTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        return defaults
    }
}
