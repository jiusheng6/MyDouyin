package dev.margbug.mydouyin.tv.player

import android.os.Handler
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import androidx.media3.decoder.CryptoConfig
import androidx.media3.decoder.DecoderException
import androidx.media3.decoder.DecoderInputBuffer
import androidx.media3.decoder.SimpleDecoder
import androidx.media3.decoder.SimpleDecoderOutputBuffer
import androidx.media3.exoplayer.audio.AudioRendererEventListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.audio.DecoderAudioRenderer
import java.nio.ByteBuffer

/**
 * Plays the sound of films many boxes and phones have no decoder for, whose picture then played in silence:
 * AC-3, E-AC-3, DTS, TrueHD and FLAC (#1703). It stands behind the system's renderer, which keeps every format
 * the device decodes, or hands to the TV or amplifier, itself.
 */
@OptIn(UnstableApi::class)
internal class FfmpegAudioRenderer(
    handler: Handler?, listener: AudioRendererEventListener?, sink: AudioSink,
) : DecoderAudioRenderer<FfmpegAudioDecoder>(handler, listener, sink) {
    override fun getName() = "FfmpegAudioRenderer"

    override fun supportsFormatInternal(format: Format): Int = when {
        ffmpegName(format) == null || !FfmpegAudio.available -> C.FORMAT_UNSUPPORTED_TYPE
        !sinkSupportsFormat(stereoPcm(format.sampleRate)) -> C.FORMAT_UNSUPPORTED_SUBTYPE
        format.cryptoType != C.CRYPTO_TYPE_NONE -> C.FORMAT_UNSUPPORTED_DRM
        else -> C.FORMAT_HANDLED
    }

    override fun createDecoder(format: Format, cryptoConfig: CryptoConfig?) = FfmpegAudioDecoder(format)

    override fun getOutputFormat(decoder: FfmpegAudioDecoder): Format = stereoPcm(decoder.sampleRate)
}

@OptIn(UnstableApi::class)
private fun ffmpegName(format: Format): String? = when (format.sampleMimeType) {
    MimeTypes.AUDIO_AC3 -> "ac3"
    MimeTypes.AUDIO_E_AC3, MimeTypes.AUDIO_E_AC3_JOC -> "eac3"
    MimeTypes.AUDIO_DTS, MimeTypes.AUDIO_DTS_HD, MimeTypes.AUDIO_DTS_EXPRESS -> "dca"
    MimeTypes.AUDIO_TRUEHD -> "truehd"
    MimeTypes.AUDIO_FLAC -> "flac"
    else -> null
}

/** Surround sound is folded to stereo, which every device plays. */
@OptIn(UnstableApi::class)
private fun stereoPcm(sampleRate: Int): Format =
    Util.getPcmFormat(C.ENCODING_PCM_16BIT, 2, if (sampleRate == Format.NO_VALUE) 48_000 else sampleRate)

@OptIn(UnstableApi::class)
@Suppress("UNCHECKED_CAST") // SimpleDecoder fills the arrays itself
internal class FfmpegAudioDecoder(format: Format) : SimpleDecoder<DecoderInputBuffer, SimpleDecoderOutputBuffer, DecoderException>(
    arrayOfNulls<DecoderInputBuffer>(16) as Array<DecoderInputBuffer>,
    arrayOfNulls<SimpleDecoderOutputBuffer>(16) as Array<SimpleDecoderOutputBuffer>,
) {
    private val codec = checkNotNull(ffmpegName(format))
    private var handle = FfmpegAudio.open(
        codec, format.sampleRate.coerceAtLeast(0), format.channelCount.coerceAtLeast(1), format.initializationData.firstOrNull(),
    )

    /** What the stream says, once it has decoded; its container can name another. */
    @Volatile
    var sampleRate = format.sampleRate
        private set

    init {
        if (handle == 0L) {
            super.release()
            throw DecoderException("FFmpeg cannot open $codec")
        }
        setInitialInputBufferSize(MAX_PACKET_BYTES)
    }

    override fun getName() = "FFmpeg $codec"

    override fun createInputBuffer() = DecoderInputBuffer(DecoderInputBuffer.BUFFER_REPLACEMENT_MODE_DIRECT)

    override fun createOutputBuffer() = SimpleDecoderOutputBuffer(::releaseOutputBuffer)

    override fun createUnexpectedDecodeException(error: Throwable) = DecoderException("Unexpected decode error", error)

    override fun decode(input: DecoderInputBuffer, output: SimpleDecoderOutputBuffer, reset: Boolean): DecoderException? {
        if (reset) FfmpegAudio.reset(handle)
        val data = checkNotNull(input.data)
        val frames = FfmpegAudio.decode(handle, data, data.limit())
        if (frames == 0) {
            output.shouldBeSkipped = true // damaged, or the decoder waits for more
            return null
        }
        sampleRate = FfmpegAudio.sampleRate(handle)
        FfmpegAudio.take(handle, output.init(input.timeUs, frames * 4))
        return null
    }

    override fun release() {
        super.release() // ends the thread decode runs on
        FfmpegAudio.close(handle)
        handle = 0
    }

    private companion object {
        const val MAX_PACKET_BYTES = 16 * 1024 // grows with a larger one
    }
}

/** libmydouyin_audio.so, from scripts/build-android-tv-audio.sh; a build made without it does without. */
internal object FfmpegAudio {
    val available by lazy { runCatching { System.loadLibrary("mydouyin_audio") }.isSuccess }

    /** A decoder, or 0 when it does not open. */
    @JvmStatic external fun open(name: String, sampleRate: Int, channels: Int, extraData: ByteArray?): Long
    /** Decodes a packet and returns how many stereo frames [take] will copy out. */
    @JvmStatic external fun decode(handle: Long, input: ByteBuffer, size: Int): Int
    @JvmStatic external fun take(handle: Long, output: ByteBuffer)
    @JvmStatic external fun sampleRate(handle: Long): Int
    @JvmStatic external fun reset(handle: Long)
    @JvmStatic external fun close(handle: Long)
}
