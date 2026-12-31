import UIKit

@MainActor
final class ComicReaderViewController: UIViewController {

    private enum DefaultsKey {
        static let readingMode = "MyDouyin.local.comicReadingMode"
        static let nightDimmer = "MyDouyin.local.comicNightDimmer"
    }

    fileprivate enum TapZone {
        case left
        case center
        case right
    }

    // MARK: - State

    private let comic: MediaCard
    private let store: AppStore
    private var detail: MediaDetailData?
    private var pendingChapterId: String?

    private var chapter: ComicChapterData?
    private var pages: [ComicPageData] = []
    private var measuredAspects: [Int: CGFloat] = [:]

    private var readingMode: ComicReadingMode
    private var nightDimmer: Float
    private var currentPageIndex: Int = 0
    private var isHUDVisible: Bool = false
    private var isLoadingChapter: Bool = false
    private var loadToken: Int = 0
    private var hasAppliedInitialScroll: Bool = false
    private var lastLaidOutWidth: CGFloat = 0

    private var progressSaveTask: Task<Void, Never>?
    private var lastSavedKey: String = ""

    private var accentColor: UIColor { Theme.accent(for: comic.source) }

    // MARK: - Views

    // Vertical Webtoon Canvas (zoomable UIScrollView hosting zero-gap UICollectionView)
    private let webtoonZoomScrollView = UIScrollView()
    private let webtoonZoomContent = UIView()
    private var webtoonCollectionView: UICollectionView!

    // Horizontal Paged Canvas (LTR / RTL)
    private var pagedCollectionView: UICollectionView!

    // Night Dimmer Overlay (above comic pages, below HUD)
    private let dimmerOverlay = UIView()

    // Status & Loading Overlay
    private let stateOverlay = UIView()
    private let loadingSpinner = UIActivityIndicatorView(style: .large)
    private let stateLabel = UILabel()
    private let retryButton = UIButton(type: .system)

    // Persistent Minimal Status Pill (visible when HUD is hidden)
    private let miniStatusPill = UIView()
    private let miniStatusLabel = UILabel()

    // Top Floating HUD
    private let topHUD = UIView()
    private let topHUDBlur = UIVisualEffectView(effect: UIBlurEffect(style: .systemChromeMaterialDark))
    private let backButton = UIButton(type: .system)
    private let titleLabel = UILabel()
    private let subtitleLabel = UILabel()
    private let topTOCButton = UIButton(type: .system)

    // Bottom Floating HUD
    private let bottomHUD = UIView()
    private let bottomHUDBlur = UIVisualEffectView(effect: UIBlurEffect(style: .systemChromeMaterialDark))
    private let modeSegment = UISegmentedControl(items: ComicReadingMode.allCases.map(\.label))
    private let prevChapterButton = UIButton(type: .system)
    private let pageSlider = UISlider()
    private let nextChapterButton = UIButton(type: .system)
    private let pageJumpButton = UIButton(type: .system)
    private let dimmerIconView = UIImageView()
    private let dimmerSlider = UISlider()
    private let dimmerValueLabel = UILabel()
    private let tocActionButton = UIButton(type: .system)
    private let shelfActionButton = UIButton(type: .system)

    private var webtoonDoubleTap: UITapGestureRecognizer!
    private var webtoonSingleTap: UITapGestureRecognizer!

    // MARK: - Init

    init(comic: MediaCard, initialChapterId: String?, detail: MediaDetailData?, store: AppStore) {
        self.comic = comic
        self.pendingChapterId = initialChapterId
        self.detail = detail
        self.store = store
        let savedMode = UserDefaults.standard.string(forKey: DefaultsKey.readingMode)
            .flatMap(ComicReadingMode.init(rawValue:)) ?? .webtoon
        self.readingMode = savedMode
        let savedDimmer = UserDefaults.standard.object(forKey: DefaultsKey.nightDimmer) as? Float ?? 0
        self.nightDimmer = min(max(savedDimmer, 0), 0.75)
        super.init(nibName: nil, bundle: nil)
        overrideUserInterfaceStyle = .dark
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

    override var prefersStatusBarHidden: Bool { !isHUDVisible }

    override var preferredStatusBarUpdateAnimation: UIStatusBarAnimation { .fade }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black

        setupWebtoonCanvas()
        setupPagedCanvas()
        setupDimmerOverlay()
        setupStateOverlay()
        setupMiniStatusPill()
        setupTopHUD()
        setupBottomHUD()

        if let slideBack = slideBackTransition {
            let edgePan = slideBack.attachPan(to: self, edgeWidth: 26)
            pagedCollectionView.panGestureRecognizer.require(toFail: edgePan)
            webtoonCollectionView.panGestureRecognizer.require(toFail: edgePan)
        }

        applyReadingModeVisibility()
        applyDimmerVisual()
        refreshShelfButton()
        setHUDVisible(false, animated: false)

        loadChapter(chapterId: pendingChapterId ?? "")
        if detail == nil {
            loadDetailForTOC()
        }
        NotificationCenter.default.addObserver(
            self, selector: #selector(appWillResignActive), name: UIApplication.willResignActiveNotification, object: nil
        )
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        store.recordHistory(comic)
    }

    /// The core stops, and the system may end the app, once it is in the background.
    @objc private func appWillResignActive() {
        flushProgress()
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        let width = view.bounds.width
        if width > 0, !isLaidOut {
            webtoonZoomScrollView.zoomScale = 1.0
            webtoonZoomContent.frame = webtoonZoomScrollView.bounds
            webtoonZoomScrollView.contentSize = webtoonZoomScrollView.bounds.size
            webtoonCollectionView.collectionViewLayout.invalidateLayout()
            pagedCollectionView.collectionViewLayout.invalidateLayout()
            if hasAppliedInitialScroll, !pages.isEmpty {
                activePages.layoutIfNeeded()
                scrollToPage(currentPageIndex, animated: false)
            }
            lastLaidOutWidth = width
        }
    }

    /// Whether the pages are laid out for the window as it is. Until they are, as it turns, where they are
    /// scrolled to is not the page being read.
    private var isLaidOut: Bool { abs(view.bounds.width - lastLaidOutWidth) <= 0.5 }

    /// The canvas of the reading mode; the other one is hidden, and stays where it was.
    private var activePages: UICollectionView { readingMode == .webtoon ? webtoonCollectionView : pagedCollectionView }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        flushProgress()
    }

    deinit {
        progressSaveTask?.cancel()
    }

    // MARK: - Setup UI

    private func setupWebtoonCanvas() {
        webtoonZoomScrollView.backgroundColor = .black
        webtoonZoomScrollView.minimumZoomScale = 1.0
        webtoonZoomScrollView.maximumZoomScale = 3.0
        webtoonZoomScrollView.bouncesZoom = true
        webtoonZoomScrollView.showsHorizontalScrollIndicator = false
        webtoonZoomScrollView.showsVerticalScrollIndicator = false
        webtoonZoomScrollView.contentInsetAdjustmentBehavior = .never
        webtoonZoomScrollView.delegate = self
        webtoonZoomScrollView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(webtoonZoomScrollView)

        webtoonZoomContent.backgroundColor = .black
        webtoonZoomContent.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        webtoonZoomScrollView.addSubview(webtoonZoomContent)

        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .vertical
        layout.minimumLineSpacing = 0
        layout.minimumInteritemSpacing = 0
        layout.sectionInset = .zero

        webtoonCollectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        webtoonCollectionView.backgroundColor = .black
        webtoonCollectionView.alwaysBounceVertical = true
        webtoonCollectionView.showsVerticalScrollIndicator = false
        webtoonCollectionView.contentInsetAdjustmentBehavior = .never
        webtoonCollectionView.dataSource = self
        webtoonCollectionView.delegate = self
        webtoonCollectionView.prefetchDataSource = self
        webtoonCollectionView.register(ComicWebtoonCell.self, forCellWithReuseIdentifier: ComicWebtoonCell.reuseId)
        webtoonCollectionView.register(
            ComicChapterFooterView.self,
            forSupplementaryViewOfKind: UICollectionView.elementKindSectionFooter,
            withReuseIdentifier: ComicChapterFooterView.reuseId
        )
        webtoonCollectionView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        webtoonZoomContent.addSubview(webtoonCollectionView)

        webtoonDoubleTap = UITapGestureRecognizer(target: self, action: #selector(handleWebtoonDoubleTap(_:)))
        webtoonDoubleTap.numberOfTapsRequired = 2
        webtoonZoomScrollView.addGestureRecognizer(webtoonDoubleTap)

        webtoonSingleTap = UITapGestureRecognizer(target: self, action: #selector(handleWebtoonSingleTap(_:)))
        webtoonSingleTap.numberOfTapsRequired = 1
        webtoonSingleTap.require(toFail: webtoonDoubleTap)
        webtoonSingleTap.delegate = self
        webtoonZoomScrollView.addGestureRecognizer(webtoonSingleTap)

        NSLayoutConstraint.activate([
            webtoonZoomScrollView.topAnchor.constraint(equalTo: view.topAnchor),
            webtoonZoomScrollView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            webtoonZoomScrollView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            webtoonZoomScrollView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private func setupPagedCanvas() {
        let layout = UICollectionViewFlowLayout()
        layout.scrollDirection = .horizontal
        layout.minimumLineSpacing = 0
        layout.minimumInteritemSpacing = 0
        layout.sectionInset = .zero

        pagedCollectionView = UICollectionView(frame: .zero, collectionViewLayout: layout)
        pagedCollectionView.backgroundColor = .black
        pagedCollectionView.isPagingEnabled = true
        pagedCollectionView.showsHorizontalScrollIndicator = false
        pagedCollectionView.showsVerticalScrollIndicator = false
        pagedCollectionView.contentInsetAdjustmentBehavior = .never
        pagedCollectionView.dataSource = self
        pagedCollectionView.delegate = self
        pagedCollectionView.prefetchDataSource = self
        pagedCollectionView.register(ComicPagedCell.self, forCellWithReuseIdentifier: ComicPagedCell.reuseId)
        pagedCollectionView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(pagedCollectionView)

        NSLayoutConstraint.activate([
            pagedCollectionView.topAnchor.constraint(equalTo: view.topAnchor),
            pagedCollectionView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            pagedCollectionView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            pagedCollectionView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private func setupDimmerOverlay() {
        dimmerOverlay.backgroundColor = .black
        dimmerOverlay.alpha = 0
        dimmerOverlay.isUserInteractionEnabled = false
        dimmerOverlay.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(dimmerOverlay)

        NSLayoutConstraint.activate([
            dimmerOverlay.topAnchor.constraint(equalTo: view.topAnchor),
            dimmerOverlay.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            dimmerOverlay.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            dimmerOverlay.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private func setupStateOverlay() {
        stateOverlay.backgroundColor = UIColor.black.withAlphaComponent(0.76)
        stateOverlay.isHidden = true
        stateOverlay.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stateOverlay)

        loadingSpinner.color = .white
        loadingSpinner.hidesWhenStopped = true

        stateLabel.font = .systemFont(ofSize: 14, weight: .medium)
        stateLabel.textColor = UIColor(white: 1, alpha: 0.85)
        stateLabel.textAlignment = .center
        stateLabel.numberOfLines = 0

        var retryConfig = UIButton.Configuration.filled()
        retryConfig.cornerStyle = .capsule
        retryConfig.baseBackgroundColor = accentColor
        retryConfig.baseForegroundColor = .white
        retryConfig.title = "重新加载"
        retryConfig.contentInsets = NSDirectionalEdgeInsets(top: 8, leading: 20, bottom: 8, trailing: 20)
        retryButton.configuration = retryConfig
        retryButton.addTarget(self, action: #selector(didTapRetry), for: .touchUpInside)

        let stack = UIStackView(arrangedSubviews: [loadingSpinner, stateLabel, retryButton])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false
        stateOverlay.addSubview(stack)

        NSLayoutConstraint.activate([
            stateOverlay.topAnchor.constraint(equalTo: view.topAnchor),
            stateOverlay.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            stateOverlay.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            stateOverlay.bottomAnchor.constraint(equalTo: view.bottomAnchor),

            stack.centerXAnchor.constraint(equalTo: stateOverlay.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: stateOverlay.centerYAnchor),
            stack.leadingAnchor.constraint(greaterThanOrEqualTo: stateOverlay.leadingAnchor, constant: 28),
            stack.trailingAnchor.constraint(lessThanOrEqualTo: stateOverlay.trailingAnchor, constant: -28),
        ])
    }

    private func setupMiniStatusPill() {
        miniStatusPill.backgroundColor = UIColor(white: 0.08, alpha: 0.72)
        miniStatusPill.applyContinuousCorners(11)
        miniStatusPill.isUserInteractionEnabled = false
        miniStatusPill.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(miniStatusPill)

        miniStatusLabel.font = Theme.Font.tabularMeta(size: 11, weight: .medium)
        miniStatusLabel.textColor = UIColor(white: 1, alpha: 0.82)
        miniStatusLabel.translatesAutoresizingMaskIntoConstraints = false
        miniStatusPill.addSubview(miniStatusLabel)

        NSLayoutConstraint.activate([
            miniStatusPill.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor, constant: -12),
            miniStatusPill.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -8),

            miniStatusLabel.topAnchor.constraint(equalTo: miniStatusPill.topAnchor, constant: 4),
            miniStatusLabel.bottomAnchor.constraint(equalTo: miniStatusPill.bottomAnchor, constant: -4),
            miniStatusLabel.leadingAnchor.constraint(equalTo: miniStatusPill.leadingAnchor, constant: 9),
            miniStatusLabel.trailingAnchor.constraint(equalTo: miniStatusPill.trailingAnchor, constant: -9),
        ])
    }

    private func setupTopHUD() {
        topHUD.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(topHUD)

        topHUDBlur.translatesAutoresizingMaskIntoConstraints = false
        topHUD.addSubview(topHUDBlur)

        let row = UIStackView()
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = 8
        row.translatesAutoresizingMaskIntoConstraints = false
        topHUD.addSubview(row)

        configureIconButton(backButton, symbol: "chevron.backward", action: #selector(didTapBack))
        backButton.accessibilityLabel = "返回"

        titleLabel.font = .systemFont(ofSize: 15, weight: .semibold)
        titleLabel.textColor = .white
        titleLabel.lineBreakMode = .byTruncatingTail
        titleLabel.text = comic.title

        subtitleLabel.font = Theme.Font.tabularMeta(size: 12, weight: .medium)
        subtitleLabel.textColor = UIColor(white: 1, alpha: 0.72)
        subtitleLabel.lineBreakMode = .byTruncatingTail

        let titlesStack = UIStackView(arrangedSubviews: [titleLabel, subtitleLabel])
        titlesStack.axis = .vertical
        titlesStack.spacing = 2
        titlesStack.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)

        configureIconButton(topTOCButton, symbol: "list.bullet", action: #selector(didTapTOC))
        topTOCButton.accessibilityLabel = "章节目录"

        row.addArrangedSubview(backButton)
        row.addArrangedSubview(titlesStack)
        row.addArrangedSubview(topTOCButton)

        NSLayoutConstraint.activate([
            topHUD.topAnchor.constraint(equalTo: view.topAnchor),
            topHUD.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            topHUD.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            topHUDBlur.topAnchor.constraint(equalTo: topHUD.topAnchor),
            topHUDBlur.leadingAnchor.constraint(equalTo: topHUD.leadingAnchor),
            topHUDBlur.trailingAnchor.constraint(equalTo: topHUD.trailingAnchor),
            topHUDBlur.bottomAnchor.constraint(equalTo: topHUD.bottomAnchor),

            row.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 4),
            row.leadingAnchor.constraint(equalTo: topHUD.leadingAnchor, constant: 8),
            row.trailingAnchor.constraint(equalTo: topHUD.trailingAnchor, constant: -8),
            row.bottomAnchor.constraint(equalTo: topHUD.bottomAnchor, constant: -8),
            row.heightAnchor.constraint(greaterThanOrEqualToConstant: 44),
        ])
    }

    private func setupBottomHUD() {
        bottomHUD.clipsToBounds = true
        bottomHUD.applyContinuousCorners(Theme.Radius.sheet)
        bottomHUD.layer.maskedCorners = [.layerMinXMinYCorner, .layerMaxXMinYCorner]
        bottomHUD.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(bottomHUD)

        bottomHUDBlur.translatesAutoresizingMaskIntoConstraints = false
        bottomHUD.addSubview(bottomHUDBlur)

        let stack = UIStackView()
        stack.axis = .vertical
        stack.spacing = 14
        stack.translatesAutoresizingMaskIntoConstraints = false
        bottomHUD.addSubview(stack)

        // Row 1: Reading Mode Segmented Control
        modeSegment.selectedSegmentIndex = ComicReadingMode.allCases.firstIndex(of: readingMode) ?? 0
        modeSegment.selectedSegmentTintColor = accentColor
        modeSegment.setTitleTextAttributes([.foregroundColor: UIColor(white: 1, alpha: 0.72), .font: UIFont.systemFont(ofSize: 13, weight: .medium)], for: .normal)
        modeSegment.setTitleTextAttributes([.foregroundColor: UIColor.white, .font: UIFont.systemFont(ofSize: 13, weight: .semibold)], for: .selected)
        modeSegment.addTarget(self, action: #selector(handleReadingModeChanged), for: .valueChanged)

        // Row 2: Page Slider + Prev/Next Chapter
        var jumpConfig = UIButton.Configuration.plain()
        jumpConfig.image = UIImage(systemName: "arrow.turn.down.right", withConfiguration: UIImage.SymbolConfiguration(pointSize: 11, weight: .semibold))
        jumpConfig.imagePlacement = .trailing
        jumpConfig.imagePadding = 6
        jumpConfig.baseForegroundColor = UIColor(white: 1, alpha: 0.85)
        jumpConfig.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 12, bottom: 6, trailing: 12)
        jumpConfig.titleLineBreakMode = .byTruncatingMiddle
        pageJumpButton.configuration = jumpConfig
        pageJumpButton.accessibilityHint = "输入页码跳转"
        pageJumpButton.addTarget(self, action: #selector(didTapPageJump), for: .touchUpInside)

        let navRow = UIStackView()
        navRow.axis = .horizontal
        navRow.alignment = .center
        navRow.spacing = 10

        prevChapterButton.setTitle("上一话", for: .normal)
        prevChapterButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .semibold)
        prevChapterButton.tintColor = .white
        prevChapterButton.addTarget(self, action: #selector(didTapPrevChapter), for: .touchUpInside)

        pageSlider.minimumValue = 0
        pageSlider.maximumValue = 1
        pageSlider.minimumTrackTintColor = accentColor
        pageSlider.maximumTrackTintColor = UIColor(white: 1, alpha: 0.25)
        pageSlider.addTarget(self, action: #selector(handlePageSliderChanged), for: .valueChanged)
        pageSlider.addTarget(self, action: #selector(handlePageSliderEnded), for: [.touchUpInside, .touchUpOutside])

        nextChapterButton.setTitle("下一话", for: .normal)
        nextChapterButton.titleLabel?.font = .systemFont(ofSize: 13, weight: .semibold)
        nextChapterButton.tintColor = .white
        nextChapterButton.addTarget(self, action: #selector(didTapNextChapter), for: .touchUpInside)

        navRow.addArrangedSubview(prevChapterButton)
        navRow.addArrangedSubview(pageSlider)
        navRow.addArrangedSubview(nextChapterButton)

        // Row 3: Night Dimmer Slider
        let dimmerRow = UIStackView()
        dimmerRow.axis = .horizontal
        dimmerRow.alignment = .center
        dimmerRow.spacing = 10

        dimmerIconView.image = UIImage(systemName: "moon.fill", withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .medium))
        dimmerIconView.tintColor = UIColor(white: 1, alpha: 0.72)
        dimmerIconView.contentMode = .scaleAspectFit
        dimmerIconView.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            dimmerIconView.widthAnchor.constraint(equalToConstant: 20),
            dimmerIconView.heightAnchor.constraint(equalToConstant: 20),
        ])

        dimmerSlider.minimumValue = 0
        dimmerSlider.maximumValue = 0.75
        dimmerSlider.value = nightDimmer
        dimmerSlider.minimumTrackTintColor = accentColor
        dimmerSlider.maximumTrackTintColor = UIColor(white: 1, alpha: 0.25)
        dimmerSlider.accessibilityLabel = "夜间护眼暗度"
        dimmerSlider.addTarget(self, action: #selector(handleDimmerChanged), for: .valueChanged)

        dimmerValueLabel.font = Theme.Font.tabularMeta(size: 12, weight: .medium)
        dimmerValueLabel.textColor = UIColor(white: 1, alpha: 0.72)
        dimmerValueLabel.textAlignment = .right
        dimmerValueLabel.widthAnchor.constraint(equalToConstant: 42).isActive = true

        dimmerRow.addArrangedSubview(dimmerIconView)
        dimmerRow.addArrangedSubview(dimmerSlider)
        dimmerRow.addArrangedSubview(dimmerValueLabel)

        // Row 4: Action Buttons (TOC / Bookshelf)
        let actionsRow = UIStackView()
        actionsRow.axis = .horizontal
        actionsRow.distribution = .fillEqually
        actionsRow.spacing = 10

        configureBottomPill(tocActionButton, symbol: "list.bullet", title: "目录", action: #selector(didTapTOC))
        configureBottomPill(shelfActionButton, symbol: "star", title: "加入书架", action: #selector(didTapToggleShelf))

        actionsRow.addArrangedSubview(tocActionButton)
        actionsRow.addArrangedSubview(shelfActionButton)

        stack.addArrangedSubview(modeSegment)
        stack.addArrangedSubview(pageJumpButton)
        stack.addArrangedSubview(navRow)
        stack.addArrangedSubview(dimmerRow)
        stack.addArrangedSubview(actionsRow)

        NSLayoutConstraint.activate([
            bottomHUD.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            bottomHUD.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            bottomHUD.bottomAnchor.constraint(equalTo: view.bottomAnchor),

            bottomHUDBlur.topAnchor.constraint(equalTo: bottomHUD.topAnchor),
            bottomHUDBlur.leadingAnchor.constraint(equalTo: bottomHUD.leadingAnchor),
            bottomHUDBlur.trailingAnchor.constraint(equalTo: bottomHUD.trailingAnchor),
            bottomHUDBlur.bottomAnchor.constraint(equalTo: bottomHUD.bottomAnchor),

            stack.topAnchor.constraint(equalTo: bottomHUD.topAnchor, constant: 14),
            stack.leadingAnchor.constraint(equalTo: bottomHUD.leadingAnchor, constant: 18),
            stack.trailingAnchor.constraint(equalTo: bottomHUD.trailingAnchor, constant: -18),
            stack.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -12),
        ])
    }

    private func configureIconButton(_ button: UIButton, symbol: String, action: Selector) {
        var cfg = UIButton.Configuration.plain()
        cfg.image = UIImage(systemName: symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 16, weight: .semibold))
        cfg.baseForegroundColor = .white
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 10, leading: 10, bottom: 10, trailing: 10)
        button.configuration = cfg
        button.addTarget(self, action: action, for: .touchUpInside)
        NSLayoutConstraint.activate([
            button.widthAnchor.constraint(greaterThanOrEqualToConstant: 44),
            button.heightAnchor.constraint(greaterThanOrEqualToConstant: 44),
        ])
    }

    private func configureBottomPill(_ button: UIButton, symbol: String, title: String, action: Selector) {
        var cfg = UIButton.Configuration.filled()
        cfg.cornerStyle = .fixed
        cfg.background.cornerRadius = 11
        cfg.baseBackgroundColor = UIColor(white: 1, alpha: 0.12)
        cfg.baseForegroundColor = .white
        cfg.image = UIImage(systemName: symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .semibold))
        cfg.imagePadding = 6
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 10, leading: 8, bottom: 10, trailing: 8)
        cfg.attributedTitle = AttributedString(title, attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .semibold)]))
        button.configuration = cfg
        button.heightAnchor.constraint(equalToConstant: 42).isActive = true
        button.addTarget(self, action: action, for: .touchUpInside)
    }

    // MARK: - Data Loading

    private func loadDetailForTOC() {
        Task { [weak self] in
            guard let self else { return }
            if let loaded = try? await self.store.media().detail(for: self.comic) {
                self.detail = loaded
                if !self.store.usesMockData {
                    self.store.setCollected(loaded.collected, card: self.comic)
                    self.refreshShelfButton()
                }
            }
        }
    }

    private func loadChapter(chapterId: String, startAtLastPage: Bool = false) {
        flushProgress()
        loadToken += 1
        let token = loadToken
        pendingChapterId = chapterId
        isLoadingChapter = true
        showState(loading: true, message: "正在加载章节…")

        Task { [weak self] in
            guard let self else { return }
            do {
                let loaded = try await self.store.comicChapter(mode: self.comic.source, bookId: self.comic.id, chapterId: chapterId)
                guard token == self.loadToken else { return }
                self.applyChapter(loaded, startAtLastPage: startAtLastPage)
            } catch {
                guard token == self.loadToken else { return }
                self.isLoadingChapter = false
                self.showState(loading: false, message: "章节加载失败：\(error.localizedDescription)")
            }
        }
    }

    private func applyChapter(_ loaded: ComicChapterData, startAtLastPage: Bool) {
        isLoadingChapter = false
        chapter = loaded
        pages = loaded.pages
        measuredAspects.removeAll()
        lastSavedKey = ""
        hasAppliedInitialScroll = false

        if pages.isEmpty {
            showState(loading: false, message: "本章暂无图片页面")
        } else {
            hideStateOverlay()
        }

        let initialPage: Int
        if startAtLastPage {
            initialPage = max(0, pages.count - 1)
        } else if loaded.pageIndex > 0, loaded.pageIndex < pages.count {
            initialPage = loaded.pageIndex
        } else {
            initialPage = 0
        }
        currentPageIndex = initialPage

        webtoonZoomScrollView.zoomScale = 1.0
        webtoonCollectionView.isScrollEnabled = true
        webtoonCollectionView.reloadData()
        pagedCollectionView.reloadData()

        updateHUDLabels()
        if !pages.isEmpty {
            view.layoutIfNeeded()
            scrollToPage(currentPageIndex, animated: false)
            hasAppliedInitialScroll = true
            prefetchAhead(from: currentPageIndex)
            scheduleProgressSave()
        }
    }

    private func showState(loading: Bool, message: String) {
        stateOverlay.isHidden = false
        if loading {
            loadingSpinner.startAnimating()
        } else {
            loadingSpinner.stopAnimating()
        }
        stateLabel.text = message
        retryButton.isHidden = loading
    }

    private func hideStateOverlay() {
        loadingSpinner.stopAnimating()
        stateOverlay.isHidden = true
    }

    // MARK: - Reading Mode & Page Indexing

    private func applyReadingModeVisibility() {
        let isWebtoon = readingMode == .webtoon
        webtoonZoomScrollView.isHidden = !isWebtoon
        pagedCollectionView.isHidden = isWebtoon
        if !isWebtoon {
            webtoonZoomScrollView.zoomScale = 1.0
            webtoonCollectionView.isScrollEnabled = true
        }
        modeSegment.selectedSegmentIndex = ComicReadingMode.allCases.firstIndex(of: readingMode) ?? 0
    }

    private func displayIndex(forLogical pageIdx: Int) -> Int {
        guard !pages.isEmpty else { return 0 }
        let clamped = min(max(0, pageIdx), pages.count - 1)
        return readingMode == .pagedRTL ? (pages.count - 1 - clamped) : clamped
    }

    private func logicalIndex(forDisplay displayIdx: Int) -> Int {
        guard !pages.isEmpty else { return 0 }
        let clamped = min(max(0, displayIdx), pages.count - 1)
        return readingMode == .pagedRTL ? (pages.count - 1 - clamped) : clamped
    }

    private func scrollToPage(_ pageIdx: Int, animated: Bool) {
        guard !pages.isEmpty else { return }
        let clamped = min(max(0, pageIdx), pages.count - 1)

        if readingMode == .webtoon {
            let indexPath = IndexPath(item: clamped, section: 0)
            webtoonCollectionView.scrollToItem(at: indexPath, at: .top, animated: animated)
        } else {
            let dIdx = displayIndex(forLogical: clamped)
            let pageWidth = pagedCollectionView.bounds.width
            if pageWidth > 0 {
                pagedCollectionView.setContentOffset(CGPoint(x: CGFloat(dIdx) * pageWidth, y: 0), animated: animated)
            } else {
                pagedCollectionView.scrollToItem(at: IndexPath(item: dIdx, section: 0), at: .centeredHorizontally, animated: animated)
            }
        }
        currentPageIndex = clamped // scrolling may have read another one off the strip, below a short page
        updateHUDLabels()
        prefetchAhead(from: clamped)
    }

    private func prefetchAhead(from pageIdx: Int) {
        guard !pages.isEmpty else { return }
        let start = min(pageIdx + 1, pages.count)
        let end = min(pageIdx + 4, pages.count)
        guard start < end else { return }
        let urls = pages[start..<end].compactMap(resolvedURL(for:))
        guard !urls.isEmpty else { return }
        Task(priority: .utility) {
            await ImagePipeline.shared.prefetch(urls: urls)
        }
    }

    private func resolvedURL(for page: ComicPageData) -> URL? {
        guard !page.url.isEmpty else { return nil }
        if let url = URL(string: page.url), url.scheme != nil {
            return url
        }
        return store.coreClient?.tokenizedURL(page.url)
    }

    // MARK: - HUD & Progress

    private func setHUDVisible(_ visible: Bool, animated: Bool) {
        isHUDVisible = visible
        let changes = {
            self.topHUD.alpha = visible ? 1 : 0
            self.topHUD.transform = visible ? .identity : CGAffineTransform(translationX: 0, y: -16)
            self.bottomHUD.alpha = visible ? 1 : 0
            self.bottomHUD.transform = visible ? .identity : CGAffineTransform(translationX: 0, y: 20)
            self.miniStatusPill.alpha = visible ? 0 : 1
            self.setNeedsStatusBarAppearanceUpdate()
        }
        if animated {
            UIView.animate(withDuration: 0.22, delay: 0, options: [.curveEaseOut, .beginFromCurrentState], animations: changes)
        } else {
            changes()
        }
    }

    private func updateHUDLabels() {
        let bookTitle = (chapter?.bookTitle.isEmpty == false ? chapter?.bookTitle : nil) ?? comic.title
        let chapterTitle = chapter?.title.isEmpty == false ? (chapter?.title ?? "") : "加载中"
        let total = pages.count
        let humanPage = total > 0 ? (currentPageIndex + 1) : 0

        titleLabel.text = bookTitle
        subtitleLabel.text = total > 0 ? "\(chapterTitle) · \(humanPage) / \(total)" : chapterTitle
        showPageReadout(total > 0 ? "\(chapterTitle)   \(humanPage) / \(total) 页" : chapterTitle)
        pageJumpButton.isEnabled = total > 1
        miniStatusLabel.text = total > 0 ? "\(chapterTitle) · \(humanPage)/\(total)" : chapterTitle

        pageSlider.minimumValue = 0
        pageSlider.maximumValue = Float(max(total - 1, 1))
        pageSlider.isEnabled = total > 1
        if !pageSlider.isTracking {
            pageSlider.value = Float(min(currentPageIndex, max(total - 1, 0)))
        }

        let hasPrev = !(chapter?.prevId.isEmpty ?? true)
        let hasNext = !(chapter?.nextId.isEmpty ?? true)
        prevChapterButton.isEnabled = hasPrev
        prevChapterButton.alpha = hasPrev ? 1.0 : 0.4
        nextChapterButton.isEnabled = hasNext
        nextChapterButton.alpha = hasNext ? 1.0 : 0.4
    }

    private func showPageReadout(_ text: String) {
        pageJumpButton.configuration?.attributedTitle = AttributedString(
            text, attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 12, weight: .semibold)])
        )
    }

    private func applyDimmerVisual() {
        dimmerOverlay.alpha = CGFloat(nightDimmer)
        dimmerValueLabel.text = "\(Int(round(nightDimmer * 100)))%"
    }

    private func refreshShelfButton() {
        let collected = store.isCollected(comic)
        var cfg = shelfActionButton.configuration
        cfg?.image = UIImage(
            systemName: collected ? "star.fill" : "star",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 13, weight: .semibold)
        )
        cfg?.baseForegroundColor = collected ? UIColor(hex: 0xFFCA4B) : .white
        cfg?.attributedTitle = AttributedString(
            collected ? "已在书架" : "加入书架",
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .semibold)])
        )
        shelfActionButton.configuration = cfg
    }

    private func scheduleProgressSave() {
        guard let chapter, !chapter.chapterId.isEmpty, !pages.isEmpty else { return }
        progressSaveTask?.cancel()
        progressSaveTask = Task { [weak self] in
            try? await Task.sleepCompat(milliseconds: 1200)
            guard !Task.isCancelled, let self else { return }
            self.flushProgress()
        }
    }

    private func flushProgress() {
        progressSaveTask?.cancel()
        progressSaveTask = nil
        guard let chapter, !chapter.chapterId.isEmpty, !pages.isEmpty else { return }
        let clampedPage = min(max(0, currentPageIndex), pages.count - 1)
        let fraction = pages.count > 1 ? Double(clampedPage) / Double(pages.count - 1) : 1.0
        let key = "\(chapter.chapterId)#\(clampedPage)"
        guard key != lastSavedKey else { return }
        lastSavedKey = key

        let request = ComicProgressRequest(
            bookId: chapter.bookId.isEmpty ? comic.id : chapter.bookId,
            chapterId: chapter.chapterId,
            chapterTitle: chapter.title,
            chapterIndex: chapter.index,
            pageIndex: clampedPage,
            totalPages: pages.count,
            scrollFraction: fraction
        )
        let mode = comic.source
        let store = self.store
        Task {
            try? await store.saveComicProgress(mode: mode, request)
        }
    }

    // MARK: - Actions

    @objc private func didTapBack() {
        flushProgress()
        if let nav = navigationController, nav.viewControllers.first !== self {
            nav.popViewController(animated: true)
        } else {
            dismiss(animated: true)
        }
    }

    @objc private func didTapRetry() {
        loadChapter(chapterId: pendingChapterId ?? "")
    }

    @objc private func handleReadingModeChanged() {
        let idx = modeSegment.selectedSegmentIndex
        guard ComicReadingMode.allCases.indices.contains(idx) else { return }
        let nextMode = ComicReadingMode.allCases[idx]
        guard nextMode != readingMode else { return }
        readingMode = nextMode
        UserDefaults.standard.set(nextMode.rawValue, forKey: DefaultsKey.readingMode)
        applyReadingModeVisibility()
        if readingMode == .webtoon {
            webtoonCollectionView.reloadData()
        } else {
            pagedCollectionView.reloadData()
        }
        view.layoutIfNeeded()
        scrollToPage(currentPageIndex, animated: false)
    }

    @objc private func handlePageSliderChanged() {
        let target = Int(round(pageSlider.value))
        guard !pages.isEmpty else { return }
        let clamped = min(max(0, target), pages.count - 1)
        let chapterTitle = chapter?.title ?? ""
        showPageReadout("\(chapterTitle)   \(clamped + 1) / \(pages.count) 页")
    }

    @objc private func handlePageSliderEnded() {
        let target = Int(round(pageSlider.value))
        scrollToPage(target, animated: false)
        scheduleProgressSave()
    }

    @objc private func didTapPageJump() {
        let alert = UIAlertController(title: "跳转到第几页", message: "1 - \(pages.count)，当前第 \(currentPageIndex + 1) 页", preferredStyle: .alert)
        alert.addTextField { field in
            field.placeholder = "页码"
            field.keyboardType = .numberPad
        }
        let go = UIAlertAction(title: "跳转", style: .default) { [weak self, weak alert] _ in
            guard let number = Int(alert?.textFields?.first?.text ?? "") else { return }
            self?.goToPage(number: number)
        }
        alert.addAction(UIAlertAction(title: "取消", style: .cancel))
        alert.addAction(go)
        alert.preferredAction = go
        present(alert, animated: true)
    }

    /// Shows the page numbered from 1, or the nearest there is.
    func goToPage(number: Int) {
        scrollToPage(number - 1, animated: false)
        scheduleProgressSave()
    }

    @objc private func handleDimmerChanged() {
        nightDimmer = min(max(dimmerSlider.value, 0), 0.75)
        UserDefaults.standard.set(nightDimmer, forKey: DefaultsKey.nightDimmer)
        applyDimmerVisual()
    }

    @objc private func didTapPrevChapter() {
        guard let prevId = chapter?.prevId, !prevId.isEmpty else {
            ToastPresenter.show("已经是第一话了", in: self)
            return
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        loadChapter(chapterId: prevId, startAtLastPage: false)
    }

    @objc private func didTapNextChapter() {
        guard let nextId = chapter?.nextId, !nextId.isEmpty else {
            ToastPresenter.show("已经是最新一话了", in: self)
            return
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        loadChapter(chapterId: nextId, startAtLastPage: false)
    }

    @objc private func didTapToggleShelf() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        let wanted = !store.isCollected(comic)
        Task { [weak self] in
            guard let self else { return }
            do {
                try await self.store.setCollectedRemotely(wanted, card: self.comic)
                ToastPresenter.show(wanted ? "已加入书架" : "已移出书架", in: self)
            } catch {
                ToastPresenter.show("操作失败：\(error.localizedDescription)", in: self)
            }
            self.refreshShelfButton()
        }
    }

    @objc private func didTapTOC() {
        let routes = detail?.routes ?? []
        if routes.isEmpty {
            ToastPresenter.show("章节目录加载中，请稍候", in: self)
            loadDetailForTOC()
            return
        }
        let sheetVC = ComicTOCSheetController(
            bookTitle: chapter?.bookTitle.isEmpty == false ? (chapter?.bookTitle ?? comic.title) : comic.title,
            routes: routes,
            currentChapterId: chapter?.chapterId ?? "",
            accentColor: accentColor
        ) { [weak self] episode in
            self?.loadChapter(chapterId: episode.id, startAtLastPage: false)
        }
        let nav = UINavigationController(rootViewController: sheetVC)
        if let sheet = nav.sheetPresentationController {
            sheet.detents = [.medium(), .large()]
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = Theme.Radius.sheet
        }
        present(nav, animated: true)
    }

    @objc private func handleWebtoonSingleTap(_ gesture: UITapGestureRecognizer) {
        setHUDVisible(!isHUDVisible, animated: true)
    }

    @objc private func handleWebtoonDoubleTap(_ gesture: UITapGestureRecognizer) {
        if webtoonZoomScrollView.zoomScale > 1.05 {
            webtoonZoomScrollView.setZoomScale(1.0, animated: true)
        } else {
            let point = gesture.location(in: webtoonZoomContent)
            let scale: CGFloat = 2.2
            let w = webtoonZoomScrollView.bounds.width / scale
            let h = webtoonZoomScrollView.bounds.height / scale
            let rect = CGRect(x: point.x - w / 2, y: point.y - h / 2, width: w, height: h)
            webtoonZoomScrollView.zoom(to: rect, animated: true)
        }
    }

    private func handlePagedTap(zone: TapZone) {
        if isHUDVisible {
            setHUDVisible(false, animated: true)
            return
        }
        switch zone {
        case .center:
            setHUDVisible(true, animated: true)
        case .left:
            if readingMode == .pagedRTL {
                turnPage(delta: +1)
            } else {
                turnPage(delta: -1)
            }
        case .right:
            if readingMode == .pagedRTL {
                turnPage(delta: -1)
            } else {
                turnPage(delta: +1)
            }
        }
    }

    private func turnPage(delta: Int) {
        guard !pages.isEmpty else { return }
        let target = currentPageIndex + delta
        if target >= 0 && target < pages.count {
            scrollToPage(target, animated: true)
            scheduleProgressSave()
        } else if delta > 0 {
            if let nextId = chapter?.nextId, !nextId.isEmpty {
                loadChapter(chapterId: nextId, startAtLastPage: false)
            } else {
                ToastPresenter.show("已经是最后一页了", in: self)
            }
        } else {
            if let prevId = chapter?.prevId, !prevId.isEmpty {
                loadChapter(chapterId: prevId, startAtLastPage: true)
            } else {
                ToastPresenter.show("已经是第一页了", in: self)
            }
        }
    }

    private func recordMeasuredImageSize(_ size: CGSize, forPageIndex index: Int) {
        guard size.width > 1, size.height > 1 else { return }
        let aspect = size.height / size.width
        let existing = measuredAspects[index]
        if let existing, abs(existing - aspect) < 0.01 { return }
        measuredAspects[index] = aspect
        if readingMode == .webtoon {
            webtoonCollectionView.collectionViewLayout.invalidateLayout()
        }
    }

    private func pageAspectHeightToWidth(at index: Int) -> CGFloat {
        if let measured = measuredAspects[index] {
            return measured
        }
        if pages.indices.contains(index) {
            let p = pages[index]
            if p.width > 0, p.height > 0 {
                return CGFloat(p.height) / CGFloat(p.width)
            }
        }
        return 1.45
    }
}

// MARK: - UICollectionViewDataSource, Delegate, FlowLayout, Prefetching

extension ComicReaderViewController: UICollectionViewDataSource, UICollectionViewDelegateFlowLayout, UICollectionViewDataSourcePrefetching, UIGestureRecognizerDelegate {

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
        if gestureRecognizer === webtoonSingleTap {
            if let touched = touch.view, touched is UIControl {
                return false
            }
        }
        return true
    }

    func collectionView(_ collectionView: UICollectionView, numberOfItemsInSection section: Int) -> Int {
        pages.count
    }

    func collectionView(_ collectionView: UICollectionView, cellForItemAt indexPath: IndexPath) -> UICollectionViewCell {
        if collectionView === webtoonCollectionView {
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: ComicWebtoonCell.reuseId,
                for: indexPath
            ) as? ComicWebtoonCell else { return UICollectionViewCell() }
            let idx = indexPath.item
            let url = pages.indices.contains(idx) ? resolvedURL(for: pages[idx]) : nil
            cell.configure(pageNumber: idx + 1, url: url) { [weak self] size in
                self?.recordMeasuredImageSize(size, forPageIndex: idx)
            }
            return cell
        } else {
            guard let cell = collectionView.dequeueReusableCell(
                withReuseIdentifier: ComicPagedCell.reuseId,
                for: indexPath
            ) as? ComicPagedCell else { return UICollectionViewCell() }
            let logical = logicalIndex(forDisplay: indexPath.item)
            let url = pages.indices.contains(logical) ? resolvedURL(for: pages[logical]) : nil
            cell.configure(pageNumber: logical + 1, url: url) { [weak self] zone in
                self?.handlePagedTap(zone: zone)
            }
            return cell
        }
    }

    func collectionView(
        _ collectionView: UICollectionView,
        viewForSupplementaryElementOfKind kind: String,
        at indexPath: IndexPath
    ) -> UICollectionReusableView {
        guard collectionView === webtoonCollectionView,
              kind == UICollectionView.elementKindSectionFooter,
              let footer = collectionView.dequeueReusableSupplementaryView(
                  ofKind: kind,
                  withReuseIdentifier: ComicChapterFooterView.reuseId,
                  for: indexPath
              ) as? ComicChapterFooterView else {
            return UICollectionReusableView()
        }
        footer.configure(
            chapterTitle: chapter?.title ?? "",
            hasPrev: !(chapter?.prevId.isEmpty ?? true),
            hasNext: !(chapter?.nextId.isEmpty ?? true),
            accent: accentColor,
            onPrev: { [weak self] in self?.didTapPrevChapter() },
            onNext: { [weak self] in self?.didTapNextChapter() }
        )
        return footer
    }

    func collectionView(
        _ collectionView: UICollectionView,
        layout collectionViewLayout: UICollectionViewLayout,
        sizeForItemAt indexPath: IndexPath
    ) -> CGSize {
        if collectionView === webtoonCollectionView {
            let width = max(collectionView.bounds.width, 1)
            let ratio = min(max(pageAspectHeightToWidth(at: indexPath.item), 0.25), 8.0)
            return CGSize(width: width, height: ceil(width * ratio))
        }
        return CGSize(width: max(collectionView.bounds.width, 1), height: max(collectionView.bounds.height, 1))
    }

    func collectionView(
        _ collectionView: UICollectionView,
        layout collectionViewLayout: UICollectionViewLayout,
        referenceSizeForFooterInSection section: Int
    ) -> CGSize {
        guard collectionView === webtoonCollectionView, !pages.isEmpty else { return .zero }
        return CGSize(width: max(collectionView.bounds.width, 1), height: 150)
    }

    func collectionView(_ collectionView: UICollectionView, prefetchItemsAt indexPaths: [IndexPath]) {
        let urls: [URL] = indexPaths.compactMap { ip in
            let logical = (collectionView === pagedCollectionView) ? logicalIndex(forDisplay: ip.item) : ip.item
            guard pages.indices.contains(logical) else { return nil }
            return resolvedURL(for: pages[logical])
        }
        guard !urls.isEmpty else { return }
        Task(priority: .utility) {
            await ImagePipeline.shared.prefetch(urls: urls)
        }
    }

    // MARK: - UIScrollViewDelegate

    func viewForZooming(in scrollView: UIScrollView) -> UIView? {
        scrollView === webtoonZoomScrollView ? webtoonZoomContent : nil
    }

    func scrollViewDidZoom(_ scrollView: UIScrollView) {
        if scrollView === webtoonZoomScrollView {
            webtoonCollectionView.isScrollEnabled = scrollView.zoomScale <= 1.02
        }
    }

    func scrollViewDidEndZooming(_ scrollView: UIScrollView, with view: UIView?, atScale scale: CGFloat) {
        if scrollView === webtoonZoomScrollView {
            webtoonCollectionView.isScrollEnabled = scale <= 1.02
        }
    }

    func scrollViewWillBeginDragging(_ scrollView: UIScrollView) {
        if (scrollView === webtoonCollectionView || scrollView === pagedCollectionView), isHUDVisible {
            setHUDVisible(false, animated: true)
        }
    }

    func scrollViewDidScroll(_ scrollView: UIScrollView) {
        guard !pages.isEmpty, scrollView === activePages, isLaidOut else { return }
        if scrollView === webtoonCollectionView {
            let centerPoint = CGPoint(
                x: webtoonCollectionView.bounds.midX,
                y: webtoonCollectionView.contentOffset.y + webtoonCollectionView.bounds.height * 0.35
            )
            if let ip = webtoonCollectionView.indexPathForItem(at: centerPoint), ip.item != currentPageIndex {
                currentPageIndex = ip.item
                updateHUDLabels()
                prefetchAhead(from: currentPageIndex)
                scheduleProgressSave()
            }
        } else {
            let width = pagedCollectionView.bounds.width
            guard width > 0 else { return }
            let dIdx = Int(round(pagedCollectionView.contentOffset.x / width))
            let logical = logicalIndex(forDisplay: dIdx)
            if logical != currentPageIndex {
                currentPageIndex = logical
                updateHUDLabels()
                prefetchAhead(from: currentPageIndex)
                scheduleProgressSave()
            }
        }
    }
}

// MARK: - Webtoon Page Cell

@MainActor
private final class ComicWebtoonCell: UICollectionViewCell {
    static let reuseId = "ComicWebtoonCell"

    private let imageView = UIImageView()
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let placeholderLabel = UILabel()
    private let retryButton = UIButton(type: .system)

    private var currentURL: URL?
    private var loadTask: Task<Void, Never>?
    private var onImageLoaded: ((CGSize) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .black
        contentView.backgroundColor = .black

        imageView.contentMode = .scaleAspectFill
        imageView.clipsToBounds = true
        imageView.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(imageView)

        spinner.color = UIColor(white: 1, alpha: 0.6)
        spinner.hidesWhenStopped = true

        placeholderLabel.font = Theme.Font.tabularMeta(size: 13, weight: .medium)
        placeholderLabel.textColor = UIColor(white: 1, alpha: 0.45)
        placeholderLabel.textAlignment = .center

        var cfg = UIButton.Configuration.tinted()
        cfg.cornerStyle = .capsule
        cfg.title = "重试"
        cfg.baseForegroundColor = .white
        cfg.baseBackgroundColor = UIColor(white: 1, alpha: 0.2)
        retryButton.configuration = cfg
        retryButton.isHidden = true
        retryButton.addTarget(self, action: #selector(didTapRetry), for: .touchUpInside)

        let stack = UIStackView(arrangedSubviews: [spinner, placeholderLabel, retryButton])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 8
        stack.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(stack)

        NSLayoutConstraint.activate([
            imageView.topAnchor.constraint(equalTo: contentView.topAnchor),
            imageView.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            imageView.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            imageView.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            stack.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func prepareForReuse() {
        super.prepareForReuse()
        loadTask?.cancel()
        loadTask = nil
        currentURL = nil
        imageView.image = nil
        spinner.stopAnimating()
        placeholderLabel.isHidden = true
        retryButton.isHidden = true
    }

    func configure(pageNumber: Int, url: URL?, onImageLoaded: @escaping (CGSize) -> Void) {
        self.onImageLoaded = onImageLoaded
        self.currentURL = url
        placeholderLabel.text = "第 \(pageNumber) 页"
        loadImage(url: url)
    }

    private func loadImage(url: URL?) {
        loadTask?.cancel()
        retryButton.isHidden = true
        guard let url else {
            imageView.image = nil
            spinner.stopAnimating()
            placeholderLabel.isHidden = false
            return
        }
        if let cached = ImagePipeline.shared.cachedImage(for: url) {
            imageView.image = cached
            spinner.stopAnimating()
            placeholderLabel.isHidden = true
            onImageLoaded?(cached.size)
            return
        }
        imageView.image = nil
        placeholderLabel.isHidden = false
        spinner.startAnimating()
        loadTask = Task { [weak self] in
            do {
                let image = try await ImagePipeline.shared.image(for: url)
                guard !Task.isCancelled, let self, self.currentURL == url else { return }
                self.imageView.image = image
                self.spinner.stopAnimating()
                self.placeholderLabel.isHidden = true
                self.onImageLoaded?(image.size)
            } catch {
                guard !Task.isCancelled, let self, self.currentURL == url else { return }
                self.spinner.stopAnimating()
                self.placeholderLabel.isHidden = false
                self.retryButton.isHidden = false
            }
        }
    }

    @objc private func didTapRetry() {
        loadImage(url: currentURL)
    }
}

// MARK: - Paged Zoomable Cell (LTR / RTL)

@MainActor
private final class ComicPagedCell: UICollectionViewCell, UIScrollViewDelegate {
    static let reuseId = "ComicPagedCell"

    private let scrollView = UIScrollView()
    private let imageView = UIImageView()
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let placeholderLabel = UILabel()
    private let retryButton = UIButton(type: .system)

    private var currentURL: URL?
    private var loadTask: Task<Void, Never>?
    private var onZoneTap: ((ComicReaderViewController.TapZone) -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .black
        contentView.backgroundColor = .black

        scrollView.backgroundColor = .black
        scrollView.minimumZoomScale = 1.0
        scrollView.maximumZoomScale = 3.5
        scrollView.bouncesZoom = true
        scrollView.showsHorizontalScrollIndicator = false
        scrollView.showsVerticalScrollIndicator = false
        scrollView.contentInsetAdjustmentBehavior = .never
        scrollView.delegate = self
        scrollView.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(scrollView)

        imageView.contentMode = .scaleAspectFit
        imageView.backgroundColor = .black
        scrollView.addSubview(imageView)

        spinner.color = UIColor(white: 1, alpha: 0.65)
        spinner.hidesWhenStopped = true

        placeholderLabel.font = Theme.Font.tabularMeta(size: 13, weight: .medium)
        placeholderLabel.textColor = UIColor(white: 1, alpha: 0.48)
        placeholderLabel.textAlignment = .center

        var cfg = UIButton.Configuration.tinted()
        cfg.cornerStyle = .capsule
        cfg.title = "重试"
        cfg.baseForegroundColor = .white
        cfg.baseBackgroundColor = UIColor(white: 1, alpha: 0.2)
        retryButton.configuration = cfg
        retryButton.isHidden = true
        retryButton.addTarget(self, action: #selector(didTapRetry), for: .touchUpInside)

        let stack = UIStackView(arrangedSubviews: [spinner, placeholderLabel, retryButton])
        stack.axis = .vertical
        stack.alignment = .center
        stack.spacing = 8
        stack.translatesAutoresizingMaskIntoConstraints = false
        contentView.addSubview(stack)

        let doubleTap = UITapGestureRecognizer(target: self, action: #selector(handleDoubleTap(_:)))
        doubleTap.numberOfTapsRequired = 2
        scrollView.addGestureRecognizer(doubleTap)

        let singleTap = UITapGestureRecognizer(target: self, action: #selector(handleSingleTap(_:)))
        singleTap.numberOfTapsRequired = 1
        singleTap.require(toFail: doubleTap)
        scrollView.addGestureRecognizer(singleTap)

        NSLayoutConstraint.activate([
            scrollView.topAnchor.constraint(equalTo: contentView.topAnchor),
            scrollView.leadingAnchor.constraint(equalTo: contentView.leadingAnchor),
            scrollView.trailingAnchor.constraint(equalTo: contentView.trailingAnchor),
            scrollView.bottomAnchor.constraint(equalTo: contentView.bottomAnchor),

            stack.centerXAnchor.constraint(equalTo: contentView.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: contentView.centerYAnchor),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if scrollView.zoomScale <= 1.001 {
            imageView.frame = scrollView.bounds
            scrollView.contentSize = scrollView.bounds.size
        }
    }

    override func prepareForReuse() {
        super.prepareForReuse()
        loadTask?.cancel()
        loadTask = nil
        currentURL = nil
        scrollView.zoomScale = 1.0
        imageView.image = nil
        spinner.stopAnimating()
        placeholderLabel.isHidden = true
        retryButton.isHidden = true
    }

    func configure(pageNumber: Int, url: URL?, onZoneTap: @escaping (ComicReaderViewController.TapZone) -> Void) {
        self.onZoneTap = onZoneTap
        self.currentURL = url
        scrollView.zoomScale = 1.0
        imageView.frame = scrollView.bounds
        placeholderLabel.text = "第 \(pageNumber) 页"
        loadImage(url: url)
    }

    private func loadImage(url: URL?) {
        loadTask?.cancel()
        retryButton.isHidden = true
        guard let url else {
            imageView.image = nil
            spinner.stopAnimating()
            placeholderLabel.isHidden = false
            return
        }
        if let cached = ImagePipeline.shared.cachedImage(for: url) {
            imageView.image = cached
            spinner.stopAnimating()
            placeholderLabel.isHidden = true
            return
        }
        imageView.image = nil
        placeholderLabel.isHidden = false
        spinner.startAnimating()
        loadTask = Task { [weak self] in
            do {
                let image = try await ImagePipeline.shared.image(for: url)
                guard !Task.isCancelled, let self, self.currentURL == url else { return }
                self.imageView.image = image
                self.spinner.stopAnimating()
                self.placeholderLabel.isHidden = true
            } catch {
                guard !Task.isCancelled, let self, self.currentURL == url else { return }
                self.spinner.stopAnimating()
                self.placeholderLabel.isHidden = false
                self.retryButton.isHidden = false
            }
        }
    }

    func viewForZooming(in scrollView: UIScrollView) -> UIView? {
        imageView
    }

    @objc private func didTapRetry() {
        loadImage(url: currentURL)
    }

    @objc private func handleDoubleTap(_ gesture: UITapGestureRecognizer) {
        if scrollView.zoomScale > 1.05 {
            scrollView.setZoomScale(1.0, animated: true)
        } else {
            let point = gesture.location(in: imageView)
            let scale: CGFloat = 2.2
            let w = scrollView.bounds.width / scale
            let h = scrollView.bounds.height / scale
            scrollView.zoom(to: CGRect(x: point.x - w / 2, y: point.y - h / 2, width: w, height: h), animated: true)
        }
    }

    @objc private func handleSingleTap(_ gesture: UITapGestureRecognizer) {
        let x = gesture.location(in: contentView).x
        let width = max(contentView.bounds.width, 1)
        if x < width * 0.28 {
            onZoneTap?(.left)
        } else if x > width * 0.72 {
            onZoneTap?(.right)
        } else {
            onZoneTap?(.center)
        }
    }
}

// MARK: - Webtoon Seamless Chapter Footer

@MainActor
private final class ComicChapterFooterView: UICollectionReusableView {
    static let reuseId = "ComicChapterFooterView"

    private let titleLabel = UILabel()
    private let prevButton = UIButton(type: .system)
    private let nextButton = UIButton(type: .system)
    private var onPrev: (() -> Void)?
    private var onNext: (() -> Void)?

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .black

        titleLabel.font = .systemFont(ofSize: 13, weight: .medium)
        titleLabel.textColor = UIColor(white: 1, alpha: 0.56)
        titleLabel.textAlignment = .center

        prevButton.addTarget(self, action: #selector(didTapPrev), for: .touchUpInside)
        nextButton.addTarget(self, action: #selector(didTapNext), for: .touchUpInside)

        let buttons = UIStackView(arrangedSubviews: [prevButton, nextButton])
        buttons.axis = .horizontal
        buttons.distribution = .fillEqually
        buttons.spacing = 12

        let stack = UIStackView(arrangedSubviews: [titleLabel, buttons])
        stack.axis = .vertical
        stack.spacing = 14
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)

        NSLayoutConstraint.activate([
            stack.centerYAnchor.constraint(equalTo: centerYAnchor),
            stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 24),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -24),
            prevButton.heightAnchor.constraint(equalToConstant: 44),
            nextButton.heightAnchor.constraint(equalToConstant: 44),
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    func configure(
        chapterTitle: String,
        hasPrev: Bool,
        hasNext: Bool,
        accent: UIColor,
        onPrev: @escaping () -> Void,
        onNext: @escaping () -> Void
    ) {
        self.onPrev = onPrev
        self.onNext = onNext
        titleLabel.text = chapterTitle.isEmpty ? "本话已读完" : "「\(chapterTitle)」已读完"

        var prevCfg = UIButton.Configuration.filled()
        prevCfg.cornerStyle = .capsule
        prevCfg.baseBackgroundColor = UIColor(white: 1, alpha: 0.14)
        prevCfg.baseForegroundColor = .white
        prevCfg.title = "上一话"
        prevButton.configuration = prevCfg
        prevButton.isEnabled = hasPrev
        prevButton.alpha = hasPrev ? 1 : 0.4

        var nextCfg = UIButton.Configuration.filled()
        nextCfg.cornerStyle = .capsule
        nextCfg.baseBackgroundColor = hasNext ? accent : UIColor(white: 1, alpha: 0.12)
        nextCfg.baseForegroundColor = .white
        nextCfg.title = hasNext ? "继续看下一话" : "已是最新话"
        nextButton.configuration = nextCfg
        nextButton.isEnabled = hasNext
        nextButton.alpha = hasNext ? 1 : 0.5
    }

    @objc private func didTapPrev() { onPrev?() }
    @objc private func didTapNext() { onNext?() }
}

// MARK: - Chapter TOC Sheet (Grouped Routes)

@MainActor
private final class ComicTOCSheetController: UIViewController, UITableViewDataSource, UITableViewDelegate {

    private let bookTitle: String
    private let routes: [MediaRoute]
    private let currentChapterId: String
    private let accentColor: UIColor
    private let onSelect: (EpisodeItem) -> Void

    private var selectedRouteIndex: Int = 0
    private var isReversed: Bool = false

    private let routeControl = UISegmentedControl()
    private let tableView = UITableView(frame: .zero, style: .plain)

    private var currentEpisodes: [EpisodeItem] {
        guard routes.indices.contains(selectedRouteIndex) else { return [] }
        let base = routes[selectedRouteIndex].episodes
        return isReversed ? Array(base.reversed()) : base
    }

    init(
        bookTitle: String,
        routes: [MediaRoute],
        currentChapterId: String,
        accentColor: UIColor,
        onSelect: @escaping (EpisodeItem) -> Void
    ) {
        self.bookTitle = bookTitle
        self.routes = routes
        self.currentChapterId = currentChapterId
        self.accentColor = accentColor
        self.onSelect = onSelect
        super.init(nibName: nil, bundle: nil)
        if let hit = routes.firstIndex(where: { $0.episodes.contains(where: { $0.id == currentChapterId }) }) {
            selectedRouteIndex = hit
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.canvas
        navigationItem.title = "目录 · \(bookTitle)"
        navigationItem.leftBarButtonItem = UIBarButtonItem(title: "关闭", style: .plain, target: self, action: #selector(didTapClose))
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: "倒序", style: .plain, target: self, action: #selector(didTapToggleOrder))

        var topAnchorView: NSLayoutYAxisAnchor = view.safeAreaLayoutGuide.topAnchor
        if routes.count > 1 {
            for (idx, route) in routes.enumerated() {
                routeControl.insertSegment(withTitle: route.name.isEmpty ? "分组 \(idx + 1)" : route.name, at: idx, animated: false)
            }
            routeControl.selectedSegmentIndex = selectedRouteIndex
            routeControl.addTarget(self, action: #selector(didChangeRoute), for: .valueChanged)
            routeControl.translatesAutoresizingMaskIntoConstraints = false
            view.addSubview(routeControl)
            NSLayoutConstraint.activate([
                routeControl.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor, constant: 10),
                routeControl.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 16),
                routeControl.trailingAnchor.constraint(equalTo: view.trailingAnchor, constant: -16),
            ])
            topAnchorView = routeControl.bottomAnchor
        }

        tableView.backgroundColor = Theme.canvas
        tableView.dataSource = self
        tableView.delegate = self
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "ChapterCell")
        tableView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(tableView)

        NSLayoutConstraint.activate([
            tableView.topAnchor.constraint(equalTo: topAnchorView, constant: routes.count > 1 ? 10 : 0),
            tableView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            tableView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            tableView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    @objc private func didTapClose() {
        dismiss(animated: true)
    }

    @objc private func didTapToggleOrder() {
        isReversed.toggle()
        navigationItem.rightBarButtonItem?.title = isReversed ? "正序" : "倒序"
        tableView.reloadData()
    }

    @objc private func didChangeRoute() {
        selectedRouteIndex = routeControl.selectedSegmentIndex
        tableView.reloadData()
    }

    func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int {
        currentEpisodes.count
    }

    func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "ChapterCell", for: indexPath)
        let ep = currentEpisodes[indexPath.row]
        let isCurrent = !currentChapterId.isEmpty && ep.id == currentChapterId
        var cfg = cell.defaultContentConfiguration()
        cfg.text = ep.title.isEmpty ? "第 \(ep.index + 1) 话" : ep.title
        cfg.textProperties.font = .systemFont(ofSize: 15, weight: isCurrent ? .semibold : .regular)
        cfg.textProperties.color = isCurrent ? accentColor : Theme.textPrimary
        cfg.secondaryText = isCurrent ? "正在阅读" : nil
        cfg.secondaryTextProperties.color = accentColor
        cell.contentConfiguration = cfg
        cell.backgroundColor = Theme.surface
        cell.accessoryType = isCurrent ? .checkmark : .none
        cell.tintColor = accentColor
        return cell
    }

    func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        let ep = currentEpisodes[indexPath.row]
        dismiss(animated: true) { [onSelect] in
            onSelect(ep)
        }
    }
}
