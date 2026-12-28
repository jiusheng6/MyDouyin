package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.player.playbackOptionsText
import java.util.concurrent.CopyOnWriteArrayList
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * #1273: Android Hongguo quality selection supports 「智能」, persists the user's pick into
 * [TvSettings.hongguoResolution] ("智能" -> 0, manual -> 1080/720/540/480/360), displays the
 * active actual resolution ("智能 · 1080P") when 「智能」 is selected, and keeps decoder
 * step-down resolution detection working cleanly.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoSmartQuality1273Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private val savedSettings = CopyOnWriteArrayList<TvSettings>()
    @Volatile private var coreSettings = TvSettings()
    private val drama = MediaCard(Mode.HONGGUO, "1273", "智能画质测试剧", isVertical = true, totalEpisodes = 2)

    @Before fun start() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json(
                    """{"channels":[{"id":"recommend","title":"刷剧","kind":"short_feed"}]}"""
                )
                "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(FeedPage(items = listOf(drama)))
                )
                "/api/v1/settings" -> when (req.method) {
                    "GET" -> PhoneTestCore.json(CoreJson.encodeToString(coreSettings))
                    "PUT" -> {
                        val updated = CoreJson.decodeFromString<TvSettings>(body)
                        coreSettings = updated
                        savedSettings += updated
                        PhoneTestCore.json(body)
                    }
                    else -> null
                }
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString<PlayRequest>(body)
                    val isSmart = when (r.quality) {
                        "", "智能", "auto" -> r.quality.isNotEmpty() || coreSettings.hongguoResolution == 0
                        else -> false
                    }
                    val activeDef = if (isSmart) "1080p" else r.quality.ifEmpty { "${coreSettings.hongguoResolution}p" }
                    val smartLabel = if (isSmart) "智能 · 1080P" else "智能"
                    val qualities = listOf(
                        QualityOption("智能", smartLabel, active = isSmart),
                        QualityOption("1080p", "1080p", active = !isSmart && activeDef == "1080p"),
                        QualityOption("720p", "720p", active = !isSmart && activeDef == "720p"),
                        QualityOption("540p", "540p", active = !isSmart && activeDef == "540p"),
                    )
                    val session = PlaySession(
                        sessionId = "s-hg-${r.episodeIndex}-${r.quality.ifEmpty { "default" }}",
                        source = r.source,
                        id = r.id,
                        title = drama.title,
                        streamUrl = core.server.url("/video.mp4").toString(),
                        isVertical = true,
                        episodes = List(2) { Episode(index = it, id = "ep$it", title = "第${it + 1}集") },
                        currentEpisodeIndex = r.episodeIndex,
                        qualities = qualities,
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(session))
                }
                "/video.mp4" -> PhoneTestCore.json("", 404)
                else -> null
            }
        }
    }

    @After fun stop() {
        compose.runMain { vms.forEach { it.playback.close() } }
        core.stop()
    }

    @Test fun hongguoResolutionMappingAndDecoderStepDown() {
        assertEquals(0, hongguoResolutionForQuality("智能"))
        assertEquals(0, hongguoResolutionForQuality(""))
        assertEquals(0, hongguoResolutionForQuality("auto"))
        assertEquals(1080, hongguoResolutionForQuality("1080p"))
        assertEquals(720, hongguoResolutionForQuality("720P"))
        assertEquals(540, hongguoResolutionForQuality("540p"))
        assertEquals(480, hongguoResolutionForQuality("480p"))
        assertEquals(360, hongguoResolutionForQuality("360p"))
        assertNull(hongguoResolutionForQuality("unknown"))

        // When 智能 · 1080P is active, lowerResolutionQuality reads 1080 and steps down to 720p.
        val qs = listOf(
            QualityOption("智能", "智能 · 1080P", active = true),
            QualityOption("1080p", "1080p", active = false),
            QualityOption("720p", "720p", active = false),
            QualityOption("540p", "540p", active = false),
        )
        assertEquals("720p", lowerResolutionQuality(qs)?.id)

        // TV playback options text displays "画质 智能 · 1080P".
        val tvSession = PlaySession(
            sessionId = "s", source = Mode.HONGGUO, id = "1273", streamUrl = "", qualities = qs
        )
        assertEquals("画质 智能 · 1080P · 倍速 1.0×", playbackOptionsText(tvSession, 1.0f))
    }

    @Test fun hongguoPhoneSwitchesBetweenSmartAndManualAndPersistsPreference() {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == drama.id }

        // Initially 智能 is active and displays actual resolution "智能 · 1080P".
        compose.onNodeWithContentDescription("播放设置").performClick()
        compose.onNodeWithText("智能 · 1080P").assertIsDisplayed()

        // Pick manual 720p -> persists hongguoResolution=720 and shows "720p" active with plain "智能".
        compose.onNodeWithText("720p").performClick()
        core.await { vm.settings.hongguoResolution == 720 }
        core.await { vm.playback.session?.qualities?.any { it.id == "720p" && it.active } == true }
        assertEquals(720, savedSettings.last().hongguoResolution)

        // Pick 智能 again -> persists hongguoResolution=0 and restores "智能 · 1080P".
        compose.onNodeWithContentDescription("播放设置").performClick()
        compose.onNodeWithText("智能").assertIsDisplayed().performClick()
        core.await { vm.settings.hongguoResolution == 0 }
        core.await {
            vm.playback.session?.qualities?.firstOrNull()?.let { it.id == "智能" && it.label == "智能 · 1080P" && it.active } == true
        }
        assertEquals(0, savedSettings.last().hongguoResolution)
    }
}
