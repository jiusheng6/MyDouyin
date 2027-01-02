import UIKit

/// A list on the user's own page, which the core serves as the feed channel `me:<id>`.
struct MineList: Hashable, Sendable {
    let id: String
    let title: String

    var channelId: String { "me:\(id)" }

    /// The lists of `mode`'s own page; none on a platform without one.
    static func lists(of mode: ModeID) -> [MineList] {
        switch mode {
        case .douyin, .tiktok:
            let works = [MineList(id: "posts", title: "作品"), MineList(id: "likes", title: "喜欢"), MineList(id: "collect", title: "收藏")]
            // What Douyin recorded as watched, and the lives watched on this device (#1986).
            return mode == .douyin ? works + [MineList(id: "history", title: "观看历史")] : works
        case .hongguo:
            // As its own app lays them out (#1987). The app's 点赞 is missing: no interface known lists the dramas liked.
            return [
                MineList(id: "history", title: "历史"), MineList(id: "favorites", title: "收藏"), MineList(id: "updates", title: "追更"),
                MineList(id: "reservations", title: "预约"), MineList(id: "producers", title: "出品方"),
            ]
        default:
            return []
        }
    }
}

/// 我的, of the platform being browsed (#2009): the user's own page and lists where the core has one, and elsewhere
/// the login, the platform's channels of the user's own and what was watched on it.
@MainActor
final class MineViewController: UIViewController {
    /// The platforms with a whole page of the user's own, offered whichever is browsed.
    private static let pageModes: [ModeID] = [.douyin, .tiktok, .hongguo]

    private enum Section: Equatable {
        case header
        case channels([ChannelTab])
        case lists([MineList])
        /// 全部, 已看完, 未看完 of a 红果 list.
        case statuses
        case cards([MediaCard])
        case heading(String)
        case note(String)
    }

    private struct ListState {
        var items: [MediaCard] = []
        var cursor = ""
        var hasMore = true
        var loading = false
        var error: String?
    }

    private let store: AppStore
    private let router: AppRouting

    private(set) var mode: ModeID
    private var list: MineList?
    private var profiles: [ModeID: CoreMyProfile] = [:]
    private var profileError: String?
    private var profileTask: Task<Void, Never>?
    private var state = ListState()
    /// Counts the lists asked for, so that an answer to the one before is dropped.
    private var generation = 0
    private var sections: [Section] = []
    private static let statuses = [("", "全部"), ("done", "已看完"), ("unfinished", "未看完")]
    private var status = ""
    /// The records picked while 红果's 历史 is edited; nil outside it.
    private var picked: Set<String>?
    private let searchController = UISearchController(searchResultsController: nil)

    private let modePicker = UISegmentedControl()
    private var collectionView: UICollectionView!

    init(store: AppStore, router: AppRouting) {
        self.store = store
        self.router = router
        self.mode = store.activeMode
        super.init(nibName: nil, bundle: nil)
        list = MineList.lists(of: mode).first
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    /// Shows the platform being browsed, whichever was looked at here last.
    func followActiveMode() {
        show(store.activeMode)
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.canvas
        navigationItem.title = "我的"
        navigationItem.largeTitleDisplayMode = .never
        setupViews()
        searchController.searchResultsUpdater = self
        searchController.obscuresBackgroundDuringPresentation = false
        searchController.searchBar.placeholder = "搜这个列表里的剧名"
        definesPresentationContext = true
        navigationItem.hidesSearchBarWhenScrolling = false
        if #available(iOS 16.0, *) { navigationItem.preferredSearchBarPlacement = .stacked } // not down by the tab bar
        rebuildModePicker()
        rebuild()
        let center = NotificationCenter.default
        center.addObserver(self, selector: #selector(libraryChanged), name: .myDouyinLibraryDidChange, object: store)
        center.addObserver(self, selector: #selector(accountsChanged), name: .myDouyinAuthDidChange, object: store)
        center.addObserver(self, selector: #selector(hongguoChanged), name: .myDouyinHongguoDidSync, object: store)
        center.addObserver(self, selector: #selector(settingsChanged), name: .myDouyinSettingsDidChange, object: store)
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        reload(blank: false)
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        profileTask?.cancel()
        profileTask = nil
    }

    // MARK: - What is shown

    private var signedIn: Bool { store.modeStatuses[mode]?.signedIn == true }

    /// 红果's lists hold what this device watched and followed too, login or not.
    private var showsLists: Bool { list != nil && (signedIn || mode == .hongguo) }

    private var hasStatus: Bool { mode == .hongguo && (list?.id == "history" || list?.id == "favorites") }

    /// The list as the search narrows it; only 红果's, which come whole, have one.
    private var cards: [MediaCard] {
        let query = mode == .hongguo ? (searchController.searchBar.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines) : ""
        return query.isEmpty ? state.items : state.items.filter { $0.title.localizedStandardContains(query) }
    }

    private var modes: [ModeID] {
        [store.activeMode] + Self.pageModes.filter { $0 != store.activeMode && !store.settings.hiddenModes.contains($0) }
    }

    private func show(_ next: ModeID) {
        guard next != mode else { return rebuildModePicker() }
        mode = next
        list = MineList.lists(of: next).first
        status = ""
        searchController.isActive = false
        guard isViewLoaded else { return }
        rebuildModePicker()
        if view.window != nil { reload(blank: true) } else { clearList(); rebuild() }
    }

    private func rebuildModePicker() {
        guard isViewLoaded else { return }
        let modes = modes
        modePicker.removeAllSegments()
        for (i, mode) in modes.enumerated() {
            modePicker.insertSegment(withTitle: mode.shortLabel, at: i, animated: false)
        }
        modePicker.selectedSegmentIndex = modes.firstIndex(of: mode) ?? 0
    }

    private func clearList() {
        generation += 1
        state = ListState()
        picked = nil
        profileError = nil
    }

    /// Reads the page again; `blank` drops what is shown first, as it is another list's.
    private func reload(blank: Bool) {
        if blank { clearList() }
        if list == nil {
            loadPlatform()
        } else if showsLists {
            if signedIn { loadProfile() }
            loadList(from: "")
            if list?.id == "updates" { store.checkHongguoUpdatesQuietly() }
        }
        rebuild()
    }

    private func loadPlatform() {
        Task { [weak self, store, mode] in
            if store.channels(for: mode).isEmpty { _ = try? await store.loadChannels(for: mode) }
            self?.rebuild()
            await store.refreshHistory()
            self?.collectionView.refreshControl?.endRefreshing()
        }
    }

    private func loadProfile() {
        profileTask?.cancel()
        profileTask = Task { [weak self, store, mode] in
            do {
                let profile = try await store.client().me(mode: mode)
                guard !Task.isCancelled else { return }
                self?.profiles[mode] = profile
                self?.profileError = nil
            } catch {
                guard !Task.isCancelled, self?.mode == mode else { return }
                self?.profileError = PlaybackEngine.message(for: error)
            }
            self?.rebuild()
        }
    }

    private func loadList(from cursor: String) {
        guard let list, cursor.isEmpty || !state.loading else { return }
        if cursor.isEmpty { generation += 1 }
        state.loading = true
        state.error = nil
        Task { [weak self, store, mode, generation, filter = hasStatus && !status.isEmpty ? ["status": status] : [:]] in
            let result: Result<PagedFeedResult, any Error>
            do {
                result = .success(try await store.media().feed(mode: mode, channelId: list.channelId, cursor: cursor, filter: filter))
            } catch {
                result = .failure(error)
            }
            guard let self, self.generation == generation else { return }
            self.state.loading = false
            switch result {
            case .success(let page):
                var seen = Set(cursor.isEmpty ? [] : self.state.items.map(\.id))
                let fresh = page.snapshot.gridItems.filter { seen.insert($0.id).inserted }
                self.state.items = cursor.isEmpty ? fresh : self.state.items + fresh
                self.state.cursor = page.nextCursor
                self.state.hasMore = page.hasMore && !page.nextCursor.isEmpty
            case .failure(let error):
                self.state.error = PlaybackEngine.message(for: error)
            }
            self.collectionView.refreshControl?.endRefreshing()
            self.rebuild()
        }
    }

    private func rebuild() {
        guard isViewLoaded else { return }
        var built: [Section] = [.header]
        if list == nil {
            let own = Self.personalChannels(of: mode, in: store.channels(for: mode))
            if !own.isEmpty { built.append(.channels(own)) }
            built.append(.heading("观看历史"))
            let watched = store.watchHistory.filter { $0.source == mode }
            built.append(watched.isEmpty ? .note("还没有这个平台的观看记录") : .cards(watched))
        } else if showsLists {
            built.append(.lists(MineList.lists(of: mode)))
            if hasStatus { built.append(.statuses) }
            let cards = cards
            if !cards.isEmpty { built.append(.cards(cards)) }
            if let error = state.error {
                built.append(.note(error))
            } else if cards.isEmpty {
                built.append(.note(state.loading ? "加载中…" : state.items.isEmpty ? "这里还没有内容" : "没有叫这个名字的剧"))
            }
        }
        sections = built
        navigationItem.searchController = mode == .hongguo ? searchController : nil
        updateEditItems()
        collectionView.reloadData()
    }

    /// Those of a platform's tabs that hold what is the viewer's own: 收藏, 追剧, 书架, 订阅, 关注, 片源.
    static func personalChannels(of mode: ModeID, in tabs: [ChannelTab]) -> [ChannelTab] {
        let own: Set<String> = ["mine", "subs", "shelf", "recent", "track", "history", "follow", "following", "favorites"]
        return tabs.filter { own.contains($0.id) || ($0.kind == .sources && $0.id == "sources") || (mode == .youtube && $0.id == "library") || (mode == .live && $0.id == "live") }
    }

    // MARK: - Actions

    @objc private func pickMode() {
        let modes = modes
        guard modes.indices.contains(modePicker.selectedSegmentIndex) else { return }
        show(modes[modePicker.selectedSegmentIndex])
    }

    private func pick(_ next: MineList) {
        guard next != list else { return }
        list = next
        status = ""
        clearList()
        loadList(from: "")
        if next.id == "updates" { store.checkHongguoUpdatesQuietly() }
        rebuild()
    }

    private func pickStatus(_ index: Int) {
        status = Self.statuses[index].0
        clearList()
        loadList(from: "")
        rebuild()
    }

    // MARK: - Editing 红果's lists

    private func updateEditItems() {
        guard mode == .hongguo, list?.id == "history", !state.items.isEmpty else { return navigationItem.rightBarButtonItems = nil }
        let edit = UIBarButtonItem(title: picked == nil ? "编辑" : "完成", primaryAction: UIAction(title: picked == nil ? "编辑" : "完成") { [weak self] _ in
            guard let self else { return }
            self.picked = self.picked == nil ? [] : nil
            self.rebuild()
        })
        guard let picked, !picked.isEmpty else { return navigationItem.rightBarButtonItems = [edit] }
        let delete = UIBarButtonItem(title: nil, primaryAction: UIAction(title: "删除 \(picked.count)") { [weak self] _ in self?.deletePicked() })
        delete.tintColor = Theme.danger
        navigationItem.rightBarButtonItems = [edit, delete]
    }

    private func deletePicked() {
        let gone = state.items.filter { picked?.contains($0.id) == true }
        picked = nil
        delete(gone)
    }

    private func delete(_ records: [MediaCard]) {
        Task { [weak self, store] in
            do {
                for record in records {
                    try await store.deleteHistory(record)
                    self?.state.items.removeAll { $0.id == record.id }
                }
                ToastPresenter.show("已删除 \(records.count) 条观看记录", in: self)
            } catch {
                ToastPresenter.show("删除失败：\(PlaybackEngine.message(for: error))", in: self)
            }
            self?.rebuild()
        }
    }

    private func cancelReservation(_ card: MediaCard) {
        Task { [weak self, store] in
            do {
                try await store.client().deleteHongguoReservation(
                    itemId: card.extra["subscribeItemId"]?.stringValue ?? card.id, seriesId: card.id, online: card.extra["reservationOnline"]?.boolValue == true
                )
                self?.state.items.removeAll { $0.id == card.id }
                self?.rebuild()
                ToastPresenter.show("已取消预约「\(card.title)」", in: self)
            } catch {
                ToastPresenter.show("取消预约失败：\(PlaybackEngine.message(for: error))", in: self)
            }
        }
    }

    @objc private func pulled() {
        reload(blank: false)
        if list != nil, !showsLists { collectionView.refreshControl?.endRefreshing() }
    }

    @objc private func libraryChanged() {
        if list == nil { rebuild() }
    }

    /// What is new of the dramas followed, or the account's history, has come.
    @objc private func hongguoChanged() {
        if mode == .hongguo, picked == nil, view.window != nil { loadList(from: "") }
    }

    @objc private func accountsChanged() {
        profiles.removeAll()
        if view.window != nil { reload(blank: true) } else { clearList(); rebuild() }
    }

    @objc private func settingsChanged() {
        rebuildModePicker()
        rebuild()
    }

    private func openAccount() {
        router.openAccounts(highlighting: mode, from: self)
    }

    /// 获赞 is a total with no list behind it; 关注 and 粉丝 list the accounts.
    private func openStat(_ title: String) {
        guard let profile = profiles[mode] else { return }
        if title == "获赞" {
            let alert = UIAlertController(title: "「\(profile.name)」共获得 \(MineHeaderCell.short(profile.likes)) 个赞", message: nil, preferredStyle: .alert)
            alert.addAction(UIAlertAction(title: "知道了", style: .default))
            return present(alert, animated: true)
        }
        let list = MineList(id: title == "关注" ? "following" : "followers", title: title)
        let page = MinePeopleViewController(mode: mode, list: list, store: store, router: router)
        page.hidesBottomBarWhenPushed = true
        navigationController?.pushViewController(page, animated: true)
    }

    private func open(_ channel: ChannelTab) {
        store.selectChannel(channel.id, for: mode)
        router.switchToTab(.discover)
    }

    // MARK: - Views

    private func setupViews() {
        modePicker.addTarget(self, action: #selector(pickMode), for: .valueChanged)
        let layout = UICollectionViewCompositionalLayout { [weak self] index, environment in
            guard let self, self.sections.indices.contains(index) else { return Self.rows(top: 0) }
            return self.layout(of: self.sections[index], width: environment.container.effectiveContentSize.width)
        }
        collectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        collectionView.backgroundColor = Theme.canvas
        collectionView.alwaysBounceVertical = true
        collectionView.dataSource = self
        collectionView.delegate = self
        let refresh = UIRefreshControl()
        refresh.addTarget(self, action: #selector(pulled), for: .valueChanged)
        collectionView.refreshControl = refresh
        for cell in [MineHeaderCell.self, MineRowCell.self, MineSegmentCell.self, MineHeadingCell.self, MineNoteCell.self, ShortVideoCardCell.self,
                     DramaPosterCardCell.self, LandscapeVideoCardCell.self, BookListRowCell.self, AudioRowCell.self] as [UICollectionViewCell.Type] {
            collectionView.register(cell, forCellWithReuseIdentifier: String(describing: cell))
        }
        for subview in [modePicker, collectionView!] {
            subview.translatesAutoresizingMaskIntoConstraints = false
            view.addSubview(subview)
        }
        NSLayoutConstraint.activate([
            modePicker.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: Theme.Space.sm),
            modePicker.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: Theme.Space.lg),
            modePicker.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -Theme.Space.lg),
            collectionView.topAnchor.constraint(equalTo: modePicker.bottomAnchor, constant: Theme.Space.sm),
            collectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            collectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            collectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private enum CardStyle { case short, poster, landscape, book, audio }

    private var cardStyle: CardStyle {
        if mode.isReaderMode { return .book }
        if mode.isAudioMode { return .audio }
        if mode.isComicMode { return .poster }
        switch mode.content {
        case .shortVideo: return .short
        case .drama: return .poster
        default: return .landscape
        }
    }

    private static func rows(top: CGFloat, height: CGFloat = 52, spacing: CGFloat = 0) -> NSCollectionLayoutSection {
        let size = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1), heightDimension: .estimated(height))
        let section = NSCollectionLayoutSection(group: .vertical(layoutSize: size, subitems: [NSCollectionLayoutItem(layoutSize: size)]))
        section.interGroupSpacing = spacing
        section.contentInsets = NSDirectionalEdgeInsets(top: top, leading: Theme.Space.lg, bottom: Theme.Space.sm, trailing: Theme.Space.lg)
        return section
    }

    private func layout(of section: Section, width: CGFloat) -> NSCollectionLayoutSection {
        guard case .cards = section else { return Self.rows(top: Theme.Space.xs, height: section == .header ? 140 : 52) }
        let columns: Int
        let height: CGFloat
        switch cardStyle {
        case .short, .poster: (columns, height) = (width >= 960 ? 5 : width >= 600 ? 4 : 3, 216)
        case .landscape: (columns, height) = (width >= 960 ? 3 : 2, 180)
        case .book, .audio: return Self.rows(top: Theme.Space.sm, height: 110, spacing: 10)
        }
        let item = NSCollectionLayoutItem(layoutSize: NSCollectionLayoutSize(widthDimension: .fractionalWidth(1 / CGFloat(columns)), heightDimension: .estimated(height)))
        let size = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1), heightDimension: .estimated(height))
        let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: size, repeatingSubitem: item, count: columns)
        group.interItemSpacing = .fixed(10)
        let grid = NSCollectionLayoutSection(group: group)
        grid.interGroupSpacing = Theme.Space.lg
        grid.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.sm, leading: Theme.Space.lg, bottom: Theme.Space.xl, trailing: Theme.Space.lg)
        return grid
    }

    private func configure(_ header: MineHeaderCell) {
        let status = store.modeStatuses[mode]
        let account = mode.supportsAccount ? (signedIn ? "账号管理" : "登录") : nil
        if mode == .hongguo {
            let profile = signedIn ? profiles[mode] : nil
            let name = [profile?.name, status?.accountName].compactMap { $0 }.first { !$0.isEmpty } ?? "红果账号"
            header.configure(
                name: name, detail: signedIn ? "已登录" : "登录后同步红果 App 的历史、收藏和预约", bio: "", icon: nil,
                avatar: profile.flatMap { URL(string: $0.avatar) }, accent: Theme.accent(for: mode), account: account
            )
            header.onAccount = { [weak self] in self?.openAccount() }
            return
        }
        guard list != nil, signedIn else {
            let name = status?.accountName ?? ""
            let note = signedIn ? "已登录" : mode.supportsAccount ? "未登录，登录后同步这个平台的收藏和记录" : "这个平台不需要登录"
            header.configure(name: name.isEmpty ? mode.label : name, detail: note, bio: "", icon: mode, avatar: nil, accent: Theme.accent(for: mode), account: account)
            header.onAccount = { [weak self] in self?.openAccount() }
            return
        }
        let profile = profiles[mode]
        var detail = profileError ?? "加载中…"
        if let profile {
            detail = (mode == .douyin ? "抖音号：" : "@") + profile.handle
            if !profile.place.isEmpty { detail += " · IP：\(profile.place)" }
        }
        header.configure(
            name: profile?.name ?? status?.accountName ?? mode.label, detail: detail, bio: profile?.signature ?? "", icon: nil,
            avatar: profile.flatMap { URL(string: $0.avatar) }, accent: Theme.accent(for: mode), account: account,
            stats: profile.map { [($0.likes, "获赞"), ($0.following, "关注"), ($0.followers, "粉丝")] } ?? []
        )
        header.onStat = { [weak self] in self?.openStat($0) }
        header.onAccount = { [weak self] in self?.openAccount() }
    }
}

extension MineViewController: UICollectionViewDataSource, UICollectionViewDelegate {
    func numberOfSections(in collectionView: UICollectionView) -> Int { sections.count }

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        switch sections[section] {
        case .channels(let tabs): return tabs.count
        case .cards(let cards): return cards.count
        case .header, .lists, .statuses, .heading, .note: return 1
        }
    }

    private func dequeue<Cell: UICollectionViewCell>(_ type: Cell.Type, at indexPath: IndexPath) -> Cell {
        collectionView.dequeueReusableCell(withReuseIdentifier: String(describing: type), for: indexPath) as! Cell
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        switch sections[indexPath.section] {
        case .header:
            let cell = dequeue(MineHeaderCell.self, at: indexPath)
            configure(cell)
            return cell
        case .channels(let tabs):
            let cell = dequeue(MineRowCell.self, at: indexPath)
            let title = tabs[indexPath.item].title
            cell.configure(title: title == "我的" ? "收藏与记录" : title) // as B 站 calls it, on a page of that name
            return cell
        case .lists(let lists):
            let cell = dequeue(MineSegmentCell.self, at: indexPath)
            cell.configure(titles: lists.map(\.title), selected: lists.firstIndex { $0 == list } ?? 0) { [weak self] in self?.pick(lists[$0]) }
            return cell
        case .statuses:
            let cell = dequeue(MineSegmentCell.self, at: indexPath)
            cell.configure(titles: Self.statuses.map(\.1), selected: Self.statuses.firstIndex { $0.0 == status } ?? 0) { [weak self] in self?.pickStatus($0) }
            return cell
        case .heading(let text):
            let cell = dequeue(MineHeadingCell.self, at: indexPath)
            cell.label.text = text
            return cell
        case .note(let text):
            let cell = dequeue(MineNoteCell.self, at: indexPath)
            cell.label.text = text
            return cell
        case .cards(let cards):
            let card = cards[indexPath.item]
            switch cardStyle {
            case .short:
                let cell = dequeue(ShortVideoCardCell.self, at: indexPath)
                cell.configure(with: card)
                return cell
            case .poster:
                let cell = dequeue(DramaPosterCardCell.self, at: indexPath)
                cell.configure(with: card, aspectOverride: card.source == .hongguo ? .portrait : .poster)
                cell.markPicked(picked.map { $0.contains(card.id) })
                return cell
            case .landscape:
                let cell = dequeue(LandscapeVideoCardCell.self, at: indexPath)
                cell.configure(with: card)
                return cell
            case .book:
                let cell = dequeue(BookListRowCell.self, at: indexPath)
                cell.configure(with: card)
                return cell
            case .audio:
                let cell = dequeue(AudioRowCell.self, at: indexPath)
                cell.configure(with: card)
                return cell
            }
        }
    }

    func collectionView(_ collectionView: UICollectionView, willDisplay cell: UICollectionViewCell, forItemAt indexPath: IndexPath) {
        guard list != nil, case .cards(let cards) = sections[indexPath.section], indexPath.item >= cards.count - 6, state.hasMore, state.error == nil else { return }
        loadList(from: state.cursor)
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        switch sections[indexPath.section] {
        case .channels(let tabs): open(tabs[indexPath.item])
        case .cards(let cards):
            let card = cards[indexPath.item]
            guard let picks = picked else { return router.openCard(card, playlist: cards, from: self) }
            picked = picks.symmetricDifference([card.id])
            updateEditItems()
            (collectionView.cellForItem(at: indexPath) as? DramaPosterCardCell)?.markPicked(!picks.contains(card.id))
        case .note: reload(blank: false)
        case .header, .lists, .statuses, .heading: break
        }
    }

    func collectionView(_ collectionView: UICollectionView, contextMenuConfigurationForItemAt indexPath: IndexPath, point: CGPoint) -> UIContextMenuConfiguration? {
        guard case .cards(let cards) = sections[indexPath.section], picked == nil else { return nil }
        let card = cards[indexPath.item]
        var plays = false
        if case .player = card.destination { plays = true }
        guard plays || card.destination == .upcoming else { return nil }
        let isHistory = list == nil || mode == .hongguo && list?.id == "history"
        let isReservation = mode == .hongguo && list?.id == "reservations"
        return UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self, plays] _ in
            var actions: [UIAction] = []
            if plays {
                actions.append(UIAction(title: "查看详情", image: UIImage(systemName: "info.circle")) { _ in
                    guard let self else { return }
                    self.router.openDetail(for: card, from: self)
                })
            }
            if isHistory {
                actions.append(UIAction(title: "删除观看记录", image: UIImage(systemName: "trash"), attributes: .destructive) { _ in self?.delete([card]) })
            }
            if isReservation {
                actions.append(UIAction(title: "取消预约", image: UIImage(systemName: "bell.slash"), attributes: .destructive) { _ in self?.cancelReservation(card) })
            }
            return UIMenu(children: actions)
        }
    }
}

extension MineViewController: UISearchResultsUpdating {
    func updateSearchResults(for searchController: UISearchController) {
        if mode == .hongguo { rebuild() }
    }
}

private extension DramaPosterCardCell {
    /// A check over the poster while records are picked; nil outside that.
    func markPicked(_ on: Bool?) {
        let tag = 1987
        contentView.viewWithTag(tag)?.removeFromSuperview()
        guard let on else { return }
        let config = UIImage.SymbolConfiguration(pointSize: 20, weight: .semibold)
            .applying(UIImage.SymbolConfiguration(paletteColors: on ? [.white, Theme.accent(for: .hongguo)] : [UIColor(white: 0, alpha: 0.4)]))
        let mark = UIImageView(image: UIImage(systemName: on ? "checkmark.circle.fill" : "circle.fill", withConfiguration: config))
        mark.tag = tag
        mark.frame = CGRect(x: 6, y: 6, width: 26, height: 26)
        contentView.addSubview(mark)
        accessibilityTraits = on ? [.button, .selected] : .button
    }
}
