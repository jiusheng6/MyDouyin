import UIKit
import XCTest
@testable import MyDouyin

/// A 抖音 author's page: the @某人 of the bio open their pages (#1977), and what the account shows of itself (#1979).
@MainActor
final class CreatorBioAndTags1977Tests: XCTestCase {
    private var window: UIWindow?

    override func tearDown() async throws {
        window?.isHidden = true
        window = nil
        MockURLProtocol.reset()
    }

    private final class Tap: UITapGestureRecognizer {
        var point = CGPoint.zero
        override func location(in view: UIView?) -> CGPoint { point }
    }

    private func tap(_ bio: CommentBodyLabel, at point: CGPoint) {
        var cell = bio.superview
        while let view = cell, !(view is UICollectionViewCell) { cell = view.superview }
        let tap = Tap()
        tap.point = point
        cell?.perform(Selector(("handleTapBio:")), with: tap)
    }

    /// The page of the author of the core's own `creatorHero` fixture.
    private func open() async throws -> (nav: UINavigationController, page: CreatorProfileViewController) {
        let harness = try DouyinHarness()
        let url = try XCTUnwrap(Bundle(for: CoreContractTests.self).url(forResource: "contract_fixtures", withExtension: "json"))
        let fixtures = try JSONDecoder().decode([String: JSONValue].self, from: Data(contentsOf: url))
        let hero = String(decoding: try CoreJSON.encoder().encode(try XCTUnwrap(fixtures["creatorHero"])), as: UTF8.self)
        MockURLProtocol.route("/api/v1/modes/douyin/feed", 200, Data(#"{"hero":\#(hero),"items":[{"source":"douyin","id":"p1","title":"作品","aspect":"9:16"}]}"#.utf8))
        let page = CreatorProfileViewController(authorId: "sec-u1", initialName: "林", source: .douyin, store: harness.store, router: harness.router)
        let nav = UINavigationController(rootViewController: page)
        window = harness.show(nav)
        await waitFor("the bio", in: window) { page.view.shows("恩师@小臭鱼香rose（恩师SHUE） 加油") }
        return (nav, page)
    }

    func testAnAccountNamedInTheBioOpens() async throws {
        let (nav, page) = try await open()
        let bio = try XCTUnwrap(page.view.shown(CommentBodyLabel.self).first)
        let line = stride(from: 1, to: bio.bounds.width, by: 3).map { CGPoint(x: $0, y: 8) }
        let onName = line.filter { bio.link(at: $0) != nil }
        XCTAssertGreaterThan(onName.count, 20, "the whole name is to be tapped")
        XCTAssertNil(bio.link(at: line[0]), "the words before it are not")

        tap(bio, at: line[0])
        XCTAssertTrue(nav.topViewController === page)
        tap(bio, at: onName[onName.count / 2])
        await waitFor("the other's page", in: window) { nav.topViewController !== page }
        await waitFor("the other's works asked for", in: window) {
            MockURLProtocol.captured(path: "/api/v1/modes/douyin/feed").contains { $0.request.url?.query?.contains("sec-m1") == true }
        }
    }

    func testWhatTheAccountShowsWrapsInsideThePage() async throws {
        let (_, page) = try await open()
        let wanted = ["IP：河南", "女·20岁", "河南·郑州", "郑州大学", "认证：舞蹈博主"]
        window?.layoutIfNeeded()
        let tags = page.view.shown(UILabel.self).filter { wanted.contains($0.text ?? "") }
        XCTAssertEqual(tags.compactMap(\.text), wanted)
        let frames = tags.map { $0.convert($0.bounds, to: page.view) }
        XCTAssertTrue(frames.allSatisfy { $0.minX >= 16 && $0.maxX <= 374 }, "\(frames)")
        let follow = try XCTUnwrap(page.view.button(titled: "+ 关注"))
        XCTAssertLessThan(frames.map(\.maxY).max() ?? 0, follow.convert(follow.bounds, to: page.view).minY)
        for (i, frame) in frames.enumerated() {
            XCTAssertFalse(frames.dropFirst(i + 1).contains { $0.intersects(frame) })
        }
    }
}
