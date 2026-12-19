package dev.margbug.mydouyin.tv.player

import android.media.MediaCodecList
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector

/**
 * Whether the device's [decoderName] decodes [mimeType] at [width]×[height] exactly as given, the
 * height being the height, or null when the platform does not say.
 *
 * Media3 asks the same question but, when a decoder refuses a portrait size, accepts it if the
 * decoder takes the size on its side (MediaCodecInfo's rotated-resolution workaround). A Sony
 * BRAVIA (MT5891, Android 9) has `OMX.MTK.VIDEO.DECODER.AVC` take 1920×1080 but not 1080×1920,
 * so Media3 handed it Douyin's 1080×1920 1080P stream, which it drew as two side-by-side halves
 * without failing (#1030).
 */
internal fun decoderTakesSize(decoderName: String, mimeType: String, width: Int, height: Int): Boolean? {
    val info = MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos
        .firstOrNull { !it.isEncoder && it.name == decoderName } ?: return null
    val video = runCatching { info.getCapabilitiesForType(mimeType) }.getOrNull()?.videoCapabilities ?: return null
    return video.isSizeSupported(width, height)
}

/**
 * Whether [decoderName] is an old MediaTek TV OMX decoder on a portrait frame it lays out at the
 * wrong stride. Such a decoder's media_codecs.xml declares 1920×1920 or 4096×2160, so it says yes to
 * isSizeSupported(1080, 1920), yet a portrait frame 1080 wide or more than 1280 high comes out as two
 * side-by-side halves without an error: 0.4.4's size check never fired on the BRAVIA (#1030). Phones
 * carry the same decoder names and draw such frames fine, and newer TVs decode on Codec2 `c2.mtk.*`,
 * so only a TV's `OMX.MTK.VIDEO.DECODER.*` counts.
 */
internal fun mtkTvPortraitStrideDefect(decoderName: String, width: Int, height: Int, isTv: Boolean): Boolean =
    isTv && decoderName.startsWith("OMX.MTK.VIDEO.DECODER.", ignoreCase = true) &&
        height > width && (height > 1280 || width >= 1080)

/**
 * Reports each video format a player's decoder would garble at its size to [onUnsupported], with
 * why: the platform does not declare the size, or [mtkTvPortraitStrideDefect] (#1030).
 */
@OptIn(UnstableApi::class)
internal class DecoderSizeWatch(
    private val isTv: Boolean,
    private val onUnsupported: (decoderName: String, format: Format, reason: String) -> Unit,
) : AnalyticsListener {
    private var decoderName: String? = null

    override fun onVideoDecoderInitialized(eventTime: AnalyticsListener.EventTime, decoderName: String, initializedTimestampMs: Long, initializationDurationMs: Long) {
        this.decoderName = decoderName
    }

    override fun onVideoInputFormatChanged(eventTime: AnalyticsListener.EventTime, format: Format, decoderReuseEvaluation: DecoderReuseEvaluation?) {
        // The first format of a codec arrives after its onVideoDecoderInitialized; a reused codec names itself.
        val decoder = decoderReuseEvaluation?.decoderName ?: decoderName ?: return
        val mime = format.sampleMimeType ?: return
        if (format.width <= 0 || format.height <= 0) return
        val declared = decoderTakesSize(decoder, mime, format.width, format.height)
        val reason = when {
            declared == false -> "isSizeSupported=false"
            mtkTvPortraitStrideDefect(decoder, format.width, format.height, isTv) -> "mtk_tv_portrait_stride isSizeSupported=$declared"
            else -> return
        }
        onUnsupported(decoder, format, reason)
    }
}

/**
 * [delegate]'s decoders with the software ones (`OMX.google.*`, `c2.android.*`) ahead of the
 * hardware ones for video, for a stream the hardware decoder garbles and no lower quality avoids
 * (#1030). Audio and secure video keep their order.
 */
@OptIn(UnstableApi::class)
internal fun softwareFirstVideoCodecSelector(delegate: MediaCodecSelector) = MediaCodecSelector { mime, secure, tunneling ->
    val codecs = delegate.getDecoderInfos(mime, secure, tunneling)
    if (!MimeTypes.isVideo(mime) || secure) codecs else codecs.sortedBy { !it.softwareOnly }
}
