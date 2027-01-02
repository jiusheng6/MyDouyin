import MediaPlayer
import UIKit

@MainActor
protocol NowPlayingSource: AnyObject {
    /// Shows its Now Playing again, as the owner after it is done.
    func publishNowPlaying()
}

/// The one player the lock screen and a headset's buttons speak for: the 喜马拉雅 audio player, a
/// short feed in 听抖音, or what plays on screen. The last to start playing owns Now Playing and the
/// others' remote commands stand down; when it is done, the one before it is back.
@MainActor
enum NowPlayingOwner {
    private static weak var current: (any NowPlayingSource)?
    private static weak var previous: (any NowPlayingSource)?

    static var listensToFeed: Bool { current is FeedListenSession }

    /// Whether what owns Now Playing plays, as it last said.
    static var isPlaying: Bool {
        (MPNowPlayingInfoCenter.default().nowPlayingInfo?[MPNowPlayingInfoPropertyPlaybackRate] as? Double ?? 0) > 0
    }

    static func claim(_ owner: any NowPlayingSource) {
        guard current !== owner else { return }
        previous = current
        current = owner
    }

    static func owns(_ owner: AnyObject) -> Bool {
        current === owner
    }

    static func release(_ owner: any NowPlayingSource) {
        if previous === owner { previous = nil }
        guard current === owner else { return }
        current = previous
        previous = nil
        MPNowPlayingInfoCenter.default().nowPlayingInfo = nil
        current?.publishNowPlaying()
    }
}

/// What a headset plays and pauses on screen.
@MainActor
protocol MediaKeyTarget: AnyObject {
    /// The user's intent: playing, or waiting to.
    var mediaKeysPlaying: Bool { get }
    var mediaKeyInfo: [String: Any] { get }
    func mediaKey(play: Bool)
}

/// A headset's play and pause for the video, live room or 听书 on screen (#1999). iOS hands them to the
/// remote command center alone, and only to the app that owns Now Playing.
@MainActor
final class MediaKeys: NowPlayingSource {
    static let shared = MediaKeys()

    private weak var target: (any MediaKeyTarget)?
    private var shownPlaying: Bool?
    /// `target` stopped as the app left the screen.
    private var offScreen = false

    private init() {
        let center = MPRemoteCommandCenter.shared()
        func on(_ command: MPRemoteCommand, _ play: @escaping @MainActor (any MediaKeyTarget) -> Bool) {
            command.isEnabled = true
            command.addTarget { _ in
                MainActor.assumeIsolated { MediaKeys.shared.press(play) ? .success : .noActionableNowPlayingItem }
            }
        }
        on(center.playCommand) { _ in true }
        on(center.pauseCommand) { _ in false }
        on(center.togglePlayPauseCommand) { !$0.mediaKeysPlaying }
    }

    /// False when something else owns Now Playing.
    @discardableResult
    func press(_ play: (any MediaKeyTarget) -> Bool) -> Bool {
        guard NowPlayingOwner.owns(self), let target else { return false }
        target.mediaKey(play: play(target))
        return true
    }

    /// `changed` plays, pauses or moves on; the last one to play has the keys, but never over 听抖音,
    /// whose own commands also change videos.
    func update(_ changed: any MediaKeyTarget) {
        guard !offScreen || target !== changed else { return }
        if changed.mediaKeysPlaying, !NowPlayingOwner.listensToFeed, target !== changed || !NowPlayingOwner.owns(self) {
            target = changed
            shownPlaying = nil
            offScreen = false
            NowPlayingOwner.claim(self)
        }
        guard target === changed, shownPlaying != changed.mediaKeysPlaying else { return }
        publishNowPlaying()
    }

    /// `closed` has nothing left to play.
    func drop(_ closed: any MediaKeyTarget) {
        guard target === closed else { return }
        target = nil
        offScreen = false
        NowPlayingOwner.release(self)
    }

    /// `left` stops with the app off screen: the lock screen must not start it there.
    func leaveScreen(_ left: any MediaKeyTarget) {
        guard target === left else { return }
        offScreen = true
        NowPlayingOwner.release(self)
    }

    /// Back on screen, `back` takes the keys again, paused too, unless an album went on playing meanwhile.
    func returnToScreen(_ back: any MediaKeyTarget) {
        guard target === back else { return }
        offScreen = false
        guard !NowPlayingOwner.listensToFeed, back.mediaKeysPlaying || !NowPlayingOwner.isPlaying else { return }
        NowPlayingOwner.claim(self)
        publishNowPlaying()
    }

    func publishNowPlaying() {
        guard NowPlayingOwner.owns(self), let target else { return }
        shownPlaying = target.mediaKeysPlaying
        var info = target.mediaKeyInfo
        info[MPNowPlayingInfoPropertyPlaybackRate] = target.mediaKeysPlaying ? 1.0 : 0.0
        MPNowPlayingInfoCenter.default().nowPlayingInfo = info
    }
}

/// 听抖音 on the lock screen: Now Playing for the feed's current video, and remote commands that
/// pause, resume and swipe the feed. Lives while the feed listens and is on screen.
@MainActor
final class FeedListenSession: NowPlayingSource {
    struct Commands {
        var play: @MainActor () -> Void
        var pause: @MainActor () -> Void
        var next: @MainActor () -> Bool
        var previous: @MainActor () -> Bool
    }

    private var targets: [(MPRemoteCommand, Any)] = []
    private var skipWasEnabled: (forward: Bool, backward: Bool)
    private var artworkURL: URL?
    private var artwork: MPMediaItemArtwork?
    private var lastInfo: [String: Any] = [:]

    init(commands: Commands) {
        let center = MPRemoteCommandCenter.shared()
        skipWasEnabled = (center.skipForwardCommand.isEnabled, center.skipBackwardCommand.isEnabled)
        center.skipForwardCommand.isEnabled = false
        center.skipBackwardCommand.isEnabled = false
        func on(_ command: MPRemoteCommand, _ action: @escaping @MainActor () -> Bool) {
            command.isEnabled = true
            let token = command.addTarget { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self, NowPlayingOwner.owns(self) else { return .noActionableNowPlayingItem }
                    return action() ? .success : .commandFailed
                }
            }
            targets.append((command, token))
        }
        on(center.playCommand) { commands.play(); return true }
        on(center.pauseCommand) { commands.pause(); return true }
        on(center.togglePlayPauseCommand) { [weak self] in
            guard let self else { return false }
            (self.lastInfo[MPNowPlayingInfoPropertyPlaybackRate] as? Double ?? 0) > 0 ? commands.pause() : commands.play()
            return true
        }
        on(center.nextTrackCommand, commands.next)
        on(center.previousTrackCommand, commands.previous)
    }

    /// Takes the lock screen back from the 喜马拉雅 player, as the feed's video starts.
    func claim() {
        NowPlayingOwner.claim(self)
        publishNowPlaying()
    }

    func update(card: MediaCard, durationSec: Double, elapsedSec: Double, isPlaying: Bool) {
        let title = card.subtitle.isEmpty ? card.title : card.subtitle
        lastInfo = [
            MPMediaItemPropertyTitle: title.isEmpty ? card.author : title,
            MPMediaItemPropertyArtist: card.author,
            MPMediaItemPropertyAlbumTitle: card.source.label,
            MPMediaItemPropertyPlaybackDuration: durationSec,
            MPNowPlayingInfoPropertyElapsedPlaybackTime: elapsedSec,
            MPNowPlayingInfoPropertyPlaybackRate: isPlaying ? 1.0 : 0.0,
            MPNowPlayingInfoPropertyDefaultPlaybackRate: 1.0,
            MPNowPlayingInfoPropertyMediaType: MPNowPlayingInfoMediaType.audio.rawValue,
        ]
        if card.coverURL != artworkURL { loadArtwork(card.coverURL) }
        publishNowPlaying()
    }

    func end() {
        let center = MPRemoteCommandCenter.shared()
        for (command, token) in targets { command.removeTarget(token) }
        targets.removeAll()
        center.skipForwardCommand.isEnabled = skipWasEnabled.forward
        center.skipBackwardCommand.isEnabled = skipWasEnabled.backward
        NowPlayingOwner.release(self)
    }

    func publishNowPlaying() {
        guard NowPlayingOwner.owns(self), !lastInfo.isEmpty else { return }
        var info = lastInfo
        if let artwork { info[MPMediaItemPropertyArtwork] = artwork }
        MPNowPlayingInfoCenter.default().nowPlayingInfo = info
    }

    private func loadArtwork(_ url: URL?) {
        artworkURL = url
        artwork = nil
        guard let url else { return }
        Task { [weak self] in
            guard let image = try? await ImagePipeline.shared.image(for: url), let self, self.artworkURL == url else { return }
            self.artwork = Self.artwork(image)
            self.publishNowPlaying()
        }
    }

    /// MediaPlayer calls the image handler on its own queue: built outside the main actor.
    nonisolated private static func artwork(_ image: UIImage) -> MPMediaItemArtwork {
        MPMediaItemArtwork(boundsSize: image.size) { _ in image }
    }
}
