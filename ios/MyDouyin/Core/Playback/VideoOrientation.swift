import UIKit

/// Picture rotation for the player surface, independent of the screen orientation lock.
enum VideoRotation: String, CaseIterable, Sendable {
    case normal = "默认方向"
    case clockwise90 = "顺时针旋转 90°"
    case rotate180 = "旋转 180°"
    case counterclockwise90 = "逆时针旋转 90°"

    var radians: CGFloat {
        switch self {
        case .normal: return 0
        case .clockwise90: return .pi / 2
        case .rotate180: return .pi
        case .counterclockwise90: return -.pi / 2
        }
    }

    var swapsDimensions: Bool {
        self == .clockwise90 || self == .counterclockwise90
    }
}

enum VideoMirror: String, CaseIterable, Sendable {
    case none = "不镜像"
    case horizontal = "水平镜像"
    case vertical = "垂直镜像"

    var scaleX: CGFloat { self == .horizontal ? -1 : 1 }
    var scaleY: CGFloat { self == .vertical ? -1 : 1 }
}

struct VideoOrientation: Hashable, Sendable {
    var rotation: VideoRotation = .normal
    var mirror: VideoMirror = .none

    static let `default` = VideoOrientation()

    var isDefault: Bool { self == .default }

    /// Turned, then mirrored as it shows on screen, as on the desktop.
    var transform: CGAffineTransform {
        CGAffineTransform(rotationAngle: rotation.radians)
            .concatenating(CGAffineTransform(scaleX: mirror.scaleX, y: mirror.scaleY))
    }

    /// Menu title when a non-default orientation is active.
    var menuTitle: String {
        if isDefault { return "画面方向" }
        return "画面方向 · \(rotation == .normal ? mirror.rawValue : rotation.rawValue)"
    }

    /// Shared "画面方向" submenu for the long player's more button.
    @MainActor static func menu(store: AppStore, onPick: @escaping () -> Void) -> UIMenu {
        let current = store.videoOrientation
        let rotations = VideoRotation.allCases.map { rotation in
            UIAction(title: rotation.rawValue, state: current.rotation == rotation ? .on : .off) { _ in
                store.settings.videoRotation = rotation
                onPick()
            }
        }
        let mirrors = VideoMirror.allCases.map { mirror in
            UIAction(title: mirror.rawValue, state: current.mirror == mirror ? .on : .off) { _ in
                store.settings.videoMirror = mirror
                onPick()
            }
        }
        return UIMenu(
            title: current.menuTitle,
            image: UIImage(systemName: "rotate.right"),
            children: [
                UIMenu(title: "旋转", children: rotations),
                UIMenu(title: "镜像", children: mirrors),
            ]
        )
    }
}
