package dev.margbug.mydouyin.tv.player

import android.media.MediaCodecInfo.CodecCapabilities
import android.media.MediaFormat
import android.view.SurfaceView
import android.view.TextureView
import androidx.activity.ComponentActivity
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.unit.dp
import androidx.core.view.allViews
import androidx.media3.common.C
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import kotlin.math.roundToInt
import kotlinx.coroutines.test.TestScope
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.MediaCodecInfoBuilder
import org.robolectric.shadows.ShadowMediaCodecList

@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26], qualifiers = "w960dp-h540dp-mdpi")
class VideoOrientationUiTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private fun pick(orientation: VideoOrientation) {
        compose.runMain { VideoOrientationStore.set(compose.activity, orientation) }
        compose.idleMain()
    }

    @After fun upright() = pick(VideoOrientation())

    private fun controller() = PlaybackController(compose.activity, TestScope(), { null }, { TvSettings() }, {})

    private fun output() = compose.runMain {
        compose.activity.window.decorView.allViews.single { it is SurfaceView || it is TextureView }
    }

    /** The picture's corners, top left first and then clockwise, for every choice; iOS's test has the same table. */
    @Test
    fun aTurnedPictureFillsItsPlaceAndMirrorsAsItShows() {
        var picture: LayoutCoordinates? = null
        var root: LayoutCoordinates? = null
        compose.setContent {
            val orientation = VideoOrientationStore.remember().value
            Box(Modifier.size(400.dp).onGloballyPositioned { root = it }) {
                Box(Modifier.offset(30.dp, 40.dp).size(300.dp, 100.dp).videoOrientation(orientation).onGloballyPositioned { picture = it })
            }
        }
        val tl = 30 to 40; val tr = 330 to 40; val br = 330 to 140; val bl = 30 to 140
        for ((orientation, want) in listOf(
            VideoOrientation() to listOf(tl, tr, br, bl),
            VideoOrientation(VideoRotation.CLOCKWISE_90) to listOf(tr, br, bl, tl),
            VideoOrientation(VideoRotation.ROTATE_180) to listOf(br, bl, tl, tr),
            VideoOrientation(VideoRotation.COUNTERCLOCKWISE_90) to listOf(bl, tl, tr, br),
            VideoOrientation(mirror = VideoMirror.HORIZONTAL) to listOf(tr, tl, bl, br),
            VideoOrientation(mirror = VideoMirror.VERTICAL) to listOf(bl, br, tr, tl),
            VideoOrientation(VideoRotation.CLOCKWISE_90, VideoMirror.HORIZONTAL) to listOf(tl, bl, br, tr),
            VideoOrientation(VideoRotation.CLOCKWISE_90, VideoMirror.VERTICAL) to listOf(br, tr, tl, bl),
        )) {
            pick(orientation)
            val corners = compose.runMain {
                val p = picture!!
                val (w, h) = p.size.width.toFloat() to p.size.height.toFloat()
                listOf(Offset(0f, 0f), Offset(w, 0f), Offset(w, h), Offset(0f, h))
                    .map { root!!.localPositionOf(p, it) }.map { it.x.roundToInt() to it.y.roundToInt() }
            }
            assertEquals("$orientation", want, corners)
        }
    }

    /** A SurfaceView can't show a turned picture, so one goes on a TextureView, and back once upright. */
    @Test
    fun aTurnedPictureGoesOnATextureViewOnTvAndPhone() {
        val pb = controller()
        compose.setContent {
            Box { PlayerSurface(pb, Modifier.size(320.dp, 180.dp)) }
        }
        assertTrue(output() is SurfaceView)
        pick(VideoOrientation(VideoRotation.CLOCKWISE_90))
        assertTrue(output() is TextureView)
        pick(VideoOrientation(mirror = VideoMirror.HORIZONTAL))
        assertTrue(output() is TextureView)
        pick(VideoOrientation())
        assertTrue(output() is SurfaceView)
    }

    @Test
    fun aTurnedPhonePictureIsCroppedByItsViewRatherThanTheDecoder() {
        val pb = controller()
        compose.setContent { TouchPlayerSurface(pb, Modifier.size(320.dp, 180.dp), VideoScaleMode.CROP_ZOOM) }
        fun resizeMode() = compose.runMain { compose.activity.window.decorView.allViews.filterIsInstance<PlayerView>().single().resizeMode }
        assertTrue(output() is SurfaceView)
        assertEquals(AspectRatioFrameLayout.RESIZE_MODE_FILL, resizeMode())
        assertEquals(C.VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING, pb.videoScaling)
        pick(VideoOrientation(VideoRotation.CLOCKWISE_90))
        assertTrue(output() is TextureView)
        assertEquals(AspectRatioFrameLayout.RESIZE_MODE_ZOOM, resizeMode())
        assertEquals(C.VIDEO_SCALING_MODE_SCALE_TO_FIT, pb.videoScaling)
    }

    /** On a TextureView an MStar TV draws stripes or drops most frames (#1422, #1559): there the picture stays upright. */
    @Test
    @Config(sdk = [23])
    fun anMstarTvKeepsItsDirectSurfaceUpright() {
        val capabilities = MediaCodecInfoBuilder.CodecCapabilitiesBuilder.newBuilder()
            .setMediaFormat(MediaFormat.createVideoFormat(MimeTypes.VIDEO_H264, 1920, 1080))
            .setColorFormats(intArrayOf(CodecCapabilities.COLOR_FormatYUV420Flexible)).build()
        ShadowMediaCodecList.addCodec(MediaCodecInfoBuilder.newBuilder().setName("OMX.MS.AVC.Decoder").setCapabilities(capabilities).build())
        val pb = controller()
        compose.setContent { PlayerSurface(pb, Modifier.size(320.dp, 180.dp)) }
        pick(VideoOrientation(VideoRotation.CLOCKWISE_90))
        val view = output()
        assertTrue(view is SurfaceView)
        compose.runMain { assertEquals(320 to 180, view.width to view.height) }
    }
}
