import UIKit

/// The platform switcher: every visible platform as a card in a grid, plugins under the built-ins. One row that
/// scrolled sideways hid most of them once plugins were installed (#1717).
@MainActor
final class ModeDeckSheetController: UIViewController {
    private let store: AppStore
    private weak var router: AppRouting?
    private var groups: [(title: String, modes: [ModeID])] = []

    private let titleLabel = UILabel()
    private let closeButton = UIButton(type: .system)
    private var collectionView: UICollectionView!

    init(store: AppStore, router: AppRouting? = nil) {
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
        preferredContentSize = CGSize(width: 540, height: 620)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.canvas
        reloadModes()
        setupHeader()
        setupCollectionView()

        for name in [Notification.Name.myDouyinModeDidChange, .myDouyinSettingsDidChange] {
            NotificationCenter.default.addObserver(self, selector: #selector(handleStoreDidChange), name: name, object: store)
        }
    }

    private func reloadModes() {
        groups = [
            ("内置平台", store.visibleBuiltInGroups.flatMap(store.visibleBuiltInModes(in:))),
            ("插件", store.visiblePluginModes),
        ].filter { !$0.1.isEmpty }
    }

    private func setupHeader() {
        titleLabel.text = "切换平台"
        titleLabel.font = .systemFont(ofSize: 17, weight: .semibold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(titleLabel)

        closeButton.setImage(
            UIImage(systemName: "xmark.circle.fill", withConfiguration: UIImage.SymbolConfiguration(pointSize: 22, weight: .regular)),
            for: .normal
        )
        closeButton.tintColor = Theme.textTertiary
        closeButton.accessibilityLabel = "关闭切换平台"
        closeButton.translatesAutoresizingMaskIntoConstraints = false
        closeButton.addTarget(self, action: #selector(didTapClose), for: .touchUpInside)
        view.addSubview(closeButton)

        NSLayoutConstraint.activate([
            titleLabel.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 20),
            titleLabel.leadingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.leadingAnchor, constant: Theme.Space.xl),

            closeButton.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor, constant: -8),
            closeButton.centerYAnchor.constraint(equalTo: titleLabel.centerYAnchor),
            closeButton.widthAnchor.constraint(equalToConstant: 44),
            closeButton.heightAnchor.constraint(equalToConstant: 44),
        ])
    }

    private func setupCollectionView() {
        collectionView = UICollectionView(frame: .zero, collectionViewLayout: Self.makeLayout())
        collectionView.backgroundColor = .clear
        collectionView.alwaysBounceVertical = true
        collectionView.dataSource = self
        collectionView.delegate = self
        collectionView.register(ModeTileCell.self, forCellWithReuseIdentifier: ModeTileCell.reuseId)
        collectionView.register(
            ModeDeckHeaderView.self,
            forSupplementaryViewOfKind: UICollectionView.elementKindSectionHeader,
            withReuseIdentifier: ModeDeckHeaderView.reuseId
        )
        collectionView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(collectionView)

        NSLayoutConstraint.activate([
            collectionView.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 10),
            collectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            collectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            collectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    /// Four cards across a phone, more on a wider sheet.
    private static func makeLayout() -> UICollectionViewLayout {
        UICollectionViewCompositionalLayout { _, environment in
            let columns = max(4, Int(environment.container.effectiveContentSize.width / 110))
            let item = NSCollectionLayoutItem(layoutSize: .init(widthDimension: .fractionalWidth(1), heightDimension: .fractionalHeight(1)))
            let row = NSCollectionLayoutSize(widthDimension: .fractionalWidth(1), heightDimension: .absolute(92))
            let group = NSCollectionLayoutGroup.horizontal(layoutSize: row, subitem: item, count: columns)
            group.interItemSpacing = .fixed(8)
            let section = NSCollectionLayoutSection(group: group)
            section.interGroupSpacing = 8
            section.contentInsets = .init(top: 0, leading: Theme.Space.lg, bottom: 16, trailing: Theme.Space.lg)
            section.boundarySupplementaryItems = [NSCollectionLayoutBoundarySupplementaryItem(
                layoutSize: .init(widthDimension: .fractionalWidth(1), heightDimension: .absolute(28)),
                elementKind: UICollectionView.elementKindSectionHeader, alignment: .top
            )]
            return section
        }
    }

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func handleStoreDidChange() {
        reloadModes()
        collectionView.reloadData()
    }
}

extension ModeDeckSheetController: UICollectionViewDataSource, UICollectionViewDelegate {
    func numberOfSections(in collectionView: UICollectionView) -> Int {
        groups.count
    }

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        groups[section].modes.count
    }

    func collectionView(
        _ collectionView: UICollectionView, viewForSupplementaryElementOfKind kind: String, at indexPath: IndexPath
    ) -> UICollectionReusableView {
        let header = collectionView.dequeueReusableSupplementaryView(
            ofKind: kind, withReuseIdentifier: ModeDeckHeaderView.reuseId, for: indexPath
        ) as! ModeDeckHeaderView
        header.label.text = groups[indexPath.section].title
        return header
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        guard let cell = collectionView.dequeueReusableCell(
            withReuseIdentifier: ModeTileCell.reuseId,
            for: indexPath
        ) as? ModeTileCell else {
            return UICollectionViewCell()
        }
        let mode = groups[indexPath.section].modes[indexPath.item]
        cell.configure(mode: mode, isActive: store.activeMode == mode)
        return cell
    }

    /// A held card gives the link that opens its platform, for 快捷指令 to put on the home screen (#1998).
    func collectionView(
        _ collectionView: UICollectionView, contextMenuConfigurationForItemAt indexPath: IndexPath, point: CGPoint
    ) -> UIContextMenuConfiguration? {
        let mode = groups[indexPath.section].modes[indexPath.item]
        return UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { _ in
            UIMenu(title: mode.label, children: [
                UIAction(title: "复制直达链接", image: UIImage(systemName: "link")) { [weak self] _ in self?.copyLink(to: mode) },
            ])
        }
    }

    func copyLink(to mode: ModeID) {
        UIPasteboard.general.string = HomeScreenShortcuts.link(to: mode).absoluteString
        ToastPresenter.show("已复制。在「快捷指令」里新建「打开 URL」并粘贴，再添加到主屏幕", in: self)
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        store.selectMode(groups[indexPath.section].modes[indexPath.item])
        router?.switchToTab(.discover)
        dismiss(animated: true)
    }
}

private final class ModeDeckHeaderView: UICollectionReusableView {
    static let reuseId = "ModeDeckHeaderView"

    let label = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        label.font = .systemFont(ofSize: 12, weight: .semibold)
        label.textColor = Theme.textTertiary
        label.accessibilityTraits = .header
        label.frame = bounds.insetBy(dx: 4, dy: 0)
        label.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        addSubview(label)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }
}

@MainActor
private final class ModeTileCell: UICollectionViewCell {
    static let reuseId = "ModeTileCell"

    private let tileContainer = UIView()
    private let activeTintView = UIView()
    private let iconContainer = UIView()
    private let iconView = UIImageView()
    private let titleLabel = UILabel()

    private var isTileActive = false
    private var currentAccent: UIColor = Theme.accent(for: .douyin)

    override init(frame: CGRect) {
        super.init(frame: frame)
        setup()
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func setup() {
        backgroundColor = .clear
        contentView.backgroundColor = .clear

        tileContainer.applyContinuousCorners(12)
        tileContainer.clipsToBounds = true
        tileContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(tileContainer)

        activeTintView.isUserInteractionEnabled = false
        activeTintView.translatesAutoresizingMaskIntoConstraints = false
        tileContainer.addSubview(activeTintView)

        iconContainer.backgroundColor = Theme.surface
        iconContainer.applyContinuousCorners(11)
        iconContainer.clipsToBounds = true
        iconContainer.translatesAutoresizingMaskIntoConstraints = false
        tileContainer.addSubview(iconContainer)

        iconView.contentMode = .scaleAspectFill
        iconView.translatesAutoresizingMaskIntoConstraints = false
        iconContainer.addSubview(iconView)

        titleLabel.font = .systemFont(ofSize: 12, weight: .medium)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.textAlignment = .center
        titleLabel.numberOfLines = 1
        titleLabel.lineBreakMode = .byTruncatingTail
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        tileContainer.addSubview(titleLabel)

        NSLayoutConstraint.activate([
            tileContainer.topAnchor.constraint(equalTo: contentView.topAnchor),
            tileContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            tileContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            tileContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            activeTintView.topAnchor.constraint(equalTo: tileContainer.topAnchor),
            activeTintView.leadingAnchor.constraint(equalTo: tileContainer.leadingAnchor),
            activeTintView.trailingAnchor.constraint(equalTo: tileContainer.trailingAnchor),
            activeTintView.bottomAnchor.constraint(equalTo: tileContainer.bottomAnchor),

            iconContainer.topAnchor.constraint(equalTo: tileContainer.topAnchor, constant: 11),
            iconContainer.centerXAnchor.constraint(equalTo: tileContainer.centerXAnchor),
            iconContainer.widthAnchor.constraint(equalToConstant: 48),
            iconContainer.heightAnchor.constraint(equalToConstant: 48),

            iconView.topAnchor.constraint(equalTo: iconContainer.topAnchor),
            iconView.leadingAnchor.constraint(equalTo: iconContainer.leadingAnchor),
            iconView.trailingAnchor.constraint(equalTo: iconContainer.trailingAnchor),
            iconView.bottomAnchor.constraint(equalTo: iconContainer.bottomAnchor),

            titleLabel.topAnchor.constraint(equalTo: iconContainer.bottomAnchor, constant: 6),
            titleLabel.leadingAnchor.constraint(equalTo: tileContainer.leadingAnchor, constant: 4),
            titleLabel.trailingAnchor.constraint(equalTo: tileContainer.trailingAnchor, constant: -4),
            titleLabel.bottomAnchor.constraint(lessThanOrEqualTo: tileContainer.bottomAnchor, constant: -6),
        ])

        observeUserInterfaceStyleChange { cell in
            cell.updateChrome()
        }
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.tileContainer.transform = self.isHighlighted
                    ? CGAffineTransform(scaleX: 0.95, y: 0.95)
                    : .identity
            }
        }
    }

    func configure(mode: ModeID, isActive: Bool) {
        isTileActive = isActive
        currentAccent = Theme.accent(for: mode)

        accessibilityIdentifier = "modeDeck.\(mode.rawValue)"
        accessibilityLabel = mode.label
        accessibilityTraits = isActive ? [.button, .selected] : [.button]

        ModeIcon.apply(mode, to: iconView)
        titleLabel.text = mode.shortLabel
        titleLabel.font = .systemFont(ofSize: 12, weight: isActive ? .bold : .medium)
        updateChrome()
    }

    private func updateChrome() {
        let scale = max(traitCollection.displayScale, 2.0)
        iconContainer.layer.borderWidth = 1.0 / scale
        iconContainer.layer.borderColor = Theme.hairline.resolvedColor(with: traitCollection).cgColor

        let isDark = traitCollection.userInterfaceStyle == .dark
        tileContainer.backgroundColor = isDark ? Theme.surfaceElevated : Theme.surface
        if isTileActive {
            let resolvedAccent = currentAccent.resolvedColor(with: traitCollection)
            activeTintView.backgroundColor = resolvedAccent.withAlphaComponent(isDark ? 0.14 : 0.08)
            tileContainer.layer.borderWidth = 1.5
            tileContainer.layer.borderColor = resolvedAccent.cgColor
        } else {
            activeTintView.backgroundColor = .clear
            tileContainer.layer.borderWidth = 1.0 / scale
            tileContainer.layer.borderColor = Theme.hairline.resolvedColor(with: traitCollection).cgColor
        }
    }
}
