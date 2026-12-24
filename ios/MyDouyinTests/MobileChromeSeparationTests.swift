import XCTest
@testable import MyDouyin

/// Verifies:
/// 1. All 10 bundled stock fallback photos (`art_*.imageset`) are removed and `MediaArtworkView`
///    renders a clean neutral surface without stock imagery or ornamental overlays before a cover loads.
/// 2. `ModeDeckSheetController` and the regular iPad sidebar in `MainShellController` separate
///    installed plugins into their own `插件` (`⌘7`) section instead of mixing them into the 6 built-in groups.
@MainActor
final class MobileChromeSeparationTests: XCTestCase {

    private static let samplePlugins: [CoreModeInfo] = [
        plugin("dongpian", label: "懂片帝", group: "vod_drama", caps: ["home", "catalog", "search"]),
        plugin("weread", label: "微信读书", group: "read_listen", caps: ["home", "detail", "reader"]),
        plugin("cctv", label: "央视直播", group: "live_hub", caps: ["home", "catalog"]),
        plugin("comic", label: "漫画", group: "read_listen", caps: ["home", "comic"]),
        plugin("ins", label: "Instagram", group: "video_community", caps: ["home", "search"]),
        plugin("twitter", label: "推特", group: "video_community", caps: ["home", "search"]),
        plugin("xhs", label: "小红书", group: "video_community", caps: ["home", "search"], layout: "waterfall"),
        plugin("zhihu", label: "知乎", group: "read_listen", caps: ["home", "search"]),
    ]

    private static func plugin(_ id: String, label: String, group: String, caps: [String], layout: String = "") -> CoreModeInfo {
        CoreModeInfo(
            id: ModeID(rawValue: id), name: label, label: label, group: group, accentColor: "#E1306C",
            ready: true, capabilities: caps, iconUrl: "/api/v1/modes/\(id)/icon", isPlugin: true, layout: layout
        )
    }

    override func setUp() {
        super.setUp()
        ModeRegistry.shared.update(plugins: Self.samplePlugins) { URL(string: "http://127.0.0.1:43210" + $0) }
    }

    override func tearDown() {
        ModeRegistry.shared.reset()
        super.tearDown()
    }

    // MARK: - Task 1: No Stock Placeholder Images

    func testNoStockFallbackArtAssetsRemainInAppBundle() {
        for mood in ArtworkMood.allCases {
            XCTAssertNil(
                UIImage(named: mood.assetName),
                "Stock placeholder asset \(mood.assetName) must be deleted from Assets.xcassets"
            )
        }
    }

    func testMediaArtworkViewWithoutCoverShowsQuietNeutralSurfaceWithoutStockOrnaments() {
        let artwork = MediaArtworkView(frame: CGRect(x: 0, y: 0, width: 160, height: 220))
        artwork.configure(
            mood: .crimsonGold,
            monogram: "知",
            topLeftText: "热榜",
            topLeftAccent: Theme.accent(for: .douyin),
            bottomRightText: "03:45",
            progress: 0.4,
            bookStyle: true,
            showBottomScrim: true,
            coverURL: nil
        )
        artwork.layoutIfNeeded()

        XCTAssertEqual(
            artwork.backgroundColor?.resolvedColor(with: artwork.traitCollection),
            Theme.surfaceElevated.resolvedColor(with: artwork.traitCollection)
        )

        let loadedImages = allDescendants(ofType: UIImageView.self, in: artwork).compactMap(\.image)
        XCTAssertTrue(loadedImages.isEmpty, "MediaArtworkView must not display any fallback UIImage when coverURL is nil")

        let sublayers = artwork.layer.sublayers ?? []
        let visibleGradients = sublayers.compactMap { $0 as? CAGradientLayer }.filter { !$0.isHidden }
        XCTAssertTrue(visibleGradients.isEmpty, "No dark scrim or radial sheen gradient should cover the empty neutral surface")
        XCTAssertTrue(sublayers.compactMap { $0 as? CAShapeLayer }.isEmpty, "Decorative ring layer must be removed")

        let visibleTexts = allVisibleLabels(in: artwork).compactMap(\.text)
        XCTAssertTrue(visibleTexts.contains("热榜"), "Explicit top-left badge still renders")
        XCTAssertTrue(visibleTexts.contains("03:45"), "Explicit bottom-right badge still renders")
        XCTAssertFalse(visibleTexts.contains("知"), "Unloaded cover surface must not render a large monogram overlay")
    }

    func testAvatarBadgeViewKeepsCleanInitialMonogramWithoutPhoto() {
        let avatar = AvatarBadgeView(frame: CGRect(x: 0, y: 0, width: 40, height: 40))
        avatar.configure(name: "写bug的程序员", mood: .slateCobalt, avatarURL: nil)
        avatar.layoutIfNeeded()

        let texts = allVisibleLabels(in: avatar).compactMap(\.text)
        XCTAssertEqual(texts, ["写"])
    }

    // MARK: - Task 2: ModeDeckSheetController Plugin Separation

    func testModeDeckSeparatesBuiltInGroupsAndPluginGridSection() throws {
        let store = makeStore()
        store.selectMode(ModeID(rawValue: "ins"))

        let (deck, collectionView, _) = presentDeck(store: store, size: CGSize(width: 393, height: 852))

        XCTAssertEqual(collectionView.numberOfSections, 2, "Section 0 for built-ins, Section 1 for 插件")
        XCTAssertEqual(collectionView.numberOfItems(inSection: 0), 6, "All 6 built-in platform groups appear in Section 0")
        XCTAssertEqual(collectionView.numberOfItems(inSection: 1), Self.samplePlugins.count, "Every visible plugin appears in Section 1")

        // Verify Section 0 contains ONLY built-in sub-mode pills and NO built-in group falsely appears selected.
        let pluginLabels = Set(Self.samplePlugins.map(\.label))
        for item in 0..<collectionView.numberOfItems(inSection: 0) {
            let cell = try XCTUnwrap(
                deck.collectionView(collectionView, cellForItemAt: IndexPath(item: item, section: 0))
            )
            XCTAssertFalse(
                cell.accessibilityTraits.contains(.selected),
                "Built-in group card \(cell.accessibilityIdentifier ?? "") must not appear active while a plugin is active"
            )
            let labels = allVisibleLabels(in: cell.contentView).compactMap(\.text)
            for label in labels {
                XCTAssertFalse(pluginLabels.contains(label), "Plugin '\(label)' must not appear inside built-in group card \(item)")
            }
        }

        // Verify Section 1 header displays `插件` and `⌘7`.
        let header = deck.collectionView(
            collectionView,
            viewForSupplementaryElementOfKind: UICollectionView.elementKindSectionHeader,
            at: IndexPath(item: 0, section: 1)
        )
        let headerTexts = allVisibleLabels(in: header).compactMap(\.text)
        XCTAssertTrue(headerTexts.contains("插件"), "Plugin section header should read 插件: \(headerTexts)")
        XCTAssertTrue(headerTexts.contains("⌘7"), "Plugin section header should include ⌘7 shortcut: \(headerTexts)")

        // Verify only the active plugin tile (`ins`) is marked selected in Section 1.
        var selectedPluginIds: [String] = []
        for item in 0..<collectionView.numberOfItems(inSection: 1) {
            let cell = try XCTUnwrap(
                deck.collectionView(collectionView, cellForItemAt: IndexPath(item: item, section: 1))
            )
            if cell.accessibilityTraits.contains(.selected) {
                selectedPluginIds.append(cell.accessibilityIdentifier ?? "")
            }
        }
        XCTAssertEqual(selectedPluginIds, ["modeDeck.plugin.ins"])

        // Selecting another plugin tile switches store.activeMode to that plugin.
        deck.collectionView(collectionView, didSelectItemAt: IndexPath(item: 1, section: 1))
        XCTAssertEqual(store.activeMode, ModeID(rawValue: "weread"))

        // Selecting a built-in group card switches to its built-in mode (never a plugin).
        deck.collectionView(collectionView, didSelectItemAt: IndexPath(item: 5, section: 0))
        XCTAssertFalse(store.activeMode.isPlugin)
        XCTAssertEqual(store.activeMode.group, .readListen)
    }

    func testModeDeckOmitsPluginSectionWhenNoPluginsVisibleAndOmitsEmptyBuiltInGroups() {
        let store = makeStore()
        // Hide the only built-in mode in `.liveHub` (`.live`) while `cctv` plugin is installed in `live_hub`.
        store.settings.hiddenModes.insert(.live)

        let (_, collectionViewWithPlugins, _) = presentDeck(store: store, size: CGSize(width: 393, height: 852))
        XCTAssertEqual(collectionViewWithPlugins.numberOfSections, 2)
        XCTAssertEqual(
            collectionViewWithPlugins.numberOfItems(inSection: 0),
            5,
            "Built-in group with zero visible built-in modes must be omitted from Section 0 even when a plugin maps to its core group"
        )
        XCTAssertTrue(store.visiblePluginModes.contains(ModeID(rawValue: "cctv")))

        // Now remove all plugins and verify the 插件 section disappears.
        ModeRegistry.shared.reset()
        let (_, collectionViewNoPlugins, _) = presentDeck(store: store, size: CGSize(width: 393, height: 852))
        XCTAssertEqual(collectionViewNoPlugins.numberOfSections, 1, "No 插件 section when zero plugins are installed")
    }

    // MARK: - Task 2: Regular iPad Sidebar & Shortcuts

    func testRegularSidebarSeparatesBuiltInGroupsAndPluginSection() throws {
        let defaults = makeDefaults()
        let store = makeStore(defaults: defaults)
        store.selectMode(ModeID(rawValue: "weread"))

        let shell = MainShellController(store: store, router: AppRouter(store: store), defaults: defaults)
        if #available(iOS 17.0, *) {
            shell.traitOverrides.horizontalSizeClass = .regular
        }
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 1024, height: 768))
        window.rootViewController = shell
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(shell)

        // Built-in sidebar rows must not include plugin names or appear selected while `weread` is active.
        let readListenRow = try XCTUnwrap(descendant(withAccessibilityId: "sidebar.group.read_listen", in: shell.view))
        XCTAssertFalse(readListenRow.accessibilityTraits.contains(.selected))
        let rowTexts = allVisibleLabels(in: readListenRow).compactMap(\.text).joined(separator: " ")
        XCTAssertFalse(rowTexts.contains("微信读书"), "Sidebar built-in row should not mix plugin names: \(rowTexts)")

        // Dedicated 插件 section is visible and highlights the active plugin tile.
        let pluginSection = try XCTUnwrap(descendant(withAccessibilityId: "sidebar.plugins.section", in: shell.view))
        XCTAssertFalse(pluginSection.isHidden)
        let wereadTile = try XCTUnwrap(descendant(withAccessibilityId: "sidebar.plugin.weread", in: shell.view) as? UIControl)
        let xhsTile = try XCTUnwrap(descendant(withAccessibilityId: "sidebar.plugin.xhs", in: shell.view) as? UIControl)
        XCTAssertTrue(wereadTile.accessibilityTraits.contains(.selected))
        XCTAssertFalse(xhsTile.accessibilityTraits.contains(.selected))

        // Tapping another plugin tile switches activeMode and updates selection.
        xhsTile.sendActions(for: .touchUpInside)
        settle(shell)
        XCTAssertEqual(store.activeMode, ModeID(rawValue: "xhs"))
        XCTAssertTrue(xhsTile.accessibilityTraits.contains(.selected))
        XCTAssertFalse(wereadTile.accessibilityTraits.contains(.selected))

        // Tapping the built-in row switches to its built-in mode and clears plugin selection.
        let builtInControl = try XCTUnwrap(readListenRow as? UIControl)
        builtInControl.sendActions(for: .touchUpInside)
        settle(shell)
        XCTAssertEqual(store.activeMode, .fanqie)
        XCTAssertTrue(builtInControl.accessibilityTraits.contains(.selected))
        XCTAssertFalse(xhsTile.accessibilityTraits.contains(.selected))
    }

    func testShortcutsCycleBuiltInModesAndPluginsSeparately() {
        let store = makeStore()
        store.selectMode(ModeID(rawValue: "weread"))

        // Built-in group cycling (⌘6) stays strictly within built-in modes of `.readListen`.
        store.selectOrCycleBuiltInGroup(.readListen)
        XCTAssertEqual(store.activeMode, .fanqie)
        store.selectOrCycleBuiltInGroup(.readListen)
        XCTAssertEqual(store.activeMode, .ximalaya)
        store.selectOrCycleBuiltInGroup(.readListen)
        XCTAssertEqual(store.activeMode, .fanqie)

        // Plugin shortcut (⌘7) enters and cycles visible plugins.
        store.selectOrCyclePlugins()
        XCTAssertEqual(store.activeMode, ModeID(rawValue: "dongpian"))
        store.selectOrCyclePlugins()
        XCTAssertEqual(store.activeMode, ModeID(rawValue: "weread"))
    }

    // MARK: - Helpers

    private func makeDefaults() -> UserDefaults {
        let suite = "MobileChromeSeparationTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        return defaults
    }

    private func makeStore(defaults: UserDefaults? = nil) -> AppStore {
        let store = AppStore(repository: MockMediaRepository.shared, defaults: defaults ?? makeDefaults())
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        return store
    }

    private func presentDeck(store: AppStore, size: CGSize) -> (ModeDeckSheetController, UICollectionView, UIWindow) {
        let deck = ModeDeckSheetController(store: store, router: nil)
        let window = UIWindow(frame: CGRect(origin: .zero, size: size))
        window.rootViewController = deck
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(deck)
        let collectionView = allDescendants(ofType: UICollectionView.self, in: deck.view).first!
        return (deck, collectionView, window)
    }

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.25))
        vc.view.layoutIfNeeded()
    }

    private func descendant(withAccessibilityId id: String, in root: UIView) -> UIView? {
        if root.accessibilityIdentifier == id { return root }
        for child in root.subviews {
            if let found = descendant(withAccessibilityId: id, in: child) { return found }
        }
        return nil
    }

    private func allDescendants<T: UIView>(ofType type: T.Type, in root: UIView) -> [T] {
        var result: [T] = []
        if let match = root as? T { result.append(match) }
        for child in root.subviews {
            result.append(contentsOf: allDescendants(ofType: type, in: child))
        }
        return result
    }

    private func allVisibleLabels(in root: UIView) -> [UILabel] {
        guard !root.isHidden, root.alpha > 0.01 else { return [] }
        var labels: [UILabel] = []
        if let label = root as? UILabel, let text = label.text, !text.isEmpty {
            labels.append(label)
        }
        for child in root.subviews {
            labels.append(contentsOf: allVisibleLabels(in: child))
        }
        return labels
    }
}
