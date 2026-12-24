import UIKit
import XCTest
@testable import MyDouyin

@MainActor
final class TwitterTimelineAndYouTubeTests: XCTestCase {

    private let twitter = ModeID.twitter

    private static let plugins: [CoreModeInfo] = [
        CoreModeInfo(
            id: .twitter,
            name: "MyTwitter",
            label: "推特",
            group: "video_community",
            accentColor: "#1D9BF0",
            ready: true,
            capabilities: ["home", "catalog", "detail", "search", "comments", "comment_post", "interact", "cookie_auth", "web_login"],
            iconUrl: "/api/v1/modes/twitter/icon",
            isPlugin: true,
            layout: "timeline"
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

    // MARK: - ModeRegistry & Timeline Routing

    func testTimelineLayoutRoutesTwitterToTimelineBrowseAndTweetDetail() {
        XCTAssertEqual(twitter.layout, .timeline)
        XCTAssertTrue(twitter.isTimelineLayout)
        XCTAssertFalse(twitter.isWaterfallLayout)
        XCTAssertFalse(twitter.isFeedLayout)
        XCTAssertEqual(BrowseViewController.BrowseStyle.of(twitter, firstAspect: .landscape), .timeline)
        XCTAssertEqual(ModeDescriptor.fallbackGroup(content: .video, layout: .timeline), .videoCommunity)

        let tweet = makeRichTweetCard()
        XCTAssertEqual(tweet.destination, .post)

        let store = AppStore(repository: MockMediaRepository.shared)
        let router = AppRouter(store: store)
        let root = UIViewController()
        let nav = UINavigationController(rootViewController: root)
        router.openDetail(for: tweet, from: root)
        XCTAssertTrue(nav.topViewController is TweetDetailViewController)
    }

    // MARK: - XTimelinePostModel & Formatting

    func testTimelinePostModelParsesMediaLinkCardQuotedAndCompactCounts() {
        let card = makeRichTweetCard()
        let model = XTimelinePostModel(card: card)
        XCTAssertEqual(model.authorName, "王赞")
        XCTAssertEqual(model.authorHandle, "@wangzan101")
        XCTAssertEqual(model.authorVerified, "blue")
        XCTAssertEqual(model.compactTimeText, "38分钟")
        XCTAssertEqual(model.repostedBy, "OpenAI")
        XCTAssertTrue(model.playable)
        XCTAssertEqual(model.media.count, 1)
        XCTAssertEqual(model.quoted?.id, "quoted-555")
        XCTAssertEqual(model.quoted?.authorHandle, "@wangzan101")
        XCTAssertEqual(model.quoted?.timeText, "5天")
        XCTAssertEqual(model.viewCountText, "1万")
        XCTAssertEqual(XTimelinePostModel.formatCount(475), "475")
        XTimelinePostModel.formatCount(10_420).isEmpty ? XCTFail() : XCTAssertEqual(XTimelinePostModel.formatCount(10_420), "1万")
        XCTAssertEqual(XTimelinePostModel.formatCount(220_000_000), "2.2亿")

        let linkTweet = makeLinkCardTweet()
        let linkModel = XTimelinePostModel(card: linkTweet)
        XCTAssertTrue(linkModel.media.isEmpty, "link-card-only tweet must not synthesize cover media")
        XCTAssertEqual(linkModel.linkCard?.domain, "xiaohu.ai")
        XCTAssertEqual(linkModel.linkCard?.title, "ChatGPT Intelligent UI 怎么造：编译器、运行时、渲染器...")

        let attr = XTimelineTextFormatter.attributed(
            "Mika: github.com/wangzan101/mika @wangzan101 #AI",
            font: .systemFont(ofSize: 15)
        )
        let str = attr.string as NSString
        let ghRange = str.range(of: "github.com/wangzan101/mika")
        let linkURL = attr.attribute(.commentLink, at: ghRange.location, effectiveRange: nil) as? URL
        XCTAssertEqual(linkURL?.absoluteString, "https://github.com/wangzan101/mika")
        let linkColor = attr.attribute(.foregroundColor, at: ghRange.location, effectiveRange: nil) as? UIColor
        XCTAssertEqual(linkColor, XTimelinePalette.xBlue)
    }

    // MARK: - CoreMediaRepository Nested Timeline & YouTube Avatar URL Resolution

    func testCoreMediaRepositoryResolvesNestedTimelineImagesAndYouTubeAvatars() throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        let ytWire = CoreMediaCard(
            source: .youtube,
            id: "M7lc1UVf-VE",
            title: "NEW YORK SESSION LIVE",
            author: "Tradeify TV",
            authorId: "UCtradeify0000000000001",
            cover: "/api/v1/image?source=youtube&url=https%3A%2F%2Fi.ytimg.com%2Fvi%2FM7lc1UVf-VE%2Fhqdefault.jpg",
            extra: [
                "authorAvatar": .string("/api/v1/image?source=youtube&url=https%3A%2F%2Fyt3.googleusercontent.com%2Ftradeify%3Ds88"),
            ]
        )
        let ytCard = repo.card(ytWire)
        XCTAssertNotNil(ytCard.authorAvatarURL)
        XCTAssertEqual(ytCard.authorAvatarURL?.host, "127.0.0.1")
        XCTAssertTrue(ytCard.authorAvatarURL?.absoluteString.contains("token=test-token") == true)

        let twWire = CoreMediaCard(
            source: .twitter,
            id: "tw-1",
            title: "Test",
            author: "astaxie",
            extra: [
                "media": .array([
                    .object(["url": .string("/api/v1/image?source=twitter&url=https%3A%2F%2Fpbs.twimg.com%2Fmedia%2F1.jpg"), "width": .int(800), "height": .int(600)]),
                    .object(["url": .string("/api/v1/image?source=twitter&url=https%3A%2F%2Fpbs.twimg.com%2Fmedia%2F2.jpg"), "width": .int(800), "height": .int(600)]),
                ]),
                "linkCard": .object([
                    "domain": .string("xiaohu.ai"),
                    "title": .string("Intelligent UI"),
                    "thumbUrl": .string("/api/v1/image?source=twitter&url=https%3A%2F%2Fpbs.twimg.com%2Fcard%2Fa.jpg"),
                ]),
                "quoted": .object([
                    "id": .string("q-1"),
                    "authorName": .string("王赞"),
                    "authorAvatar": .string("/api/v1/image?source=twitter&url=https%3A%2F%2Fpbs.twimg.com%2Favatar%2Fw.jpg"),
                    "posterUrl": .string("/api/v1/image?source=twitter&url=https%3A%2F%2Fpbs.twimg.com%2Fmedia%2Fq.jpg"),
                ]),
                "viewCount": .int(10420),
            ]
        )
        let twCard = repo.card(twWire)
        let twModel = XTimelinePostModel(card: twCard)
        XCTAssertEqual(twModel.media.count, 2)
        XCTAssertEqual(twModel.media[0].url.host, "127.0.0.1")
        XCTAssertEqual(twModel.linkCard?.thumbURL?.host, "127.0.0.1")
        XCTAssertEqual(twModel.quoted?.authorAvatarURL?.host, "127.0.0.1")
        XCTAssertEqual(twModel.quoted?.posterURL?.host, "127.0.0.1")
        XCTAssertEqual(twModel.viewCountText, "1万")
    }

    // MARK: - Dark-Mode Comment Contrast & Non-Overlapping Header Regression

    func testCommentRowViewIsHighContrastInDarkModeEvenWhenInitializedDetached() {
        // Construct CommentRowView BEFORE attaching to a dark UIWindow (exact production bug).
        let item = CommentItem(
            id: "c-1",
            author: "Taher",
            location: "",
            text: "@hanghuang_ @instabox_sh Is this m6?",
            timeText: "7 分钟前",
            likeCount: 1,
            liked: false,
            isPinned: false,
            replies: [],
            avatarMood: .slateCobalt
        )
        let row = CommentRowView(content: CommentContent(item), accent: XTimelinePalette.xBlue, accentInk: .white, canReply: true)
        let reply = CommentReplyItem(
            id: "r-1",
            author: "Hang Huang",
            text: "@entrptaher Yes! M6 only right now",
            timeText: "3 分钟前",
            replyTo: "Taher"
        )
        let compactRow = CommentRowView(content: CommentContent(reply), accent: XTimelinePalette.xBlue, accentInk: .white, avatarSize: 22, canReply: true, compact: true)

        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.overrideUserInterfaceStyle = .dark
        let vc = UIViewController()
        vc.view.backgroundColor = .black
        window.rootViewController = vc
        window.makeKeyAndVisible()

        row.translatesAutoresizingMaskIntoConstraints = false
        compactRow.translatesAutoresizingMaskIntoConstraints = false
        vc.view.addSubview(row)
        vc.view.addSubview(compactRow)
        NSLayoutConstraint.activate([
            row.topAnchor.constraint(equalTo: vc.view.topAnchor, constant: 60),
            row.leadingAnchor.constraint(equalTo: vc.view.leadingAnchor, constant: 16),
            row.trailingAnchor.constraint(equalTo: vc.view.trailingAnchor, constant: -16),
            compactRow.topAnchor.constraint(equalTo: row.bottomAnchor, constant: 12),
            compactRow.leadingAnchor.constraint(equalTo: vc.view.leadingAnchor, constant: 56),
            compactRow.trailingAnchor.constraint(equalTo: vc.view.trailingAnchor, constant: -16),
        ])
        vc.view.layoutIfNeeded()

        let bodyLabel = findSubview(of: CommentBodyLabel.self, in: row)
        XCTAssertNotNil(bodyLabel)
        let bodyColor = bodyLabel?.attributedText?.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? UIColor
        let resolvedBody = bodyColor?.resolvedColor(with: row.traitCollection)
        var whiteVal: CGFloat = 0
        var alphaVal: CGFloat = 0
        resolvedBody?.getWhite(&whiteVal, alpha: &alphaVal)
        XCTAssertGreaterThan(whiteVal, 0.85, "Dark-mode comment body must resolve to bright ink, not black-on-black (got \(whiteVal))")

        // Verify compact nested reply author label resolves to readable light gray in dark mode.
        let compactLabels = findAllSubviews(of: UILabel.self, in: compactRow)
        let authorHeader = compactLabels.first { $0.attributedText?.string.contains("Hang Huang") == true }
        XCTAssertNotNil(authorHeader)
        let authorColor = authorHeader?.attributedText?.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? UIColor
        let resolvedAuthor = authorColor?.resolvedColor(with: compactRow.traitCollection)
        var authorWhite: CGFloat = 0
        resolvedAuthor?.getWhite(&authorWhite, alpha: &alphaVal)
        XCTAssertGreaterThan(authorWhite, 0.50, "Dark-mode nested reply author must resolve to readable light gray (got \(authorWhite))")
    }

    func testPhotoNoteHeaderOpaqueAndDoesNotOverlapTextOnlyNote() {
        let card = MediaCard(
            id: "note-text-only",
            source: .twitter,
            title: "Day 8 of shipping until Christmas",
            subtitle: "",
            author: "Hang Huang",
            authorId: "hanghuang_",
            aspect: .landscape,
            badge: "",
            categoryTag: "",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: false,
            viewerCountText: "",
            likeCountText: "29",
            commentCountText: "7",
            publishedText: "18 分钟前",
            artworkMood: .slateCobalt,
            artworkMonogram: "H",
            coverURL: nil,
            extra: ["contentKind": .string("gallery")]
        )
        let store = AppStore(repository: MockMediaRepository.shared)
        let router = AppRouter(store: store)
        let vc = PhotoNoteViewController(card: card, store: store, router: router)
        let nav = UINavigationController(rootViewController: vc)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.overrideUserInterfaceStyle = .dark
        window.rootViewController = nav
        window.makeKeyAndVisible()
        nav.view.layoutIfNeeded()
        vc.view.layoutIfNeeded()

        XCTAssertNotNil(vc.navigationItem.standardAppearance?.backgroundColor, "PhotoNoteViewController nav bar must have an opaque canvas background")
        if let scrollView = vc.view.subviews.first(where: { $0 is UIScrollView }) {
            let navBottom = nav.navigationBar.frame.maxY
            XCTAssertGreaterThanOrEqual(scrollView.frame.minY, navBottom - 1.0, "ScrollView must start at or below nav bar so floating pills never overlap scrolled text")
        } else {
            XCTFail("Expected UIScrollView in PhotoNoteViewController")
        }
    }

    // MARK: - Live Visual Proof Renders (Light & Dark X Timeline + Dark Tweet Detail)

    func testRenderTwitterTimelineLightAndDarkAndTweetDetailDarkScreenshots() async throws {
        let outDirPath = ProcessInfo.processInfo.environment["X_SCREENSHOT_DIR"]
        let outDir = outDirPath.flatMap { $0.isEmpty ? nil : URL(fileURLWithPath: $0) }
        if let outDir {
            try FileManager.default.createDirectory(at: outDir, withIntermediateDirectories: true)
        }

        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .stopped, client: client, repository: repo)
        let router = AppRouter(store: store)

        let channelsJSON = """
        {"channels":[
          {"id":"home","title":"主页","kind":"grid"},
          {"id":"explore","title":"探索","kind":"grid"},
          {"id":"video","title":"视频","kind":"short_feed"},
          {"id":"bookmarks","title":"书签","kind":"grid"}
        ]}
        """
        // Write crisp sample PNGs to temp dir so media grid & link card render real imagery in screenshots.
        let tmpDir = FileManager.default.temporaryDirectory
        let videoThumbURL = tmpDir.appendingPathComponent("x_sample_video.png")
        let linkThumbURL = tmpDir.appendingPathComponent("x_sample_link.png")
        let photo1URL = tmpDir.appendingPathComponent("x_sample_photo1.png")
        let photo2URL = tmpDir.appendingPathComponent("x_sample_photo2.png")
        try Self.makeSampleImagePNG(size: CGSize(width: 480, height: 320), top: UIColor(hex: 0x2F2A22), bottom: UIColor(hex: 0x6D5A3D), accent: UIColor(hex: 0xE6D8C3)).write(to: videoThumbURL)
        try Self.makeSampleImagePNG(size: CGSize(width: 480, height: 270), top: UIColor(hex: 0x1F322E), bottom: UIColor(hex: 0x2D443F), accent: UIColor(hex: 0x52B788)).write(to: linkThumbURL)
        try Self.makeSampleImagePNG(size: CGSize(width: 320, height: 400), top: UIColor(hex: 0xCAD3DB), bottom: UIColor(hex: 0x9AA8B6), accent: UIColor(hex: 0x1D9BF0)).write(to: photo1URL)
        try Self.makeSampleImagePNG(size: CGSize(width: 400, height: 400), top: UIColor(hex: 0xD3DCE3), bottom: UIColor(hex: 0xA8B5C2), accent: UIColor(hex: 0x6366F1)).write(to: photo2URL)

        let feedJSON = """
        {
          "filters":[
            {"key":"category","label":"频道","options":[
              {"value":"home","label":"为你推荐"},
              {"value":"following","label":"正在关注"}
            ]}
          ],
          "items":[
            {
              "source":"twitter","id":"tw-wangzan-1","title":"Mika 最新版本已经支持 ChatGPT 的 SkyDive 了",
              "author":"王赞","authorId":"wangzan101","aspect":"16:9","badge":"0:42",
              "cover":"\(videoThumbURL.absoluteString)",
              "extra":{
                "authorHandle":"@wangzan101","authorVerified":"blue","pubTime":"38 分钟前",
                "fullText":"Mika 最新版本已经支持 ChatGPT 的 SkyDive 了，和在电脑上完全一致的体验，but for phone。\\n\\n欢迎下载体验，目前手机端最强，没有之一。\\n\\nMika: github.com/wangzan101/mika",
                "playable":true,"posterAspect":1.55,
                "likeCount":97,"commentCount":6,"repostCount":19,"viewCount":10420,"collectCount":14,
                "quoted":{
                  "id":"quoted-555","authorId":"wangzan101","authorName":"王赞","authorHandle":"@wangzan101",
                  "authorVerified":"blue","timeText":"5 天前",
                  "text":"几乎所有的 Agent 都在做这件事，但手机端交互还是一片空白。"
                }
              }
            },
            {
              "source":"twitter","id":"tw-xiaohu-2","title":"推荐你们看看这个",
              "author":"小互","authorId":"xiaohu","aspect":"16:9",
              "extra":{
                "authorHandle":"@xiaohu","authorVerified":"blue","pubTime":"1 小时前",
                "fullText":"推荐你们看看这个\\n\\nOpenAI 公开 ChatGPT Intelligent UI 技术方案：\\n\\n不让模型写 HTML，改用 Markdown + JSX",
                "linkCard":{"url":"https://xiaohu.ai/p/intelligent-ui","domain":"xiaohu.ai","title":"ChatGPT Intelligent UI 怎么造：编译器、运行时、渲染器...","thumbUrl":"\(linkThumbURL.absoluteString)"},
                "likeCount":97,"commentCount":6,"repostCount":19,"viewCount":10000
              }
            },
            {
              "source":"twitter","id":"tw-astaxie-3","title":"我的新玩具，OnePlus Pad 装上了 触控版本的 macOS",
              "author":"astaxie","authorId":"astaxie","aspect":"16:9","badge":"2 图",
              "extra":{
                "authorHandle":"@astaxie","authorVerified":"blue","pubTime":"1 小时前",
                "fullText":"我的新玩具，OnePlus Pad 装上了 触控版本的 macOS",
                "media":[
                  {"url":"\(photo1URL.absoluteString)","width":800,"height":1000},
                  {"url":"\(photo2URL.absoluteString)","width":1000,"height":1000}
                ],
                "likeCount":5,"commentCount":1,"repostCount":0,"viewCount":590
              }
            }
          ]
        }
        """
        let detailJSON = """
        {
          "card":{
            "source":"twitter","id":"tw-wangzan-1","title":"Mika 最新版本已经支持 ChatGPT 的 SkyDive 了",
            "author":"王赞","authorId":"wangzan101","aspect":"16:9","badge":"0:42",
            "cover":"\(videoThumbURL.absoluteString)",
            "extra":{
              "authorHandle":"@wangzan101","authorVerified":"blue","pubTime":"38 分钟前",
              "fullText":"Mika 最新版本已经支持 ChatGPT 的 SkyDive 了，和在电脑上完全一致的体验，but for phone。\\n\\n欢迎下载体验，目前手机端最强，没有之一。\\n\\nMika: github.com/wangzan101/mika",
              "playable":true,"posterAspect":1.55,
              "likeCount":97,"commentCount":7,"repostCount":19,"viewCount":10420,"collectCount":14,
              "quoted":{
                "id":"quoted-555","authorId":"wangzan101","authorName":"王赞","authorHandle":"@wangzan101",
                "authorVerified":"blue","timeText":"5 天前",
                "text":"几乎所有的 Agent 都在做这件事，但手机端交互还是一片空白。"
              }
            }
          },
          "canCollect":true,"collected":false,"canFollow":true,"followed":false
        }
        """
        let commentsJSON = """
        {
          "items":[
            {
              "id":"c-1","author":"Taher","text":"@hanghuang_ @instabox_sh Is this m6?",
              "timeText":"7 分钟前","likeCount":1,"replyCount":1,
              "replies":[
                {"id":"r-1","author":"Hang Huang","replyTo":"Taher","text":"@entrptaher @instabox_sh Yes! M6 only right now","timeText":"3 分钟前","likeCount":2}
              ]
            },
            {
              "id":"c-2","author":"Faizan","text":"@hanghuang_ @instabox_sh instabox just did something apple could never\\n\\nadded 8gb of ram without changing the price",
              "timeText":"6 分钟前","likeCount":5
            },
            {
              "id":"c-3","author":"Deepu","text":"@hanghuang_ @instabox_sh sheesh w upgrade",
              "timeText":"16 分钟前","likeCount":1
            }
          ],
          "canPost":true,"total":7
        }
        """
        MockURLProtocol.route("/api/v1/modes/twitter/channels", 200, Data(channelsJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/twitter/feed", 200, Data(feedJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/twitter/detail", 200, Data(detailJSON.utf8))
        MockURLProtocol.route("/api/v1/modes/twitter/comments", 200, Data(commentsJSON.utf8))

        let windowScene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        func makeSceneWindow(root: UIViewController, style: UIUserInterfaceStyle) -> UIWindow {
            let win = windowScene.map { UIWindow(windowScene: $0) } ?? UIWindow(frame: CGRect(x: 0, y: 0, width: 393, height: 852))
            win.frame = CGRect(x: 0, y: 0, width: 393, height: 852)
            win.overrideUserInterfaceStyle = style
            win.rootViewController = root
            win.makeKeyAndVisible()
            return win
        }

        // Wait briefly for host startup, then install our test plugin registry.
        try await Task.sleepCompat(milliseconds: 400)

        // 1. Light & Dark X Timeline via real BrowseViewController (verifies no hero, no resume bar, 2-tab switcher, timeline posts)
        for (style, filename) in [(UIUserInterfaceStyle.light, "x_timeline_light.png"), (UIUserInterfaceStyle.dark, "x_timeline_dark.png")] {
            ModeRegistry.shared.update(plugins: Self.plugins) { URL(string: "http://127.0.0.1:43210" + $0) }
            store.selectMode(.twitter)
            let browseVC = BrowseViewController(store: store, router: router)
            let nav = UINavigationController(rootViewController: browseVC)
            let window = makeSceneWindow(root: nav, style: style)
            try await Task.sleepCompat(milliseconds: 700)
            window.layoutIfNeeded()
            let image = renderView(window)
            XCTAssertGreaterThan(image.size.width, 0)
            if let outDir {
                try image.pngData()?.write(to: outDir.appendingPathComponent(filename))
            }
            window.isHidden = true
            window.rootViewController = nil
        }

        // 2. Dark Mode Tweet Detail (focal rich tweet with media + quote + stats)
        ModeRegistry.shared.update(plugins: Self.plugins) { URL(string: "http://127.0.0.1:43210" + $0) }
        var focal = makeRichTweetCard()
        focal = MediaCard(
            id: focal.id, source: focal.source, title: focal.title, subtitle: "", author: focal.author,
            authorId: focal.authorId, aspect: focal.aspect, badge: focal.badge, categoryTag: "", score: "",
            durationSec: focal.durationSec, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false,
            isVertical: false, viewerCountText: focal.viewerCountText, likeCountText: focal.likeCountText,
            commentCountText: focal.commentCountText, publishedText: focal.publishedText,
            artworkMood: focal.artworkMood, artworkMonogram: focal.artworkMonogram,
            coverURL: videoThumbURL, extra: focal.extra
        )
        let detailVC = TweetDetailViewController(card: focal, detail: nil, store: store, router: router)
        let nav = UINavigationController(rootViewController: detailVC)
        let darkWindow = makeSceneWindow(root: nav, style: .dark)
        try await Task.sleepCompat(milliseconds: 600)
        darkWindow.layoutIfNeeded()

        let detailImage = renderView(darkWindow)
        XCTAssertGreaterThan(detailImage.size.width, 0)
        if let outDir {
            try detailImage.pngData()?.write(to: outDir.appendingPathComponent("x_tweet_detail_dark.png"))
        }
        darkWindow.isHidden = true
        darkWindow.rootViewController = nil

        // 3. Dark Mode Text-Only Tweet + Threaded Replies (direct visual proof of dark-mode reply readability & zero header overlap)
        let textOnlyCard = MediaCard(
            id: "tw-hang-9", source: .twitter, title: "Day 8 of shipping until Christmas", subtitle: "",
            author: "Hang Huang", authorId: "hanghuang_", aspect: .landscape, badge: "", categoryTag: "",
            score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false,
            isVertical: false, viewerCountText: "475", likeCountText: "29", commentCountText: "7",
            publishedText: "18 分钟前", artworkMood: .slateCobalt, artworkMonogram: "H", coverURL: nil,
            extra: [
                "authorHandle": .string("@hanghuang_"),
                "authorVerified": .string("blue"),
                "pubTime": .string("18 分钟前"),
                "fullText": .string("Day 8 of shipping until Christmas: InstaBox macOS sandboxes now ship with 24 GiB RAM at the exact same price."),
                "likeCount": .int(29),
                "commentCount": .int(7),
                "repostCount": .int(4),
                "viewCount": .int(475),
            ]
        )
        let textOnlyDetail = MediaDetailData(
            card: textOnlyCard,
            seriesTitle: "", seriesMeta: "", studioName: "",
            description: textOnlyCard.extra["fullText"]?.stringValue ?? "",
            year: "", area: "", tags: [], actors: [], castMembers: [], seasons: [],
            activeSeasonIndex: 0, originalNovelCard: nil, routes: [], resumeRouteId: "",
            resumeEpisodeIndex: 0, resumePositionSec: 0, collected: false, followed: true,
            related: [], comments: []
        )
        let repliesVC = TweetDetailViewController(card: textOnlyCard, detail: textOnlyDetail, store: store, router: router)
        let repliesNav = UINavigationController(rootViewController: repliesVC)
        let repliesWindow = makeSceneWindow(root: repliesNav, style: .dark)
        try await Task.sleepCompat(milliseconds: 600)
        repliesWindow.layoutIfNeeded()
        let repliesImage = renderView(repliesWindow)
        XCTAssertGreaterThan(repliesImage.size.width, 0)
        if let outDir {
            try repliesImage.pngData()?.write(to: outDir.appendingPathComponent("x_tweet_replies_dark.png"))
        }
        repliesWindow.isHidden = true
        repliesWindow.rootViewController = nil
    }

    private static func makeSampleImagePNG(size: CGSize, top: UIColor, bottom: UIColor, accent: UIColor) -> Data {
        let renderer = UIGraphicsImageRenderer(size: size)
        return renderer.pngData { ctx in
            let cg = ctx.cgContext
            let grad = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: [top.cgColor, bottom.cgColor] as CFArray, locations: [0, 1])!
            cg.drawLinearGradient(grad, start: .zero, end: CGPoint(x: size.width, y: size.height), options: [])
            accent.withAlphaComponent(0.26).setFill()
            cg.fillEllipse(in: CGRect(x: size.width * 0.2, y: size.height * 0.15, width: size.width * 0.6, height: size.height * 0.6))
        }
    }

    // MARK: - Helpers

    private func makeClient() throws -> CoreClient {
        let cfg = URLSessionConfiguration.ephemeral
        cfg.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: cfg
        )
    }

    private func renderView(_ view: UIView) -> UIImage {
        let renderer = UIGraphicsImageRenderer(bounds: view.bounds)
        return renderer.image { _ in
            view.drawHierarchy(in: view.bounds, afterScreenUpdates: true)
        }
    }

    private func findSubview<T: UIView>(of type: T.Type, in root: UIView) -> T? {
        if let match = root as? T { return match }
        for child in root.subviews {
            if let found = findSubview(of: type, in: child) { return found }
        }
        return nil
    }

    private func findAllSubviews<T: UIView>(of type: T.Type, in root: UIView) -> [T] {
        var result: [T] = []
        if let match = root as? T { result.append(match) }
        for child in root.subviews {
            result.append(contentsOf: findAllSubviews(of: type, in: child))
        }
        return result
    }

    private func makeRichTweetCard() -> MediaCard {
        MediaCard(
            id: "tw-wangzan-1",
            source: .twitter,
            title: "Mika 最新版本已经支持 ChatGPT 的 SkyDive 了",
            subtitle: "",
            author: "王赞",
            authorId: "wangzan101",
            aspect: .landscape,
            badge: "0:42",
            categoryTag: "",
            score: "",
            durationSec: 42,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: false,
            viewerCountText: "1万",
            likeCountText: "97",
            commentCountText: "6",
            publishedText: "38 分钟前",
            artworkMood: .slateCobalt,
            artworkMonogram: "王",
            coverURL: URL(string: "https://example.invalid/mika-demo.jpg"),
            extra: [
                "authorHandle": .string("@wangzan101"),
                "authorVerified": .string("blue"),
                "repostedBy": .string("OpenAI"),
                "pubTime": .string("38 分钟前"),
                "fullText": .string("Mika 最新版本已经支持 ChatGPT 的 SkyDive 了，和在电脑上完全一致的体验，but for phone。\n\n欢迎下载体验，目前手机端最强，没有之一。\n\nMika: github.com/wangzan101/mika"),
                "playable": .bool(true),
                "posterAspect": .double(1.5),
                "likeCount": .int(97),
                "commentCount": .int(6),
                "repostCount": .int(19),
                "viewCount": .int(10420),
                "collectCount": .int(14),
                "quoted": .object([
                    "id": .string("quoted-555"),
                    "authorId": .string("wangzan101"),
                    "authorName": .string("王赞"),
                    "authorHandle": .string("@wangzan101"),
                    "authorVerified": .string("blue"),
                    "timeText": .string("5 天前"),
                    "text": .string("几乎所有的 Agent 都在做这件事，但手机端交互还是一片空白。"),
                ]),
            ]
        )
    }

    private func makeLinkCardTweet() -> MediaCard {
        MediaCard(
            id: "tw-xiaohu-2",
            source: .twitter,
            title: "推荐你们看看这个",
            subtitle: "",
            author: "小互",
            authorId: "xiaohu",
            aspect: .landscape,
            badge: "",
            categoryTag: "",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: false,
            viewerCountText: "1万",
            likeCountText: "97",
            commentCountText: "6",
            publishedText: "1 小时前",
            artworkMood: .forestJade,
            artworkMonogram: "小",
            coverURL: nil,
            extra: [
                "authorHandle": .string("@xiaohu"),
                "authorVerified": .string("blue"),
                "pubTime": .string("1 小时前"),
                "fullText": .string("推荐你们看看这个\n\nOpenAI 公开 ChatGPT Intelligent UI 技术方案：\n\n不让模型写 HTML，改用 Markdown + JSX"),
                "linkCard": .object([
                    "url": .string("https://xiaohu.ai/p/intelligent-ui"),
                    "domain": .string("xiaohu.ai"),
                    "title": .string("ChatGPT Intelligent UI 怎么造：编译器、运行时、渲染器..."),
                ]),
                "likeCount": .int(97),
                "commentCount": .int(6),
                "repostCount": .int(19),
                "viewCount": .int(10000),
            ]
        )
    }

    private func makeTwoPhotoTweet() -> MediaCard {
        MediaCard(
            id: "tw-astaxie-3",
            source: .twitter,
            title: "我的新玩具，OnePlus Pad 装上了 触控版本的 macOS",
            subtitle: "",
            author: "astaxie",
            authorId: "astaxie",
            aspect: .landscape,
            badge: "2 图",
            categoryTag: "",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: false,
            viewerCountText: "590",
            likeCountText: "5",
            commentCountText: "1",
            publishedText: "1 小时前",
            artworkMood: .indigoMist,
            artworkMonogram: "a",
            coverURL: nil,
            extra: [
                "authorHandle": .string("@astaxie"),
                "authorVerified": .string("blue"),
                "pubTime": .string("1 小时前"),
                "fullText": .string("我的新玩具，OnePlus Pad 装上了 触控版本的 macOS"),
                "media": .array([
                    .object(["url": .string("https://example.invalid/pad1.jpg"), "width": .int(800), "height": .int(1000)]),
                    .object(["url": .string("https://example.invalid/pad2.jpg"), "width": .int(1000), "height": .int(1000)]),
                ]),
                "likeCount": .int(5),
                "commentCount": .int(1),
                "repostCount": .int(0),
                "viewCount": .int(590),
            ]
        )
    }

    func testTweetDetailMergesStatsIntoTimestampRowWithMinimalHairlines() {
        let store = AppStore(repository: MockMediaRepository.shared)
        let router = AppRouter(store: store)
        let card = MediaCard(
            id: "tw-hang-9", source: .twitter, title: "Day 8 of shipping until Christmas", subtitle: "",
            author: "Hang Huang", authorId: "hanghuang_", aspect: .landscape, badge: "", categoryTag: "",
            score: "", durationSec: 0, progressSec: 0, episode: 1, totalEpisodes: 1, isLive: false,
            isVertical: false, viewerCountText: "475", likeCountText: "29", commentCountText: "7",
            publishedText: "18 分钟前", artworkMood: .slateCobalt, artworkMonogram: "H", coverURL: nil,
            extra: [
                "authorHandle": .string("@hanghuang_"),
                "authorVerified": .string("blue"),
                "pubTime": .string("18 分钟前"),
                "fullText": .string("Day 8 of shipping until Christmas: InstaBox macOS sandboxes now ship with 24 GiB RAM."),
                "likeCount": .int(29),
                "commentCount": .int(7),
                "repostCount": .int(4),
                "viewCount": .int(475),
            ]
        )
        let detail = MediaDetailData(
            card: card,
            seriesTitle: "", seriesMeta: "", studioName: "",
            description: card.extra["fullText"]?.stringValue ?? "",
            year: "", area: "", tags: [], actors: [], castMembers: [], seasons: [],
            activeSeasonIndex: 0, originalNovelCard: nil, routes: [], resumeRouteId: "",
            resumeEpisodeIndex: 0, resumePositionSec: 0, collected: false, followed: true,
            related: [], comments: []
        )
        let vc = TweetDetailViewController(card: card, detail: detail, store: store, router: router)
        vc.loadViewIfNeeded()
        vc.view.frame = CGRect(x: 0, y: 0, width: 393, height: 852)
        vc.view.layoutIfNeeded()

        let navShadow = vc.navigationItem.standardAppearance?.shadowColor
        XCTAssertTrue(navShadow == nil || navShadow == .clear, "top nav bar should not draw an extra hairline")
        let allLabels = findAllSubviews(of: UILabel.self, in: vc.view)
        let tsLabel = allLabels.first { $0.accessibilityIdentifier == "tweet.timestamp" }
        XCTAssertNotNil(tsLabel)
        let tsText = tsLabel?.attributedText?.string ?? ""
        XCTAssertTrue(tsText.contains("18 分钟前"), "timestamp row should include time: \(tsText)")
        XCTAssertTrue(tsText.contains("475 次查看"), "timestamp row should include views: \(tsText)")
        XCTAssertTrue(tsText.contains("4 转帖"), "timestamp row should inline reposts: \(tsText)")
        XCTAssertTrue(tsText.contains("29 喜欢"), "timestamp row should inline likes: \(tsText)")
        XCTAssertNil(allLabels.first { $0.accessibilityIdentifier == "tweet.stats" }, "separate statsRow must be removed")
    }
}
