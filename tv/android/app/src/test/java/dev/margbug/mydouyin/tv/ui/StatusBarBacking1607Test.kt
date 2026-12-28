package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.core.view.WindowCompat
import dev.margbug.mydouyin.tv.AppActivity
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1607: in the light theme the status bar icons are white over the 首页 swipe feed, and dark over light pages. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class StatusBarBacking1607Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = listOf(
                    MediaCard(Mode.DOUYIN, "d0", "抖音短片", aspect = Aspect.VERTICAL, isVertical = true),
                ))))
                else -> null
            }
        }
    }

    @After fun tearDown() = core.stop()

    @Test fun iconsFollowWhatIsBehindTheStatusBar() {
        compose.setContent {} // drives the frames of the activity under test too
        val main = Robolectric.buildActivity(AppActivity::class.java).setup()
        val window = main.get().window
        val vm = AppActivity::class.java.getDeclaredMethod("getVm").apply { isAccessible = true }.invoke(main.get()) as AppViewModel
        fun lightIcons() = !WindowCompat.getInsetsController(window, window.decorView).isAppearanceLightStatusBars
        try {
            compose.runMain { vm.chooseThemeMode(AppThemeMode.LIGHT) }
            core.connect(vm, Mode.DOUYIN)
            core.await { vm.immersiveBrowseChrome && lightIcons() }

            compose.runMain { vm.openDms() }
            core.await { !lightIcons() }
            compose.runMain { vm.closeDms() }
            core.await { lightIcons() }

            compose.runMain { vm.toggleDouyinRecommendGrid() }
            core.await { !vm.immersiveBrowseChrome && !lightIcons() }
        } finally {
            compose.runMain { vm.playback.close() }
            main.pause().stop().destroy()
        }
    }
}
