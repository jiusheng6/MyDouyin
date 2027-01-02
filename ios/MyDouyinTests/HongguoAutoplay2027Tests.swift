import AVFoundation
import UIKit
import XCTest
@testable import MyDouyin

@MainActor
extension SettingsViewController {
    /// The row titled `title`, scrolled to the middle.
    func scrollToRow(_ title: String) -> UITableViewCell? {
        guard let table = view.shown(UITableView.self).first else { return nil }
        for section in 0..<table.numberOfSections {
            for index in 0..<table.numberOfRows(inSection: section) {
                table.scrollToRow(at: IndexPath(row: index, section: section), at: .middle, animated: false)
                table.layoutIfNeeded()
                if let cell = table.cellForRow(at: IndexPath(row: index, section: section)), cell.shows(title) { return cell }
            }
        }
        return nil
    }
}

/// #2027: 红果's dramas go on to the next episode by a switch of their own.
@MainActor
final class HongguoAutoplay2027Tests: XCTestCase {
    private var window: UIWindow?
    private var clip: URL?

    override func tearDown() async throws {
        if let clip { try? FileManager.default.removeItem(at: clip) }
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    /// The episode on screen comes to its end.
    private func end(_ feed: ShortFeedViewController) async {
        await waitFor("an episode playing", in: window) { feed.isPlayingOnScreen }
        NotificationCenter.default.post(name: AVPlayerItem.didPlayToEndTimeNotification, object: feed.shownPlayer?.currentItem)
    }

    private func openDrama(_ harness: DouyinHarness) async throws -> ShortFeedViewController {
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let file = try await DouyinHarness.clip()
        clip = file
        MockURLProtocol.route("/api/v1/play", 200, Data(#"{"sessionId":"s","source":"hongguo","id":"a","streamUrl":"\#(file.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        let episodes = (0..<4).map { EpisodeItem(index: $0, id: "ep-\($0)", title: "第\($0 + 1)集", durationSec: 60, isCurrent: $0 == 0, badge: "") }
        let card = harness.drama("a")
        let detail = MediaDetailData(
            card: card, seriesTitle: card.title, seriesMeta: "", studioName: "", description: "", year: "", area: "", tags: [],
            actors: [], castMembers: [], seasons: [], activeSeasonIndex: 0, originalNovelCard: nil,
            routes: [MediaRoute(id: "route-0", name: "选集", qualityHint: "1080P", episodes: episodes)],
            resumeRouteId: "route-0", resumeEpisodeIndex: 0, resumePositionSec: 0,
            collected: false, followed: false, related: [], comments: []
        )
        let feed = ShortFeedViewController(items: [card], kind: .dramaBinge(card: card, detail: detail, startEpisode: 0), embedded: false, store: harness.store, router: harness.router)
        window = harness.show(feed)
        return feed
    }

    func test连播OffLeavesTheDramaGoingOn() async throws {
        let harness = try DouyinHarness()
        harness.store.settings.autoplayNext = false
        let feed = try await openDrama(harness)
        await end(feed)
        await waitFor("the next episode", in: window) { feed.currentPageIndex == 1 }
    }

    func testItsOwnSwitchKeepsTheDramaOnTheEpisode() async throws {
        let harness = try DouyinHarness()
        XCTAssertTrue(harness.store.settings.dramaAutoplayNext, "on until turned off")
        harness.store.settings.dramaAutoplayNext = false
        XCTAssertTrue(harness.store.settings.autoplayNext, "连播 is left as it was")
        let feed = try await openDrama(harness)
        await end(feed)
        try await Task.sleepCompat(milliseconds: 500)
        XCTAssertEqual(feed.currentPageIndex, 0)

        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness")))
        XCTAssertFalse(relaunched.settings.dramaAutoplayNext)
    }

    /// 离线 episodes play in the long player.
    func testDownloadedEpisodesFollowTheSameSwitch() async throws {
        let harness = try DouyinHarness()
        let file = try await DouyinHarness.clip()
        clip = file
        let items = ["a", "b"].enumerated().map {
            CoreDownloadItem(jobId: $1, source: "hongguo", id: "show", title: "剧", episodeIndex: $0, mediaType: "video", streamType: "progressive", status: "completed", filePath: file.path)
        }
        MockURLProtocol.route("/api/v1/downloads", 200, try JSONEncoder().encode(CoreDownloadsResponse(items: items)))
        await harness.store.refreshDownloads()
        let player = LongPlayerViewController(card: harness.repository.offlineCard(items[0]), episodeIndex: 0, multiLive: false, store: harness.store, router: harness.router, offlineDownload: items[0])
        player.loadViewIfNeeded()
        harness.store.settings.autoplayNext = false
        harness.store.settings.dramaAutoplayNext = false
        player.playbackEnded()
        XCTAssertEqual(player.playingCard.extra["offlineJobId"], .string("a"))
        harness.store.settings.dramaAutoplayNext = true
        player.playbackEnded()
        XCTAssertEqual(player.playingCard.extra["offlineJobId"], .string("b"))
    }

    func testSettingsHasBothSwitchesEachNamingWhatItCovers() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/settings", 200, Data("{}".utf8))
        let settings = SettingsViewController(store: harness.store, router: harness.router)
        window = harness.show(UINavigationController(rootViewController: settings))
        window.map(putOnScreen)
        try await Task.sleepCompat(seconds: 1) // what it asks the core for reloads the list
        let drama = try XCTUnwrap(settings.scrollToRow("红果短剧自动连播下一集"))
        await saveScreen(window, "2027-settings")
        let all = try XCTUnwrap(settings.view.shown(UITableViewCell.self).first { $0.shows("连播（自动播放下一个）") })
        XCTAssertFalse(all.shows("剧集"), "it does not cover 短剧")
        let toggle = try XCTUnwrap(all.shown(UISwitch.self).first)
        toggle.isOn = false
        toggle.sendActions(for: .valueChanged)
        XCTAssertTrue(!harness.store.settings.autoplayNext && harness.store.settings.dramaAutoplayNext)
        let own = try XCTUnwrap(drama.shown(UISwitch.self).first)
        own.isOn = false
        own.sendActions(for: .valueChanged)
        XCTAssertFalse(harness.store.settings.dramaAutoplayNext)
    }
}
