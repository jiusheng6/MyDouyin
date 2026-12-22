import Foundation
import WebKit
import XCTest
@testable import MyDouyin

@MainActor
final class TwitterWebLoginTests: XCTestCase {
    override func tearDown() {
        ModeRegistry.shared.reset()
        super.tearDown()
    }

    func testTwitterSiteSpecAndFallbackLabel() throws {
        ModeRegistry.shared.reset()
        XCTAssertEqual(ModeID.twitter.label, "推特")

        let spec = try XCTUnwrap(WebLoginSiteSpec.forMode(.twitter))
        XCTAssertEqual(spec.domain, "x.com")
        XCTAssertEqual(spec.extraDomains, ["twitter.com"])
        XCTAssertEqual(spec.loginURL, URL(string: "https://x.com/i/flow/login?redirect_after_login=%2F"))
        XCTAssertEqual(spec.sessionCookies, ["auth_token"])
        XCTAssertEqual(spec.requiredCookies, ["auth_token", "ct0"])
    }

    func testTwitterSiteSpecOwnsXAndTwitterHostsOnly() throws {
        let spec = try XCTUnwrap(WebLoginSiteSpec.forMode(.twitter))
        XCTAssertTrue(spec.owns(host: "x.com"))
        XCTAssertTrue(spec.owns(host: "api.x.com"))
        XCTAssertTrue(spec.owns(host: "mobile.x.com"))
        XCTAssertTrue(spec.owns(host: "X.COM"))
        XCTAssertTrue(spec.owns(host: "twitter.com"))
        XCTAssertTrue(spec.owns(host: "abs.twitter.com"))

        XCTAssertFalse(spec.owns(host: "fakex.com"))
        XCTAssertFalse(spec.owns(host: "x.com.evil.test"))
        XCTAssertFalse(spec.owns(host: "faketwitter.com"))
        XCTAssertFalse(spec.owns(host: "twitter.com.evil.test"))
        XCTAssertFalse(spec.owns(host: "accounts.google.com"))
        XCTAssertFalse(spec.owns(host: ""))

        // OAuth providers are permitted for navigation/popups without owning site cookies.
        XCTAssertTrue(spec.allowsNavigation(host: "x.com"))
        XCTAssertTrue(spec.allowsNavigation(host: "accounts.google.com"))
        XCTAssertTrue(spec.allowsNavigation(host: "lh3.googleusercontent.com"))
        XCTAssertTrue(spec.allowsNavigation(host: "ssl.gstatic.com"))
        XCTAssertTrue(spec.allowsNavigation(host: "appleid.apple.com"))
        XCTAssertTrue(spec.allowsNavigation(host: "idmsa.apple.com"))
        XCTAssertTrue(spec.allowsNavigation(host: "www.icloud.com"))
        XCTAssertFalse(spec.allowsNavigation(host: "evil.example.com"))
    }

    func testTwitterWebViewUsesMobileSafariUAAndMainFrameOnlyStub() {
        let cfg = WKWebViewConfiguration()
        let customUA = WebLoginViewController.configure(cfg, for: .twitter)
        XCTAssertNil(customUA)
        XCTAssertEqual(cfg.applicationNameForUserAgent, WebLoginViewController.twitterSafariApplicationName)
        XCTAssertEqual(cfg.userContentController.userScripts.count, 1)
        let script = cfg.userContentController.userScripts[0]
        XCTAssertTrue(script.isForMainFrameOnly)
        XCTAssertTrue(script.source.contains("x.com"))
        XCTAssertTrue(script.source.contains("twitter.com"))
    }

    func testTwitterSiteSpecRequiresBothAuthTokenAndCt0() throws {
        let spec = try XCTUnwrap(WebLoginSiteSpec.forMode(.twitter))
        func cookie(_ name: String, _ value: String, domain: String = ".x.com") throws -> HTTPCookie {
            try XCTUnwrap(HTTPCookie(properties: [
                .name: name,
                .value: value,
                .domain: domain,
                .path: "/",
                .secure: "TRUE",
            ]))
        }

        // Guest ct0 before login is not enough.
        XCTAssertFalse(spec.hasRequiredCookies([try cookie("ct0", "guest_csrf"), try cookie("gt", "12345")]))
        // auth_token without ct0 is not enough.
        XCTAssertFalse(spec.hasRequiredCookies([try cookie("auth_token", "tok123")]))
        // Off-site cookies do not satisfy requiredCookies.
        XCTAssertFalse(spec.hasRequiredCookies([
            try cookie("auth_token", "tok123", domain: ".fakex.com"),
            try cookie("ct0", "csrf456", domain: ".x.com"),
        ]))
        // Both auth_token and ct0 present on owned domains satisfy the requirement.
        XCTAssertTrue(spec.hasRequiredCookies([
            try cookie("auth_token", "tok123", domain: ".x.com"),
            try cookie("ct0", "csrf456", domain: ".x.com"),
            try cookie("twid", "u%3D1", domain: ".twitter.com"),
        ]))
    }

    func testParseCookiesSupportsHeaderJsonAndNetscapeCookiesTxt() {
        let headerCookies = AuthLoginFlow.parseCookies("Cookie: auth_token=tok123; ct0=csrf456; twid=u%3D1", domain: "x.com")
        XCTAssertEqual(headerCookies.map(\.name), ["auth_token", "ct0", "twid"])
        XCTAssertEqual(headerCookies.map(\.value), ["tok123", "csrf456", "u%3D1"])
        XCTAssertTrue(headerCookies.allSatisfy { $0.domain == ".x.com" })

        let json = """
        [
          {"name":"auth_token","value":"tok123","domain":".x.com","path":"/","secure":true,"httpOnly":true},
          {"name":"ct0","value":"csrf456","domain":".x.com","path":"/","secure":true,"httpOnly":false}
        ]
        """
        let jsonCookies = AuthLoginFlow.parseCookies(json, domain: "x.com")
        XCTAssertEqual(jsonCookies.count, 2)
        XCTAssertEqual(jsonCookies[0].name, "auth_token")
        XCTAssertTrue(jsonCookies[0].httpOnly)
        XCTAssertEqual(jsonCookies[1].name, "ct0")
        XCTAssertFalse(jsonCookies[1].httpOnly)

        let now: Int64 = 1_750_000_000
        let netscape = """
        # Netscape HTTP Cookie File
        # https://curl.se/docs/http-cookies.html

        #HttpOnly_.x.com\tTRUE\t/\tTRUE\t1893456000\tauth_token\ttok123
        .x.com\tTRUE\t/\tTRUE\t1893456000\tct0\tcsrf456
        .twitter.com\tTRUE\t/\tFALSE\t0\ttwid\tu%3D42
        .x.com\tTRUE\t/\tTRUE\t1700000000\texpired_cookie\tstale
        """
        let txtCookies = AuthLoginFlow.parseCookies(netscape, domain: "x.com", now: now)
        XCTAssertEqual(txtCookies.count, 3)

        XCTAssertEqual(txtCookies[0].name, "auth_token")
        XCTAssertEqual(txtCookies[0].value, "tok123")
        XCTAssertEqual(txtCookies[0].domain, ".x.com")
        XCTAssertEqual(txtCookies[0].path, "/")
        XCTAssertEqual(txtCookies[0].expires, 1_893_456_000)
        XCTAssertTrue(txtCookies[0].secure)
        XCTAssertTrue(txtCookies[0].httpOnly)

        XCTAssertEqual(txtCookies[1].name, "ct0")
        XCTAssertEqual(txtCookies[1].value, "csrf456")
        XCTAssertEqual(txtCookies[1].domain, ".x.com")
        XCTAssertTrue(txtCookies[1].secure)
        XCTAssertFalse(txtCookies[1].httpOnly)

        XCTAssertEqual(txtCookies[2].name, "twid")
        XCTAssertEqual(txtCookies[2].value, "u%3D42")
        XCTAssertEqual(txtCookies[2].domain, ".twitter.com")
        XCTAssertEqual(txtCookies[2].expires, 0)
        XCTAssertFalse(txtCookies[2].secure)
        XCTAssertFalse(txtCookies[2].httpOnly)

        // All-expired cookies.txt must not fall through to Cookie header parsing.
        let allExpired = "#HttpOnly_.x.com\tTRUE\t/\tTRUE\t1700000000\tauth_token\tabc=def\n"
        XCTAssertTrue(AuthLoginFlow.parseCookies(allExpired, domain: "x.com", now: now).isEmpty)
    }
}
