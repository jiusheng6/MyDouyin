import AVFoundation
import XCTest
@testable import MyDouyin

@MainActor
final class Wave1PlayerLiveHongguoTests: XCTestCase {

    override func setUp() {
        super.setUp()
        MockURLProtocol.reset()
    }

    override func tearDown() {
        MockURLProtocol.reset()
        super.tearDown()
    }

    // MARK: - #1304 Hongguo Drama Gestures & Bottom Quick-Action Controls

    func testHongguoDramaSingleTapTogglesControlsWithoutPausingAndBottomBarHasNonOverlappingActions() throws {
        for size in [CGSize(width: 375, height: 812), CGSize(width: 1024, height: 768)] {
            let store = AppStore(repository: MockMediaRepository.shared)
            store.attachCore(state: .unavailable, client: nil, repository: nil)
            let dramaCard = MediaCard(
                id: "hg-1304", source: .hongguo, title: "长安诡事", subtitle: "古装悬疑", author: "演员甲", authorId: "",
                aspect: .vertical, badge: "古装", categoryTag: "真人剧", score: "9.4", durationSec: 120, progressSec: 0,
                episode: 1, totalEpisodes: 60, isLive: false, isVertical: true, viewerCountText: "",
                likeCountText: "12万", commentCountText: "680", publishedText: "", artworkMood: .crimsonGold,
                artworkMonogram: "长", coverURL: nil
            )
            let episodes = (0..<6).map {
                EpisodeItem(index: $0, id: "ep-\($0)", title: "第\($0 + 1)集", durationSec: 120, isCurrent: $0 == 0, badge: "")
            }
            let detail = MediaDetailData(
                card: dramaCard, seriesTitle: dramaCard.title, seriesMeta: "", studioName: "", description: "",
                year: "", area: "", tags: [], actors: [], castMembers: [], seasons: [], activeSeasonIndex: 0,
                originalNovelCard: nil, routes: [MediaRoute(id: "route-0", name: "选集", qualityHint: "1080P", episodes: episodes)],
                resumeRouteId: "route-0", resumeEpisodeIndex: 0, resumePositionSec: 0,
                collected: false, followed: false, related: [], comments: []
            )
            let vc = ShortFeedViewController(
                items: [dramaCard],
                startIndex: 0,
                kind: .dramaBinge(card: dramaCard, detail: detail, startEpisode: 0),
                embedded: false,
                store: store,
                router: AppRouter(store: store)
            )
            let window = UIWindow(frame: CGRect(origin: .zero, size: size))
            window.rootViewController = vc
            window.makeKeyAndVisible()
            defer { window.isHidden = true }
            vc.view.layoutIfNeeded()
            RunLoop.current.run(until: Date().addingTimeInterval(0.05))
            vc.view.layoutIfNeeded()

            // Single tap toggles controls visibility without pausing playback.
            XCTAssertFalse(vc.isDramaControlsHidden)
            XCTAssertFalse(vc.isCurrentPagePaused)
            vc.handleStageSingleTapForTesting()
            XCTAssertTrue(vc.isDramaControlsHidden, "single tap in Hongguo drama mode must hide control chrome")
            XCTAssertFalse(vc.isCurrentPagePaused, "single tap in Hongguo drama mode must NOT pause playback")
            vc.handleStageSingleTapForTesting()
            XCTAssertFalse(vc.isDramaControlsHidden, "second single tap restores control chrome")
            XCTAssertFalse(vc.isCurrentPagePaused)

            // Bottom quick-action control bar exposes all 7 controls without overlap.
            let bar = try XCTUnwrap(findView(id: "shortFeed.dramaControlBar", in: vc.view))
            XCTAssertFalse(bar.isHidden)
            let ids = [
                "shortFeed.dramaPlayPause",
                "shortFeed.dramaLock",
                "shortFeed.dramaDanmakuToggle",
                "shortFeed.dramaDanmakuSettings",
                "shortFeed.dramaQuality",
                "shortFeed.dramaSpeed",
                "shortFeed.dramaEpisodes",
            ]
            var frames: [CGRect] = []
            for id in ids {
                let btn = try XCTUnwrap(findButton(id: id, in: bar), "missing \(id) at width \(size.width)")
                XCTAssertFalse(btn.isHidden, "\(id) must be visible at width \(size.width)")
                let rect = btn.convert(btn.bounds, to: bar)
                XCTAssertGreaterThan(rect.width, 16, "\(id) collapsed at width \(size.width): \(rect)")
                XCTAssertGreaterThanOrEqual(rect.minX, -0.5, "\(id) clipped left at width \(size.width)")
                XCTAssertLessThanOrEqual(rect.maxX, bar.bounds.width + 0.5, "\(id) clipped right at width \(size.width)")
                frames.append(rect)
            }
            for i in 0..<frames.count {
                for j in (i + 1)..<frames.count {
                    XCTAssertFalse(
                        frames[i].insetBy(dx: 0.5, dy: 0.5).intersects(frames[j].insetBy(dx: 0.5, dy: 0.5)),
                        "controls \(ids[i]) \(frames[i]) and \(ids[j]) \(frames[j]) overlap at width \(size.width)"
                    )
                }
            }

            // Explicit bottom play/pause button pauses and resumes playback without hiding chrome.
            let playPauseBtn = try XCTUnwrap(findButton(id: "shortFeed.dramaPlayPause", in: bar))
            playPauseBtn.sendActions(for: .touchUpInside)
            XCTAssertTrue(vc.isCurrentPagePaused, "play/pause button must pause drama playback")
            XCTAssertFalse(vc.isDramaControlsHidden)
            playPauseBtn.sendActions(for: .touchUpInside)
            XCTAssertFalse(vc.isCurrentPagePaused, "play/pause button must resume drama playback")

            // Bottom danmaku toggle flips store.settings.danmakuEnabled.
            let dmToggleBtn = try XCTUnwrap(findButton(id: "shortFeed.dramaDanmakuToggle", in: bar))
            let beforeDM = store.settings.danmakuEnabled
            dmToggleBtn.sendActions(for: .touchUpInside)
            XCTAssertEqual(store.settings.danmakuEnabled, !beforeDM)

            // Bottom danmaku settings button opens DanmakuSubtitleSettingsViewController.
            let dmSettingsBtn = try XCTUnwrap(findButton(id: "shortFeed.dramaDanmakuSettings", in: bar))
            dmSettingsBtn.sendActions(for: .touchUpInside)
            RunLoop.current.run(until: Date().addingTimeInterval(0.05))
            let presentedNav = vc.presentedViewController as? UINavigationController
            XCTAssertTrue(presentedNav?.topViewController is DanmakuSubtitleSettingsViewController)
        }
    }

    /// #1711: 清屏 takes the progress bar too, where a tap on the picture leaves it faint; 隐藏进度条 takes it while playing.
    func testCleanScreenHidesTheProgressBar() async throws {
        let harness = try DouyinHarness()
        let clip = try await DouyinHarness.clip()
        defer { try? FileManager.default.removeItem(at: clip) }
        MockURLProtocol.route("/api/v1/play", 200, Data(#"{"sessionId":"s","source":"hongguo","id":"s1","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        let drama = harness.repository.card(CoreMediaCard(source: .hongguo, id: "s1", title: "追光", aspect: "3:4", durationSec: 90, totalEpisodes: 45))
        let feed = ShortFeedViewController(items: [drama], kind: .dramaRecommend, embedded: true, store: harness.store, router: harness.router)
        let window = harness.show(feed)
        defer { window.isHidden = true }
        func progress() -> CGFloat? { findView(id: "shortFeed.progress", in: feed.view)?.alpha }
        await waitFor("the drama to play", in: window) {
            feed.view.shown(UIView.self).contains { (($0.layer as? AVPlayerLayer)?.player?.rate ?? 0) > 0 }
        }
        XCTAssertEqual(progress(), 1)

        feed.handleStageSingleTapForTesting()
        XCTAssertEqual(try XCTUnwrap(progress()), 0.28, accuracy: 0.01)
        feed.handleStageSingleTapForTesting()
        try XCTUnwrap(findButton(id: "shortFeed.dramaClean", in: feed.view)).sendActions(for: .touchUpInside)
        XCTAssertTrue(feed.isCleanScreen)
        XCTAssertEqual(progress(), 0)
        feed.handleStageSingleTapForTesting()
        XCTAssertFalse(feed.isCleanScreen, "a tap leaves 清屏")
        XCTAssertEqual(progress(), 1)

        harness.store.settings.hidesHongguoProgress = true
        XCTAssertEqual(progress(), 0)
        let playPause = try XCTUnwrap(findButton(id: "shortFeed.dramaPlayPause", in: feed.view))
        playPause.sendActions(for: .touchUpInside)
        await waitFor("the bar, to seek with while paused", in: window) { progress() == 1 }
        playPause.sendActions(for: .touchUpInside)
        await waitFor("the bar gone again", in: window) { progress() == 0 }
        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertTrue(relaunched.settings.hidesHongguoProgress)
    }

    /// #1735: 倍速 is a tap away over the video, and what is picked there ends with the video.
    func testASpeedPickedOverAVideoIsForThatVideoAlone() async throws {
        let harness = try DouyinHarness()
        let clip = try await DouyinHarness.clip()
        defer { try? FileManager.default.removeItem(at: clip) }
        MockURLProtocol.route("/api/v1/play", 200, Data(#"{"sessionId":"s","source":"douyin","id":"v","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        harness.store.settings.defaultSpeed = 1.25
        let feed = ShortFeedViewController(items: ["a", "b"].map { harness.card($0) }, embedded: true, store: harness.store, router: harness.router)
        let window = harness.show(feed)
        defer { window.isHidden = true }
        func rate() -> Float? {
            feed.view.shown(PlayerVideoView.self).compactMap { $0.playerLayer.player?.rate }.first { $0 > 0 }
        }
        func pill() -> UIButton? {
            feed.view.shown(UICollectionViewCell.self).first { $0.convert($0.bounds, to: window).minY == 0 }.flatMap { findButton(id: "shortFeed.speed", in: $0) }
        }
        await waitFor("默认播放倍速", in: window) { rate() == 1.25 }
        XCTAssertEqual(pill()?.title(for: .normal), "1.25x")

        pill()?.sendActions(for: .touchUpInside)
        await waitFor("the speeds", in: window) { feed.presentedViewController is UIAlertController }
        XCTAssertEqual((feed.presentedViewController as? UIAlertController)?.actions.map(\.title), ["0.75x", "1.0x", "1.25x（当前）", "1.5x", "2.0x", "取消"])
        feed.dismiss(animated: false)
        feed.pickPlaybackSpeed(2)
        await waitFor("the picked speed", in: window) { rate() == 2 }
        XCTAssertEqual(pill()?.title(for: .normal), "2.0x")
        harness.store.settings.danmakuDensity = 0.3
        XCTAssertEqual(pill()?.title(for: .normal), "2.0x", "another setting leaves it alone")

        feed.scrollToPage(1, animated: false)
        await waitFor("the next video at the default", in: window) { rate() == 1.25 && pill()?.title(for: .normal) == "1.25x" }
        feed.scrollToPage(0, animated: false)
        await waitFor("and so the first one again", in: window) { rate() == 1.25 && pill()?.title(for: .normal) == "1.25x" }
        XCTAssertEqual(harness.store.settings.defaultSpeed, 1.25)
    }

    /// #1736: 锁屏 is over the picture; locked, nothing but the unlock key takes a touch, and the shell stays away.
    func testLockingTheFeedLeavesOnlyTheUnlockKey() async throws {
        let harness = try DouyinHarness()
        let drama = harness.repository.card(CoreMediaCard(source: .hongguo, id: "s1", title: "追光", aspect: "3:4", durationSec: 90, totalEpisodes: 45))
        for (items, kind, key) in [([harness.card("a"), harness.card("b")], SwipeFeedKind.shortVideo, "shortFeed.lock"), ([drama], .dramaRecommend, "shortFeed.dramaLock")] {
            let feed = ShortFeedViewController(items: items, kind: kind, embedded: true, store: harness.store, router: harness.router)
            var shellHidden = false
            feed.onCleanScreenChanged = { shellHidden = $0 }
            let window = harness.show(feed)
            defer { window.isHidden = true }
            await waitFor("the feed", in: window) { self.findButton(id: key, in: feed.view)?.window != nil }
            let at = { (x: CGFloat, y: CGFloat) in window.hitTest(CGPoint(x: x, y: y), with: nil) }
            let feedTakes = at(195, 300)

            try XCTUnwrap(findButton(id: key, in: feed.view)).sendActions(for: .touchUpInside)
            XCTAssertTrue(feed.isScreenLocked && shellHidden && feed.isDramaControlsHidden)
            XCTAssertFalse(feed.gestureRecognizerShouldBegin(UIPinchGestureRecognizer()))
            window.layoutIfNeeded()
            let shield = try XCTUnwrap(at(195, 300))
            XCTAssertFalse(shield === feedTakes)
            for y: CGFloat in [60, 500, 830] { XCTAssertTrue(at(350, y) === shield, "\(y)") }
            let unlock = try XCTUnwrap(at(37, 422) as? UIButton)
            XCTAssertEqual(unlock.accessibilityLabel, "解锁屏幕")

            unlock.sendActions(for: .touchUpInside)
            XCTAssertFalse(feed.isScreenLocked || shellHidden || feed.isDramaControlsHidden)
            XCTAssertTrue(at(195, 300) === feedTakes)
        }
    }

    func testDouyinShortVideoKeepsSingleTapPauseAndHidesDramaControlBar() throws {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let dyCard = MediaCard(
            id: "dy-1304", source: .douyin, title: "抖音短视频", subtitle: "测试", author: "作者", authorId: "u1",
            aspect: .vertical, badge: "", categoryTag: "", score: "", durationSec: 30, progressSec: 0,
            episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "",
            likeCountText: "100", commentCountText: "10", publishedText: "", artworkMood: .inkPorcelain,
            artworkMonogram: "抖", coverURL: nil
        )
        let vc = ShortFeedViewController(
            items: [dyCard],
            startIndex: 0,
            kind: .shortVideo,
            embedded: false,
            store: store,
            router: AppRouter(store: store)
        )
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        vc.view.layoutIfNeeded()

        XCTAssertFalse(vc.isCurrentPageDrama)
        XCTAssertFalse(vc.isCurrentPagePaused)
        vc.handleStageSingleTapForTesting()
        XCTAssertTrue(vc.isCurrentPagePaused, "Douyin shortVideo must keep single-tap pause behavior")
        let dramaBar = findView(id: "shortFeed.dramaControlBar", in: vc.view)
        XCTAssertTrue(dramaBar?.isHidden ?? true, "Douyin shortVideo must not show Hongguo drama control bar")
    }

    // MARK: - #1111 MyLive Followed Streamer Status & Group Tab Persistence

    func testCoreRepositoryRespectsLiveStatusForReplayAndOfflineStreamers() throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        let liveWire = CoreMediaCard(
            source: .live, id: "huya:1", title: "在播", subtitle: "LOL", author: "A",
            badge: "[虎牙] 直播中", isLive: true, extra: ["liveStatus": .string("live"), "state": .string("live")]
        )
        let replayWire = CoreMediaCard(
            source: .live, id: "douyu:2", title: "轮播", subtitle: "CS2", author: "B",
            badge: "[斗鱼] 轮播中", isLive: true, extra: ["liveStatus": .string("replay")]
        )
        let offlineWire = CoreMediaCard(
            source: .live, id: "bilibili:3", title: "未开播", subtitle: "单机", author: "C",
            badge: "[B站] 未开播", isLive: true, extra: ["liveStatus": .string("offline")]
        )

        let liveCard = repo.card(liveWire)
        let replayCard = repo.card(replayWire)
        let offlineCard = repo.card(offlineWire)

        XCTAssertTrue(liveCard.isLive)
        XCTAssertEqual(liveCard.liveBroadcastState, .live)
        XCTAssertFalse(replayCard.isLive, "replay room must map to isLive=false")
        XCTAssertEqual(replayCard.liveBroadcastState, .replay)
        XCTAssertFalse(offlineCard.isLive, "offline room must map to isLive=false")
        XCTAssertEqual(offlineCard.liveBroadcastState, .offline)

        let ordered = BrowseViewController.orderedLiveCards([offlineCard, replayCard, liveCard])
        XCTAssertEqual(ordered.map(\.id), ["huya:1", "douyu:2", "bilibili:3"])
    }

    // MARK: - #1110 Hongguo Track Folding, Watch Status, and Multi-Season Switching

    func testHongguoTrackFeedPassesFoldParamPreservesWatchStatusAndNeverMergesZeroAlbumIds() async throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        MockURLProtocol.route("/api/v1/modes/hongguo/feed", 200, Data("""
        {
          "items": [
            {
              "source": "hongguo", "id": "9002", "title": "长安诡事",
              "subtitle": "第2季 · 继续观看 · 第5集", "aspect": "3:4", "badge": "共2季",
              "episode": 5, "totalEpisodes": 24, "isVertical": true,
              "extra": {
                "watchStatus": "继续观看", "watchStatusCode": "watching", "seasonCount": 2,
                "trackedSeasons": [
                  {"id": "9001", "title": "长安诡事 第一季", "label": "第1季", "seasonNumber": 1, "episode": 20, "totalEpisodes": 20},
                  {"id": "9002", "title": "长安诡事 第二季", "label": "第2季", "seasonNumber": 2, "episode": 5, "totalEpisodes": 24, "resume": true}
                ]
              }
            },
            {
              "source": "hongguo", "id": "9201", "title": "毫不相干甲",
              "subtitle": "已看完", "aspect": "3:4", "badge": "",
              "episode": 12, "totalEpisodes": 12, "isVertical": true,
              "extra": {"albumId": "0", "watchStatus": "已看完", "watchStatusCode": "done"}
            },
            {
              "source": "hongguo", "id": "9202", "title": "毫不相干乙",
              "subtitle": "查看剧集", "aspect": "3:4", "badge": "",
              "episode": 0, "totalEpisodes": 15, "isVertical": true,
              "extra": {"albumId": "0", "watchStatus": "查看剧集", "watchStatusCode": "new"}
            }
          ]
        }
        """.utf8))

        let result = try await repo.feed(mode: .hongguo, channelId: "track", cursor: "", filter: [:])
        let captured = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/modes/hongguo/feed").first)
        let query = captured.request.url?.query ?? ""
        XCTAssertTrue(query.contains("fold%3D1") || query.contains("fold=1"), "track feed must request fold=1: \(query)")
        XCTAssertEqual(result.snapshot.gridItems.count, 3)

        let folded = result.snapshot.gridItems[0]
        XCTAssertEqual(folded.title, "长安诡事")
        XCTAssertEqual(folded.badge, "共2季")
        XCTAssertEqual(folded.subtitle, "第2季 · 继续观看 · 第5集")

        // Verify both DramaPosterCardCell and HongguoCompactRowCell display season count + watch status.
        let posterCell = DramaPosterCardCell(frame: CGRect(x: 0, y: 0, width: 140, height: 220))
        posterCell.configure(with: folded)
        let posterTexts = visibleLabelTexts(in: posterCell.contentView)
        XCTAssertTrue(posterTexts.contains("共2季"), "poster cell must show 共2季: \(posterTexts)")
        XCTAssertTrue(posterTexts.contains(where: { $0.contains("继续观看") }), "poster cell must show watch status: \(posterTexts)")

        let donePoster = DramaPosterCardCell(frame: CGRect(x: 0, y: 0, width: 140, height: 220))
        donePoster.configure(with: result.snapshot.gridItems[1])
        let doneTexts = visibleLabelTexts(in: donePoster.contentView)
        XCTAssertTrue(doneTexts.contains("已看完"), "single finished drama must show 已看完: \(doneTexts)")

        let compactCell = HongguoCompactRowCell(frame: CGRect(x: 0, y: 0, width: 360, height: 96))
        compactCell.configure(with: folded)
        let compactTexts = visibleLabelTexts(in: compactCell.contentView)
        XCTAssertTrue(compactTexts.contains("共2季"), "compact row must show 共2季: \(compactTexts)")
        XCTAssertTrue(compactTexts.contains("继续观看"), "compact row must show watch status pill: \(compactTexts)")
    }

    /// #1753: a 红果 title shows its season whole on two lines, or on the line below when even those cut it, and the
    /// posters of a row stay one height.
    func testHongguoPostersAlwaysNameTheirSeason() throws {
        let titles = ["持械入宋：第十季", "全球终考第四季", "非遗游神：我扮神明的那些年重生归来后我无敌于天下第三季"]
        let repo = CoreMediaRepository(client: try makeClient())
        let cards = titles.map { repo.card(CoreMediaCard(source: .hongguo, id: $0, title: $0, subtitle: "TOP 16", totalEpisodes: 104)) }
        let expected = ["TOP 16", "TOP 16", "第三季 · TOP 16"]
        let row = UIStackView()
        row.alignment = .top
        row.spacing = 10
        row.backgroundColor = Theme.canvas

        func fit(_ cell: UICollectionViewCell, width: CGFloat) -> CGSize {
            let size = cell.contentView.systemLayoutSizeFitting(
                CGSize(width: width, height: 0), withHorizontalFittingPriority: .required, verticalFittingPriority: .fittingSizeLevel
            )
            cell.frame = CGRect(origin: .zero, size: size)
            cell.widthAnchor.constraint(equalToConstant: size.width).isActive = true
            cell.heightAnchor.constraint(equalToConstant: size.height).isActive = true
            row.addArrangedSubview(cell)
            cell.layoutIfNeeded()
            return size
        }

        let posters = cards.map { card in
            let cell = DramaPosterCardCell()
            cell.configure(with: card, aspectOverride: .portrait)
            return cell
        }
        let heights = posters.map { fit($0, width: 112).height }
        XCTAssertEqual(Set(heights).count, 1, "\(heights)")
        for (cell, meta) in zip(posters, expected) {
            XCTAssertTrue(visibleLabelTexts(in: cell.contentView).contains(meta), "\(visibleLabelTexts(in: cell.contentView))")
        }
        let ranked = RankedPosterCardCell()
        ranked.configure(with: cards[2], rank: 1)
        _ = fit(ranked, width: 154)
        XCTAssertTrue(visibleLabelTexts(in: ranked.contentView).contains { $0.hasPrefix("第三季") })

        let compact = cards[1...2].map { card in
            let cell = HongguoCompactRowCell()
            cell.configure(with: card)
            return fit(cell, width: 361).height
        }
        XCTAssertEqual(compact[0], 94, accuracy: 0.5)
        XCTAssertGreaterThan(compact[1], compact[0], "a second title line makes the row taller, not overflow it")

        row.frame.size = row.systemLayoutSizeFitting(UIView.layoutFittingCompressedSize)
        row.layoutIfNeeded()
        let shot = XCTAttachment(image: UIGraphicsImageRenderer(bounds: row.bounds).image { row.layer.render(in: $0.cgContext) })
        shot.name = "1753-ios"
        shot.lifetime = .keepAlways
        add(shot)
    }

    func testDramaEpisodeSheetShowsSeasonBarFromMultiSeasonRoutesAndSwitchesSeasons() throws {
        let client = try makeClient()
        let repo = CoreMediaRepository(client: client)

        let detailJSON = Data("""
        {
          "card": {"source": "hongguo", "id": "9001", "title": "长安诡事 第一季", "aspect": "3:4", "totalEpisodes": 2, "isVertical": true},
          "routes": [
            {"id": "season:9001", "name": "第1季", "episodes": [
              {"index": 0, "id": "9001-e1", "title": "第1集", "durationSec": 90},
              {"index": 1, "id": "9001-e2", "title": "第2集", "durationSec": 90}
            ]},
            {"id": "season:9002", "name": "第2季", "episodes": [
              {"index": 0, "id": "9002-e1", "title": "第1集", "durationSec": 90},
              {"index": 1, "id": "9002-e2", "title": "第2集", "durationSec": 90},
              {"index": 2, "id": "9002-e3", "title": "第3集", "durationSec": 90}
            ]}
          ],
          "resumeRouteId": "season:9001",
          "resumeEpisodeIndex": 0
        }
        """.utf8)
        let wire = try CoreJSON.decoder().decode(CoreDetail.self, from: detailJSON)
        let detail = repo.detail(wire)

        XCTAssertEqual(detail.seasons.count, 2, "multi-season Hongguo routes must synthesize seasons")
        XCTAssertEqual(detail.seasons[0].label, "第1季")
        XCTAssertEqual(detail.seasons[1].label, "第2季")
        XCTAssertEqual(detail.seasons[1].episodes.count, 3)

        var pickedResult: (card: MediaCard, episodeIndex: Int)?
        let sheet = DramaEpisodeSheetController(
            card: detail.card,
            detail: detail,
            currentEpisodeIndex: 0,
            accent: Theme.accent(for: .hongguo),
            onSelectSeasonEpisode: { card, _, idx in
                pickedResult = (card, idx)
            }
        )
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 600))
        window.rootViewController = sheet
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        sheet.view.layoutIfNeeded()

        let seasonBar = try XCTUnwrap(findView(id: "dramaEpisodeSheet.seasonBar", in: sheet.view) as? UICollectionView)
        XCTAssertFalse(seasonBar.isHidden, "multi-season drama must show horizontal 选季 bar")
        XCTAssertEqual(sheet.seasons.count, 2)
        XCTAssertEqual(sheet.selectedSeasonIndex, 0)

        // Switching to season 2 updates episodes immediately (no network call needed) and selects season 2.
        sheet.selectSeason(at: 1)
        sheet.view.layoutIfNeeded()
        XCTAssertEqual(sheet.selectedSeasonIndex, 1)
        let textsAfterSwitch = visibleLabelTexts(in: sheet.view)
        XCTAssertTrue(textsAfterSwitch.contains("共 3 集"), "switching to season 2 must show its 3 episodes: \(textsAfterSwitch)")

        // Selecting episode 2 (index 1) in season 2 invokes callback with season 2's seriesId.
        let grid = sheet.view.subviews.compactMap { $0 as? UICollectionView }.first { $0.collectionViewLayout is UICollectionViewCompositionalLayout }
        let gridCV = try XCTUnwrap(grid)
        sheet.collectionView(gridCV, didSelectItemAt: IndexPath(item: 1, section: 0))
        XCTAssertEqual(pickedResult?.card.id, "9002")
        XCTAssertEqual(pickedResult?.episodeIndex, 1)
    }

    // MARK: - Helpers

    private func makeClient() throws -> CoreClient {
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockURLProtocol.self]
        return try CoreClient(
            endpoint: CoreEndpoint(apiBaseUrl: "http://127.0.0.1:43210", token: "test-token"),
            configuration: config
        )
    }

    private func findView(id: String, in root: UIView) -> UIView? {
        if root.accessibilityIdentifier == id { return root }
        for child in root.subviews {
            if let found = findView(id: id, in: child) { return found }
        }
        return nil
    }

    private func findButton(id: String, in root: UIView) -> UIButton? {
        findView(id: id, in: root) as? UIButton
    }

    private func visibleLabelTexts(in root: UIView) -> [String] {
        guard !root.isHidden, root.alpha > 0.01 else { return [] }
        var out: [String] = []
        if let lbl = root as? UILabel, let text = lbl.text, !text.isEmpty {
            out.append(text)
        }
        for child in root.subviews {
            out.append(contentsOf: visibleLabelTexts(in: child))
        }
        return out
    }
}
