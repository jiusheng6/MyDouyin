import UIKit

/// 长按主屏图标 (#1998): up to four platforms, the ones last used first, each opening by its `mydouyin://mode/<id>` link.
/// iOS lets no app put icons of its own on the home screen; 快捷指令 can, with the same link.
@MainActor
enum HomeScreenShortcuts {
    static let limit = 4

    nonisolated static func link(to mode: ModeID) -> URL {
        URL(string: "mydouyin://mode/\(mode.rawValue)")!
    }

    static func items(for store: AppStore) -> [UIApplicationShortcutItem] {
        let shown = store.visibleGroups.flatMap(store.visibleModes(in:))
        let recent = store.recentModes.filter(shown.contains)
        return (recent + shown.filter { !recent.contains($0) }).prefix(limit).map { mode in
            UIApplicationShortcutItem(
                type: link(to: mode).absoluteString,
                localizedTitle: mode.label,
                localizedSubtitle: nil,
                icon: UIApplicationShortcutIcon(systemImageName: symbol(for: mode))
            )
        }
    }

    /// The system tints these one colour, so a platform's own icon would be a blob.
    private static func symbol(for mode: ModeID) -> String {
        if mode.group == .liveHub { return "dot.radiowaves.left.and.right" }
        switch mode.content {
        case .shortVideo: return "music.note"
        case .drama: return "film"
        case .video: return "play.tv"
        case .reader: return "book"
        case .audio: return "headphones"
        case .comic: return "book.closed"
        case .feed: return "text.bubble"
        }
    }
}
