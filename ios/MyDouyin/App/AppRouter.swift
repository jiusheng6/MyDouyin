import UIKit

/// Typed navigation actions shared across every feature screen.
@MainActor
protocol AppRouting: AnyObject {
    func presentModeDeck(from presenter: UIViewController)
    /// A tap on a card: playable cards start playing, see `MediaCard.destination`.
    func openCard(_ card: MediaCard, playlist: [MediaCard], from presenter: UIViewController)
    /// Starts `card` in its player at `episodeIndex` (nil: where it was left off). `playlist` is the
    /// short feed around it; a loaded `detail` saves the drama player a fetch.
    func play(_ card: MediaCard, episodeIndex: Int?, playlist: [MediaCard], detail: MediaDetailData?, from presenter: UIViewController)
    func openDetail(for card: MediaCard, from presenter: UIViewController)
    /// A plugin creator's page also needs the card's `authorToken`. 抖音's opens at the work `videoId`
    /// names, "" for the newest.
    func openCreator(authorId: String, name: String, source: ModeID, authorToken: String, at videoId: String, from presenter: UIViewController)
    func openShortFeed(items: [MediaCard], startIndex: Int, kind: SwipeFeedKind, from presenter: UIViewController)
    /// Opens the drama player at once; without a `detail` it loads the episodes itself (#1148).
    /// `episodeIndex` nil starts at the episode the series was left off at.
    func openDramaBinge(card: MediaCard, detail: MediaDetailData?, episodeIndex: Int?, from presenter: UIViewController)
    /// `episodeIndex` nil fetches the detail first and starts at its resume episode. `playlist` is what
    /// the card was opened from: a live room's grid and 频道列表 offer the rooms of it, and 自动连播 its videos.
    func openLongPlayer(card: MediaCard, episodeIndex: Int?, multiLive: Bool, playlist: [MediaCard], from presenter: UIViewController)
    func openNovelReader(book: MediaCard, chapterIndex: Int, from presenter: UIViewController)
    func openComicReader(comic: MediaCard, chapterId: String?, detail: MediaDetailData?, from presenter: UIViewController)
    func openComicSources(mode: ModeID, from presenter: UIViewController)
    func openFanqieSources(from presenter: UIViewController)
    func openAudioPlayer(from presenter: UIViewController)
    /// Plays a finished download with no network: audio in the audio player, else the long player.
    func openOfflineDownload(_ item: CoreDownloadItem, from presenter: UIViewController)
    func openComments(for card: MediaCard, episode: EpisodeItem?, defaultToEpisode: Bool, from presenter: UIViewController)
    /// The comments of a video in `mix`, with the 合集 tab, open at it where `atMix`; `onPick` gets its episodes and the one tapped.
    func openComments(for card: MediaCard, mix: DouyinMix, atMix: Bool, onPick: @escaping ([MediaCard], Int) -> Void, from presenter: UIViewController)
    /// Shows a sheet its presenter keeps, so that it opens again as it was left (#1684).
    func presentComments(_ sheet: CommentsSheetController, from presenter: UIViewController)
    /// 同音乐作品: the posts that use the music of `card`.
    func openMusic(of card: MediaCard, from presenter: UIViewController)
    func openCompanion(from presenter: UIViewController)
    func openDouyinDMs(from presenter: UIViewController)
    /// The accounts & proxy page; with a mode, its login methods open right away.
    func openAccounts(highlighting mode: ModeID?, from presenter: UIViewController)
    func switchToSearchTab()
    /// Search on `card`'s platform, offering what it is related to (#1491).
    func openSearch(relatedTo card: MediaCard)
    /// Searches `query` on `source`, closing the players and sheets over the tabs.
    func search(_ query: String, on source: ModeID)
    func switchToTab(_ tab: AppTab)
    func registerLongPlayer(_ player: LongPlayerViewController)
    func restoreLongPlayerFromPiP(_ player: LongPlayerViewController, completion: @escaping (Bool) -> Void)
    @discardableResult
    func handleIncomingURL(_ url: URL) -> Bool
}

extension AppRouting {
    func openLongPlayer(card: MediaCard, episodeIndex: Int?, multiLive: Bool, from presenter: UIViewController) {
        openLongPlayer(card: card, episodeIndex: episodeIndex, multiLive: multiLive, playlist: [], from: presenter)
    }

    func openShortFeed(items: [MediaCard], startIndex: Int, from presenter: UIViewController) {
        openShortFeed(items: items, startIndex: startIndex, kind: .shortVideo, from: presenter)
    }

    func openCreator(authorId: String, name: String, source: ModeID, from presenter: UIViewController) {
        openCreator(authorId: authorId, name: name, source: source, authorToken: "", at: "", from: presenter)
    }

    /// The page of `card`'s creator, carrying the author token a plugin's author page needs.
    func openCreator(of card: MediaCard, at videoId: String = "", from presenter: UIViewController) {
        openCreator(authorId: card.creatorId, name: card.author, source: card.source, authorToken: card.authorToken, at: videoId, from: presenter)
    }

    func openComments(for card: MediaCard, from presenter: UIViewController) {
        openComments(for: card, episode: nil, defaultToEpisode: false, from: presenter)
    }
}

@MainActor
final class AppRouter: AppRouting {
    let store: AppStore
    weak var shell: MainShellController?
    private weak var activeLongPlayer: LongPlayerViewController?

    init(store: AppStore) {
        self.store = store
    }

    func presentModeDeck(from presenter: UIViewController) {
        let vc = ModeDeckSheetController(store: store, router: self)
        if let sheet = vc.sheetPresentationController {
            sheet.detents = [.medium(), .large()]
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = Theme.Radius.sheet
        }
        presenter.present(vc, animated: true)
    }

    func openCard(_ card: MediaCard, playlist: [MediaCard] = [], from presenter: UIViewController) {
        switch card.destination {
        case .player:
            play(card, episodeIndex: card.startEpisodeIndex, playlist: playlist, detail: nil, from: presenter)
        case .creator:
            openCreator(of: card, from: presenter)
        case .folder:
            let vc = FolderViewController(folder: card, store: store, router: self)
            vc.hidesBottomBarWhenPushed = true
            if let nav = presenter.navigationController {
                nav.pushViewController(vc, animated: true)
            } else {
                presentModalNavigation(root: vc, from: presenter)
            }
        case .post:
            openDetail(for: card, from: presenter)
        case .upcoming:
            ToastPresenter.show("「\(card.title)」还未上线", in: presenter)
        }
    }

    func play(_ card: MediaCard, episodeIndex: Int?, playlist: [MediaCard], detail: MediaDetailData?, from presenter: UIViewController) {
        store.recordHistory(card)
        switch card.player {
        case .shortFeed:
            let items = playlist.contains(card) ? playlist : [card]
            openShortFeed(items: items, startIndex: items.firstIndex(of: card) ?? 0, from: presenter)
        case .dramaBinge:
            let loaded = detail.flatMap { $0.routes.first?.episodes.isEmpty == false ? $0 : nil }
            openDramaBinge(card: card, detail: loaded, episodeIndex: episodeIndex, from: presenter)
        case .longPlayer:
            openLongPlayer(card: card, episodeIndex: episodeIndex, multiLive: false, playlist: playlist, from: presenter)
        case .reader:
            // Chapter 0 opens where the book was left off.
            openNovelReader(book: card, chapterIndex: episodeIndex ?? 0, from: presenter)
        case .comic:
            let selectedChapterId: String? = {
                guard let episodeIndex, let detail else { return nil }
                for route in detail.routes {
                    if let ep = route.episodes.first(where: { $0.index == episodeIndex }) {
                        return ep.id
                    }
                }
                return nil
            }()
            openComicReader(comic: card, chapterId: selectedChapterId, detail: detail, from: presenter)
        case .audio:
            store.startAudio(from: card, episodeIndex: episodeIndex)
            openAudioPlayer(from: presenter)
        }
    }

    /// A timeline post opens the X-style tweet thread page, a feed article opens the Zhihu-style
    /// article page, a photo note its own note page, and everything else the media detail page.
    func openDetail(for card: MediaCard, from presenter: UIViewController) {
        if card.isFolder { return openCard(card, from: presenter) }
        let vc: UIViewController
        if card.source.isTimelineLayout {
            vc = TweetDetailViewController(card: card, store: store, router: self)
        } else if card.source.isFeedLayout {
            vc = ZhihuArticleViewController(card: card, store: store, router: self)
        } else if card.isGalleryNote {
            vc = PhotoNoteViewController(card: card, store: store, router: self)
        } else {
            vc = MediaDetailViewController(card: card, store: store, router: self)
        }
        vc.hidesBottomBarWhenPushed = true
        if let nav = presenter.navigationController {
            nav.pushViewController(vc, animated: true)
        } else {
            presentModalNavigation(root: vc, from: presenter)
        }
    }

    func openCreator(authorId: String, name: String, source: ModeID, authorToken: String, at videoId: String, from presenter: UIViewController) {
        let vc = CreatorProfileViewController(
            authorId: authorId, initialName: name, source: source, authorToken: authorToken, playingId: videoId, store: store, router: self
        )
        vc.hidesBottomBarWhenPushed = true
        if let nav = presenter.navigationController {
            nav.pushViewController(vc, animated: true)
        } else {
            presentModalNavigation(root: vc, from: presenter)
        }
    }

    func openMusic(of card: MediaCard, from presenter: UIViewController) {
        presentModalNavigation(root: DouyinMusicViewController(video: card, store: store, router: self), from: presenter)
    }

    func openShortFeed(items: [MediaCard], startIndex: Int, kind: SwipeFeedKind, from presenter: UIViewController) {
        let vc = ShortFeedViewController(
            items: items,
            startIndex: startIndex,
            kind: kind,
            embedded: false,
            store: store,
            router: self
        )
        vc.installSlideBackTransition()
        presenter.present(vc, animated: true)
    }

    func openDramaBinge(card: MediaCard, detail: MediaDetailData?, episodeIndex: Int?, from presenter: UIViewController) {
        let vc = ShortFeedViewController(
            items: [card],
            kind: .dramaBinge(card: card, detail: detail, startEpisode: episodeIndex),
            embedded: false,
            store: store,
            router: self
        )
        vc.installSlideBackTransition()
        presenter.present(vc, animated: true)
    }

    func openLongPlayer(card: MediaCard, episodeIndex: Int?, multiLive: Bool, playlist: [MediaCard], from presenter: UIViewController) {
        let vc = LongPlayerViewController(card: card, episodeIndex: episodeIndex, multiLive: multiLive, playlist: playlist, store: store, router: self)
        activeLongPlayer = vc
        vc.installSlideBackTransition()
        presenter.present(vc, animated: true)
    }

    func openNovelReader(book: MediaCard, chapterIndex: Int = 0, from presenter: UIViewController) {
        let vc = NovelReaderViewController(book: book, chapterIndex: chapterIndex, store: store)
        vc.installSlideBackTransition()
        presenter.present(vc, animated: true)
    }

    func openComicReader(comic: MediaCard, chapterId: String? = nil, detail: MediaDetailData? = nil, from presenter: UIViewController) {
        let vc = ComicReaderViewController(comic: comic, initialChapterId: chapterId, detail: detail, store: store)
        vc.installSlideBackTransition()
        presenter.present(vc, animated: true)
    }

    func openComicSources(mode: ModeID, from presenter: UIViewController) {
        let vc = ComicSourcesViewController(mode: mode, store: store)
        vc.hidesBottomBarWhenPushed = true
        if let nav = presenter.navigationController {
            nav.pushViewController(vc, animated: true)
        } else {
            presentModalNavigation(root: vc, from: presenter)
        }
    }

    func openFanqieSources(from presenter: UIViewController) {
        guard let client = store.coreClient else { return }
        presentModalNavigation(root: FanqieSourcesViewController(client: client), from: presenter)
    }

    func openAudioPlayer(from presenter: UIViewController) {
        let vc = AudioPlayerViewController(store: store)
        if let sheet = vc.sheetPresentationController {
            sheet.detents = [.large()]
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = 24
        }
        presenter.present(vc, animated: true)
    }

    func openOfflineDownload(_ item: CoreDownloadItem, from presenter: UIViewController) {
        guard let repository = store.coreRepository else { return }
        if item.isComic {
            openComicReader(comic: repository.offlineCard(item), chapterId: item.episodeId, from: presenter)
            return
        }
        if item.isAudio {
            let vc = AudioPlayerViewController(store: store, offlineDownload: item)
            if let sheet = vc.sheetPresentationController {
                sheet.detents = [.large()]
                sheet.prefersGrabberVisible = true
                sheet.preferredCornerRadius = 24
            }
            presenter.present(vc, animated: true)
            return
        }
        let vc = LongPlayerViewController(
            card: repository.offlineCard(item), episodeIndex: item.episodeIndex, multiLive: false,
            store: store, router: self, offlineDownload: item
        )
        activeLongPlayer = vc
        vc.installSlideBackTransition()
        presenter.present(vc, animated: true)
    }

    func openComments(
        for card: MediaCard,
        episode: EpisodeItem? = nil,
        defaultToEpisode: Bool = false,
        from presenter: UIViewController
    ) {
        presentComments(CommentsSheetController(
            card: card,
            store: store,
            episode: episode,
            defaultToEpisode: defaultToEpisode
        ), from: presenter)
    }

    func openComments(for card: MediaCard, mix: DouyinMix, atMix: Bool, onPick: @escaping ([MediaCard], Int) -> Void, from presenter: UIViewController) {
        presentComments(CommentsSheetController(card: card, store: store, mix: mix, opensMix: atMix, onPickEpisode: onPick), from: presenter)
    }

    func presentComments(_ vc: CommentsSheetController, from presenter: UIViewController) {
        if let sheet = vc.sheetPresentationController {
            sheet.applyCompatCustomDetent(identifier: "commentsSheet", fraction: 0.70)
            sheet.prefersGrabberVisible = false
            sheet.preferredCornerRadius = 16
            sheet.prefersEdgeAttachedInCompactHeight = true
            sheet.prefersScrollingExpandsWhenScrolledToEdge = false
            if vc.leavesAboveClear { sheet.largestUndimmedDetentIdentifier = sheet.selectedDetentIdentifier }
        }
        vc.onSearch = { [weak self] word, source in self?.search(word, on: source) }
        presenter.present(vc, animated: true)
    }

    func openCompanion(from presenter: UIViewController) {
        let vc = CompanionViewController(store: store)
        if let nav = presenter.navigationController {
            nav.pushViewController(vc, animated: true)
        } else {
            presentModalNavigation(root: vc, from: presenter)
        }
    }

    func openDouyinDMs(from presenter: UIViewController) {
        let vc = DouyinDMInboxViewController(store: store, router: self)
        vc.hidesBottomBarWhenPushed = true
        if let nav = presenter.navigationController {
            nav.pushViewController(vc, animated: true)
        } else {
            presentModalNavigation(root: vc, from: presenter)
        }
    }

    func openAccounts(highlighting mode: ModeID?, from presenter: UIViewController) {
        let vc = AccountAndProxyViewController(store: store, loginMode: mode)
        vc.hidesBottomBarWhenPushed = true
        if let nav = presenter.navigationController {
            nav.pushViewController(vc, animated: true)
        } else {
            presentModalNavigation(root: vc, from: presenter)
        }
    }

    private func presentModalNavigation(root: UIViewController, from presenter: UIViewController) {
        let nav = UINavigationController(rootViewController: root)
        let slideBack = nav.installSlideBackTransition()
        presenter.present(nav, animated: true)
        slideBack.attachPan(to: nav, edgeWidth: 32, shouldBegin: { [weak nav] _ in
            nav?.viewControllers.count == 1
        })
    }

    func switchToSearchTab() {
        shell?.selectTab(.search)
    }

    func openSearch(relatedTo card: MediaCard) {
        shell?.selectTab(.search)
        shell?.searchController?.offerSearches(relatedTo: card)
    }

    func search(_ query: String, on source: ModeID) {
        shell?.selectTab(.search)
        shell?.searchController?.openSearch(query: query, on: source)
        shell?.dismiss(animated: true)
    }

    func switchToTab(_ tab: AppTab) {
        shell?.selectTab(tab, triggerReselectAction: false)
    }

    func registerLongPlayer(_ player: LongPlayerViewController) {
        activeLongPlayer = player
    }

    func restoreLongPlayerFromPiP(_ player: LongPlayerViewController, completion: @escaping (Bool) -> Void) {
        activeLongPlayer = player
        if player.presentingViewController != nil {
            if let top = player.presentedViewController {
                top.dismiss(animated: true) {
                    completion(true)
                }
            } else {
                completion(true)
            }
            return
        }
        guard let shell else {
            completion(false)
            return
        }
        var presenter: UIViewController = shell
        while let presented = presenter.presentedViewController, presented !== player {
            presenter = presented
        }
        if presenter === player {
            completion(true)
            return
        }
        player.installSlideBackTransition()
        presenter.present(player, animated: true) {
            completion(true)
        }
    }

    /// Handles `mydouyin://` deep links (`mydouyin://mode/<mode>[/<channel>]`, `mydouyin://search?q=...`,
    /// `mydouyin://library`, `mydouyin://settings`) for iOS Shortcuts and Share Extensions.
    @discardableResult
    func handleIncomingURL(_ url: URL) -> Bool {
        guard url.scheme?.lowercased() == "mydouyin",
              let components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
            return false
        }
        let host = (components.host ?? "").lowercased()
        let pathParts = components.path
            .split(separator: "/")
            .map { String($0).lowercased() }

        switch host {
        case "mode":
            guard let rawMode = pathParts.first else { return false }
            let mode = ModeID(rawValue: rawMode)
            guard store.isInstalled(mode) else {
                // The app was started by the link: which plugins there are is known once the core answers.
                guard ModeRegistry.shared.installedPlugins == nil else { return false }
                store.selectOnceInstalled(mode)
                shell?.selectTab(.discover, triggerReselectAction: false)
                return true
            }
            store.selectMode(mode)
            if pathParts.count > 1 {
                store.selectChannel(pathParts[1], for: mode)
            }
            shell?.selectTab(.discover, triggerReselectAction: false)
            return true

        case "search":
            shell?.selectTab(.search)
            let query = components.queryItems?
                .first(where: { $0.name == "q" || $0.name == "query" })?
                .value?
                .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if !query.isEmpty {
                shell?.searchController?.openSearch(query: query)
            }
            return true

        case "library":
            shell?.selectTab(.library)
            return true

        case "mine":
            shell?.selectTab(.mine)
            return true

        case "settings":
            shell?.selectTab(.settings)
            return true

        default:
            return false
        }
    }
}
