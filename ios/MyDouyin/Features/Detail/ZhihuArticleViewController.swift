import UIKit

// MARK: - Zhihu Article Layout & Metadata Helpers (Pure, Testable)

enum ZhihuArticleBlock: Equatable, Sendable {
    case paragraph(text: String, isTimestamp: Bool)
    /// `heightToWidthRatio` is height / width (0 when unknown).
    case image(url: URL, heightToWidthRatio: Double, galleryIndex: Int)
}

enum ZhihuArticleFormatter {
    static let zhihuBlue = UIColor(hex: 0x1772F6)
    static let followPillFill = Theme.dynamic(
        light: UIColor(hex: 0xEBF5FF),
        dark: UIColor(hex: 0x1772F6, alpha: 0.20)
    )
    static let mutedInk = Theme.dynamic(
        light: UIColor(hex: 0x8590A6),
        dark: UIColor(white: 1.0, alpha: 0.48)
    )
    static let chipFill = Theme.dynamic(
        light: UIColor(hex: 0xF6F7F9),
        dark: UIColor(white: 1.0, alpha: 0.08)
    )

    static func buildBlocks(
        chapter: ReadChapterData?,
        detail: MediaDetailData?,
        fallbackExcerpt: String
    ) -> (blocks: [ZhihuArticleBlock], galleryURLs: [URL]) {
        var blocks: [ZhihuArticleBlock] = []
        var galleryURLs: [URL] = []

        if let chapter, (!chapter.paragraphs.isEmpty || !chapter.images.isEmpty) {
            var imagesByIndex: [Int: [ReadChapterImage]] = [:]
            for img in chapter.images {
                imagesByIndex[img.index, default: []].append(img)
            }
            let total = chapter.paragraphs.count
            for idx in 0..<total {
                if let imgs = imagesByIndex.removeValue(forKey: idx) {
                    for img in imgs {
                        let gIdx = galleryURLs.count
                        galleryURLs.append(img.url)
                        blocks.append(.image(url: img.url, heightToWidthRatio: img.ratio, galleryIndex: gIdx))
                    }
                }
                let text = chapter.paragraphs[idx].trimmingCharacters(in: .whitespacesAndNewlines)
                if !text.isEmpty {
                    let isTimestamp = idx == total - 1 && (text.hasPrefix("发布于 ") || text.hasPrefix("编辑于 "))
                    blocks.append(.paragraph(text: text, isTimestamp: isTimestamp))
                }
            }
            for idx in imagesByIndex.keys.sorted() {
                for img in imagesByIndex[idx] ?? [] {
                    let gIdx = galleryURLs.count
                    galleryURLs.append(img.url)
                    blocks.append(.image(url: img.url, heightToWidthRatio: img.ratio, galleryIndex: gIdx))
                }
            }
            if !blocks.isEmpty {
                return (blocks, galleryURLs)
            }
        }

        if let postBody = detail?.postBody, !postBody.blocks.isEmpty {
            for blk in postBody.blocks {
                switch blk {
                case .image(let imgIdx, let widthToHeight):
                    guard postBody.images.indices.contains(imgIdx) else { continue }
                    let url = postBody.images[imgIdx]
                    let gIdx = galleryURLs.count
                    galleryURLs.append(url)
                    let hwRatio = widthToHeight > 0 ? (1.0 / widthToHeight) : 0
                    blocks.append(.image(url: url, heightToWidthRatio: hwRatio, galleryIndex: gIdx))
                case .text(_, let text):
                    let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !trimmed.isEmpty {
                        blocks.append(.paragraph(text: trimmed, isTimestamp: false))
                    }
                }
            }
            if !blocks.isEmpty {
                return (blocks, galleryURLs)
            }
        }

        let fallback = (detail?.description.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 }
            ?? fallbackExcerpt.trimmingCharacters(in: .whitespacesAndNewlines)
        if !fallback.isEmpty {
            for line in fallback.split(separator: "\n", omittingEmptySubsequences: true) {
                let trimmed = String(line).trimmingCharacters(in: .whitespacesAndNewlines)
                if !trimmed.isEmpty {
                    blocks.append(.paragraph(text: trimmed, isTimestamp: false))
                }
            }
        }
        return (blocks, galleryURLs)
    }

    static func questionMetaText(
        card: MediaCard,
        detail: MediaDetailData?,
        episodes: [EpisodeItem],
        answerDetail: MediaDetailData? = nil
    ) -> String {
        let extras = [answerDetail?.card.extra, detail?.card.extra, card.extra].compactMap { $0 }
        func firstString(_ key: String) -> String {
            for ex in extras {
                if let v = ex[key]?.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines), !v.isEmpty {
                    return v
                }
            }
            return ""
        }
        func maxInt(_ key: String) -> Int {
            extras.compactMap { $0[key]?.intValue }.max() ?? 0
        }

        let kind = firstString("contentKind").lowercased()
        let brand = card.source.label.isEmpty ? "知乎" : card.source.label

        if kind == "article" {
            let pub = firstString("pubTime")
            return pub.isEmpty ? "\(brand)专栏" : "\(brand)专栏 · \(pub)"
        }
        if kind == "pin" || kind == "gallery" {
            let pub = firstString("pubTime")
            return pub.isEmpty ? "\(brand)想法" : "\(brand)想法 · \(pub)"
        }

        let explicitAnswerCount = maxInt("answerCount")
        let workId = firstString("workId").lowercased()
        let isQuestionLinked = kind == "question" || card.id.hasPrefix("question:") || workId.hasPrefix("question:")
        let detailEpisodes = max(detail?.card.totalEpisodes ?? 0, answerDetail?.card.totalEpisodes ?? 0)
        let answerCount: Int
        if explicitAnswerCount > 0 || isQuestionLinked || detailEpisodes > 1 || episodes.count > 1 {
            answerCount = max(explicitAnswerCount, detailEpisodes, episodes.count)
        } else {
            answerCount = 0
        }

        var parts = [brand]
        if answerCount > 0 {
            parts.append("\(formatWithCommas(answerCount)) 个回答")
        }
        let progress = firstString("progressText")
        var addedFollowers = false
        if !progress.isEmpty {
            let firstSegment = progress.split(separator: "·").first.map { String($0).trimmingCharacters(in: .whitespaces) } ?? ""
            if firstSegment.hasPrefix("关注者 ") {
                let countPart = firstSegment.replacingOccurrences(of: "关注者 ", with: "")
                if !countPart.isEmpty {
                    parts.append("\(countPart) 个关注")
                    addedFollowers = true
                }
            }
        }
        if !addedFollowers {
            let followerCount = maxInt("followerCount")
            if followerCount > 0 {
                parts.append("\(formatWithCommas(followerCount)) 个关注")
            }
        }
        let joined = parts.joined(separator: " · ")
        return episodes.count > 1 || answerCount > 1 ? "\(joined) ›" : joined
    }

    static func questionDescription(
        card: MediaCard,
        rootDetail: MediaDetailData?,
        answerDetail: MediaDetailData? = nil
    ) -> String {
        let extras = [answerDetail?.card.extra, rootDetail?.card.extra, card.extra].compactMap { $0 }
        for ex in extras {
            if let desc = ex["questionDesc"]?.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines), !desc.isEmpty {
                return desc
            }
        }
        let kind = (rootDetail?.card.extra["contentKind"]?.stringValue ?? card.extra["contentKind"]?.stringValue ?? "").lowercased()
        if kind == "question" || card.id.hasPrefix("question:") {
            let fallback = (rootDetail?.description ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if !fallback.isEmpty {
                return fallback
            }
        }
        return ""
    }

    static func questionImageURLs(
        card: MediaCard,
        rootDetail: MediaDetailData?,
        answerDetail: MediaDetailData? = nil
    ) -> [URL] {
        let extras = [answerDetail?.card.extra, rootDetail?.card.extra, card.extra].compactMap { $0 }
        var seen = Set<String>()
        var urls: [URL] = []
        for ex in extras {
            guard case .array(let items) = ex["questionImages"] else { continue }
            for item in items {
                guard let raw = item.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines),
                      !raw.isEmpty,
                      seen.insert(raw).inserted,
                      let url = URL(string: raw) else { continue }
                urls.append(url)
            }
            if !urls.isEmpty { break }
        }
        return urls
    }

    static func shouldCollapseQuestionDescription(_ text: String, images: [URL]) -> Bool {
        if !images.isEmpty { return true }
        if text.count > 85 { return true }
        let lineCount = text.split(separator: "\n", omittingEmptySubsequences: false).count
        return lineCount > 3
    }

    static func subMetaText(upvoteCount: Int, contentKind: String, pubTime: String) -> String {
        if upvoteCount > 0 {
            let num = formatWithCommas(upvoteCount)
            switch contentKind.lowercased() {
            case "article": return "\(num) 人赞同了该文章"
            case "pin", "gallery": return "\(num) 人赞了该想法"
            default: return "\(num) 人赞同了该回答"
            }
        }
        return pubTime.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    static func shareURL(for card: MediaCard) -> URL? {
        if let explicit = ["shareUrl", "url", "webUrl"].lazy.compactMap({ card.extra[$0]?.stringValue }).first,
           let url = URL(string: explicit) {
            return url
        }
        let parts = card.id.split(separator: ":", maxSplits: 1).map(String.init)
        guard parts.count == 2, !parts[1].isEmpty else { return nil }
        switch parts[0].lowercased() {
        case "question": return URL(string: "https://www.zhihu.com/question/\(parts[1])")
        case "answer": return URL(string: "https://www.zhihu.com/answer/\(parts[1])")
        case "article": return URL(string: "https://zhuanlan.zhihu.com/p/\(parts[1])")
        case "pin": return URL(string: "https://www.zhihu.com/pin/\(parts[1])")
        case "zvideo": return URL(string: "https://www.zhihu.com/zvideo/\(parts[1])")
        default: return nil
        }
    }

    static func formatWithCommas(_ value: Int) -> String {
        let formatter = NumberFormatter()
        formatter.numberStyle = .decimal
        formatter.groupingSeparator = ","
        return formatter.string(from: NSNumber(value: max(0, value))) ?? "\(value)"
    }
}

// MARK: - ZhihuArticleViewController

/// Official Zhihu-style answer / article detail screen:
/// clean white top bar, bold question header + answer switcher, 38pt author bar with `#EBF5FF`
/// `+ 关注` pill, `N 人赞同了该回答` sub-meta, spacious 16.5pt typography with full-width inline
/// images, and fixed bottom interaction bar (compact author chip + upvote/downvote/collect/comments).
@MainActor
final class ZhihuArticleViewController: UIViewController {

    private let card: MediaCard
    private let store: AppStore
    private let router: AppRouting

    private var rootDetail: MediaDetailData?
    private var episodes: [EpisodeItem] = []
    private var questionImageURLs: [URL] = []
    private var isQuestionDescExpanded = false

    /// The answer opened or switched to, and those read on to below it (#1585).
    private var answers: [ZhihuAnswerView]
    /// The one being read, which the bar at the bottom acts on.
    private var reading: ZhihuAnswerView
    private var loadTask: Task<Void, Never>?
    /// An answer opened by itself lists the others of its question after it, read from that question (#1571).
    private var siblingsQuestionId: String?
    private var siblingsTask: Task<Void, Never>?
    private let answerPan = UIPanGestureRecognizer()
    private weak var previousPopDelegate: UIGestureRecognizerDelegate?

    /// The card that upvote / collect / follow / comments on `answer` act on.
    private func targetCard(of answer: ZhihuAnswerView) -> MediaCard {
        if let detail = answer.detail { return detail.card }
        let base = rootDetail?.card ?? card
        let listed = answer.isRoot ? nil : episodes[answer.index]
        guard let itemId = answer.chapter?.itemId ?? listed.map(answerId), !itemId.isEmpty, !itemId.hasPrefix("guest:"), itemId != card.id else {
            return base
        }
        return MediaCard(
            id: itemId,
            source: base.source,
            title: base.title,
            subtitle: base.subtitle,
            author: base.author,
            authorId: base.authorId,
            aspect: base.aspect,
            badge: base.badge,
            categoryTag: base.categoryTag,
            score: base.score,
            durationSec: 0,
            progressSec: 0,
            episode: answer.index + 1,
            totalEpisodes: max(episodes.count, base.totalEpisodes),
            isLive: false,
            isVertical: false,
            viewerCountText: "",
            likeCountText: base.likeCountText,
            commentCountText: base.commentCountText,
            publishedText: base.publishedText,
            artworkMood: base.artworkMood,
            artworkMonogram: base.artworkMonogram,
            coverURL: base.coverURL,
            extra: base.extra,
            authorAvatarURL: base.authorAvatarURL
        )
    }

    private func authorCard(of answer: ZhihuAnswerView) -> MediaCard {
        if let detail = answer.detail { return detail.card }
        guard !answer.isRoot else { return rootDetail?.card ?? card }
        // Till its detail is here, all that is known of another answer's author is the name in the list.
        let listed = episodes[answer.index]
        return makeCard(id: answerId(of: listed), author: listed.title.components(separatedBy: " · ").first ?? "")
    }

    /// The core's episode ids are `id|token`.
    private func answerId(of episode: EpisodeItem) -> String {
        episode.id.components(separatedBy: "|").first ?? episode.id
    }

    private func makeCard(id: String, author: String = "", extra: [String: JSONValue] = [:]) -> MediaCard {
        let base = rootDetail?.card ?? card
        return MediaCard(
            id: id,
            source: base.source,
            title: base.title,
            subtitle: "",
            author: author,
            authorId: "",
            aspect: .landscape,
            badge: "",
            categoryTag: "",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 0,
            totalEpisodes: base.totalEpisodes,
            isLive: false,
            isVertical: false,
            viewerCountText: "",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: base.artworkMood,
            artworkMonogram: base.artworkMonogram,
            coverURL: nil,
            extra: extra
        )
    }

    private func questionCard(_ qid: String) -> MediaCard {
        makeCard(id: qid, extra: ["contentKind": .string("question"), "workId": .string(qid)])
    }

    private func contentKind(of target: MediaCard) -> String {
        let k = target.extra["contentKind"]?.stringValue
            ?? rootDetail?.card.extra["contentKind"]?.stringValue
            ?? card.extra["contentKind"]?.stringValue
            ?? ""
        if !k.isEmpty { return k }
        if target.id.hasPrefix("article:") { return "article" }
        if target.id.hasPrefix("pin:") { return "pin" }
        return "answer"
    }

    // MARK: - Views

    private let navAppearance = UINavigationBarAppearance()
    private let scrollView = UIScrollView()
    private let contentStack = UIStackView()

    // Question header
    private let headerContainer = UIView()
    private let titleLabel = UILabel()
    private let answerPickerCircleButton = UIButton(type: .system)
    private let headerMetaStack = UIStackView()
    private let questionMetaButton = UIButton(type: .system)
    private let questionDescBox = UIView()
    private let questionDescStack = UIStackView()
    private let questionDescLabel = UILabel()
    private let questionImagesStack = UIStackView()
    private let questionDescToggleButton = UIButton(type: .system)
    private let headerHairline = UIView()

    private let answersStack = UIStackView()
    private let answersEndButton = UIButton(type: .system)

    // Fixed bottom interaction bar
    private let bottomBar = UIView()
    private let bottomHairline = UIView()
    private let compactAuthorChip = UIView()
    private let compactAuthorTap = UIControl()
    private let compactAvatarView = AvatarBadgeView()
    private let compactNameLabel = UILabel()
    private let compactFollowButton = UIButton(type: .system)
    private let upvoteButton = ZhihuBarActionButton()
    private let downvoteButton = ZhihuBarActionButton()
    private let collectButton = ZhihuBarActionButton()
    private let commentsButton = ZhihuBarActionButton()

    // MARK: - Init

    init(card: MediaCard, store: AppStore, router: AppRouting) {
        self.card = card
        self.store = store
        self.router = router
        reading = ZhihuAnswerView(index: 0, isRoot: true, social: NoteSocial(card: card, detail: nil))
        answers = [reading]
        super.init(nibName: nil, bundle: nil)
        hidesBottomBarWhenPushed = true
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        loadTask?.cancel()
        siblingsTask?.cancel()
    }

    // MARK: - Lifecycle

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = Theme.surface
        buildNavigationBar()
        buildScrollContent()
        buildBottomBar()
        renderAll()
        loadInitialContent()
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
        if #available(iOS 26.0, *) {
            // It can begin away from the edge: the answer before this one comes first.
            navigationController?.interactiveContentPopGestureRecognizer?.require(toFail: answerPan)
        }
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        if let pop = navigationController?.interactivePopGestureRecognizer, pop.delegate === self {
            pop.delegate = previousPopDelegate
        }
    }

    // MARK: - Navigation Bar

    private func buildNavigationBar() {
        navAppearance.configureWithOpaqueBackground()
        navAppearance.backgroundColor = Theme.surface
        navAppearance.shadowColor = .clear
        navigationItem.standardAppearance = navAppearance
        navigationItem.scrollEdgeAppearance = navAppearance
        navigationItem.compactAppearance = navAppearance
        navigationItem.title = ""
        navigationItem.hidesBackButton = true

        let isModalRoot = navigationController?.viewControllers.first === self && presentingViewController != nil
        var backCfg = UIButton.Configuration.plain()
        backCfg.image = UIImage(
            systemName: isModalRoot ? "xmark" : "chevron.left",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 18, weight: .semibold)
        )
        backCfg.baseForegroundColor = Theme.textPrimary
        backCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 0, bottom: 6, trailing: 6)
        let backBtn = UIButton(configuration: backCfg)
        backBtn.accessibilityIdentifier = "zhihu.back"
        backBtn.accessibilityLabel = isModalRoot ? "关闭" : "返回"
        backBtn.addAction(UIAction { [weak self] _ in self?.close() }, for: .touchUpInside)

        var searchCfg = UIButton.Configuration.plain()
        searchCfg.image = UIImage(
            systemName: "magnifyingglass",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 17, weight: .regular)
        )
        searchCfg.baseForegroundColor = Theme.textPrimary
        searchCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 6, bottom: 6, trailing: 4)
        let searchBtn = UIButton(configuration: searchCfg)
        searchBtn.accessibilityIdentifier = "zhihu.search"
        searchBtn.accessibilityLabel = "搜索"
        searchBtn.addAction(UIAction { [weak self] _ in self?.openSearch() }, for: .touchUpInside)

        var shareCfg = UIButton.Configuration.plain()
        shareCfg.image = UIImage(
            systemName: "square.and.arrow.up",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 17, weight: .regular)
        )
        shareCfg.baseForegroundColor = Theme.textPrimary
        shareCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 4, bottom: 6, trailing: 0)
        let shareBtn = UIButton(configuration: shareCfg)
        shareBtn.accessibilityIdentifier = "zhihu.share"
        shareBtn.accessibilityLabel = "分享"
        shareBtn.addAction(UIAction { [weak self] _ in self?.shareArticle(from: shareBtn) }, for: .touchUpInside)

        navigationItem.leftBarButtonItem = UIBarButtonItem(customView: backBtn)
        navigationItem.rightBarButtonItems = [UIBarButtonItem(customView: shareBtn), UIBarButtonItem(customView: searchBtn)]
    }

    // MARK: - Content Construction

    private func buildScrollContent() {
        scrollView.backgroundColor = Theme.surface
        scrollView.alwaysBounceVertical = true
        scrollView.delegate = self
        scrollView.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(scrollView)

        answerPan.maximumNumberOfTouches = 1
        answerPan.delegate = self
        answerPan.addTarget(self, action: #selector(handleAnswerPan(_:)))
        scrollView.addGestureRecognizer(answerPan)
        scrollView.panGestureRecognizer.require(toFail: answerPan)

        contentStack.axis = .vertical
        contentStack.alignment = .fill
        contentStack.spacing = 0
        contentStack.translatesAutoresizingMaskIntoConstraints = false
        scrollView.addSubview(contentStack)

        // 1. Question / Article Header
        headerContainer.backgroundColor = Theme.surface
        headerContainer.translatesAutoresizingMaskIntoConstraints = false

        titleLabel.font = .systemFont(ofSize: 20.5, weight: .bold)
        titleLabel.textColor = Theme.textPrimary
        titleLabel.numberOfLines = 0
        titleLabel.accessibilityIdentifier = "zhihu.article.title"
        titleLabel.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(titleLabel)

        var pickerCfg = UIButton.Configuration.filled()
        pickerCfg.baseBackgroundColor = Theme.surface
        pickerCfg.baseForegroundColor = Theme.textPrimary
        pickerCfg.cornerStyle = .capsule
        pickerCfg.image = UIImage(
            systemName: "chevron.down",
            withConfiguration: UIImage.SymbolConfiguration(pointSize: 12, weight: .semibold)
        )
        pickerCfg.contentInsets = .zero
        answerPickerCircleButton.configuration = pickerCfg
        answerPickerCircleButton.layer.borderWidth = 0.5
        answerPickerCircleButton.layer.borderColor = Theme.hairlineStrong.cgColor
        answerPickerCircleButton.layer.shadowColor = UIColor.black.cgColor
        answerPickerCircleButton.layer.shadowOpacity = 0.08
        answerPickerCircleButton.layer.shadowRadius = 4
        answerPickerCircleButton.layer.shadowOffset = CGSize(width: 0, height: 2)
        answerPickerCircleButton.isHidden = true
        answerPickerCircleButton.accessibilityLabel = "切换回答"
        answerPickerCircleButton.addAction(UIAction { [weak self] _ in self?.presentAnswerPicker() }, for: .touchUpInside)
        answerPickerCircleButton.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(answerPickerCircleButton)

        var metaCfg = UIButton.Configuration.plain()
        metaCfg.baseForegroundColor = ZhihuArticleFormatter.mutedInk
        metaCfg.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 0, bottom: 2, trailing: 4)
        questionMetaButton.configuration = metaCfg
        questionMetaButton.contentHorizontalAlignment = .leading
        questionMetaButton.accessibilityIdentifier = "zhihu.article.meta"
        questionMetaButton.addAction(UIAction { [weak self] _ in self?.didTapQuestionMeta() }, for: .touchUpInside)

        questionDescBox.backgroundColor = ZhihuArticleFormatter.chipFill
        questionDescBox.applyContinuousCorners(10)
        questionDescBox.isHidden = true
        questionDescBox.accessibilityIdentifier = "zhihu.article.questionDescBox"

        questionDescLabel.font = .systemFont(ofSize: 14, weight: .regular)
        questionDescLabel.textColor = Theme.textSecondary
        questionDescLabel.numberOfLines = 3
        questionDescLabel.lineBreakMode = .byTruncatingTail
        questionDescLabel.accessibilityIdentifier = "zhihu.article.questionDesc"

        questionImagesStack.axis = .vertical
        questionImagesStack.alignment = .fill
        questionImagesStack.spacing = 8
        questionImagesStack.isHidden = true

        var toggleCfg = UIButton.Configuration.plain()
        toggleCfg.baseForegroundColor = ZhihuArticleFormatter.zhihuBlue
        toggleCfg.contentInsets = NSDirectionalEdgeInsets(top: 2, leading: 0, bottom: 0, trailing: 6)
        questionDescToggleButton.configuration = toggleCfg
        questionDescToggleButton.contentHorizontalAlignment = .leading
        questionDescToggleButton.isHidden = true
        questionDescToggleButton.accessibilityIdentifier = "zhihu.article.questionDescToggle"
        questionDescToggleButton.addAction(UIAction { [weak self] _ in self?.toggleQuestionDescription() }, for: .touchUpInside)

        questionDescStack.axis = .vertical
        questionDescStack.alignment = .fill
        questionDescStack.spacing = 6
        questionDescStack.addArrangedSubview(questionDescLabel)
        questionDescStack.addArrangedSubview(questionImagesStack)
        questionDescStack.addArrangedSubview(questionDescToggleButton)
        questionDescStack.translatesAutoresizingMaskIntoConstraints = false
        questionDescBox.addSubview(questionDescStack)
        NSLayoutConstraint.activate([
            questionDescStack.topAnchor.constraint(equalTo: questionDescBox.topAnchor, constant: 10),
            questionDescStack.leadingAnchor.constraint(equalTo: questionDescBox.leadingAnchor, constant: 12),
            questionDescStack.trailingAnchor.constraint(equalTo: questionDescBox.trailingAnchor, constant: -12),
            questionDescStack.bottomAnchor.constraint(equalTo: questionDescBox.bottomAnchor, constant: -10),
        ])

        headerMetaStack.axis = .vertical
        headerMetaStack.alignment = .fill
        headerMetaStack.spacing = 8
        headerMetaStack.addArrangedSubview(questionMetaButton)
        headerMetaStack.addArrangedSubview(questionDescBox)
        headerMetaStack.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(headerMetaStack)

        headerHairline.backgroundColor = Theme.hairline
        headerHairline.translatesAutoresizingMaskIntoConstraints = false
        headerContainer.addSubview(headerHairline)

        NSLayoutConstraint.activate([
            titleLabel.topAnchor.constraint(equalTo: headerContainer.topAnchor, constant: 8),
            titleLabel.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor, constant: 16),
            titleLabel.trailingAnchor.constraint(lessThanOrEqualTo: answerPickerCircleButton.leadingAnchor, constant: -10),

            answerPickerCircleButton.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor, constant: -16),
            answerPickerCircleButton.topAnchor.constraint(equalTo: titleLabel.topAnchor, constant: 2),
            answerPickerCircleButton.widthAnchor.constraint(equalToConstant: 32),
            answerPickerCircleButton.heightAnchor.constraint(equalToConstant: 32),

            headerMetaStack.topAnchor.constraint(equalTo: titleLabel.bottomAnchor, constant: 8),
            headerMetaStack.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor, constant: 16),
            headerMetaStack.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor, constant: -16),

            headerHairline.topAnchor.constraint(equalTo: headerMetaStack.bottomAnchor, constant: 12),
            headerHairline.leadingAnchor.constraint(equalTo: headerContainer.leadingAnchor),
            headerHairline.trailingAnchor.constraint(equalTo: headerContainer.trailingAnchor),
            headerHairline.bottomAnchor.constraint(equalTo: headerContainer.bottomAnchor),
            headerHairline.heightAnchor.constraint(equalToConstant: 0.5),
        ])
        contentStack.addArrangedSubview(headerContainer)

        // 2. The answers, each below the one before
        answersStack.axis = .vertical
        contentStack.addArrangedSubview(answersStack)
        show(answers[0])

        // 3. The end of the answers there are to read on to
        var endCfg = UIButton.Configuration.plain()
        endCfg.baseForegroundColor = ZhihuArticleFormatter.mutedInk
        endCfg.contentInsets = NSDirectionalEdgeInsets(top: 20, leading: 16, bottom: 20, trailing: 16)
        answersEndButton.configuration = endCfg
        answersEndButton.accessibilityIdentifier = "zhihu.article.answersEnd"
        answersEndButton.addAction(UIAction { [weak self] _ in self?.presentAnswerPicker() }, for: .touchUpInside)
        contentStack.addArrangedSubview(answersEndButton)

        NSLayoutConstraint.activate([
            scrollView.topAnchor.constraint(equalTo: view.topAnchor),
            scrollView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            scrollView.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            contentStack.topAnchor.constraint(equalTo: scrollView.contentLayoutGuide.topAnchor),
            contentStack.leadingAnchor.constraint(equalTo: scrollView.contentLayoutGuide.leadingAnchor),
            contentStack.trailingAnchor.constraint(equalTo: scrollView.contentLayoutGuide.trailingAnchor),
            contentStack.bottomAnchor.constraint(equalTo: scrollView.contentLayoutGuide.bottomAnchor),
            contentStack.widthAnchor.constraint(equalTo: scrollView.frameLayoutGuide.widthAnchor),
        ])
    }

    // MARK: - Fixed Bottom Interaction Bar

    private func buildBottomBar() {
        bottomBar.backgroundColor = Theme.surface
        bottomBar.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(bottomBar)

        bottomHairline.backgroundColor = Theme.hairline
        bottomHairline.translatesAutoresizingMaskIntoConstraints = false
        bottomBar.addSubview(bottomHairline)

        // Left compact author chip
        compactAuthorChip.backgroundColor = ZhihuArticleFormatter.chipFill
        compactAuthorChip.applyContinuousCorners(18)
        compactAuthorChip.translatesAutoresizingMaskIntoConstraints = false

        compactAuthorTap.addTarget(self, action: #selector(didTapAuthor), for: .touchUpInside)
        compactAuthorTap.translatesAutoresizingMaskIntoConstraints = false
        compactAuthorChip.addSubview(compactAuthorTap)

        compactAvatarView.isUserInteractionEnabled = false
        compactAvatarView.translatesAutoresizingMaskIntoConstraints = false
        compactAuthorTap.addSubview(compactAvatarView)

        compactNameLabel.font = .systemFont(ofSize: 13, weight: .medium)
        compactNameLabel.textColor = Theme.textPrimary
        compactNameLabel.lineBreakMode = .byTruncatingTail
        compactNameLabel.translatesAutoresizingMaskIntoConstraints = false
        compactAuthorTap.addSubview(compactNameLabel)

        var compactFollowCfg = UIButton.Configuration.plain()
        compactFollowCfg.contentInsets = NSDirectionalEdgeInsets(top: 4, leading: 6, bottom: 4, trailing: 10)
        compactFollowCfg.baseForegroundColor = ZhihuArticleFormatter.zhihuBlue
        compactFollowButton.configuration = compactFollowCfg
        compactFollowButton.setContentHuggingPriority(.required, for: .horizontal)
        compactFollowButton.setContentCompressionResistancePriority(.required, for: .horizontal)
        compactFollowButton.addAction(UIAction { [weak self] _ in self.map { $0.toggleFollow($0.reading) } }, for: .touchUpInside)
        compactFollowButton.translatesAutoresizingMaskIntoConstraints = false
        compactAuthorChip.addSubview(compactFollowButton)

        NSLayoutConstraint.activate([
            compactAuthorChip.heightAnchor.constraint(equalToConstant: 34),

            compactAuthorTap.topAnchor.constraint(equalTo: compactAuthorChip.topAnchor),
            compactAuthorTap.leadingAnchor.constraint(equalTo: compactAuthorChip.leadingAnchor, constant: 4),
            compactAuthorTap.bottomAnchor.constraint(equalTo: compactAuthorChip.bottomAnchor),

            compactAvatarView.leadingAnchor.constraint(equalTo: compactAuthorTap.leadingAnchor),
            compactAvatarView.centerYAnchor.constraint(equalTo: compactAuthorTap.centerYAnchor),
            compactAvatarView.widthAnchor.constraint(equalToConstant: 24),
            compactAvatarView.heightAnchor.constraint(equalToConstant: 24),

            compactNameLabel.leadingAnchor.constraint(equalTo: compactAvatarView.trailingAnchor, constant: 5),
            compactNameLabel.trailingAnchor.constraint(equalTo: compactAuthorTap.trailingAnchor),
            compactNameLabel.centerYAnchor.constraint(equalTo: compactAuthorTap.centerYAnchor),
            compactNameLabel.widthAnchor.constraint(lessThanOrEqualToConstant: 56),

            compactFollowButton.leadingAnchor.constraint(equalTo: compactAuthorTap.trailingAnchor, constant: 1),
            compactFollowButton.trailingAnchor.constraint(equalTo: compactAuthorChip.trailingAnchor),
            compactFollowButton.centerYAnchor.constraint(equalTo: compactAuthorChip.centerYAnchor),
        ])

        compactNameLabel.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        compactAuthorChip.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)

        upvoteButton.accessibilityIdentifier = "zhihu.bar.upvote"
        upvoteButton.addAction(UIAction { [weak self] _ in self.map { $0.toggleUpvote($0.reading) } }, for: .touchUpInside)

        downvoteButton.accessibilityIdentifier = "zhihu.bar.downvote"
        downvoteButton.addAction(UIAction { [weak self] _ in self.map { $0.toggleDownvote($0.reading) } }, for: .touchUpInside)

        collectButton.accessibilityIdentifier = "zhihu.bar.collect"
        collectButton.addAction(UIAction { [weak self] _ in self.map { $0.toggleCollect($0.reading) } }, for: .touchUpInside)

        commentsButton.accessibilityIdentifier = "zhihu.bar.comments"
        commentsButton.addAction(UIAction { [weak self] _ in self?.openComments() }, for: .touchUpInside)

        let actionsStack = UIStackView(arrangedSubviews: [upvoteButton, downvoteButton, collectButton, commentsButton])
        actionsStack.axis = .horizontal
        actionsStack.alignment = .center
        actionsStack.spacing = 16
        actionsStack.setContentHuggingPriority(.required, for: .horizontal)
        actionsStack.setContentCompressionResistancePriority(.required, for: .horizontal)

        let spacer = UIView()
        spacer.setContentHuggingPriority(.defaultLow, for: .horizontal)

        let barRow = UIStackView(arrangedSubviews: [compactAuthorChip, spacer, actionsStack])
        barRow.axis = .horizontal
        barRow.alignment = .center
        barRow.spacing = 8
        barRow.translatesAutoresizingMaskIntoConstraints = false
        bottomBar.addSubview(barRow)

        NSLayoutConstraint.activate([
            bottomBar.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            bottomBar.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            bottomBar.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            scrollView.bottomAnchor.constraint(equalTo: bottomBar.topAnchor),

            bottomHairline.topAnchor.constraint(equalTo: bottomBar.topAnchor),
            bottomHairline.leadingAnchor.constraint(equalTo: bottomBar.leadingAnchor),
            bottomHairline.trailingAnchor.constraint(equalTo: bottomBar.trailingAnchor),
            bottomHairline.heightAnchor.constraint(equalToConstant: 0.5),

            barRow.topAnchor.constraint(equalTo: bottomBar.topAnchor, constant: 8),
            barRow.leadingAnchor.constraint(equalTo: bottomBar.leadingAnchor, constant: 16),
            barRow.trailingAnchor.constraint(equalTo: bottomBar.trailingAnchor, constant: -16),
            barRow.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -8),
            barRow.heightAnchor.constraint(equalToConstant: 36),
        ])
    }

    // MARK: - Data Loading

    private func loadInitialContent() {
        loadTask?.cancel()
        let root = answers[0]
        root.isLoading = true
        root.error = nil
        renderBody(of: root)

        loadTask = Task { [weak self] in
            guard let self else { return }
            async let detailResult: MediaDetailData? = try? await self.store.media().detail(for: self.card)
            async let chapterResult: Result<ReadChapterData, Error> = {
                do {
                    return .success(try await self.store.media().chapter(mode: self.card.source, bookId: self.card.id, itemId: ""))
                } catch {
                    return .failure(error)
                }
            }()

            let loadedDetail = await detailResult
            let loadedChapter = await chapterResult
            guard !Task.isCancelled else { return }

            if let loadedDetail {
                self.rootDetail = loadedDetail
                self.episodes = loadedDetail.routes.first?.episodes ?? []
                root.merge(loadedDetail)
            }

            switch loadedChapter {
            case .success(let ch):
                root.chapter = ch
                root.index = max(0, ch.chapterIndex)
                root.isLoading = false
                self.renderAll()
                self.loadSiblingAnswers()
                if ch.itemId != self.card.id {
                    await self.loadDetail(of: root, itemId: ch.itemId)
                }
            case .failure(let error):
                root.isLoading = false
                if self.rootDetail?.postBody == nil, self.rootDetail?.description.isEmpty ?? true {
                    root.error = PlaybackEngine.message(for: error)
                }
                self.renderAll()
            }
        }
    }

    private func loadSiblingAnswers() {
        guard card.id.hasPrefix("answer:"), episodes.count == 1, siblingsQuestionId == nil, let qid = parentQuestionId else { return }
        siblingsTask?.cancel()
        siblingsTask = Task { [weak self] in
            guard let self, let question = try? await self.store.media().detail(for: self.questionCard(qid)), !Task.isCancelled else { return }
            let others = (question.routes.first?.episodes ?? []).filter {
                $0.id.hasPrefix("answer:") && self.answerId(of: $0) != self.card.id
            }
            guard !others.isEmpty, self.episodes.count == 1 else { return }
            self.siblingsQuestionId = qid
            self.episodes += others
            self.renderHeader()
            self.answersDidChange()
        }
    }

    private func show(_ answer: ZhihuAnswerView) {
        answer.onOpenAuthor = { [weak self, weak answer] in answer.map { self?.openAuthor(of: $0) } }
        answer.onFollow = { [weak self, weak answer] in answer.map { self?.toggleFollow($0) } }
        answer.onLogin = { [weak self] in
            guard let self else { return }
            self.router.openAccounts(highlighting: self.card.source, from: self)
        }
        answer.onRetry = { [weak self, weak answer] in
            guard let self, let answer else { return }
            if answer.isRoot { self.loadInitialContent() } else { self.load(answer) }
        }
        answer.onOpenImage = { [weak self] urls, index in
            self?.present(ImageGalleryViewController(urls: urls, startIndex: index), animated: true)
        }
        answersStack.addArrangedSubview(answer)
    }

    /// Starts the page over from answer `index`.
    private func selectAnswer(at index: Int) {
        guard episodes.indices.contains(index) else { return }
        loadTask?.cancel()
        answers.forEach { $0.removeFromSuperview() }
        let answer = ZhihuAnswerView(index: index, isRoot: false)
        answers = [answer]
        reading = answer
        show(answer)
        scrollView.setContentOffset(CGPoint(x: 0, y: -scrollView.adjustedContentInset.top), animated: false)
        load(answer)
        renderAll()
    }

    /// Puts the question's next answer below the last one, once that one is here and near its end (#1585).
    private func readOnIfNeeded() {
        guard let last = answers.last, last.chapter != nil, episodes.indices.contains(last.index + 1),
              scrollView.contentSize.height - scrollView.bounds.maxY < scrollView.bounds.height else { return }
        let next = ZhihuAnswerView(index: last.index + 1, isRoot: false)
        next.showsGap = true
        answers.append(next)
        show(next)
        load(next)
    }

    private func load(_ answer: ZhihuAnswerView) {
        let episode = episodes[answer.index]
        let book = answer.index > 0 ? siblingsQuestionId ?? card.id : card.id
        answer.isLoading = true
        answer.error = nil
        renderAuthor(of: answer)
        renderBody(of: answer)
        answer.loadTask = Task { [weak self, weak answer] in
            guard let self else { return }
            do {
                let chapter = try await self.store.media().chapter(mode: self.card.source, bookId: book, itemId: episode.id)
                guard !Task.isCancelled, let answer else { return }
                answer.chapter = chapter
                answer.isLoading = false
                self.renderAuthor(of: answer)
                self.renderBody(of: answer)
                self.answersDidChange()
                await self.loadDetail(of: answer, itemId: chapter.itemId)
            } catch {
                guard !Task.isCancelled, let answer else { return }
                answer.isLoading = false
                answer.error = PlaybackEngine.message(for: error)
                self.renderBody(of: answer)
            }
        }
    }

    private func loadDetail(of answer: ZhihuAnswerView, itemId: String) async {
        let trimmed = itemId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !trimmed.hasPrefix("guest:") else { return }
        if let detail = try? await store.media().detail(for: makeCard(id: trimmed)), !Task.isCancelled {
            answer.detail = detail
            answer.merge(detail)
            if answer === answers.first { renderHeader() }
            renderAuthor(of: answer)
            renderBody(of: answer)
            answersDidChange()
        }
    }

    /// Finds the answer being read, the one across the middle of the page, but the first at its top and the last at
    /// its end, where a short one never gets there; and reads on.
    private func followReading() {
        view.layoutIfNeeded()
        readOnIfNeeded()
        let loaded = answers.filter { $0.chapter != nil }
        let page = scrollView.bounds
        let now: ZhihuAnswerView?
        if page.minY <= -scrollView.adjustedContentInset.top + 1 {
            now = answers.first
        } else if page.maxY >= scrollView.contentSize.height - 1 {
            now = loaded.last
        } else {
            now = loaded.last { $0.convert($0.bounds, to: scrollView).minY <= page.midY }
        }
        guard let now, now !== reading else { return }
        reading = now
        renderBottomBar()
    }

    private func answersDidChange() {
        renderAnswersEnd()
        followReading()
        renderBottomBar()
    }

    // MARK: - Rendering

    private func renderAll() {
        renderHeader()
        for answer in answers {
            renderAuthor(of: answer)
            renderBody(of: answer)
        }
        answersDidChange()
    }

    private var parentQuestionId: String? {
        let candidates = [
            answers[0].detail?.card.extra["workId"]?.stringValue,
            rootDetail?.card.extra["workId"]?.stringValue,
            card.extra["workId"]?.stringValue,
        ]
        for raw in candidates {
            let trimmed = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.hasPrefix("question:"), trimmed != card.id {
                return trimmed
            }
        }
        return nil
    }

    private func renderHeader() {
        let rawTitle = (rootDetail?.card.title).flatMap { $0.isEmpty ? nil : $0 } ?? card.title
        let titlePara = NSMutableParagraphStyle()
        titlePara.lineSpacing = 5
        titleLabel.attributedText = NSAttributedString(
            string: rawTitle,
            attributes: [
                .font: UIFont.systemFont(ofSize: 20.5, weight: .bold),
                .foregroundColor: Theme.textPrimary,
                .paragraphStyle: titlePara,
            ]
        )

        let meta = ZhihuArticleFormatter.questionMetaText(
            card: card,
            detail: rootDetail,
            episodes: episodes,
            answerDetail: answers[0].detail
        )
        var metaCfg = questionMetaButton.configuration ?? .plain()
        metaCfg.attributedTitle = AttributedString(
            meta,
            attributes: AttributeContainer([
                .font: UIFont.systemFont(ofSize: 13, weight: .regular),
                .foregroundColor: ZhihuArticleFormatter.mutedInk,
            ])
        )
        questionMetaButton.configuration = metaCfg
        questionMetaButton.isEnabled = episodes.count > 1 || parentQuestionId != nil
        answerPickerCircleButton.isHidden = episodes.count <= 1

        renderQuestionDescription()
    }

    private func renderQuestionDescription() {
        let desc = ZhihuArticleFormatter.questionDescription(
            card: card,
            rootDetail: rootDetail,
            answerDetail: answers[0].detail
        )
        let imgs = ZhihuArticleFormatter.questionImageURLs(
            card: card,
            rootDetail: rootDetail,
            answerDetail: answers[0].detail
        )
        questionImageURLs = imgs

        guard !desc.isEmpty || !imgs.isEmpty else {
            questionDescBox.isHidden = true
            return
        }
        questionDescBox.isHidden = false

        let collapsible = ZhihuArticleFormatter.shouldCollapseQuestionDescription(desc, images: imgs)
        let expanded = isQuestionDescExpanded || !collapsible

        questionDescLabel.isHidden = desc.isEmpty
        if !desc.isEmpty {
            let para = NSMutableParagraphStyle()
            para.lineSpacing = 4
            para.lineBreakMode = expanded ? .byWordWrapping : .byTruncatingTail
            questionDescLabel.numberOfLines = expanded ? 0 : 3
            questionDescLabel.attributedText = NSAttributedString(
                string: desc,
                attributes: [
                    .font: UIFont.systemFont(ofSize: 14, weight: .regular),
                    .foregroundColor: Theme.textSecondary,
                    .paragraphStyle: para,
                ]
            )
        }

        questionImagesStack.arrangedSubviews.forEach { $0.removeFromSuperview() }
        if expanded && !imgs.isEmpty {
            questionImagesStack.isHidden = false
            for (idx, url) in imgs.enumerated() {
                let iv = ZhihuInlineImageView(url: url, heightToWidthRatio: 0.56) { [weak self] in
                    guard let self, !self.questionImageURLs.isEmpty else { return }
                    self.present(ImageGalleryViewController(urls: self.questionImageURLs, startIndex: idx), animated: true)
                }
                questionImagesStack.addArrangedSubview(iv)
            }
        } else {
            questionImagesStack.isHidden = true
        }

        questionDescToggleButton.isHidden = !collapsible
        if collapsible {
            var cfg = questionDescToggleButton.configuration ?? .plain()
            cfg.attributedTitle = AttributedString(
                isQuestionDescExpanded ? "收起 ∧" : "展开问题描述 ∨",
                attributes: AttributeContainer([
                    .font: UIFont.systemFont(ofSize: 13, weight: .medium),
                    .foregroundColor: ZhihuArticleFormatter.zhihuBlue,
                ])
            )
            questionDescToggleButton.configuration = cfg
        }
    }

    private func toggleQuestionDescription() {
        isQuestionDescExpanded.toggle()
        renderQuestionDescription()
        view.layoutIfNeeded()
    }

    private func didTapQuestionMeta() {
        if episodes.count > 1, siblingsQuestionId == nil {
            presentAnswerPicker()
            return
        }
        guard let qid = parentQuestionId else { return }
        router.openDetail(for: questionCard(qid), from: self)
    }

    private func renderAuthor(of answer: ZhihuAnswerView) {
        answer.renderAuthor(authorCard(of: answer), contentKind: contentKind(of: targetCard(of: answer)))
    }

    private func renderBody(of answer: ZhihuAnswerView) {
        // Nothing of the page's own work may stand in for another answer.
        answer.renderBody(ZhihuArticleFormatter.buildBlocks(
            chapter: answer.chapter,
            detail: answer.detail ?? (answer.isRoot ? rootDetail : nil),
            fallbackExcerpt: answer.isRoot ? card.extra["excerpt"]?.stringValue ?? "" : ""
        ))
    }

    private func renderAnswersEnd() {
        let last = answers[answers.count - 1]
        answersEndButton.isHidden = episodes.count <= 1 || last.chapter == nil || last.index < episodes.count - 1
        let total = [rootDetail?.card, answers[0].detail?.card, card].compactMap { $0?.extra["answerCount"]?.intValue }.max() ?? 0
        answersEndButton.configuration?.attributedTitle = AttributedString(
            "没有更多了 · 已加载 \(episodes.count) / \(max(total, episodes.count)) 个回答",
            attributes: AttributeContainer([.font: Theme.Font.tabularMeta(size: 13, weight: .medium)])
        )
    }

    private func renderBottomBar() {
        let authorCard = authorCard(of: reading)
        let social = reading.social
        let downvoted = reading.downvoted
        let authorName = authorCard.author
        compactAuthorChip.isHidden = authorName.isEmpty
        if !authorName.isEmpty {
            compactAvatarView.configure(
                name: authorName,
                mood: authorCard.artworkMood,
                fontSize: 11,
                avatarURL: authorCard.authorAvatarURL
            )
            compactNameLabel.text = authorName
            compactFollowButton.isHidden = authorCard.creatorId.isEmpty && !social.followed
            var cfg = compactFollowButton.configuration ?? .plain()
            cfg.baseForegroundColor = social.followed ? Theme.textTertiary : ZhihuArticleFormatter.zhihuBlue
            cfg.attributedTitle = AttributedString(
                social.followed ? "已关注" : "+关注",
                attributes: AttributeContainer([.font: UIFont.systemFont(ofSize: 12.5, weight: .semibold)])
            )
            compactFollowButton.configuration = cfg
        }

        upvoteButton.configure(
            symbol: social.liked ? "arrowtriangle.up.fill" : "arrowtriangle.up",
            tint: social.liked ? ZhihuArticleFormatter.zhihuBlue : Theme.textPrimary,
            countText: ZhihuFeedCardModel.formatCount(social.likeCount),
            accessibilityLabel: social.liked ? "取消赞同" : "赞同"
        )
        downvoteButton.configure(
            symbol: downvoted ? "arrowtriangle.down.fill" : "arrowtriangle.down",
            tint: downvoted ? ZhihuArticleFormatter.zhihuBlue : Theme.textPrimary,
            countText: "",
            accessibilityLabel: downvoted ? "取消反对" : "反对"
        )
        collectButton.configure(
            symbol: social.collected ? "star.fill" : "star",
            tint: social.collected ? UIColor(hex: 0xF59E0B) : Theme.textPrimary,
            countText: ZhihuFeedCardModel.formatCount(social.collectCount),
            accessibilityLabel: social.collected ? "取消收藏" : "收藏"
        )
        commentsButton.configure(
            symbol: "bubble.right",
            tint: Theme.textPrimary,
            countText: ZhihuFeedCardModel.formatCount(social.commentCount),
            accessibilityLabel: "评论"
        )
    }

    // MARK: - Actions

    private func close() {
        if let nav = navigationController, nav.viewControllers.first !== self {
            nav.popViewController(animated: true)
        } else {
            dismiss(animated: true)
        }
    }

    private func openSearch() {
        router.switchToSearchTab()
    }

    private func shareArticle(from sourceView: UIView) {
        let shareCard = targetCard(of: reading)
        var items: [Any] = [rootDetail?.card.title ?? card.title]
        if let url = ZhihuArticleFormatter.shareURL(for: shareCard) ?? ZhihuArticleFormatter.shareURL(for: card) {
            items.append(url)
        }
        let sheet = UIActivityViewController(activityItems: items, applicationActivities: nil)
        sheet.popoverPresentationController?.sourceView = sourceView
        present(sheet, animated: true)
    }

    @objc private func didTapAuthor() {
        openAuthor(of: reading)
    }

    private func openAuthor(of answer: ZhihuAnswerView) {
        let author = authorCard(of: answer)
        guard !author.creatorId.isEmpty || !author.author.isEmpty else { return }
        router.openCreator(of: author, from: self)
    }

    private func presentAnswerPicker() {
        guard episodes.count > 1 else { return }
        let sheet = UIAlertController(title: "切换回答（共 \(episodes.count) 条已加载）", message: nil, preferredStyle: .actionSheet)
        for (idx, ep) in episodes.prefix(20).enumerated() {
            let prefix = idx == reading.index ? "✓ " : "\(idx + 1). "
            sheet.addAction(UIAlertAction(title: "\(prefix)\(ep.title)", style: .default) { [weak self] _ in
                self?.selectAnswer(at: idx)
            })
        }
        sheet.addAction(UIAlertAction(title: "取消", style: .cancel))
        sheet.popoverPresentationController?.sourceView = answerPickerCircleButton
        sheet.popoverPresentationController?.sourceRect = answerPickerCircleButton.bounds
        present(sheet, animated: true)
    }

    /// The answers a swipe goes on by: 1 to the next for one to the left, -1 to the one before, nil
    /// where there is none, or where the swipe scrolls the page or, from its left edge, goes back.
    func answerStep(for pan: UIPanGestureRecognizer) -> Int? {
        let velocity = pan.velocity(in: view)
        guard abs(velocity.x) > abs(velocity.y) * 1.3 else { return nil }
        let step = velocity.x < 0 ? 1 : -1
        let startX = pan.location(in: view).x - pan.translation(in: view).x
        guard episodes.indices.contains(reading.index + step), step > 0 || startX > 32 else { return nil }
        return step
    }

    @objc func handleAnswerPan(_ pan: UIPanGestureRecognizer) {
        let dx = pan.translation(in: view).x
        let step = dx < 0 ? 1 : -1
        let hasAnswer = episodes.indices.contains(reading.index + step)
        switch pan.state {
        case .changed:
            scrollView.transform = CGAffineTransform(translationX: hasAnswer ? dx : dx * 0.25, y: 0)
        case .ended where hasAnswer && (dx + pan.velocity(in: view).x * 0.15) * CGFloat(-step) > view.bounds.width * 0.35:
            slideToAnswer(by: step)
        case .ended, .cancelled, .failed:
            UIView.animate(withDuration: 0.22, delay: 0, options: .curveEaseOut) { self.scrollView.transform = .identity }
        default:
            break
        }
    }

    private func slideToAnswer(by step: Int) {
        let away = CGFloat(-step) * view.bounds.width
        let target = reading.index + step
        answerPan.isEnabled = false
        UIView.animate(withDuration: 0.16, delay: 0, options: .curveEaseIn) {
            self.scrollView.transform = CGAffineTransform(translationX: away, y: 0)
        } completion: { _ in
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            self.selectAnswer(at: target)
            self.scrollView.transform = CGAffineTransform(translationX: -away, y: 0)
            UIView.animate(withDuration: 0.22, delay: 0, options: .curveEaseOut) { self.scrollView.transform = .identity }
            self.answerPan.isEnabled = true
        }
    }

    private func toggleUpvote(_ answer: ZhihuAnswerView) {
        guard answer.pendingActions.insert(.like).inserted else { return }
        let target = targetCard(of: answer)
        let was = (answer.social.liked, answer.social.likeCount, answer.downvoted)
        let wanted = !was.0
        answer.social.liked = wanted
        if wanted { answer.downvoted = false }
        answer.social.likeCount = max(0, was.1 + (wanted ? 1 : -1))
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        renderAuthor(of: answer)
        renderBottomBar()

        Task { [weak self] in
            guard let self else { return }
            do {
                let result = try await self.store.setLiked(wanted, card: target)
                answer.social.liked = result.liked
                if result.likeCount > 0 { answer.social.likeCount = Int(clamping: result.likeCount) }
            } catch {
                (answer.social.liked, answer.social.likeCount, answer.downvoted) = was
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: target.source), in: self)
            }
            answer.pendingActions.remove(.like)
            self.renderAuthor(of: answer)
            self.renderBottomBar()
        }
    }

    private func toggleDownvote(_ answer: ZhihuAnswerView) {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        if answer.social.liked {
            answer.downvoted = true
            toggleUpvote(answer)
            return
        }
        answer.downvoted.toggle()
        renderBottomBar()
    }

    private func toggleCollect(_ answer: ZhihuAnswerView) {
        guard answer.pendingActions.insert(.collect).inserted else { return }
        let target = targetCard(of: answer)
        let was = (answer.social.collected, answer.social.collectCount)
        let wanted = !was.0
        answer.social.collected = wanted
        answer.social.collectCount = max(0, was.1 + (wanted ? 1 : -1))
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        renderBottomBar()

        Task { [weak self] in
            guard let self else { return }
            do {
                let count = try await self.store.setCollectedRemotely(wanted, card: target)
                if count > 0 { answer.social.collectCount = Int(clamping: count) }
                ToastPresenter.show(wanted ? "已收藏" : "已取消收藏", in: self)
            } catch {
                (answer.social.collected, answer.social.collectCount) = was
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: target.source), in: self)
            }
            answer.pendingActions.remove(.collect)
            self.renderBottomBar()
        }
    }

    private func toggleFollow(_ answer: ZhihuAnswerView) {
        guard answer.pendingActions.insert(.follow).inserted else { return }
        let author = authorCard(of: answer)
        guard !author.creatorId.isEmpty else {
            answer.pendingActions.remove(.follow)
            return
        }
        let wanted = !answer.social.followed
        answer.social.followed = wanted
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        renderAuthor(of: answer)
        renderBottomBar()

        Task { [weak self] in
            guard let self else { return }
            do {
                let followed = try await self.store.setFollowing(
                    wanted, source: author.source, id: author.id, authorId: author.creatorId
                )
                answer.social.followed = followed
                ToastPresenter.show(wanted ? "已关注 \(author.author)" : "已取消关注", in: self)
            } catch {
                answer.social.followed = !wanted
                ToastPresenter.show(PlaybackEngine.interactionFailure(error, source: author.source), in: self)
            }
            answer.pendingActions.remove(.follow)
            self.renderAuthor(of: answer)
            self.renderBottomBar()
        }
    }

    private func openComments() {
        UIImpactFeedbackGenerator(style: .light).impactOccurred()
        router.openComments(for: targetCard(of: reading), from: self)
    }
}

// MARK: - UIScrollViewDelegate & UIGestureRecognizerDelegate

extension ZhihuArticleViewController: UIScrollViewDelegate, UIGestureRecognizerDelegate {
    func scrollViewDidScroll(_ scrollView: UIScrollView) {
        let scrolled = scrollView.contentOffset.y > -scrollView.adjustedContentInset.top + 8
        let wantShadow: UIColor = scrolled ? Theme.hairline : .clear
        if navAppearance.shadowColor !== wantShadow {
            navAppearance.shadowColor = wantShadow
            navigationItem.standardAppearance = navAppearance
            navigationItem.scrollEdgeAppearance = navAppearance
        }
        followReading()
    }

    func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
        if gestureRecognizer === answerPan { return answerStep(for: answerPan) != nil }
        return (navigationController?.viewControllers.count ?? 0) > 1
    }
}

// MARK: - Inline Image & Bottom Bar Action Views

@MainActor
final class ZhihuInlineImageView: UIControl {
    private let imageView = UIImageView()
    private let loader = RemoteImageLoader()
    private var aspectConstraint: NSLayoutConstraint!
    private let onTap: () -> Void

    init(url: URL, heightToWidthRatio: Double, onTap: @escaping () -> Void) {
        self.onTap = onTap
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false

        imageView.contentMode = .scaleAspectFit
        imageView.backgroundColor = Theme.surfaceElevated
        imageView.applyContinuousCorners(8)
        imageView.clipsToBounds = true
        imageView.isUserInteractionEnabled = false
        imageView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(imageView)

        let initialMultiplier = heightToWidthRatio > 0.1
            ? CGFloat(min(max(heightToWidthRatio, 0.35), 1.6))
            : 0.65
        aspectConstraint = imageView.heightAnchor.constraint(equalTo: imageView.widthAnchor, multiplier: initialMultiplier)
        aspectConstraint.priority = .defaultHigh

        NSLayoutConstraint.activate([
            imageView.topAnchor.constraint(equalTo: topAnchor),
            imageView.leadingAnchor.constraint(equalTo: leadingAnchor),
            imageView.trailingAnchor.constraint(equalTo: trailingAnchor),
            imageView.bottomAnchor.constraint(equalTo: bottomAnchor),
            aspectConstraint,
        ])

        addTarget(self, action: #selector(handleTap), for: .touchUpInside)
        accessibilityTraits = [.image, .button]
        accessibilityLabel = "查看图片"

        loader.load(url, targetPixelSize: nil) { [weak self] image, animated in
            guard let self, let image else { return }
            if image.size.width > 0 && image.size.height > 0 {
                let realRatio = min(max(image.size.height / image.size.width, 0.25), 2.2)
                if abs(self.aspectConstraint.multiplier - realRatio) > 0.03 {
                    self.aspectConstraint.isActive = false
                    self.aspectConstraint = self.imageView.heightAnchor.constraint(
                        equalTo: self.imageView.widthAnchor,
                        multiplier: realRatio
                    )
                    self.aspectConstraint.priority = .defaultHigh
                    self.aspectConstraint.isActive = true
                }
            }
            if animated {
                UIView.transition(with: self.imageView, duration: 0.18, options: .transitionCrossDissolve) {
                    self.imageView.image = image
                }
            } else {
                self.imageView.image = image
            }
        }
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    @objc private func handleTap() {
        onTap()
    }
}

@MainActor
private final class ZhihuBarActionButton: UIControl {
    private let iconView = UIImageView()
    private let countLabel = UILabel()
    private var trailingWithCount: NSLayoutConstraint!
    private var trailingWithoutCount: NSLayoutConstraint!

    override init(frame: CGRect) {
        super.init(frame: frame)
        setContentHuggingPriority(.required, for: .horizontal)
        setContentCompressionResistancePriority(.required, for: .horizontal)

        iconView.contentMode = .scaleAspectFit
        iconView.isUserInteractionEnabled = false
        iconView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(iconView)

        countLabel.font = Theme.Font.tabularMeta(size: 11, weight: .medium)
        countLabel.textColor = Theme.textPrimary
        countLabel.isUserInteractionEnabled = false
        countLabel.setContentHuggingPriority(.required, for: .horizontal)
        countLabel.setContentCompressionResistancePriority(.required, for: .horizontal)
        countLabel.translatesAutoresizingMaskIntoConstraints = false
        addSubview(countLabel)

        trailingWithCount = countLabel.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -2)
        trailingWithoutCount = iconView.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -4)

        NSLayoutConstraint.activate([
            heightAnchor.constraint(equalToConstant: 36),
            iconView.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 4),
            iconView.centerYAnchor.constraint(equalTo: centerYAnchor, constant: 1),
            iconView.widthAnchor.constraint(equalToConstant: 20),
            iconView.heightAnchor.constraint(equalToConstant: 20),

            countLabel.leadingAnchor.constraint(equalTo: iconView.trailingAnchor, constant: -1),
            countLabel.topAnchor.constraint(equalTo: iconView.topAnchor, constant: -5),
            trailingWithoutCount,
        ])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override var isHighlighted: Bool {
        didSet { alpha = isHighlighted ? 0.55 : 1.0 }
    }

    func configure(symbol: String, tint: UIColor, countText: String, accessibilityLabel: String) {
        let cfg = UIImage.SymbolConfiguration(pointSize: 19, weight: .regular)
        iconView.image = UIImage(systemName: symbol, withConfiguration: cfg)
        iconView.tintColor = tint
        countLabel.text = countText
        countLabel.textColor = tint
        let hasCount = !countText.isEmpty
        countLabel.isHidden = !hasCount
        trailingWithCount.isActive = hasCount
        trailingWithoutCount.isActive = !hasCount
        self.accessibilityLabel = accessibilityLabel
        self.accessibilityValue = hasCount ? countText : "0"
    }
}
