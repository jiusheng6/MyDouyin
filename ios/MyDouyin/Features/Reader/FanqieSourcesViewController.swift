import UIKit

/// 番茄's 自定义书源 (#1652), as Android's `FanqieSourcesSheet`: adds the desktop's JSON sources from a link or pasted
/// text, and turns each on, off or deletes it. A search then looks in those that are on as well.
@MainActor
final class FanqieSourcesViewController: UITableViewController {
    private let client: CoreClient
    private var sources: [CoreFanqieSource]?

    init(client: CoreClient) {
        self.client = client
        super.init(style: .insetGrouped)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        navigationItem.title = "自定义书源"
        navigationItem.rightBarButtonItem = UIBarButtonItem(systemItem: .add, primaryAction: UIAction { [weak self] _ in self?.presentImport() })
        navigationItem.rightBarButtonItem?.accessibilityLabel = "导入书源"
        tableView.backgroundColor = Theme.canvas
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "source")
        run { try await $0.fanqieSources() }
    }

    private func run(_ call: @escaping (CoreClient) async throws -> CoreFanqieSources) {
        Task { [weak self, client] in
            do {
                let answer = try await call(client)
                self?.sources = answer.sources
                if answer.added > 0 { ToastPresenter.show("已导入 \(answer.added) 个书源", in: self) }
            } catch {
                ToastPresenter.show(PlaybackEngine.message(for: error), in: self)
            }
            self?.tableView.reloadData()
        }
    }

    private func presentImport() {
        let alert = UIAlertController(title: "导入书源", message: "填书源链接，或粘贴书源 JSON", preferredStyle: .alert)
        alert.addTextField { $0.placeholder = "https:// 或 {\"id\": …}" }
        alert.addAction(UIAlertAction(title: "取消", style: .cancel))
        alert.addAction(UIAlertAction(title: "导入", style: .default) { [weak self, weak alert] _ in
            let text = alert?.textFields?.first?.text?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !text.isEmpty { self?.importSources(text) }
        })
        present(alert, animated: true)
    }

    func importSources(_ text: String) {
        run { try await $0.importFanqieSources(text) }
    }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { sources?.count ?? 0 }

    override func tableView(_ tableView: UITableView, titleForFooterInSection section: Int) -> String? {
        let empty = sources?.isEmpty == true ? "还没有自定义书源，点右上角「+」导入。\n" : ""
        return empty + "与电脑版通用的 JSON / 正则书源，暂不支持 Legado（阅读）书源。启用后，搜索小说会一起查找，结果上标有书源名。左滑可删除。"
    }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "source", for: indexPath)
        guard let source = sources?[indexPath.row] else { return cell }
        var content = UIListContentConfiguration.subtitleCell()
        content.text = source.name
        content.secondaryText = source.readable ? source.baseUrl : "\(source.baseUrl) · 只能搜索，缺少目录或正文规则"
        content.secondaryTextProperties.color = Theme.textSecondary
        cell.contentConfiguration = content
        cell.selectionStyle = .none
        let toggle = UISwitch()
        toggle.isOn = source.enabled
        toggle.accessibilityLabel = "启用 \(source.name)"
        toggle.addAction(UIAction { [weak self, weak toggle] _ in
            let on = toggle?.isOn == true
            self?.run { try await $0.setFanqieSource(source.id, enabled: on) }
        }, for: .valueChanged)
        cell.accessoryView = toggle
        return cell
    }

    override func tableView(_ tableView: UITableView, trailingSwipeActionsConfigurationForRowAt indexPath: IndexPath) -> UISwipeActionsConfiguration? {
        guard let source = sources?[indexPath.row] else { return nil }
        return UISwipeActionsConfiguration(actions: [UIContextualAction(style: .destructive, title: "删除") { [weak self] _, _, done in
            self?.run { try await $0.deleteFanqieSource(source.id) }
            done(true)
        }])
    }
}
