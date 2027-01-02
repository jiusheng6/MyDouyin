package dev.margbug.mydouyin.tv.ui

import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.phone.SHORT_CAPTION_TAG
import java.io.File
import java.time.LocalDateTime
import java.time.ZoneId
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** After a short video's author come the day it was posted and the region Douyin names (#1467). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ShortPosted1467Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private var author = "作者"
    private var pubTime = ""
    private var ipLabel = ""
    private var publishedAt = 0L
    private var aiNotice = ""

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${r.id}", Mode.DOUYIN, r.id, title = "一条旧新闻", author = author, authorId = "sec",
                        pubTime = pubTime, publishedAt = publishedAt, ipLabel = ipLabel, aiNotice = aiNotice,
                        streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 15,
                    )))
                }
                path == "/api/v1/settings" && req.method == "PUT" -> PhoneTestCore.json(body)
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    /** Opens a card without a date, as 观看历史 gives. */
    private fun open() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val card = MediaCard(Mode.DOUYIN, "d0", "一条旧新闻", author = author, authorId = "sec", aspect = Aspect.VERTICAL, isVertical = true)
        compose.runMain { vm.openCard(card, listOf(card), null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "d0" }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
    }

    private fun inCaption(text: String, substring: Boolean = false) =
        compose.onAllNodes(hasText(text, substring = substring) and hasAnyAncestor(hasTestTag(SHORT_CAPTION_TAG))).fetchSemanticsNodes()

    @Test fun dayAndRegionFollowEvenALongAuthor() {
        author = "一个名字特别特别特别特别特别特别长的作者"
        pubTime = "2024-05-03"
        ipLabel = "广东"
        open()
        val name = inCaption("@$author").single().boundsInRoot
        val posted = inCaption(" · 2024-05-03 · 广东").single().boundsInRoot
        System.getenv("MYDOUYIN_SHOTS")?.let { dir ->
            File(dir, "1467-android.png").outputStream().use { compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        assertTrue("the author $name leaves the date room at $posted", name.right <= posted.left + 1 && posted.width > 0)
    }

    /** #1966: last night's video says so, and the time, as 小红书 does; its day is still over 互动's keys. */
    @Test @Config(qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi") fun aRecentVideoSaysHowLongAgo() {
        val at = LocalDateTime.now().minusDays(1).withHour(22).withMinute(15)
        publishedAt = at.atZone(ZoneId.systemDefault()).toEpochSecond()
        pubTime = at.toLocalDate().toString()
        ipLabel = "浙江"
        open()
        compose.saveUiCapture("1966-yesterday")
        val minutes = (System.currentTimeMillis() / 1000 - publishedAt) / 60
        assertEquals(1, inCaption(if (minutes < 60) " · $minutes 分钟前 · 浙江" else " · 昨天 22:15 · 浙江").size)
    }

    @Test @Config(qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi") fun aVideoOfThreeDaysAgoSaysSo() {
        publishedAt = LocalDateTime.now().minusDays(3).atZone(ZoneId.systemDefault()).toEpochSecond()
        ipLabel = "云南"
        open()
        compose.saveUiCapture("1966-three-days")
        assertEquals(1, inCaption(" · 3 天前 · 云南").size)
    }

    @Test fun theDayStandsAloneWhereNoRegionIsNamed() {
        pubTime = "2024-05-03"
        open()
        assertEquals(1, inCaption(" · 2024-05-03").size)
    }

    /** #1685: 抖音's notice that AI made it is the caption's last line, so it hides with the caption; off until asked for (#1698). */
    @Test fun theAINoticeStandsUnderTheTitleOnceTurnedOn() {
        aiNotice = "作者声明：内容由 AI 生成"
        open()
        assertEquals(0, inCaption(aiNotice).size)
        compose.runMain { vms.last().updateSettings { it.copy(showAINotice = true) } }
        compose.waitForIdle()
        compose.saveUiCapture("1685-android")
        assertTrue(inCaption("一条旧新闻").single().boundsInRoot.bottom <= inCaption(aiNotice).single().boundsInRoot.top)
    }

    /** #1865: the second it was posted and the region are over 互动's keys, and atop 分享和更多 with either rail. */
    @Test fun theExactTimeAndRegionAreInTheRailMenuAndTheSheet() {
        publishedAt = LocalDateTime.of(2024, 5, 3, 8, 9, 7).atZone(ZoneId.systemDefault()).toEpochSecond()
        ipLabel = "广东"
        open()
        val at = compose.onNodeWithText(compose.activity.getString(R.string.dy_posted_at, "2024-05-03 08:09:07"))
        val from = compose.onNodeWithText(compose.activity.getString(R.string.dy_posted_from, "广东"))
        at.assertDoesNotExist()
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        at.assertIsDisplayed()
        from.assertIsDisplayed()
        compose.saveUiCapture("1865-sheet")
        compose.runMain { vms.last().onKey(KeyInput(RemoteKey.BACK)) }
        compose.runMain { vms.last().updateSettings { it.copy(douyinCompactRail = true) } }
        compose.waitForIdle()
        from.assertDoesNotExist()
        compose.onNodeWithContentDescription(compose.activity.getString(R.string.dy_rail_menu_open)).performClick()
        compose.waitForIdle()
        at.assertIsDisplayed()
        from.assertIsDisplayed()
    }

    @Test fun nothingFollowsAnUndatedVideo() {
        open()
        assertEquals(1, inCaption("@作者").size)
        assertEquals(0, inCaption("·", substring = true).size)
    }
}
