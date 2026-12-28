import UIKit

/// MyTV 直播's sources to change to, as many as the user added (#1601).
@MainActor
final class LiveSourcePickerViewController: UITableViewController {
    private static let reuseId = "source"

    private let options: [FilterOptionItem]
    private let selected: String
    private let store: AppStore
    private let onPick: (String) -> Void
    /// How many channels each source has, in the options' order; empty until the core has answered.
    private var counts: [Int] = []

    init(options: [FilterOptionItem], selected: String, store: AppStore, onPick: @escaping (String) -> Void) {
        self.options = options
        self.selected = selected
        self.store = store
        self.onPick = onPick
        super.init(style: .insetGrouped)
        title = "选择直播源"
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.backgroundColor = Theme.canvas
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: Self.reuseId)
        Task { [weak self, store] in
            guard let groups = try? await store.media().liveGroups(), let self, groups.map(\.name) == self.options.map(\.value) else { return }
            self.counts = groups.map(\.channels.count)
            self.tableView.reloadData()
        }
    }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { options.count }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: Self.reuseId, for: indexPath)
        let option = options[indexPath.row]
        var content = cell.defaultContentConfiguration()
        content.text = option.label
        content.textProperties.color = Theme.textPrimary
        content.secondaryText = counts.isEmpty ? nil : "\(counts[indexPath.row]) 个频道"
        content.secondaryTextProperties.color = Theme.textTertiary
        cell.contentConfiguration = content
        cell.tintColor = Theme.accent(for: .tvbox)
        cell.accessoryType = option.value == selected ? .checkmark : .none
        return cell
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        let value = options[indexPath.row].value
        dismiss(animated: true) { [onPick] in onPick(value) }
    }
}
