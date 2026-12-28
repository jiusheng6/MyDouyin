import UIKit

/// Sheet presenting the 6 built-in platform groups above a dedicated `插件` icon-grid section.
@MainActor
final class ModeDeckSheetController: UIViewController {

    private enum DeckSection: Int {
        case builtInGroups = 0
        case plugins = 1
    }

    private let store: AppStore
    private weak var router: AppRouting?
    private var groups: [ModeGroup] = []
    private var pluginModes: [ModeID] = []

    private let headerContainer = UIView()
    private let titleLabel = UILabel()
    private let subtitleLabel = UILabel()
    private let closeButton = UIButton(type: .system)
    private let quickNavStack = UIStackView()
    private let headerHairline = UIView()
    private var collectionView: UICollectionView!

    init(store: AppStore, router: AppRouting? = nil) {
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.canvas
        reloadSectionsData()
        setupHeader()
        setupCollectionView()

        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleStoreDidChange),
            name: .myDouyinModeDidChange,
            object: store
        )
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(handleStoreDidChange),
            name: .myDouyinSettingsDidChange,
            object: store
        )
    }

    private func reloadSectionsData() {
        groups = store.visibleBuiltInGroups
        pluginModes = store.visiblePluginModes
    }

    private func setupHeader() {
        headerContainer.backgroundColor = Theme.canvas
        headerContainer.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(headerContainer)

        titleLabel.text = "切换平台"
        titleLabel.font = .systemFont(ofSize: 22, weight: .bold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        subtitleLabel.text = "内置平台与扩展插件分区 · 记住各自浏览位置"
        subtitleLabel.font = Theme.Font.caption()
        subtitleLabel.textColor = Theme.textSecondary
        subtitleLabel.translatesAutoresizingMaskIntoConstraints = false

        let closeCircle = UIView()
        closeCircle.backgroundColor = Theme.surfaceElevated
        closeCircle.layer.cornerRadius = 15
        closeCircle.isUserInteractionEnabled = false
        closeCircle.translatesAutoresizingMaskIntoConstraints = false

        let xmarkConfig = UIImage.SymbolConfiguration(pointSize: 12, weight: .bold)
        let xmarkView = UIImageView(image: UIImage(systemName: "xmark", withConfiguration: xmarkConfig))
        xmarkView.tintColor = Theme.textSecondary
        xmarkView.translatesAutoresizingMaskIntoConstraints = false
        closeCircle.addSubview(xmarkView)

        closeButton.addSubview(closeCircle)
        closeButton.translatesAutoresizingMaskIntoConstraints = false
        closeButton.accessibilityLabel = "关闭切换平台"
        closeButton.addTarget(self, action: #selector(didTapClose), for: .touchUpInside)

        quickNavStack.axis = .horizontal
        quickNavStack.distribution = .fillEqually
        quickNavStack.spacing = Theme.Space.sm
        quickNavStack.translatesAutoresizingMaskIntoConstraints = false
        for tab in [AppTab.search, AppTab.library, AppTab.settings] {
            quickNavStack.addArrangedSubview(makeQuickNavButton(tab: tab))
        }

        headerHairline.backgroundColor = Theme.hairline
        headerHairline.translatesAutoresizingMaskIntoConstraints = false

        headerContainer.addSubview(titleLabel)
        headerContainer.addSubview(subtitleLabel)
        headerContainer.addSubview(closeButton)
        headerContainer.addSubview(quickNavStack)
        headerContainer.addSubview(headerHairline)

        let scale = max(traitCollection.displayScale, 2.0)

        NSLayoutConstraint.activate([
            headerContainer.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
            headerContainer.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            headerContainer.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            titleLabel.topAnchor.constraint(equalTo: headerContainer.topAnchor, constant: 18),
            titleLabel.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor, constant: Theme.Space.xl),
            titleLabel.trailingAnchor.constraint(lessThanOrEqualTo: closeButton.leadingAnchor, constant: -8),

            subtitleLabel.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 2),
            subtitleLabel.leadingAnchor.constraint(equalTo: titleLabel.leadingAnchor),
            subtitleLabel.trailingAnchor.constraint(lessThanOrEqualTo: closeButton.leadingAnchor, constant: -8),

            closeButton.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor, constant: -12),
            closeButton.centerYAnchor.constraint(equalTo: titleLabel.centerYAnchor, constant: 6),
            closeButton.widthAnchor.constraint(equalToConstant: 44),
            closeButton.heightAnchor.constraint(equalToConstant: 44),

            closeCircle.centerXAnchor.constraint(equalTo: closeButton.centerXAnchor),
            closeCircle.centerYAnchor.constraint(equalTo: closeButton.centerYAnchor),
            closeCircle.widthAnchor.constraint(equalToConstant: 30),
            closeCircle.heightAnchor.constraint(equalToConstant: 30),

            xmarkView.centerXAnchor.constraint(equalTo: closeCircle.centerXAnchor),
            xmarkView.centerYAnchor.constraint(equalTo: closeCircle.centerYAnchor),

            quickNavStack.topAnchor.constraint(equalTo: subtitleLabel.bottomAnchor, constant: 12),
            quickNavStack.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor, constant: Theme.Space.lg),
            quickNavStack.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor, constant: -Theme.Space.lg),
            quickNavStack.heightAnchor.constraint(equalToConstant: 36),
            quickNavStack.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor, constant: -12),

            headerHairline.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor),
            headerHairline.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor),
            headerHairline.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            headerHairline.heightAnchor.constraint(equalToConstant: 1.0 / scale),
        ])
    }

    private func makeQuickNavButton(tab: AppTab) -> UIButton {
        let button = UIButton(type: .system)
        var config = UIButton.Configuration.filled()
        config.baseBackgroundColor = Theme.surfaceElevated
        config.baseForegroundColor = Theme.textPrimary
        config.cornerStyle = .capsule
        config.background.strokeWidth = 0
        config.image = UIImage(
            systemName: tab.symbolName,
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .semibold)
        )
        config.imagePadding = 6
        config.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 10, bottom: 0, trailing: 10)
        var titleAttr = AttributedString(tab.title)
        titleAttr.font = UIFont.systemFont(ofSize: 13.5, weight: .medium)
        config.attributedTitle = titleAttr
        button.configuration = config
        button.accessibilityLabel = tab.title
        button.addAction(UIAction { [weak self] _ in
            self?.switchToTabAndDismiss(tab)
        }, for: .touchUpInside)
        return button
    }

    private func setupCollectionView() {
        let layout = UICollectionViewCompositionalLayout { [weak self] sectionIndex, environment in
            let width = environment.container.effectiveContentSize.width
            let hasPlugins = !(self?.pluginModes.isEmpty ?? true)
            switch DeckSection(rawValue: sectionIndex) {
            case .plugins:
                return Self.makePluginGridSection(containerWidth: width)
            default:
                return Self.makeBuiltInGroupsSection(containerWidth: width, hasPluginsBelow: hasPlugins)
            }
        }
        layout.register(
            PluginSectionBackgroundView.self,
            forDecorationViewOfKind: PluginSectionBackgroundView.elementKind
        )

        collectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        collectionView.backgroundColor = Theme.canvas
        collectionView.alwaysBounceVertical = true
        collectionView.dataSource = self
        collectionView.delegate = self
        collectionView.register(ModeGroupCardCell.self, forCellWithReuseIdentifier: ModeGroupCardCell.reuseId)
        collectionView.register(PluginTileCell.self, forCellWithReuseIdentifier: PluginTileCell.reuseId)
        collectionView.register(
            PluginSectionHeaderView.self,
            forSupplementaryViewOfKind: UICollectionView.elementKindSectionHeader,
            withReuseIdentifier: PluginSectionHeaderView.reuseId
        )
        collectionView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(collectionView)

        NSLayoutConstraint.activate([
            collectionView.topAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            collectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            collectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            collectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private static func makeBuiltInGroupsSection(containerWidth: CGFloat, hasPluginsBelow: Bool) -> NSCollectionLayoutSection {
        let columns = containerWidth >= 600 ? 3 : 2
        let itemSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(1.0 / CGFloat(columns)),
            heightDimension: .estimated(152)
        )
        let item = NSCollectionLayoutItem(layoutSize: itemSize)

        let groupSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(1.0),
            heightDimension: .estimated(152)
        )
        let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: groupSize, repeatingSubitem: item, count: columns)
        group.interItemSpacing = .fixed(Theme.Space.md)

        let section = NSCollectionLayoutSection(group: group)
        section.interGroupSpacing = 10
        section.contentInsets = NSDirectionalEdgeInsets(
            top: Theme.Space.md,
            leading: Theme.Space.lg,
            bottom: hasPluginsBelow ? Theme.Space.md : Theme.Space.xl,
            trailing: Theme.Space.lg
        )
        return section
    }

    private static func makePluginGridSection(containerWidth: CGFloat) -> NSCollectionLayoutSection {
        let columns = containerWidth >= 600 ? 6 : 4
        let itemSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(1.0 / CGFloat(columns)),
            heightDimension: .absolute(80)
        )
        let item = NSCollectionLayoutItem(layoutSize: itemSize)

        let groupSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(1.0),
            heightDimension: .absolute(80)
        )
        let group = NSCollectionLayoutGroup.horizontalCompat(layoutSize: groupSize, repeatingSubitem: item, count: columns)
        group.interItemSpacing = .fixed(6)

        let section = NSCollectionLayoutSection(group: group)
        section.interGroupSpacing = 6
        section.contentInsets = NSDirectionalEdgeInsets(
            top: 6,
            leading: Theme.Space.lg + 10,
            bottom: Theme.Space.xl + 12,
            trailing: Theme.Space.lg + 10
        )

        let headerSize = NSCollectionLayoutSize(
            widthDimension: .fractionalWidth(1.0),
            heightDimension: .absolute(34)
        )
        let header = NSCollectionLayoutBoundarySupplementaryItem(
            layoutSize: headerSize,
            elementKind: UICollectionView.elementKindSectionHeader,
            alignment: .top
        )
        section.boundarySupplementaryItems = [header]

        let background = NSCollectionLayoutDecorationItem.background(
            elementKind: PluginSectionBackgroundView.elementKind
        )
        background.contentInsets = NSDirectionalEdgeInsets(
            top: 0,
            leading: Theme.Space.lg,
            bottom: Theme.Space.xl,
            trailing: Theme.Space.lg
        )
        section.decorationItems = [background]
        return section
    }

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func handleStoreDidChange() {
        reloadSectionsData()
        collectionView.collectionViewLayout.invalidateLayout()
        collectionView.reloadData()
    }

    private func selectModeAndDismiss(_ mode: ModeID) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        store.selectMode(mode)
        router?.switchToTab(.discover)
        dismiss(animated: true)
    }

    private func switchToTabAndDismiss(_ tab: AppTab) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        let targetRouter = router
        dismiss(animated: true) {
            targetRouter?.switchToTab(tab)
        }
    }
}

extension ModeDeckSheetController: UICollectionViewDataSource, UICollectionViewDelegate {
    func numberOfSections(in collectionView: UICollectionView) -> Int {
        pluginModes.isEmpty ? 1 : 2
    }

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        switch DeckSection(rawValue: section) {
        case .plugins:
            return pluginModes.count
        default:
            return groups.count
        }
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        if DeckSection(rawValue: indexPath.section) == .plugins {
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: PluginTileCell.reuseId,
                for: indexPath
            ) as? PluginTileCell else {
                return UICollectionViewCell()
            }
            let mode = pluginModes[indexPath.item]
            cell.configure(mode: mode, isActive: store.activeMode == mode)
            return cell
        }

        guard let cell = collectionView.dequeueReusableCell(
            withReuseIdentifier: ModeGroupCardCell.reuseId,
            for: indexPath
        ) as? ModeGroupCardCell else {
            return UICollectionViewCell()
        }
        let group = groups[indexPath.item]
        let visibleModes = store.visibleBuiltInModes(in: group)
        let primaryMode = store.primaryBuiltInMode(for: group)
        let isGroupActive = store.isBuiltInGroupActive(group)
        let displayMode = isGroupActive ? store.activeMode : primaryMode
        let status = store.modeStatuses[displayMode]

        cell.configure(
            group: group,
            displayMode: displayMode,
            modes: visibleModes,
            isActive: isGroupActive,
            status: status
        ) { [weak self] chosenMode in
            self?.selectModeAndDismiss(chosenMode)
        }
        return cell
    }

    func collectionView(
        _ collectionView: UICollectionView,
        viewForSupplementaryElementOfKind kind: String,
        at indexPath: IndexPath
    ) -> UICollectionReusableView {
        guard kind == UICollectionView.elementKindSectionHeader,
              DeckSection(rawValue: indexPath.section) == .plugins,
              let header = collectionView.dequeueReusableSupplementaryView(
                  ofKind: kind,
                  withReuseIdentifier: PluginSectionHeaderView.reuseId,
                  for: indexPath
              ) as? PluginSectionHeaderView else {
            return UICollectionReusableView()
        }
        header.configure(title: "插件", shortcut: "⌘7")
        return header
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        if DeckSection(rawValue: indexPath.section) == .plugins {
            selectModeAndDismiss(pluginModes[indexPath.item])
            return
        }
        let group = groups[indexPath.item]
        let targetMode = store.isBuiltInGroupActive(group)
            ? store.activeMode
            : store.primaryBuiltInMode(for: group)
        selectModeAndDismiss(targetMode)
    }
}

// MARK: - Mode Group Card Cell

@MainActor
private final class ModeGroupCardCell: UICollectionViewCell {
    static let reuseId = "ModeGroupCardCell"

    private let cardContainer = UIView()
    private let activeTintView = UIView()
    private let iconContainer = UIView()
    private let iconView = UIImageView()
    private let shortcutLabel = UILabel()
    private let activeDot = UIView()
    private let titleLabel = UILabel()
    private let statusDot = UIView()
    private let statusLabel = UILabel()
    private let statusRow = UIStackView()
    private let subModeWell = UIView()
    private let subModeStack = UIStackView()
    private let taglineLabel = UILabel()

    private var currentModes: [ModeID] = []
    private var currentAccent: UIColor = Theme.accent(for: .douyin)
    private var isCardActive = false
    private var onSelectSubMode: ((ModeID) -> Void)?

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

        cardContainer.backgroundColor = Theme.surface
        cardContainer.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(cardContainer)

        activeTintView.isUserInteractionEnabled = false
        activeTintView.applyContinuousCorners(16)
        activeTintView.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(activeTintView)

        iconContainer.backgroundColor = Theme.surfaceElevated
        iconContainer.applyContinuousCorners(10)
        iconContainer.clipsToBounds = true
        iconContainer.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(iconContainer)

        iconView.contentMode = .scaleAspectFill
        iconView.translatesAutoresizingMaskIntoConstraints = false
        iconContainer.addSubview(iconView)

        shortcutLabel.font = Theme.Font.tabularMeta(size: 11, weight: .semibold)
        shortcutLabel.textColor = Theme.textTertiary
        shortcutLabel.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(shortcutLabel)

        activeDot.layer.cornerRadius = 4
        activeDot.isHidden = true
        activeDot.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(activeDot)

        titleLabel.font = .systemFont(ofSize: 16, weight: .semibold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.numberOfLines = 1
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(titleLabel)

        statusDot.layer.cornerRadius = 3
        statusDot.translatesAutoresizingMaskIntoConstraints = false

        statusLabel.font = Theme.Font.meta()
        statusLabel.textColor = Theme.textSecondary
        statusLabel.numberOfLines = 1

        statusRow.axis = .horizontal
        statusRow.alignment = .center
        statusRow.spacing = 5
        statusRow.addArrangedSubview(statusDot)
        statusRow.addArrangedSubview(statusLabel)
        statusRow.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(statusRow)

        subModeWell.backgroundColor = Theme.surfaceElevated
        subModeWell.applyContinuousCorners(10)
        subModeWell.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(subModeWell)

        subModeStack.axis = .horizontal
        subModeStack.distribution = .fillEqually
        subModeStack.spacing = 3
        subModeStack.translatesAutoresizingMaskIntoConstraints = false
        subModeWell.addSubview(subModeStack)

        taglineLabel.font = Theme.Font.meta()
        taglineLabel.textColor = Theme.textTertiary
        taglineLabel.numberOfLines = 2
        taglineLabel.translatesAutoresizingMaskIntoConstraints = false
        cardContainer.addSubview(taglineLabel)

        NSLayoutConstraint.activate([
            cardContainer.topAnchor.constraint(equalTo: contentView.topAnchor),
            cardContainer.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            cardContainer.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            cardContainer.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            activeTintView.topAnchor.constraint(equalTo: cardContainer.topAnchor),
            activeTintView.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor),
            activeTintView.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor),
            activeTintView.bottomAnchor.constraint(equalTo: cardContainer.bottomAnchor),

            iconContainer.topAnchor.constraint(equalTo: cardContainer.topAnchor, constant: 12),
            iconContainer.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 14),
            iconContainer.widthAnchor.constraint(equalToConstant: 36),
            iconContainer.heightAnchor.constraint(equalToConstant: 36),

            iconView.topAnchor.constraint(equalTo: iconContainer.topAnchor),
            iconView.leadingAnchor.constraint(equalTo: iconContainer.leadingAnchor),
            iconView.trailingAnchor.constraint(equalTo: iconContainer.trailingAnchor),
            iconView.bottomAnchor.constraint(equalTo: iconContainer.bottomAnchor),

            activeDot.topAnchor.constraint(equalTo: cardContainer.topAnchor, constant: 14),
            activeDot.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            activeDot.widthAnchor.constraint(equalToConstant: 8),
            activeDot.heightAnchor.constraint(equalToConstant: 8),

            shortcutLabel.centerYAnchor.constraint(equalTo: activeDot.centerYAnchor),
            shortcutLabel.trailingAnchor.constraint(equalTo: activeDot.leadingAnchor, constant: -6),

            titleLabel.topAnchor.constraint(equalTo: iconContainer.bottomAnchor, constant: 10),
            titleLabel.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 14),
            titleLabel.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),

            statusDot.widthAnchor.constraint(equalToConstant: 6),
            statusDot.heightAnchor.constraint(equalToConstant: 6),

            statusRow.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 3),
            statusRow.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 14),
            statusRow.trailingAnchor.constraint(lessThanOrEqualTo: cardContainer.trailingAnchor, constant: -14),

            subModeWell.topAnchor.constraint(equalTo: statusRow.bottomAnchor, constant: 10),
            subModeWell.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 10),
            subModeWell.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -10),
            subModeWell.heightAnchor.constraint(equalToConstant: 32),
            subModeWell.bottomAnchor.constraint(equalTo: cardContainer.bottomAnchor, constant: -10),

            subModeStack.topAnchor.constraint(equalTo: subModeWell.topAnchor, constant: 3),
            subModeStack.leadingAnchor.constraint(equalTo: subModeWell.leadingAnchor, constant: 3),
            subModeStack.trailingAnchor.constraint(equalTo: subModeWell.trailingAnchor, constant: -3),
            subModeStack.bottomAnchor.constraint(equalTo: subModeWell.bottomAnchor, constant: -3),

            taglineLabel.topAnchor.constraint(equalTo: statusRow.bottomAnchor, constant: 10),
            taglineLabel.leadingAnchor.constraint(equalTo: cardContainer.leadingAnchor, constant: 14),
            taglineLabel.trailingAnchor.constraint(equalTo: cardContainer.trailingAnchor, constant: -14),
            taglineLabel.bottomAnchor.constraint(lessThanOrEqualTo: cardContainer.bottomAnchor, constant: -10),
        ])

        observeUserInterfaceStyleChange { cell in
            cell.updateChrome()
        }
    }

    override var isHighlighted: Bool {
        didSet {
            UIView.animate(withDuration: 0.14) {
                self.cardContainer.transform = self.isHighlighted
                    ? CGAffineTransform(scaleX: 0.975, y: 0.975)
                    : .identity
            }
        }
    }

    func configure(
        group: ModeGroup,
        displayMode: ModeID,
        modes: [ModeID],
        isActive: Bool,
        status: ModeStatusInfo?,
        onSelectSubMode: @escaping (ModeID) -> Void
    ) {
        self.currentModes = modes
        self.currentAccent = Theme.accent(for: displayMode)
        self.isCardActive = isActive
        self.onSelectSubMode = onSelectSubMode

        accessibilityIdentifier = "modeDeck.group.\(group.rawValue)"
        accessibilityTraits = isActive ? [.button, .selected] : [.button]

        ModeIcon.apply(displayMode, to: iconView)
        shortcutLabel.text = "⌘\(group.shortcutNumber)"
        titleLabel.text = group.title

        activeDot.isHidden = !isActive
        activeDot.backgroundColor = currentAccent

        let statusText = status?.statusLabel ?? displayMode.label
        statusLabel.text = statusText
        if let status {
            if displayMode.needsProxy && !status.proxyReady {
                statusDot.backgroundColor = Theme.warning
            } else if status.signedIn || !displayMode.supportsAccount || displayMode.isPlugin || displayMode == .hongguo || displayMode == .fanqie {
                statusDot.backgroundColor = Theme.positive
            } else {
                statusDot.backgroundColor = Theme.textTertiary
            }
        } else {
            statusDot.backgroundColor = Theme.textTertiary
        }

        subModeStack.arrangedSubviews.forEach {
            subModeStack.removeArrangedSubview($0)
            $0.removeFromSuperview()
        }

        if modes.count > 1 {
            subModeWell.isHidden = false
            taglineLabel.isHidden = true
            for (idx, mode) in modes.enumerated() {
                let button = makeSubModeButton(
                    mode: mode,
                    tag: idx,
                    isSelected: mode == displayMode,
                    isGroupActive: isActive
                )
                subModeStack.addArrangedSubview(button)
            }
        } else {
            subModeWell.isHidden = true
            taglineLabel.isHidden = false
            taglineLabel.text = displayMode.tagline
        }

        updateChrome()
    }

    private func makeSubModeButton(
        mode: ModeID,
        tag: Int,
        isSelected: Bool,
        isGroupActive: Bool
    ) -> UIButton {
        let button = UIButton(type: .system)
        button.tag = tag
        button.setTitle(compactPillTitle(for: mode), for: .normal)
        button.titleLabel?.font = .systemFont(ofSize: 11.5, weight: isSelected ? .semibold : .medium)
        button.titleLabel?.adjustsFontSizeToFitWidth = true
        button.titleLabel?.minimumScaleFactor = 0.78
        button.titleLabel?.lineBreakMode = .byClipping
        button.applyContinuousCorners(7.5)
        button.addTarget(self, action: #selector(didTapSubModeButton(_:)), for: .touchUpInside)

        if isSelected && isGroupActive {
            button.backgroundColor = Theme.accent(for: mode)
            button.setTitleColor(Theme.accentOnFillInk(for: mode), for: .normal)
        } else if isSelected {
            button.backgroundColor = Theme.surface
            button.setTitleColor(Theme.textPrimary, for: .normal)
        } else {
            button.backgroundColor = .clear
            button.setTitleColor(Theme.textSecondary, for: .normal)
        }
        return button
    }

    private func compactPillTitle(for mode: ModeID) -> String {
        switch mode {
        case .renren: return "人人"
        case .tvbox: return "TVBox"
        case .ximalaya: return "喜马拉雅"
        default: return mode.shortLabel
        }
    }

    private func updateChrome() {
        cardContainer.applyCardChrome(cornerRadius: 16)
        if isCardActive {
            let resolvedAccent = currentAccent.resolvedColor(with: traitCollection)
            activeTintView.backgroundColor = resolvedAccent.withAlphaComponent(0.10)
            cardContainer.layer.borderColor = resolvedAccent.withAlphaComponent(0.36).cgColor
        } else {
            activeTintView.backgroundColor = .clear
        }
    }

    @objc private func didTapSubModeButton(_ sender: UIButton) {
        guard sender.tag >= 0, sender.tag < currentModes.count else { return }
        onSelectSubMode?(currentModes[sender.tag])
    }
}

// MARK: - Plugin Section Chrome & Tile

@MainActor
private final class PluginSectionBackgroundView: UICollectionReusableView {
    static let elementKind = "PluginSectionBackgroundView"

    private let containerView = UIView()

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .clear
        containerView.translatesAutoresizingMaskIntoConstraints = false
        containerView.applyContinuousCorners(16)
        addSubview(containerView)
        NSLayoutConstraint.activate([
            containerView.topAnchor.constraint(equalTo: topAnchor),
            containerView.leadingAnchor.constraint(equalTo: leadingAnchor),
            containerView.trailingAnchor.constraint(equalTo: trailingAnchor),
            containerView.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
        updateColors()
        observeUserInterfaceStyleChange { view in
            view.updateColors()
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    private func updateColors() {
        containerView.backgroundColor = Theme.dynamic(
            light: UIColor(hex: 0xEDF1F7),
            dark: UIColor(hex: 0x15161C)
        )
        containerView.layer.borderWidth = 1.0 / max(traitCollection.displayScale, 2.0)
        containerView.layer.borderColor = Theme.hairline.resolvedColor(with: traitCollection).cgColor
    }
}

@MainActor
private final class PluginSectionHeaderView: UICollectionReusableView {
    static let reuseId = "PluginSectionHeaderView"

    private let titleLabel = UILabel()
    private let shortcutLabel = UILabel()

    override init(frame: CGRect) {
        super.init(frame: frame)
        accessibilityIdentifier = "modeDeck.plugins.header"

        titleLabel.font = .systemFont(ofSize: 12.5, weight: .semibold)
        titleLabel.textColor = Theme.textSecondary
        titleLabel.translatesAutoresizingMaskIntoConstraints = false

        shortcutLabel.font = Theme.Font.tabularMeta(size: 11.5, weight: .semibold)
        shortcutLabel.textColor = Theme.textTertiary
        shortcutLabel.translatesAutoresizingMaskIntoConstraints = false

        addSubview(titleLabel)
        addSubview(shortcutLabel)

        NSLayoutConstraint.activate([
            titleLabel.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 4),
            titleLabel.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -4),

            shortcutLabel.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -4),
            shortcutLabel.centerYAnchor.constraint(equalTo: titleLabel.centerYAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(title: String, shortcut: String) {
        titleLabel.text = title
        shortcutLabel.text = shortcut
    }
}

@MainActor
private final class PluginTileCell: UICollectionViewCell {
    static let reuseId = "PluginTileCell"

    private let tileContainer = UIView()
    private let activeTintView = UIView()
    private let iconContainer = UIView()
    private let iconView = UIImageView()
    private let titleLabel = UILabel()

    private var isTileActive = false
    private var currentAccent: UIColor = Theme.accent(for: .dongpian)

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

            iconContainer.topAnchor.constraint(equalTo: tileContainer.topAnchor, constant: 9),
            iconContainer.centerXAnchor.constraint(equalTo: tileContainer.centerXAnchor),
            iconContainer.widthAnchor.constraint(equalToConstant: 42),
            iconContainer.heightAnchor.constraint(equalToConstant: 42),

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

        accessibilityIdentifier = "modeDeck.plugin.\(mode.rawValue)"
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

        if isTileActive {
            let resolvedAccent = currentAccent.resolvedColor(with: traitCollection)
            let isDark = traitCollection.userInterfaceStyle == .dark
            tileContainer.backgroundColor = isDark ? Theme.surfaceElevated : Theme.surface
            activeTintView.backgroundColor = resolvedAccent.withAlphaComponent(isDark ? 0.14 : 0.08)
            tileContainer.layer.borderWidth = 1.5
            tileContainer.layer.borderColor = resolvedAccent.cgColor
        } else {
            tileContainer.backgroundColor = .clear
            activeTintView.backgroundColor = .clear
            tileContainer.layer.borderWidth = 0
            tileContainer.layer.borderColor = nil
        }
    }
}
