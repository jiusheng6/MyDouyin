package dev.margbug.mydouyin.tv.ui

import android.content.Intent
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.Mode
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1650: 设置 → 应用图标 on phones and TVs. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w411dp-h891dp-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class AppIcon1650Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        core.start()
        vm = core.readyVm(Mode.TVBOX)
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    /** The entries a phone's and a TV's home screen show. */
    private fun entries(): List<String> = listOf(Intent.CATEGORY_LAUNCHER, Intent.CATEGORY_LEANBACK_LAUNCHER).flatMap { category ->
        val intent = Intent(Intent.ACTION_MAIN).addCategory(category).setPackage(compose.activity.packageName)
        compose.activity.packageManager.queryIntentActivities(intent, 0).map { it.activityInfo.name.substringAfterLast('.') }
    }

    @Test fun aHomeScreenAlwaysHasExactlyTheChosenEntry() {
        // The name home screens know from versions before the aliases.
        assertEquals(listOf("MainActivity", "MainActivity"), entries())
        for (icon in AppIcon.entries.drop(1) + AppIcon.DOUYIN) {
            compose.runMain { vm.chooseAppIcon(icon) }
            val name = icon.component(compose.activity).className.substringAfterLast('.')
            assertEquals(listOf(name, name), entries())
            assertEquals(icon, AppIcon.current(compose.activity))
        }
    }

    private fun pick(tv: Boolean) {
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        compose.runMain { vm.showPage(Page.SETTINGS) }
        compose.onNode(hasScrollToIndexAction() and hasAnyDescendant(hasClickAction()) and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)).performScrollToNode(hasText("应用图标"))
        compose.onNode(hasText("应用图标") and hasClickAction()).performClick()
        compose.idleMain()
        compose.onNode(hasText("人人视频") and hasClickAction()).performScrollTo().performClick()
        core.await { vm.appIcon == AppIcon.RENREN }
    }

    @Test fun thePhoneSettingsChangeTheIcon() = pick(tv = false)

    @Test
    @Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-mdpi")
    fun theTvSettingsChangeTheIcon() = pick(tv = true)
}
