package dev.margbug.mydouyin.tv.ui

import android.app.Application
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.shortPostedText
import java.time.LocalDateTime
import java.time.ZoneId
import java.util.TimeZone
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** #1966: a short video's date as 小红书 puts it, by the calendar of the phone. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN", application = Application::class)
class ShortPostedAgo1966Test {
    private val zone = TimeZone.getDefault()

    @Before fun setUp() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Shanghai"))
    @After fun tearDown() = TimeZone.setDefault(zone)

    private fun sec(at: String) = LocalDateTime.parse(at).atZone(ZoneId.of("Asia/Shanghai")).toEpochSecond()

    private fun posted(at: String, now: String, region: String = "") = shortPostedText(
        PlaySession("s", Mode.DOUYIN, "1", publishedAt = sec(at), pubTime = at.take(10), ipLabel = region, streamUrl = ""),
        RuntimeEnvironment.getApplication().resources, sec(now) * 1000,
    )

    @Test fun theDateIsSaidAsHowLongAgoForFiveDays() {
        for ((at, now, want) in listOf(
            Triple("2026-07-10T12:00:00", "2026-07-10T12:00:59", "刚刚"),
            Triple("2026-07-10T12:00:00", "2026-07-10T12:01:00", "1 分钟前"),
            Triple("2026-07-10T12:00:00", "2026-07-10T12:59:59", "59 分钟前"),
            Triple("2026-07-10T12:00:00", "2026-07-10T13:00:00", "1 小时前"),
            Triple("2026-07-10T00:00:00", "2026-07-10T23:59:59", "23 小时前"),
            // Past midnight: minutes while it is under an hour, then the clock
            Triple("2026-07-09T23:50:00", "2026-07-10T00:10:00", "20 分钟前"),
            Triple("2026-07-09T23:50:00", "2026-07-10T00:50:00", "昨天 23:50"),
            Triple("2026-07-09T00:00:00", "2026-07-10T23:59:59", "昨天 00:00"),
            Triple("2026-07-08T23:59:59", "2026-07-10T00:00:00", "2 天前"),
            Triple("2026-07-05T00:00:00", "2026-07-10T23:59:59", "5 天前"),
            Triple("2026-07-04T23:59:59", "2026-07-10T00:00:00", "07-04"),
            Triple("2026-01-01T00:00:00", "2026-12-31T23:59:59", "01-01"),
            // The new year: the issue's own day
            Triple("2026-12-31T19:42:00", "2027-01-01T03:11:00", "昨天 19:42"),
            Triple("2026-12-29T08:00:00", "2027-01-01T03:07:00", "3 天前"),
            Triple("2026-12-26T08:00:00", "2027-01-01T03:07:00", "2026-12-26"),
            // A phone whose clock is behind
            Triple("2026-07-10T12:05:00", "2026-07-10T12:00:00", "刚刚"),
            Triple("2026-07-12T12:00:00", "2026-07-10T12:00:00", "07-12"),
        )) assertEquals("$at seen at $now", want, posted(at, now))
    }

    @Test fun theRegionFollowsTheDate() = assertEquals("昨天 22:15 · 浙江", posted("2026-07-09T22:15:00", "2026-07-10T09:00:00", "浙江"))

    @Test @Config(qualifiers = "en") fun englishSaysItInEnglish() = assertEquals("Yesterday 22:15", posted("2026-07-09T22:15:00", "2026-07-10T09:00:00"))

    /** A plugin's words for it, as 小红书's own, stay as they come. */
    @Test fun aSiteThatGivesNoTimeKeepsItsWords() = assertEquals(
        "3 天前 · 云南",
        shortPostedText(PlaySession("s", Mode.of("xhs"), "1", pubTime = "3 天前", ipLabel = "云南", streamUrl = ""), RuntimeEnvironment.getApplication().resources),
    )
}
