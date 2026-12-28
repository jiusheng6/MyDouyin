package dev.margbug.mydouyin.tv.player

import android.app.Application
import android.content.Context
import android.os.Handler
import android.os.Looper
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.util.UnstableApi
import androidx.media3.decoder.DecoderInputBuffer
import androidx.media3.exoplayer.BaseRenderer
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.Renderer
import androidx.media3.exoplayer.RendererCapabilities
import androidx.media3.exoplayer.audio.AudioRendererEventListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import java.time.Duration
import java.util.concurrent.atomic.AtomicInteger
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okhttp3.mockwebserver.SocketPolicy
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowSystemClock

/** A netdisk MKV with PGS subtitles whose source answers 502 part way through (#1640). */
@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = Application::class)
class SubtitleLoadErrors1640Test {
    /** Plays sound at the pace of the clock, as a device does; Robolectric's AudioTrack takes it all at once. */
    private class PacedSound : BaseRenderer(C.TRACK_TYPE_AUDIO) {
        private val sample = DecoderInputBuffer(DecoderInputBuffer.BUFFER_REPLACEMENT_MODE_NORMAL)
        private var playedToUs = Long.MIN_VALUE
        private var ended = false

        override fun getName() = "PacedSound"
        override fun supportsFormat(format: Format) =
            RendererCapabilities.create(if (MimeTypes.isAudio(format.sampleMimeType)) C.FORMAT_HANDLED else C.FORMAT_UNSUPPORTED_TYPE)

        override fun onPositionReset(positionUs: Long, joining: Boolean, sampleStreamIsResetToKeyFrame: Boolean) {
            playedToUs = Long.MIN_VALUE
            ended = false
        }

        override fun render(positionUs: Long, elapsedRealtimeUs: Long) {
            while (!ended && playedToUs <= positionUs) {
                sample.clear()
                when (readSource(formatHolder, sample, 0)) {
                    C.RESULT_BUFFER_READ -> if (sample.isEndOfStream) ended = true else playedToUs = sample.timeUs
                    C.RESULT_NOTHING_READ -> return
                }
            }
        }

        override fun isReady() = isSourceReady
        override fun isEnded() = ended
    }

    /** Plays the file while the source answers its first [badGateways] requests past the cut with 502. */
    private fun play(badGateways: Int, check: (ExoPlayer, PlaybackException?) -> Unit) = MockWebServer().use { server ->
        val file = javaClass.getResourceAsStream("/subtitles-srt-ass-pgs.mkv")!!.readBytes()
        val cut = 36_000 // 8 s in, between the PGS picture at 0 s and the one at 9 s
        val refused = AtomicInteger()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val from = request.getHeader("Range")?.removePrefix("bytes=")?.substringBefore('-')?.toInt() ?: 0
                val rest = MockResponse().setResponseCode(206)
                    .setHeader("Content-Range", "bytes $from-${file.size - 1}/${file.size}")
                    .setBody(Buffer().write(file, from, file.size - from))
                return when {
                    from < cut / 2 -> rest.setBody(Buffer().write(file, from, cut - from))
                        .setHeader("Content-Length", file.size - from).setSocketPolicy(SocketPolicy.DISCONNECT_AT_END)
                    from in cut / 2..cut && refused.getAndIncrement() < badGateways -> MockResponse().setResponseCode(502)
                    else -> rest
                }
            }
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        val renderers = object : TvRenderersFactory(app, false, false) {
            override fun buildAudioRenderers(
                context: Context, extensionRendererMode: Int, mediaCodecSelector: MediaCodecSelector,
                enableDecoderFallback: Boolean, audioSink: AudioSink, eventHandler: Handler,
                eventListener: AudioRendererEventListener, out: ArrayList<Renderer>,
            ) {
                out.add(PacedSound())
            }
        }
        var error: PlaybackException? = null
        val player = ExoPlayer.Builder(app, renderers).build()
        player.addListener(object : Player.Listener {
            override fun onPlayerError(e: PlaybackException) {
                error = e
            }
        })
        player.trackSelectionParameters = player.trackSelectionParameters.buildUpon()
            .setPreferredTextLanguage("zh").build()
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
        player.setMediaSource(buildMediaSource(core, PlaySession("s", Mode.TVBOX, "pan", streamUrl = server.url("/movie.mkv").toString())))
        player.prepare()
        player.play()
        val deadline = System.nanoTime() + 30_000_000_000
        var pgs = false
        while (player.playbackState != Player.STATE_ENDED && error == null && System.nanoTime() < deadline) {
            if (!pgs) {
                player.currentTracks.groups.firstOrNull { it.type == C.TRACK_TYPE_TEXT && it.getTrackFormat(0).codecs == MimeTypes.APPLICATION_PGS }?.let {
                    player.trackSelectionParameters = player.trackSelectionParameters.buildUpon()
                        .setOverrideForType(TrackSelectionOverride(it.mediaTrackGroup, 0)).build()
                    pgs = true
                }
            }
            ShadowSystemClock.advanceBy(Duration.ofMillis(10))
            shadowOf(Looper.getMainLooper()).idle()
            Thread.sleep(2)
        }
        try {
            assertTrue("the PGS track was never picked", pgs)
            assertTrue("the source never went down", refused.get() >= 3)
            check(player, error)
        } finally {
            player.release()
        }
    }

    @Test
    fun aSourceDownForSecondsDoesNotStopAVideoThatStillHasBuffer() = play(badGateways = 3) { player, error ->
        assertNull(error)
        assertEquals(Player.STATE_ENDED, player.playbackState)
    }

    @Test
    fun aSourceThatStaysDownIsReportedOnceTheBufferRanOut() = play(badGateways = Int.MAX_VALUE) { player, error ->
        assertNotNull(error)
        assertEquals(PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS, error!!.errorCode)
        assertTrue("stopped at ${player.currentPosition} ms", player.currentPosition > 7_000)
    }
}
