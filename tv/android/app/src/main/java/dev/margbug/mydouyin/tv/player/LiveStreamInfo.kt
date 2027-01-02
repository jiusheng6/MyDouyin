package dev.margbug.mydouyin.tv.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.TransferListener
import androidx.media3.exoplayer.ExoPlayer
import dev.margbug.mydouyin.tv.core.PlaySession
import java.util.Locale
import java.util.concurrent.atomic.AtomicLong

/** Counts what the player's sources download, a live stream's included, whose load never ends (#1944). */
@OptIn(UnstableApi::class)
internal class TrafficCounter : TransferListener {
    private val total = AtomicLong()
    val bytes: Long get() = total.get()

    override fun onBytesTransferred(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean, bytesTransferred: Int) {
        total.addAndGet(bytesTransferred.toLong())
    }

    override fun onTransferInitializing(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean) = Unit
    override fun onTransferStart(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean) = Unit
    override fun onTransferEnd(source: DataSource, dataSpec: DataSpec, isNetwork: Boolean) = Unit
}

/** The player's counters at one moment; frames are null while no video decoder runs. */
internal data class LiveSample(
    val atMs: Long,
    val bytes: Long,
    val bufferedMs: Long,
    val playing: Boolean,
    val rendered: Int? = null,
    val dropped: Int? = null,
)

/** What [LiveRateMeter] works out of its samples, null where it cannot tell yet. */
internal data class LiveRates(val downloadBytesPerSec: Long? = null, val streamBitsPerSec: Long? = null, val fps: Float? = null)

/** Rates over the last [WINDOW_MS]: a live segment arrives in a burst, so one second alone says little. */
internal class LiveRateMeter {
    private val samples = ArrayDeque<LiveSample>()

    fun add(s: LiveSample): LiveRates {
        val last = samples.lastOrNull()
        // A new decoder counts from nothing again, and a clock or counter gone back is another player's.
        if (last != null && (s.atMs <= last.atMs || s.bytes < last.bytes || (s.rendered ?: 0) < (last.rendered ?: 0))) samples.clear()
        samples += s
        while (samples.size > 2 && s.atMs - samples[1].atMs >= WINDOW_MS) samples.removeFirst()
        val first = samples.first()
        val span = s.atMs - first.atMs
        if (span < MIN_SPAN_MS) return LiveRates()
        val bytes = s.bytes - first.bytes
        // The stream's own rate is its bytes over the seconds of video they hold: those played and those now waiting.
        val steady = samples.all { it.playing }
        val mediaMs = span + s.bufferedMs - first.bufferedMs
        val frames = if (steady && s.rendered != null && first.rendered != null) {
            s.rendered - first.rendered + ((s.dropped ?: 0) - (first.dropped ?: 0)).coerceAtLeast(0)
        } else null
        return LiveRates(
            downloadBytesPerSec = bytes * 1000 / span,
            streamBitsPerSec = (bytes * 8000 / mediaMs.coerceAtLeast(1)).takeIf { steady && span >= BITRATE_SPAN_MS && mediaMs >= BITRATE_SPAN_MS && it > 0 },
            fps = frames?.takeIf { it > 0 }?.let { it * 1000f / span },
        )
    }

    companion object {
        const val WINDOW_MS = 12_000L
        const val MIN_SPAN_MS = 900L
        const val BITRATE_SPAN_MS = 4_000L
    }
}

/** The player's side of 直播信息, apart from the player so that what is unset can be tested. */
internal data class LiveStreamState(
    val video: Format? = null,
    val audio: Format? = null,
    val width: Int = 0,
    val height: Int = 0,
    val surfaceWidth: Int = 0,
    val surfaceHeight: Int = 0,
    val videoDecoder: String = "",
    val bufferedMs: Long = 0,
    val liveOffsetMs: Long = C.TIME_UNSET,
    val rendered: Int? = null,
    val dropped: Int? = null,
)

internal data class LiveInfoGroup(val title: String, val rows: List<Pair<String, String>>)

/** Shown for what is measured but not known yet. */
internal const val LIVE_INFO_UNKNOWN = "—"

/**
 * 直播信息's rows. What every stream has keeps its row, "—" until it is known; what only some say (the CDN node,
 * the line, the delay) is left out when this one does not.
 */
@OptIn(UnstableApi::class)
internal fun liveInfoGroups(s: PlaySession, st: LiveStreamState, rates: LiveRates): List<LiveInfoGroup> {
    val video = st.video
    val audio = st.audio
    val width = st.width.takeIf { it > 0 } ?: video?.width ?: 0
    val height = st.height.takeIf { it > 0 } ?: video?.height ?: 0
    val fps = video?.frameRate?.takeIf { it > 0f } ?: rates.fps
    val audioRate = audio?.let(::bitrateOf)
    // A radio station's stream has sound alone.
    val soundOnly = audio != null && video == null && width <= 0
    return listOf(
        LiveInfoGroup("画面", if (soundOnly) emptyList() else buildList {
            add("分辨率" to if (width > 0 && height > 0) "$width × $height" else LIVE_INFO_UNKNOWN)
            add("帧率" to (fps?.let { "${trimmed(it)} FPS" } ?: LIVE_INFO_UNKNOWN))
            add("视频编码" to (video?.let { codecLabel(it.sampleMimeType, it.codecs) } ?: LIVE_INFO_UNKNOWN))
            if (st.videoDecoder.isNotEmpty()) add("解码器" to st.videoDecoder)
            if (st.surfaceWidth > 0 && st.surfaceHeight > 0) add("播放器尺寸" to "${st.surfaceWidth} × ${st.surfaceHeight}")
            if (st.rendered != null && st.dropped != null) add("丢帧" to "${st.dropped} / 已渲染 ${st.rendered}")
        }),
        LiveInfoGroup("声音", buildList {
            add("音频编码" to (audio?.let { codecLabel(it.sampleMimeType, it.codecs) } ?: LIVE_INFO_UNKNOWN))
            add("声道" to (audio?.channelCount?.takeIf { it > 0 }?.let(::channelLabel) ?: LIVE_INFO_UNKNOWN))
            add("采样率" to (audio?.sampleRate?.takeIf { it > 0 }?.let { "${trimmed(it / 1000f)} kHz" } ?: LIVE_INFO_UNKNOWN))
            if (audioRate != null) add("音频码率" to bitrateLabel(audioRate))
        }),
        LiveInfoGroup("网络", buildList {
            add("实时码率" to ((rates.streamBitsPerSec ?: video?.let(::bitrateOf))?.let(::bitrateLabel) ?: LIVE_INFO_UNKNOWN))
            add("下载速度" to (rates.downloadBytesPerSec?.let(::speedLabel) ?: LIVE_INFO_UNKNOWN))
            add("缓冲时长" to String.format(Locale.ROOT, "%.1f 秒", st.bufferedMs.coerceAtLeast(0) / 1000f))
            if (st.liveOffsetMs in 0..MAX_LIVE_OFFSET_MS) add("直播延迟" to String.format(Locale.ROOT, "%.1f 秒", st.liveOffsetMs / 1000f))
        }),
        LiveInfoGroup("线路", buildList {
            protocolLabel(s.streamProtocol)?.let { add("流协议" to it) }
            s.qualities.firstOrNull { it.active }?.label?.takeIf { it.isNotBlank() }?.let { add("清晰度" to it) }
            s.routes.firstOrNull { it.active }?.name?.takeIf { it.isNotBlank() }?.let { add("播放线路" to it) }
            s.streamHost.takeIf { it.isNotBlank() }?.let { add("CDN 节点" to it) }
        }),
    ).filter { it.rows.isNotEmpty() }
}

/** An offset past this is a playlist whose clock is wrong, not a delay. */
private const val MAX_LIVE_OFFSET_MS = 10 * 60_000L

private fun protocolLabel(protocol: String): String? = when (protocol) {
    "" -> null
    "flv" -> "HTTP-FLV"
    else -> protocol.uppercase(Locale.ROOT)
}

@OptIn(UnstableApi::class)
private fun bitrateOf(f: Format): Long? = listOf(f.averageBitrate, f.peakBitrate).firstOrNull { it > 0 }?.toLong()

/** As "H.265 / HEVC (hvc1.1.6.L120)". */
@OptIn(UnstableApi::class)
private fun codecLabel(mime: String?, codecs: String?, compact: Boolean = false): String? {
    val name = when (mime) {
        null, "" -> return codecs?.takeIf { it.isNotBlank() }
        MimeTypes.VIDEO_H264 -> if (compact) "H.264" else "H.264 / AVC"
        MimeTypes.VIDEO_H265 -> if (compact) "HEVC" else "H.265 / HEVC"
        MimeTypes.VIDEO_AV1 -> "AV1"
        MimeTypes.VIDEO_VP9 -> "VP9"
        MimeTypes.AUDIO_AAC -> "AAC"
        MimeTypes.AUDIO_MPEG -> "MP3"
        MimeTypes.AUDIO_MPEG_L2 -> "MP2"
        MimeTypes.AUDIO_AC3 -> "AC-3"
        MimeTypes.AUDIO_E_AC3, MimeTypes.AUDIO_E_AC3_JOC -> "E-AC-3"
        MimeTypes.AUDIO_DTS -> "DTS"
        MimeTypes.AUDIO_DTS_HD -> "DTS-HD"
        MimeTypes.AUDIO_DTS_EXPRESS -> "DTS Express"
        MimeTypes.AUDIO_TRUEHD -> "TrueHD"
        MimeTypes.AUDIO_OPUS -> "Opus"
        else -> if (compact) return null else mime.substringAfter('/').uppercase(Locale.ROOT)
    }
    return if (codecs.isNullOrBlank()) name else "$name ($codecs)"
}

@OptIn(UnstableApi::class)
internal fun tvMediaInfo(video: Format?, audio: Format?): String {
    fun codec(format: Format): String? {
        val mime = format.sampleMimeType ?: MimeTypes.getMediaMimeType(format.codecs)
        return codecLabel(mime, null, compact = true)
    }
    return buildList {
        if (video != null) {
            if (video.width > 0 && video.height > 0) add("${video.width}×${video.height}")
            codec(video)?.let(::add)
        }
        audio?.let(::codec)?.let(::add)
    }.joinToString(" · ")
}

private fun channelLabel(count: Int): String = when (count) {
    1 -> "单声道"
    2 -> "立体声"
    6 -> "5.1 声道"
    8 -> "7.1 声道"
    else -> "$count 声道"
}

internal fun bitrateLabel(bps: Long): String =
    if (bps >= 1_000_000) String.format(Locale.ROOT, "%.2f Mbps", bps / 1e6) else "${bps / 1000} kbps"

internal fun speedLabel(bytesPerSec: Long): String =
    if (bytesPerSec >= 1_048_576) String.format(Locale.ROOT, "%.2f MB/s", bytesPerSec / 1_048_576.0)
    else String.format(Locale.ROOT, "%.1f KB/s", bytesPerSec / 1024.0)

/** One decimal at most, and none for a whole number: 30, 29.9, 44.1. */
private fun trimmed(v: Float): String = String.format(Locale.ROOT, "%.1f", v).removeSuffix(".0")

@OptIn(UnstableApi::class)
internal fun liveStreamState(p: ExoPlayer, videoDecoder: String): LiveStreamState {
    val counters = p.videoDecoderCounters?.also { it.ensureUpdated() }
    return LiveStreamState(
        video = p.videoFormat,
        audio = p.audioFormat,
        width = p.videoSize.width,
        height = p.videoSize.height,
        surfaceWidth = p.surfaceSize.width,
        surfaceHeight = p.surfaceSize.height,
        videoDecoder = videoDecoder,
        bufferedMs = p.totalBufferedDuration,
        liveOffsetMs = p.currentLiveOffset,
        rendered = counters?.renderedOutputBufferCount,
        dropped = counters?.droppedBufferCount,
    )
}
