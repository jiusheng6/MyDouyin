import UIKit
import WebKit

/// Judges whether a Douyin verification probe came back with a genuine non-verify answer,
/// matching Desktop `internal/app/web.go` (`verifyProbePassed`) and Android `VerifyProbe.kt` (#761, #1325).
enum DouyinVerifyProbe: Sendable {
    enum State: Equatable, Sendable {
        case pending
        case done(status: Int, verifyHeader: String, text: String)
    }

    static let readStateScript = "JSON.stringify(window.__mdVerifyProbe || null)"

    /// Starts one fetch of `probeURL` in the visible page; Douyin's scripts intercept it and mount
    /// the captcha modal if needed, leaving the settled result on `window.__mdVerifyProbe`.
    /// `headers` sign it where the page has no keys of its own, as internal/dy pageGuardJS does (#1520).
    static func startProbeScript(probeURL: String, headers: [String: String] = [:]) -> String {
        func literal(_ value: some Encodable) -> String { String(decoding: (try? JSONEncoder().encode(value)) ?? Data("null".utf8), as: UTF8.self) }
        return "(function(){ window.__mdVerifyProbe = {pending: true}; var headers = \(literal(headers));"
            + " try { if (JSON.parse(JSON.parse(localStorage.getItem('security-sdk/s_sdk_sign_data_key/web_protect')).data).ticket) headers = {}; } catch (e) {}"
            + " fetch(\(literal(probeURL)), {credentials: 'include', headers: headers}).then(async function(r){"
            + " window.__mdVerifyProbe = {status: r.status, verifyHeader: r.headers.get('x-vc-bdturing-parameters') || '', text: await r.text()}; },"
            + " function(){ window.__mdVerifyProbe = {status: 0, verifyHeader: '', text: ''}; }); })();"
    }

    /// Parses what `readStateScript` evaluated to (either a JSON object string or `"null"`).
    static func parseState(_ raw: String?) -> State? {
        guard let raw, !raw.isEmpty, raw != "null",
              let data = raw.data(using: .utf8),
              let dict = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] else {
            return nil
        }
        if let pending = dict["pending"] as? Bool, pending {
            return .pending
        }
        let status = (dict["status"] as? NSNumber)?.intValue ?? 0
        let header = dict["verifyHeader"] as? String ?? ""
        let text = dict["text"] as? String ?? ""
        return .done(status: status, verifyHeader: header, text: text)
    }

    /// HTTP 200, no `x-vc-bdturing-parameters`, and a JSON object with `status_code == 0`
    /// carrying neither `verify_data`, `verify_event` nor a `verify` nil/filter type.
    static func passed(status: Int, verifyHeader: String, body: String) -> Bool {
        let trimmedHeader = verifyHeader.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedBody = body.trimmingCharacters(in: .whitespacesAndNewlines)
        guard status == 200, trimmedHeader.isEmpty, !trimmedBody.isEmpty,
              let data = trimmedBody.data(using: .utf8),
              let root = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] else {
            return false
        }
        // TikTok's lists say statusCode, some with status_code beside it (#1748).
        let codes = [root["status_code"], root["statusCode"]].compactMap { $0 as? NSNumber }
        guard !codes.isEmpty, codes.allSatisfy({ CFGetTypeID($0) != CFBooleanGetTypeID() && $0.intValue == 0 }) else {
            return false
        }
        if isPresent(root["verify_data"]) || isPresent(root["verify_event"]) {
            return false
        }
        let nilChecks: [(String, String)] = [
            ("search_nil_info", "search_nil_type"),
            ("nil_info", "search_nil_type"),
            ("filter_detail", "filter_type"),
        ]
        for (objKey, fieldKey) in nilChecks {
            if let nested = root[objKey] as? [String: Any],
               let value = nested[fieldKey] as? String,
               value.range(of: "verify", options: .caseInsensitive) != nil {
                return false
            }
        }
        return true
    }

    private static func isPresent(_ value: Any?) -> Bool {
        guard let value, !(value is NSNull) else { return false }
        if let text = value as? String {
            return !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
        if let number = value as? NSNumber {
            if CFGetTypeID(number) == CFBooleanGetTypeID() {
                return number.boolValue
            }
            return number.doubleValue != 0
        }
        if let dict = value as? [String: Any] {
            return !dict.isEmpty
        }
        if let array = value as? [Any] {
            return !array.isEmpty
        }
        return true
    }
}

/// Has a finger on Douyin's captcha move only its slider: the page, larger than the phone, was panned along with it,
/// as on Android (`holdCaptchaStill`, #1507). The rule goes in every frame, the captcha being in one of its own; the
/// rest of the page still scrolls, and two fingers still zoom.
enum DouyinCaptcha {
    @MainActor
    static func holdStill(in configuration: WKWebViewConfiguration) {
        configuration.userContentController.addUserScript(
            WKUserScript(source: holdScript, injectionTime: .atDocumentEnd, forMainFrameOnly: false)
        )
    }

    private static let holdScript = "(function(){var s=document.createElement('style');"
        + "s.textContent=(location.pathname.indexOf('/verifycenter/captcha/')>=0?'html':"
        + "'#vc_captcha_wrapper,.captcha_verify_container,.vc-captcha-verify-container,#secsdk-captcha-drag-wrapper')"
        + "+'{touch-action:pinch-zoom!important}';document.documentElement.appendChild(s)})()"
}

/// Visible WKWebView sheet for passing a Douyin `VerifyChallenge` locally on iOS (#761, #1325).
/// Shares `WKWebsiteDataStore.default()` with `NativeReverseBridge`: once the held-back probe
/// succeeds, reloads the hidden bridge page, notifies `POST /api/v1/auth/{mode}/verified`,
/// dismisses, and runs `onPassed` to retry automatically.
@MainActor
final class DouyinVerifyViewController: UIViewController, WKNavigationDelegate, WKUIDelegate {
    private let mode: ModeID
    private let challenge: CoreVerifyChallenge
    private let store: AppStore
    private let onPassed: @MainActor () -> Void
    private let site: CoreWebLogin?

    private var webView: WKWebView!
    private let hintLabel = UILabel()
    private let progressView = UIProgressView(progressViewStyle: .bar)
    private var progressObservation: NSKeyValueObservation?
    private var pollTask: Task<Void, Never>?
    private var pageLoaded = false
    private var finishing = false

    init(
        mode: ModeID,
        challenge: CoreVerifyChallenge,
        store: AppStore,
        onPassed: @escaping @MainActor () -> Void
    ) {
        self.mode = mode
        self.challenge = challenge
        self.store = store
        self.onPassed = onPassed
        self.site = ModeRegistry.shared.webLogins(for: mode).first
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    /// Shows `challenge` over `presenter`, or the login that one without a captcha needs, then runs `onPassed` (#1704).
    static func present(
        _ challenge: CoreVerifyChallenge, mode: ModeID, store: AppStore,
        from presenter: UIViewController, onPassed: @escaping @MainActor () -> Void
    ) {
        let page: UIViewController
        if challenge.unsigned, let site = ModeRegistry.shared.webLogins(for: mode).first {
            page = WebLoginViewController(mode: mode, site: site, store: store, onReplaced: onPassed)
        } else {
            page = DouyinVerifyViewController(mode: mode, challenge: challenge, store: store, onPassed: onPassed)
        }
        let nav = UINavigationController(rootViewController: page)
        nav.modalPresentationStyle = .fullScreen
        presenter.present(nav, animated: true)
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        overrideUserInterfaceStyle = store.settings.appearance.resolvedInterfaceStyle
        title = "完成\(mode.label)验证"
        view.backgroundColor = Theme.canvas

        navigationItem.leftBarButtonItem = UIBarButtonItem(
            title: "关闭",
            style: .plain,
            target: self,
            action: #selector(didTapClose)
        )
        navigationItem.rightBarButtonItem = UIBarButtonItem(
            title: "已完成",
            style: .done,
            target: self,
            action: #selector(didTapManualComplete)
        )

        hintLabel.text = "按页面里的提示完成验证，通过后会自动关闭并重新加载。"
        hintLabel.font = .systemFont(ofSize: 13, weight: .regular)
        hintLabel.textColor = Theme.textSecondary
        hintLabel.numberOfLines = 0
        hintLabel.translatesAutoresizingMaskIntoConstraints = false

        let hintContainer = UIView()
        hintContainer.backgroundColor = Theme.surface
        hintContainer.translatesAutoresizingMaskIntoConstraints = false
        hintContainer.addSubview(hintLabel)

        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .default()
        configuration.defaultWebpagePreferences.allowsContentJavaScript = true
        configuration.allowsInlineMediaPlayback = true
        DouyinCaptcha.holdStill(in: configuration)

        webView = WKWebView(frame: .zero, configuration: configuration)
        webView.customUserAgent = NativeReverseBridge.desktopUserAgent
        webView.navigationDelegate = self
        webView.uiDelegate = self
        webView.translatesAutoresizingMaskIntoConstraints = false

        progressView.translatesAutoresizingMaskIntoConstraints = false

        view.addSubview(hintContainer)
        view.addSubview(webView)
        view.addSubview(progressView)

        NSLayoutConstraint.activate([
            hintContainer.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
            hintContainer.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            hintContainer.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            hintLabel.topAnchor.constraint(equalTo: hintContainer.topAnchor, constant: 8),
            hintLabel.leadingAnchor.constraint(equalTo: hintContainer.leadingAnchor, constant: 16),
            hintLabel.trailingAnchor.constraint(equalTo: hintContainer.trailingAnchor, constant: -16),
            hintLabel.bottomAnchor.constraint(equalTo: hintContainer.bottomAnchor, constant: -8),

            progressView.topAnchor.constraint(equalTo: hintContainer.bottomAnchor),
            progressView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            progressView.trailingAnchor.constraint(equalTo: view.trailingAnchor),

            webView.topAnchor.constraint(equalTo: hintContainer.bottomAnchor),
            webView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            webView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            webView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])

        progressObservation = webView.observe(\.estimatedProgress) { [weak self] _, _ in
            Task { @MainActor in
                guard let self else { return }
                let progress = Float(self.webView.estimatedProgress)
                self.progressView.setProgress(progress, animated: true)
                self.progressView.isHidden = progress >= 1
            }
        }

        if let url = URL(string: challenge.pageUrl), !challenge.pageUrl.isEmpty {
            webView.load(URLRequest(url: url))
        } else {
            hintLabel.text = "验证页地址无效，请关闭后重试。"
        }
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        if isBeingDismissed || navigationController?.isBeingDismissed == true {
            pollTask?.cancel()
            pollTask = nil
            webView?.stopLoading()
        }
    }

    @objc private func didTapClose() {
        pollTask?.cancel()
        pollTask = nil
        dismiss(animated: true)
    }

    @objc private func didTapManualComplete() {
        guard !finishing else { return }
        if challenge.probeUrl.isEmpty {
            finishVerified()
            return
        }
        Task { [weak self] in
            guard let self else { return }
            let script = DouyinVerifyProbe.startProbeScript(probeURL: self.challenge.probeUrl, headers: self.challenge.probeHeaders)
            _ = try? await self.webView.evaluateJavaScript(script)
            try? await Task.sleepCompat(milliseconds: 800)
            guard !Task.isCancelled, !self.finishing else { return }
            if let raw = (try? await self.webView.evaluateJavaScript(DouyinVerifyProbe.readStateScript)) as? String,
               case .done(let status, let header, let text) = DouyinVerifyProbe.parseState(raw),
               DouyinVerifyProbe.passed(status: status, verifyHeader: header, body: text) {
                self.finishVerified()
            } else {
                ToastPresenter.show("尚未检测到验证通过，请先完成页面里的验证", in: self)
            }
        }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        pageLoaded = true
        startProbeLoopIfNeeded()
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
        let ns = error as NSError
        if ns.domain == NSURLErrorDomain, ns.code == NSURLErrorCancelled { return }
        hintLabel.text = "验证页打不开，请关闭后重试。"
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
        let ns = error as NSError
        if ns.domain == NSURLErrorDomain, ns.code == NSURLErrorCancelled { return }
        hintLabel.text = "验证页打不开，请关闭后重试。"
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let url = navigationAction.request.url, let scheme = url.scheme?.lowercased() else { return .cancel }
        if scheme == "about" { return .allow }
        guard scheme == "https" else { return .cancel }
        let mainFrame = navigationAction.targetFrame?.isMainFrame ?? true
        if !mainFrame { return .allow }
        let safeOrigin = (url.port == nil || url.port == 443) && url.user == nil && url.password == nil
        guard safeOrigin else { return .cancel }
        if let site {
            return site.allowsNavigation(host: url.host ?? "") ? .allow : .cancel
        }
        return .allow
    }

    private func startProbeLoopIfNeeded() {
        guard pageLoaded, !challenge.probeUrl.isEmpty, pollTask == nil, !finishing else { return }
        let startScript = DouyinVerifyProbe.startProbeScript(probeURL: challenge.probeUrl, headers: challenge.probeHeaders)
        pollTask = Task { [weak self] in
            var unsigned = 0 // answers in a row that no verification would change
            while !Task.isCancelled {
                guard let self, !self.finishing else { return }
                let raw = (try? await self.webView.evaluateJavaScript(DouyinVerifyProbe.readStateScript)) as? String
                switch DouyinVerifyProbe.parseState(raw) {
                case nil:
                    _ = try? await self.webView.evaluateJavaScript(startScript)
                case .pending:
                    break
                case .done(let status, let header, let text):
                    if DouyinVerifyProbe.passed(status: status, verifyHeader: header, body: text) {
                        self.finishVerified()
                        return
                    }
                    unsigned = status == 200 && header.isEmpty && text.isEmpty ? unsigned + 1 : 0
                    if unsigned == 3, self.mode == .douyin { self.offerSignIn() }
                    try? await Task.sleepCompat(milliseconds: 2_000)
                    guard !Task.isCancelled, !self.finishing else { return }
                    _ = try? await self.webView.evaluateJavaScript(startScript)
                }
                try? await Task.sleepCompat(milliseconds: 1_000)
            }
        }
    }

    /// Douyin answers this login with nothing and asks no verification either, as one synced from a computer (#1520).
    private func offerSignIn() {
        hintLabel.text = "这个抖音登录没有本机的签名（多半是从电脑同步来的），抖音不返回内容。请点「本机重新登录」，登录后会自动重新加载。"
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: "本机重新登录", primaryAction: UIAction { [weak self] _ in
            guard let self, let site = self.site else { return }
            self.pollTask?.cancel()
            let login = WebLoginViewController(mode: self.mode, site: site, store: self.store, onReplaced: self.onPassed)
            self.navigationController?.setViewControllers([login], animated: true)
        })
    }

    private func finishVerified() {
        guard !finishing else { return }
        finishing = true
        pollTask?.cancel()
        pollTask = nil
        hintLabel.text = "验证已通过，正在重新加载…"
        navigationItem.rightBarButtonItem?.isEnabled = false
        let mode = self.mode
        let onPassed = self.onPassed
        Task { [weak self] in
            guard let self else { return }
            try? await self.store.markVerified(mode)
            self.dismiss(animated: true) {
                onPassed()
            }
        }
    }
}
