package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.phone.PhoneSettingsScreen
import dev.margbug.mydouyin.tv.ui.phone.SettingsSubpage
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1645: 无痕模式 for one platform, from 设置 to the core, and back to following the main switch. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class IncognitoSources1645Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Volatile private var saved = TvSettings()

    @Before fun setUp() {
        core.route = { req, body ->
            if (req.requestUrl!!.encodedPath == "/api/v1/settings") {
                if (req.method == "PUT") saved = CoreJson.decodeFromString(TvSettings.serializer(), body)
                PhoneTestCore.json(CoreJson.encodeToString(TvSettings.serializer(), saved))
            } else null
        }
        core.start()
    }

    @After fun tearDown() = core.stop()

    @Test fun onePlatformGoesPrivateAloneAndBackToTheMainSwitch() {
        val vm = core.readyVm(Mode.TVBOX)
        compose.setContent { PhoneSettingsScreen(vm) }
        val bili = vm.modeInfo(Mode.BILI).label
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(SettingsSubpage.INCOGNITO.title))
        compose.onNodeWithText(SettingsSubpage.INCOGNITO.title).performClick()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(bili))
        compose.onNodeWithText(bili).performClick()
        core.await { saved.incognitoSources == mapOf(Mode.BILI to true) && vm.settings.incognitoFor(Mode.BILI) }
        assertFalse(saved.incognito || vm.settings.incognitoFor(Mode.YOUTUBE))

        compose.onNodeWithText(bili).performClick()
        core.await { saved.incognitoSources.isEmpty() && !vm.settings.incognitoFor(Mode.BILI) }
    }
}
