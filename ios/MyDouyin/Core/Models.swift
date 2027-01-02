import Foundation
import UIKit

// MARK: - Media Domain Models (matching internal/core contract)

enum MediaAspect: String, Hashable, Sendable {
    case landscape = "16:9"
    case poster = "2:3"
    case portrait = "3:4"
    case vertical = "9:16"
    case square = "1:1"

    var widthToHeight: CGFloat {
        switch self {
        case .landscape: return 16.0 / 9.0
        case .poster: return 2.0 / 3.0
        case .portrait: return 3.0 / 4.0
        case .vertical: return 9.0 / 16.0
        case .square: return 1.0
        }
    }
}

enum ChannelKind: String, Hashable, Sendable {
    case shelves
    case grid
    case shortFeed
    case dramaFeed
    case live
    case books
    case audio
    case sources
    case inbox

    var isImmersiveSwipe: Bool {
        self == .shortFeed || self == .dramaFeed
    }
}

enum SwipeFeedKind: Sendable {
    case shortVideo
    case dramaRecommend
    /// A 抖音 合集, one short video per episode; 自动连播 goes on to the next (#1389).
    case mix(DouyinMix)
    /// Without a `detail` the player opens at once on the card and loads its episodes (#1148);
    /// without a `startEpisode` it starts where the series was left off.
    case dramaBinge(card: MediaCard, detail: MediaDetailData?, startEpisode: Int?)
}

struct ChannelTab: Hashable, Sendable {
    let id: String
    let title: String
    let kind: ChannelKind
}

enum ArtworkMood: String, CaseIterable, Hashable, Sendable {
    case crimsonGold
    case midnightCyan
    case obsidianEmber
    case slateCobalt
    case forestJade
    case violetNoir
    case warmOchre
    case inkPorcelain
    case coralRose
    case indigoMist

    var assetName: String {
        switch self {
        case .crimsonGold: return "art_crimson_gold"
        case .midnightCyan: return "art_midnight_cyan"
        case .obsidianEmber: return "art_obsidian_ember"
        case .slateCobalt: return "art_slate_cobalt"
        case .forestJade: return "art_forest_jade"
        case .violetNoir: return "art_violet_noir"
        case .warmOchre: return "art_warm_ochre"
        case .inkPorcelain: return "art_ink_porcelain"
        case .coralRose: return "art_coral_rose"
        case .indigoMist: return "art_indigo_mist"
        }
    }
}

struct MediaCard: Hashable, Sendable {
    let id: String
    let source: ModeID
    let title: String
    let subtitle: String
    let author: String
    let authorId: String
    let aspect: MediaAspect
    let badge: String
    let categoryTag: String
    let score: String
    let durationSec: Int
    let progressSec: Int
    let episode: Int
    let totalEpisodes: Int
    let isLive: Bool
    let isVertical: Bool
    let viewerCountText: String
    let likeCountText: String
    let commentCountText: String
    let publishedText: String
    let artworkMood: ArtworkMood
    let artworkMonogram: String
    let coverURL: URL?
    /// The core's episode reference (hub history key); 0 when the card has none.
    var ref: Int64 = 0
    /// The core's per-card extras (siteKey, series ids…), sent back on detail and play.
    var extra: [String: JSONValue] = [:]
    var authorAvatarURL: URL? = nil

    /// What a followed 红果 drama or 出品方 has new since the user last opened it: "有新季", "更新至45集" (#1578), "上新2部" (#1707).
    var updateText: String { extra["update"]?.stringValue ?? "" }

    /// The music of a 抖音 post, "" where it is not known (#1886).
    var musicId: String { source == .douyin ? extra["musicId"]?.stringValue ?? "" : "" }

    /// A work of the same IP, as 红果 lists them (#1626).
    var isSameIP: Bool { extra["adaptationKind"]?.stringValue == "same_ip" }

    var progressFraction: CGFloat {
        guard durationSec > 0, progressSec > 0 else { return 0 }
        return min(max(CGFloat(progressSec) / CGFloat(durationSec), 0), 1)
    }

    var formattedDuration: String {
        guard durationSec > 0 else { return "" }
        let h = durationSec / 3600
        let m = (durationSec % 3600) / 60
        let s = durationSec % 60
        if h > 0 {
            return String(format: "%d:%02d:%02d", h, m, s)
        }
        return String(format: "%02d:%02d", m, s)
    }

    /// `badge`, unless it is the video's length, which the cover's bottom right corner shows (#1664).
    var coverBadge: String {
        durationSec > 0 && badge.range(of: #"^\d+(:\d{2}){1,2}$"#, options: .regularExpression) != nil ? "" : badge
    }

    /// The 第六季 a 红果 title names, which tells one work of a series from the next and goes first when the title is cut (#1753).
    var titleSeason: String {
        guard source == .hongguo,
              let match = Self.seasonPattern.matches(in: title, range: NSRange(title.startIndex..., in: title)).last
        else { return "" }
        return (title as NSString).substring(with: match.range)
    }

    private static let seasonPattern = try! NSRegularExpression(pattern: #"第\s*[0-9一二三四五六七八九十百零两]+\s*[季部期辑]"#)

    /// Where a tap on the card goes. Anything playable plays at once; the detail page is reached
    /// from its long-press menu, and episodes and seasons are picked inside the player.
    var destination: CardDestination {
        if isFolder { return .folder }
        let kind = extra["kind"]?.stringValue
        if kind == "user" || id.hasPrefix("user:") { return .creator }
        if source.isTimelineLayout {
            return .post
        }
        if source.isFeedLayout {
            if extra["contentKind"]?.stringValue == "video" { return .player(.longPlayer) }
            return .post
        }
        // A Bilibili post or a plugin's photo note has no stream; only the detail page shows it.
        if kind == "dynamic" || id.hasPrefix("dyn:") || isGalleryNote { return .post }
        if extra["reservationOnly"]?.boolValue == true { return .upcoming }
        return .player(player)
    }

    /// The player for what the card's mode serves.
    var player: PlayerKind {
        switch source.content {
        case .shortVideo: return .shortFeed
        case .drama: return .dramaBinge
        case .reader, .feed: return extra["contentKind"]?.stringValue == "video" ? .longPlayer : .reader
        case .audio: return .audio
        case .comic: return .comic
        case .video: return source.player.playsVertically && !isLive ? .shortFeed : .longPlayer
        }
    }

    /// The cover's width over height a waterfall lays the card out at: the plugin's measured
    /// poster shape, else the card's aspect.
    var coverRatio: CGFloat {
        let measured = extra["posterAspect"].flatMap { value -> Double? in
            if case .double(let d) = value { return d }
            return value.intValue.map(Double.init)
        } ?? 0
        return measured > 0 ? CGFloat(min(max(measured, 0.5), 2)) : aspect.widthToHeight
    }

    /// A book imported from a file (#1478); the core's `fq.BookRef` names them so. 番茄's voices
    /// do not read it.
    var isLocalBook: Bool { source == .fanqie && id.hasPrefix("src:local-txt:") }

    /// A 抖音 图文 post, which the short feed shows (#1388).
    var isPhotoPost: Bool { extra["photoCount"] != nil }

    /// A plugin's photo note (contentKind "gallery"), read through the detail's post body.
    var isGalleryNote: Bool { extra["contentKind"]?.stringValue == "gallery" }

    /// A folder of a drive: it lists cards rather than playing.
    var isFolder: Bool { extra["folder"]?.boolValue == true }

    /// A timeline post (推特) with a video, which its 刷视频 tab can play.
    var isTweetVideo: Bool { source.isTimelineLayout && extra["playable"]?.boolValue == true }

    /// The plugin's token for this card's author, which its author page needs.
    var authorToken: String { extra["authorToken"]?.stringValue ?? "" }

    /// The creator a user card stands for.
    var creatorId: String {
        authorId.isEmpty && id.hasPrefix("user:") ? String(id.dropFirst(5)) : authorId
    }

    /// The episode to open at when nobody picked one: the card's own (history keeps it); nil for a
    /// series the core's detail must name the resume episode of; 0 for a single video.
    var startEpisodeIndex: Int? {
        if episode > 0 { return episode - 1 }
        return totalEpisodes > 1 ? nil : 0
    }
}

/// A post as the detail page reads it: pictures and text blocks in order.
struct MediaPostBody: Hashable, Sendable {
    enum Block: Hashable, Sendable {
        /// `index` is the picture's place in `images`; `ratio` is width over height, 0 when unknown.
        case image(index: Int, ratio: Double)
        /// kind is paragraph, heading or quote.
        case text(kind: String, text: String)
    }

    let title: String
    let images: [URL]
    let blocks: [Block]

    /// A photo note: pictures first, then its text (as plugins send it), not an article with
    /// pictures between paragraphs.
    var isPhotoNote: Bool {
        guard case .image? = blocks.first else { return false }
        let firstText = blocks.firstIndex { if case .text = $0 { return true } else { return false } } ?? blocks.count
        return !blocks[firstText...].contains { if case .image = $0 { return true } else { return false } }
    }

    /// The first picture's width over height; 0 when unknown.
    var leadRatio: Double {
        if case .image(_, let ratio)? = blocks.first { return ratio }
        return 0
    }
}

/// How a list draws a card, from what its mode serves and the card's shape, so a plugin's cards
/// look like the built-in cards of the same kind.
enum CardPresentation: Equatable {
    case shortVideo, poster, landscape, liveRoom, bookRow, audioRow, feedRow

    static func of(_ source: ModeID, aspect: MediaAspect?) -> CardPresentation {
        switch source.content {
        case .shortVideo: return .shortVideo
        case .drama, .comic: return .poster
        case .reader: return .bookRow
        case .feed: return .feedRow
        case .audio: return .audioRow
        case .video:
            // 聚合直播's rooms carry a streamer and viewers; other live cards are plain channels.
            if source == .live { return .liveRoom }
            // A video community's uploads are wide; a note community (waterfall) has portrait covers.
            if aspect == .landscape || (source.group == .videoCommunity && !source.isWaterfallLayout) { return .landscape }
            return .poster
        }
    }
}

extension MediaCard {
    var presentation: CardPresentation { .of(source, aspect: aspect) }

    /// What to search for more like this short video, the likeliest first: Douyin's words, its tags, its author (#1491).
    var relatedSearches: [String] {
        (extra["relatedSearches"]?.arrayValue ?? []).compactMap(\.stringValue)
    }

    /// When and where a short video was posted, "昨天 22:15 · 广东"; what is unknown is left out (#1467, #1966).
    var postedText: String {
        let at = extra["publishedAt"]?.intValue ?? 0
        let day = at > 0 ? MediaFormat.postedAgo(Date(timeIntervalSince1970: TimeInterval(at))) : publishedText
        return [day, extra["ipLabel"]?.stringValue ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    /// 抖音's words that AI made a video or may have, as "作者声明：内容由 AI 生成"; "" for none (#1685).
    var aiNotice: String { extra["aiNotice"]?.stringValue ?? "" }
}

enum CardDestination: Equatable {
    case player(PlayerKind)
    case creator
    case folder
    case post
    /// A drama announced but not out: nothing to play yet.
    case upcoming
}

enum PlayerKind: Equatable {
    case shortFeed, dramaBinge, longPlayer, reader, audio, comic
}

enum ComicReadingMode: String, CaseIterable, Hashable, Sendable {
    case webtoon
    case pagedLTR
    case pagedRTL

    var label: String {
        switch self {
        case .webtoon: return "条漫"
        case .pagedLTR: return "左开"
        case .pagedRTL: return "右开"
        }
    }
}

struct MediaShelf: Hashable, Sendable {
    let id: String
    let title: String
    let subtitle: String
    let aspect: MediaAspect
    let items: [MediaCard]

    /// The next page's shelves after `shown`: one there already takes the new cards, the rest go below.
    static func merging(_ next: [MediaShelf], into shown: [MediaShelf]) -> [MediaShelf] {
        var merged = shown
        for shelf in next {
            guard let index = merged.firstIndex(where: { $0.id == shelf.id && $0.title == shelf.title }) else {
                merged.append(shelf)
                continue
            }
            let base = merged[index]
            let seen = Set(base.items.map { "\($0.source.rawValue)/\($0.id)" })
            let fresh = shelf.items.filter { !seen.contains("\($0.source.rawValue)/\($0.id)") }
            merged[index] = MediaShelf(
                id: base.id, title: base.title, subtitle: base.subtitle, aspect: base.aspect, items: base.items + fresh
            )
        }
        return merged
    }
}

struct FeedSnapshot: Hashable, Sendable {
    let mode: ModeID
    let channelId: String
    let hero: MediaCard?
    let filterChips: [String]
    let shelves: [MediaShelf]
    let gridItems: [MediaCard]
}

struct EpisodeItem: Hashable, Sendable {
    let index: Int
    let id: String
    let title: String
    let durationSec: Int
    let isCurrent: Bool
    let badge: String
    /// A plugin's episode as the core words it, 第2季 第1集, and without its season; "" where it has none.
    var label: String = ""
    var shortTitle: String = ""

    /// The number alone does not say which episode this is: its season counts from 1 again.
    var hasSeason: Bool { label != shortTitle }
}

struct MediaRoute: Hashable, Sendable {
    let id: String
    let name: String
    let qualityHint: String
    let episodes: [EpisodeItem]
}

struct SeasonItem: Hashable, Sendable {
    let seasonNumber: Int
    let label: String
    let title: String
    let episodeCount: Int
    let score: String
    let ratingCountText: String
    let heatValueText: String
    let heatLabel: String
    let collectCountText: String
    let description: String
    let mood: ArtworkMood
    let monogram: String
    let episodes: [EpisodeItem]
    /// Upstream series id when backed by the live Go core; empty for bundled sample data.
    var seriesId: String = ""
    var coverURL: URL? = nil
    var isUpcoming: Bool = false
    var statusText: String = ""
}

struct CastMember: Hashable, Sendable {
    let id: String
    let name: String
    let role: String
    let mood: ArtworkMood
    var followed: Bool
}

struct DetailProducer: Hashable, Sendable {
    /// Leads a 出品方's author id.
    static let idPrefix = "producer:"
    let id: String
    let name: String
}

struct MediaDetailData: Hashable, Sendable {
    let card: MediaCard
    let seriesTitle: String
    let seriesMeta: String
    let studioName: String
    let description: String
    let year: String
    let area: String
    let tags: [String]
    let actors: [String]
    let castMembers: [CastMember]
    let seasons: [SeasonItem]
    let activeSeasonIndex: Int
    let originalNovelCard: MediaCard?
    let routes: [MediaRoute]
    let resumeRouteId: String
    let resumeEpisodeIndex: Int
    let resumePositionSec: Int
    let collected: Bool
    let followed: Bool
    let related: [MediaCard]
    let comments: [CommentItem]
    /// A post's readable body (a plugin's photo note, a Bilibili article); nil for videos.
    var postBody: MediaPostBody? = nil
    /// The 出品方 of a 红果 drama, whose page is a creator feed (#1651).
    var producer: DetailProducer? = nil

    /// The card that plays `season`: this detail's own when the season is the one it describes.
    func card(for season: SeasonItem) -> MediaCard {
        guard !season.seriesId.isEmpty, season.seriesId != card.id else { return card }
        return MediaCard(
            id: season.seriesId,
            source: card.source,
            title: season.title.isEmpty ? card.title : season.title,
            subtitle: season.statusText,
            author: card.author,
            authorId: card.authorId,
            aspect: card.aspect,
            badge: season.label,
            categoryTag: card.categoryTag,
            score: season.score.isEmpty ? card.score : season.score,
            durationSec: card.durationSec,
            progressSec: 0,
            episode: 1,
            totalEpisodes: max(season.episodeCount, 1),
            isLive: false,
            isVertical: card.isVertical,
            viewerCountText: "",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: season.mood,
            artworkMonogram: season.monogram,
            coverURL: season.coverURL ?? card.coverURL
        )
    }
}

struct CreatorProfile: Hashable, Sendable {
    let id: String
    let source: ModeID
    let name: String
    let handle: String
    let location: String
    let signature: String
    let followersText: String
    let likesText: String
    let worksCountText: String
    let followed: Bool
    let liveRoomCard: MediaCard?
    let artworkMood: ArtworkMood
    var works: [MediaCard]
    var followingText: String = ""
    /// `signature` in runs, those that name an account with whom they open; empty when it names nobody (#1977).
    var signatureRuns: [SignatureRun] = []
    /// What the account shows of itself: 女·20岁, its region, school and verification (#1979).
    var tags: [String] = []
}

struct SignatureRun: Hashable, Sendable {
    let text: String
    /// The account an @某人 names, "" for plain text.
    let authorId: String
}

struct CommentReplyItem: Hashable, Sendable {
    let id: String
    let author: String
    let text: String
    let timeText: String
    var avatarURL: URL? = nil
    var avatarMood: ArtworkMood = .slateCobalt
    var replyTo: String = ""
    var replyToReplyId: String = ""
    var location: String = ""
    var likeCount: Int = 0
    var liked: Bool = false
    var imageURLs: [URL] = []
    var segments: [CommentSegment] = []
    var translatable: Bool = false
}

/// A run of a comment's text as the site marks it up; a comment without any keeps `segments` empty
/// and is drawn from its plain `text`.
struct CommentSegment: Hashable, Sendable {
    enum Kind: String, Sendable {
        case text, emote, mention, url, search
    }

    let kind: Kind
    let text: String
    /// An emote's picture or a link's address.
    var url: URL? = nil
    /// Emote display size hint from upstream (`1` = inline face, `2` = large sticker, `0` = auto).
    var size: Int = 0
}

/// A tab of the comment emote panel. In a `isText` tab (kaomoji) the emotes have no picture.
struct EmotePackageItem: Hashable, Sendable {
    let id: String
    let title: String
    var iconURL: URL? = nil
    var isText: Bool = false
    let emotes: [EmoteItem]
}

struct EmoteItem: Hashable, Sendable {
    let text: String
    var url: URL? = nil
}

struct CommentItem: Hashable, Sendable {
    let id: String
    let author: String
    let location: String
    let text: String
    let timeText: String
    var likeCount: Int
    var liked: Bool
    let isPinned: Bool
    var replies: [CommentReplyItem]
    let avatarMood: ArtworkMood
    var avatarURL: URL? = nil
    var imageURLs: [URL] = []
    var replyCount: Int = 0
    var level: Int = 0
    var isVIP: Bool = false
    var isAuthor: Bool = false
    var replyTo: String = ""
    var replyToReplyId: String = ""
    var score: String = ""
    var segments: [CommentSegment] = []
    var translatable: Bool = false
}

struct ReadChapterImage: Hashable, Sendable {
    let index: Int
    let url: URL
    /// Height over width (0 when unknown).
    let ratio: Double
}

struct ReadChapterData: Hashable, Sendable {
    let bookId: String
    let bookTitle: String
    let author: String
    let chapterIndex: Int
    let totalChapters: Int
    let title: String
    let wordCount: Int
    let paragraphs: [String]
    let tocTitles: [String]
    var itemId: String = ""
    var prevItemId: String = ""
    var nextItemId: String = ""
    /// The paragraph to scroll to when the chapter opens.
    var resumeParagraph: Int = 0
    /// A paid chapter the core could not read; `notice` says why.
    var locked: Bool = false
    var notice: String = ""
    var images: [ReadChapterImage] = []
    /// "已完结" or "连载中" when the source reports it; empty when unknown (#1319).
    var bookStatus: String = ""
}

struct AudioTrackState: Hashable, Sendable {
    let card: MediaCard
    let trackTitle: String
    let albumTitle: String
    let anchor: String
    var isPlaying: Bool
    var currentSec: Int
    let durationSec: Int
    var speed: Float
    let transcriptLines: [String]
    let playlist: [EpisodeItem]
    var currentIndex: Int

    var progress: CGFloat {
        guard durationSec > 0 else { return 0 }
        return min(max(CGFloat(currentSec) / CGFloat(durationSec), 0), 1)
    }
}

struct SearchSectionData: Hashable, Sendable {
    let id: String
    let source: ModeID
    let title: String
    let items: [MediaCard]
    /// Why this mode's search failed; empty when it did not.
    var errorMessage: String = ""
    var errorCode: String = ""
    /// The verification the error asks for, which this device can show itself (#1748).
    var verify: CoreVerifyChallenge?
    var nextCursor: String = ""
    /// Fetches the search's other sections, which come after these (#1690).
    var restCursor: String = ""
}

struct TvboxSourceItem: Hashable, Sendable {
    let id: String
    let name: String
    let kindLabel: String
    let url: String
    let active: Bool
}

struct CompanionDevice: Hashable, Sendable {
    let id: String
    let name: String
    let host: String
    let port: Int
    let version: String
    let online: Bool
    let active: Bool
    let capabilities: [String]
    let lastSyncText: String
}

// MARK: - Core-backed paging, MyTV, playback and companion

struct FilterOptionItem: Hashable, Sendable {
    let value: String
    let label: String
}

struct FilterGroupItem: Hashable, Sendable {
    let key: String
    let label: String
    let options: [FilterOptionItem]
}

struct PagedFeedResult: Hashable, Sendable {
    let snapshot: FeedSnapshot
    let filters: [FilterGroupItem]
    let nextCursor: String
    let hasMore: Bool
    /// Reads the items before these, in a list opened part way down; "" at its top.
    var prevCursor: String = ""
    /// Why the items did not come when the hero did.
    var itemsError: CoreErrorDetail?
}

struct PagedCommentResult: Hashable, Sendable {
    let items: [CommentItem]
    let nextCursor: String
    let hasMore: Bool
    var canPost: Bool = false
    /// Whether the site takes a like for these comments and their replies; without it the hearts only count.
    var canLike: Bool = false
    var totalCount: Int = 0
    var searchWord: String = ""
}

struct LiveChannelItem: Hashable, Sendable {
    let id: String
    let name: String
    let logoURL: URL?
    let streamURLs: [String]
}

struct LiveGroupItem: Hashable, Sendable {
    let name: String
    let channels: [LiveChannelItem]
}

struct DiskEntryItem: Hashable, Sendable {
    /// A playable MyTV id (`remote:<disk>` + path).
    let id: String
    let name: String
    let path: String
    let isDirectory: Bool
    let isVideo: Bool
    let sizeBytes: Int64
    let coverURL: URL?
}

enum PlayStreamKind: String, Hashable, Sendable {
    case hls
    case dash
    case progressive
}

struct PlayOptionItem: Hashable, Sendable {
    let id: String
    let label: String
    let active: Bool
    /// On a 合集 route, the playing video's number in it, 0 for unknown (#1687).
    var episode = 0
}

struct SubtitleTrackItem: Hashable, Sendable {
    let id: String
    let label: String
    let language: String
    /// Carries the core token, so a player can fetch it without headers.
    let url: URL?
    let isSRT: Bool
    let bilingual: Bool
}

struct ChapterMarkerItem: Hashable, Sendable {
    let title: String
    let startSec: Int
    let endSec: Int
}

struct DanmakuSourceInfo: Hashable, Sendable {
    let supported: Bool
    let isLive: Bool
    /// For `CoreClient.danmaku(endpoint:segment:)`.
    let endpoint: String
    /// For `CoreClient.danmakuWebSocket(wsEndpoint:)`.
    let wsEndpoint: String
}

struct PlayActionState: Hashable, Sendable {
    var canLike: Bool
    var liked: Bool
    var canCollect: Bool
    var collected: Bool
    var canFollow: Bool
    var followed: Bool
    var coined: Bool = false
    var likeCount: Int
    var coinCount: Int = 0
    var favoriteCount: Int = 0
    var shareCount: Int = 0
    var commentCount: Int
}

/// What POST /api/v1/play/interact does to a card; the raw value is the core's `action`.
enum PlayAction: String, Codable, Sendable, CaseIterable {
    case like, collect, follow, coin, triple, dislike

    /// The `on` sent to the core: toggles flip the current state, one-shot actions are always on.
    func on(from state: PlayActionState) -> Bool {
        switch self {
        case .like: !state.liked
        case .collect: !state.collected
        case .follow: !state.followed
        case .coin, .triple, .dislike: true
        }
    }

    /// Whether the core's actions for a card from `source` offer this. B 站 coins and 三连 go
    /// where its likes go: a video, not a season.
    func isOffered(by state: PlayActionState, source: ModeID) -> Bool {
        switch self {
        case .like: state.canLike
        case .collect: state.canCollect
        case .follow: state.canFollow
        case .coin, .triple: source == .bili && state.canLike
        case .dislike: source == .douyin
        }
    }

    func toast(on: Bool) -> String {
        switch self {
        case .like: on ? "已点赞" : "已取消点赞"
        case .collect: on ? "已加入收藏" : "已移出收藏"
        case .follow: on ? "已关注" : "已取消关注"
        case .coin: "已投 1 枚硬币"
        case .triple: "已一键三连"
        case .dislike: "已隐藏这条视频，作者的其他视频仍会出现"
        }
    }
}

struct PlaySessionData: Hashable, Sendable {
    let sessionId: String
    let card: MediaCard
    let authorAvatarURL: URL?
    let streamURL: URL?
    let streamKind: PlayStreamKind
    let headers: [String: String]
    let audioURL: URL?
    /// Linear gain toward the loudness target; 1 when the core sent none.
    let volumeGain: Float
    let aspectRatio: CGFloat
    let durationSec: Int
    let resumePositionSec: Int
    var skipIntroSec: Int
    var skipOutroSec: Int
    /// The user sets the two for the title (#1745).
    var canSetSkip = false
    let qualities: [PlayOptionItem]
    let audioQualities: [PlayOptionItem]
    var audioTracks: [PlayOptionItem] = []
    let routes: [PlayOptionItem]
    let episodes: [EpisodeItem]
    let currentEpisodeIndex: Int
    let chapters: [ChapterMarkerItem]
    let subtitles: [SubtitleTrackItem]
    let danmaku: DanmakuSourceInfo
    var actions: PlayActionState
    let nextCard: MediaCard?
    /// A 图文 post's pictures (#1388); the stream is the music under them.
    var photoURLs: [URL] = []
    /// What 空降助手 may skip or color (#1716).
    var skipSegments: [CoreSkipSegment] = []
    /// A live room's page on its site, to share; where its stream comes from, and "flv" or "hls" as sent (#1944).
    var webURL = ""
    var streamHost = ""
    var streamProtocol = ""
    /// Where who is on mic in the live room comes from (#1973), "" where the platform does not tell.
    var liveGuestsEndpoint = ""
}

struct CompanionStatusSnapshot: Hashable, Sendable {
    let paired: Bool
    let online: Bool
    let activePeerId: String
    let activePeerName: String
    let capabilities: [String]
    let devices: [CompanionDevice]
}

// MARK: - Settings & App Appearance

enum AppAppearanceMode: String, CaseIterable, Sendable {
    case system
    case light
    case dark

    var label: String {
        switch self {
        case .system: return "跟随系统"
        case .light: return "极净瓷白"
        case .dark: return "纯黑黑洞"
        }
    }

    var interfaceStyle: UIUserInterfaceStyle {
        switch self {
        case .system: return .unspecified
        case .light: return .light
        case .dark: return .dark
        }
    }

    /// Concrete Light/Dark style for modal sheets presented over always-dark player/detail
    /// stages so `.system` follows the device appearance instead of inheriting `.dark`.
    @MainActor
    var resolvedInterfaceStyle: UIUserInterfaceStyle {
        switch self {
        case .light: return .light
        case .dark: return .dark
        case .system:
            if let windowScene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first {
                if let winStyle = windowScene.keyWindow?.overrideUserInterfaceStyle, winStyle != .unspecified {
                    return winStyle
                }
                let sceneStyle = windowScene.traitCollection.userInterfaceStyle
                if sceneStyle != .unspecified {
                    return sceneStyle
                }
            }
            return UITraitCollection.current.userInterfaceStyle == .dark ? .dark : .light
        }
    }
}

enum VideoScaleOption: String, CaseIterable, Sendable {
    case fitCenter = "自适应居中"
    case fitTop = "置顶自适应"
    case cropZoom = "铺满裁剪"
    case stretchFill = "拉伸填满"

    /// How a feed shows a video under this setting: 铺满裁剪 is for portrait ones, and cuts most of a landscape one away (#1461).
    func applied(toLandscape landscape: Bool) -> VideoScaleOption {
        self == .cropZoom && landscape ? .fitCenter : self
    }
}

enum ReaderPaperTheme: String, CaseIterable, Sendable {
    case warmPaper = "暖纸"
    case sageEye = "护眼"
    case oledInk = "黑洞"
}

enum LiveGridLayout: String, CaseIterable, Sendable {
    case single = "1×1 单屏"
    case split = "1+2 主辅"
    case quad = "2×2 四宫格"
}

/// 跳过广告带货 (#1373), as the desktop has it: whether 推荐 and App 推荐 leave out ads, shopping and sponsored
/// videos too, and whether 精选 does as well. 屏蔽关键词 (#1479) go for all three, whatever the rest says.
struct DouyinAdRules: Hashable, Sendable {
    var skips = false
    var enhanced = false
    var inPicks = false
    var keywords: [String] = []
    /// 过滤图文 (#1681).
    var skipsPhotos = false

    /// Adds what was typed, one word or several with commas between them, as the core's CleanKeywords does.
    mutating func addKeywords(_ typed: String) {
        for word in typed.components(separatedBy: CharacterSet(charactersIn: ",，、;；\r\n")).map({ $0.trimmingCharacters(in: .whitespaces) })
        where !word.isEmpty && !keywords.contains(where: { $0.caseInsensitiveCompare(word) == .orderedSame }) {
            keywords.append(word)
        }
    }

    /// Whether the 抖音 list `channelId` leaves `card` out, by its words and the marks the core put on it.
    func leavesOut(_ card: MediaCard, of channelId: String) -> Bool {
        guard card.source == .douyin, ["recommend", "app", "picks"].contains(channelId) else { return false }
        if keywords.contains(where: { card.title.range(of: $0, options: .caseInsensitive) != nil || card.author.range(of: $0, options: .caseInsensitive) != nil }) {
            return true
        }
        if skipsPhotos, channelId != "picks", card.isPhotoPost { return true }
        guard skips, inPicks || channelId != "picks" else { return false }
        return card.extra["ad"]?.boolValue == true || enhanced && card.extra["commerce"]?.boolValue == true
    }
}

/// 推荐画幅 (#1583): which shape of video 抖音's 推荐 and App 推荐 keep.
enum DouyinOrient: String, CaseIterable, Sendable {
    case all, portrait, landscape

    var title: String {
        switch self {
        case .all: return "不限"
        case .portrait: return "仅竖屏"
        case .landscape: return "仅横屏"
        }
    }

    /// A live room, a square video and one of no known size always stay.
    func leavesOut(_ card: MediaCard, of channelId: String) -> Bool {
        guard self != .all, card.source == .douyin, ["recommend", "app"].contains(channelId), !card.isLive,
              let width = card.extra["videoWidth"]?.intValue, let height = card.extra["videoHeight"]?.intValue else { return false }
        return self == .portrait ? width > height : height > width
    }
}

/// 搜索默认范围 (#2026): where a search starts when 搜索 is come to from another tab.
enum SearchScope: String, CaseIterable, Sendable {
    case all
    case currentMode

    var title: String { self == .all ? "全局搜索" : "当前所在平台" }
}

/// 默认清晰度 (#1577): the quality videos and live rooms start in. The raw value is the label the core matches, "" for
/// each platform's own pick.
enum DefaultQuality: String, CaseIterable, Sendable {
    case automatic = ""
    case high = "1080P"
    case medium = "720P"
    case low = "480P"

    var title: String {
        switch self {
        case .automatic: return "自动"
        case .high: return "高（1080P）"
        case .medium: return "中（720P）"
        case .low: return "低（480P）"
        }
    }
}

struct AppSettings: Hashable, Sendable {
    var appearance: AppAppearanceMode = .system
    var oledAmbientGlow: Bool = true
    var shortVideoScale: VideoScaleOption = .fitCenter
    /// Picture rotation and mirror for this device's player; kept by the app, not the core.
    var videoRotation: VideoRotation = .normal
    var videoMirror: VideoMirror = .none
    /// The swipe feed leaves out the author, date and title, its right rail staying (#1673). Kept by the app, not the core.
    var hidesShortCaption: Bool = false
    /// 红果隐藏进度条: no progress bar over a drama but while it is paused (#1711). Kept by the app, not the core.
    var hidesHongguoProgress: Bool = false
    /// 暂停时显示居中播放图标: off, a paused short video or drama is the picture alone (#1960). Kept by the app, not the core.
    var showsPauseIcon: Bool = true
    /// B 站's home leaves out the banner, whose videos join the grid, and 继续观看; no platform's 热搜 shows in search
    /// (#1956). Kept by the app, not the core.
    var hidesBiliBanner: Bool = false
    var hidesBiliResume: Bool = false
    var hidesHotSearch: Bool = false
    /// Kept by the app, not the core.
    var searchScope: SearchScope = .currentMode
    /// 左滑进入作者主页 over 抖音's videos; off, sideways drags there scrub (#1689). Kept by the app, not the core.
    var leftSwipeOpensAuthor: Bool = true
    var defaultMode: ModeID = .douyin
    var autoplayNext: Bool = true
    /// `autoplayNext` for 红果's dramas, a switch of its own (#2027). Kept by the app, not the core.
    var dramaAutoplayNext: Bool = true
    /// 随机连播: `autoplayNext` picks the next B 站 or YouTube video of a list at random, not in order (#1742).
    var autoNextShuffle: Bool = false
    /// 单视频循环: each 抖音 video plays over until swiped past, whatever `autoplayNext` is (#1974).
    var douyinLoopSingle: Bool = false
    /// Whether what ends in `mode` goes on to the next.
    func autoplaysNext(in mode: ModeID) -> Bool { mode.content == .drama ? dramaAutoplayNext : autoplayNext }

    mutating func setAutoplaysNext(_ on: Bool, in mode: ModeID) {
        if mode.content == .drama { dramaAutoplayNext = on } else { autoplayNext = on }
    }
    var skipIntroOutro: Bool = true
    var loudnessNorm: Bool = true
    var defaultSpeed: Float = 1.0
    var defaultQuality: DefaultQuality = .automatic
    var sleepTimerMinutes: Int? = nil

    var danmakuEnabled: Bool = true
    var danmakuDensity: Float = 0.6
    var danmakuFontScale: Float = 1.0
    var danmakuOpacity: Float = 0.85
    var danmakuArea: Float = 0.35
    /// 弹幕位置 (#1639, #1700): 推荐's danmaku start at the top of the screen, behind the top tabs, rather than under them.
    var danmakuBehindHeader: Bool = false
    /// 抖音's notice that AI made a video shows under its caption (#1698).
    var showsAINotice: Bool = false

    var subtitlesEnabled: Bool = true
    var subtitlesBilingual: Bool = true
    var subtitleFontScale: Float = 1.0

    var preferredQuality: String = "智能"
    var biliAudioTier: String = "无损（跳过杜比）"
    /// B站空降助手 (#1716), its server, and the `SponsorPolicy` picked by `SponsorCategory`.
    var biliSponsor: Bool = false
    var biliSponsorServer: String = ""
    var biliSponsorPolicy: [String: String] = [:]
    /// 播放时携带 YouTube 登录态 (#1349).
    var youtubeSignedPlay: Bool = true
    /// TikTok's and YouTube's captions and comments show in Chinese without a tap on each (#1651).
    var autoTranslate: Bool = false
    static let translatedModes: Set<ModeID> = [.tiktok, .youtube]

    func autoTranslates(_ mode: ModeID) -> Bool { autoTranslate && Self.translatedModes.contains(mode) }
    /// 无痕模式 (#1645): plays leave no record and 继续观看 hides what is there until it is off again.
    var incognito: Bool = false
    /// The platforms, by mode ID, where 无痕模式 differs from `incognito`; change one with `setIncognito`.
    var incognitoSources: [String: Bool] = [:]

    func isIncognito(_ mode: ModeID) -> Bool { incognitoSources[mode.rawValue] ?? incognito }

    /// Switches 无痕模式 for `mode` alone. Back at the main switch's state, it follows that again.
    mutating func setIncognito(_ on: Bool, for mode: ModeID) {
        incognitoSources[mode.rawValue] = on == incognito ? nil : on
    }
    var skipLiveInShortFeed: Bool = false
    /// 抖音's top tabs left out, by channel ID; one always stays (#1342).
    var hiddenDouyinChannels: [String] = []
    /// 抖音's top tabs as the user arranged them, 私信 too, and whether 私信 is left out (#1708). Kept by the app,
    /// not the core, which knows no such tab.
    var douyinTabOrder: [String] = []
    var hidesDouyinInbox: Bool = false
    /// Authors 推荐 and App 推荐 leave out (#1373).
    var douyinBlockedAuthors: [CoreBlockedAuthor] = []
    var douyinAds = DouyinAdRules()
    /// Kept by the app, not the core.
    var douyinOrient: DouyinOrient = .all
    var tiktokRegion: String = "US"
    var overseasProxyURL: String = "http://127.0.0.1:7890"
    var tvboxUseProxy: Bool = false
    /// MyTV's tabs leave out 网盘 (#1152).
    var hideTVBoxDisk: Bool = false
    var hiddenModes: Set<ModeID> = []
    var newModesDisabled: Bool = false

    var readerPaperTheme: ReaderPaperTheme = .warmPaper
    var readerFontSize: CGFloat = 18
    var readerAutoScrollWPM: Int = 0

    /// 小红书's note and comment text, in percent of the app's own size (#1450).
    var xhsTextPercent: Int = 100
    static let xhsTextPercents = 80...200

    /// How much larger than usual `mode`'s notes and comments are written; 1 for a mode without the setting.
    func textScale(for mode: ModeID) -> CGFloat {
        mode.hasTextSize ? CGFloat(xhsTextPercent) / 100 : 1
    }

    /// 小红书's 发现 cards, in percent of their usual size (#1450).
    var xhsBrowsePercent: Int = 100
    static let xhsBrowsePercents = 50...200

    /// How much larger than usual `mode`'s waterfall shows its cards, with fewer columns to match; 1 for a mode without the setting.
    func browseScale(for mode: ModeID) -> CGFloat {
        mode.hasTextSize ? CGFloat(xhsBrowsePercent) / 100 : 1
    }
}

// MARK: - Formatting Helpers

enum MediaFormat {
    static func clock(_ totalSeconds: Int) -> String {
        let clamped = max(0, totalSeconds)
        let h = clamped / 3600
        let m = (clamped % 3600) / 60
        let s = clamped % 60
        if h > 0 {
            return String(format: "%d:%02d:%02d", h, m, s)
        }
        return String(format: "%02d:%02d", m, s)
    }

    /// `date` as 小红书 and the Android app put it: 刚刚, 5 分钟前, 3 小时前, 昨天 22:15, 2 to 5 天前, then the day,
    /// 12-20 within the year. Days go by the calendar, so last night is 昨天 at any hour (#1966).
    static func postedAgo(_ date: Date, now: Date = Date(), timeZone: TimeZone = .current) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = timeZone
        let at = calendar.dateComponents([.year, .month, .day, .hour, .minute], from: date)
        let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: date), to: calendar.startOfDay(for: now)).day ?? 0
        let minutes = Int(now.timeIntervalSince(date)) / 60
        let day = String(format: "%02d-%02d", at.month ?? 0, at.day ?? 0)
        switch days {
        case 0... where minutes < 1: return "刚刚"
        case 0... where minutes < 60: return "\(minutes) 分钟前"
        case 0: return "\(minutes / 60) 小时前"
        case 1: return String(format: "昨天 %02d:%02d", at.hour ?? 0, at.minute ?? 0)
        case 2...5: return "\(days) 天前"
        default: return at.year == calendar.component(.year, from: now) ? day : "\(at.year ?? 0)-\(day)"
        }
    }

    static func compactCount(_ value: Int) -> String {
        if value >= 100_000_000 {
            let v = Double(value) / 100_000_000.0
            return String(format: "%.1f亿", v).replacingOccurrences(of: ".0亿", with: "亿")
        }
        if value >= 10_000 {
            let v = Double(value) / 10_000.0
            return String(format: "%.1f万", v).replacingOccurrences(of: ".0万", with: "万")
        }
        return "\(value)"
    }

    /// Formats a Go core timestamp ("2026-12-09 12:41") into Bilibili's compact comment date ("12月9日" or "2025年12月9日").
    static func shortCommentDate(_ raw: String, now: Date = Date()) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count >= 10 else { return trimmed }
        let parts = trimmed.prefix(10).split(separator: "-")
        guard parts.count == 3,
              let year = Int(parts[0]),
              let month = Int(parts[1]),
              let day = Int(parts[2]) else {
            return trimmed
        }
        let currentYear = Calendar.current.component(.year, from: now)
        if year == currentYear {
            return "\(month)月\(day)日"
        }
        return "\(year)年\(month)月\(day)日"
    }

    /// Formats a Go core timestamp ("2026-12-13 10:52") into Douyin's compact comment time
    /// ("今天 10:52", "昨天 10:52", "12-09", or "2025-12-09"); passes through already-relative text.
    static func douyinCommentTime(_ raw: String, now: Date = Date()) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count >= 10 else { return trimmed }
        let datePart = String(trimmed.prefix(10))
        let parts = datePart.split(separator: "-")
        guard parts.count == 3,
              let year = Int(parts[0]),
              let month = Int(parts[1]),
              let day = Int(parts[2]) else {
            return trimmed
        }
        let timeSuffix: String
        if trimmed.count >= 16 {
            timeSuffix = String(trimmed.dropFirst(11).prefix(5))
        } else {
            timeSuffix = ""
        }
        let cal = Calendar.current
        var comps = DateComponents()
        comps.year = year
        comps.month = month
        comps.day = day
        if let date = cal.date(from: comps) {
            if cal.isDate(date, inSameDayAs: now) {
                return timeSuffix.isEmpty ? "今天" : "今天 \(timeSuffix)"
            }
            if let yesterday = cal.date(byAdding: .day, value: -1, to: now), cal.isDate(date, inSameDayAs: yesterday) {
                return timeSuffix.isEmpty ? "昨天" : "昨天 \(timeSuffix)"
            }
        }
        let currentYear = cal.component(.year, from: now)
        if year == currentYear {
            return String(format: "%02d-%02d", month, day)
        }
        return String(format: "%04d-%02d-%02d", year, month, day)
    }
}
