package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelectable
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** 分享和更多 of a live room in the short feed: one quality is lit, and 超清 can be picked from 原画 (#1959). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveQualityMenu1959Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private var vm: AppViewModel? = null

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    plays += r
                    val lit = r.quality.ifEmpty { "原画" }
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${plays.size}", Mode.DOUYIN, r.id, title = "酒吧跨年", author = "工体夜楠", authorId = "sec", isLive = true,
                        streamUrl = core.server.url("/live.m3u8").toString(), streamType = "hls",
                        qualities = listOf("原画", "超清", "标清").map { QualityOption(it, it, it == lit) },
                    )))
                }
                path.endsWith(".m3u8") -> PhoneTestCore.json("#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nsegment-that-is-slow.ts\n")
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vm?.playback?.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun chip(name: String) = compose.onNode(hasText(name) and isSelectable())

    @Test fun oneQualityIsLitAndAnotherCanBePicked() {
        val vm = core.readyVm(Mode.DOUYIN).also { this.vm = it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val card = MediaCard(Mode.DOUYIN, "live:1", "酒吧跨年", author = "工体夜楠", authorId = "sec", isLive = true)
        compose.runMain { vm.openCard(card, listOf(card, MediaCard(Mode.DOUYIN, "d1", "抖音短片")), "douyin/recommend") }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "live:1" }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        chip("原画").performScrollTo().assertIsSelected()
        chip("超清").assertIsNotSelected()
        compose.saveUiCapture("1959-before-pick")
        chip("超清").performClick()
        core.await { plays.last().quality == "超清" && vm.playback.session?.qualities?.any { it.id == "超清" && it.active } == true }
        compose.idleMain()
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        chip("超清").performScrollTo().assertIsSelected()
        chip("原画").assertIsNotSelected()
        compose.saveUiCapture("1959-after-pick")
        assertEquals("live:1", plays.last().id)
    }
}
