import UIKit

/// The live player's rooms to change to: those of MyLive on air, the list the room was opened from and every
/// platform's popular ones. It is the player's 关注 tab (#1580) and the 添加直播间 sheet of its grid (#1508).
/// A tap hands the room to the player.
@MainActor
final class LiveRoomPickerViewController: UITableViewController {
    private static let reuseId = "room"

    private let store: AppStore
    private let liveList: [MediaCard]
    private let followsFirst: Bool
    private let onPick: (MediaCard) -> Void
    private var groups: [(title: String, rooms: [MediaCard])] = []
    private var isLoading = false
    private var loadTask: Task<Void, Never>?

    /// The rooms playing now.
    var onScreen: Set<String> {
        didSet {
            if onScreen != oldValue { tableView.reloadData() }
        }
    }

    init(liveList: [MediaCard], followsFirst: Bool, onScreen: Set<String>, store: AppStore, onPick: @escaping (MediaCard) -> Void) {
        self.store = store
        self.liveList = liveList
        self.followsFirst = followsFirst
        self.onScreen = onScreen
        self.onPick = onPick
        super.init(style: .insetGrouped)
        groups = Self.grouped([("当前列表", liveList)])
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        loadTask?.cancel()
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.backgroundColor = Theme.canvas
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: Self.reuseId)
        refreshFooter()
    }

    /// Asks again who is on air. The rooms listed stay until the first answer.
    func reload() {
        loadTask?.cancel()
        isLoading = true
        refreshFooter()
        loadTask = Task { [weak self, store, liveList, followsFirst] in
            var lists = [("当前列表", liveList)]
            if let repository = store.coreRepository,
               let channels = try? await repository.channels(for: .live) {
                let wanted = channels.prefix(1) + channels.dropFirst().filter { $0.id.hasPrefix("rec_") }
                for (index, channel) in wanted.enumerated() {
                    let page = try? await repository.feed(mode: .live, channelId: channel.id, cursor: "", filter: [:])
                    guard !Task.isCancelled else { return }
                    let rooms = page.map { $0.snapshot.gridItems + $0.snapshot.shelves.flatMap(\.items) } ?? []
                    lists.insert((channel.title, rooms), at: index == 0 && followsFirst ? 0 : lists.count)
                    self?.groups = Self.grouped(lists)
                    self?.tableView.reloadData()
                }
            }
            guard !Task.isCancelled else { return }
            self?.isLoading = false
            self?.refreshFooter()
        }
    }

    /// The rooms on air, each in the first list that has it.
    private static func grouped(_ lists: [(String, [MediaCard])]) -> [(title: String, rooms: [MediaCard])] {
        var seen = Set<String>()
        return lists.compactMap { title, rooms in
            let fresh = rooms.filter { $0.isLiveRoomOnAir && seen.insert($0.id).inserted }
            return fresh.isEmpty ? nil : (title, fresh)
        }
    }

    private func refreshFooter() {
        let label = UILabel(frame: CGRect(x: 0, y: 0, width: 0, height: 44))
        label.textAlignment = .center
        label.font = Theme.Font.caption()
        label.textColor = Theme.textTertiary
        label.text = isLoading ? "正在加载直播间…" : (groups.isEmpty ? "暂时没有可以切换的直播间" : nil)
        tableView.tableFooterView = label
    }

    override func numberOfSections(in tableView: UITableView) -> Int { groups.count }

    override func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? { groups[section].title }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { groups[section].rooms.count }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: Self.reuseId, for: indexPath)
        let room = groups[indexPath.section].rooms[indexPath.row]
        let playing = onScreen.contains(room.id)
        var content = cell.defaultContentConfiguration()
        content.text = room.author.isEmpty ? room.title : room.author
        content.secondaryText = [playing ? "播放中" : "", room.author.isEmpty ? "" : room.title, room.categoryTag]
            .filter { !$0.isEmpty }.joined(separator: " · ")
        content.textProperties.numberOfLines = 1
        content.textProperties.color = playing ? Theme.positive : Theme.textPrimary
        content.secondaryTextProperties.numberOfLines = 1
        content.secondaryTextProperties.color = Theme.textTertiary
        cell.contentConfiguration = content
        cell.accessibilityTraits = playing ? [.button, .selected] : .button
        return cell
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        onPick(groups[indexPath.section].rooms[indexPath.row])
    }
}

extension MediaCard {
    /// A live room or TV channel that can play now.
    var isLiveRoomOnAir: Bool { (isLive || source == .live) && liveBroadcastState != .offline }
}
