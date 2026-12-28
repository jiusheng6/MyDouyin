import UIKit
import UIKit.UIGestureRecognizerSubclass
import XCTest
@testable import MyDouyin

@MainActor
final class PortraitPlayerCollapseTests: XCTestCase {

    private let phonePortraitSize = CGSize(width: 393, height: 852)

    func testPortraitVideoStartsExpandedWithVisibleGrabberAndEnabledHeaderPan() throws {
        let (vc, _) = makePlayer(card: makePortraitCard(id: "bili-portrait-1"))

        XCTAssertTrue(vc.isCollapsiblePortraitVideo)
        XCTAssertEqual(vc.portraitCollapseProgress, 0, accuracy: 0.001)
        XCTAssertGreaterThan(vc.portraitStageMetrics.expandedHeight, vc.portraitStageMetrics.collapsedHeight + 8)

        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.expandedHeight, accuracy: 1.0)

        let grabber = try XCTUnwrap(descendant(id: "longPlayer.portraitGrabber", in: vc.view))
        XCTAssertFalse(grabber.isHidden)
        XCTAssertEqual(grabber.bounds.width, 34, accuracy: 0.5)
        XCTAssertEqual(grabber.bounds.height, 4, accuracy: 0.5)

        XCTAssertTrue(vc.tabBarPanGesture.isEnabled)
        XCTAssertTrue(vc.tabBarPanGesture.view === descendant(id: "longPlayer.tabBarContainer", in: vc.view))
    }

    func testLandscapeVideoIsNotCollapsibleAndHidesGrabber() throws {
        let (vc, _) = makePlayer(card: makeLandscapeCard(id: "bili-landscape-1"))

        XCTAssertFalse(vc.isCollapsiblePortraitVideo)
        XCTAssertEqual(vc.portraitCollapseProgress, 0, accuracy: 0.001)
        XCTAssertEqual(vc.portraitStageMetrics.expandedHeight, vc.portraitStageMetrics.collapsedHeight, accuracy: 0.5)

        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)

        let grabber = try XCTUnwrap(descendant(id: "longPlayer.portraitGrabber", in: vc.view))
        XCTAssertTrue(grabber.isHidden)
        XCTAssertFalse(vc.tabBarPanGesture.isEnabled)

        let comments = try XCTUnwrap(descendant(id: "longPlayer.commentsScrollView", in: vc.view) as? UIScrollView)
        let topY = -comments.adjustedContentInset.top
        vc.scrollViewWillBeginDragging(comments)
        comments.contentOffset = CGPoint(x: 0, y: topY + 120)
        vc.scrollViewDidScroll(comments)
        vc.scrollViewDidEndDragging(comments, willDecelerate: false)

        XCTAssertEqual(vc.portraitCollapseProgress, 0, accuracy: 0.001)
        XCTAssertEqual(comments.contentOffset.y, topY + 120, accuracy: 1.0)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)
    }

    func testTabBarPanCollapsesAndExpandsSmoothlyWithSnapAndDirectionFilter() throws {
        let (vc, _) = makePlayer(card: makePortraitCard(id: "bili-portrait-pan"))
        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        let detail = try XCTUnwrap(descendant(id: "longPlayer.detailPanel", in: vc.view))
        let travel = vc.portraitStageMetrics.travel
        let initialDetailHeight = detail.bounds.height

        let pan = StubPanGestureRecognizer()
        pan.stubbedVelocity = CGPoint(x: 420, y: 40)
        XCTAssertFalse(vc.gestureRecognizerShouldBegin(vc.tabBarPanGesture))

        // Drag upward halfway via tabBarContainer pan
        pan.stubbedState = .began
        pan.stubbedTranslation = .zero
        vc.handleTabBarPan(pan)

        pan.stubbedState = .changed
        pan.stubbedTranslation = CGPoint(x: 0, y: -(travel * 0.6))
        vc.handleTabBarPan(pan)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.6, accuracy: 0.02)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.height(for: 0.6), accuracy: 1.5)
        XCTAssertGreaterThan(detail.bounds.height, initialDetailHeight + travel * 0.5)

        // Release past midpoint with slow velocity -> snaps to collapsed (1.0)
        pan.stubbedState = .ended
        pan.stubbedVelocity = CGPoint(x: 0, y: -40)
        vc.handleTabBarPan(pan)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)
        XCTAssertEqual(detail.bounds.height, initialDetailHeight + travel, accuracy: 1.5)

        // Flick downward even before midpoint -> snaps back to expanded (0.0)
        pan.stubbedState = .began
        pan.stubbedTranslation = .zero
        vc.handleTabBarPan(pan)

        pan.stubbedState = .changed
        pan.stubbedTranslation = CGPoint(x: 0, y: travel * 0.25)
        vc.handleTabBarPan(pan)
        XCTAssertEqual(vc.portraitCollapseProgress, 0.75, accuracy: 0.02)

        pan.stubbedState = .ended
        pan.stubbedVelocity = CGPoint(x: 0, y: 520)
        vc.handleTabBarPan(pan)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.expandedHeight, accuracy: 1.0)
    }

    func testCommentsNestedScrollCollapsesHandsOffAndExpandsAtTop() throws {
        let (vc, _) = makePlayer(card: makePortraitCard(id: "bili-portrait-comments"), initialTab: 1)
        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        let comments = try XCTUnwrap(descendant(id: "longPlayer.commentsScrollView", in: vc.view) as? UIScrollView)
        let travel = vc.portraitStageMetrics.travel
        let topY = -comments.adjustedContentInset.top

        // Start at top of comments
        comments.contentOffset = CGPoint(x: 0, y: topY)
        vc.scrollViewWillBeginDragging(comments)

        // Scroll UP half of travel -> consumes delta into collapse and holds contentOffset at topY
        let halfStep = travel * 0.5
        comments.contentOffset = CGPoint(x: 0, y: topY + halfStep)
        vc.scrollViewDidScroll(comments)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.5, accuracy: 0.02)
        XCTAssertEqual(comments.contentOffset.y, topY, accuracy: 0.5)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.height(for: 0.5), accuracy: 1.5)

        // Scroll UP beyond remaining travel -> hits 1.0 and hands off surplus 40pt directly into comments scroll
        let surplus: CGFloat = 40
        comments.contentOffset = CGPoint(x: 0, y: topY + (travel - halfStep) + surplus)
        vc.scrollViewDidScroll(comments)

        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)
        XCTAssertEqual(comments.contentOffset.y, topY + surplus, accuracy: 1.0)

        // Scroll deeper into comments while collapsed -> stays collapsed
        comments.contentOffset = CGPoint(x: 0, y: topY + 140)
        vc.scrollViewDidScroll(comments)
        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)

        // Scroll back DOWN toward top (still above topY) -> must NOT expand yet
        comments.contentOffset = CGPoint(x: 0, y: topY + 30)
        vc.scrollViewDidScroll(comments)
        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        XCTAssertEqual(comments.contentOffset.y, topY + 30, accuracy: 1.0)

        // Pull DOWN past topY by 100pt -> consumes 100pt into expanding and pins offset at topY
        comments.contentOffset = CGPoint(x: 0, y: topY - 100)
        vc.scrollViewDidScroll(comments)
        XCTAssertLessThan(vc.portraitCollapseProgress, 1.0)
        XCTAssertEqual(comments.contentOffset.y, topY, accuracy: 0.5)

        // Release with strong downward velocity -> snaps back to expanded (0.0)
        var targetOffset = comments.contentOffset
        vc.scrollViewWillEndDragging(comments, withVelocity: CGPoint(x: 0, y: -0.9), targetContentOffset: &targetOffset)
        vc.scrollViewDidEndDragging(comments, willDecelerate: false)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.expandedHeight, accuracy: 1.0)
    }

    func testIntroNestedScrollCollapsesSnapsOnReleaseAndIgnoresProgrammaticOffset() throws {
        let (vc, _) = makePlayer(card: makePortraitCard(id: "bili-portrait-intro"), initialTab: 0)
        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        let intro = try XCTUnwrap(descendant(id: "longPlayer.introScrollView", in: vc.view) as? UIScrollView)
        let travel = vc.portraitStageMetrics.travel
        let topY = -intro.adjustedContentInset.top

        // Programmatic scroll without dragging must never mutate collapse progress
        intro.contentOffset = CGPoint(x: 0, y: topY + 80)
        vc.scrollViewDidScroll(intro)
        XCTAssertEqual(vc.portraitCollapseProgress, 0.0, accuracy: 0.001)

        // Reset to top and perform user drag up partway
        intro.contentOffset = CGPoint(x: 0, y: topY)
        vc.scrollViewWillBeginDragging(intro)
        intro.contentOffset = CGPoint(x: 0, y: topY + travel * 0.35)
        vc.scrollViewDidScroll(intro)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.35, accuracy: 0.02)
        XCTAssertEqual(intro.contentOffset.y, topY, accuracy: 0.5)

        // Upward flick velocity (> 0.25 pt/ms) snaps to collapsed (1.0) even below 0.5 midpoint
        var targetOffset = intro.contentOffset
        vc.scrollViewWillEndDragging(intro, withVelocity: CGPoint(x: 0, y: 0.8), targetContentOffset: &targetOffset)
        vc.scrollViewDidEndDragging(intro, willDecelerate: false)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)
    }

    func testCollapsedStatePersistsAcrossLayoutAndHUDUpdatesAndStageSublayersStayClean() throws {
        let (vc, _) = makePlayer(card: makePortraitCard(id: "bili-portrait-persist"), initialTab: 1)
        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        let videoHost = try XCTUnwrap(descendant(id: "longPlayer.videoHost", in: vc.view))
        let danmakuLayer = try XCTUnwrap(descendant(id: "longPlayer.danmakuLayer", in: vc.view))
        let controlsRow = try XCTUnwrap(descendant(id: "longPlayer.controlsRow", in: vc.view) as? UIStackView)
        let travel = vc.portraitStageMetrics.travel

        // Collapse fully via tabBar pan
        let pan = StubPanGestureRecognizer()
        pan.stubbedState = .began
        vc.handleTabBarPan(pan)
        pan.stubbedState = .changed
        pan.stubbedTranslation = CGPoint(x: 0, y: -travel)
        vc.handleTabBarPan(pan)
        pan.stubbedState = .ended
        pan.stubbedVelocity = CGPoint(x: 0, y: -400)
        vc.handleTabBarPan(pan)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        let collapsedHeight = vc.portraitStageMetrics.collapsedHeight
        XCTAssertEqual(stage.bounds.height, collapsedHeight, accuracy: 1.0)

        // Trigger repeated layout passes and safe area updates (simulating buffering / HUD / comment load)
        vc.viewSafeAreaInsetsDidChange()
        vc.view.setNeedsLayout()
        vc.view.layoutIfNeeded()
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001, "layout passes for the same video must preserve collapsed progress")
        XCTAssertEqual(stage.bounds.height, collapsedHeight, accuracy: 1.0)

        // Verify videoHost, danmakuLayer, and HUD controls stay inside collapsed stage with zero overlap
        XCTAssertEqual(videoHost.frame, stage.bounds)
        XCTAssertTrue(danmakuLayer.clipsToBounds)
        let danmakuFrame = danmakuLayer.convert(danmakuLayer.bounds, to: stage)
        let controlsFrame = controlsRow.convert(controlsRow.bounds, to: stage)
        XCTAssertGreaterThanOrEqual(danmakuFrame.minY, 0)
        XCTAssertLessThanOrEqual(danmakuFrame.maxY, controlsFrame.minY + 0.5, "danmaku layer must not overlap bottom HUD controls when collapsed")
        XCTAssertLessThanOrEqual(controlsFrame.maxY, stage.bounds.height + 0.5)
    }

    func testSwitchingToRelatedVideoResetsCollapseProgress() throws {
        let first = makePortraitCard(id: "bili-portrait-first")
        let next = makePortraitCard(id: "bili-portrait-next")
        let repo = RelatedPortraitStubRepository(base: MockMediaRepository.shared, relatedCard: next)
        let (vc, _) = makePlayer(card: first, repository: repo)
        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        let intro = try XCTUnwrap(descendant(id: "longPlayer.introScrollView", in: vc.view) as? UIScrollView)
        let travel = vc.portraitStageMetrics.travel

        // Collapse first video fully
        let pan = StubPanGestureRecognizer()
        pan.stubbedState = .began
        vc.handleTabBarPan(pan)
        pan.stubbedState = .changed
        pan.stubbedTranslation = CGPoint(x: 0, y: -travel)
        vc.handleTabBarPan(pan)
        pan.stubbedState = .ended
        pan.stubbedVelocity = CGPoint(x: 0, y: -400)
        vc.handleTabBarPan(pan)
        settle(vc)
        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)

        // Tap the related portrait video row inside introScrollView
        let relatedControl = try XCTUnwrap(firstRelatedCardControl(in: intro, target: vc))
        relatedControl.sendActions(for: .touchUpInside)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.0, accuracy: 0.001, "switching to a different video must reset collapse progress")
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.expandedHeight, accuracy: 1.0)
    }

    func testVerticalLiveRoomSupportsCollapseViaLiveChatScrollAndTabBar() throws {
        let liveCard = MediaCard(
            id: "live-portrait-1",
            source: .live,
            title: "竖屏直播测试间",
            subtitle: "竖屏直播间",
            author: "竖屏主播",
            authorId: "live-author-1",
            aspect: .vertical,
            badge: "LIVE",
            categoryTag: "户外",
            score: "",
            durationSec: 0,
            progressSec: 0,
            episode: 0,
            totalEpisodes: 1,
            isLive: true,
            isVertical: true,
            viewerCountText: "8.2万",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: .slateCobalt,
            artworkMonogram: "L",
            coverURL: nil
        )
        let (vc, _) = makePlayer(card: liveCard, initialTab: 1)
        let stage = try XCTUnwrap(descendant(id: "longPlayer.stageContainer", in: vc.view))
        let grabber = try XCTUnwrap(descendant(id: "longPlayer.portraitGrabber", in: vc.view))
        let liveChatScroll = try XCTUnwrap(descendant(id: "longPlayer.commentsScrollView", in: vc.view) as? UIScrollView)
        let travel = vc.portraitStageMetrics.travel

        XCTAssertTrue(vc.isCollapsiblePortraitVideo, "1x1 vertical live room must support portrait collapse")
        XCTAssertFalse(grabber.isHidden)
        XCTAssertTrue(vc.tabBarPanGesture.isEnabled)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.expandedHeight, accuracy: 1.0)

        let topY = -liveChatScroll.adjustedContentInset.top
        liveChatScroll.contentOffset = CGPoint(x: 0, y: topY)
        vc.scrollViewWillBeginDragging(liveChatScroll)
        liveChatScroll.contentOffset = CGPoint(x: 0, y: topY + travel)
        vc.scrollViewDidScroll(liveChatScroll)
        vc.scrollViewDidEndDragging(liveChatScroll, willDecelerate: false)

        XCTAssertEqual(vc.portraitCollapseProgress, 1.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.collapsedHeight, accuracy: 1.0)

        // Expand back via downward drag on tabBarContainer
        let pan = StubPanGestureRecognizer()
        pan.stubbedState = .began
        vc.handleTabBarPan(pan)
        pan.stubbedState = .changed
        pan.stubbedTranslation = CGPoint(x: 0, y: travel)
        vc.handleTabBarPan(pan)
        pan.stubbedState = .ended
        pan.stubbedVelocity = CGPoint(x: 0, y: 400)
        vc.handleTabBarPan(pan)
        settle(vc)

        XCTAssertEqual(vc.portraitCollapseProgress, 0.0, accuracy: 0.001)
        XCTAssertEqual(stage.bounds.height, vc.portraitStageMetrics.expandedHeight, accuracy: 1.0)
    }

    // MARK: - Helpers

    private func makePortraitCard(id: String) -> MediaCard {
        MediaCard(
            id: id,
            source: .bili,
            title: "竖屏测试视频",
            subtitle: "竖屏短视频测试描述",
            author: "测试UP主",
            authorId: "author-1",
            aspect: .vertical,
            badge: "4K",
            categoryTag: "生活",
            score: "",
            durationSec: 268,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: true,
            viewerCountText: "26.1万",
            likeCountText: "2万",
            commentCountText: "1030",
            publishedText: "2026-12-21",
            artworkMood: .slateCobalt,
            artworkMonogram: "B",
            coverURL: nil
        )
    }

    private func makeLandscapeCard(id: String) -> MediaCard {
        MediaCard(
            id: id,
            source: .bili,
            title: "横屏16:9测试视频",
            subtitle: "标准横屏测试描述",
            author: "测试UP主",
            authorId: "author-2",
            aspect: .landscape,
            badge: "4K",
            categoryTag: "科技",
            score: "",
            durationSec: 600,
            progressSec: 0,
            episode: 1,
            totalEpisodes: 1,
            isLive: false,
            isVertical: false,
            viewerCountText: "12.5万",
            likeCountText: "8000",
            commentCountText: "320",
            publishedText: "2026-12-21",
            artworkMood: .slateCobalt,
            artworkMonogram: "B",
            coverURL: nil
        )
    }

    private func makePlayer(card: MediaCard, initialTab: Int = 0, repository: MediaRepository = MockMediaRepository.shared) -> (LongPlayerViewController, UIWindow) {
        let store = AppStore(repository: repository)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        store.setLiveGridLayout(.single)
        let vc = LongPlayerViewController(
            card: card,
            episodeIndex: 0,
            multiLive: false,
            store: store,
            router: AppRouter(store: store),
            initialTab: initialTab
        )
        if #available(iOS 17.0, *) {
            vc.traitOverrides.userInterfaceIdiom = .phone
        }
        let window = UIWindow(frame: CGRect(origin: .zero, size: phonePortraitSize))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            vc.dismiss(animated: false)
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(vc)
        return (vc, window)
    }

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.35))
        vc.view.layoutIfNeeded()
    }

    private func descendant(id: String, in root: UIView) -> UIView? {
        if root.accessibilityIdentifier == id { return root }
        for sub in root.subviews {
            if let found = descendant(id: id, in: sub) { return found }
        }
        return nil
    }

    private func firstRelatedCardControl(in root: UIView, target: AnyObject) -> UIControl? {
        if let control = root as? UIControl,
           control.actions(forTarget: target, forControlEvent: .touchUpInside)?.contains("didTapRelatedCard:") == true {
            return control
        }
        for sub in root.subviews {
            if let found = firstRelatedCardControl(in: sub, target: target) { return found }
        }
        return nil
    }
}

private final class RelatedPortraitStubRepository: MediaRepository {
    private let base: MediaRepository
    private let relatedCard: MediaCard

    init(base: MediaRepository, relatedCard: MediaCard) {
        self.base = base
        self.relatedCard = relatedCard
    }

    func channels(for mode: ModeID) -> [ChannelTab] { base.channels(for: mode) }
    func feed(mode: ModeID, channelId: String, filterChip: String?) -> FeedSnapshot { base.feed(mode: mode, channelId: channelId, filterChip: filterChip) }
    func detail(for card: MediaCard) -> MediaDetailData {
        let d = base.detail(for: card)
        return MediaDetailData(
            card: card, seriesTitle: d.seriesTitle, seriesMeta: d.seriesMeta, studioName: d.studioName,
            description: d.description, year: d.year, area: d.area, tags: d.tags, actors: d.actors,
            castMembers: d.castMembers, seasons: d.seasons, activeSeasonIndex: d.activeSeasonIndex,
            originalNovelCard: d.originalNovelCard, routes: d.routes, resumeRouteId: d.resumeRouteId,
            resumeEpisodeIndex: d.resumeEpisodeIndex, resumePositionSec: d.resumePositionSec,
            collected: d.collected, followed: d.followed, related: [relatedCard], comments: d.comments
        )
    }
    func creatorProfile(authorId: String, name: String, source: ModeID) -> CreatorProfile { base.creatorProfile(authorId: authorId, name: name, source: source) }
    func comments(for card: MediaCard) -> [CommentItem] { base.comments(for: card) }
    func chapter(for book: MediaCard, chapterIndex: Int) -> ReadChapterData { base.chapter(for: book, chapterIndex: chapterIndex) }
    func audioTrack(for card: MediaCard) -> AudioTrackState { base.audioTrack(for: card) }
    func search(query: String, mode: ModeID?) -> [SearchSectionData] { base.search(query: query, mode: mode) }
    func hotKeywords(for mode: ModeID) -> [String] { base.hotKeywords(for: mode) }
    func initialHistory() -> [MediaCard] { base.initialHistory() }
    func initialCollections() -> [MediaCard] { base.initialCollections() }
    func initialBookshelf() -> [MediaCard] { base.initialBookshelf() }
    func tvboxSources() -> [TvboxSourceItem] { base.tvboxSources() }
    func companions() -> [CompanionDevice] { base.companions() }
    func modeStatuses() -> [ModeID: ModeStatusInfo] { base.modeStatuses() }
}

private final class StubPanGestureRecognizer: UIPanGestureRecognizer {
    var stubbedState: UIGestureRecognizer.State = .possible
    var stubbedTranslation: CGPoint = .zero
    var stubbedVelocity: CGPoint = .zero

    override var state: UIGestureRecognizer.State {
        get { stubbedState }
        set { stubbedState = newValue }
    }

    override func translation(in view: UIView?) -> CGPoint {
        stubbedTranslation
    }

    override func velocity(in view: UIView?) -> CGPoint {
        stubbedVelocity
    }
}
