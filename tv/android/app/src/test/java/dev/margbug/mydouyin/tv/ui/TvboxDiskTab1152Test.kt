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
import dev.margbug.mydouyin.tv.ui.phone.TVBOX_DISK_TAB_SETTING
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1152: 显示网盘页 off takes 网盘 out of MyTV's tabs, and off 网盘 to 发现 when it was the tab open. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class TvboxDiskTab1152Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    /** What the core holds, as the real one keeps it in settings.json. */
    @Volatile private var saved = TvSettings()

    @Before fun setUp() {
        core.route = { req, body ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/settings" -> {
                    if (req.method == "PUT") saved = CoreJson.decodeFromString(TvSettings.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(TvSettings.serializer(), saved))
                }
                "/api/v1/modes/tvbox/channels" -> {
                    val tabs = listOf("discover" to "shelves", "library" to "grid", "disk" to "disk", "live" to "live", "sources" to "sources")
                        .filterNot { saved.hideTvboxDisk && it.first == "disk" }
                    PhoneTestCore.json(tabs.joinToString(",", """{"channels":[""", "]}") { (id, kind) -> """{"id":"$id","title":"$id","kind":"$kind"}""" })
                }
                else -> null
            }
        }
        core.start()
    }

    @After fun tearDown() = core.stop()

    private fun tabIds(vm: AppViewModel) = vm.channels.valueOrNull.orEmpty().map { it.id }

    private fun openSwitch(vm: AppViewModel) {
        compose.setContent { PhoneSettingsScreen(vm) }
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(SettingsSubpage.ACCOUNTS.title))
        compose.onNodeWithText(SettingsSubpage.ACCOUNTS.title).performClick()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(TVBOX_DISK_TAB_SETTING))
    }

    private fun flip() = compose.onNodeWithText(TVBOX_DISK_TAB_SETTING).performClick()

    @Test fun hidingTheDiskTabWhileOnItFallsBackToDiscoverAndShowingItAgainStaysPut() {
        val vm = core.readyVm(Mode.TVBOX)
        core.await { "disk" in tabIds(vm) }
        assertFalse("shown by default", vm.settings.hideTvboxDisk)
        compose.runMain { vm.selectChannel(vm.channels.valueOrNull!!.first { it.id == "disk" }) }
        assertEquals("disk", vm.channelId)

        openSwitch(vm)
        flip()
        core.await { saved.hideTvboxDisk && "disk" !in tabIds(vm) && vm.channels is Load.Ready }
        assertEquals(listOf("discover", "library", "live", "sources"), tabIds(vm))
        assertEquals("off 网盘 to 发现", "discover", vm.channelId)
        assertTrue(vm.settings.hideTvboxDisk)

        flip()
        core.await { !saved.hideTvboxDisk && "disk" in tabIds(vm) }
        assertEquals("discover", vm.channelId)
    }

    @Test fun hidingTheDiskTabFromAnotherTabKeepsThatTab() {
        val vm = core.readyVm(Mode.TVBOX)
        core.await { "disk" in tabIds(vm) }
        compose.runMain { vm.selectChannel(vm.channels.valueOrNull!!.first { it.id == "library" }) }
        openSwitch(vm)
        flip()
        core.await { saved.hideTvboxDisk && "disk" !in tabIds(vm) && vm.channels is Load.Ready }
        assertEquals("library", vm.channelId)
    }
}
