package dev.margbug.mydouyin.tv.player

import android.graphics.SurfaceTexture
import android.media.MediaFormat
import android.view.Surface
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.mediacodec.MediaCodecAdapter
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo
import java.lang.reflect.Proxy
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1204: under 铺满裁切 a codec the next episode opens crops from its first frame, not from its first output. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
@OptIn(UnstableApi::class)
class CropCodecScaling1204Test {
    @Test fun aNewVideoCodecCropsBeforeItsFirstInput() {
        val calls = mutableListOf<String>()
        val type = MediaCodecAdapter::class.java
        val codec = Proxy.newProxyInstance(type.classLoader, arrayOf(type)) { _, method, args ->
            calls += "${method.name}${args?.toList().orEmpty()}"
            null
        } as MediaCodecAdapter
        val codecs = MediaCodecAdapter.Factory { codec }.startingIn { C.VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING }
        val info = MediaCodecInfo.newInstance("c2.vendor.hevc.decoder", MimeTypes.VIDEO_H265, MimeTypes.VIDEO_H265, null, true, false, true, false, false)
        val format = Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H265).build()
        codecs.createAdapter(MediaCodecAdapter.Configuration.createForVideoDecoding(info, MediaFormat(), format, Surface(SurfaceTexture(0)), null))
        assertEquals(listOf("setVideoScalingMode[${C.VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING}]"), calls)
        // An audio codec has no picture to scale.
        codecs.createAdapter(MediaCodecAdapter.Configuration.createForAudioDecoding(info, MediaFormat(), format, null, null))
        assertEquals(1, calls.size)
    }
}
