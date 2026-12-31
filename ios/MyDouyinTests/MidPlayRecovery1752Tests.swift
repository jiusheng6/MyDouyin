import AVFoundation
import Network
import XCTest
@testable import MyDouyin

/// A plugin's stream that breaks or hangs as it plays is resolved again where it got to, then its other lines have
/// their turn (#1752).
@MainActor
final class MidPlayRecovery1752Tests: XCTestCase {
    private var hangs: NWListener!

    override func setUp() async throws {
        ModeRegistry.shared.update(plugins: [
            CoreModeInfo(id: ModeID(rawValue: "films"), label: "片源", ready: true, capabilities: ["home", "detail"], isPlugin: true),
        ], iconURL: { _ in nil })
        // Takes connections and never answers.
        hangs = try NWListener(using: .tcp, on: .any)
        hangs.newConnectionHandler = { $0.start(queue: .main) }
        hangs.start(queue: .main)
        await waitFor("the server", in: nil) { (hangs.port?.rawValue ?? 0) != 0 }
    }

    override func tearDown() {
        hangs.cancel()
        ModeRegistry.shared.reset()
    }

    private func answer(_ url: URL, line: String) {
        let lines = ["l1", "l2", "l3"].map { #"{"id":"\#($0)","label":"线路 \#($0)","active":\#($0 == line)}"# }.joined(separator: ",")
        MockURLProtocol.route("/api/v1/play", 200, Data(#"""
        {"sessionId":"s","source":"films","id":"f1","streamUrl":"\#(url.absoluteString)","streamType":"progressive","durationSec":60,
         "qualities":[\#(lines)],"danmaku":{},"actions":{}}
        """#.utf8))
    }

    private func asked() -> [String] {
        MockURLProtocol.captured(path: "/api/v1/play").compactMap {
            (try? JSONSerialization.jsonObject(with: $0.body) as? [String: Any])?["quality"] as? String ?? ""
        }
    }

    private func playing(_ harness: DouyinHarness) async throws -> PlaybackEngine {
        answer(try await DouyinHarness.clip(), line: "l1")
        let engine = PlaybackEngine(store: harness.store)
        engine.stallLimitSec = 2
        engine.revivesCore = false
        engine.open(PlaybackRequest(card: harness.repository.card(CoreMediaCard(source: ModeID(rawValue: "films"), id: "f1", title: "片"))), startAt: 20)
        await waitFor("it plays", in: nil, timeout: 15) { engine.state.phase == .playing && engine.state.currentSec > 20.6 }
        return engine
    }

    func testABrokenStreamIsResolvedAgainThenEveryOtherLineOnceFromWhereItGotTo() async throws {
        let engine = try await playing(DouyinHarness())
        defer { engine.close() }
        var switched: [String] = []
        engine.onLineSwitch = { switched.append($0) }
        let hanging = try XCTUnwrap(URL(string: "http://127.0.0.1:\(hangs.port!.rawValue)/v.mp4"))
        answer(hanging, line: "l1")
        let item = try XCTUnwrap(engine.videoView.playerLayer.player?.currentItem)
        NotificationCenter.default.post(name: AVPlayerItem.failedToPlayToEndTimeNotification, object: item)
        await waitFor("the same line again", in: nil) { self.asked() == ["", ""] }

        answer(hanging, line: "l2")
        await waitFor("the next line", in: nil, timeout: 10) { self.asked() == ["", "", "l2"] }
        // The last one plays, from where the first broke.
        answer(try await DouyinHarness.clip(), line: "l3")
        await waitFor("the last line", in: nil, timeout: 10) { self.asked() == ["", "", "l2", "l3"] }
        await waitFor("it plays", in: nil, timeout: 15) { engine.state.phase == .playing && engine.state.currentSec > 20 }
        XCTAssertLessThan(engine.state.currentSec, 30)
        XCTAssertEqual(switched, ["线路 l2", "线路 l3"])

        // None is left: it says so instead of going round again.
        let last = try XCTUnwrap(engine.videoView.playerLayer.player?.currentItem)
        NotificationCenter.default.post(name: AVPlayerItem.failedToPlayToEndTimeNotification, object: last)
        await waitFor("the error", in: nil) { engine.state.errorMessage != nil }
        XCTAssertEqual(asked().count, 4)
    }

    func testAPausedStreamIsLeftAloneAndARoutePickedDropsTheLine() async throws {
        let engine = try await playing(DouyinHarness())
        defer { engine.close() }
        engine.pause()
        try await Task.sleepCompat(seconds: 4)
        XCTAssertEqual(asked(), [""])

        engine.switchQuality(PlayOptionItem(id: "l2", label: "线路 l2", active: false))
        await waitFor("the line picked", in: nil) { self.asked() == ["", "l2"] }
        engine.switchRoute("auto")
        await waitFor("智能优选", in: nil) { self.asked() == ["", "l2", ""] }
        let body = try XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/play").last?.body)
        let sent = try XCTUnwrap(JSONSerialization.jsonObject(with: body) as? [String: Any])
        XCTAssertEqual(sent["routeId"] as? String, "auto")
        XCTAssertNotEqual(sent["wantQuality"] as? String, "线路 l2")
    }
}
