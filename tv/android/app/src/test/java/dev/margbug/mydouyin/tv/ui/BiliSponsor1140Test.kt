package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.core.view.drawToBitmap
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SkipSegment
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.player.SponsorCategory
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.PhoneAccountsProxyPage
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper
import kotlin.math.abs

/**
 * #1140: B站空降助手 on Android. Core fills a B站 session's skipSegments from the server the settings name;
 * with the switch on the player skips them, offers 撤销 (OK on a TV) and colors them on the bar, as YouTube's does.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class BiliSponsor1140Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    /** What the core holds, as the real one keeps it in settings.json. */
    @Volatile private var saved = TvSettings()

    @Before fun setUp() {
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/settings" -> {
                    if (req.method == "PUT") saved = CoreJson.decodeFromString(TvSettings.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(TvSettings.serializer(), saved))
                }
                else -> if (req.requestUrl!!.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
        core.start()
        vm = core.readyVm(Mode.BILI)
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private val segments = listOf(
        SkipSegment("a", "intro", "skip", 0.0, 30.0),
        SkipSegment("b", "sponsor", "skip", 60.0, 90.0),
        SkipSegment("c", "selfpromo", "skip", 120.0, 150.0),
    )

    private fun setBiliSponsor(on: Boolean) {
        compose.runMain { vm.updateSettings { it.copy(biliSponsor = on, biliSponsorServer = "https://bsb.example.com") } }
        core.await { saved.biliSponsor == on && vm.settings.biliSponsor == on }
        compose.idleMain()
    }

    private fun playBili() {
        val s = PlaySession(
            "s-bv", Mode.BILI, "BV1xx411c7mD", title = "UP 主的视频", durationSec = 600,
            streamUrl = core.server.url("/bv.mp4").toString(), skipSegments = segments,
        )
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(s, PlayRequest(Mode.BILI, s.id), startAtSec = 0)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        compose.idleMain()
    }

    /** How many pixels inside [this] node are within a small distance of [color]. */
    private fun SemanticsNodeInteraction.pixelsLike(color: Color): Int {
        val node = fetchSemanticsNode()
        val bitmap = (node.root as ViewRootForTest).view.drawToBitmap()
        val b = node.boundsInRoot
        var n = 0
        for (y in b.top.toInt().coerceAtLeast(0) until b.bottom.toInt().coerceAtMost(bitmap.height)) {
            for (x in b.left.toInt().coerceAtLeast(0) until b.right.toInt().coerceAtMost(bitmap.width)) {
                val p = Color(bitmap.getPixel(x, y))
                if (abs(p.red - color.red) < 0.06f && abs(p.green - color.green) < 0.06f && abs(p.blue - color.blue) < 0.06f) n++
            }
        }
        return n
    }

    @Test fun tvSkipsBiliSponsorsWithItsOwnSwitchColorsTheBarAndOkTakesASkipBack() {
        playBili()
        val pb = vm.playback
        val green = SponsorCategory.SPONSOR.color
        val bar = compose.onRoot()
        assertNull("off, nothing skips", compose.runMain { pb.sponsorTick(65_000) })
        compose.runMain { vm.setYouTubeSponsorBlock(true) }
        assertNull("YouTube's switch is YouTube's", compose.runMain { pb.sponsorTick(65_000) })
        assertEquals("off, the bar is plain", 0, bar.pixelsLike(green))

        setBiliSponsor(true)
        assertTrue("the sponsor's stretch is green on the bar", bar.pixelsLike(green) > 20)
        assertEquals("playing into the sponsor jumps past it", 90_000L, compose.runMain { pb.sponsorTick(61_000) })
        compose.onNodeWithText("已跳过「赞助广告」· 按 OK 撤销").assertIsDisplayed()
        val pausesBefore = (vm.remote as RemoteState.LongPlayer).pendingOk
        assertTrue(compose.runMain { vm.onKey(KeyInput(RemoteKey.OK)) })
        assertTrue(compose.runMain { vm.onKey(KeyInput(RemoteKey.OK, KeyPhase.UP)) })
        compose.idleMain()
        assertNull(pb.sponsorSkip)
        assertEquals("OK went to 撤销, not to pausing", pausesBefore, (vm.remote as RemoteState.LongPlayer).pendingOk)
        assertNull("taken back, it plays through", compose.runMain { pb.sponsorTick(62_000) })
        assertNull("自我推广 is only colored", compose.runMain { pb.sponsorTick(125_000) })

        setBiliSponsor(false)
        assertNull("off again, the intro plays", compose.runMain { pb.sponsorTick(2_000) })
    }

    @Test fun tvSettingsTurnItOnAndSaveTheServer() {
        vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { SettingsPane(vm) } }
        val list = compose.onNode(hasScrollToIndexAction() and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange))
        list.performScrollToNode(hasText("B 站空降助手"))
        compose.onNodeWithText("B 站空降助手").performClick()
        core.await { saved.biliSponsor }
        list.performScrollToNode(hasText("开 · 请先填写服务器", substring = true))
        list.performScrollToNode(hasSetTextAction())
        val field = compose.onNode(hasSetTextAction())
        field.performTextInput("https://bsb.example.com")
        field.performImeAction()
        core.await { saved.biliSponsorServer == "https://bsb.example.com" }
        list.performScrollToNode(hasText("开 · 跳过广告、片头与片尾", substring = true))
    }

    @Config(qualifiers = "w390dp-h844dp-port-xhdpi")
    @Test fun phoneSettingsTurnItOnAndSaveTheServer() {
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { PhoneAccountsProxyPage(vm, {}, {}) } }
        val list = compose.onNode(hasScrollToIndexAction())
        list.performScrollToNode(hasText("B 站空降助手"))
        compose.onNodeWithText("B 站空降助手").performClick()
        core.await { saved.biliSponsor }
        list.performScrollToNode(hasText("https://"))
        val title = compose.onNodeWithText("空降助手服务器").fetchSemanticsNode().boundsInRoot.bottom
        val fields = compose.onAllNodes(hasSetTextAction())
        val below = (0 until fields.fetchSemanticsNodes().size).first { fields[it].fetchSemanticsNode().boundsInRoot.top >= title }
        fields[below].performTextInput("https://bsb.example.com/api")
        fields[below].performImeAction()
        core.await { saved.biliSponsorServer == "https://bsb.example.com/api" }
    }
}
