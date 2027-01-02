package dev.margbug.mydouyin.tv.player

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.runMain
import dev.margbug.mydouyin.tv.ui.saveUiCapture
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.util.ReflectionHelpers

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class TvMediaInfo2025Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test fun incompleteTracksShowOnlyRecognizedDetails() {
        assertEquals("", tvMediaInfo(null, null))
        val unknown = Format.Builder().setSampleMimeType("audio/unknown").build()
        val video = Format.Builder().setCodecs("av01.0.08M.08").setWidth(3840).setHeight(2160).build()
        assertEquals("3840×2160 · AV1", tvMediaInfo(video, unknown))
        for ((mime, label) in listOf(MimeTypes.AUDIO_AAC to "AAC", MimeTypes.AUDIO_MPEG to "MP3",
            MimeTypes.AUDIO_DTS to "DTS", MimeTypes.AUDIO_AC3 to "AC-3")) {
            assertEquals(label, tvMediaInfo(null, Format.Builder().setSampleMimeType(mime).build()))
        }
    }

    @Test fun pausedPlayerShowsTheCurrentTracksAndDropsStaleAudio() {
        val core = PhoneTestCore(compose)
        core.start()
        val vm = core.readyVm(Mode.DONGPIAN)
        val pb = vm.playback
        try {
            val session = PlaySession("film", Mode.DONGPIAN, "1", title = "山海之间", subtitle = "第 1 集", durationSec = 2700,
                streamUrl = core.server.url("/film.mp4").toString())
            compose.runMain {
                vm.intent(UiIntent.PlayLong(live = false))
                pb.open(session, PlayRequest(session.source, session.id))
                val player = checkNotNull(pb.player)
                player.pause()
                player.stop()
                ReflectionHelpers.setField(player, "videoFormat", Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H265)
                    .setCodecs("hvc1.1.6.L120").setWidth(1920).setHeight(960).build())
                ReflectionHelpers.setField(player, "audioFormat", Format.Builder().setSampleMimeType(MimeTypes.AUDIO_E_AC3).build())
            }
            compose.setContent {
                CompositionLocalProvider(LocalIsTv provides true) {
                    MyDouyinTvTheme(Color(0xFF10B981)) { LongPlayerScreen(vm, vm.remote as RemoteState.LongPlayer) }
                }
            }
            compose.onNodeWithText("1920×960 · HEVC · E-AC-3").assertIsDisplayed()
            compose.saveUiCapture("tv-paused-2025")
            compose.runMain {
                val player = checkNotNull(pb.player)
                ReflectionHelpers.setField(player, "audioFormat", null)
                ReflectionHelpers.setField(player, "videoFormat", Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).build())
            }
            compose.mainClock.advanceTimeBy(1000)
            compose.onNodeWithText("H.264").assertIsDisplayed()
            compose.onNodeWithText("E-AC-3", substring = true).assertDoesNotExist()
        } finally {
            compose.runMain { pb.close() }
            core.stop()
        }
    }
}
