import UIKit

/// Ticks a comic's chapters to download together (#1652), as Android's 多选下载. One already saved or on its way is not
/// picked again.
@MainActor
final class ChapterDownloadViewController: UITableViewController {
    private let comic: MediaCard
    private let chapters: [EpisodeItem]
    private let routeId: String
    private let store: AppStore

    init(comic: MediaCard, chapters: [EpisodeItem], routeId: String, store: AppStore) {
        self.comic = comic
        self.chapters = chapters
        self.routeId = routeId
        self.store = store
        super.init(style: .plain)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        navigationItem.leftBarButtonItem = UIBarButtonItem(systemItem: .cancel, primaryAction: UIAction { [weak self] _ in self?.dismiss(animated: true) })
        navigationItem.rightBarButtonItems = [
            UIBarButtonItem(title: "下载", primaryAction: UIAction { [weak self] _ in self?.download() }),
            UIBarButtonItem(title: "全选", primaryAction: UIAction { [weak self] _ in self?.pickAll() }),
        ]
        tableView.backgroundColor = Theme.canvas
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "chapter")
        tableView.allowsMultipleSelectionDuringEditing = true
        tableView.isEditing = true
        refreshTitle()
        Task { [weak self] in
            await self?.store.refreshDownloads()
            self?.tableView.reloadData()
        }
    }

    /// The chapter's download, unless it failed or was canceled.
    private func saved(_ chapter: EpisodeItem) -> CoreDownloadItem? {
        store.downloads.first { $0.source == comic.source && $0.id == comic.id && $0.episodeIndex == chapter.index && $0.phase != .failed }
    }

    private func refreshTitle() {
        let count = tableView.indexPathsForSelectedRows?.count ?? 0
        navigationItem.title = count == 0 ? "选择章节" : "已选 \(count) 话"
        navigationItem.rightBarButtonItems?.first?.isEnabled = count > 0
    }

    private func pickAll() {
        for row in chapters.indices where saved(chapters[row]) == nil {
            tableView.selectRow(at: IndexPath(row: row, section: 0), animated: false, scrollPosition: .none)
        }
        refreshTitle()
    }

    private func download() {
        let picked = (tableView.indexPathsForSelectedRows ?? []).map(\.row).sorted().map { chapters[$0] }
        navigationItem.rightBarButtonItems?.forEach { $0.isEnabled = false }
        Task { [weak self] in
            guard let self else { return }
            var added = 0
            var failure = ""
            for chapter in picked {
                do {
                    try await self.store.enqueueDownload(
                        for: self.comic, episodeIndex: chapter.index, episodeId: chapter.id, episodeTitle: chapter.title, routeId: self.routeId
                    )
                    added += 1
                } catch {
                    failure = PlaybackEngine.message(for: error)
                }
            }
            let host = self.presentingViewController
            self.dismiss(animated: true)
            ToastPresenter.show(added == 0 ? "下载失败：\(failure)" : "已加入 \(added) 话到离线下载", in: host)
        }
    }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { chapters.count }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "chapter", for: indexPath)
        let chapter = chapters[indexPath.row]
        let download = saved(chapter)
        var content = UIListContentConfiguration.valueCell()
        content.text = chapter.title.isEmpty ? "第 \(chapter.index + 1) 话" : chapter.title
        content.secondaryText = download.map { $0.phase == .completed ? "已下载" : "下载中" }
        content.textProperties.color = download == nil ? Theme.textPrimary : Theme.textTertiary
        cell.contentConfiguration = content
        return cell
    }

    override func tableView(_ tableView: UITableView, canEditRowAt indexPath: IndexPath) -> Bool { saved(chapters[indexPath.row]) == nil }

    override func tableView(_ tableView: UITableView, willSelectRowAt indexPath: IndexPath) -> IndexPath? {
        saved(chapters[indexPath.row]) == nil ? indexPath : nil
    }

    override func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) { refreshTitle() }
    override func tableView(_ tableView: UITableView, didDeselectRowAt indexPath: IndexPath) { refreshTitle() }
}
