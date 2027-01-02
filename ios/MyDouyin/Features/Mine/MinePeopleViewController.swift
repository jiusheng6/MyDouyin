import UIKit

/// 关注 or 粉丝 of 我的 (#1986): a tap goes into the room of someone on air, and to the page of anyone else.
@MainActor
final class MinePeopleViewController: UIViewController {
    private let mode: ModeID
    private let list: MineList
    private let store: AppStore
    private let router: AppRouting

    private var people: [MediaCard] = []
    private var cursor = ""
    private var hasMore = true
    private var loading = false

    private var collectionView: UICollectionView!
    private let noteLabel = UILabel()

    init(mode: ModeID, list: MineList, store: AppStore, router: AppRouting) {
        self.mode = mode
        self.list = list
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        title = list.title
        view.backgroundColor = Theme.canvas
        let size = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1), heightDimension: .estimated(76))
        let section = NSCollectionLayoutSection(group: .vertical(layoutSize: size, subitems: [NSCollectionLayoutItem(layoutSize: size)]))
        section.contentInsets = NSDirectionalEdgeInsets(top: Theme.Space.md, leading: Theme.Space.lg, bottom: Theme.Space.xl, trailing: Theme.Space.lg)
        collectionView = UICollectionView(frame: view.bounds, collectionViewLayout: UICollectionViewCompositionalLayout(section: section))
        collectionView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        collectionView.backgroundColor = Theme.canvas
        collectionView.alwaysBounceVertical = true
        collectionView.register(SearchUserRowCell.self, forCellWithReuseIdentifier: SearchUserRowCell.reuseId)
        collectionView.dataSource = self
        collectionView.delegate = self
        let refresh = UIRefreshControl()
        refresh.addAction(UIAction { [weak self] _ in self?.load(from: "") }, for: .valueChanged)
        collectionView.refreshControl = refresh
        view.addSubview(collectionView)

        noteLabel.font = Theme.Font.body()
        noteLabel.textColor = Theme.textTertiary
        noteLabel.textAlignment = .center
        noteLabel.numberOfLines = 0
        collectionView.backgroundView = noteLabel
        load(from: "")
    }

    private func load(from cursor: String) {
        guard !loading else { return }
        loading = true
        if people.isEmpty { noteLabel.text = "加载中…" }
        Task { [weak self, store, mode, list] in
            do {
                let page = try await store.media().feed(mode: mode, channelId: list.channelId, cursor: cursor, filter: [:])
                self?.show(page, first: cursor.isEmpty)
            } catch {
                self?.show(error)
            }
        }
    }

    private func show(_ page: PagedFeedResult, first: Bool) {
        finish()
        var seen = Set(first ? [] : people.map(\.id))
        let fresh = page.snapshot.gridItems.filter { seen.insert($0.id).inserted }
        people = first ? fresh : people + fresh
        cursor = page.nextCursor
        hasMore = page.hasMore && !page.nextCursor.isEmpty
        noteLabel.text = people.isEmpty ? (list.id == "following" ? "还没有关注任何人" : "还没有粉丝") : nil
        collectionView.reloadData()
    }

    private func show(_ error: any Error) {
        finish()
        let message = PlaybackEngine.message(for: error)
        if people.isEmpty {
            noteLabel.text = message + "\n下拉重试"
        } else {
            hasMore = false
            ToastPresenter.show(message, in: self)
        }
    }

    private func finish() {
        loading = false
        collectionView.refreshControl?.endRefreshing()
    }

    private func open(_ person: MediaCard) {
        guard let room = person.extra["liveId"]?.stringValue, !room.isEmpty, let repository = store.coreRepository else {
            return router.openCreator(of: person, from: self)
        }
        let live = repository.card(CoreMediaCard(
            source: person.source, id: room, title: "\(person.title)的直播", author: person.title, authorId: person.authorId,
            cover: person.coverURL?.absoluteString ?? "", isLive: true
        ))
        router.openCard(live, playlist: [live], from: self)
    }
}

extension MinePeopleViewController: UICollectionViewDataSource, UICollectionViewDelegate {
    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int { people.count }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        let cell = collectionView.dequeueReusableCell(withReuseIdentifier: SearchUserRowCell.reuseId, for: indexPath) as! SearchUserRowCell
        cell.configure(
            card: people[indexPath.item], followed: false, canFollow: false, isFollowLoading: false, accent: Theme.accent(for: mode),
            isFirst: indexPath.item == 0, isLast: indexPath.item == people.count - 1
        ) {}
        return cell
    }

    func collectionView(_ collectionView: UICollectionView, willDisplay cell: UICollectionViewCell, forItemAt indexPath: IndexPath) {
        if hasMore, indexPath.item >= people.count - 5 { load(from: cursor) }
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        open(people[indexPath.item])
    }

    func collectionView(_ collectionView: UICollectionView, contextMenuConfigurationForItemAt indexPath: IndexPath, point: CGPoint) -> UIContextMenuConfiguration? {
        let person = people[indexPath.item]
        return UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
            UIMenu(children: [UIAction(title: "进入主页", image: UIImage(systemName: "person")) { _ in
                guard let self else { return }
                self.router.openCreator(of: person, from: self)
            }])
        }
    }
}
