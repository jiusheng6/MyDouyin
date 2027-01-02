package dev.margbug.mydouyin.tv.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.BaseRenderer
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo
import org.robolectric.RuntimeEnvironment

@OptIn(UnstableApi::class)
internal fun MediaCodecInfo.supportsTestFormat(format: Format) = isFormatSupported(RuntimeEnvironment.getApplication(), format)

@OptIn(UnstableApi::class)
internal abstract class TestAudioRenderer : BaseRenderer(C.TRACK_TYPE_AUDIO) {
    protected abstract fun resetPlaybackPosition()
    override fun onPositionReset(positionUs: Long, joining: Boolean, sampleStreamIsResetToKeyFrame: Boolean) = resetPlaybackPosition()
}
