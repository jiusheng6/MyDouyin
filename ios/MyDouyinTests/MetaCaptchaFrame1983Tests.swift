import Network
import WebKit
import XCTest
@testable import MyDouyin

/// A site whose captcha frame starts at `/common/referer_frame.php`, as Instagram's does, and which sends that page to its
/// login page, which no frame may show.
private final class CaptchaSite: @unchecked Sendable {
    private let listener: NWListener
    private let queue = DispatchQueue(label: "CaptchaSite")
    private var connections: [NWConnection] = []

    /// The steps of Meta's `ControlledReferer` and `ControlledRefererIFrame`.
    private let page = """
    <body><script>
    const frame = document.body.appendChild(document.createElement('iframe'));
    frame.onload = () => {
        let path = '';
        try { path = frame.contentWindow.location.pathname } catch (e) { return }
        if (path !== '/common/referer_frame.php') return;
        const inner = frame.contentWindow.document;
        inner.body.innerHTML = '<form method="GET" id="theform" action="/captcha"></form>';
        inner.getElementById('theform').submit();
        frame.onload = () => { document.title = frame.contentDocument.body.textContent };
    };
    frame.src = '/common/referer_frame.php?cb=1';
    </script></body>
    """

    init() throws { listener = try NWListener(using: .tcp, on: .any) }

    func start() async -> UInt16 {
        await withCheckedContinuation { ready in
            listener.stateUpdateHandler = { [listener] state in
                if case .ready = state { ready.resume(returning: listener.port!.rawValue) }
            }
            listener.newConnectionHandler = { [self] connection in
                connections.append(connection)
                connection.start(queue: queue)
                connection.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [self] data, _, _, _ in
                    let path = String(decoding: data ?? Data(), as: UTF8.self).split(separator: " ").dropFirst().first ?? ""
                    var status = "200 OK", header = "", body = page
                    if path.hasPrefix("/common/") {
                        (status, header, body) = ("302 Found", "Location: /accounts/login/?next=x\r\n", "")
                    } else if path.hasPrefix("/accounts/") {
                        (header, body) = ("X-Frame-Options: DENY\r\n", "login")
                    } else if path.hasPrefix("/captcha") {
                        body = "the captcha"
                    }
                    let reply = "HTTP/1.1 \(status)\r\nContent-Type: text/html\r\n\(header)Connection: close\r\nContent-Length: \(body.utf8.count)\r\n\r\n\(body)"
                    connection.send(content: Data(reply.utf8), completion: .contentProcessed { _ in })
                }
            }
            listener.start(queue: queue)
        }
    }

    func stop() {
        queue.sync { connections.forEach { $0.cancel() } }
        listener.cancel()
    }
}

/// #1983: a captcha comes up although Instagram sends its first, blank page away.
@MainActor
final class MetaCaptchaFrame1983Tests: XCTestCase, WKNavigationDelegate {
    private let site = CoreWebLogin(url: "http://localhost/", domains: ["localhost"])

    /// What `WebLoginViewController`, which opens https pages alone, does with a frame.
    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard navigationAction.targetFrame?.isMainFrame == false, let url = navigationAction.request.url,
              MetaCaptchaFrame.isTurnedAway(to: url, on: site) else { return .allow }
        _ = try? await webView.evaluateJavaScript(MetaCaptchaFrame.blankInPlace)
        return .cancel
    }

    func testTheCaptchaComesUp() async throws {
        let server = try CaptchaSite()
        let port = await server.start()
        defer { server.stop() }
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        defer { window.isHidden = true }
        let web = WKWebView(frame: window.bounds)
        web.navigationDelegate = self
        window.addSubview(web)
        window.isHidden = false
        web.load(URLRequest(url: URL(string: "http://localhost:\(port)/")!))
        await waitFor("the captcha", in: window, timeout: 10) { web.title == "the captcha" }
    }

    func testOnlyTheSitesOwnLoginPageIsTurnedAway() {
        let site = CoreWebLogin(url: "https://www.instagram.com/accounts/login/", domains: ["instagram.com"])
        for (address, turnedAway) in [
            ("https://www.instagram.com/accounts/login/?next=x", true), ("https://www.instagram.com/common/referer_frame.php?cb=1", false),
            ("https://www.fbsbx.com/captcha/recaptcha/iframe/", false), ("https://evil.test/accounts/login/", false),
        ] {
            XCTAssertEqual(MetaCaptchaFrame.isTurnedAway(to: URL(string: address)!, on: site), turnedAway, address)
        }
    }
}
