import UIKit

/// The platform switcher: every visible platform in one row that scrolls sideways, plugins after the built-ins.
@MainActor
final class ModeDeckSheetController: UIViewController {
    /// The sheet's height above the bottom safe area.
    static let contentHeight: CGFloat = 152

    private let store: AppStore
    private weak var router: AppRouting?
    private var modes: [ModeID] = []
    /// The row has been scrolled to the platform in use, once as the sheet opens.
    private var hasShownActive = false

    private let titleLabel = UILabel()
    private let closeButton = UIButton(type: .system)
    private var collectionView: UICollectionView!

    init(store: AppStore, router: AppRouting? = nil) {
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
        preferredContentSize = CGSize(width: 540, height: Self.contentHeight)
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

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        guard !hasShownActive, collectionView.bounds.width > 0, let active = modes.firstIndex(of: store.activeMode) else { return }
        hasShownActive = true
        collectionView.layoutIfNeeded()
        collectionView.scrollToItem(at: IndexPath(item: active, section: 0), at: .centeredHorizontally, animated: false)
    }

    private func reloadModes() {
        modes = store.visibleBuiltInGroups.flatMap(store.visibleBuiltInModes(in:)) + store.visiblePluginModes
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
        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .horizontal
        layout.itemSize = ModeTileCell.size
        layout.minimumLineSpacing = 6
        layout.sectionInset = UIEdgeInsets(top: 0, left: Theme.Space.lg, bottom: 0, right: Theme.Space.lg)

        collectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        collectionView.backgroundColor = .clear
        collectionView.showsHorizontalScrollIndicator = false
        collectionView.alwaysBounceHorizontal = true
        collectionView.dataSource = self
        collectionView.delegate = self
        collectionView.register(ModeTileCell.self, forCellWithReuseIdentifier: ModeTileCell.reuseId)
        collectionView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(collectionView)

        NSLayoutConstraint.activate([
            collectionView.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 14),
            collectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            collectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            collectionView.heightAnchor.constraint(equalToConstant: ModeTileCell.size.height),
        ])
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
    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        modes.count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        guard let cell = collectionView.dequeueReusableCell(
            withReuseIdentifier: ModeTileCell.reuseId,
            for: indexPath
        ) as? ModeTileCell else {
            return UICollectionViewCell()
        }
        let mode = modes[indexPath.item]
        cell.configure(mode: mode, isActive: store.activeMode == mode)
        return cell
    }

    func collectionView(_ collectionView: UICollectionView, didSelectItemAt indexPath: IndexPath) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        store.selectMode(modes[indexPath.item])
        router?.switchToTab(.discover)
        dismiss(animated: true)
    }
}

@MainActor
private final class ModeTileCell: UICollectionViewCell {
    static let reuseId = "ModeTileCell"
    static let size = CGSize(width: 74, height: 88)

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

            iconContainer.topAnchor.constraint(equalTo: tileContainer.topAnchor, constant: 9),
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
