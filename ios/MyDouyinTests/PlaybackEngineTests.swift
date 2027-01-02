import AVFoundation
import MediaPlayer
import UIKit
import XCTest
@testable import MyDouyin

/// The pure parts of the playback engines: subtitle parsing and lookup, danmaku filtering and
/// lane scheduling, and the start / outro / progress rules the players follow.
@MainActor
final class PlaybackEngineTests: XCTestCase {

    // MARK: - Subtitles

    func testWebVTTParsesIdsTagsAndBilingualCues() {
        let vtt = """
        WEBVTT
        Kind: captions

        intro-1
        00:01.000 --> 00:03.500
        <i>你好</i>，{\\an8}世界
        Hello, <b>world</b> &amp; more

        00:00:04.250 --> 00:00:06.000 align:start
        只有一行
        """
        let track = SubtitleParser.parse(vtt, bilingual: true)

        XCTAssertEqual(track.cues.count, 2)
        XCTAssertEqual(track.cues[0].startSec, 1.0, accuracy: 0.0001)
        XCTAssertEqual(track.cues[0].endSec, 3.5, accuracy: 0.0001)
        XCTAssertEqual(track.cues[0].primaryText, "你好，世界", "HTML and ASS tags are stripped")
        XCTAssertEqual(track.cues[0].secondaryText, "Hello, world & more", "the second line of a bilingual cue goes below")
        XCTAssertEqual(track.cues[1].startSec, 4.25, accuracy: 0.0001)
        XCTAssertEqual(track.cues[1].primaryText, "只有一行")
        XCTAssertNil(track.cues[1].secondaryText)
    }

    func testSRTParsesCommaDecimalsAndKeepsMultiLineCuesTogether() {
        let srt = "\u{FEFF}1\r\n00:00:01,500 --> 00:00:02,000\r\nFirst line\r\nsecond line\r\n\r\n2\r\n01:00:00,000 --> 01:00:01,250\r\nLater\r\n"
        let track = SubtitleParser.parse(srt, bilingual: false)

        XCTAssertEqual(track.cues.count, 2)
        XCTAssertEqual(track.cues[0].startSec, 1.5, accuracy: 0.0001)
        XCTAssertEqual(track.cues[0].primaryText, "First line\nsecond line", "a mono track keeps every line as primary")
        XCTAssertNil(track.cues[0].secondaryText)
        XCTAssertEqual(track.cues[1].startSec, 3600, accuracy: 0.0001)
        XCTAssertEqual(track.cues[1].endSec, 3601.25, accuracy: 0.0001)
    }

    func testCueLookupAtBoundaries() {
        let track = SubtitleParser.parse("""
        WEBVTT

        00:01.000 --> 00:02.000
        A

        00:02.000 --> 00:03.000
        B

        00:05.000 --> 00:20.000
        Long

        00:06.000 --> 00:07.000
        Short inside
        """, bilingual: false)

        XCTAssertNil(track.cue(at: 0.999), "nothing before the first cue")
        XCTAssertEqual(track.cue(at: 1.0)?.primaryText, "A", "a cue shows from its start")
        XCTAssertEqual(track.cue(at: 2.0)?.primaryText, "B", "a cue's end is exclusive, so the next one takes over")
        XCTAssertNil(track.cue(at: 3.0))
        XCTAssertNil(track.cue(at: 4.5), "nothing in a gap")
        XCTAssertEqual(track.cue(at: 6.5)?.primaryText, "Short inside", "the latest started cue wins")
        XCTAssertEqual(track.cue(at: 7.5)?.primaryText, "Long", "a long cue shows again after a short one inside it ends")
        XCTAssertNil(track.cue(at: 20))
    }

    func testPreferredSubtitleTrackFollowsTheBilingualSetting() {
        let mono = SubtitleTrackItem(id: "zh", label: "中文", language: "zh", url: nil, isSRT: false, bilingual: false)
        let dual = SubtitleTrackItem(id: "zh-en", label: "中英", language: "zh", url: nil, isSRT: false, bilingual: true)
        XCTAssertEqual(SubtitleLoader.preferredTrack(in: [mono, dual], bilingual: true), dual)
        XCTAssertEqual(SubtitleLoader.preferredTrack(in: [mono, dual], bilingual: false), mono)
        XCTAssertEqual(SubtitleLoader.preferredTrack(in: [dual], bilingual: false), dual, "falls back to the first track")
        XCTAssertNil(SubtitleLoader.preferredTrack(in: [], bilingual: true))
    }

    // MARK: - Danmaku

    func testDanmakuFilterDropsBlockedWordsAndEmptyLines() {
        let items = [
            item(1, "前方高能"), item(2, "SPOILER: he dies"), item(3, ""), item(4, "好看"),
        ]
        let kept = DanmakuFilter.apply(items, blocklist: ["spoiler", "  ", "高能"])
        XCTAssertEqual(kept.map(\.text), ["好看"], "matching is case-insensitive and blank words block nothing")
    }

    func testDanmakuColorsParseDecimalHexAndFallBackToWhite() {
        XCTAssertEqual(DanmakuFilter.rgb("16711680"), 0xFF0000)
        XCTAssertEqual(DanmakuFilter.rgb("#00ff00"), 0x00FF00)
        XCTAssertEqual(DanmakuFilter.rgb("0000ff"), 0x0000FF)
        XCTAssertEqual(DanmakuFilter.rgb("not a color"), 0xFFFFFF)
        XCTAssertEqual(DanmakuFilter.rgb(""), 0xFFFFFF)
    }

    func testScrollingDanmakuNeverShareALaneWhileOnScreen() {
        var scheduler = DanmakuScheduler(laneCount: 4)
        scheduler.density = 1
        scheduler.add((0..<12).map { item(Double($0) * 0.1, "弹幕\($0)") })

        let hold = scheduler.laneHoldSec("弹幕0".count)
        let early = scheduler.tick(0.35)
        XCTAssertEqual(early.map(\.lane), [0, 1, 2, 3], "lines entering together take one lane each")

        let bullets = scheduler.tick(1.2)
        XCTAssertGreaterThan(bullets.count, 4, "a lane is reused once its line has fully entered")
        for lane in 0..<4 {
            let starts = bullets.filter { $0.lane == lane }.map(\.startSec).sorted()
            for (earlier, later) in zip(starts, starts.dropFirst()) {
                XCTAssertGreaterThanOrEqual(later - earlier, hold - 0.0001, "lane \(lane) lines would overlap")
            }
        }
    }

    func testDensityCapsHowManyDanmakuAreOnScreen() {
        let many = (0..<200).map { item(Double($0) * 0.05, "\($0)") }
        var sparse = DanmakuScheduler(laneCount: 8)
        sparse.density = 0.1
        sparse.add(many)
        var dense = DanmakuScheduler(laneCount: 8)
        dense.density = 1
        dense.add(many)

        var sparseMax = 0
        var denseMax = 0
        for step in 0..<200 {
            sparseMax = max(sparseMax, sparse.tick(Double(step) * 0.05).count)
            denseMax = max(denseMax, dense.tick(Double(step) * 0.05).count)
        }
        XCTAssertLessThanOrEqual(sparseMax, 3, "0.1 × 8 lanes × 4 caps the screen at 3")
        XCTAssertGreaterThan(denseMax, sparseMax)
    }

    func testFixedDanmakuStackFromTheirEdgeAndSeekingReschedules() {
        var scheduler = DanmakuScheduler(laneCount: 3)
        scheduler.density = 1
        scheduler.add([
            CoreDanmakuItem(timeSec: 1, text: "顶部", color: "", mode: 5, size: 25),
            CoreDanmakuItem(timeSec: 1, text: "底部", color: "", mode: 4, size: 25),
            item(30, "很久以后"),
        ])
        let fixed = scheduler.tick(1.1)
        XCTAssertEqual(fixed.first { $0.text == "顶部" }?.lane, 0)
        XCTAssertEqual(fixed.first { $0.text == "底部" }?.lane, 2)

        XCTAssertTrue(scheduler.tick(40).isEmpty, "a forward seek skips lines older than the catch-up window")
        XCTAssertEqual(scheduler.tick(30.5).map(\.text), ["很久以后"], "seeking back reschedules from there")
    }

    func testDanmakuSegmentsAreTheCoresZeroBasedSixMinuteSlices() {
        XCTAssertEqual(DanmakuEngine.segment(for: 0), 0)
        XCTAssertEqual(DanmakuEngine.segment(for: 359.9), 0)
        XCTAssertEqual(DanmakuEngine.segment(for: 360), 1)
        XCTAssertEqual(DanmakuEngine.segment(for: -5), 0)
    }

    func testLiveDanmakuFramesAreOneItemOrABatch() {
        XCTAssertEqual(DanmakuEngine.liveFrame(Data(#"{"timeSec":0,"text":"hi","mode":1}"#.utf8)).map(\.text), ["hi"])
        XCTAssertEqual(DanmakuEngine.liveFrame(Data(#"{"items":[{"text":"a"},{"text":"b"}]}"#.utf8)).map(\.text), ["a", "b"])
        XCTAssertTrue(DanmakuEngine.liveFrame(Data("not json".utf8)).isEmpty)
    }

    func testDanmakuClockSmootherInterpolatesAt120HzAndScalesWithRate() {
        var smoother = DanmakuClockSmoother()
        let step = 1.0 / 120.0

        // Holding mediaTime constant across 3 consecutive 120Hz frames advances smoothly by +1/120s.
        let t0 = smoother.sample(mediaTime: 10.0, rate: 1.0, hostTime: 100.0)
        let t1 = smoother.sample(mediaTime: 10.0, rate: 1.0, hostTime: 100.0 + step)
        let t2 = smoother.sample(mediaTime: 10.0, rate: 1.0, hostTime: 100.0 + 2 * step)
        let t3 = smoother.sample(mediaTime: 10.0, rate: 1.0, hostTime: 100.0 + 3 * step)

        XCTAssertEqual(t0, 10.0, accuracy: 0.00001)
        XCTAssertEqual(t1, 10.0 + step, accuracy: 0.00001)
        XCTAssertEqual(t2, 10.0 + 2 * step, accuracy: 0.00001)
        XCTAssertEqual(t3, 10.0 + 3 * step, accuracy: 0.00001)
        XCTAssertLessThan(t0, t1)
        XCTAssertLessThan(t1, t2)
        XCTAssertLessThan(t2, t3)

        // Switching to 2x mid-stream advances twice as fast without jumping from an old anchor.
        let t4 = smoother.sample(mediaTime: 10.0, rate: 2.0, hostTime: 100.0 + 4 * step)
        XCTAssertEqual(t4, t3 + 2 * step, accuracy: 0.00001)

        // Fresh 2x stream advances at +2/120s per frame.
        var fast = DanmakuClockSmoother()
        let f0 = fast.sample(mediaTime: 5.0, rate: 2.0, hostTime: 50.0)
        let f1 = fast.sample(mediaTime: 5.0, rate: 2.0, hostTime: 50.0 + step)
        let f2 = fast.sample(mediaTime: 5.0, rate: 2.0, hostTime: 50.0 + 2 * step)
        XCTAssertEqual(f0, 5.0, accuracy: 0.00001)
        XCTAssertEqual(f1, 5.0 + 2 * step, accuracy: 0.00001)
        XCTAssertEqual(f2, 5.0 + 4 * step, accuracy: 0.00001)
    }

    func testDanmakuClockSmootherCapsSilentStallDriftAndRecoversMonotonically() {
        var smoother = DanmakuClockSmoother()
        let step = 1.0 / 120.0
        var prev = smoother.sample(mediaTime: 10.0, rate: 1.0, hostTime: 100.0)

        // Hold mediaTime constant for 1.0s while rate stays 1.0 (silent stall).
        for frame in 1...120 {
            let out = smoother.sample(mediaTime: 10.0, rate: 1.0, hostTime: 100.0 + Double(frame) * step)
            XCTAssertGreaterThanOrEqual(out, prev, "smoothed clock must stay monotonic during stall")
            XCTAssertLessThanOrEqual(
                out,
                10.0 + DanmakuClockSmoother.maxStallLeadSec + 0.00001,
                "smoothed clock must cap drift at <= mediaTime + 0.12s during stall"
            )
            prev = out
        }
        XCTAssertEqual(prev, 10.0 + DanmakuClockSmoother.maxStallLeadSec, accuracy: 0.00001)

        // When mediaTime resumes cleanly after the stall, output stays monotonic without snapping back.
        for frame in 1...30 {
            let media = 10.0 + Double(frame) * step
            let out = smoother.sample(mediaTime: media, rate: 1.0, hostTime: 101.0 + Double(frame) * step)
            XCTAssertGreaterThanOrEqual(out, prev, "recovery after stall must not jump backwards")
            prev = out
        }
    }

    func testDanmakuClockSmootherFreezesOnPauseAndSnapsOnSeeks() {
        var smoother = DanmakuClockSmoother()
        let step = 1.0 / 120.0

        _ = smoother.sample(mediaTime: 20.0, rate: 1.0, hostTime: 10.0)
        _ = smoother.sample(mediaTime: 20.0, rate: 1.0, hostTime: 10.0 + step)

        // Rate == 0 freezes immediately at mediaTime and drops the previous anchor.
        let paused1 = smoother.sample(mediaTime: 20.0, rate: 0, hostTime: 10.0 + 2 * step)
        let paused2 = smoother.sample(mediaTime: 20.0, rate: 0, hostTime: 12.0)
        XCTAssertEqual(paused1, 20.0, accuracy: 0.00001)
        XCTAssertEqual(paused2, 20.0, accuracy: 0.00001)

        // Resuming after a long pause re-anchors cleanly without jumping across paused wall time.
        let resumed0 = smoother.sample(mediaTime: 20.0, rate: 1.0, hostTime: 12.0 + step)
        let resumed1 = smoother.sample(mediaTime: 20.0, rate: 1.0, hostTime: 12.0 + 2 * step)
        XCTAssertEqual(resumed0, 20.0, accuracy: 0.00001)
        XCTAssertEqual(resumed1, 20.0 + step, accuracy: 0.00001)

        // Backward seek (-5s) snaps immediately.
        let back0 = smoother.sample(mediaTime: 15.0, rate: 1.0, hostTime: 12.0 + 3 * step)
        let back1 = smoother.sample(mediaTime: 15.0, rate: 1.0, hostTime: 12.0 + 4 * step)
        XCTAssertEqual(back0, 15.0, accuracy: 0.00001)
        XCTAssertEqual(back1, 15.0 + step, accuracy: 0.00001)

        // Forward seek (+8s) snaps immediately.
        let fwd0 = smoother.sample(mediaTime: 23.0, rate: 1.0, hostTime: 12.0 + 5 * step)
        let fwd1 = smoother.sample(mediaTime: 23.0, rate: 1.0, hostTime: 12.0 + 6 * step)
        XCTAssertEqual(fwd0, 23.0, accuracy: 0.00001)
        XCTAssertEqual(fwd1, 23.0 + step, accuracy: 0.00001)
    }

    /// With nothing to move the display link stops; what may put a bullet elsewhere brings it back.
    func testDanmakuDisplayLinkStopsWithNothingToMoveAndWakes() async throws {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 200))
        window.isHidden = false
        defer { window.isHidden = true }
        let overlay = DanmakuOverlayView(frame: window.bounds)
        window.addSubview(overlay)
        window.layoutIfNeeded()
        var mediaTime = 0.0
        var rate: Float = 1
        overlay.clock = { mediaTime }
        overlay.playbackRate = { rate }
        overlay.scheduler.add([item(10, "ten"), item(30, "thirty")])
        func expect(_ done: () -> Bool, line: UInt = #line) async throws {
            for _ in 0..<40 where !done() { try await Task.sleep(nanoseconds: 50_000_000) }
            XCTAssertTrue(done(), line: line)
        }
        try await expect { overlay.isDisplayLinkPaused }

        // The gap before a bullet: the player's tick wakes it in time.
        mediaTime = 9.5
        overlay.wake()
        try await Task.sleep(nanoseconds: 150_000_000)
        XCTAssertFalse(overlay.isDisplayLinkPaused)
        mediaTime = 10
        try await expect { overlay.subviews.count == 1 }

        // Paused, it stops with the bullet still there, and a seek redraws the picture sought.
        rate = 0
        try await expect { overlay.isDisplayLinkPaused }
        XCTAssertEqual(overlay.subviews.count, 1)
        mediaTime = 20
        overlay.wake()
        try await expect { overlay.subviews.isEmpty && overlay.isDisplayLinkPaused }

        // A live room's line, long after the last.
        overlay.playbackRate = nil
        overlay.scheduler.clear()
        overlay.clock = { CACurrentMediaTime() }
        try await expect { overlay.isDisplayLinkPaused }
        overlay.pushLive(item(0, "live"))
        try await expect { overlay.subviews.count == 1 }
    }

    func testDanmakuOverlayUsesBakedShadowTransformsAndPreservesBulletsOnPause() throws {
        let overlay = DanmakuOverlayView(frame: CGRect(x: 0, y: 0, width: 400, height: 200))
        overlay.layoutSubviews()
        overlay.scheduler.add([item(10.0, "120Hz 流畅弹幕")])

        var mediaTime = 10.0
        var rate: Float = 1.0
        overlay.clock = { mediaTime }
        overlay.playbackRate = { rate }

        let step = 1.0 / 120.0
        overlay.step(hostTime: 100.0)
        let label = try XCTUnwrap(overlay.subviews.first as? UILabel)
        let tx0 = label.transform.tx

        XCTAssertEqual(label.layer.shadowOpacity, 0, "layer shadow must stay disabled to avoid offscreen GPU passes")
        let attrText = try XCTUnwrap(label.attributedText)
        XCTAssertNotNil(attrText.attribute(.shadow, at: 0, effectiveRange: nil) as? NSShadow)
        XCTAssertEqual(label.bounds.origin, .zero)
        XCTAssertGreaterThan(label.bounds.width, 0)

        overlay.step(hostTime: 100.0 + step)
        let tx1 = label.transform.tx
        overlay.step(hostTime: 100.0 + 2 * step)
        let tx2 = label.transform.tx
        XCTAssertLessThan(tx1, tx0, "scrolling bullet must advance smoothly on 120Hz sub-frames")
        XCTAssertLessThan(tx2, tx1, "scrolling bullet must continue advancing monotonically")

        // Pausing must keep visible bullets on screen and freeze their transform.
        rate = 0
        overlay.step(hostTime: 100.0 + 3 * step)
        XCTAssertEqual(overlay.subviews.count, 1, "pausing must not clear active bullets")
        let frozenTx0 = label.transform.tx
        overlay.step(hostTime: 100.0 + 10 * step)
        XCTAssertEqual(label.transform.tx, frozenTx0, accuracy: 0.0001)

        // Seeking backward resets cleanly and recycling clears transforms.
        mediaTime = 1.0
        overlay.step(hostTime: 100.0 + 11 * step)
        XCTAssertTrue(overlay.subviews.isEmpty)
        XCTAssertEqual(label.transform, .identity)
        XCTAssertNil(label.attributedText)
    }

    // MARK: - Skip intro / outro and progress

    func testStartPositionSkipsTheIntroOnlyBeforeIt() {
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: 0, skipIntroSec: 90, skipIntro: true, isLive: false), 90)
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: 30, skipIntroSec: 90, skipIntro: true, isLive: false), 90)
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: 600, skipIntroSec: 90, skipIntro: true, isLive: false), 600, "a resume point past the intro wins")
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: 30, skipIntroSec: 90, skipIntro: false, isLive: false), 30, "the setting is off")
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: -4, skipIntroSec: 0, skipIntro: true, isLive: false), 0)
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: 300, skipIntroSec: 90, skipIntro: true, isLive: true), 0, "live starts at the edge")
        XCTAssertEqual(PlaybackMath.startPosition(resumeSec: 0, skipIntroSec: 90, skipIntro: true, isLive: false, durationSec: 100), 0, "an episode too short for the intro is left alone")
    }

    func testOutroCountsAsTheEnd() {
        XCTAssertFalse(PlaybackMath.reachedOutro(positionSec: 2459, durationSec: 2520, skipOutroSec: 60, skipOutro: true, isLive: false))
        XCTAssertTrue(PlaybackMath.reachedOutro(positionSec: 2460, durationSec: 2520, skipOutroSec: 60, skipOutro: true, isLive: false))
        XCTAssertFalse(PlaybackMath.reachedOutro(positionSec: 2500, durationSec: 2520, skipOutroSec: 60, skipOutro: false, isLive: false))
        XCTAssertFalse(PlaybackMath.reachedOutro(positionSec: 10, durationSec: 0, skipOutroSec: 60, skipOutro: true, isLive: false), "an unknown duration never ends early")
        XCTAssertFalse(PlaybackMath.reachedOutro(positionSec: 50, durationSec: 40, skipOutroSec: 60, skipOutro: true, isLive: false), "an outro longer than the video is ignored")
        XCTAssertFalse(PlaybackMath.reachedOutro(positionSec: 9999, durationSec: 100, skipOutroSec: 10, skipOutro: true, isLive: true))
    }

    func testProgressSecondsAreClamped() {
        XCTAssertEqual(PlaybackMath.clampedSeconds(.nan, durationSec: 100), 0)
        XCTAssertEqual(PlaybackMath.clampedSeconds(-3, durationSec: 100), 0)
        XCTAssertEqual(PlaybackMath.clampedSeconds(42.9, durationSec: 100), 42)
        XCTAssertEqual(PlaybackMath.clampedSeconds(130, durationSec: 100), 100)
        XCTAssertEqual(PlaybackMath.clampedSeconds(130, durationSec: .nan), 130, "an unknown duration does not cap")
        XCTAssertEqual(PlaybackMath.clampedRate(3), 2)
        XCTAssertEqual(PlaybackMath.clampedRate(0.1), 0.5)
    }

    func testLoudnessGainNeverExceedsFullVolume() {
        XCTAssertEqual(PlaybackMath.playerVolume(gain: 0.6, loudnessNorm: true, isLive: false), 0.6)
        XCTAssertEqual(PlaybackMath.playerVolume(gain: 1.8, loudnessNorm: true, isLive: false), 1)
        XCTAssertEqual(PlaybackMath.playerVolume(gain: 0.6, loudnessNorm: false, isLive: false), 1)
        XCTAssertEqual(PlaybackMath.playerVolume(gain: 0.6, loudnessNorm: true, isLive: true), 1)
    }

    func testProgressReportCarriesTheSessionsEpisodeOnTheOpenedCard() {
        let origin = CoreMediaCard(source: "bili", id: "BV1", title: "原标题", ref: 7, extra: ["siteKey": .string("x")])
        let session = playSession(currentEpisode: 2, episodeCount: 5)
        let report = PlaybackEngine.progressReport(
            session: session, origin: origin, requestedEpisode: 0,
            positionSec: 61, durationSec: 1200, finished: false, flush: true
        )
        XCTAssertEqual(report.sessionId, "s-1")
        XCTAssertEqual(report.source.rawValue, "bili")
        XCTAssertEqual(report.episodeIndex, 2, "the session's episode wins over the requested one")
        XCTAssertEqual(report.ref, 7)
        XCTAssertTrue(report.flush)
        XCTAssertEqual(report.card.title, "会话标题")
        XCTAssertEqual(report.card.progressSec, 61)
        XCTAssertEqual(report.card.durationSec, 1200)
        XCTAssertEqual(report.card.episode, 3)
        XCTAssertEqual(report.card.totalEpisodes, 5)
        XCTAssertEqual(report.card.extra["siteKey"], .string("x"), "the opened card's extras go back to the core")
    }

    // MARK: - Loopback proxy bypass, system proxy parsing, boost rate & phase transitions

    func testLoopbackResourceLoaderRewritesPlaylistAndBuildsBypassAsset() throws {
        let playlist = """
        #EXTM3U
        #EXT-X-VERSION:7
        #EXT-X-MAP:URI="http://[::1]:43210/init.mp4"
        #EXT-X-KEY:METHOD=AES-128,URI="http://localhost:8080/key"
        #EXTINF:4.0,
        http://127.0.0.1:43210/seg/0.m4s
        #EXTINF:4.0,
        seg/1.m4s
        #EXTINF:4.0,
        https://cdn.example.com/2.m4s
        #EXTINF:4.0,
        http://127.0.0.1.evil.com/3.m4s
        """
        let rewritten = LoopbackAssetResourceLoader.rewritePlaylist(playlist)
        XCTAssertTrue(rewritten.contains(#"#EXT-X-MAP:URI="mydouyin-loopback://[::1]:43210/init.mp4""#))
        XCTAssertTrue(rewritten.contains(#"#EXT-X-KEY:METHOD=AES-128,URI="mydouyin-loopback://localhost:8080/key""#))
        XCTAssertTrue(rewritten.contains("mydouyin-loopback://127.0.0.1:43210/seg/0.m4s"))
        XCTAssertTrue(rewritten.contains("\nseg/1.m4s\n"), "relative URLs stay relative so AVPlayer resolves them against the custom-scheme playlist URL")
        XCTAssertTrue(rewritten.contains("https://cdn.example.com/2.m4s"), "non-loopback URLs must not be rewritten")
        XCTAssertTrue(rewritten.contains("http://127.0.0.1.evil.com/3.m4s"), "lookalike hosts must not match 127.0.0.1")

        let loopbackURL = try XCTUnwrap(URL(string: "http://127.0.0.1:43210/media/video.mp4?token=abc"))
        let (bypassAsset, loader) = LoopbackAssetResourceLoader.makeAsset(for: loopbackURL, headers: ["X-Test": "1"], forceProxyBypass: true)
        XCTAssertNotNil(loader)
        XCTAssertEqual(bypassAsset.url.scheme, LoopbackAssetResourceLoader.scheme)
        XCTAssertEqual(LoopbackAssetResourceLoader.originalLoopbackURL(from: bypassAsset.url), loopbackURL)
        loader?.invalidate()

        let (directAsset, directLoader) = LoopbackAssetResourceLoader.makeAsset(for: loopbackURL, headers: [:], forceProxyBypass: false)
        XCTAssertNil(directLoader)
        XCTAssertEqual(directAsset.url, loopbackURL)

        let remoteURL = try XCTUnwrap(URL(string: "https://cdn.example.com/video.mp4"))
        let (remoteAsset, remoteLoader) = LoopbackAssetResourceLoader.makeAsset(for: remoteURL, headers: [:], forceProxyBypass: true)
        XCTAssertNil(remoteLoader, "remote non-loopback URLs never use LoopbackAssetResourceLoader")
        XCTAssertEqual(remoteAsset.url, remoteURL)

        XCTAssertEqual(LoopbackAssetResourceLoader.parseTotalLength(fromContentRange: "bytes 0-1/987654"), 987654)
        XCTAssertNil(LoopbackAssetResourceLoader.parseTotalLength(fromContentRange: "bytes 0-1/*"))
    }

    func testCoreRuntimeProxyURLParsesHTTPHTTPSSOCKSAndScopedSettings() {
        XCTAssertEqual(
            CoreRuntime.proxyURL(fromSystemSettings: ["HTTPEnable": 1, "HTTPProxy": "127.0.0.1", "HTTPPort": 1082]),
            "http://127.0.0.1:1082"
        )
        XCTAssertEqual(
            CoreRuntime.proxyURL(fromSystemSettings: ["HTTPSEnable": 1, "HTTPSProxy": "127.0.0.1", "HTTPSPort": 1082]),
            "http://127.0.0.1:1082",
            "HTTPS-only proxy settings from Shadowrocket are detected"
        )
        XCTAssertEqual(
            CoreRuntime.proxyURL(fromSystemSettings: ["SOCKSEnable": 1, "SOCKSProxy": "127.0.0.1", "SOCKSPort": 1081]),
            "socks5://127.0.0.1:1081"
        )
        XCTAssertEqual(
            CoreRuntime.proxyURL(fromSystemSettings: ["SOCKSEnable": 1, "SOCKSProxy": "::1", "SOCKSPort": 1081]),
            "socks5://[::1]:1081"
        )
        XCTAssertEqual(
            CoreRuntime.proxyURL(fromSystemSettings: [
                "HTTPEnable": 0, "HTTPProxy": "10.0.0.1", "HTTPPort": 8080,
                "SOCKSEnable": 1, "SOCKSProxy": "127.0.0.1", "SOCKSPort": 1081,
            ]),
            "socks5://127.0.0.1:1081",
            "disabled HTTP proxy falls through to enabled SOCKS proxy"
        )
        XCTAssertEqual(
            CoreRuntime.proxyURL(fromSystemSettings: [
                "__SCOPED__": [
                    "utun3": ["HTTPEnable": 1, "HTTPProxy": "127.0.0.1", "HTTPPort": 1082],
                ],
            ]),
            "http://127.0.0.1:1082"
        )
        XCTAssertEqual(CoreRuntime.proxyURL(fromSystemSettings: [:]), "")
    }

    func testPlaybackEngineTemporaryBoostRateDoesNotOverwriteBaseRate() {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let engine = PlaybackEngine(store: store)
        defer { engine.close() }

        engine.setRate(1.25)
        XCTAssertEqual(engine.rate, 1.25, accuracy: 0.001)
        XCTAssertEqual(engine.activeRate, 1.25, accuracy: 0.001)
        XCTAssertNil(engine.temporaryBoostRate)

        engine.setTemporaryBoostRate(2.0)
        XCTAssertEqual(engine.rate, 1.25, accuracy: 0.001, "boost must not overwrite the user's configured rate")
        XCTAssertEqual(engine.temporaryBoostRate ?? 0, 2.0, accuracy: 0.001)
        XCTAssertEqual(engine.activeRate, 2.0, accuracy: 0.001)

        engine.setTemporaryBoostRate(3.0)
        XCTAssertEqual(engine.rate, 1.25, accuracy: 0.001)
        XCTAssertEqual(engine.activeRate, 3.0, accuracy: 0.001)

        engine.setTemporaryBoostRate(nil)
        XCTAssertNil(engine.temporaryBoostRate)
        XCTAssertEqual(engine.rate, 1.25, accuracy: 0.001)
        XCTAssertEqual(engine.activeRate, 1.25, accuracy: 0.001)
    }

    func testLiveAndHLSPlaybackKeepStallMinimizationAndUnitRate() throws {
        XCTAssertFalse(
            PlaybackEngine.shouldWaitToMinimizeStalling(isShortForm: true, isLive: false, isHLS: false),
            "short-form progressive MP4 disables stall-wait for instant swipes"
        )
        XCTAssertTrue(
            PlaybackEngine.shouldWaitToMinimizeStalling(isShortForm: true, isLive: true, isHLS: true),
            "live streams in short-form feeds must keep stall-wait enabled so AVPlayer never freezes on frame 1"
        )
        XCTAssertTrue(
            PlaybackEngine.shouldWaitToMinimizeStalling(isShortForm: true, isLive: true, isHLS: false),
            "live streams always keep stall-wait enabled"
        )
        XCTAssertTrue(
            PlaybackEngine.shouldWaitToMinimizeStalling(isShortForm: true, isLive: false, isHLS: true),
            "HLS streams in short-form feeds keep stall-wait enabled"
        )
        XCTAssertTrue(
            PlaybackEngine.shouldWaitToMinimizeStalling(isShortForm: false, isLive: false, isHLS: false),
            "long-form players keep stall-wait enabled"
        )

        let playlistURL = try XCTUnwrap(URL(string: "http://127.0.0.1:43210/s/1/stream.m3u8"))
        let segURL = try XCTUnwrap(URL(string: "http://127.0.0.1:43210/s/1/flv/0.m4s"))
        let initURL = try XCTUnwrap(URL(string: "http://127.0.0.1:43210/s/1/flv/init0.mp4"))
        let keyURL = try XCTUnwrap(URL(string: "http://127.0.0.1:43210/s/1/seg.key"))
        XCTAssertFalse(LoopbackAssetResourceLoader.shouldRedirectHLSSegment(isHLSAsset: false, url: initURL))
        XCTAssertFalse(LoopbackAssetResourceLoader.shouldRedirectHLSSegment(isHLSAsset: true, url: playlistURL))
        XCTAssertFalse(LoopbackAssetResourceLoader.shouldRedirectHLSSegment(isHLSAsset: true, url: keyURL))
        XCTAssertTrue(LoopbackAssetResourceLoader.shouldRedirectHLSSegment(isHLSAsset: true, url: segURL))
        XCTAssertTrue(LoopbackAssetResourceLoader.shouldRedirectHLSSegment(isHLSAsset: true, url: initURL))

        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let engine = PlaybackEngine(store: store)
        defer { engine.close() }
        engine.setRate(1.5)
        engine.setTemporaryBoostRate(2.0)
        let liveCard = MediaCard(
            id: "live:123", source: .douyin, title: "Live", subtitle: "", author: "A", authorId: "1",
            aspect: .vertical, badge: "直播", categoryTag: "", score: "", durationSec: 0, progressSec: 0,
            episode: 1, totalEpisodes: 1, isLive: true, isVertical: true, viewerCountText: "",
            likeCountText: "", commentCountText: "", publishedText: "", artworkMood: .warmOchre,
            artworkMonogram: "L", coverURL: nil
        )
        engine.open(PlaybackRequest(card: liveCard))
        XCTAssertEqual(engine.activeRate, 1.0, accuracy: 0.001, "live streams must always play at 1.0x")
    }

    /// #1577: 默认清晰度 goes with every play; a quality picked in the player is what the platform's next episode starts
    /// in, the one already warmed up too, until the app starts anew.
    func testPickedQualityCarriesOverDefaultQualityUntilRelaunch() async throws {
        let harness = try DouyinHarness()
        let store = harness.store
        let clip = try await DouyinHarness.clip()
        MockURLProtocol.route("/api/v1/play", 200, Data(#"{"sessionId":"s","source":"hongguo","id":"e","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","danmaku":{},"actions":{}}"#.utf8))
        store.settings.defaultQuality = .medium
        func card(_ id: String, isLive: Bool = false) -> MediaCard {
            harness.repository.card(CoreMediaCard(source: .hongguo, id: id, title: id, isLive: isLive))
        }
        func wanted(_ id: String) -> [String] {
            MockURLProtocol.captured(path: "/api/v1/play").compactMap {
                let body = try? JSONSerialization.jsonObject(with: $0.body) as? [String: Any]
                return body?["id"] as? String == id ? body?["wantQuality"] as? String : nil
            }
        }
        func settle(_ done: () -> Bool) async throws {
            for _ in 0..<100 where !done() { try await Task.sleep(nanoseconds: 50_000_000) }
        }
        let pages = ["e1", "e2"].map { id in
            FeedPoolEntry(
                key: FeedPageKey(source: .hongguo, id: id, episodeId: ""), request: PlaybackRequest(card: card(id)),
                startAt: nil, isLive: false, isVertical: true, coverURL: nil, avatarURL: nil
            )
        }
        let pool = FeedPlayerPool(store: store)
        defer { pool.closeAll() }
        pool.activate(index: 0, pages: pages, autoplay: false)
        try await settle { wanted("e1").count == 1 && wanted("e2").count == 1 }
        XCTAssertEqual(wanted("e1") + wanted("e2"), ["720P", "720P"])

        pool.activeEngine?.switchQuality(PlayOptionItem(id: "480p", label: "480p", active: false))
        pool.reopenNeighbors(pages: pages)
        try await settle { wanted("e2").count == 2 }
        XCTAssertEqual(wanted("e2").last, "480p")
        XCTAssertEqual(store.wantedQuality(for: card("room", isLive: true)), "720P", "a live room keeps its own pick")

        let defaults = try XCTUnwrap(UserDefaults(suiteName: "DouyinHarness"))
        let relaunched = AppStore(repository: MockMediaRepository.shared, defaults: defaults)
        XCTAssertEqual(relaunched.wantedQuality(for: card("e3")), "720P")
    }

    func testPlaybackPhaseTransitionsAcrossOfflineAndPoolLifecycle() throws {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let engine = PlaybackEngine(store: store)
        defer { engine.close() }

        XCTAssertEqual(engine.state.phase, .idle)
        XCTAssertFalse(engine.state.isLoading)
        XCTAssertFalse(engine.state.isBuffering)
        XCTAssertFalse(engine.state.isPlaying)
        XCTAssertNil(engine.state.errorMessage)

        let base = playSession(currentEpisode: 0, episodeCount: 1)
        engine.openOffline(nil, card: base.card)
        guard case .failed(let missingMessage) = engine.state.phase else {
            return XCTFail("expected .failed phase when offline file is missing, got \(engine.state.phase)")
        }
        XCTAssertEqual(engine.state.errorMessage, missingMessage)
        XCTAssertFalse(engine.state.isLoading)

        let localURL = try XCTUnwrap(URL(string: "http://127.0.0.1:1/test.mp4"))
        let playable = PlaySessionData(
            sessionId: "", card: base.card, authorAvatarURL: nil, streamURL: localURL, streamKind: .progressive,
            headers: [:], audioURL: nil, volumeGain: 1, aspectRatio: 16.0 / 9.0, durationSec: 120,
            resumePositionSec: 0, skipIntroSec: 0, skipOutroSec: 0, qualities: [], audioQualities: [],
            routes: [], episodes: [], currentEpisodeIndex: 0, chapters: [], subtitles: [],
            danmaku: base.danmaku, actions: base.actions, nextCard: nil
        )
        engine.openOffline(playable, card: base.card)
        XCTAssertEqual(engine.state.phase, .buffering)
        XCTAssertTrue(engine.state.isPlaying)
        XCTAssertTrue(engine.state.isBuffering)
        XCTAssertNil(engine.state.errorMessage)
        XCTAssertTrue(engine.currentPlaybackDiagnostics().contains("phase=buffering"))

        engine.pause()
        XCTAssertEqual(engine.state.phase, .paused)
        XCTAssertFalse(engine.state.isPlaying)
        XCTAssertFalse(engine.state.isBuffering)

        engine.pauseForPool()
        XCTAssertEqual(engine.state.phase, .paused)
        XCTAssertNotNil(engine.state.session, "pauseForPool must keep the session warm")

        engine.activatePrepared()
        XCTAssertTrue(engine.state.isPlaying)
        XCTAssertFalse(engine.isMuted)

        engine.close()
        XCTAssertEqual(engine.state.phase, .idle)
        XCTAssertNil(engine.state.session)
        XCTAssertFalse(engine.state.isPlaying)
    }

    // MARK: - Helpers

    private func item(_ time: Double, _ text: String) -> CoreDanmakuItem {
        CoreDanmakuItem(timeSec: time, text: text, color: "", mode: 1, size: 25)
    }

    private func playSession(currentEpisode: Int, episodeCount: Int) -> PlaySessionData {
        let card = MediaCard(
            id: "BV1", source: .bili, title: "会话标题", subtitle: "", author: "", authorId: "", aspect: .landscape,
            badge: "", categoryTag: "", score: "", durationSec: 1200, progressSec: 0, episode: currentEpisode + 1,
            totalEpisodes: episodeCount, isLive: false, isVertical: false, viewerCountText: "", likeCountText: "",
            commentCountText: "", publishedText: "", artworkMood: .inkPorcelain, artworkMonogram: "会", coverURL: nil
        )
        return PlaySessionData(
            sessionId: "s-1", card: card, authorAvatarURL: nil, streamURL: nil, streamKind: .hls, headers: [:],
            audioURL: nil, volumeGain: 1, aspectRatio: 16.0 / 9.0, durationSec: 1200, resumePositionSec: 0,
            skipIntroSec: 0, skipOutroSec: 0, qualities: [], audioQualities: [], routes: [],
            episodes: (0..<episodeCount).map {
                EpisodeItem(index: $0, id: "ep\($0)", title: "P\($0 + 1)", durationSec: 1200, isCurrent: $0 == currentEpisode, badge: "")
            },
            currentEpisodeIndex: currentEpisode, chapters: [], subtitles: [],
            danmaku: DanmakuSourceInfo(supported: false, isLive: false, endpoint: "", wsEndpoint: ""),
            actions: PlayActionState(canLike: false, liked: false, canCollect: false, collected: false, canFollow: false, followed: false, likeCount: 0, commentCount: 0),
            nextCard: nil
        )
    }
}


/// #1999: a headset's play and pause reach what plays on screen, and the 喜马拉雅 player behind it gets them back.
@MainActor
final class MediaKeys1999Tests: XCTestCase {
    private final class Album: NowPlayingSource {
        var published = 0
        var plays = false
        func publishNowPlaying() {
            published += 1
            MPNowPlayingInfoCenter.default().nowPlayingInfo = [MPNowPlayingInfoPropertyPlaybackRate: plays ? 1.0 : 0.0]
        }
    }

    private func video(_ id: String, live: Bool = false) throws -> PlaybackEngine {
        let store = AppStore(repository: MockMediaRepository.shared)
        let engine = PlaybackEngine(store: store)
        let card = MediaCard(
            id: id, source: .douyin, title: "视频 \(id)", subtitle: "", author: "作者", authorId: "", aspect: .portrait,
            badge: "", categoryTag: "", score: "", durationSec: 60, progressSec: 0, episode: 1, totalEpisodes: 1,
            isLive: live, isVertical: true, viewerCountText: "", likeCountText: "", commentCountText: "", publishedText: "",
            artworkMood: .inkPorcelain, artworkMonogram: "视", coverURL: nil
        )
        engine.openOffline(PlaySessionData(
            sessionId: id, card: card, authorAvatarURL: nil, streamURL: URL(fileURLWithPath: "/tmp/\(id)-1999.mp4"), streamKind: .progressive,
            headers: [:], audioURL: nil, volumeGain: 1, aspectRatio: 9.0 / 16.0, durationSec: 60, resumePositionSec: 0,
            skipIntroSec: 0, skipOutroSec: 0, qualities: [], audioQualities: [], routes: [], episodes: [], currentEpisodeIndex: 0,
            chapters: [], subtitles: [], danmaku: DanmakuSourceInfo(supported: false, isLive: false, endpoint: "", wsEndpoint: ""),
            actions: PlayActionState(canLike: false, liked: false, canCollect: false, collected: false, canFollow: false, followed: false, likeCount: 0, commentCount: 0),
            nextCard: nil
        ), card: card)
        addTeardownBlock { @MainActor in engine.close() }
        return engine
    }

    private var shownTitle: String? {
        MPNowPlayingInfoCenter.default().nowPlayingInfo?[MPMediaItemPropertyTitle] as? String
    }

    private func toggle() -> Bool { MediaKeys.shared.press { !$0.mediaKeysPlaying } }

    func testAHeadsetPausesAndPlaysTheVideoAndTheLiveRoomOnScreen() throws {
        for live in [false, true] {
            let engine = try video(live ? "room" : "clip", live: live)
            XCTAssertTrue(engine.state.isPlaying)
            XCTAssertEqual(shownTitle, live ? "视频 room" : "视频 clip")
            XCTAssertTrue(toggle())
            XCTAssertFalse(engine.state.isPlaying)
            XCTAssertTrue(toggle(), "paused, it is still the one to play")
            XCTAssertTrue(engine.state.isPlaying)
            engine.close()
            XCTAssertFalse(toggle(), "nothing is on")
        }
    }

    func testAFeedKeepsItsOwnPauseAndAMutedTileHasNoKeys() throws {
        let engine = try video("feed")
        var paused: [Bool] = []
        engine.onMediaKey = { paused.append($0) }
        XCTAssertTrue(toggle())
        XCTAssertEqual(paused, [true])
        let tile = try video("tile")
        tile.close()
        XCTAssertFalse(toggle())
        tile.isMuted = true
        engine.pause()
        engine.play()
        XCTAssertEqual(shownTitle, "视频 feed")
    }

    func testOffScreenTheAlbumBehindHasTheKeysAgain() throws {
        let album = Album()
        NowPlayingOwner.claim(album)
        defer { NowPlayingOwner.release(album) }
        let engine = try video("left")
        XCTAssertFalse(NowPlayingOwner.owns(album))
        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        XCTAssertTrue(NowPlayingOwner.owns(album), "the lock screen must not start a video that stops in the background")
        XCTAssertEqual(album.published, 1)
        engine.seek(to: 5)
        XCTAssertTrue(NowPlayingOwner.owns(album), "the stopped video took the keys back off screen")
        NotificationCenter.default.post(name: .myDouyinWillEnterForeground, object: nil)
        XCTAssertFalse(NowPlayingOwner.owns(album))

        // Paused, the video leaves the album the user started meanwhile alone.
        engine.pause()
        album.plays = true
        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        NotificationCenter.default.post(name: .myDouyinWillEnterForeground, object: nil)
        XCTAssertTrue(NowPlayingOwner.owns(album))
        engine.play()
        XCTAssertFalse(NowPlayingOwner.owns(album))
        engine.close()
        XCTAssertTrue(NowPlayingOwner.owns(album))
    }
}


/// Verifies non-background video playback pauses immediately on lock/background (`willResignActive`
/// and `didEnterBackground`) while preserving background listening (听抖音 / 后台听视频) and PiP (#1290).
@MainActor
final class PlaybackLifecyclePause1290Tests: XCTestCase {

    func testLifecyclePausePolicyCoversShortFeedPiPAndBackgroundAudio() {
        // Short feed (Douyin / Hongguo / TikTok): pauses immediately on resign active and background.
        XCTAssertTrue(
            PlaybackEngine.shouldPauseOnWillResignActive(
                continuesInBackground: false,
                allowsAutomaticPiP: false,
                isPiPPossible: false,
                isPiPActive: false
            )
        )
        XCTAssertTrue(
            PlaybackEngine.shouldPauseOnDidEnterBackground(
                continuesInBackground: false,
                isPiPActive: false
            )
        )

        // Background audio listening (听抖音 / 后台听视频): never pauses on lock or background.
        XCTAssertFalse(
            PlaybackEngine.shouldPauseOnWillResignActive(
                continuesInBackground: true,
                allowsAutomaticPiP: false,
                isPiPPossible: false,
                isPiPActive: false
            )
        )
        XCTAssertFalse(
            PlaybackEngine.shouldPauseOnDidEnterBackground(
                continuesInBackground: true,
                isPiPActive: false
            )
        )

        // Long player with automatic PiP possible: defers on willResignActive so iOS can launch PiP,
        // then pauses immediately on didEnterBackground if PiP did not start (e.g. screen locked).
        XCTAssertFalse(
            PlaybackEngine.shouldPauseOnWillResignActive(
                continuesInBackground: false,
                allowsAutomaticPiP: true,
                isPiPPossible: true,
                isPiPActive: false
            )
        )
        XCTAssertTrue(
            PlaybackEngine.shouldPauseOnDidEnterBackground(
                continuesInBackground: false,
                isPiPActive: false
            )
        )

        // Long player already in active PiP: stays playing across resign active and background.
        XCTAssertFalse(
            PlaybackEngine.shouldPauseOnWillResignActive(
                continuesInBackground: false,
                allowsAutomaticPiP: true,
                isPiPPossible: true,
                isPiPActive: true
            )
        )
        XCTAssertFalse(
            PlaybackEngine.shouldPauseOnDidEnterBackground(
                continuesInBackground: false,
                isPiPActive: true
            )
        )
    }

    func testShortFeedEnginePausesAVPlayerImmediatelyOnWillResignActiveAndRespectsBackgroundListening() throws {
        let store = AppStore(repository: MockMediaRepository.shared)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        let engine = PlaybackEngine(store: store)
        engine.isShortForm = true
        engine.allowsAutomaticPiP = false
        addTeardownBlock { @MainActor in engine.close() }

        let session = try makePlayableOfflineSession()
        engine.openOffline(session, card: session.card)
        XCTAssertTrue(engine.state.isPlaying)
        XCTAssertFalse(engine.isAVPlayerPaused, "AVPlayer should be active/buffering before resign active")

        // Locking screen or entering switcher fires willResignActive first: AVPlayer must pause immediately.
        NotificationCenter.default.post(name: UIApplication.willResignActiveNotification, object: nil)
        XCTAssertTrue(engine.isAVPlayerPaused, "short-feed AVPlayer must pause immediately on willResignActive")
        XCTAssertTrue(engine.state.isPlaying, "user playback intent should stay true for foreground resume")

        // Returning from a transient resign-active (e.g. Control Center) resumes playback cleanly.
        NotificationCenter.default.post(name: UIApplication.didBecomeActiveNotification, object: nil)
        XCTAssertFalse(engine.isAVPlayerPaused, "transient resign-active should resume when becoming active again")

        // Full lock / background sequence keeps AVPlayer paused.
        NotificationCenter.default.post(name: UIApplication.willResignActiveNotification, object: nil)
        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        XCTAssertTrue(engine.isAVPlayerPaused)

        // Returning to foreground resumes the offline playback cleanly.
        NotificationCenter.default.post(name: .myDouyinWillEnterForeground, object: store)
        XCTAssertFalse(engine.isAVPlayerPaused)

        // Enabling background listening (听抖音) must keep playback running across lock/background.
        engine.continuesInBackground = true
        NotificationCenter.default.post(name: UIApplication.willResignActiveNotification, object: nil)
        NotificationCenter.default.post(name: UIApplication.didEnterBackgroundNotification, object: nil)
        XCTAssertFalse(engine.isAVPlayerPaused, "听抖音 background listening must not pause on lock/background")
        NotificationCenter.default.post(name: UIApplication.didBecomeActiveNotification, object: nil)
    }

    private func makePlayableOfflineSession() throws -> PlaySessionData {
        let card = MediaCard(
            id: "dy-1290", source: .douyin, title: "短视频", subtitle: "", author: "作者", authorId: "u-1",
            aspect: .vertical, badge: "", categoryTag: "", score: "", durationSec: 30, progressSec: 0,
            episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "",
            likeCountText: "", commentCountText: "", publishedText: "", artworkMood: .inkPorcelain,
            artworkMonogram: "短", coverURL: nil
        )
        let localURL = try XCTUnwrap(URL(string: "http://127.0.0.1:1/test-1290.mp4"))
        return PlaySessionData(
            sessionId: "", card: card, authorAvatarURL: nil, streamURL: localURL, streamKind: .progressive,
            headers: [:], audioURL: nil, volumeGain: 1, aspectRatio: 9.0 / 16.0, durationSec: 30,
            resumePositionSec: 0, skipIntroSec: 0, skipOutroSec: 0, qualities: [], audioQualities: [],
            routes: [], episodes: [], currentEpisodeIndex: 0, chapters: [], subtitles: [],
            danmaku: DanmakuSourceInfo(supported: false, isLive: false, endpoint: "", wsEndpoint: ""),
            actions: PlayActionState(canLike: false, liked: false, canCollect: false, collected: false, canFollow: false, followed: false, likeCount: 0, commentCount: 0),
            nextCard: nil
        )
    }
}

/// Verifies #1304 player window gestures (single-tap HUD toggle without pausing, double-tap
/// fullscreen <-> split/window toggle) and bottom quick-action controls for live vs VOD.
@MainActor
final class LongPlayerControls1304Tests: XCTestCase {

    func testSingleTapTogglesHUDVisibilityWithoutPausingAndPlayPauseControlsPlayback() throws {
        let vodCard = try XCTUnwrap(MockMediaRepository.shared.feed(mode: .bili, channelId: "all", filterChip: nil).gridItems.first)
        let (vc, _, _) = makePlayer(card: vodCard, size: CGSize(width: 375, height: 812), idiom: .phone)

        XCTAssertEqual(vc.stageSingleTap.numberOfTapsRequired, 1)
        XCTAssertEqual(vc.stageDoubleTap.numberOfTapsRequired, 2)
        XCTAssertTrue(vc.isPlaying)
        XCTAssertTrue(vc.isHUDVisible)

        let hudOverlay = try XCTUnwrap(view(withIdentifier: "longPlayer.hudOverlay", in: vc.view))
        let playPauseBtn = try XCTUnwrap(button(withIdentifier: "longPlayer.playPause", in: vc.view))

        vc.handleStageSingleTap()
        settle(vc)
        XCTAssertFalse(vc.isHUDVisible)
        XCTAssertEqual(hudOverlay.alpha, 0, accuracy: 0.01)
        XCTAssertTrue(vc.isPlaying, "single-tapping the video surface must not pause playback")

        vc.handleStageSingleTap()
        settle(vc)
        XCTAssertTrue(vc.isHUDVisible)
        XCTAssertEqual(hudOverlay.alpha, 1, accuracy: 0.01)
        XCTAssertTrue(vc.isPlaying)

        playPauseBtn.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertFalse(vc.isPlaying, "bottom play/pause button must pause playback")
        XCTAssertTrue(vc.isHUDVisible)

        playPauseBtn.sendActions(for: .touchUpInside)
        settle(vc)
        XCTAssertTrue(vc.isPlaying, "bottom play/pause button must resume playback")
    }

    func testDoubleTapTogglesFullscreenAndSplitWindowOnIPadAndNormalFrameOnIPhone() throws {
        let liveCard = try XCTUnwrap(MockMediaRepository.shared.feed(mode: .live, channelId: "all", filterChip: nil).gridItems.first)

        // iPad landscape: split-window (left video + right danmaku/panel) <-> fullscreen.
        let (padVC, _, _) = makePlayer(card: liveCard, size: CGSize(width: 1194, height: 834), idiom: .pad)
        let padStage = try XCTUnwrap(view(withIdentifier: "longPlayer.stageContainer", in: padVC.view))
        let padPanel = try XCTUnwrap(view(withIdentifier: "longPlayer.detailPanel", in: padVC.view))

        XCTAssertEqual(padVC.currentStageLayoutMode, .landscapeSplit)
        XCTAssertFalse(padVC.isFullscreen)
        XCTAssertFalse(padPanel.isHidden)
        XCTAssertEqual(padPanel.frame.width, 260, accuracy: 1, "a live room's panel is a third narrower than a video's 400 (#1580)")
        XCTAssertEqual(padStage.frame.maxX, padPanel.frame.minX, accuracy: 1.0)

        padVC.handleStageDoubleTap()
        settle(padVC)
        XCTAssertEqual(padVC.currentStageLayoutMode, .fullscreen)
        XCTAssertTrue(padVC.isFullscreen)
        XCTAssertTrue(padPanel.isHidden)
        XCTAssertEqual(padStage.frame.width, 1194, accuracy: 1.0)
        XCTAssertTrue(padVC.isPlaying, "double-tap fullscreen toggle must not pause playback")

        padVC.handleStageDoubleTap()
        settle(padVC)
        XCTAssertEqual(padVC.currentStageLayoutMode, .landscapeSplit)
        XCTAssertFalse(padVC.isFullscreen)
        XCTAssertFalse(padPanel.isHidden)
        XCTAssertLessThan(padStage.frame.width, 1194)

        // iPhone portrait: normal stacked player frame <-> fullscreen.
        let verticalVOD = MediaCard(
            id: "vod-1304", source: .bili, title: "竖屏测试", subtitle: "", author: "UP", authorId: "u1",
            aspect: .vertical, badge: "", categoryTag: "", score: "", durationSec: 120, progressSec: 0,
            episode: 1, totalEpisodes: 1, isLive: false, isVertical: true, viewerCountText: "",
            likeCountText: "", commentCountText: "", publishedText: "", artworkMood: .inkPorcelain,
            artworkMonogram: "测", coverURL: nil
        )
        let (phoneVC, _, _) = makePlayer(card: verticalVOD, size: CGSize(width: 375, height: 812), idiom: .phone)
        let phoneStage = try XCTUnwrap(view(withIdentifier: "longPlayer.stageContainer", in: phoneVC.view))
        let phonePanel = try XCTUnwrap(view(withIdentifier: "longPlayer.detailPanel", in: phoneVC.view))

        XCTAssertEqual(phoneVC.currentStageLayoutMode, .portraitStacked)
        XCTAssertFalse(phonePanel.isHidden)
        XCTAssertLessThan(phoneStage.frame.height, 600)

        phoneVC.handleStageDoubleTap()
        settle(phoneVC)
        XCTAssertEqual(phoneVC.currentStageLayoutMode, .fullscreen)
        XCTAssertTrue(phonePanel.isHidden)
        XCTAssertEqual(phoneStage.frame.height, 812, accuracy: 1.0)

        phoneVC.handleStageDoubleTap()
        settle(phoneVC)
        XCTAssertEqual(phoneVC.currentStageLayoutMode, .portraitStacked)
        XCTAssertFalse(phonePanel.isHidden)
    }

    func testBottomQuickActionsMatchLiveVsVODAndInvokeEachActionCleanly() throws {
        // 1. Live with multiple routes: no speed button; has danmaku/settings/quality/route/fullscreen.
        let liveCard = try XCTUnwrap(MockMediaRepository.shared.feed(mode: .live, channelId: "all", filterChip: nil).gridItems.first)
        let (liveVC, _, _) = makePlayer(card: liveCard, size: CGSize(width: 375, height: 812), idiom: .phone, repository: MultiRouteLiveStubRepository(base: MockMediaRepository.shared))
        let liveRow = try XCTUnwrap(view(withIdentifier: "longPlayer.controlsRow", in: liveVC.view) as? UIStackView)

        for id in ["longPlayer.playPause", "longPlayer.danmakuToggle", "longPlayer.danmakuSettings", "longPlayer.quality", "longPlayer.route", "longPlayer.fullscreen"] {
            XCTAssertFalse(try XCTUnwrap(button(withIdentifier: id, in: liveRow)).isHidden, "\(id) should be visible on multi-route live stream")
        }
        XCTAssertTrue(try XCTUnwrap(button(withIdentifier: "longPlayer.speed", in: liveRow)).isHidden, "speed button must be hidden on live streams")
        assertNonOverlappingHorizontalButtons(in: liveRow, containerWidth: 375)

        try XCTUnwrap(button(withIdentifier: "longPlayer.route", in: liveRow)).sendActions(for: .touchUpInside)
        settle(liveVC)
        XCTAssertEqual((liveVC.presentedViewController as? UIAlertController)?.title, "切换播放线路")
        liveVC.dismiss(animated: false)
        settle(liveVC)

        // 2. Live with single route: line picker is hidden too.
        let (singleLiveVC, _, _) = makePlayer(card: liveCard, size: CGSize(width: 375, height: 812), idiom: .phone)
        let singleLiveRow = try XCTUnwrap(view(withIdentifier: "longPlayer.controlsRow", in: singleLiveVC.view) as? UIStackView)
        XCTAssertTrue(try XCTUnwrap(button(withIdentifier: "longPlayer.route", in: singleLiveRow)).isHidden)
        XCTAssertTrue(try XCTUnwrap(button(withIdentifier: "longPlayer.speed", in: singleLiveRow)).isHidden)

        // 3. Multi-route VOD on narrow 375pt iPhone: all quick actions fit cleanly and trigger their handlers.
        let vodCard = try XCTUnwrap(MockMediaRepository.shared.feed(mode: .tvbox, channelId: "all", filterChip: nil).gridItems.first)
        let (vodVC, store, _) = makePlayer(card: vodCard, size: CGSize(width: 375, height: 812), idiom: .phone)
        let vodRow = try XCTUnwrap(view(withIdentifier: "longPlayer.controlsRow", in: vodVC.view) as? UIStackView)

        for id in ["longPlayer.playPause", "longPlayer.danmakuToggle", "longPlayer.danmakuSettings", "longPlayer.quality", "longPlayer.route", "longPlayer.speed", "longPlayer.fullscreen"] {
            XCTAssertFalse(try XCTUnwrap(button(withIdentifier: id, in: vodRow)).isHidden, "\(id) should be visible on multi-route VOD")
        }
        assertNonOverlappingHorizontalButtons(in: vodRow, containerWidth: 375)

        let initialDanmaku = store.settings.danmakuEnabled
        try XCTUnwrap(button(withIdentifier: "longPlayer.danmakuToggle", in: vodRow)).sendActions(for: .touchUpInside)
        XCTAssertEqual(store.settings.danmakuEnabled, !initialDanmaku)
        try XCTUnwrap(button(withIdentifier: "longPlayer.danmakuToggle", in: vodRow)).sendActions(for: .touchUpInside)
        XCTAssertEqual(store.settings.danmakuEnabled, initialDanmaku)

        try XCTUnwrap(button(withIdentifier: "longPlayer.danmakuSettings", in: vodRow)).sendActions(for: .touchUpInside)
        settle(vodVC)
        XCTAssertTrue((vodVC.presentedViewController as? UINavigationController)?.viewControllers.first is DanmakuSubtitleSettingsViewController)
        vodVC.dismiss(animated: false)
        settle(vodVC)

        try XCTUnwrap(button(withIdentifier: "longPlayer.quality", in: vodRow)).sendActions(for: .touchUpInside)
        settle(vodVC)
        XCTAssertNotNil(vodVC.presentedViewController)
        vodVC.dismiss(animated: false)
        settle(vodVC)

        try XCTUnwrap(button(withIdentifier: "longPlayer.speed", in: vodRow)).sendActions(for: .touchUpInside)
        settle(vodVC)
        XCTAssertEqual((vodVC.presentedViewController as? UIAlertController)?.title, "播放倍速")
        vodVC.dismiss(animated: false)
        settle(vodVC)

        // The speed is this title's; 默认播放倍速 stays (#1735).
        vodVC.applyPlaybackSpeed(1.25)
        XCTAssertEqual(try XCTUnwrap(button(withIdentifier: "longPlayer.speed", in: vodRow)).configuration?.attributedTitle.map { String($0.characters) }, "1.25x")
        XCTAssertEqual(store.settings.defaultSpeed, 1)
    }

    /// #1742: at the end of a B 站 or YouTube video the next of its list plays, at 默认播放倍速 (#1735); a film stays.
    func testTheEndOfAVideoGoesOnToItsList() async throws {
        let harness = try DouyinHarness()
        MockURLProtocol.route("/api/v1/play", 200, Data("{}".utf8))
        func player(_ source: ModeID, at index: Int) -> LongPlayerViewController {
            let cards = (0..<4).map { harness.repository.card(CoreMediaCard(source: source, id: "v\($0)", title: "v\($0)", aspect: "16:9", durationSec: 60)) }
            let vc = LongPlayerViewController(card: cards[index], episodeIndex: 0, multiLive: false, playlist: cards, store: harness.store, router: harness.router)
            vc.loadViewIfNeeded()
            return vc
        }
        for source in [ModeID.bili, .youtube] {
            let vc = player(source, at: 2)
            vc.applyPlaybackSpeed(2)
            vc.playbackEnded()
            XCTAssertEqual(vc.playingCard.id, "v3")
            XCTAssertEqual(vc.playbackSpeed, 1)
            vc.playbackEnded()
            XCTAssertEqual(vc.playingCard.id, "v3", "the list is through")
        }

        harness.store.settings.autoNextShuffle = true
        let shuffled = player(.bili, at: 2)
        var played = [shuffled.playingCard.id]
        for _ in 0..<3 {
            shuffled.playbackEnded()
            played.append(shuffled.playingCard.id)
        }
        XCTAssertEqual(Set(played), ["v0", "v1", "v2", "v3"], "each once, those above the opened one too")

        let film = player(.tvbox, at: 0)
        film.playbackEnded()
        XCTAssertEqual(film.playingCard.id, "v0")
        harness.store.settings.autoplayNext = false
        let off = player(.bili, at: 0)
        off.playbackEnded()
        XCTAssertEqual(off.playingCard.id, "v0")
    }

    /// #1854: the episode after one that played to its end plays by itself.
    func testTheNextEpisodePlaysWhenOneEnds() async throws {
        let harness = try DouyinHarness()
        let clip = try await DouyinHarness.clip(width: 160, height: 90)
        let episodes = #"[{"index":0,"id":"e1","title":"第1集"},{"index":1,"id":"e2","title":"第2集"}]"#
        func session(at index: Int) -> Data {
            Data(#"{"sessionId":"s\#(index)","source":"renren","id":"r1","title":"剧","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","durationSec":60,"episodes":\#(episodes),"currentEpisodeIndex":\#(index),"danmaku":{},"actions":{}}"#.utf8)
        }
        MockURLProtocol.route("/api/v1/modes/renren/detail", 200, Data(#"{"card":{"source":"renren","id":"r1","title":"剧"},"routes":[{"id":"r","name":"选集","episodes":\#(episodes)}]}"#.utf8))
        MockURLProtocol.route("/api/v1/play", 200, session(at: 0))
        let card = harness.repository.card(CoreMediaCard(source: .renren, id: "r1", title: "剧", aspect: "2:3", durationSec: 60))
        let vc = LongPlayerViewController(card: card, episodeIndex: 0, multiLive: false, store: harness.store, router: harness.router)
        let window = harness.show(vc)
        defer { vc.engine.close() }
        await waitFor("the first episode", in: window, timeout: 15) { vc.engine.state.phase == .playing }

        MockURLProtocol.route("/api/v1/play", 200, session(at: 1))
        let item = try XCTUnwrap(vc.engine.videoView.playerLayer.player?.currentItem)
        NotificationCenter.default.post(name: AVPlayerItem.didPlayToEndTimeNotification, object: item)
        await waitFor("the second episode plays", in: window, timeout: 15) {
            vc.engine.state.session?.sessionId == "s1" && vc.engine.state.phase == .playing
        }
    }

    /// #1759: a B 站 video opens on its own 分P; 下一集 and 自动连播 go on into the 合集 beside them, before the list.
    func testTheNextOfABiliVideoGoesOnIntoItsCollection() async throws {
        let harness = try DouyinHarness()
        let clip = try await DouyinHarness.clip(width: 160, height: 90)
        let collection = #"[{"index":0,"id":"BV0","title":"第一集"},{"index":1,"id":"BV1","title":"第二集"},{"index":2,"id":"BV2","title":"第三集"}]"#
        let part = #"[{"index":0,"id":"11","title":"P1"}]"#
        func session(_ id: String, season: Bool, at index: Int) -> Data {
            Data(#"{"sessionId":"\#(id)","source":"bili","id":"BV0","title":"\#(id)","streamUrl":"\#(clip.absoluteString)","streamType":"progressive","durationSec":60,"episodes":\#(season ? collection : part),"currentEpisodeIndex":\#(index),"routes":[{"id":"route-0","name":"选集","active":\#(!season)},{"id":"season","name":"合集","active":\#(season)}],"danmaku":{},"actions":{}}"#.utf8)
        }
        func asked() -> [String] {
            MockURLProtocol.captured(path: "/api/v1/play").compactMap { try? JSONSerialization.jsonObject(with: $0.body) as? [String: Any] }
                .map { "\($0["routeId"] ?? "")/\($0["episodeId"] ?? "")" }
        }
        MockURLProtocol.route("/api/v1/modes/bili/detail", 200, Data(#"{"card":{"source":"bili","id":"BV0","title":"一"},"resumeRouteId":"route-0","routes":[{"id":"route-0","name":"选集","episodes":\#(part)},{"id":"season","name":"合集","episodes":\#(collection)}]}"#.utf8))
        MockURLProtocol.route("/api/v1/play", 200, session("s0", season: false, at: 0))
        let cards = ["BV0", "BVlist"].map { harness.repository.card(CoreMediaCard(source: .bili, id: $0, title: $0, aspect: "16:9", durationSec: 60)) }
        let vc = LongPlayerViewController(card: cards[0], episodeIndex: 0, multiLive: false, playlist: cards, store: harness.store, router: harness.router)
        let window = harness.show(vc)
        await waitFor("the 合集 bar", in: window) { !asked().isEmpty && vc.view.shows("1/3") }

        MockURLProtocol.route("/api/v1/play", 200, session("s1", season: true, at: 1))
        window.frame = CGRect(x: 0, y: 0, width: 844, height: 390)
        func next() -> UIButton? { vc.view.shown(UIButton.self).first { $0.accessibilityLabel == "下一集" } }
        await waitFor("下一集 in full screen", in: window) { next() != nil }
        try XCTUnwrap(next()).sendActions(for: .touchUpInside)
        await waitFor("the second video of the 合集", in: window) { asked().last == "season/BV1" && vc.view.shows("第二集") }

        MockURLProtocol.route("/api/v1/play", 200, session("s2", season: true, at: 2))
        vc.playbackEnded()
        await waitFor("the third", in: window) { asked().last == "season/BV2" && vc.view.shows("第三集") }
        XCTAssertEqual(vc.playingCard.id, "BV0", "still in the 合集")
        vc.playbackEnded()
        XCTAssertEqual(vc.playingCard.id, "BVlist", "then the list")
    }

    private func makePlayer(card: MediaCard, size: CGSize, idiom: UIUserInterfaceIdiom, repository: MediaRepository = MockMediaRepository.shared) -> (LongPlayerViewController, AppStore, UIWindow) {
        let store = AppStore(repository: repository)
        store.attachCore(state: .unavailable, client: nil, repository: nil)
        store.setLiveGridLayout(.single)
        let vc = LongPlayerViewController(card: card, episodeIndex: 0, multiLive: false, store: store, router: AppRouter(store: store))
        if #available(iOS 17.0, *) {
            vc.traitOverrides.userInterfaceIdiom = idiom
        }
        let window = UIWindow(frame: CGRect(origin: .zero, size: size))
        window.rootViewController = vc
        window.makeKeyAndVisible()
        addTeardownBlock { @MainActor in
            vc.dismiss(animated: false)
            window.isHidden = true
            window.rootViewController = nil
        }
        settle(vc)
        return (vc, store, window)
    }

    private func settle(_ vc: UIViewController) {
        vc.view.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.35))
        vc.view.layoutIfNeeded()
    }

    private func view(withIdentifier id: String, in root: UIView) -> UIView? {
        if root.accessibilityIdentifier == id { return root }
        for sub in root.subviews {
            if let found = view(withIdentifier: id, in: sub) { return found }
        }
        return nil
    }

    private func button(withIdentifier id: String, in root: UIView) -> UIButton? {
        view(withIdentifier: id, in: root) as? UIButton
    }

    private func assertNonOverlappingHorizontalButtons(in row: UIStackView, containerWidth: CGFloat) {
        let visibleButtons = row.arrangedSubviews.compactMap { $0 as? UIButton }.filter { !$0.isHidden }
        XCTAssertGreaterThanOrEqual(visibleButtons.count, 5)
        var prevMaxX: CGFloat = -1
        for btn in visibleButtons {
            let frame = btn.convert(btn.bounds, to: row.window)
            XCTAssertGreaterThan(frame.width, 16, "\(btn.accessibilityIdentifier ?? "") must not collapse")
            XCTAssertGreaterThanOrEqual(frame.minX, prevMaxX - 0.5, "\(btn.accessibilityIdentifier ?? "") overlaps previous control")
            XCTAssertLessThanOrEqual(frame.maxX, containerWidth + 0.5, "\(btn.accessibilityIdentifier ?? "") overflows narrow screen")
            prevMaxX = frame.maxX
        }
    }
}

private final class MultiRouteLiveStubRepository: MediaRepository {
    private let base: MediaRepository
    init(base: MediaRepository) { self.base = base }
    func channels(for mode: ModeID) -> [ChannelTab] { base.channels(for: mode) }
    func feed(mode: ModeID, channelId: String, filterChip: String?) -> FeedSnapshot { base.feed(mode: mode, channelId: channelId, filterChip: filterChip) }
    func detail(for card: MediaCard) -> MediaDetailData {
        let d = base.detail(for: card)
        let routes = [
            MediaRoute(id: "cdn-1", name: "主线路", qualityHint: "原画", episodes: []),
            MediaRoute(id: "cdn-2", name: "备用线路", qualityHint: "蓝光", episodes: []),
        ]
        return MediaDetailData(
            card: d.card, seriesTitle: d.seriesTitle, seriesMeta: d.seriesMeta, studioName: d.studioName,
            description: d.description, year: d.year, area: d.area, tags: d.tags, actors: d.actors,
            castMembers: d.castMembers, seasons: d.seasons, activeSeasonIndex: d.activeSeasonIndex,
            originalNovelCard: d.originalNovelCard, routes: routes, resumeRouteId: "cdn-1",
            resumeEpisodeIndex: 0, resumePositionSec: 0, collected: d.collected, followed: d.followed,
            related: d.related, comments: d.comments
        )
    }
    func creatorProfile(authorId: String, name: String, source: ModeID) -> CreatorProfile { base.creatorProfile(authorId: authorId, name: name, source: source) }
    func comments(for card: MediaCard) -> [CommentItem] { base.comments(for: card) }
    func chapter(for book: MediaCard, chapterIndex: Int) -> ReadChapterData { base.chapter(for: book, chapterIndex: chapterIndex) }
    func audioTrack(for card: MediaCard) -> AudioTrackState { base.audioTrack(for: card) }
    func search(query: String, mode: ModeID?) -> [SearchSectionData] { base.search(query: query, mode: mode) }
    func hotKeywords(for mode: ModeID) -> [String] { base.hotKeywords(for: mode) }
    func initialHistory() -> [MediaCard] { base.initialHistory() }
    func initialCollections() -> [MediaCard] { base.initialCollections() }
    func initialBookshelf() -> [MediaCard] { base.initialBookshelf() }
    func tvboxSources() -> [TvboxSourceItem] { base.tvboxSources() }
    func companions() -> [CompanionDevice] { base.companions() }
    func modeStatuses() -> [ModeID: ModeStatusInfo] { base.modeStatuses() }
}
