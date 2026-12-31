import UIKit

/// B 站空降助手: its switch, its server, and what it does with each type of segment (#1716).
@MainActor
final class SponsorSettingsViewController: UITableViewController {
    static let pageTitle = "B 站空降助手"

    private let store: AppStore

    init(store: AppStore) {
        self.store = store
        super.init(style: .insetGrouped)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        title = Self.pageTitle
        navigationItem.largeTitleDisplayMode = .never
        tableView.backgroundColor = Theme.canvas
        tableView.separatorColor = Theme.hairline
        tableView.cellLayoutMarginsFollowReadableWidth = true
        tableView.register(SettingsSwitchCell.self, forCellReuseIdentifier: SettingsSwitchCell.reuseId)
        tableView.register(SettingsValueCell.self, forCellReuseIdentifier: SettingsValueCell.reuseId)
        NotificationCenter.default.addObserver(self, selector: #selector(settingsDidChange), name: .myDouyinSettingsDidChange, object: store)
    }

    @objc private func settingsDidChange() {
        tableView.reloadData()
    }

    override func numberOfSections(in tableView: UITableView) -> Int {
        store.settings.biliSponsor ? 2 : 1
    }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int {
        section == 0 ? (store.settings.biliSponsor ? 2 : 1) : SponsorCategory.allCases.count
    }

    override func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? {
        section == 0 ? nil : "空降类型"
    }

    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        section == 0 ? "按社区标注处理视频里的片段，兼容 SponsorBlock 协议。原公共服务器 bsbsb.top 已停服，请填自建或可用的服务器；连不上时视频照常播放，只是不跳过。" : nil
    }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let accent = Theme.accent(for: .bili)
        if indexPath == IndexPath(row: 0, section: 0) {
            let cell = tableView.dequeueReusableCell(withIdentifier: SettingsSwitchCell.reuseId, for: indexPath) as! SettingsSwitchCell
            cell.configure(symbol: "forward.end", badgeColor: accent, title: Self.pageTitle, subtitle: nil, isOn: store.settings.biliSponsor) { [weak self] isOn in
                self?.store.settings.biliSponsor = isOn
            }
            return cell
        }
        let cell = tableView.dequeueReusableCell(withIdentifier: SettingsValueCell.reuseId, for: indexPath) as! SettingsValueCell
        if indexPath.section == 0 {
            let server = store.settings.biliSponsorServer
            cell.configure(symbol: "server.rack", badgeColor: accent, title: "服务器", value: server.isEmpty ? "未填写" : server, showsDisclosure: true)
        } else {
            let category = SponsorCategory.allCases[indexPath.row]
            cell.configure(
                symbol: "forward.end", badgeColor: accent, title: category.title,
                value: store.settings.sponsorPolicy(category).title, showsDisclosure: true
            )
        }
        return cell
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        if indexPath.section == 1 {
            presentPolicies(for: SponsorCategory.allCases[indexPath.row], from: indexPath)
        } else if indexPath.row == 1 {
            presentServerEditor()
        }
    }

    private func presentPolicies(for category: SponsorCategory, from indexPath: IndexPath) {
        let sheet = UIAlertController(title: category.title, message: "播放到这类片段时怎么处理", preferredStyle: .actionSheet)
        let current = store.settings.sponsorPolicy(category)
        for policy in SponsorPolicy.allCases {
            sheet.addAction(UIAlertAction(title: policy == current ? "\(policy.title) ✓" : policy.title, style: .default) { [weak self] _ in
                self?.store.settings.biliSponsorPolicy[category.rawValue] = policy.rawValue
            })
        }
        sheet.addAction(UIAlertAction(title: "取消", style: .cancel))
        sheet.popoverPresentationController?.sourceView = tableView
        sheet.popoverPresentationController?.sourceRect = tableView.rectForRow(at: indexPath)
        present(sheet, animated: true)
    }

    private func presentServerEditor() {
        let alert = UIAlertController(title: "空降助手服务器", message: "以 http:// 或 https:// 开头", preferredStyle: .alert)
        alert.addTextField { [weak self] field in
            field.placeholder = "https://"
            field.text = self?.store.settings.biliSponsorServer
            field.keyboardType = .URL
            field.autocapitalizationType = .none
            field.autocorrectionType = .no
            field.clearButtonMode = .whileEditing
        }
        alert.addAction(UIAlertAction(title: "取消", style: .cancel))
        alert.addAction(UIAlertAction(title: "保存", style: .default) { [weak self, weak alert] _ in
            self?.saveServer((alert?.textFields?.first?.text ?? "").trimmingCharacters(in: .whitespacesAndNewlines))
        })
        present(alert, animated: true)
    }

    /// Saves at once, so the core's word on an address it cannot ask shows here; a refused one rolls back.
    func saveServer(_ server: String) {
        store.settings.biliSponsorServer = server
        Task { [weak self] in
            var message = server.isEmpty ? "已清除空降助手服务器" : "空降助手服务器已保存"
            do {
                try await self?.store.saveSettingsToCore()
            } catch {
                message = PlaybackEngine.message(for: error)
            }
            guard let self else { return }
            self.tableView.reloadData()
            ToastPresenter.show(message, in: self)
        }
    }
}
