package dev.margbug.mydouyin.tv.ui.phone

import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.VideoSize
import coil3.ImageLoader
import coil3.decode.BitmapFactoryDecoder
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.RouteOption
import dev.margbug.mydouyin.tv.player.LIVE_INFO_UNKNOWN
import dev.margbug.mydouyin.tv.player.LiveRateMeter
import dev.margbug.mydouyin.tv.player.LiveRates
import dev.margbug.mydouyin.tv.player.LiveSample
import dev.margbug.mydouyin.tv.player.LiveStreamState
import dev.margbug.mydouyin.tv.player.LongPlayerScreen
import dev.margbug.mydouyin.tv.player.liveInfoGroups
import dev.margbug.mydouyin.tv.player.sessionShareUrl
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalFillsScreen
import dev.margbug.mydouyin.tv.ui.LocalImageLoader
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.renderedPixel
import dev.margbug.mydouyin.tv.ui.saveUiCapture
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import java.io.ByteArrayOutputStream
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** A B站 room in MyLive: its host, 分享's address and 直播信息 (#1944). */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [35], qualifiers = "w412dp-h892dp-port-xhdpi")
class PhoneLiveInfo1944Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel

    private fun face(): ByteArray {
        val bitmap = Bitmap.createBitmap(96, 96, Bitmap.Config.ARGB_8888)
        Canvas(bitmap).drawColor(0xFFE8A0B8.toInt())
        return ByteArrayOutputStream().also { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
    }

    @Before fun setUp() {
        val face = face()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                val reply = MockResponse().addHeader("Connection", "close")
                return when (path) {
                    "/face.png" -> reply.addHeader("Content-Type", "image/png").setBody(Buffer().write(face))
                    "/api/v1/settings" -> reply.setBody(request.body.readUtf8())
                    else -> reply.setBody("{}")
                }
            }
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        compose.awaitMain { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.updateSettings { it.copy(danmakuEnabled = false) }
    }

    @After fun tearDown() {
        vm.playback.close()
        server.shutdown()
    }

    private fun session(id: String = "bilibili:21678026", source: Mode = Mode.LIVE) = PlaySession(
        "s-$id", source, id, title = "舰长有日历啦！~", author = "兔牙Sinar酱", authorId = "376057527",
        authorAvatar = server.url("/face.png").toString(), subtitle = "舞见", streamUrl = "", streamType = "hls", isLive = true,
        webUrl = "https://live.bilibili.com/21678026", streamHost = "cn-jsyz-ct-03-90.bilivideo.com", streamProtocol = "flv",
        qualities = listOf(QualityOption("10000", "原画", active = true)),
        routes = listOf(RouteOption("line-1", "1 · FLV AVC", active = true), RouteOption("line-2", "2 · HLS-fMP4 HEVC")),
        danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.LIVE), actions = PlayActions(canFollow = true),
    )

    private fun open(s: PlaySession) {
        vm.intent(UiIntent.PlayLong(live = true))
        vm.playback.applyOpenedState(s, PlayRequest(s.source, s.id))
        vm.playback.onVideoSize(VideoSize(1920, 1080))
        // The app's own loader decodes with ImageDecoder, which Robolectric has not.
        val http = checkNotNull(vm.client).http
        val loader = ImageLoader.Builder(compose.activity).components {
            add(OkHttpNetworkFetcherFactory(callFactory = { http }))
            add(BitmapFactoryDecoder.Factory())
        }.build()
        val fillsScreen = mutableStateOf(false)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalFillsScreen provides fillsScreen, LocalImageLoader provides loader) {
                MyDouyinTvTheme(Color(0xFF10B981)) {
                    (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
                }
            }
        }
        compose.waitForIdle()
    }

    @Test fun headerNamesTheHostAndOpensItsBiliPage() {
        open(session())
        compose.onNodeWithText("兔牙Sinar酱").assertIsDisplayed()
        compose.onNodeWithText("21678026").assertIsDisplayed()
        compose.onNodeWithText("● 直播中 · 舞见").assertIsDisplayed()
        val avatar = { compose.onNodeWithContentDescription("UP主主页 兔牙Sinar酱").renderedPixel(46, 34) }
        compose.awaitMain { avatar().let { it.red > 0.85f && it.green in 0.55f..0.7f } }
        compose.saveUiCapture("1944-live-overview")
        compose.onNodeWithContentDescription("UP主主页 兔牙Sinar酱").performClick()
        compose.waitForIdle()
        val ui = checkNotNull(vm.creator)
        assertEquals(Mode.BILI to "376057527", ui.source to ui.authorId)
        assertNull("following the room is not following the account", ui.followedOverride)
    }

    @Test fun aHostWithoutAPageHereIsNotAButton() {
        open(session("huya:660000"))
        compose.onNodeWithText("660000").assertIsDisplayed()
        compose.onNodeWithContentDescription("UP主主页 兔牙Sinar酱").assertDoesNotExist()
    }

    @Test fun shareCopiesTheRoomsAddressAlone() {
        assertEquals("https://live.bilibili.com/21678026", sessionShareUrl(session("live:21678026", Mode.BILI).copy(webUrl = "")))
        open(session())
        compose.onNodeWithText("分享").performClick()
        compose.waitForIdle()
        val chooser = shadowOf(RuntimeEnvironment.getApplication()).nextStartedActivity
            ?: shadowOf(compose.activity).nextStartedActivity
        @Suppress("DEPRECATION") val send = checkNotNull(chooser.getParcelableExtra<Intent>(Intent.EXTRA_INTENT))
        assertEquals("https://live.bilibili.com/21678026", send.getStringExtra(Intent.EXTRA_TEXT))
        assertEquals("舰长有日历啦！~", send.getStringExtra(Intent.EXTRA_SUBJECT))
    }

    @Test fun moreSheetOpensLiveInfo() {
        open(session())
        compose.onNodeWithContentDescription("更多").performClick()
        compose.waitForIdle()
        compose.saveUiCapture("1944-more-sheet")
        compose.onNodeWithText("直播信息").performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LIVE_INFO_TAG).assertExists()
        compose.saveUiCapture("1944-live-info-sheet")
        compose.onNodeWithText("cn-jsyz-ct-03-90.bilivideo.com").assertExists()
        compose.onNodeWithText("HTTP-FLV").assertExists()
        compose.onAllNodesWithText("-1", substring = true).assertCountEquals(0)
    }

    private val playing = LiveStreamState(
        video = Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H265).setCodecs("hvc1.1.6.L120").setWidth(1920).setHeight(1080).build(),
        audio = Format.Builder().setSampleMimeType(MimeTypes.AUDIO_AAC).setCodecs("mp4a.40.2").setChannelCount(2).setSampleRate(44_100).setAverageBitrate(192_000).build(),
        width = 1920, height = 1080, surfaceWidth = 1236, surfaceHeight = 695, videoDecoder = "c2.qti.hevc.decoder",
        bufferedMs = 6_184, liveOffsetMs = 4_300, rendered = 1_329, dropped = 3,
    )

    @Test fun infoRowsReadAsAPlayerShowsThem() {
        val s = session()
        val groups = liveInfoGroups(s, playing, LiveRates(downloadBytesPerSec = 458_342, streamBitsPerSec = 3_738_000, fps = 29.97f))
        val rows = groups.flatMap { it.rows }.toMap()
        assertEquals("1920 × 1080", rows["分辨率"])
        assertEquals("30 FPS", rows["帧率"])
        assertEquals("H.265 / HEVC (hvc1.1.6.L120)", rows["视频编码"])
        assertEquals("3 / 已渲染 1329", rows["丢帧"])
        assertEquals("AAC (mp4a.40.2)", rows["音频编码"])
        assertEquals("立体声" to "44.1 kHz", rows["声道"] to rows["采样率"])
        assertEquals("192 kbps", rows["音频码率"])
        assertEquals("3.74 Mbps" to "447.6 KB/s", rows["实时码率"] to rows["下载速度"])
        assertEquals("6.2 秒" to "4.3 秒", rows["缓冲时长"] to rows["直播延迟"])
        assertEquals("原画" to "1 · FLV AVC", rows["清晰度"] to rows["播放线路"])
        compose.setContent { MyDouyinTvTheme(Color(0xFF10B981)) { LiveInfoRows(groups) } }
        compose.saveUiCapture("1944-live-info-rows") { compose.onNodeWithTag(LIVE_INFO_TAG) }
    }

    @Test fun whatTheStreamDoesNotSayIsADashOrNoRow() {
        val bare = PlaySession("s", Mode.LIVE, "pandatv:abc", streamUrl = "", isLive = true)
        // Media3's own "unset" values: -1, and the lowest Long for a time.
        val rows = liveInfoGroups(bare, LiveStreamState(video = Format.Builder().build(), audio = Format.Builder().build(), surfaceWidth = -1, surfaceHeight = -1), LiveRates())
            .flatMap { it.rows }
        for (label in listOf("分辨率", "帧率", "视频编码", "音频编码", "声道", "采样率", "实时码率", "下载速度")) {
            assertEquals(label, LIVE_INFO_UNKNOWN, rows.toMap()[label])
        }
        assertTrue(rows.none { (label, _) -> label in listOf("CDN 节点", "播放线路", "清晰度", "流协议", "直播延迟", "播放器尺寸", "解码器", "丢帧", "音频码率") })
        assertTrue(rows.none { (_, value) -> value.contains("-1") || value.contains("null") || value.isBlank() })
    }

    @Test fun aStationsStreamHasNoPictureToTellOf() {
        val groups = liveInfoGroups(session(), playing.copy(video = null, width = 0, height = 0), LiveRates())
        assertEquals(listOf("声音", "网络", "线路"), groups.map { it.title })
    }

    @Test fun ratesComeFromBytesVideoSecondsAndFrames() {
        val meter = LiveRateMeter()
        assertEquals(LiveRates(), meter.add(LiveSample(0, 0, 0, playing = true, rendered = 0, dropped = 0)))
        // It fills a 5 s buffer while it plays 5 s: 5 MB over ten seconds of video.
        val rates = meter.add(LiveSample(5_000, 5_000_000, 5_000, playing = true, rendered = 148, dropped = 2))
        assertEquals(LiveRates(1_000_000, 4_000_000, 30f), rates)
        // Stalled, the frames and the video's seconds say nothing of the stream; the download still does.
        assertEquals(LiveRates(downloadBytesPerSec = 833_333), meter.add(LiveSample(6_000, 5_000_000, 4_000, playing = false, rendered = 148, dropped = 2)))
        // A new decoder starts over rather than count backwards.
        assertEquals(LiveRates(), meter.add(LiveSample(7_000, 5_100_000, 4_000, playing = true, rendered = 1, dropped = 0)))
    }
}
