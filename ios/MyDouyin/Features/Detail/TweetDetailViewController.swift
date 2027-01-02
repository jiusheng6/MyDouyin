import UIKit

/// Official X / Twitter mobile tweet thread & reply detail screen:
/// clean opaque `< 帖子` navigation bar (zero overlap with content, swipe-back enabled),
/// focal tweet (`42pt` avatar, bold name + verified + `@handle`, `+ 关注` / `已关注` pill,
/// `16.5pt` full text + translation + full media/video/linkCard/quoted tweet, timestamp & stats
/// divider, action bar), high-contrast threaded replies, and fixed bottom `发布你的回复` composer.
@MainActor
final class TweetDetailViewController: UIViewController {

    private struct ReplyTarget {
        let parentId: String
        let replyId: String?
        let name: String
    }

    private struct CommentsState {
        var items: [CommentItem] = []
        var nextCursor = ""
        var hasMore = false
        var isLoading = false
        var loadedOnce = false
        var error: String?
        var replyCursor: [String: String] = [:]
        var replyHasMore: [String: Bool] = [:]
        var loadingReplies: Set<String> = []
    }

    // MARK: - State

    private let initialCard: MediaCard
    private let store: AppStore
    private let router: AppRouting
    private var detail: MediaDetailData?
    private var comments = CommentsState()
    private var serverCanPost: Bool?
    private var commentsCanLike = false
    private var replyTarget: ReplyTarget?
    private var isPosting = false
    private var detailTask: Task<Void, Never>?
    private weak var previousPopDelegate: UIGestureRecognizerDelegate?

    private var liked: Bool
    private var likeCount: Int
    private var reposted: Bool
    private var repostCount: Int
    private var collected: Bool
    private var collectCount: Int
    private var followed: Bool
    private var commentCount: Int
    private var pendingActions: Set<String> = []

    private var activeCard: MediaCard { detail?.card ?? initialCard }
    private var activeModel: XTimelinePostModel { XTimelinePostModel(card: activeCard) }
    private var canCompose: Bool {
        serverCanPost ?? (store.usesMockData || initialCard.source.capabilities.contains(.commentPost))
    }

    // MARK: - Views

    private let scrollView = UIScrollView()
    private let contentStack = UIStackView()

    // Focal author header
    private let authorRow = UIView()
    private let authorTap = UIControl()
    private let avatarView = AvatarBadgeView()
    private let nameLabel = UILabel()
    private let verifiedView = UIImageView()
    private let handleLabel = UILabel()
    private let followButton = UIButton(type: .system)

    // Focal tweet content
    private let bodyLabel = CommentBodyLabel()
    private let translationBox = UIStackView()
    private let translationAttrLabel = UILabel()
    private let translationTextLabel = UILabel()
    private let mediaGrid = XTimelineMediaGridView()
    private let linkCardView = XTimelineLinkCardView()
    private let quotedCardView = XTimelineQuotedCardView()

    // Timestamp, inline stats & action bar
    private let timestampLabel = UILabel()
    private let actionsRow = UIStackView()
    private let replyActionBtn = XTimelineActionButton()
    private let repostActionBtn = XTimelineActionButton()
    private let likeActionBtn = XTimelineActionButton()
    private let bookmarkActionBtn = XTimelineActionButton()
    private let shareActionBtn = XTimelineActionButton()
    private let postBottomHairline = UIView()

    // Replies section
    private let repliesStack = UIStackView()
    private let repliesFooter = UIButton(type: .system)

    // Bottom reply composer bar
    private let bottomBar = UIView()
    private let replyPillButton = UIButton(type: .system)
    private let composerScrim = UIControl()
    private let composerBar = UIView()
    private let inputField = UITextField()
    private let sendButton = UIButton(type: .system)

    // MARK: - Init

    init(card: MediaCard, detail: MediaDetailData? = nil, store: AppStore, router: AppRouting) {
        self.initialCard = card
        self.detail = detail
        self.store = store
        self.router = router
        let m = XTimelinePostModel(card: detail?.card ?? card)
        self.liked = m.liked
        self.likeCount = m.likeCount
        self.reposted = m.reposted
        self.repostCount = m.repostCount
        self.collected = detail?.collected ?? m.collected
        self.collectCount = m.collectCount
        self.followed = detail?.followed ?? m.following
        self.commentCount = m.replyCount
        super.init(nibName: nil, bundle: nil)
        hidesBottomBarWhenPushed = true
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        detailTask?.cancel()
    }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = XTimelinePalette.canvas
        buildNavigationBar()
        buildScrollContent()
        buildBottomBar()
        buildComposer()
        renderFocalTweet()
        refreshReplies()
        if detail == nil { loadDetail() }
        loadComments(reset: true)
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        navigationController?.setNavigationBarHidden(false, animated: animated)
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        if let pop = navigationController?.interactivePopGestureRecognizer, pop.delegate !== self {
            previousPopDelegate = pop.delegate
            pop.delegate = self
        }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        endCompose()
        if let pop = navigationController?.interactivePopGestureRecognizer, pop.delegate === self {
            pop.delegate = previousPopDelegate
        }
    }

    // MARK: - Navigation Bar

    private func buildNavigationBar() {
        let appearance = UINavigationBarAppearance()
        appearance.configureWithOpaqueBackground()
        appearance.backgroundColor = XTimelinePalette.canvas
        appearance.shadowColor = .clear
        appearance.titleTextAttributes = [
            .font: UIFont.systemFont(ofSize: 17, weight: .bold),
            .foregroundColor: XTimelinePalette.textPrimary,
        ]
        navigationItem.standardAppearance = appearance
        navigationItem.scrollEdgeAppearance = appearance
        navigationItem.compactAppearance = appearance
        navigationItem.title = "帖子"
        navigationItem.hidesBackButton = true

        let isModalRoot = navigationController?.viewControllers.first === self && presentingViewController != nil
        var backCfg = UIButton.Configuration.plain()
        backCfg.image = UIImage(
            systemName: isModalRoot ? "xmark" : "chevron.left",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 18, weight: .semibold)
        )
        backCfg.baseForegroundColor = XTimelinePalette.textPrimary
        backCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 0, bottom: 6, trailing: 6)
        let backBtn = UIButton(configuration: backCfg)
        backBtn.accessibilityIdentifier = "tweet.back"
        backBtn.accessibilityLabel = isModalRoot ? "关闭" : "返回"
        backBtn.addAction(UIAction { [weak self] _ in self?.close() }, for: .touchUpInside)

        var shareCfg = UIButton.Configuration.plain()
        shareCfg.image = UIImage(
            systemName: "square.and.arrow.up",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 17, weight: .regular)
        )
        shareCfg.baseForegroundColor = XTimelinePalette.textPrimary
        shareCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 6, bottom: 6, trailing: 0)
        let shareBtn = UIButton(configuration: shareCfg)
        shareBtn.accessibilityIdentifier = "tweet.share"
        shareBtn.accessibilityLabel = "分享"
        shareBtn.addAction(UIAction { [weak self] _ in self?.shareTweet(from: shareBtn) }, for: .touchUpInside)

        navigationItem.leftBarButtonItem = UIBarButtonItem(customView: backBtn)
        navigationItem.rightBarButtonItem = UIBarButtonItem(customView: shareBtn)
    }

    private func close() {
        if let nav = navigationController, nav.viewControllers.first !== self {
            nav.popViewController(animated: true)
        } else {
            dismiss(animated: true)
        }
    }

    // MARK: - Content

    private func buildScrollContent() {
        scrollView.backgroundColor = XTimelinePalette.canvas
        scrollView.alwaysBounceVertical = true
        scrollView.keyboardDismissMode = .interactive
        scrollView.delegate = self
        scrollView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(scrollView)

        contentStack.axis = .vertical
        contentStack.alignment = .fill
        contentStack.spacing = 0
        contentStack.translatesAutoresizingMaskIntoConstraints = false
        scrollView.addSubview(contentStack)

        let focalStack = UIStackView()
        focalStack.axis = .vertical
        focalStack.alignment = .fill
        focalStack.spacing = 12
        focalStack.isLayoutMarginsRelativeArrangement = true
        focalStack.directionalLayoutMargins = NSDirectionalEdgeInsets(top: 14, leading: 16, bottom: 0, trailing: 16)

        // Author header row: 42pt avatar + bold name + verified + @handle + follow pill
        authorTap.addTarget(self, action: #selector(didTapAuthor), for: .touchUpInside)
        authorTap.accessibilityIdentifier = "tweet.author"
        authorTap.translatesAutoresizingMaskIntoConstraints = false
        authorRow.addSubview(authorTap)

        avatarView.isUserInteractionEnabled = false
        avatarView.translatesAutoresizingMaskIntoConstraints = false
        authorTap.addSubview(avatarView)

        nameLabel.font = .systemFont(ofSize: 15.5, weight: .bold)
        nameLabel.textColor = XTimelinePalette.textPrimary
        nameLabel.lineBreakMode = .byTruncatingTail

        verifiedView.contentMode = .scaleAspectFit
        verifiedView.image = UIImage(
            systemName: "checkmark.seal.fill",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 14, weight: .semibold)
        )
        verifiedView.isHidden = true
        verifiedView.setContentHuggingPriority(.required, for: .horizontal)
        verifiedView.setContentCompressionResistancePriority(.required, for: .horizontal)

        let nameRow = UIStackView(arrangedSubviews: [nameLabel, verifiedView, UIView()])
        nameRow.axis = .horizontal
        nameRow.alignment = .center
        nameRow.spacing = 4

        handleLabel.font = .systemFont(ofSize: 14.5, weight: .regular)
        handleLabel.textColor = XTimelinePalette.textSecondary
        handleLabel.lineBreakMode = .byTruncatingTail

        let nameCol = UIStackView(arrangedSubviews: [nameRow, handleLabel])
        nameCol.axis = .vertical
        nameCol.alignment = .fill
        nameCol.spacing = 2
        nameCol.isUserInteractionEnabled = false
        nameCol.translatesAutoresizingMaskIntoConstraints = false
        authorTap.addSubview(nameCol)

        followButton.accessibilityIdentifier = "tweet.follow"
        followButton.setContentHuggingPriority(.required, for: .horizontal)
        followButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        followButton.addAction(UIAction { [weak self] _ in self?.toggleFollow() }, for: .touchUpInside)
        followButton.translatesAutoresizingMaskIntoConstraints = false
        authorRow.addSubview(followButton)

        NSLayoutConstraint.activate([
            authorRow.heightAnchor.constraint(greaterThanOrEqualToConstant: 44),
            authorTap.topAnchor.constraint(equalTo: authorRow.topAnchor),
            authorTap.leadingAnchor.constraint(equalTo: authorRow.leadingAnchor),
            authorTap.trailingAnchor.constraint(lessThanOrEqualTo: followButton.leadingAnchor, constant: -10),
            authorTap.bottomAnchor.constraint(equalTo: authorRow.bottomAnchor),

            avatarView.leadingAnchor.constraint(equalTo: authorTap.leadingAnchor),
            avatarView.centerYAnchor.constraint(equalTo: authorTap.centerYAnchor),
            avatarView.widthAnchor.constraint(equalToConstant: 42),
            avatarView.heightAnchor.constraint(equalToConstant: 42),

            nameCol.leadingAnchor.constraint(equalTo: avatarView.trailingAnchor, constant: 10),
            nameCol.trailingAnchor.constraint(equalTo: authorTap.trailingAnchor),
            nameCol.centerYAnchor.constraint(equalTo: authorTap.centerYAnchor),

            followButton.trailingAnchor.constraint(equalTo: authorRow.trailingAnchor),
            followButton.centerYAnchor.constraint(equalTo: authorRow.centerYAnchor),
            followButton.heightAnchor.constraint(equalToConstant: 32),
        ])
        focalStack.addArrangedSubview(authorRow)

        // Focal body text (16.5pt, link taps + long-press copy)
        bodyLabel.numberOfLines = 0
        bodyLabel.isUserInteractionEnabled = true
        bodyLabel.accessibilityIdentifier = "tweet.body"
        bodyLabel.addGestureRecognizer(UITapGestureRecognizer(target: self, action: #selector(didTapBody(_:))))
        bodyLabel.addInteraction(UIContextMenuInteraction(delegate: self))
        focalStack.addArrangedSubview(bodyLabel)

        // Translation block
        translationBox.axis = .vertical
        translationBox.alignment = .fill
        translationBox.spacing = 4
        translationBox.isHidden = true
        translationAttrLabel.font = .systemFont(ofSize: 12.5, weight: .medium)
        translationAttrLabel.textColor = XTimelinePalette.textSecondary
        translationTextLabel.font = .systemFont(ofSize: 15.5, weight: .regular)
        translationTextLabel.textColor = XTimelinePalette.textPrimary
        translationTextLabel.numberOfLines = 0
        translationBox.addArrangedSubview(translationAttrLabel)
        translationBox.addArrangedSubview(translationTextLabel)
        focalStack.addArrangedSubview(translationBox)

        // Media, link card, quoted tweet
        mediaGrid.isHidden = true
        mediaGrid.onTapImage = { [weak self] index, urls in
            self?.present(ImageGalleryViewController(urls: urls, startIndex: index), animated: true)
        }
        mediaGrid.onTapVideo = { [weak self] in
            guard let self else { return }
            self.router.openLongPlayer(card: self.activeCard, episodeIndex: 0, multiLive: false, from: self)
        }
        focalStack.addArrangedSubview(mediaGrid)

        linkCardView.isHidden = true
        linkCardView.onTap = { [weak self] url in self?.openURL(url) }
        focalStack.addArrangedSubview(linkCardView)

        quotedCardView.isHidden = true
        quotedCardView.onTapQuoted = { [weak self] in
            guard let self, let quoted = self.activeModel.quoted else { return }
            self.router.openDetail(for: quoted.asMediaCard(source: self.initialCard.source), from: self)
        }
        focalStack.addArrangedSubview(quotedCardView)

        // Timestamp + inline views & engagement counts (single clean row, zero stacked hairlines)
        timestampLabel.font = .systemFont(ofSize: 13.5, weight: .regular)
        timestampLabel.textColor = XTimelinePalette.textSecondary
        timestampLabel.numberOfLines = 0
        timestampLabel.accessibilityIdentifier = "tweet.timestamp"
        focalStack.addArrangedSubview(timestampLabel)

        // Action bar
        replyActionBtn.addAction(UIAction { [weak self] _ in self?.beginCompose(nil) }, for: .touchUpInside)
        repostActionBtn.addAction(UIAction { [weak self] _ in self?.toggleRepost() }, for: .touchUpInside)
        likeActionBtn.addAction(UIAction { [weak self] _ in self?.toggleLike() }, for: .touchUpInside)
        bookmarkActionBtn.addAction(UIAction { [weak self] _ in self?.toggleBookmark() }, for: .touchUpInside)
        shareActionBtn.addAction(UIAction { [weak self] _ in
            guard let self else { return }
            self.shareTweet(from: self.shareActionBtn)
        }, for: .touchUpInside)

        actionsRow.axis = .horizontal
        actionsRow.alignment = .center
        actionsRow.distribution = .equalSpacing
        for btn in [replyActionBtn, repostActionBtn, likeActionBtn, bookmarkActionBtn, shareActionBtn] {
            actionsRow.addArrangedSubview(btn)
        }
        actionsRow.heightAnchor.constraint(equalToConstant: 36).isActive = true
        focalStack.addArrangedSubview(actionsRow)
        contentStack.addArrangedSubview(focalStack)

        postBottomHairline.backgroundColor = XTimelinePalette.hairline
        postBottomHairline.heightAnchor.constraint(equalToConstant: 0.5).isActive = true
        contentStack.addArrangedSubview(postBottomHairline)

        // Threaded replies container
        let repliesWrapper = UIStackView()
        repliesWrapper.axis = .vertical
        repliesWrapper.alignment = .fill
        repliesWrapper.isLayoutMarginsRelativeArrangement = true
        repliesWrapper.directionalLayoutMargins = NSDirectionalEdgeInsets(top: 8, leading: 16, bottom: 20, trailing: 16)

        repliesStack.axis = .vertical
        repliesStack.alignment = .fill
        repliesStack.spacing = 6
        repliesStack.accessibilityIdentifier = "tweet.replies"
        repliesWrapper.addArrangedSubview(repliesStack)

        var footerCfg = UIButton.Configuration.plain()
        footerCfg.baseForegroundColor = XTimelinePalette.textSecondary
        repliesFooter.configuration = footerCfg
        repliesFooter.accessibilityIdentifier = "tweet.replies.footer"
        repliesFooter.heightAnchor.constraint(greaterThanOrEqualToConstant: 52).isActive = true
        repliesFooter.addAction(UIAction { [weak self] _ in self?.didTapRepliesFooter() }, for: .touchUpInside)
        repliesWrapper.addArrangedSubview(repliesFooter)
        contentStack.addArrangedSubview(repliesWrapper)

        NSLayoutConstraint.activate([
            scrollView.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
            scrollView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            scrollView.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            contentStack.topAnchor.constraint(equalTo: scrollView.contentLayoutGuide.topAnchor),
            contentStack.leadingAnchor.constraint(equalTo: scrollView.contentLayoutGuide.leadingAnchor),
            contentStack.trailingAnchor.constraint(equalTo: scrollView.contentLayoutGuide.trailingAnchor),
            contentStack.bottomAnchor.constraint(equalTo: scrollView.contentLayoutGuide.bottomAnchor),
            contentStack.widthAnchor.constraint(equalTo: scrollView.frameLayoutGuide.widthAnchor),
        ])
    }

    // MARK: - Bottom Reply Bar & Composer

    private func buildBottomBar() {
        bottomBar.backgroundColor = XTimelinePalette.canvas
        bottomBar.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(bottomBar)

        let topLine = UIView()
        topLine.backgroundColor = XTimelinePalette.hairline
        topLine.translatesAutoresizingMaskIntoConstraints = false
        bottomBar.addSubview(topLine)

        var pillCfg = UIButton.Configuration.filled()
        pillCfg.baseBackgroundColor = Theme.well
        pillCfg.baseForegroundColor = XTimelinePalette.textSecondary
        pillCfg.cornerStyle = .capsule
        pillCfg.title = "发布你的回复"
        pillCfg.contentInsets = NSDirectionalEdgeInsets(top: 0, leading: 16, bottom: 0, trailing: 16)
        replyPillButton.configuration = pillCfg
        replyPillButton.contentHorizontalAlignment = .leading
        replyPillButton.accessibilityIdentifier = "tweet.compose"
        replyPillButton.addAction(UIAction { [weak self] _ in self?.beginCompose(nil) }, for: .touchUpInside)
        replyPillButton.translatesAutoresizingMaskIntoConstraints = false
        bottomBar.addSubview(replyPillButton)

        NSLayoutConstraint.activate([
            bottomBar.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            bottomBar.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            bottomBar.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            scrollView.bottomAnchor.constraint(equalTo: bottomBar.topAnchor),

            topLine.topAnchor.constraint(equalTo: bottomBar.topAnchor),
            topLine.leadingAnchor.constraint(equalTo: bottomBar.leadingAnchor),
            topLine.trailingAnchor.constraint(equalTo: bottomBar.trailingAnchor),
            topLine.heightAnchor.constraint(equalToConstant: 0.5),

            replyPillButton.topAnchor.constraint(equalTo: bottomBar.topAnchor, constant: 8),
            replyPillButton.leadingAnchor.constraint(equalTo: bottomBar.leadingAnchor, constant: 16),
            replyPillButton.trailingAnchor.constraint(equalTo: bottomBar.trailingAnchor, constant: -16),
            replyPillButton.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -8),
            replyPillButton.heightAnchor.constraint(equalToConstant: 38),
        ])
    }

    private func buildComposer() {
        composerScrim.backgroundColor = UIColor(white: 0, alpha: 0.30)
        composerScrim.isHidden = true
        composerScrim.translatesAutoresizingMaskIntoConstraints = false
        composerScrim.addAction(UIAction { [weak self] _ in self?.endCompose() }, for: .touchUpInside)
        view.addSubview(composerScrim)

        composerBar.backgroundColor = XTimelinePalette.canvas
        composerBar.isHidden = true
        composerBar.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(composerBar)

        let topLine = UIView()
        topLine.backgroundColor = XTimelinePalette.hairline
        topLine.translatesAutoresizingMaskIntoConstraints = false
        composerBar.addSubview(topLine)

        inputField.backgroundColor = Theme.well
        inputField.layer.cornerRadius = 18
        inputField.font = .systemFont(ofSize: 15)
        inputField.textColor = XTimelinePalette.textPrimary
        inputField.returnKeyType = .send
        inputField.delegate = self
        inputField.accessibilityIdentifier = "tweet.input"
        inputField.leftView = UIView(frame: CGRect(x: 0, y: 0, width: 14, height: 1))
        inputField.leftViewMode = .always
        inputField.addAction(UIAction { [weak self] _ in self?.refreshSendButton() }, for: .editingChanged)

        var sendCfg = UIButton.Configuration.filled()
        sendCfg.cornerStyle = .capsule
        sendCfg.baseBackgroundColor = XTimelinePalette.xBlue
        sendCfg.baseForegroundColor = .white
        sendCfg.title = "回复"
        sendButton.configuration = sendCfg
        sendButton.accessibilityIdentifier = "tweet.send"
        sendButton.setContentHuggingPriority(.required, for: .horizontal)
        sendButton.addAction(UIAction { [weak self] _ in self?.postReply() }, for: .touchUpInside)

        let row = UIStackView(arrangedSubviews: [inputField, sendButton])
        row.axis = .horizontal
        row.alignment = .center
        row.spacing = 8
        row.translatesAutoresizingMaskIntoConstraints = false
        composerBar.addSubview(row)

        NSLayoutConstraint.activate([
            composerScrim.topAnchor.constraint(equalTo: view.topAnchor),
            composerScrim.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            composerScrim.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            composerScrim.bottomAnchor.constraint(equalTo: composerBar.topAnchor),

            composerBar.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            composerBar.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            composerBar.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),

            topLine.topAnchor.constraint(equalTo: composerBar.topAnchor),
            topLine.leadingAnchor.constraint(equalTo: composerBar.leadingAnchor),
            topLine.trailingAnchor.constraint(equalTo: composerBar.trailingAnchor),
            topLine.heightAnchor.constraint(equalToConstant: 0.5),

            row.topAnchor.constraint(equalTo: composerBar.topAnchor, constant: 8),
            row.bottomAnchor.constraint(equalTo: composerBar.bottomAnchor, constant: -8),
            row.leadingAnchor.constraint(equalTo: composerBar.leadingAnchor, constant: 12),
            row.trailingAnchor.constraint(equalTo: composerBar.trailingAnchor, constant: -12),
            inputField.heightAnchor.constraint(equalToConstant: 36),
        ])
        refreshSendButton()
    }

    // MARK: - Render

    private func renderFocalTweet() {
        let card = activeCard
        let model = activeModel

        avatarView.configure(
            name: model.authorName,
            mood: card.artworkMood,
            fontSize: 16,
            avatarURL: card.authorAvatarURL,
            square: model.authorAvatarSquare
        )
        nameLabel.text = model.authorName
        if let vColor = XTimelinePalette.verifiedColor(for: model.authorVerified) {
            verifiedView.isHidden = false
            verifiedView.tintColor = vColor
        } else {
            verifiedView.isHidden = true
        }
        handleLabel.text = model.authorHandle
        handleLabel.isHidden = model.authorHandle.isEmpty

        refreshFollowButton()

        bodyLabel.isHidden = model.bodyText.isEmpty
        if !model.bodyText.isEmpty {
            bodyLabel.attributedText = XTimelineTextFormatter.attributed(
                model.bodyText,
                font: .systemFont(ofSize: 16.5, weight: .regular),
                lineSpacing: 4.5
            )
        }

        if let tr = model.translation {
            translationBox.isHidden = false
            translationAttrLabel.text = tr.attribution
            translationTextLabel.attributedText = XTimelineTextFormatter.attributed(
                tr.text,
                font: .systemFont(ofSize: 15.5, weight: .regular),
                lineSpacing: 4
            )
        } else {
            translationBox.isHidden = true
        }

        let contentWidth = max(view.bounds.width - 32, 320)
        mediaGrid.configure(
            items: model.media,
            aspect: model.mediaAspect,
            playable: model.playable,
            videoBadge: model.videoBadge,
            maxSingleWidth: contentWidth
        )
        linkCardView.configure(with: model.linkCard)
        quotedCardView.configure(with: model.quoted, source: card.source)

        refreshStatsAndActions()
    }

    private func refreshFollowButton() {
        let card = activeCard
        followButton.isHidden = card.creatorId.isEmpty && !followed
        var cfg = UIButton.Configuration.filled()
        cfg.cornerStyle = .capsule
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 16, bottom: 6, trailing: 16)
        let title = followed ? "已关注" : "关注"
        cfg.attributedTitle = AttributedString(
            title,
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13.5, weight: .bold)])
        )
        if followed {
            cfg.baseBackgroundColor = .clear
            cfg.baseForegroundColor = XTimelinePalette.textPrimary
            cfg.background.strokeWidth = 1
            cfg.background.strokeColor = XTimelinePalette.cardBorder
        } else {
            cfg.baseBackgroundColor = XTimelinePalette.textPrimary
            cfg.baseForegroundColor = XTimelinePalette.canvas
            cfg.background.strokeWidth = 0
        }
        followButton.configuration = cfg
    }

    private func refreshStatsAndActions() {
        let model = activeModel
        let metaAttr = NSMutableAttributedString()
        let boldAttrs: [NSAttributedString.Key: Any] = [
            .font: UIFont.monospacedDigitSystemFont(ofSize: 13.5, weight: .semibold),
            .foregroundColor: XTimelinePalette.textPrimary,
        ]
        let dimAttrs: [NSAttributedString.Key: Any] = [
            .font: UIFont.systemFont(ofSize: 13.5, weight: .regular),
            .foregroundColor: XTimelinePalette.textSecondary,
        ]
        func appendSep() {
            if metaAttr.length > 0 {
                metaAttr.append(NSAttributedString(string: " · ", attributes: dimAttrs))
            }
        }
        if !model.timeText.isEmpty {
            metaAttr.append(NSAttributedString(string: model.timeText, attributes: dimAttrs))
        }
        if !model.viewCountText.isEmpty {
            appendSep()
            metaAttr.append(NSAttributedString(string: model.viewCountText, attributes: boldAttrs))
            metaAttr.append(NSAttributedString(string: " 次查看", attributes: dimAttrs))
        }
        let pairs: [(Int, String)] = [
            (repostCount, "转帖"),
            (likeCount, "喜欢"),
            (collectCount, "书签"),
        ]
        for (count, label) in pairs where count > 0 {
            appendSep()
            metaAttr.append(NSAttributedString(string: XTimelinePostModel.formatCount(count), attributes: boldAttrs))
            metaAttr.append(NSAttributedString(string: " \(label)", attributes: dimAttrs))
        }
        timestampLabel.attributedText = metaAttr
        timestampLabel.isHidden = metaAttr.length == 0

        let totalReplies = max(commentCount, comments.items.count)
        replyActionBtn.configure(
            symbol: "bubble.left",
            tint: XTimelinePalette.textSecondary,
            text: XTimelinePostModel.formatCount(totalReplies),
            accessibilityLabel: "回复"
        )
        repostActionBtn.configure(
            symbol: "arrow.2.squarepath",
            tint: reposted ? XTimelinePalette.repostGreen : XTimelinePalette.textSecondary,
            text: XTimelinePostModel.formatCount(repostCount),
            accessibilityLabel: reposted ? "取消转帖" : "转帖"
        )
        likeActionBtn.configure(
            symbol: liked ? "heart.fill" : "heart",
            tint: liked ? XTimelinePalette.likePink : XTimelinePalette.textSecondary,
            text: XTimelinePostModel.formatCount(likeCount),
            accessibilityLabel: liked ? "取消喜欢" : "喜欢"
        )
        bookmarkActionBtn.configure(
            symbol: collected ? "bookmark.fill" : "bookmark",
            tint: collected ? XTimelinePalette.xBlue : XTimelinePalette.textSecondary,
            accessibilityLabel: collected ? "取消书签" : "书签"
        )
        shareActionBtn.configure(
            symbol: "square.and.arrow.up",
            tint: XTimelinePalette.textSecondary,
            accessibilityLabel: "分享"
        )
    }

    // MARK: - Loading

    private func loadDetail() {
        detailTask?.cancel()
        detailTask = Task { [weak self] in
            guard let self else { return }
            do {
                let loaded = try await self.store.media().detail(for: self.initialCard)
                guard !Task.isCancelled else { return }
                self.detail = loaded
                let m = XTimelinePostModel(card: loaded.card)
                if !self.pendingActions.contains("like") {
                    self.liked = m.liked
                    self.likeCount = max(self.likeCount, m.likeCount)
                }
                if !self.pendingActions.contains("repost") {
                    self.reposted = m.reposted
                    self.repostCount = max(self.repostCount, m.repostCount)
                }
                if !self.pendingActions.contains("collect") {
                    self.collected = loaded.collected || m.collected
                    self.collectCount = max(self.collectCount, m.collectCount)
                }
                if !self.pendingActions.contains("follow") {
                    self.followed = loaded.followed || m.following
                }
                self.commentCount = max(self.commentCount, m.replyCount)
                self.renderFocalTweet()
            } catch {
                // Keep initial card content visible on transient detail failure.
            }
        }
    }

    private func loadComments(reset: Bool) {
        guard !comments.isLoading, reset || comments.hasMore else { return }
        comments.isLoading = true
        comments.error = nil
        let cursor = reset ? "" : comments.nextCursor
        refreshRepliesChrome()
        Task { [weak self] in
            guard let self else { return }
            do {
                let page = try await self.store.media().comments(for: self.initialCard, cursor: cursor)
                let known = Set(self.comments.items.map(\.id))
                let fresh = page.items.filter { !known.contains($0.id) }
                self.comments.items = reset ? page.items : self.comments.items + fresh
                self.comments.nextCursor = page.nextCursor
                self.comments.hasMore = page.hasMore && !page.nextCursor.isEmpty
                if page.totalCount > 0 { self.commentCount = max(self.commentCount, page.totalCount) }
                if reset { (self.serverCanPost, self.commentsCanLike) = (page.canPost, page.canLike) }
                self.comments.isLoading = false
                self.comments.loadedOnce = true
                if reset {
                    self.refreshReplies()
                } else {
                    fresh.forEach { self.repliesStack.addArrangedSubview(self.makeReplyRow($0)) }
                }
            } catch {
                self.comments.isLoading = false
                self.comments.error = PlaybackEngine.message(for: error)
            }
            self.refreshRepliesChrome()
            self.refreshStatsAndActions()
        }
    }

    private func refreshReplies() {
        repliesStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        comments.items.forEach { repliesStack.addArrangedSubview(makeReplyRow($0)) }
        refreshRepliesChrome()
    }

    private func refreshRepliesChrome() {
        let footer: String
        if let err = comments.error {
            footer = "回复加载失败，点击重试（\(err)）"
        } else if comments.isLoading {
            footer = "加载回复中…"
        } else if !comments.loadedOnce {
            footer = ""
        } else if comments.items.isEmpty {
            footer = "还没有回复"
        } else if comments.hasMore {
            footer = "上滑加载更多回复"
        } else {
            footer = ""
        }
        repliesFooter.isHidden = footer.isEmpty && !comments.isLoading
        repliesFooter.configuration?.attributedTitle = AttributedString(
            footer,
            attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13.5, weight: .regular)])
        )
        repliesFooter.configuration?.showsActivityIndicator = comments.isLoading
    }

    private func makeReplyRow(_ item: CommentItem) -> UIView {
        let container = UIView()
        container.accessibilityIdentifier = "tweet.reply.\(item.id)"

        let row = CommentRowView(
            content: CommentContent(item),
            accent: XTimelinePalette.xBlue,
            accentInk: .white,
            avatarSize: 36,
            canReply: canCompose
        )
        row.translatesAutoresizingMaskIntoConstraints = false
        let target = ReplyTarget(parentId: item.id, replyId: nil, name: item.author)
        row.onReply = { [weak self] in self?.beginCompose(target) }
        row.onTap = { [weak self] in self?.beginCompose(target) }
        if commentsCanLike { row.onLike = { [weak self] in self?.toggleCommentLike(item.id, replyId: nil) } }
        row.onOpenImage = { [weak self] idx in
            self?.present(ImageGalleryViewController(urls: item.imageURLs, startIndex: idx), animated: true)
        }
        row.onOpenLink = { [weak self] url in self?.openURL(url) }

        for reply in item.replies {
            let replyRow = CommentRowView(
                content: CommentContent(reply),
                accent: XTimelinePalette.xBlue,
                accentInk: .white,
                avatarSize: 22,
                canReply: canCompose,
                compact: true
            )
            let replyTarget = ReplyTarget(parentId: item.id, replyId: reply.id, name: reply.author)
            replyRow.onReply = { [weak self] in self?.beginCompose(replyTarget) }
            replyRow.onTap = { [weak self] in self?.beginCompose(replyTarget) }
            if commentsCanLike { replyRow.onLike = { [weak self] in self?.toggleCommentLike(item.id, replyId: reply.id) } }
            replyRow.onOpenImage = { [weak self] idx in
                self?.present(ImageGalleryViewController(urls: reply.imageURLs, startIndex: idx), animated: true)
            }
            replyRow.onOpenLink = { [weak self] url in self?.openURL(url) }
            row.footerStack.addArrangedSubview(replyRow)
        }

        let loading = comments.loadingReplies.contains(item.id)
        let more = comments.replyHasMore[item.id] ?? (item.replyCount > item.replies.count)
        if more || loading {
            let remaining = max(0, item.replyCount - item.replies.count)
            var cfg = UIButton.Configuration.plain()
            cfg.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 0, bottom: 2, trailing: 0)
            cfg.baseForegroundColor = XTimelinePalette.xBlue
            cfg.showsActivityIndicator = loading
            cfg.attributedTitle = AttributedString(
                loading ? "加载中…" : (item.replies.isEmpty && remaining > 0 ? "查看 \(remaining) 条回复" : "查看更多回复"),
                attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .medium)])
            )
            let expand = UIButton(configuration: cfg)
            expand.contentHorizontalAlignment = .leading
            expand.isEnabled = !loading
            expand.addAction(UIAction { [weak self] _ in self?.loadReplies(for: item.id) }, for: .touchUpInside)
            row.footerStack.addArrangedSubview(expand)
        }

        container.addSubview(row)
        NSLayoutConstraint.activate([
            row.topAnchor.constraint(equalTo: container.topAnchor, constant: 2),
            row.leadingAnchor.constraint(equalTo: container.leadingAnchor),
            row.trailingAnchor.constraint(equalTo: container.trailingAnchor),
            row.bottomAnchor.constraint(equalTo: container.bottomAnchor, constant: -2),
        ])
        return container
    }

    private func reloadReplyRow(_ commentId: String) {
        guard let item = comments.items.first(where: { $0.id == commentId }),
              let old = repliesStack.arrangedSubviews.first(where: { $0.accessibilityIdentifier == "tweet.reply.\(commentId)" }),
              let idx = repliesStack.arrangedSubviews.firstIndex(of: old) else { return }
        old.removeFromSuperview()
        repliesStack.insertArrangedSubview(makeReplyRow(item), at: idx)
    }

    private func loadReplies(for commentId: String) {
        guard !comments.loadingReplies.contains(commentId) else { return }
        comments.loadingReplies.insert(commentId)
        reloadReplyRow(commentId)
        let cursor = comments.replyCursor[commentId] ?? ""
        Task { [weak self] in
            guard let self else { return }
            do {
                let page = try await self.store.media().commentReplies(for: self.initialCard, parentId: commentId, cursor: cursor)
                if let index = self.comments.items.firstIndex(where: { $0.id == commentId }) {
                    let known = Set(self.comments.items[index].replies.map(\.id))
                    let fresh = page.items.map(\.asReply).filter { !known.contains($0.id) }
                    self.comments.items[index].replies.append(contentsOf: fresh)
                    self.comments.items[index].replyCount = max(self.comments.items[index].replyCount, self.comments.items[index].replies.count)
                }
                self.comments.replyCursor[commentId] = page.nextCursor
                self.comments.replyHasMore[commentId] = page.hasMore && !page.nextCursor.isEmpty
            } catch {
                ToastPresenter.show(PlaybackEngine.message(for: error), in: self)
            }
            self.comments.loadingReplies.remove(commentId)
            self.reloadReplyRow(commentId)
        }
    }

    // MARK: - Interactions

    private func toggleLike() {
        guard pendingActions.insert("like").inserted else { return }
        let was = (liked, likeCount)
        liked = !was.0
        likeCount = max(0, was.1 + (liked ? 1 : -1))
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        refreshStatsAndActions()
        Task { [weak self] in
            guard let self else { return }
            do {
                let res = try await self.store.setLiked(self.liked, card: self.activeCard)
                self.liked = res.liked
                if res.likeCount > 0 { self.likeCount = Int(clamping: res.likeCount) }
            } catch {
                (self.liked, self.likeCount) = was
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: self.initialCard.source), in: self)
            }
            self.pendingActions.remove("like")
            self.refreshStatsAndActions()
        }
    }

    private func toggleRepost() {
        guard pendingActions.insert("repost").inserted else { return }
        let was = (reposted, repostCount)
        reposted = !was.0
        repostCount = max(0, was.1 + (reposted ? 1 : -1))
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        refreshStatsAndActions()
        Task { [weak self] in
            guard let self else { return }
            do {
                let res = try await self.store.setReposted(self.reposted, card: self.activeCard)
                self.reposted = res.reposted
                if res.shareCount > 0 { self.repostCount = Int(clamping: res.shareCount) }
            } catch {
                (self.reposted, self.repostCount) = was
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: self.initialCard.source), in: self)
            }
            self.pendingActions.remove("repost")
            self.refreshStatsAndActions()
        }
    }

    private func toggleBookmark() {
        guard pendingActions.insert("collect").inserted else { return }
        let was = (collected, collectCount)
        collected = !was.0
        collectCount = max(0, was.1 + (collected ? 1 : -1))
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        refreshStatsAndActions()
        Task { [weak self] in
            guard let self else { return }
            do {
                let count = try await self.store.setCollectedRemotely(self.collected, card: self.activeCard)
                if count > 0 { self.collectCount = Int(clamping: count) }
            } catch {
                (self.collected, self.collectCount) = was
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: self.initialCard.source), in: self)
            }
            self.pendingActions.remove("collect")
            self.refreshStatsAndActions()
        }
    }

    private func toggleFollow() {
        guard pendingActions.insert("follow").inserted else { return }
        let card = activeCard
        let wanted = !followed
        followed = wanted
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        refreshFollowButton()
        Task { [weak self] in
            guard let self else { return }
            do {
                self.followed = try await self.store.setFollowing(wanted, source: card.source, id: card.id, authorId: card.creatorId)
                ToastPresenter.show(wanted ? "已关注 \(self.activeModel.authorName)" : "已取消关注", in: self)
            } catch {
                self.followed = !wanted
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: card.source), in: self)
            }
            self.pendingActions.remove("follow")
            self.refreshFollowButton()
        }
    }

    private func toggleCommentLike(_ commentId: String, replyId: String?) {
        guard let index = comments.items.firstIndex(where: { $0.id == commentId }) else { return }
        let before = comments.items[index]
        let targetId: String
        let likedVal: Bool
        if let replyId, let r = before.replies.firstIndex(where: { $0.id == replyId }) {
            likedVal = !before.replies[r].liked
            comments.items[index].replies[r].liked = likedVal
            comments.items[index].replies[r].likeCount = max(0, before.replies[r].likeCount + (likedVal ? 1 : -1))
            targetId = replyId
        } else {
            likedVal = !before.liked
            comments.items[index].liked = likedVal
            comments.items[index].likeCount = max(0, before.likeCount + (likedVal ? 1 : -1))
            targetId = commentId
        }
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        reloadReplyRow(commentId)
        guard let repository = store.coreRepository else { return }
        Task { [weak self] in
            guard let self else { return }
            do {
                try await repository.likeComment(on: self.initialCard, episodeId: nil, commentId: targetId, like: likedVal, reply: replyId != nil)
            } catch {
                if let i = self.comments.items.firstIndex(where: { $0.id == commentId }) {
                    self.comments.items[i] = before
                    self.reloadReplyRow(commentId)
                }
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: self.initialCard.source), in: self)
            }
        }
    }

    // MARK: - Composer & Navigation Helpers

    private func beginCompose(_ target: ReplyTarget?) {
        guard canCompose else {
            ToastPresenter.show("\(initialCard.source.label)暂不支持发表回复", in: self)
            return
        }
        replyTarget = target
        inputField.placeholder = target.map { "回复 @\($0.name)" } ?? "发布你的回复"
        composerScrim.isHidden = false
        composerBar.isHidden = false
        inputField.becomeFirstResponder()
        refreshSendButton()
    }

    private func endCompose() {
        inputField.resignFirstResponder()
        composerScrim.isHidden = true
        composerBar.isHidden = true
    }

    private var draft: String { (inputField.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines) }

    private func refreshSendButton() {
        sendButton.isEnabled = !draft.isEmpty && !isPosting
        sendButton.configuration?.title = isPosting ? "发送中" : "回复"
    }

    private func postReply() {
        let text = draft
        guard !text.isEmpty, !isPosting else { return }
        let target = replyTarget
        isPosting = true
        refreshSendButton()
        Task { [weak self] in
            guard let self else { return }
            do {
                let posted = try await self.store.media().postComment(
                    on: self.initialCard, episodeId: nil, text: text, replyId: target?.parentId, replyToReplyId: target?.replyId
                )
                self.inputField.text = ""
                self.replyTarget = nil
                if let target, let idx = self.comments.items.firstIndex(where: { $0.id == target.parentId }) {
                    self.comments.items[idx].replies.append(posted.asReply)
                    self.comments.items[idx].replyCount += 1
                    self.reloadReplyRow(target.parentId)
                } else {
                    self.comments.items.insert(posted, at: 0)
                    self.comments.loadedOnce = true
                    self.commentCount = max(self.commentCount + 1, self.comments.items.count)
                    self.repliesStack.insertArrangedSubview(self.makeReplyRow(posted), at: 0)
                    self.refreshRepliesChrome()
                    self.refreshStatsAndActions()
                }
                self.endCompose()
                UIImpactFeedbackGenerator(style: .light).impactOccurred()
                ToastPresenter.show("回复已发布", in: self)
            } catch {
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: self.initialCard.source), in: self)
            }
            self.isPosting = false
            self.refreshSendButton()
        }
    }

    private func didTapRepliesFooter() {
        if comments.error != nil {
            loadComments(reset: !comments.loadedOnce)
        } else if comments.hasMore {
            loadComments(reset: false)
        }
    }

    @objc private func didTapAuthor() {
        let card = activeCard
        guard !card.creatorId.isEmpty || !card.author.isEmpty else { return }
        router.openCreator(of: card, from: self)
    }

    @objc private func didTapBody(_ tap: UITapGestureRecognizer) {
        if let url = bodyLabel.link(at: tap.location(in: bodyLabel)) {
            openURL(url)
        }
    }

    private func openURL(_ url: URL) {
        if url.scheme == "mydouyin" {
            if url.host == "x-user" {
                let handle = url.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
                if !handle.isEmpty {
                    router.openCreator(authorId: handle, name: "@\(handle)", source: initialCard.source, from: self)
                    return
                }
            }
            router.handleIncomingURL(url)
        } else {
            UIApplication.shared.open(url)
        }
    }

    private func shareTweet(from sourceView: UIView) {
        let model = activeModel
        var items: [Any] = [model.bodyText.isEmpty ? activeCard.title : model.bodyText]
        let handle = model.authorHandle.trimmingCharacters(in: CharacterSet(charactersIn: "@"))
        if !activeCard.id.isEmpty {
            let path = handle.isEmpty ? "i/status/\(activeCard.id)" : "\(handle)/status/\(activeCard.id)"
            if let url = URL(string: "https://x.com/\(path)") { items.append(url) }
        }
        let sheet = UIActivityViewController(activityItems: items, applicationActivities: nil)
        sheet.popoverPresentationController?.sourceView = sourceView
        present(sheet, animated: true)
    }
}

// MARK: - Delegates

extension TweetDetailViewController: UIScrollViewDelegate, UITextFieldDelegate, UIGestureRecognizerDelegate, UIContextMenuInteractionDelegate {
    func scrollViewDidScroll(_ scrollView: UIScrollView) {
        guard scrollView === self.scrollView, comments.hasMore, !comments.isLoading, comments.error == nil else { return }
        if scrollView.contentOffset.y + scrollView.bounds.height > scrollView.contentSize.height - 480 {
            loadComments(reset: false)
        }
    }

    func textFieldShouldReturn(_ textField: UITextField) -> Bool {
        postReply()
        return false
    }

    func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
        guard let nav = navigationController, gestureRecognizer === nav.interactivePopGestureRecognizer else { return true }
        return nav.viewControllers.count > 1 && nav.topViewController === self && nav.transitionCoordinator == nil
    }

    func contextMenuInteraction(_ interaction: UIContextMenuInteraction, configurationForMenuAtLocation location: CGPoint) -> UIContextMenuConfiguration? {
        UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
            guard let self else { return nil }
            return UIMenu(children: [
                UIAction(title: "复制全文", image: UIImage(systemName: "doc.on.doc")) { [weak self] _ in
                    UIPasteboard.general.string = self?.activeModel.bodyText
                },
            ])
        }
    }
}
