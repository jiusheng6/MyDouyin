import UIKit

/// What 空降助手 does with a type of segment, as the core's `biliSponsorPolicy` and the desktop name it (#1716).
enum SponsorPolicy: String, CaseIterable, Sendable {
    case auto, manual, mark, off

    var title: String {
        switch self {
        case .auto: return "自动跳过"
        case .manual: return "手动提示"
        case .mark: return "仅标色"
        case .off: return "关闭"
        }
    }
}

/// SponsorBlock's types of segment as 空降助手 shows them, with the colors, names and defaults Android has.
enum SponsorCategory: String, CaseIterable, Sendable {
    case sponsor, selfpromo, interaction, intro, outro, preview, padding, musicOfftopic = "music_offtopic", filler

    var title: String {
        switch self {
        case .sponsor: return "赞助广告"
        case .selfpromo: return "自我推广"
        case .interaction: return "三连提醒"
        case .intro: return "片头"
        case .outro: return "片尾"
        case .preview: return "预告回顾"
        case .padding: return "凑时长"
        case .musicOfftopic: return "非音乐部分"
        case .filler: return "离题闲聊"
        }
    }

    var color: UIColor {
        switch self {
        case .sponsor: return UIColor(hex: 0x00D400)
        case .selfpromo: return UIColor(hex: 0xFFFF00)
        case .interaction: return UIColor(hex: 0xCC00FF)
        case .intro: return UIColor(hex: 0x00FFFF)
        case .outro: return UIColor(hex: 0x0202ED)
        case .preview: return UIColor(hex: 0x008FD6)
        case .padding: return UIColor(hex: 0x9A9A9A)
        case .musicOfftopic: return UIColor(hex: 0xFF9900)
        case .filler: return UIColor(hex: 0x7300FF)
        }
    }

    /// What is done with it until the user picks.
    var defaultPolicy: SponsorPolicy {
        switch self {
        case .sponsor, .intro, .outro: return .auto
        default: return .mark
        }
    }
}

extension AppSettings {
    func sponsorPolicy(_ category: SponsorCategory) -> SponsorPolicy {
        biliSponsorPolicy[category.rawValue].flatMap(SponsorPolicy.init) ?? category.defaultPolicy
    }
}

/// 空降助手 in one player: skips the segments played into, or offers to, as the settings say for their type.
struct SponsorSkipper {
    enum Notice: Equatable {
        /// A skip just made, from `back`.
        case skipped(SponsorCategory, back: Double)
        case offer(SponsorCategory, CoreSkipSegment)

        var title: String {
            switch self {
            case .skipped(let category, _): return "已跳过「\(category.title)」· 撤销"
            case .offer(let category, _): return "跳过「\(category.title)」"
            }
        }

        var seconds: TimeInterval {
            if case .skipped = self { return 5 }
            return 10
        }
    }

    private(set) var notice: Notice?
    private var since = Date.distantPast
    /// The segments skipped, gone back into, or offered and left: each comes up once.
    private var done: Set<String> = []

    /// Where to seek from `position`, nil to play on.
    mutating func tick(at position: Double, segments: [CoreSkipSegment], settings: AppSettings, now: Date = Date()) -> Double? {
        if let shown = notice, now.timeIntervalSince(since) > shown.seconds {
            if case .offer(_, let segment) = shown { done.insert(segment.id) }
            notice = nil
        }
        func playing(_ policy: SponsorPolicy) -> (SponsorCategory, CoreSkipSegment)? {
            for segment in segments where segment.action == "skip" && !done.contains(segment.id)
                && position >= segment.startSec && position < segment.endSec - 0.5 {
                if let category = SponsorCategory(rawValue: segment.category), settings.sponsorPolicy(category) == policy {
                    return (category, segment)
                }
            }
            return nil
        }
        if let (category, segment) = playing(.auto) {
            return skip(segment, category, from: position, now: now)
        }
        if case .skipped = notice { return nil }
        let offer = playing(.manual).map { Notice.offer($0, $1) }
        if offer != notice { (notice, since) = (offer, now) }
        return nil
    }

    /// A tap on the notice: takes the skip back, or makes the one offered.
    mutating func take(at position: Double, now: Date = Date()) -> Double? {
        switch notice {
        case .skipped(_, let back):
            notice = nil
            return back
        case .offer(let category, let segment):
            return skip(segment, category, from: position, now: now)
        case nil:
            return nil
        }
    }

    private mutating func skip(_ segment: CoreSkipSegment, _ category: SponsorCategory, from position: Double, now: Date) -> Double {
        done.insert(segment.id)
        (notice, since) = (.skipped(category, back: position), now)
        return segment.endSec
    }
}
