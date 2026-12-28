import UIKit

/// 投屏 (#1587): the televisions the core finds on the LAN, and the one it is sending to. It lives as
/// long as the app, as the television plays on after the player is left.
@MainActor
final class CastStore {
    private(set) var devices: [CoreCastDevice] = []
    private(set) var casting: CoreCastSession? {
        // The television reads the stream through this app, which iOS stops once the screen locks.
        didSet { UIApplication.shared.isIdleTimerDisabled = casting != nil }
    }

    func scan(_ client: CoreClient) async throws {
        let status = try await client.castDevices()
        devices = status.devices
        casting = status.casting
    }

    func send(_ session: PlaySessionData, to device: CoreCastDevice, _ client: CoreClient) async throws {
        casting = try await client.cast(CoreCastRequest(
            sessionId: session.sessionId, deviceId: device.id, title: Self.title(of: session)
        ))
    }

    func stop(_ client: CoreClient) async throws {
        try await client.stopCast()
        casting = nil
    }

    static func title(of session: PlaySessionData) -> String {
        guard session.episodes.count > 1,
              let episode = session.episodes.first(where: { $0.index == session.currentEpisodeIndex })?.title,
              !episode.isEmpty, episode != session.card.title else { return session.card.title }
        return "\(session.card.title) · \(episode)"
    }
}

@MainActor
final class CastSheetController: UITableViewController {
    private enum Section { case casting, devices }

    private let store: AppStore
    private let session: PlaySessionData
    /// Runs once a television took the stream, for the player to pause.
    private let onStarted: () -> Void
    private var isScanning = false
    private var connecting: CoreCastDevice?

    private var sections: [Section] { store.cast.casting == nil ? [.devices] : [.casting, .devices] }

    init(store: AppStore, session: PlaySessionData, onStarted: @escaping () -> Void) {
        self.store = store
        self.session = session
        self.onStarted = onStarted
        super.init(style: .insetGrouped)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    static func present(store: AppStore, session: PlaySessionData?, from presenter: UIViewController, onStarted: @escaping () -> Void) {
        guard let session else {
            ToastPresenter.show("视频还没有打开，请稍后再投屏", in: presenter)
            return
        }
        let nav = UINavigationController(rootViewController: CastSheetController(store: store, session: session, onStarted: onStarted))
        if let sheet = nav.sheetPresentationController {
            sheet.applyCompatCustomDetent(identifier: "castSheet", fraction: 0.55)
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = Theme.Radius.sheet
        }
        presenter.present(nav, animated: true)
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        title = "投屏到电视"
        tableView.backgroundColor = Theme.canvas
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "cell")
        navigationItem.leftBarButtonItem = UIBarButtonItem(title: "关闭", primaryAction: UIAction { [weak self] _ in
            self?.dismiss(animated: true)
        })
        scan()
    }

    private func refresh() {
        navigationItem.rightBarButtonItem = UIBarButtonItem(title: isScanning ? "扫描中…" : "重新扫描", primaryAction: UIAction { [weak self] _ in
            self?.scan()
        })
        navigationItem.rightBarButtonItem?.isEnabled = !isScanning
        tableView.reloadData()
    }

    private func scan() {
        isScanning = true
        refresh()
        Task { [weak self, store] in
            do {
                try await store.cast.scan(store.client())
            } catch {
                ToastPresenter.show(error.localizedDescription, in: self)
            }
            self?.isScanning = false
            self?.refresh()
        }
    }

    private func send(to device: CoreCastDevice) {
        connecting = device
        refresh()
        Task { [weak self, store, session, onStarted] in
            do {
                try await store.cast.send(session, to: device, store.client())
                onStarted()
                ToastPresenter.show("已投屏到「\(device.name)」", in: self)
            } catch {
                ToastPresenter.show("投屏失败：\(error.localizedDescription)", in: self)
            }
            self?.connecting = nil
            self?.refresh()
        }
    }

    private func stop() {
        Task { [weak self, store] in
            do {
                try await store.cast.stop(store.client())
                ToastPresenter.show("已停止投屏", in: self)
            } catch {
                ToastPresenter.show("停止投屏失败：\(error.localizedDescription)", in: self)
            }
            self?.refresh()
        }
    }

    // MARK: - Table

    override func numberOfSections(in tableView: UITableView) -> Int { sections.count }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int {
        sections[section] == .casting ? 2 : store.cast.devices.count
    }

    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        guard sections[section] == .devices else { return nil }
        if !store.cast.devices.isEmpty {
            return "投屏期间请让 MyDouyin 留在前台，切到后台或锁屏会中断；切换视频后再点一次电视即可换片。"
        }
        return isScanning
            ? "正在搜索局域网里的电视…"
            : "没有发现可投屏的设备，请确认电视已开启投屏（DLNA），和手机连着同一个 Wi-Fi，并在系统设置里允许 MyDouyin 访问本地网络。"
    }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "cell", for: indexPath)
        var config = cell.defaultContentConfiguration()
        config.textProperties.color = Theme.textPrimary
        config.secondaryTextProperties.color = Theme.textSecondary
        cell.accessoryView = nil
        switch (sections[indexPath.section], indexPath.row) {
        case (.casting, 0):
            config.text = "正在投屏到「\(store.cast.casting?.device.name ?? "")」"
            config.secondaryText = store.cast.casting?.title
        case (.casting, _):
            config.text = "停止投屏"
            config.textProperties.color = Theme.danger
        case (.devices, let row):
            let device = store.cast.devices[row]
            config.text = device.name
            config.image = UIImage(systemName: "tv")
            if connecting?.id == device.id {
                let spinner = UIActivityIndicatorView(style: .medium)
                spinner.startAnimating()
                cell.accessoryView = spinner
            }
        }
        cell.contentConfiguration = config
        applyNativeSettingsCellChrome(cell, selectable: indexPath != IndexPath(row: 0, section: 0) || sections[0] == .devices)
        return cell
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        switch (sections[indexPath.section], indexPath.row) {
        case (.casting, 0): break
        case (.casting, _): stop()
        case (.devices, let row):
            if connecting == nil { send(to: store.cast.devices[row]) }
        }
    }
}
