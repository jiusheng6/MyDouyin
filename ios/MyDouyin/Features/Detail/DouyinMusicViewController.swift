import UIKit

/// 同音乐作品 (#1886, #2019): the posts that use a video's music, 热门 or 最新, with a search of their own, and under
/// them more of the kind of video the page was opened from.
@MainActor
final class DouyinMusicViewController: UIViewController {
    private enum Section: Int, CaseIterable { case music, works, related }

    private let video: MediaCard
    private let store: AppStore
    private let router: AppRouting

    private var works = MusicList()
    private var related = MusicList()
    private var newest = false
    private var query = ""

    private let header = MusicHeaderView()
    private var collectionView: UICollectionView!

    init(video: MediaCard, store: AppStore, router: AppRouting) {
        self.video = video
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        works.task?.cancel()
        related.task?.cancel()
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        title = "同音乐作品"
        navigationItem.largeTitleDisplayMode = .never
        view.backgroundColor = Theme.canvas
        if navigationController?.viewControllers.first === self {
            navigationItem.leftBarButtonItem = UIBarButtonItem(
                image: UIImage(systemName: "xmark"), primaryAction: UIAction { [weak self] _ in self?.dismiss(animated: true) }
            )
            navigationItem.leftBarButtonItem?.accessibilityLabel = "关闭"
        }

        collectionView = UICollectionView(frame: view.bounds, collectionViewLayout: makeLayout())
        collectionView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        collectionView.backgroundColor = Theme.canvas
        collectionView.alwaysBounceVertical = true
        collectionView.keyboardDismissMode = .onDrag
        collectionView.register(UICollectionViewCell.self, forCellWithReuseIdentifier: "music")
        collectionView.register(DouyinCreatorWorkCell.self, forCellWithReuseIdentifier: DouyinCreatorWorkCell.reuseId)
        collectionView.register(
            MusicNoteView.self, forSupplementaryViewOfKind: UICollectionView.elementKindSectionFooter, withReuseIdentifier: MusicNoteView.reuseId
        )
        collectionView.dataSource = self
        collectionView.delegate = self
        view.addSubview(collectionView)

        header.show(title: video.extra["musicTitle"]?.stringValue ?? "", author: "", users: "", cover: nil)
        header.onSort = { [weak self] newest in
            self?.newest = newest
            self?.reload()
        }
        header.onSearch = { [weak self] query in
            guard let self, self.query != query else { return }
            self.query = query
            self.reload()
        }
        reload()
    }

    // MARK: - Loading

    private func reload() {
        works.task?.cancel()
        works = MusicList()
        loadWorks()
    }

    private func loadWorks() {
        var filter: [String: String] = [:]
        if newest { filter["sort"] = "new" }
        if !query.isEmpty { filter["q"] = query }
        load(\.works, channel: "music:\(video.musicId)", filter: filter)
    }

    private func loadRelated() {
        load(\.related, channel: "related:\(video.id)", filter: [:])
    }

    private func load(_ list: ReferenceWritableKeyPath<DouyinMusicViewController, MusicList>, channel: String, filter: [String: String]) {
        guard self[keyPath: list].task == nil, self[keyPath: list].hasMore else { return }
        self[keyPath: list].error = nil
        let cursor = self[keyPath: list].cursor
        self[keyPath: list].task = Task { [weak self, store] in
            let result: Result<PagedFeedResult, any Error>
            do {
                result = .success(try await store.media().feed(mode: .douyin, channelId: channel, cursor: cursor, filter: filter))
            } catch {
                result = .failure(error)
            }
            guard !Task.isCancelled, let self else { return }
            self[keyPath: list].take(result)
            if case .success(let page) = result, let music = page.snapshot.hero {
                let users = music.extra["users"]?.intValue ?? 0
                self.header.show(
                    title: music.title, author: music.author, users: users > 0 ? "\(MediaFormat.compactCount(users))人使用" : "", cover: music.coverURL
                )
            }
            self.collectionView.reloadData()
            self.loadOn()
        }
        collectionView.reloadData()
    }

    /// A page of a search may hold nothing yet, and the music's last post is where more of the kind begins.
    private func loadOn() {
        guard works.error == nil else { return }
        if works.hasMore {
            if works.cards.count < 6 { loadWorks() }
        } else if showsRelated, related.cards.isEmpty, related.error == nil {
            loadRelated()
        }
    }

    private var showsRelated: Bool { !works.hasMore && query.isEmpty }

    private var relatedCards: [MediaCard] {
        guard showsRelated else { return [] }
        let above = Set(works.cards.map(\.id))
        return related.cards.filter { !above.contains($0.id) }
    }

    private func cards(in section: Int) -> [MediaCard] {
        section == Section.works.rawValue ? works.cards : relatedCards
    }

    /// What stands under the music's posts: how the read goes, or the title of what follows.
    private var note: (text: String, retry: (() -> Void)?) {
        if let error = works.error { return ("\(error)，点击重试", { [weak self] in self?.loadWorks() }) }
        if works.hasMore {
            if !query.isEmpty { return ("正在这首音乐的作品里找…", nil) }
            return (newest ? "正在按发布时间整理…" : "加载中…", nil)
        }
        if !query.isEmpty { return (works.cards.isEmpty ? "没有找到「\(query)」的同音乐作品" : "没有更多作品了", nil) }
        if related.error != nil { return ("推荐没有加载出来，点击重试", { [weak self] in self?.loadRelated() }) }
        if relatedCards.isEmpty { return (related.hasMore ? "加载中…" : "没有更多作品了", nil) }
        return ("—  同类型推荐  —", nil)
    }

    private func makeLayout() -> UICollectionViewLayout {
        UICollectionViewCompositionalLayout { section, environment in
            if section == Section.music.rawValue {
                let size = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1), heightDimension: .estimated(150))
                return NSCollectionLayoutSection(group: .vertical(layoutSize: size, subitems: [NSCollectionLayoutItem(layoutSize: size)]))
            }
            let width = environment.container.effectiveContentSize.width
            let columns = width > 680 ? 4 : 3
            let gap: CGFloat = 1.5
            let side = floor((width - gap * CGFloat(columns - 1)) / CGFloat(columns))
            let item = NSCollectionLayoutItem(layoutSize: .init(widthDimension: .absolute(side), heightDimension: .absolute(floor(side * 4 / 3))))
            let group = NSCollectionLayoutGroup.horizontal(
                layoutSize: .init(widthDimension: .fractionalWidth(1), heightDimension: .absolute(floor(side * 4 / 3))),
                subitems: Array(repeating: item, count: columns)
            )
            group.interItemSpacing = .fixed(gap)
            let grid = NSCollectionLayoutSection(group: group)
            grid.interGroupSpacing = gap
            if section == Section.works.rawValue {
                grid.boundarySupplementaryItems = [NSCollectionLayoutBoundarySupplementaryItem(
                    layoutSize: .init(widthDimension: .fractionalWidth(1), heightDimension: .absolute(52)),
                    elementKind: UICollectionView.elementKindSectionFooter, alignment: .bottom
                )]
            }
            return grid
        }
    }
}

extension DouyinMusicViewController: UICollectionViewDataSource, UICollectionViewDelegate {
    func numberOfSections(in collectionView: UICollectionView) -> Int { Section.allCases.count }

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        section == Section.music.rawValue ? 1 : cards(in: section).count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        if indexPath.section == Section.music.rawValue {
            // One view for the page's life, so that a reload leaves the keyboard and what is typed alone.
            let cell = collectionView.dequeueReusableCell(withReuseIdentifier: "music", for: indexPath)
            if header.superview !== cell.contentView {
                header.translatesAutoresizingMaskIntoConstraints = false
                cell.contentView.addSubview(header)
                NSLayoutConstraint.activate([
                    header.topAnchor.constraint(equalTo: cell.contentView.topAnchor),
                    header.leadingAnchor.constraint(equalTo: cell.contentView.leadingAnchor),
                    header.trailingAnchor.constraint(equalTo: cell.contentView.trailingAnchor),
                    header.bottomAnchor.constraint(equalTo: cell.contentView.bottomAnchor),
                ])
            }
            return cell
        }
        let cell = collectionView.dequeueReusableCell(withReuseIdentifier: DouyinCreatorWorkCell.reuseId, for: indexPath) as! DouyinCreatorWorkCell
        let card = cards(in: indexPath.section)[indexPath.item]
        cell.configure(card: card, playing: false)
        cell.isAccessibilityElement = true
        cell.accessibilityLabel = card.title
        cell.accessibilityTraits = .button
        return cell
    }

    func collectionView(
        _ collectionView: UICollectionView, viewForSupplementaryElementOfKind kind: String, at indexPath: IndexPath
    ) -> UICollectionReusableView {
        let view = collectionView.dequeueReusableSupplementaryView(ofKind: kind, withReuseIdentifier: MusicNoteView.reuseId, for: indexPath) as! MusicNoteView
        view.show(note.text, onTap: note.retry)
        return view
    }

    func collectionView(_ collectionView: UICollectionView, willDisplay cell: UICollectionViewCell, forItemAt indexPath: IndexPath) {
        guard indexPath.section != Section.music.rawValue, indexPath.item >= cards(in: indexPath.section).count - 6 else { return }
        // Not within the layout pass that shows the cell: a load redraws the list.
        Task { [weak self] in
            guard let self else { return }
            if indexPath.section == Section.works.rawValue {
                if self.works.error == nil { self.loadWorks() }
            } else if self.related.error == nil {
                self.loadRelated()
            }
        }
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        guard indexPath.section != Section.music.rawValue else { return }
        let list = cards(in: indexPath.section)
        guard list.indices.contains(indexPath.item) else { return }
        router.openCard(list[indexPath.item], playlist: list, from: self)
    }
}

/// A list read page by page.
private struct MusicList {
    var cards: [MediaCard] = []
    var cursor = ""
    var hasMore = true
    var error: String?
    var task: Task<Void, Never>?

    @MainActor
    mutating func take(_ result: Result<PagedFeedResult, any Error>) {
        task = nil
        switch result {
        case .success(let page):
            var seen = Set(cards.map(\.id))
            cards += page.snapshot.gridItems.filter { seen.insert($0.id).inserted }
            cursor = page.nextCursor
            hasMore = page.hasMore && !page.nextCursor.isEmpty
        case .failure(let failure):
            error = PlaybackEngine.message(for: failure)
        }
    }
}

/// The music's cover, title, author and how many use it, over 热门 / 最新 and the search.
@MainActor
private final class MusicHeaderView: UIView, UITextFieldDelegate {
    var onSort: ((Bool) -> Void)?
    var onSearch: ((String) -> Void)?

    private let cover = MediaArtworkView()
    private let titleLabel = UILabel()
    private let authorLabel = UILabel()
    private let usersLabel = UILabel()
    private let sort = UISegmentedControl(items: ["热门", "最新"])
    private let field = UISearchTextField()

    init() {
        super.init(frame: .zero)
        cover.applyContinuousCorners(12)
        titleLabel.font = .systemFont(ofSize: 17, weight: .semibold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.numberOfLines = 2
        authorLabel.font = Theme.Font.body()
        authorLabel.textColor = Theme.textSecondary
        usersLabel.font = Theme.Font.meta()
        usersLabel.textColor = Theme.textSecondary
        let texts = UIStackView(arrangedSubviews: [titleLabel, authorLabel, usersLabel])
        texts.axis = .vertical
        texts.spacing = 5
        let music = UIStackView(arrangedSubviews: [cover, texts])
        music.alignment = .center
        music.spacing = 14

        sort.selectedSegmentIndex = 0
        sort.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.onSort?(self.sort.selectedSegmentIndex == 1)
        }, for: .valueChanged)
        field.placeholder = "文案、作者、抖音号或 ID"
        field.font = .systemFont(ofSize: 14)
        field.returnKeyType = .search
        field.autocapitalizationType = .none
        field.autocorrectionType = .no
        field.accessibilityIdentifier = "douyinMusic.search"
        field.delegate = self
        let tools = UIStackView(arrangedSubviews: [sort, field])
        tools.spacing = 12

        let stack = UIStackView(arrangedSubviews: [music, tools])
        stack.axis = .vertical
        stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)
        NSLayoutConstraint.activate([
            cover.widthAnchor.constraint(equalToConstant: 84),
            cover.heightAnchor.constraint(equalToConstant: 84),
            sort.widthAnchor.constraint(equalToConstant: 112),
            field.heightAnchor.constraint(equalToConstant: 32),
            stack.topAnchor.constraint(equalTo: topAnchor, constant: 10),
            stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: Theme.Space.lg),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -Theme.Space.lg),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -12),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func show(title: String, author: String, users: String, cover url: URL?) {
        titleLabel.text = title.isEmpty ? "同音乐作品" : "♫ \(title)"
        authorLabel.text = author
        authorLabel.isHidden = author.isEmpty
        usersLabel.text = users
        usersLabel.isHidden = users.isEmpty
        cover.configure(
            mood: CoreMediaRepository.mood(seed: "douyin/music/" + title), monogram: CoreMediaRepository.monogram(title),
            showBottomScrim: false, coverURL: url
        )
    }

    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        textField.resignFirstResponder()
        onSearch?((textField.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines))
        return true
    }

    func textFieldShouldClear(_ textField: UITextField) -> Bool {
        onSearch?("")
        return true
    }
}

@MainActor
private final class MusicNoteView: UICollectionReusableView {
    static let reuseId = "MusicNoteView"

    private let button = UIButton(type: .system)
    private var onTap: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        button.titleLabel?.font = .systemFont(ofSize: 13, weight: .medium)
        button.setTitleColor(Theme.textSecondary, for: .normal)
        button.frame = bounds
        button.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        button.addAction(UIAction { [weak self] _ in self?.onTap?() }, for: .touchUpInside)
        addSubview(button)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func show(_ text: String, onTap: (() -> Void)?) {
        self.onTap = onTap
        button.setTitle(text, for: .normal)
        button.isUserInteractionEnabled = onTap != nil
    }
}
