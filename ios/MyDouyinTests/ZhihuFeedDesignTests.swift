import UIKit
import XCTest
@testable import MyDouyin

@MainActor
final class ZhihuFeedDesignTests: XCTestCase {

    private let zhihu = ModeID(rawValue: "zhihu")
    private let weread = ModeID(rawValue: "weread")

    private static let plugins: [CoreModeInfo] = [
        CoreModeInfo(
            id: ModeID(rawValue: "zhihu"),
            name: "MyZhihu",
            label: "知乎",
            group: "read_listen",
            accentColor: "#1772F6",
            ready: true,
            capabilities: ["home", "catalog", "detail", "search", "suggest", "reader", "comments", "comment_post", "interact", "cookie_auth", "qr_login"],
            iconUrl: "/api/v1/modes/zhihu/icon",
            isPlugin: true,
            layout: "feed"
        ),
        CoreModeInfo(
            id: ModeID(rawValue: "weread"),
            name: "MyWeRead",
            label: "微信读书",
            group: "read_listen",
            accentColor: "#1B88EE",
            ready: true,
            capabilities: ["home", "detail", "search", "reader", "comments", "cookie_auth", "qr_login"],
            iconUrl: "/api/v1/modes/weread/icon",
            isPlugin: true,
            layout: ""
        ),
    ]

    override func setUp() {
        super.setUp()
        ModeRegistry.shared.update(plugins: Self.plugins) { URL(string: "http://127.0.0.1:43210" + $0) }
    }

    override func tearDown() {
        ModeRegistry.shared.reset()
        MockURLProtocol.reset()
        super.tearDown()
    }

    // MARK: - ModeRegistry & Layout Routing

    func testFeedLayoutSeparatesZhihuFromNovelReaders() {
        XCTAssertTrue(zhihu.isFeedLayout)
        XCTAssertFalse(zhihu.isReaderMode, "layout: feed must not render as a novel bookshelf")
        XCTAssertEqual(zhihu.layout, .feed)
        XCTAssertEqual(zhihu.content, .feed)
        XCTAssertEqual(zhihu.group, .readListen)
        XCTAssertEqual(ModeDescriptor.fallbackGroup(content: .feed, layout: .feed), .readListen)

        // Fanqie and WeRead remain novel readers.
        XCTAssertTrue(ModeID.fanqie.isReaderMode)
        XCTAssertFalse(ModeID.fanqie.isFeedLayout)
        XCTAssertTrue(weread.isReaderMode)
        XCTAssertFalse(weread.isFeedLayout)

        XCTAssertEqual(BrowseViewController.BrowseStyle.of(zhihu, firstAspect: .landscape), .feed)
        XCTAssertEqual(BrowseViewController.BrowseStyle.of(weread, firstAspect: .poster), .books)
        XCTAssertEqual(BrowseViewController.BrowseStyle.of(.fanqie, firstAspect: .poster), .books)

        XCTAssertEqual(CardPresentation.of(zhihu, aspect: .landscape), .feedRow)
        XCTAssertEqual(CardPresentation.of(weread, aspect: .poster), .bookRow)
        XCTAssertEqual(CoreMediaRepository.channelKind("grid", mode: zhihu), .grid)
    }

    func testZhihuCardsRouteToArticleDetailExceptVideos() {
        let answer = makeZhihuCard(id: "answer:101", contentKind: "answer", coverURL: nil)
        let article = makeZhihuCard(id: "article:202", contentKind: "article", coverURL: nil)
        let question = makeZhihuCard(id: "question:303", contentKind: "question", coverURL: nil)
        let pin = makeZhihuCard(id: "pin:404", contentKind: "gallery", coverURL: URL(string: "https://picx.zhimg.com/p.jpg"))
        let video = makeZhihuCard(id: "zvideo:505", contentKind: "video", coverURL: URL(string: "https://picx.zhimg.com/v.jpg"))

        XCTAssertEqual(answer.destination, .post)
        XCTAssertEqual(article.destination, .post)
        XCTAssertEqual(question.destination, .post)
        XCTAssertEqual(pin.destination, .post)
        XCTAssertEqual(video.destination, .player(.longPlayer))

        let store = AppStore(repository: MockMediaRepository.shared)
        let router = AppRouter(store: store)
        let root = UIViewController()
        let nav = UINavigationController(rootViewController: root)
        router.openDetail(for: answer, from: root)
        XCTAssertTrue(nav.topViewController is ZhihuArticleViewController, "feed detail must push ZhihuArticleViewController")
    }

    // MARK: - Feed Card Model & Cell

    func testFeedCardModelHandlesTextOnlyAndImageAnswersAndHotQuestions() {
        let textOnly = makeZhihuCard(
            id: "answer:1",
            title: "凡人修仙传韩立和温天仁谁更强?",
            author: "知乎用户 SlreLu",
            headline: "玄幻爱好者",
            excerpt: "打到后面 韩立：原来他真是元婴以下第一人呀",
            upvotes: 1,
            collects: 0,
            comments: 2,
            coverURL: nil
        )
        let m1 = ZhihuFeedCardModel(card: textOnly)
        XCTAssertFalse(m1.hasMedia, "text-only answer must have no media cover")
        XCTAssertEqual(m1.authorName, "知乎用户 SlreLu")
        XCTAssertEqual(m1.authorHeadline, "玄幻爱好者")
        XCTAssertEqual(m1.excerpt, "打到后面 韩立：原来他真是元婴以下第一人呀")
        XCTAssertEqual(m1.upvoteText, "1")
        XCTAssertEqual(m1.collectText, "收藏", "zero collects falls back to 收藏 label")
        XCTAssertEqual(m1.commentText, "2")

        let withPhoto = makeZhihuCard(
            id: "answer:2",
            title: "网红都那么美，为什么当不了明星?",
            author: "天天开心",
            excerpt: "学校里边 120 块钱一天的模特",
            upvotes: 3037,
            collects: 622,
            comments: 211,
            coverURL: URL(string: "https://picx.zhimg.com/v2-photo.jpg")
        )
        let m2 = ZhihuFeedCardModel(card: withPhoto)
        XCTAssertTrue(m2.hasMedia)
        XCTAssertEqual(m2.upvoteText, "3037")
        XCTAssertEqual(m2.collectText, "622")
        XCTAssertEqual(m2.commentText, "211")
        XCTAssertEqual(ZhihuFeedCardModel.formatCount(12500), "1.2万")

        let hotQuestion = makeZhihuCard(
            id: "question:3",
            title: "如何评价 Deepseek V4.1-Flash-1214?",
            contentKind: "question",
            author: "",
            badge: "1200 万热度 · 1524 回答",
            excerpt: "最新实测对比",
            coverURL: nil
        )
        let m3 = ZhihuFeedCardModel(card: hotQuestion, hotRank: 1)
        XCTAssertEqual(m3.hotRank, 1)
        XCTAssertTrue(m3.isQuestion)
        XCTAssertEqual(m3.questionMetaText, "1200 万热度 · 1524 回答")

        // Cell configures cleanly for both text-only and media cards without crashing.
        let cell = ZhihuFeedCardCell(frame: CGRect(x: 0, y: 0, width: 390, height: 200))
        cell.configure(with: textOnly)
        cell.layoutIfNeeded()
        cell.configure(with: withPhoto)
        cell.layoutIfNeeded()
        cell.prepareForReuse()
    }

    // MARK: - Article Blocks, Chapter Images & Detail Controller

    func testReadChapterDecodesInlineImagesThroughProxy() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let payload = """
        {
          "bookId": "question:900",
          "itemId": "answer:101",
          "title": "我滴谱面完成啦 · 288 赞同",
          "index": 0,
          "total": 2,
          "nextId": "answer:102",
          "paragraphs": ["第一段。", "", "第二段。", "发布于 2026-12-21 10:00"],
          "images": [{"index": 1, "url": "/api/v1/image?source=zhihu&url=https%3A%2F%2Fpicx.zhimg.com%2Fa.jpg", "ratio": 0.75}]
        }
        """
        MockURLProtocol.respond(200, Data(payload.utf8))
        let ch = try await repo.chapter(mode: zhihu, bookId: "question:900", itemId: "answer:101")
        XCTAssertEqual(ch.images.count, 1)
        XCTAssertEqual(ch.images[0].index, 1)
        XCTAssertEqual(ch.images[0].ratio, 0.75, accuracy: 0.001)
        XCTAssertEqual(ch.images[0].url.scheme, "http")
        XCTAssertEqual(ch.images[0].url.host, "127.0.0.1")
        XCTAssertTrue(ch.images[0].url.absoluteString.contains("/api/v1/image"))
        XCTAssertTrue(ch.images[0].url.absoluteString.contains("token=test-token"))

        let built = ZhihuArticleFormatter.buildBlocks(chapter: ch, detail: nil, fallbackExcerpt: "")
        XCTAssertEqual(built.galleryURLs.count, 1)
        XCTAssertEqual(built.blocks.count, 4)
        XCTAssertEqual(built.blocks[0], .paragraph(text: "第一段。", isTimestamp: false))
        XCTAssertEqual(built.blocks[1], .image(url: ch.images[0].url, heightToWidthRatio: 0.75, galleryIndex: 0))
        XCTAssertEqual(built.blocks[2], .paragraph(text: "第二段。", isTimestamp: false))
        XCTAssertEqual(built.blocks[3], .paragraph(text: "发布于 2026-12-21 10:00", isTimestamp: true))
    }

    func testArticleFormatterMetadataAndShareURL() {
        let qCard = makeZhihuCard(
            id: "question:900",
            title: "如何评价 Deepseek V4.1-Flash-1214?",
            contentKind: "question",
            extra: [
                "answerCount": .int(1524),
                "progressText": .string("关注者 3,988 · 被浏览 120,000"),
            ]
        )
        let meta = ZhihuArticleFormatter.questionMetaText(card: qCard, detail: nil, episodes: [])
        XCTAssertEqual(meta, "知乎 · 1,524 个回答 · 3,988 个关注 ›")

        XCTAssertEqual(ZhihuArticleFormatter.subMetaText(upvoteCount: 288, contentKind: "answer", pubTime: ""), "288 人赞同了该回答")
        XCTAssertEqual(ZhihuArticleFormatter.subMetaText(upvoteCount: 1200, contentKind: "article", pubTime: ""), "1,200 人赞同了该文章")
        XCTAssertEqual(ZhihuArticleFormatter.shareURL(for: qCard)?.absoluteString, "https://www.zhihu.com/question/900")
        XCTAssertEqual(ZhihuArticleFormatter.shareURL(for: makeZhihuCard(id: "article:888", contentKind: "article"))?.absoluteString, "https://zhuanlan.zhihu.com/p/888")
    }

    func testZhihuArticleViewControllerRendersLoadedDetailAndChapter() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .stopped, client: client, repository: repo)
        let router = AppRouter(store: store)

        let detailJSON = """
        {
          "card": {
            "source": "zhihu",
            "id": "answer:101",
            "title": "如何评价 Deepseek V4.1-Flash-1214?",
            "author": "我滴谱面完成啦",
            "authorId": "analyst-token",
            "extra": {
              "contentKind": "answer",
              "authorHeadline": "阿里巴巴数据分析师",
              "likeCount": 288,
              "upvoteCount": 288,
              "collectCount": 98,
              "commentCount": 52,
              "liked": false
            }
          },
          "description": "摘要内容",
          "canCollect": true,
          "collected": false,
          "canFollow": true,
          "followed": false
        }
        """
        let chapterJSON = """
        {
          "bookId": "answer:101",
          "itemId": "answer:101",
          "title": "如何评价 Deepseek V4.1-Flash-1214?",
          "index": 0,
          "total": 1,
          "paragraphs": ["我在阿里 ATH 事业部，AI 部门的数据分析师。", "首先，无论什么口径去看，今天国内 maas 市场。"]
        }
        """
        MockURLProtocol.route("/api/v1/modes/zhihu/detail", 200, Data(detailJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/zhihu/chapter", 200, Data(chapterJSON.utf8))

        let card = makeZhihuCard(
            id: "answer:101",
            title: "如何评价 Deepseek V4.1-Flash-1214?",
            author: "我滴谱面完成啦",
            headline: "阿里巴巴数据分析师",
            upvotes: 288,
            collects: 98,
            comments: 52
        )
        let vc = ZhihuArticleViewController(card: card, store: store, router: router)
        vc.loadViewIfNeeded()
        vc.view.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
        vc.view.layoutIfNeeded()

        try await Task.sleepCompat(milliseconds: 150)
        vc.view.layoutIfNeeded()

        let titleLabel = findView(in: vc.view, id: "zhihu.article.title") as? UILabel
        let subMetaLabel = findView(in: vc.view, id: "zhihu.article.submeta") as? UILabel
        let bodyStack = findView(in: vc.view, id: "zhihu.article.body") as? UIStackView
        XCTAssertEqual(titleLabel?.text, "如何评价 Deepseek V4.1-Flash-1214?")
        XCTAssertEqual(subMetaLabel?.text, "288 人赞同了该回答")
        XCTAssertEqual(bodyStack?.arrangedSubviews.count, 2)
    }

    func testVisualSnapshotsRenderCleanlyWithoutOverlap() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .stopped, client: client, repository: repo)
        let router = AppRouter(store: store)
        store.selectMode(zhihu)

        let samplePNG = Self.makeSamplePhotoPNG()
        let tempPhotoURL = FileManager.default.temporaryDirectory.appendingPathComponent("zhihu-sample-\(UUID().uuidString).png")
        try samplePNG.write(to: tempPhotoURL)
        defer { try? FileManager.default.removeItem(at: tempPhotoURL) }
        let tempPhotoStr = tempPhotoURL.absoluteString
        let channelsJSON = """
        {"channels":[
          {"id":"follow","title":"关注","kind":"grid"},
          {"id":"recommend","title":"推荐","kind":"grid"},
          {"id":"hot","title":"热榜","kind":"grid"},
          {"id":"column","title":"专栏","kind":"grid"},
          {"id":"pin","title":"圈子","kind":"grid"},
          {"id":"zvideo","title":"视频","kind":"grid"}
        ]}
        """
        let feedJSON = """
        {"items":[
          {
            "source":"zhihu","id":"answer:1001",
            "title":"凡人修仙传韩立和温天仁谁更强?",
            "author":"知乎用户 SlreLu","authorId":"slrelu","aspect":"16:9",
            "extra":{
              "contentKind":"answer",
              "excerpt":"打到后面 韩立：原来他真是元婴以下第一人呀 温天仁：原来我真的只是一个结丹修士 看到了灵界篇，在他所有的战斗中…",
              "likeCount":1,"upvoteCount":1,"commentCount":2
            }
          },
          {
            "source":"zhihu","id":"answer:1002",
            "title":"如何评价 Deepseek V4.1-Flash-1214?",
            "author":"我滴谱面完成啦","authorId":"analyst","aspect":"16:9",
            "extra":{
              "contentKind":"answer",
              "authorHeadline":"阿里巴巴数据分析师",
              "moment":"你可能认识的用户看过",
              "excerpt":"我在阿里 ATH 事业部，AI 部门的数据分析师，因为日常拉满在用的，说一下感受吧 首先，无论什么口径去看，今天国内…",
              "likeCount":288,"upvoteCount":288,"collectCount":98,"commentCount":52
            }
          },
          {
            "source":"zhihu","id":"answer:1003",
            "title":"网红都那么美，为什么当不了明星?",
            "author":"天天开心","authorId":"happy","aspect":"16:9",
            "cover":"\(tempPhotoStr)",
            "extra":{
              "contentKind":"answer",
              "excerpt":"[图片]学校里边 120 块钱一天的模特，上镜和生图完全是两个维度",
              "likeCount":3037,"upvoteCount":3037,"collectCount":622,"commentCount":211
            }
          }
        ],"filters":[]}
        """
        let detailJSON = """
        {
          "card": {
            "source": "zhihu",
            "id": "answer:1002",
            "title": "如何评价 Deepseek V4.1-Flash-1214?",
            "author": "我滴谱面完成啦",
            "authorId": "analyst",
            "extra": {
              "contentKind": "answer",
              "authorHeadline": "阿里巴巴数据分析师",
              "answerCount": 1524,
              "progressText": "关注者 3,988 · 被浏览 120,000",
              "likeCount": 288,
              "upvoteCount": 288,
              "collectCount": 98,
              "commentCount": 52,
              "liked": false
            }
          },
          "description": "摘要",
          "routes": [{"id":"auto","name":"回答","episodes":[
            {"index":0,"id":"answer:1002","title":"我滴谱面完成啦 · 288 赞同"},
            {"index":1,"id":"answer:1009","title":"知乎用户 · 105 赞同"}
          ]}],
          "canCollect": true,
          "collected": false,
          "canFollow": true,
          "followed": false
        }
        """
        let chapterJSON = """
        {
          "bookId": "answer:1002",
          "itemId": "answer:1002",
          "title": "如何评价 Deepseek V4.1-Flash-1214?",
          "index": 0,
          "total": 2,
          "paragraphs": [
            "我在阿里 ATH 事业部，AI 部门的数据分析师，因为日常拉满在用的，说一下感受吧。",
            "首先，无论什么口径去看，今天国内 MaaS 市场，只要卖 LLM，deepseek v4.1 flash 就是用量最多的，没有之一，声量大不全靠营销，真的是用国模绕不开的一个模型。",
            "",
            "我之前是不屑于用 flash 的，不管是 deepseek 还是自家 qwen 的 flash，后来限积分了就切换着测，吞吐速度大了以后体感利索了很多，日常写脚本与数据核对非常稳。",
            "发布于 2026-12-21 23:45"
          ],
          "images": [
            {"index": 2, "url": "\(tempPhotoStr)", "ratio": 0.58}
          ]
        }
        """
        MockURLProtocol.route("/api/v1/modes/zhihu/channels", 200, Data(channelsJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/zhihu/feed", 200, Data(feedJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/zhihu/detail", 200, Data(detailJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/zhihu/chapter", 200, Data(chapterJSON.utf8))

        let outDir = ProcessInfo.processInfo.environment["ZHIHU_SNAPSHOT_DIR"]
        let windowScene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first

        func makeWindow(root: UIViewController, style: UIUserInterfaceStyle) -> UIWindow {
            let win = windowScene.map { UIWindow(windowScene: $0) } ?? UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
            win.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
            win.overrideUserInterfaceStyle = style
            win.rootViewController = root
            win.makeKeyAndVisible()
            return win
        }

        // 1. Render Mobile Zhihu Feed (Light)
        // Wait briefly for the test host's startup mode refresh, then install our test plugin registry.
        try await Task.sleepCompat(milliseconds: 500)
        ModeRegistry.shared.update(plugins: Self.plugins) { URL(string: "http://127.0.0.1:43210" + $0) }
        store.selectMode(zhihu)
        let browseVC = BrowseViewController(store: store, router: router)
        let feedWin = makeWindow(root: UINavigationController(rootViewController: browseVC), style: .light)
        try await Task.sleepCompat(milliseconds: 450)
        XCTAssertTrue(zhihu.isFeedLayout)
        feedWin.layoutIfNeeded()
        let feedImage = UIGraphicsImageRenderer(size: feedWin.bounds.size).image { _ in
            feedWin.drawHierarchy(in: feedWin.bounds, afterScreenUpdates: true)
        }
        XCTAssertGreaterThan(feedImage.size.width, 0)
        if let outDir, !outDir.isEmpty, let png = feedImage.pngData() {
            try png.write(to: URL(fileURLWithPath: outDir).appendingPathComponent("zhihu-feed-light.png"))
        }

        // 2. Render Zhihu Article Detail (Light & Dark)
        ModeRegistry.shared.update(plugins: Self.plugins) { URL(string: "http://127.0.0.1:43210" + $0) }
        let articleCard = makeZhihuCard(
            id: "answer:1002",
            title: "如何评价 Deepseek V4.1-Flash-1214?",
            author: "我滴谱面完成啦",
            headline: "阿里巴巴数据分析师",
            upvotes: 288,
            collects: 98,
            comments: 52
        )
        for (style, name) in [(UIUserInterfaceStyle.light, "zhihu-article-light.png"), (.dark, "zhihu-article-dark.png")] {
            ModeRegistry.shared.update(plugins: Self.plugins) { URL(string: "http://127.0.0.1:43210" + $0) }
            let articleVC = ZhihuArticleViewController(card: articleCard, store: store, router: router)
            let nav = UINavigationController(rootViewController: articleVC)
            let win = makeWindow(root: nav, style: style)
            try await Task.sleepCompat(milliseconds: 450)
            win.layoutIfNeeded()
            let img = UIGraphicsImageRenderer(size: win.bounds.size).image { _ in
                win.drawHierarchy(in: win.bounds, afterScreenUpdates: true)
            }
            XCTAssertGreaterThan(img.size.width, 0)
            if let outDir, !outDir.isEmpty, let png = img.pngData() {
                try png.write(to: URL(fileURLWithPath: outDir).appendingPathComponent(name))
            }
        }
    }

    private static func makeSamplePhotoPNG() -> Data {
        let renderer = UIGraphicsImageRenderer(size: CGSize(width: 320, height: 240))
        return renderer.pngData { ctx in
            UIColor(hex: 0xDDE6F5).setFill()
            ctx.fill(CGRect(x: 0, y: 0, width: 320, height: 240))
            UIColor(hex: 0x1772F6).withAlphaComponent(0.22).setFill()
            ctx.cgContext.fillEllipse(in: CGRect(x: 70, y: 30, width: 180, height: 180))
        }
    }

    // MARK: - Helpers

    private func makeZhihuCard(
        id: String,
        title: String = "测试问题",
        contentKind: String = "answer",
        author: String = "知乎答主",
        headline: String = "",
        badge: String = "",
        excerpt: String = "",
        upvotes: Int = 0,
        collects: Int = 0,
        comments: Int = 0,
        coverURL: URL? = nil,
        extra: [String: JSONValue] = [:]
    ) -> MediaCard {
        var merged = extra
        merged["contentKind"] = .string(contentKind)
        if !headline.isEmpty { merged["authorHeadline"] = .string(headline) }
        if !excerpt.isEmpty { merged["excerpt"] = .string(excerpt) }
        if upvotes > 0 {
            merged["upvoteCount"] = .int(upvotes)
            merged["likeCount"] = .int(upvotes)
        }
        if collects > 0 { merged["collectCount"] = .int(collects) }
        if comments > 0 { merged["commentCount"] = .int(comments) }
        return MediaCard(
            id: id,
            source: zhihu,
            title: title,
            subtitle: badge,
            author: author,
            authorId: author.isEmpty ? "" : "author-1",
            aspect: .landscape,
            badge: badge,
            categoryTag: "",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 0,
            totalEpisodes: 0,
            isLive: false,
            isVertical: false,
            viewerCountText: "",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: .slateCobalt,
            artworkMonogram: "知",
            coverURL: coverURL,
            extra: merged
        )
    }

    private func makeClient() throws -> CoreClient {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: configuration
        )
    }

    private func findView(in root: UIView, id: String) -> UIView? {
        if root.accessibilityIdentifier == id { return root }
        for sub in root.subviews {
            if let hit = findView(in: sub, id: id) { return hit }
        }
        return nil
    }

    // MARK: - Parent Question Answer Count & Visible Question Description (#24)

    func testAnswerDetailShowsRealAnswerCountAndCollapsibleQuestionDescription() async throws {
        // 1. Formatter extracts real parent answerCount & followerCount on an answer: card.
        let answerCard = makeZhihuCard(
            id: "answer:5501",
            title: "如何看待大模型移动端阅读体验？",
            contentKind: "answer",
            author: "答主甲",
            upvotes: 288,
            extra: [
                "workId": .string("question:8801"),
                "answerCount": .int(1524),
                "followerCount": .int(3988),
                "questionDesc": .string("随着端侧与云端模型提速，越来越多用户开始直接在手机上阅读长回答与深度文章，希望结合实际产品案例聊聊排版、信息密度与交互细节。除此之外，还想听听大家在暗黑模式和图文混排上的取舍与经验。"),
            ]
        )
        let metaText = ZhihuArticleFormatter.questionMetaText(card: answerCard, detail: nil, episodes: [])
        XCTAssertEqual(metaText, "知乎 · 1,524 个回答 · 3,988 个关注 ›")

        // 2. ZhihuArticleViewController renders visible question description & expands/collapses cleanly.
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .stopped, client: client, repository: repo)
        let router = AppRouter(store: store)

        let longQDesc = "随着端侧与云端模型提速，越来越多用户开始直接在手机上阅读长回答与深度文章，希望结合实际产品案例聊聊排版、信息密度与交互细节。除此之外，还想听听大家在暗黑模式和图文混排上的取舍与经验。"
        let detailJSON = """
        {
          "card": {
            "source": "zhihu",
            "id": "answer:5501",
            "title": "如何看待大模型移动端阅读体验？",
            "author": "答主甲",
            "authorId": "author-a",
            "totalEpisodes": 1524,
            "extra": {
              "contentKind": "answer",
              "workId": "question:8801",
              "authorHeadline": "移动端架构师",
              "answerCount": 1524,
              "followerCount": 3988,
              "progressText": "关注者 3,988 · 被浏览 120,000",
              "questionDesc": "\(longQDesc)",
              "likeCount": 288,
              "upvoteCount": 288,
              "collectCount": 98,
              "commentCount": 52
            }
          },
          "description": "单条回答摘要",
          "canCollect": true,
          "collected": false,
          "canFollow": true,
          "followed": false
        }
        """
        let chapterJSON = """
        {
          "bookId": "answer:5501",
          "itemId": "answer:5501",
          "title": "如何看待大模型移动端阅读体验？",
          "index": 0,
          "total": 1,
          "paragraphs": ["第一段正文内容。", "第二段正文内容。"]
        }
        """
        MockURLProtocol.route("/api/v1/modes/zhihu/detail", 200, Data(detailJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/zhihu/chapter", 200, Data(chapterJSON.utf8))

        let vc = ZhihuArticleViewController(card: answerCard, store: store, router: router)
        let nav = UINavigationController(rootViewController: vc)
        let windowScene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        let win = windowScene.map { UIWindow(windowScene: $0) } ?? UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        win.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
        win.overrideUserInterfaceStyle = .light
        win.rootViewController = nav
        win.makeKeyAndVisible()
        try await Task.sleepCompat(milliseconds: 250)
        win.layoutIfNeeded()

        let metaBtn = findView(in: vc.view, id: "zhihu.article.meta") as? UIButton
        let descBox = findView(in: vc.view, id: "zhihu.article.questionDescBox")
        let descLabel = findView(in: vc.view, id: "zhihu.article.questionDesc") as? UILabel
        let toggleBtn = findView(in: vc.view, id: "zhihu.article.questionDescToggle") as? UIButton

        XCTAssertEqual(metaBtn?.configuration?.attributedTitle.map { String($0.characters) }, "知乎 · 1,524 个回答 · 3,988 个关注 ›")
        XCTAssertEqual(descBox?.isHidden, false, "questionDescBox must be visible when questionDesc is non-empty")
        XCTAssertEqual(descLabel?.text, longQDesc)
        XCTAssertEqual(descLabel?.numberOfLines, 3, "long questionDesc starts collapsed to 3 lines")
        XCTAssertEqual(toggleBtn?.isHidden, false)
        XCTAssertEqual(toggleBtn?.configuration?.attributedTitle.map { String($0.characters) }, "展开问题描述 ∨")

        if let outDir = ProcessInfo.processInfo.environment["ZHIHU_SNAPSHOT_DIR"], !outDir.isEmpty {
            let img = UIGraphicsImageRenderer(size: win.bounds.size).image { _ in
                win.drawHierarchy(in: win.bounds, afterScreenUpdates: true)
            }
            try img.pngData()?.write(to: URL(fileURLWithPath: outDir).appendingPathComponent("zhihu-article-qdesc-light.png"))
        }

        // Toggle expand -> shows full lines & flips label to "收起 ∧".
        toggleBtn?.sendActions(for: .touchUpInside)
        win.layoutIfNeeded()
        XCTAssertEqual(descLabel?.numberOfLines, 0, "expanded questionDesc shows all lines")
        XCTAssertEqual(toggleBtn?.configuration?.attributedTitle.map { String($0.characters) }, "收起 ∧")

        // Empty questionDesc hides the box completely (zero wasted vertical space).
        let noDescCard = makeZhihuCard(id: "answer:5502", title: "无补充说明的问题", contentKind: "answer", author: "答主乙")
        let emptyVC = ZhihuArticleViewController(card: noDescCard, store: store, router: router)
        emptyVC.loadViewIfNeeded()
        emptyVC.view.frame = CGRect(x: 0, y: 0, width: 390, height: 844)
        emptyVC.view.layoutIfNeeded()
        let emptyDescBox = findView(in: emptyVC.view, id: "zhihu.article.questionDescBox")
        XCTAssertEqual(emptyDescBox?.isHidden, true, "questionDescBox must stay hidden when questionDesc is empty")

        win.isHidden = true
        win.rootViewController = nil
    }
}
