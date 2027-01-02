import AVFoundation
import UIKit

/// What the player knows of the live stream it plays, nil or 0 for what it does not say (#1944).
struct LiveStreamState {
    var size = CGSize.zero
    var fps: Float = 0
    var video: CMFormatDescription?
    var audio: CMFormatDescription?
    /// How far ahead of the picture is loaded, and how long ago the picture was sent, where the stream carries its clock.
    var bufferedSec: Double = 0
    var delaySec: Double?
    /// All it downloaded so far, and how many pictures it skipped.
    var bytes: Int64 = 0
    var droppedFrames: Int?
    /// The stream's own rate as its playlist or the player measured it, and that of the download.
    var streamBitsPerSec: Double = 0
    var downloadBitsPerSec: Double = 0

    init() {}

    @MainActor
    init(item: AVPlayerItem) {
        size = item.presentationSize
        for track in item.tracks where track.isEnabled {
            let format = (track.assetTrack?.formatDescriptions as? [CMFormatDescription])?.first
            if track.assetTrack?.mediaType == .audio {
                audio = audio ?? format
            } else if track.assetTrack?.mediaType == .video || track.currentVideoFrameRate > 0 {
                video = video ?? format
                fps = max(fps, track.currentVideoFrameRate)
            }
        }
        let now = item.currentTime()
        // By its end alone: a live stream drops what was played at once, so the range may start just past the picture.
        bufferedSec = max(0, item.loadedTimeRanges.map { ($0.timeRangeValue.end - now).seconds }.max() ?? 0)
        // Not from `seekableTimeRanges`: a short live playlist's ends before the picture playing.
        delaySec = item.currentDate().map { Date().timeIntervalSince($0) }
        guard let events = item.accessLog()?.events, let last = events.last else { return }
        bytes = events.reduce(0) { $0 + max(0, $1.numberOfBytesTransferred) }
        droppedFrames = events.reduce(0) { $0 + max(0, $1.numberOfDroppedVideoFrames) }
        streamBitsPerSec = [last.averageVideoBitrate + max(0, last.averageAudioBitrate), last.indicatedBitrate].first { $0 > 0 } ?? 0
        downloadBitsPerSec = max(0, last.observedBitrate)
    }
}

/// 直播信息's rows, "—" for what every stream has and is not known yet; what only some say is left out.
enum LiveStreamInfo {
    typealias Group = (title: String, rows: [(name: String, value: String)])
    static let unknown = "—"

    static func groups(_ session: PlaySessionData, _ state: LiveStreamState) -> [Group] {
        var picture = [
            ("分辨率", state.size.width > 0 ? "\(Int(state.size.width)) × \(Int(state.size.height))" : unknown),
            ("帧率", state.fps > 0 ? "\(trimmed(Double(state.fps))) FPS" : unknown),
            ("视频编码", codec(state.video)),
        ]
        if let dropped = state.droppedFrames { picture.append(("丢帧", "\(dropped)")) }

        let sound = state.audio.flatMap { CMAudioFormatDescriptionGetStreamBasicDescription($0)?.pointee }
        let audio = [
            ("音频编码", codec(state.audio)),
            ("声道", sound.map { channels($0.mChannelsPerFrame) } ?? unknown),
            ("采样率", sound.map { "\(trimmed($0.mSampleRate / 1000)) kHz" } ?? unknown),
        ]

        var network = [
            ("实时码率", state.streamBitsPerSec > 0 ? bitrate(state.streamBitsPerSec) : unknown),
            ("下载速度", state.downloadBitsPerSec > 0 ? speed(state.downloadBitsPerSec / 8) : unknown),
            ("已下载", state.bytes > 0 ? ByteCountFormatter.string(fromByteCount: state.bytes, countStyle: .binary) : unknown),
            ("缓冲时长", String(format: "%.1f 秒", state.bufferedSec)),
        ]
        // Outside these the stream's clock is wrong.
        if let delay = state.delaySec, (0..<600).contains(delay) { network.append(("直播延迟", String(format: "%.1f 秒", delay))) }

        var line: [(String, String)] = []
        if !session.streamProtocol.isEmpty {
            line.append(("流协议", session.streamProtocol == "flv" ? "HTTP-FLV" : session.streamProtocol.uppercased()))
        }
        if let quality = session.qualities.first(where: \.active)?.label, !quality.isEmpty { line.append(("清晰度", quality)) }
        if let route = session.routes.first(where: \.active)?.label, !route.isEmpty { line.append(("播放线路", route)) }
        if !session.streamHost.isEmpty { line.append(("CDN 节点", session.streamHost)) }

        return [("画面", picture), ("声音", audio), ("网络", network), ("线路", line)].filter { !$0.1.isEmpty }
    }

    /// As "H.265 / HEVC".
    private static func codec(_ format: CMFormatDescription?) -> String {
        guard let format else { return unknown }
        let code = CMFormatDescriptionGetMediaSubType(format)
        let name = String(bytes: [24, 16, 8, 0].map { UInt8(truncatingIfNeeded: code >> $0) }, encoding: .ascii)?
            .trimmingCharacters(in: .whitespaces) ?? ""
        switch name {
        case "avc1", "avc3": return "H.264 / AVC"
        case "hvc1", "hev1": return "H.265 / HEVC"
        case "av01": return "AV1"
        case "vp09": return "VP9"
        case "aac", "aach", "aacp", "mp4a": return "AAC"
        case ".mp3": return "MP3"
        case "ac-3": return "AC-3"
        case "ec-3": return "E-AC-3"
        default: return name.isEmpty ? unknown : name
        }
    }

    private static func channels(_ count: UInt32) -> String {
        switch count {
        case 0: return unknown
        case 1: return "单声道"
        case 2: return "立体声"
        default: return "\(count) 声道"
        }
    }

    private static func bitrate(_ bps: Double) -> String {
        bps >= 1_000_000 ? String(format: "%.2f Mbps", bps / 1e6) : "\(Int(bps / 1000)) kbps"
    }

    private static func speed(_ bytesPerSec: Double) -> String {
        bytesPerSec >= 1_048_576 ? String(format: "%.2f MB/s", bytesPerSec / 1_048_576) : String(format: "%.1f KB/s", bytesPerSec / 1024)
    }

    /// One decimal at most, and none for a whole number: 30, 29.9, 44.1.
    private static func trimmed(_ value: Double) -> String {
        let text = String(format: "%.1f", value)
        return text.hasSuffix(".0") ? String(text.dropLast(2)) : text
    }
}

/// 直播信息, read again each second while it shows.
@MainActor
final class LiveStreamInfoViewController: UITableViewController {
    private let engine: PlaybackEngine
    private var groups: [LiveStreamInfo.Group] = []
    private var reading: Task<Void, Never>?

    init(engine: PlaybackEngine) {
        self.engine = engine
        super.init(style: .insetGrouped)
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) has not been implemented")
    }

    deinit {
        reading?.cancel()
    }

    static func present(engine: PlaybackEngine, style: UIUserInterfaceStyle, from presenter: UIViewController) {
        let page = LiveStreamInfoViewController(engine: engine)
        page.title = "直播信息"
        page.navigationItem.rightBarButtonItem = UIBarButtonItem(systemItem: .close, primaryAction: UIAction { [weak page] _ in
            page?.dismiss(animated: true)
        })
        let nav = UINavigationController(rootViewController: page)
        nav.overrideUserInterfaceStyle = style
        if let sheet = nav.sheetPresentationController {
            sheet.detents = [.medium(), .large()]
            sheet.prefersGrabberVisible = true
            sheet.preferredCornerRadius = Theme.Radius.sheet
        }
        presenter.present(nav, animated: true)
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        tableView.backgroundColor = Theme.canvas
        tableView.allowsSelection = false
        tableView.register(UITableViewCell.self, forCellReuseIdentifier: "row")
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        reading?.cancel()
        reading = Task { [weak self] in
            while !Task.isCancelled {
                self?.read()
                try? await Task.sleepCompat(seconds: 1)
            }
        }
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        reading?.cancel()
    }

    private func read() {
        guard let session = engine.state.session else { return }
        groups = LiveStreamInfo.groups(session, engine.liveStreamState)
        tableView.reloadData()
    }

    override func numberOfSections(in tableView: UITableView) -> Int { groups.count }

    override func tableView(_ tableView: UITableView, titleForHeaderInSection section: Int) -> String? { groups[section].title }

    override func tableView(_ tableView: UITableView, numberOfRowsInSection section: Int) -> Int { groups[section].rows.count }

    override func tableView(_ tableView: UITableView, cellForRowAt indexPath: IndexPath) -> UITableViewCell {
        let cell = tableView.dequeueReusableCell(withIdentifier: "row", for: indexPath)
        let row = groups[indexPath.section].rows[indexPath.row]
        var content = UIListContentConfiguration.valueCell()
        content.text = row.name
        content.textProperties.font = .systemFont(ofSize: 14)
        content.textProperties.color = Theme.textSecondary
        content.secondaryText = row.value
        content.secondaryTextProperties.font = Theme.Font.tabularMeta(size: 14, weight: .regular)
        content.secondaryTextProperties.color = Theme.textPrimary
        cell.contentConfiguration = content
        cell.backgroundColor = Theme.surface
        return cell
    }
}
