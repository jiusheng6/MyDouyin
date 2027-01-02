package dev.margbug.mydouyin.tv.player

import android.app.Application
import android.os.Looper
import androidx.annotation.OptIn
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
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
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowSystemClock

/**
 * #1959: the core cuts a live room into fragments under a second, so its playlist's target is 1 s, and Media3 took
 * 3.5 s without a new one for a broken stream. A pause of the room's network is buffering, not an error.
 */
@OptIn(UnstableApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = Application::class)
class LivePlaylistPause1959Test {
    @Test
    fun aRoomWhoseStreamPausesForSecondsBuffersAndPlaysOn() = MockWebServer().use { server ->
        val segment = javaClass.getResourceAsStream("/mp2-48k-256k.ts")!!.readBytes()
        val last = AtomicInteger(2)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (!request.path!!.endsWith(".m3u8")) return MockResponse().setBody(Buffer().write(segment))
                return MockResponse().setBody(
                    buildString {
                        append("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n")
                        for (i in 0..last.get()) append("#EXT-X-DISCONTINUITY\n#EXTINF:0.400,\n$i.ts\n")
                    },
                )
            }
        }
        server.start()
        var error: PlaybackException? = null
        val player = RuntimeEnvironment.getApplication().let { ExoPlayer.Builder(it, SubtitleLoadErrors1640Test.pacedSoundRenderers(it)).build() }
        player.addListener(object : Player.Listener {
            override fun onPlayerError(e: PlaybackException) {
                error = e
            }
        })
        fun run(ms: Int, until: () -> Boolean = { false }) {
            repeat(ms / 10) {
                if (until()) return
                ShadowSystemClock.advanceBy(Duration.ofMillis(10))
                shadowOf(Looper.getMainLooper()).idle()
                Thread.sleep(2)
            }
        }
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
        val room = PlaySession("s", Mode.DOUYIN, "live:1", isLive = true, streamUrl = server.url("/stream.m3u8").toString(), streamType = "hls")
        player.setMediaSource(buildMediaSource(core, room))
        player.prepare()
        player.play()
        try {
            run(20_000) { player.playbackState == Player.STATE_READY || error != null }
            assertNull(error)
            run(8_000) { error != null }
            assertNull("8 s without a fragment: ${error?.cause}", error)
            assertEquals("the buffer never ran out", Player.STATE_BUFFERING, player.playbackState)
            last.set(8)
            run(4_000) { player.playbackState == Player.STATE_READY || error != null }
            assertNull(error)
            assertEquals(Player.STATE_READY, player.playbackState)
        } finally {
            player.release()
        }
    }
}
