import CoreImage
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

    /// As the core sends it from the plugin's manifest.
    private let spec = CoreWebLogin(
        url: "https://x.com/i/flow/login?redirect_after_login=%2F", domains: ["x.com", "twitter.com"],
        popupHosts: ["google.com", "googleusercontent.com", "gstatic.com", "apple.com", "icloud.com"],
        sessionCookies: ["auth_token"], requiredCookies: ["auth_token", "ct0"], nativeUserAgent: true
    )

    private func builtinWebLogins() throws -> [String: [CoreWebLogin]] {
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "contract_fixtures", withExtension: "json"))
        let all = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let data = try JSONSerialization.data(withJSONObject: XCTUnwrap(all["builtinWebLogins"]))
        return try JSONDecoder().decode([String: [CoreWebLogin]].self, from: data)
    }

    /// A plugin the app never heard of signs in on the page its manifest gives; the pages go with the core.
    func testLoginPagesComeFromTheCore() {
        let page = CoreWebLogin(url: "https://notes.example/login", domains: ["notes.example"])
        ModeRegistry.shared.update(plugins: [
            CoreModeInfo(id: "notes", capabilities: ["cookie_auth"], isPlugin: true, webLogins: [page]),
            CoreModeInfo(id: .bili, webLogins: [spec]),
        ]) { _ in nil }
        XCTAssertEqual(ModeRegistry.shared.webLogins(for: "notes"), [page])
        XCTAssertEqual(ModeRegistry.shared.webLogins(for: .bili), [spec])
        ModeRegistry.shared.reset()
        XCTAssertEqual(ModeRegistry.shared.webLogins(for: "notes"), [])
        XCTAssertEqual(ModeID.twitter.label, "推特")
    }

    /// Only a proxied page leaves the web views' common data, and only with a proxy it can use.
    func testProxiedPagesHaveTheirOwnWebsiteData() throws {
        guard #available(iOS 17.0, *) else { throw XCTSkip("needs iOS 17") }
        for raw in ["http://127.0.0.1:7890", "https://user:pw@proxy.example", "socks5://[::1]:1080", "socks5h://10.0.0.2:1081"] {
            XCTAssertNotNil(WebLoginViewController.proxyConfiguration(raw), raw)
            let data = WebLoginViewController.overseasData(proxy: raw)
            XCTAssertEqual(data.proxyConfigurations.count, 1, raw)
            XCTAssertFalse(data === WKWebsiteDataStore.default(), raw)
        }
        for raw in ["", "ftp://a:1", "http://a:99999", "nonsense"] {
            XCTAssertNil(WebLoginViewController.proxyConfiguration(raw), raw)
            XCTAssertTrue(WebLoginViewController.overseasData(proxy: raw) === WKWebsiteDataStore.default(), raw)
        }
        XCTAssertTrue(WKWebsiteDataStore.default().proxyConfigurations.isEmpty, "抖音 stays off the proxy")
    }

    func testTwitterSiteSpecOwnsXAndTwitterHostsOnly() {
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
        let customUA = WebLoginViewController.configure(cfg, for: spec, mode: .twitter)
        XCTAssertNil(customUA)
        XCTAssertEqual(cfg.applicationNameForUserAgent, WebLoginViewController.twitterSafariApplicationName)
        XCTAssertEqual(cfg.userContentController.userScripts.count, 1)
        let script = cfg.userContentController.userScripts[0]
        XCTAssertTrue(script.isForMainFrameOnly)
        XCTAssertTrue(script.source.contains("x.com"))
        XCTAssertTrue(script.source.contains("twitter.com"))
    }

    func testTwitterSiteSpecRequiresBothAuthTokenAndCt0() throws {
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

    /// #1509: 红果 and 抖音 send their code drawn, as a data: image; it was made into the text of another code.
    func testQRLoginShowsADrawnCodeAsItIs() throws {
        let drawn = UIGraphicsImageRenderer(size: CGSize(width: 37, height: 37)).image { UIColor.black.setFill(); $0.fill(CGRect(x: 0, y: 0, width: 9, height: 9)) }
        let png = try XCTUnwrap(drawn.pngData())
        let shown = try XCTUnwrap(QRLoginViewController.codeImage("data:image/png;base64," + png.base64EncodedString()))
        XCTAssertEqual(shown.cgImage?.width, drawn.cgImage?.width)

        let made = try XCTUnwrap(QRLoginViewController.codeImage("https://example.com/scan?id=1"))
        let detector = try XCTUnwrap(CIDetector(ofType: CIDetectorTypeQRCode, context: nil))
        let found = detector.features(in: try XCTUnwrap(CIImage(image: QRLoginViewController.paddedForSaving(made)))) as? [CIQRCodeFeature]
        XCTAssertEqual(found?.first?.messageString, "https://example.com/scan?id=1")
    }

    /// #1509: 人人视频 takes the token its page keeps, boxed or bare; MyLive signs in to 虎牙 and 斗鱼 apart.
    func testRenrenTokenAndLiveSites() async throws {
        let logins = try builtinWebLogins()
        XCTAssertEqual(logins["live"]?.map(\.domains), [["huya.com"], ["douyu.com"]])
        let js = try XCTUnwrap(logins["renren"]?.first?.tokenJs)
        let web = WKWebView(frame: .zero)
        web.loadHTMLString("<p>", baseURL: URL(string: "https://mh.yichengwlkj.com/"))
        while web.isLoading { try await Task.sleepCompat(milliseconds: 20) }
        for (stored, token) in [("", ""), ("abc", "abc"), (#"{"value":"Bearer abc","exp":1}"#, "abc"), ("{}", "")] {
            _ = try await web.callAsyncJavaScript("localStorage.setItem('token', v); return 1", arguments: ["v": stored], contentWorld: .page)
            let read = try await web.evaluateJavaScript(js) as? String
            XCTAssertEqual(read, token, stored)
        }
        _ = try await web.evaluateJavaScript("localStorage.removeItem('token')")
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
