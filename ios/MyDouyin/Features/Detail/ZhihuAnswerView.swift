import UIKit

/// One answer on the Zhihu page, with its own text, author and counts: the answers run on below each other (#1585),
/// so a like or a late reply belongs to the answer it was for.
@MainActor
final class ZhihuAnswerView: UIStackView {
    /// Its place in the question's list.
    var index: Int
    /// The work the page was opened with, which its card and detail stand in for until it has loaded.
    let isRoot: Bool
    var chapter: ReadChapterData?
    var detail: MediaDetailData?
    var isLoading = true
    var error: String?
    var social: NoteSocial
    var downvoted = false
    var pendingActions: Set<PlayAction> = []
    var loadTask: Task<Void, Never>?

    var onOpenAuthor: (() -> Void)?
    var onFollow: (() -> Void)?
    var onLogin: (() -> Void)?
    var onRetry: (() -> Void)?
    var onOpenImage: (([URL], Int) -> Void)?

    /// Whether a band sets it off from the answer above.
    var showsGap: Bool {
        get { !gap.isHidden }
        set { gap.isHidden = !newValue }
    }

    private let gap = UIView()

    // Author bar
    private let authorBar = UIView()
    private let authorControl = UIControl()
    private let authorAvatarView = AvatarBadgeView()
    private let authorNameLabel = UILabel()
    private let authorHeadlineLabel = UILabel()
    private let followButton = UIButton(type: .system)
    private let subMetaLabel = UILabel()

    // Body
    private let loadingIndicator = UIActivityIndicatorView(style: .medium)
    private let noticeBanner = UIView()
    private let noticeLabel = UILabel()
    private let noticeLoginButton = UIButton(type: .system)
    private let retryButton = UIButton(type: .system)
    private let bodyStack = UIStackView()

    init(index: Int, isRoot: Bool, social: NoteSocial = NoteSocial()) {
        self.index = index
        self.isRoot = isRoot
        self.social = social
        super.init(frame: .zero)
        axis = .vertical
        build()
    }

    required init(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        loadTask?.cancel()
    }

    private func build() {
        gap.backgroundColor = ZhihuArticleFormatter.chipFill
        gap.heightAnchor.constraint(equalToConstant: 8).isActive = true
        gap.isHidden = true
        addArrangedSubview(gap)

        // Author bar
        authorBar.backgroundColor = Theme.surface
        authorBar.translatesAutoresizingMaskIntoConstraints = false

        authorControl.addAction(UIAction { [weak self] _ in self?.onOpenAuthor?() }, for: .touchUpInside)
        authorControl.accessibilityIdentifier = "zhihu.article.author"
        authorControl.translatesAutoresizingMaskIntoConstraints = false
        authorBar.addSubview(authorControl)

        authorAvatarView.isUserInteractionEnabled = false
        authorAvatarView.translatesAutoresizingMaskIntoConstraints = false
        authorControl.addSubview(authorAvatarView)

        authorNameLabel.font = .systemFont(ofSize: 15, weight: .semibold)
        authorNameLabel.textColor = Theme.textPrimary
        authorNameLabel.lineBreakMode = .byTruncatingTail

        authorHeadlineLabel.font = .systemFont(ofSize: 12.5, weight: .regular)
        authorHeadlineLabel.textColor = ZhihuArticleFormatter.mutedInk
        authorHeadlineLabel.lineBreakMode = .byTruncatingTail

        let authorTextStack = UIStackView(arrangedSubviews: [authorNameLabel, authorHeadlineLabel])
        authorTextStack.axis = .vertical
        authorTextStack.alignment = .fill
        authorTextStack.spacing = 2
        authorTextStack.isUserInteractionEnabled = false
        authorTextStack.translatesAutoresizingMaskIntoConstraints = false
        authorControl.addSubview(authorTextStack)

        followButton.accessibilityIdentifier = "zhihu.article.follow"
        followButton.setContentHuggingPriority(.required, for: .horizontal)
        followButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        followButton.addAction(UIAction { [weak self] _ in self?.onFollow?() }, for: .touchUpInside)
        followButton.translatesAutoresizingMaskIntoConstraints = false
        authorBar.addSubview(followButton)

        NSLayoutConstraint.activate([
            authorControl.topAnchor.constraint(equalTo: authorBar.topAnchor, constant: 14),
            authorControl.leadingAnchor.constraint(equalTo: authorBar.leadingAnchor, constant: 16),
            authorControl.trailingAnchor.constraint(lessThanOrEqualTo: followButton.leadingAnchor, constant: -12),
            authorControl.bottomAnchor.constraint(equalTo: authorBar.bottomAnchor, constant: -8),

            authorAvatarView.leadingAnchor.constraint(equalTo: authorControl.leadingAnchor),
            authorAvatarView.centerYAnchor.constraint(equalTo: authorControl.centerYAnchor),
            authorAvatarView.topAnchor.constraint(greaterThanOrEqualTo: authorControl.topAnchor),
            authorAvatarView.bottomAnchor.constraint(lessThanOrEqualTo: authorControl.bottomAnchor),
            authorAvatarView.widthAnchor.constraint(equalToConstant: 38),
            authorAvatarView.heightAnchor.constraint(equalToConstant: 38),

            authorTextStack.leadingAnchor.constraint(equalTo: authorAvatarView.trailingAnchor, constant: 10),
            authorTextStack.trailingAnchor.constraint(equalTo: authorControl.trailingAnchor),
            authorTextStack.centerYAnchor.constraint(equalTo: authorControl.centerYAnchor),

            followButton.trailingAnchor.constraint(equalTo: authorBar.trailingAnchor, constant: -16),
            followButton.centerYAnchor.constraint(equalTo: authorControl.centerYAnchor),
            followButton.heightAnchor.constraint(equalToConstant: 30),
        ])
        addArrangedSubview(authorBar)

        // Sub-meta line ("288 人赞同了该回答")
        let subMetaContainer = UIView()
        subMetaLabel.font = .systemFont(ofSize: 13, weight: .regular)
        subMetaLabel.textColor = ZhihuArticleFormatter.mutedInk
        subMetaLabel.accessibilityIdentifier = "zhihu.article.submeta"
        subMetaLabel.translatesAutoresizingMaskIntoConstraints = false
        subMetaContainer.addSubview(subMetaLabel)
        NSLayoutConstraint.activate([
            subMetaLabel.topAnchor.constraint(equalTo: subMetaContainer.topAnchor, constant: 2),
            subMetaLabel.leadingAnchor.constraint(equalTo: subMetaContainer.leadingAnchor, constant: 16),
            subMetaLabel.trailingAnchor.constraint(equalTo: subMetaContainer.trailingAnchor, constant: -16),
            subMetaLabel.bottomAnchor.constraint(equalTo: subMetaContainer.bottomAnchor, constant: -10),
        ])
        addArrangedSubview(subMetaContainer)

        // Notice banner (guest login prompt / locked notice)
        noticeBanner.backgroundColor = ZhihuArticleFormatter.chipFill
        noticeBanner.applyContinuousCorners(10)
        noticeBanner.isHidden = true
        noticeBanner.translatesAutoresizingMaskIntoConstraints = false

        noticeLabel.font = .systemFont(ofSize: 13.5, weight: .regular)
        noticeLabel.textColor = Theme.textSecondary
        noticeLabel.numberOfLines = 0
        noticeLabel.translatesAutoresizingMaskIntoConstraints = false

        var loginCfg = UIButton.Configuration.filled()
        loginCfg.baseBackgroundColor = ZhihuArticleFormatter.zhihuBlue
        loginCfg.baseForegroundColor = .white
        loginCfg.cornerStyle = .capsule
        loginCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 14, bottom: 6, trailing: 14)
        loginCfg.attributedTitle = AttributedString("去登录", attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13, weight: .semibold)]))
        noticeLoginButton.configuration = loginCfg
        noticeLoginButton.setContentHuggingPriority(.required, for: .horizontal)
        noticeLoginButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        noticeLoginButton.addAction(UIAction { [weak self] _ in self?.onLogin?() }, for: .touchUpInside)
        noticeLoginButton.translatesAutoresizingMaskIntoConstraints = false

        let noticeRow = UIStackView(arrangedSubviews: [noticeLabel, noticeLoginButton])
        noticeRow.axis = .horizontal
        noticeRow.alignment = .center
        noticeRow.spacing = 12
        noticeRow.translatesAutoresizingMaskIntoConstraints = false
        noticeBanner.addSubview(noticeRow)
        NSLayoutConstraint.activate([
            noticeRow.topAnchor.constraint(equalTo: noticeBanner.topAnchor, constant: 12),
            noticeRow.leadingAnchor.constraint(equalTo: noticeBanner.leadingAnchor, constant: 14),
            noticeRow.trailingAnchor.constraint(equalTo: noticeBanner.trailingAnchor, constant: -14),
            noticeRow.bottomAnchor.constraint(equalTo: noticeBanner.bottomAnchor, constant: -12),
        ])

        let noticeWrapper = UIView()
        noticeWrapper.addSubview(noticeBanner)
        NSLayoutConstraint.activate([
            noticeBanner.topAnchor.constraint(equalTo: noticeWrapper.topAnchor, constant: 4),
            noticeBanner.leadingAnchor.constraint(equalTo: noticeWrapper.leadingAnchor, constant: 16),
            noticeBanner.trailingAnchor.constraint(equalTo: noticeWrapper.trailingAnchor, constant: -16),
            noticeBanner.bottomAnchor.constraint(equalTo: noticeWrapper.bottomAnchor, constant: -8),
        ])
        addArrangedSubview(noticeWrapper)

        // Body
        bodyStack.axis = .vertical
        bodyStack.alignment = .fill
        bodyStack.spacing = 16
        bodyStack.isLayoutMarginsRelativeArrangement = true
        bodyStack.directionalLayoutMargins = NSDirectionalEdgeInsets(top: 6, leading: 16, bottom: 24, trailing: 16)
        bodyStack.accessibilityIdentifier = "zhihu.article.body"
        addArrangedSubview(bodyStack)

        // Loading & retry
        loadingIndicator.hidesWhenStopped = true
        loadingIndicator.heightAnchor.constraint(equalToConstant: 44).isActive = true
        addArrangedSubview(loadingIndicator)

        var retryCfg = UIButton.Configuration.plain()
        retryCfg.baseForegroundColor = ZhihuArticleFormatter.zhihuBlue
        retryCfg.title = "正文加载失败，点击重试"
        retryButton.configuration = retryCfg
        retryButton.isHidden = true
        retryButton.heightAnchor.constraint(equalToConstant: 44).isActive = true
        retryButton.addAction(UIAction { [weak self] _ in self?.onRetry?() }, for: .touchUpInside)
        addArrangedSubview(retryButton)
    }

    func merge(_ loaded: MediaDetailData) {
        let fresh = NoteSocial(card: loaded.card, detail: loaded)
        if !pendingActions.contains(.like) {
            social.liked = fresh.liked
            social.likeCount = fresh.likeCount
        }
        if !pendingActions.contains(.collect) {
            social.collected = fresh.collected
            social.collectCount = fresh.collectCount
        }
        if !pendingActions.contains(.follow) {
            social.followed = fresh.followed
        }
        social.commentCount = max(fresh.commentCount, social.commentCount)
    }

    func renderAuthor(_ authorCard: MediaCard, contentKind: String) {
        let fallbackNameFromChapter: String = {
            guard authorCard.author.isEmpty, let chTitle = chapter?.title else { return "" }
            if let dot = chTitle.range(of: " · ") {
                return String(chTitle[..<dot.lowerBound]).trimmingCharacters(in: .whitespaces)
            }
            return ""
        }()
        let authorName = authorCard.author.isEmpty ? fallbackNameFromChapter : authorCard.author
        let headline = (authorCard.extra["authorHeadline"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)

        authorBar.isHidden = authorName.isEmpty
        if !authorName.isEmpty {
            authorAvatarView.configure(
                name: authorName,
                mood: authorCard.artworkMood,
                fontSize: 15,
                avatarURL: authorCard.authorAvatarURL
            )
            authorNameLabel.text = authorName
            authorHeadlineLabel.text = headline
            authorHeadlineLabel.isHidden = headline.isEmpty || headline == authorName

            followButton.isHidden = authorCard.creatorId.isEmpty && !social.followed
            var fCfg = UIButton.Configuration.filled()
            fCfg.cornerStyle = .capsule
            fCfg.contentInsets = NSDirectionalEdgeInsets(top: 5, leading: 14, bottom: 5, trailing: 14)
            fCfg.baseBackgroundColor = social.followed ? Theme.surfaceElevated : ZhihuArticleFormatter.followPillFill
            fCfg.baseForegroundColor = social.followed ? Theme.textSecondary : ZhihuArticleFormatter.zhihuBlue
            fCfg.attributedTitle = AttributedString(
                social.followed ? "已关注" : "+ 关注",
                attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 13.5, weight: .semibold)])
            )
            followButton.configuration = fCfg
            followButton.accessibilityLabel = social.followed ? "已关注 \(authorName)" : "关注 \(authorName)"
        }

        let pubTime = authorCard.extra["pubTime"]?.stringValue ?? ""
        let subMeta = ZhihuArticleFormatter.subMetaText(
            upvoteCount: social.likeCount,
            contentKind: contentKind,
            pubTime: pubTime
        )
        subMetaLabel.text = subMeta
        subMetaLabel.superview?.isHidden = subMeta.isEmpty
    }

    func renderBody(_ body: (blocks: [ZhihuArticleBlock], galleryURLs: [URL])) {
        let noticeText = (chapter?.notice ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let showNotice = !noticeText.isEmpty || chapter?.locked == true
        noticeBanner.isHidden = !showNotice
        noticeBanner.superview?.isHidden = !showNotice
        if showNotice {
            noticeLabel.text = noticeText.isEmpty ? "需要登录后查看完整内容" : noticeText
        }

        bodyStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        for block in body.blocks {
            switch block {
            case .paragraph(let text, let isTimestamp):
                let label = UILabel()
                label.numberOfLines = 0
                if isTimestamp {
                    label.font = .systemFont(ofSize: 13, weight: .regular)
                    label.textColor = ZhihuArticleFormatter.mutedInk
                    label.text = text
                } else {
                    let para = NSMutableParagraphStyle()
                    para.lineHeightMultiple = 1.68
                    para.paragraphSpacing = 0
                    label.attributedText = NSAttributedString(
                        string: text,
                        attributes: [
                            .font: UIFont.systemFont(ofSize: 16.5, weight: .regular),
                            .foregroundColor: Theme.textPrimary,
                            .paragraphStyle: para,
                        ]
                    )
                }
                bodyStack.addArrangedSubview(label)

            case .image(let url, let hwRatio, let galleryIndex):
                let imageView = ZhihuInlineImageView(url: url, heightToWidthRatio: hwRatio) { [weak self] in
                    self?.onOpenImage?(body.galleryURLs, galleryIndex)
                }
                bodyStack.addArrangedSubview(imageView)
            }
        }

        if isLoading {
            loadingIndicator.isHidden = false
            loadingIndicator.startAnimating()
        } else {
            loadingIndicator.stopAnimating()
            loadingIndicator.isHidden = true
        }

        if let error, body.blocks.isEmpty {
            retryButton.isHidden = false
            retryButton.configuration?.title = "正文加载失败（\(error)），点击重试"
        } else {
            retryButton.isHidden = true
        }
    }
}
