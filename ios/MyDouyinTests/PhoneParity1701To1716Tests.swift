import UIKit
import XCTest
@testable import MyDouyin

/// #1701, #1715 and #1716 on iOS, as on Android.
@MainActor
final class PhoneParity1701To1716Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        // A player left open goes on reporting its progress into the next test's requests.
        window?.rootViewController?.presentedViewController?.dismiss(animated: false)
        await waitFor("the player to close", in: window) { window?.rootViewController?.presentedViewController == nil }
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    /// A B站 video playing `clip`, over a page as the tabs are.
    private func playBili(_ harness: DouyinHarness, session extra: String = "") async throws -> LongPlayerViewController {
        let clip = try await DouyinHarness.clip(width: 160, height: 90)
        MockURLProtocol.route("/api/v1/play", 200, Data(#"{"sessionId":"s","source":"bili","id":"BV1","title":"视频","author":"UP主","authorId":"42","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","durationSec":60,"danmaku":{},"actions":{}\#(extra)}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/bili/detail", 200, Data("{}".utf8))
        let home = UIViewController()
        window = harness.show(home)
        let card = harness.repository.card(CoreMediaCard(source: .bili, id: "BV1", title: "视频", author: "UP主", authorId: "42"))
        harness.router.openLongPlayer(card: card, episodeIndex: 0, multiLive: false, from: home)
        let player = try XCTUnwrap(home.presentedViewController as? LongPlayerViewController)
        await waitFor("the video", in: window, timeout: 10) { player.engine.state.isPlaying && player.engine.state.phase == .playing }
        return player
    }

    /// Closing the UP主's page shows the video it was opened from, which plays on from where it was (#1715).
    func testClosingTheCreatorGoesOnWithTheVideo() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/modes/bili/feed", 200, Data(#"{"items":[]}"#.utf8))
        let player = try await playBili(harness)
        player.engine.seek(to: 30)
        harness.router.openCreator(of: player.engine.state.session!.card, from: player)
        await waitFor("the creator to cover it", in: window) { player.presentedViewController != nil && !player.engine.state.isPlaying }

        player.presentedViewController?.dismiss(animated: false)
        await waitFor("the video to go on", in: window) { player.presentedViewController == nil && player.engine.state.isPlaying }
        XCTAssertGreaterThanOrEqual(player.engine.state.currentSec, 29)
        XCTAssertNotNil(player.presentingViewController)
    }

    /// 空降助手 skips, offers or leaves each type of segment as it is set (#1716).
    func testSponsorActionsFollowTheirType() async throws {
        let harness = try DouyinHarness()
        harness.store.settings.biliSponsor = true
        harness.store.settings.biliSponsorPolicy = ["intro": "manual", "outro": "off"]
        let player = try await playBili(harness, session: #","skipSegments":["#
            + #"{"id":"a","category":"sponsor","action":"skip","startSec":0,"endSec":20},"#
            + #"{"id":"b","category":"intro","action":"skip","startSec":20,"endSec":40},"#
            + #"{"id":"c","category":"outro","action":"skip","startSec":40,"endSec":55}]"#)
        await waitFor("the ad to be skipped", in: window) { player.engine.state.currentSec >= 20 && player.view.button(titled: "已跳过「赞助广告」· 撤销") != nil }
        XCTAssertLessThan(player.engine.state.currentSec, 25, "the intro is not skipped by itself")
        XCTAssertEqual(player.view.shown(LongPlayerScrubberView.self).first?.marks.map(\.range), [0...20, 20...40], "a type turned off is not colored")

        await waitFor("the offer", in: window, timeout: 10) { player.view.button(titled: "跳过「片头」") != nil }
        try XCTUnwrap(player.view.button(titled: "跳过「片头」")).sendActions(for: .touchUpInside)
        await waitFor("the intro to be skipped", in: window) { player.engine.state.currentSec >= 40 }
        try XCTUnwrap(player.view.button(titled: "已跳过「片头」· 撤销")).sendActions(for: .touchUpInside)
        await waitFor("the skip taken back", in: window) { player.engine.state.currentSec < 40 }
    }

    /// A video resumed past its intro stays where it was left.
    func testAnIntroDoesNotMoveAResumedVideo() async throws {
        let harness = try DouyinHarness()
        harness.store.settings.biliSponsor = true
        let player = try await playBili(harness, session: #","resumePositionSec":45,"skipSegments":[{"id":"i","category":"intro","action":"skip","startSec":0,"endSec":20}]"#)
        await waitFor("the resume", in: window) { player.engine.state.currentSec >= 46 }
        XCTAssertLessThan(player.engine.state.currentSec, 50)
        XCTAssertNil(player.view.button(titled: "已跳过「片头」· 撤销"))
    }

    /// An offer left alone goes away and does not come back; with 空降助手's defaults an intro skips.
    func testAnOfferLapses() {
        let intro = CoreSkipSegment(id: "i", category: "intro", action: "skip", startSec: 0, endSec: 60)
        var settings = AppSettings()
        var byDefault = SponsorSkipper()
        XCTAssertEqual(byDefault.tick(at: 1, segments: [intro], settings: settings), 60)

        settings.biliSponsorPolicy = ["intro": "manual"]
        var skipper = SponsorSkipper()
        let start = Date()
        XCTAssertNil(skipper.tick(at: 1, segments: [intro], settings: settings, now: start))
        XCTAssertEqual(skipper.notice, .offer(.intro, intro))
        XCTAssertNil(skipper.tick(at: 12, segments: [intro], settings: settings, now: start + 11))
        XCTAssertNil(skipper.notice)
        XCTAssertNil(skipper.tick(at: 13, segments: [intro], settings: settings, now: start + 12))
        XCTAssertNil(skipper.notice)
    }

    /// 设置 → 平台账号与代理 → B 站空降助手 lists the types and saves an action to the core.
    func testSponsorSettingsListAndSaveTheTypes() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data(#"{"biliSponsor":true,"biliSponsorServer":"https://bsb.example.com","biliSponsorPolicy":{"intro":"manual"}}"#.utf8))
        await harness.store.refreshAll()
        let page = SponsorSettingsViewController(store: harness.store)
        window = harness.show(UINavigationController(rootViewController: page))
        await waitFor("the types", in: window) { page.view.shows("片头") && page.view.shows("手动提示") && page.view.shows("https://bsb.example.com") }
        XCTAssertEqual(page.tableView.numberOfRows(inSection: 1), SponsorCategory.allCases.count)

        harness.store.settings.biliSponsorPolicy["sponsor"] = "off"
        try await harness.store.saveSettingsToCore()
        let sent = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/settings").last { $0.request.httpMethod == "PUT" })
        XCTAssertEqual(try CoreJSON.decoder().decode(CoreSettings.self, from: sent.body).biliSponsorPolicy, ["intro": "manual", "sponsor": "off"])
    }

    /// The avatar and the name of a TikTok video open its creator's page, with their works (#1701).
    func testTikTokAvatarAndNameOpenTheCreator() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/modes/tiktok/feed", 200, Data("""
        {"hero":{"source":"tiktok","id":"author:MS4wSec","title":"Khaby","author":"Khaby","authorId":"MS4wSec"},
         "items":[{"source":"tiktok","id":"w1","title":"work one","author":"Khaby","authorId":"MS4wSec","aspect":"9:16"}]}
        """.utf8))
        let card = harness.repository.card(CoreMediaCard(source: .tiktok, id: "t1", title: "video", author: "Khaby", authorId: "MS4wSec", aspect: "9:16", isVertical: true))
        let feed = ShortFeedViewController(items: [card], store: harness.store, router: harness.router)
        let nav = UINavigationController(rootViewController: feed)
        window = harness.show(nav)
        func avatar() -> UIControl? {
            feed.view.shown(AvatarBadgeView.self).first { $0.bounds.width == 48 }?.superview as? UIControl
        }
        func name() -> UIControl? {
            feed.view.shown(UIButton.self).first { $0.attributedTitle(for: .normal)?.string.contains("Khaby") == true }
        }
        for (control, find) in [("name", name), ("avatar", avatar)] {
            await waitFor("the \(control)", in: window) { find() != nil }
            find()?.sendActions(for: .touchUpInside)
            let creator = try XCTUnwrap(nav.topViewController as? CreatorProfileViewController, control)
            await waitFor("the works", in: window) { (creator.view.shown(UICollectionView.self).first?.numberOfItems(inSection: 1) ?? 0) == 1 }
            await waitFor("the push to end", in: window) { nav.transitionCoordinator == nil }
            nav.popViewController(animated: true)
            await waitFor("the feed again", in: window) { nav.transitionCoordinator == nil && creator.viewIfLoaded?.window == nil }
        }
        let asked = MockURLProtocol.captured(path: "/api/v1/modes/tiktok/feed").compactMap {
            URLComponents(url: $0.request.url!, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "channel" }?.value
        }
        XCTAssertEqual(asked, ["author:MS4wSec", "author:MS4wSec"])
    }

    /// #1745: a film source's intro and outro are set in the player's menu, for the whole title.
    func testAFilmSourcesIntroAndOutroAreSetInTheMenu() async throws {
        let harness = try DouyinHarness()
        let clip = try await DouyinHarness.clip(width: 160, height: 90)
        MockURLProtocol.route("/api/v1/play", 200, Data(#"{"sessionId":"s","source":"dongpian","id":"dp1","title":"剧","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","canSetSkip":true,"danmaku":{},"actions":{}}"#.utf8))
        MockURLProtocol.route("/api/v1/modes/dongpian/skip", 200, Data(#"{"id":"dp1","introSec":90,"outroSec":60}"#.utf8))
        let home = UIViewController()
        window = harness.show(home)
        harness.store.settings.skipIntroOutro = false
        let card = harness.repository.card(CoreMediaCard(source: "dongpian", id: "dp1", title: "剧"))
        harness.router.openLongPlayer(card: card, episodeIndex: 0, multiLive: false, from: home)
        let player = try XCTUnwrap(home.presentedViewController as? LongPlayerViewController)
        func skipMenu() -> UIMenu? {
            player.view.shown(UIButton.self).compactMap(\.menu).flatMap(\.children).compactMap { $0 as? UIMenu }.first { $0.title.hasPrefix("片头片尾") }
        }
        await waitFor("the menu", in: window, timeout: 10) { skipMenu()?.title == "片头片尾 · 未设置" }

        player.setSkip(introSec: 90, outroSec: 60)
        await waitFor("the rule", in: window) { skipMenu()?.title == "片头片尾 · 片头 90s · 片尾 60s" }
        XCTAssertEqual(player.engine.state.session?.skipIntroSec, 90)
        XCTAssertTrue(harness.store.settings.skipIntroOutro, "setting a length turns skipping on")
        XCTAssertEqual(MockURLProtocol.captured(path: "/api/v1/modes/dongpian/skip").count, 1)
    }
}
