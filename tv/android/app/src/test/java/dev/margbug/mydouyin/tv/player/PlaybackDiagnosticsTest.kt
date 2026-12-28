package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.CoreRuntime
import dev.margbug.mydouyin.tv.core.NativeCrash
import dev.margbug.mydouyin.tv.core.shouldBlockHiddenLiveMedia
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class PlaybackDiagnosticsTest {

    /** #864: the refused live comment's log line was gone from 诊断信息 once the core logged a few more lines. */
    @Test
    fun aRefusedCommentStaysInTheReportBehindLaterCoreLogs() = runBlocking {
        val context = RuntimeEnvironment.getApplication()
        val later = (1..20).map { "2026/12/17 12:00:%02d dy: feed page loaded".format(it) }
        CoreRuntime.dataDir(context).resolve(NativeCrash.STDERR_LOG).writeText(
            (listOf("2026/12/17 11:59:59 dy: live comment unconfirmed: room/chat HTTP 403") + later).joinToString("\n"),
        )

        val summary = PlaybackDiagnostics { null }.nativeSummary(context)

        assertTrue(summary, "dy: live comment unconfirmed: room/chat HTTP 403" in summary)
        assertTrue(summary, "12:00:20 dy: feed page loaded" in summary)
    }

    /** #864: comment, QR, and companion routing errors appear under 最近错误与恢复 and never leak secrets. */
    @Test
    fun reportIncludesCoreAndClientErrorsInRecentErrorsSectionAndRedactsSecrets() {
        val context = RuntimeEnvironment.getApplication()
        val diag = PlaybackDiagnostics { null }
        val report = diag.report(
            context,
            extraEvents = listOf(
                "12-21 10:00:01  live_comment [502] page_timeout: state=interactive bdms=undefined",
                "12-21 10:00:05  video_comment [403] need_verify: 抖音要求先完成身份验证 sessionid=secret123 https://www.douyin.com/secret",
                "12-21 10:00:10  qr_fetch [200] failed: douyin: 网页登录页未显示二维码",
                "12-21 10:00:12  companion_route [503] companion_offline: 电脑伴侣离线",
            ),
        )

        val section = report.substringAfter("最近错误与恢复")
        assertFalse(section, "暂无" in section)
        assertTrue(section, "live_comment [502] page_timeout" in section)
        assertTrue(section, "video_comment [403] need_verify" in section)
        assertTrue(section, "qr_fetch [200] failed" in section)
        assertTrue(section, "companion_route [503] companion_offline" in section)
        assertFalse(section, "secret123" in section)
        assertFalse(section, "https://www.douyin.com" in section)
    }

    /** #864: hidden live.douyin.com signing page blocks live stream downloads while allowing chat/SDK requests. */
    @Test
    fun hiddenLiveMediaBlockerFiltersStreamsAndPreservesApiCalls() {
        val livePage = "https://live.douyin.com/123456"
        assertTrue(shouldBlockHiddenLiveMedia(livePage, "https://pull-flv-f26.douyincdn.com/stage/stream.flv"))
        assertTrue(shouldBlockHiddenLiveMedia(livePage, "https://cdn.example.com/live/index.m3u8"))
        assertFalse(shouldBlockHiddenLiveMedia(livePage, "https://live.douyin.com/webcast/room/chat/?room_id=1"))
        assertFalse(shouldBlockHiddenLiveMedia(livePage, "https://lf-c-flwb.bytetos.com/obj/bdms.js"))
        assertFalse(shouldBlockHiddenLiveMedia("https://www.douyin.com/user/self", "https://pull-flv.douyincdn.com/stream.flv"))
    }
}
