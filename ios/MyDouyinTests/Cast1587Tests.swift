import UIKit
import XCTest
@testable import MyDouyin

/// 投屏 over the core's DLNA routes (#1587).
@MainActor
final class Cast1587Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        UIApplication.shared.isIdleTimerDisabled = false
        MockURLProtocol.reset()
    }

    func testWireMatchesTheCore() throws {
        let tv = CoreCastDevice(id: "uuid:tv", name: "客厅电视")
        let status = try decode(CoreCastStatus.self, "castStatus")
        XCTAssertEqual(status, CoreCastStatus(devices: [tv], casting: CoreCastSession(device: tv, title: "片名 · 第1集")))
        XCTAssertEqual(try decode(CoreCastRequest.self, "castRequest"), CoreCastRequest(sessionId: "sess-1", deviceId: "uuid:tv", title: "片名 · 第1集"))
    }

    func testTheSheetSendsWhatPlaysAndStops() async throws {
        let harness = try DouyinHarness()
        let idle = #"{"devices":[{"id":"uuid:tv","name":"客厅电视"}],"casting":null}"#
        MockURLProtocol.route("/api/v1/cast/devices", 200, Data(idle.utf8))
        MockURLProtocol.route("/api/v1/cast", 200, Data(#"{"device":{"id":"uuid:tv","name":"客厅电视"},"title":"片名 · 第2集"}"#.utf8))
        let wire = try CoreJSON.decoder().decode(CorePlaySession.self, from: Data(#"""
        {"sessionId":"s1","source":"douyin","id":"v","title":"片名","streamUrl":"http://127.0.0.1/v.m3u8","streamType":"hls",
         "episodes":[{"index":0,"id":"1","title":"第1集"},{"index":1,"id":"2","title":"第2集"}],"currentEpisodeIndex":1,"danmaku":{},"actions":{}}
        """#.utf8))
        let session = harness.repository.playSession(wire)
        var paused = false
        let sheet = CastSheetController(store: harness.store, session: session) { paused = true }
        window = harness.show(sheet)

        await waitFor("the television", in: window) { harness.store.cast.devices.count == 1 && self.window?.shows("客厅电视") == true }
        sheet.tableView(sheet.tableView, didSelectRowAt: IndexPath(row: 0, section: 0))
        await waitFor("the cast", in: window) { self.window?.shows("正在投屏到「客厅电视」") == true }
        XCTAssertTrue(paused)
        XCTAssertTrue(UIApplication.shared.isIdleTimerDisabled, "a locked phone would cut the television off")
        let sent = try CoreJSON.decoder().decode(CoreCastRequest.self, from: XCTUnwrap(MockURLProtocol.captured(path: "/api/v1/cast").last).body)
        XCTAssertEqual(sent.sessionId, "s1")
        XCTAssertEqual(sent.deviceId, "uuid:tv")
        XCTAssertTrue(sent.title.hasSuffix("第2集"))

        sheet.tableView(sheet.tableView, didSelectRowAt: IndexPath(row: 1, section: 0))
        await waitFor("the stop", in: window) { harness.store.cast.casting == nil }
        XCTAssertEqual(MockURLProtocol.captured(path: "/api/v1/cast").last?.request.httpMethod, "DELETE")
        XCTAssertFalse(UIApplication.shared.isIdleTimerDisabled)
    }

    private func decode<T: Decodable>(_ type: T.Type, _ key: String) throws -> T {
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "contract_fixtures", withExtension: "json"))
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        return try CoreJSON.decoder().decode(type, from: JSONSerialization.data(withJSONObject: XCTUnwrap(root[key])))
    }
}
