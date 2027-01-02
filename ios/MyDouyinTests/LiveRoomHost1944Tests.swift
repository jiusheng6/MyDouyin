import CoreMedia
import UIKit
import XCTest
@testable import MyDouyin

/// A B站 room in 聚合直播: who hosts it, its address to share, and what its stream is made of (#1944).
@MainActor
final class LiveRoomHost1944Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    /// A room opened from a card that knows its number alone.
    private func open(_ harness: DouyinHarness, session: String) async throws -> LongPlayerViewController {
        MockURLProtocol.route("/api/v1/play", 200, Data(session.utf8))
        let card = harness.repository.card(CoreMediaCard(source: .live, id: "bilibili:21678026", title: "B站 21678026", isLive: true))
        let vc = LongPlayerViewController(card: card, episodeIndex: 0, multiLive: false, store: harness.store, router: harness.router)
        window = harness.show(vc)
        await waitFor("the room", in: window) { !MockURLProtocol.captured(path: "/api/v1/play").isEmpty && vc.view.shows("主播甲") }
        return vc
    }

    private let room = #"{"sessionId":"s","source":"live","id":"bilibili:21678026","title":"今晚打老虎","author":"主播甲","authorId":"9527","isLive":true,"webUrl":"https://live.bilibili.com/21678026","streamHost":"cn-jsyz-ct-03-90.bilivideo.com","streamProtocol":"flv","qualities":[{"id":"10000","label":"原画","active":true}],"danmaku":{},"actions":{}}"#

    func testTheRoomTellsItsHostAndSharesItsAddressAlone() async throws {
        let harness = try DouyinHarness()
        let vc = try await open(harness, session: room)
        XCTAssertTrue(vc.view.shows("今晚打老虎") && vc.view.shows("房间号 21678026"))
        XCTAssertEqual(vc.shareText, "https://live.bilibili.com/21678026")

        let name = try XCTUnwrap(vc.view.shown(UILabel.self).first { $0.text == "主播甲" })
        try XCTUnwrap(name.superview as? UIControl).sendActions(for: .touchUpInside)
        await waitFor("the host's page", in: window) {
            MockURLProtocol.captured(path: "/api/v1/modes/bili/feed").contains { $0.request.url?.query?.contains("9527") == true }
        }
    }

    func test直播信息IsInTheMoreMenu() async throws {
        let harness = try DouyinHarness()
        let vc = try await open(harness, session: room)
        let menus = vc.view.shown(UIButton.self).compactMap(\.menu).flatMap(\.children).map(\.title)
        XCTAssertTrue(menus.contains("直播信息") && menus.contains("分享直播间"), "\(menus)")
    }

    func testTheRowsSayWhatIsKnownAndDashTheRest() throws {
        let harness = try DouyinHarness()
        let session = harness.repository.playSession(try CoreJSON.decoder().decode(CorePlaySession.self, from: Data(room.utf8)))
        func rows(_ state: LiveStreamState) -> [String: String] {
            Dictionary(uniqueKeysWithValues: LiveStreamInfo.groups(session, state).flatMap(\.rows).map { ($0.name, $0.value) })
        }
        let blank = rows(LiveStreamState())
        XCTAssertEqual(blank["分辨率"], "—")
        XCTAssertEqual(blank["声道"], "—")
        XCTAssertNil(blank["直播延迟"])
        XCTAssertEqual(blank["流协议"], "HTTP-FLV")
        XCTAssertEqual(blank["清晰度"], "原画")
        XCTAssertEqual(blank["CDN 节点"], "cn-jsyz-ct-03-90.bilivideo.com")

        var state = LiveStreamState()
        state.size = CGSize(width: 1920, height: 1080)
        state.fps = 59.94
        CMVideoFormatDescriptionCreate(allocator: nil, codecType: kCMVideoCodecType_HEVC, width: 1920, height: 1080, extensions: nil, formatDescriptionOut: &state.video)
        var sound = AudioStreamBasicDescription()
        (sound.mSampleRate, sound.mFormatID, sound.mChannelsPerFrame) = (44_100, kAudioFormatMPEG4AAC, 2)
        CMAudioFormatDescriptionCreate(allocator: nil, asbd: &sound, layoutSize: 0, layout: nil, magicCookieSize: 0, magicCookie: nil, extensions: nil, formatDescriptionOut: &state.audio)
        (state.streamBitsPerSec, state.downloadBitsPerSec, state.bufferedSec, state.delaySec) = (6_200_000, 8 * 1_048_576, 2.34, 4)
        let known = rows(state)
        XCTAssertEqual(["分辨率", "帧率", "视频编码", "音频编码", "声道", "采样率", "实时码率", "下载速度", "缓冲时长", "直播延迟"].map { known[$0] }, [
            "1920 × 1080", "59.9 FPS", "H.265 / HEVC", "AAC", "立体声", "44.1 kHz", "6.20 Mbps", "1.00 MB/s", "2.3 秒", "4.0 秒",
        ])
    }
}
