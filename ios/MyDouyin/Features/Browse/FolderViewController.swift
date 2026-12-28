import UIKit

/// What a folder card (MyWebDAV, a MyTV drive) holds: its videos and further folders, by the core's
/// `folder:<id>` channel. Rows rather than posters: a drive's files have long names and seldom a cover.
@MainActor
final class FolderViewController: UIViewController {
    private let folder: MediaCard
    private let store: AppStore
    private weak var router: AppRouting?

    private var items: [MediaCard] = []
    private var nextCursor = ""
    private var hasMore = true
    private var loading = false

    private let tableView = UITableView(frame: .zero, style: .plain)
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let messageLabel = UILabel()
    private let retryButton = UIButton(configuration: .filled())

    init(folder: MediaCard, store: AppStore, router: AppRouting) {
        self.folder = folder
        self.store = store
        self.router = router
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        title = folder.title
        view.backgroundColor = Theme.canvas
        tableView.backgroundColor = Theme.canvas
        tableView.dataSource = self
        tableView.delegate = self
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "entry")

        messageLabel.font = Theme.Font.body()
        messageLabel.textColor = Theme.textTertiary
        messageLabel.textAlignment = .center
        messageLabel.numberOfLines = 0
        retryButton.configuration?.title = "重试"
        retryButton.configuration?.cornerStyle = .capsule
        retryButton.configuration?.baseBackgroundColor = Theme.accent(for: folder.source)
        retryButton.isHidden = true
        retryButton.addAction(UIAction { [weak self] _ in self?.loadMore() }, for: .touchUpInside)
        spinner.hidesWhenStopped = true
        let status = UIStackView(arrangedSubviews: [spinner, messageLabel, retryButton])
        status.axis = .vertical
        status.alignment = .center
        status.spacing = 12

        for subview in [tableView, status] {
            subview.translatesAutoresizingMaskIntoConstraints = false
            view.addSubview(subview)
        }
        NSLayoutConstraint.activate([
            tableView.topAnchor.constraint(equalTo: view.topAnchor),
            tableView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            tableView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            tableView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
            status.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            status.centerYAnchor.constraint(equalTo: view.centerYAnchor),
            status.leadingAnchor.constraint(greaterThanOrEqualTo: view.leadingAnchor, constant: 32),
            status.trailingAnchor.constraint(lessThanOrEqualTo: view.trailingAnchor, constant: -32),
        ])
        loadMore()
    }

    private func loadMore() {
        guard hasMore, !loading else { return }
        loading = true
        retryButton.isHidden = true
        messageLabel.text = nil
        if items.isEmpty { spinner.startAnimating() }
        Task { [weak self, store, folder, nextCursor] in
            do {
                let page = try await store.media().feed(mode: folder.source, channelId: "folder:\(folder.id)", cursor: nextCursor, filter: [:])
                self?.show(page)
            } catch {
                self?.show(error)
            }
        }
    }

    private func show(_ page: PagedFeedResult) {
        loading = false
        spinner.stopAnimating()
        items += page.snapshot.gridItems
        nextCursor = page.nextCursor
        hasMore = page.hasMore && !page.nextCursor.isEmpty
        messageLabel.text = items.isEmpty ? "这个文件夹是空的" : nil
        tableView.reloadData()
    }

    private func show(_ error: any Error) {
        loading = false
        spinner.stopAnimating()
        let message = PlaybackEngine.message(for: error)
        guard items.isEmpty else { return ToastPresenter.show(message, in: self) }
        messageLabel.text = message
        retryButton.isHidden = false
    }
}

extension FolderViewController: UITableViewDataSource, UITableViewDelegate {
    func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { items.count }

    func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "entry", for: indexPath)
        let card = items[indexPath.row]
        var content = cell.defaultContentConfiguration()
        content.image = UIImage(systemName: card.isFolder ? "folder.fill" : "play.rectangle.fill")
        content.imageProperties.tintColor = card.isFolder ? Theme.accent(for: card.source) : Theme.textTertiary
        content.text = card.title
        content.textProperties.color = Theme.textPrimary
        content.textProperties.numberOfLines = 2
        content.secondaryText = card.isFolder ? nil : card.badge
        content.secondaryTextProperties.color = Theme.textTertiary
        cell.contentConfiguration = content
        cell.accessoryType = card.isFolder ? .disclosureIndicator : .none
        cell.backgroundColor = .clear
        return cell
    }

    func tableView(_ tableView: UITableView, willDisplay cell: UITableViewCell, forRowAt indexPath: IndexPath) {
        if indexPath.row >= items.count - 5 { loadMore() }
    }

    func tableView(_ tableView: UITableView, didSelectRowAt indexPath: IndexPath) {
        tableView.deselectRow(at: indexPath, animated: true)
        router?.openCard(items[indexPath.row], playlist: items.filter { !$0.isFolder }, from: self)
    }
}
