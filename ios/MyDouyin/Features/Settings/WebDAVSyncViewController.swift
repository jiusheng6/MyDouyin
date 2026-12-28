import UIKit

/// 坚果云 / WebDAV 自动同步: the folder devices share, the passphrase that seals what goes there, the
/// switch, and how the last sync went. Computers, phones and TVs fill in the same.
@MainActor
final class WebDAVSyncViewController: UIViewController {
    private static let jianguoyunURL = "https://dav.jianguoyun.com/dav/"

    private enum Section: Int, CaseIterable {
        case sync
        case folder
    }

    private enum SyncRow: Int, CaseIterable {
        case auto
        case now
    }

    private enum FolderRow: Int, CaseIterable {
        case preset
        case url
        case dir
        case user
        case password
        case passphrase
        case test
    }

    private let store: AppStore
    private let tableView = UITableView(frame: .zero, style: .insetGrouped)
    private var busy: String?

    init(store: AppStore) {
        self.store = store
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        title = "坚果云 / WebDAV 自动同步"
        navigationItem.largeTitleDisplayMode = .never
        view.backgroundColor = Theme.canvas

        tableView.translatesAutoresizingMaskIntoConstraints = false
        tableView.backgroundColor = Theme.canvas
        tableView.separatorColor = Theme.hairline
        tableView.rowHeight = UITableView.automaticDimension
        tableView.estimatedRowHeight = 56
        tableView.cellLayoutMarginsFollowReadableWidth = true
        tableView.dataSource = self
        tableView.delegate = self
        tableView.register(SettingsValueCell.self, forCellReuseIdentifier: SettingsValueCell.reuseId)
        tableView.register(SettingsSwitchCell.self, forCellReuseIdentifier: SettingsSwitchCell.reuseId)
        view.addSubview(tableView)
        NSLayoutConstraint.activate([
            tableView.topAnchor.constraint(equalTo: view.topAnchor),
            tableView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            tableView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            tableView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])

        NotificationCenter.default.addObserver(
            self, selector: #selector(reload), name: .myDouyinSettingsDidChange, object: store
        )
        Task { [weak self] in await self?.store.refreshWebDAV() }
    }

    @objc private func reload() {
        tableView.reloadData()
    }

    // MARK: - Actions

    /// Runs one request at a time, then says how it went.
    private func run(_ name: String, done: String, _ work: @escaping (AppStore) async throws -> Void) {
        guard busy == nil else { return }
        busy = name
        reload()
        Task { [weak self, store] in
            var message = done
            do {
                try await work(store)
            } catch {
                message = error.localizedDescription
            }
            guard let self else { return }
            self.busy = nil
            self.reload()
            ToastPresenter.show(message, in: self)
        }
    }

    private func edit(_ title: String, message: String, text: String, placeholder: String, secret: Bool = false, patch: @escaping (String) -> CoreWebDAVPatch) {
        let alert = UIAlertController(title: title, message: message, preferredStyle: .alert)
        alert.addTextField { field in
            field.text = text
            field.placeholder = placeholder
            field.isSecureTextEntry = secret
            field.autocapitalizationType = .none
            field.autocorrectionType = .no
            field.clearButtonMode = .whileEditing
        }
        alert.addAction(UIAlertAction(title: "取消", style: .cancel))
        alert.addAction(UIAlertAction(title: "保存", style: .default) { [weak self, weak alert] _ in
            let value = alert?.textFields?.first?.text ?? ""
            self?.run("save", done: "已保存") { try await $0.saveWebDAV(patch(value)) }
        })
        present(alert, animated: true)
    }

    private func select(_ row: FolderRow) {
        let view = store.webdav
        switch row {
        case .preset:
            run("save", done: "已填入坚果云地址") { try await $0.saveWebDAV(CoreWebDAVPatch(url: Self.jianguoyunURL)) }
        case .url:
            edit("地址", message: "网盘里的 WebDAV 文件夹", text: view.url, placeholder: Self.jianguoyunURL) {
                CoreWebDAVPatch(url: $0.trimmingCharacters(in: .whitespaces))
            }
        case .dir:
            edit("目录", message: "地址下的子文件夹，各设备填同一个", text: view.dir, placeholder: "可留空") {
                CoreWebDAVPatch(dir: $0.trimmingCharacters(in: .whitespaces))
            }
        case .user:
            edit("用户名", message: "坚果云填账号邮箱", text: view.user, placeholder: "WebDAV 用户名") {
                CoreWebDAVPatch(user: $0.trimmingCharacters(in: .whitespaces))
            }
        case .password:
            edit("密码", message: "坚果云要在网页「账户信息 → 安全选项 → 第三方应用管理」里生成应用密码，不是登录密码", text: "", placeholder: "应用密码", secret: true) {
                CoreWebDAVPatch(password: $0)
            }
        case .passphrase:
            edit("账号口令", message: "同步的内容都用它加密，网盘看不到；各设备填同一个，忘了就解不开", text: "", placeholder: "至少 8 个字符", secret: true) {
                CoreWebDAVPatch(passphrase: $0)
            }
        case .test:
            run("test", done: "WebDAV 连接正常") { try await $0.testWebDAV() }
        }
    }
}

extension WebDAVSyncViewController: UITableViewDataSource, UITableViewDelegate {
    func numberOfSections(in tableView: UITableView) -> Int {
        Section.allCases.count
    }

    func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int {
        section == Section.sync.rawValue ? SyncRow.allCases.count : FolderRow.allCases.count
    }

    func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? {
        section == Section.sync.rawValue ? "自动同步" : "网盘与口令"
    }

    func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        section == Section.sync.rawValue
            ? "启动、回到前台和内容变动时自动比对，只传有变化的部分：登录账号（含抖音）、观看记录、收藏、书架和设置，全部用账号口令加密。"
            : "电脑、手机和电视填同一个地址、目录和账号口令。"
    }

    func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let webdav = store.webdav
        if indexPath.section == Section.sync.rawValue, indexPath.row == SyncRow.auto.rawValue {
            let cell = tableView.dequeueReusableCell(withIdentifier: SettingsSwitchCell.reuseId, for: indexPath) as! SettingsSwitchCell
            cell.configure(
                symbol: "arrow.triangle.2.circlepath", badgeColor: SettingsPalette.cobalt,
                title: "自动同步", subtitle: nil, isOn: webdav.autoSync
            ) { [weak self] on in
                self?.run("save", done: on ? "已开启自动同步" : "已关闭自动同步") { try await $0.saveWebDAV(CoreWebDAVPatch(autoSync: on)) }
            }
            return cell
        }
        let cell = tableView.dequeueReusableCell(withIdentifier: SettingsValueCell.reuseId, for: indexPath) as! SettingsValueCell
        guard indexPath.section == Section.folder.rawValue, let row = FolderRow(rawValue: indexPath.row) else {
            cell.configure(
                symbol: "icloud.and.arrow.up", badgeColor: SettingsPalette.cobalt, title: "立即同步",
                subtitle: webdav.status(), value: busy == "sync" ? "同步中…" : nil, showsDisclosure: false, selectable: busy == nil
            )
            return cell
        }
        let (symbol, title, value): (String, String, String?) = switch row {
        case .preset: ("leaf", "填入坚果云地址", nil)
        case .url: ("link", "地址", webdav.url.isEmpty ? "未填写" : webdav.url)
        case .dir: ("folder", "目录", webdav.dir.isEmpty ? "可留空" : webdav.dir)
        case .user: ("person", "用户名", webdav.user.isEmpty ? "未填写" : webdav.user)
        case .password: ("key", "密码", webdav.passwordSet ? "已保存" : "未填写")
        case .passphrase: ("lock", "账号口令", webdav.passphraseSet ? "已保存" : "未填写")
        case .test: ("bolt.horizontal", "测试连接", busy == "test" ? "连接中…" : nil)
        }
        cell.configure(
            symbol: symbol, badgeColor: SettingsPalette.slate, title: title,
            value: value, showsDisclosure: row != .preset && row != .test, selectable: busy == nil
        )
        return cell
    }

    func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        if indexPath.section == Section.folder.rawValue, let row = FolderRow(rawValue: indexPath.row) {
            select(row)
        } else if indexPath.row == SyncRow.now.rawValue {
            run("sync", done: "同步完成") { try await $0.syncWebDAV() }
        }
    }
}
