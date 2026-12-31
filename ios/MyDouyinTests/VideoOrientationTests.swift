import XCTest
@testable import MyDouyin

final class VideoOrientationTests: XCTestCase {
    func testQuarterTurnsSwapDimensions() {
        XCTAssertTrue(VideoRotation.clockwise90.swapsDimensions)
        XCTAssertTrue(VideoRotation.counterclockwise90.swapsDimensions)
        XCTAssertFalse(VideoRotation.normal.swapsDimensions)
        XCTAssertFalse(VideoRotation.rotate180.swapsDimensions)
        XCTAssertEqual(VideoRotation.clockwise90.radians, .pi / 2)
        XCTAssertEqual(VideoRotation.counterclockwise90.radians, -.pi / 2)
        XCTAssertEqual(VideoRotation.rotate180.radians, .pi)
    }

    func testMirrorFlipsOnlyTheChosenAxis() {
        XCTAssertEqual(VideoMirror.none.scaleX, 1)
        XCTAssertEqual(VideoMirror.none.scaleY, 1)
        XCTAssertEqual(VideoMirror.horizontal.scaleX, -1)
        XCTAssertEqual(VideoMirror.horizontal.scaleY, 1)
        XCTAssertEqual(VideoMirror.vertical.scaleX, 1)
        XCTAssertEqual(VideoMirror.vertical.scaleY, -1)
    }

    func testMenuTitleMarksActiveOrientation() {
        XCTAssertEqual(VideoOrientation.default.menuTitle, "画面方向")
        XCTAssertEqual(VideoOrientation(rotation: .clockwise90).menuTitle, "画面方向 · 顺时针旋转 90°")
        XCTAssertEqual(VideoOrientation(mirror: .horizontal).menuTitle, "画面方向 · 水平镜像")
    }

    /// Where the corners of the picture, top left first and then clockwise, show in the view's superview.
    @MainActor private func corners(of view: PlayerVideoView) -> [CGPoint] {
        let layer = view.playerLayer, b = layer.bounds
        return [CGPoint(x: b.minX, y: b.minY), CGPoint(x: b.maxX, y: b.minY), CGPoint(x: b.maxX, y: b.maxY), CGPoint(x: b.minX, y: b.maxY)]
            .map { layer.convert($0, to: view.superview!.layer) }
            .map { CGPoint(x: $0.x.rounded(), y: $0.y.rounded()) }
    }

    @MainActor func testTurnedPictureFillsTheViewWhichStaysPut() {
        let host = UIView(frame: CGRect(x: 0, y: 0, width: 400, height: 400))
        let view = PlayerVideoView()
        host.addSubview(view)
        let frame = CGRect(x: 30, y: 40, width: 300, height: 100)
        view.frame = frame
        let tl = CGPoint(x: 30, y: 40), tr = CGPoint(x: 330, y: 40), br = CGPoint(x: 330, y: 140), bl = CGPoint(x: 30, y: 140)
        // Mirroring follows the screen, as on the desktop: a turned picture still flips side to side as it shows.
        let cases: [(VideoOrientation, [CGPoint])] = [
            (.default, [tl, tr, br, bl]),
            (VideoOrientation(rotation: .clockwise90), [tr, br, bl, tl]),
            (VideoOrientation(rotation: .rotate180), [br, bl, tl, tr]),
            (VideoOrientation(rotation: .counterclockwise90), [bl, tl, tr, br]),
            (VideoOrientation(mirror: .horizontal), [tr, tl, bl, br]),
            (VideoOrientation(mirror: .vertical), [bl, br, tr, tl]),
            (VideoOrientation(rotation: .clockwise90, mirror: .horizontal), [tl, bl, br, tr]),
            (VideoOrientation(rotation: .clockwise90, mirror: .vertical), [br, tr, tl, bl]),
        ]
        for (orientation, want) in cases {
            view.orientation = orientation
            for _ in 0..<3 { // laid out again and again, it stays as it is
                view.setNeedsLayout()
                host.layoutIfNeeded()
                XCTAssertEqual(view.frame, frame, "\(orientation)")
                XCTAssertEqual(corners(of: view), want, "\(orientation)")
            }
        }
    }

    /// 画面方向 picked in a player's menu turns the pictures already on screen.
    @MainActor func testPickingAnOrientationTurnsTheOpenPlayer() {
        let store = AppStore.shared
        let before = store.videoOrientation
        defer { (store.settings.videoRotation, store.settings.videoMirror) = (before.rotation, before.mirror) }
        (store.settings.videoRotation, store.settings.videoMirror) = (.normal, .none)
        let view = PlayerVideoView()
        store.settings.videoRotation = .clockwise90
        store.settings.videoMirror = .vertical
        XCTAssertEqual(view.orientation, VideoOrientation(rotation: .clockwise90, mirror: .vertical))
        XCTAssertEqual(PlayerVideoView().orientation, view.orientation)
    }
}
