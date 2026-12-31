package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.phone.PHONE_DOCK_TAG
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

/** 界面缩放 (#1758): the touch interface zooms whole, at once and for good, and never past the way back. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w1280dp-h720dp-land-mdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class UiScale1758Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path.endsWith("/channels") -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"首页","kind":"grid"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                path.endsWith("/feed") -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = List(30) { MediaCard(Mode.BILI, "b$it", "作品 $it", author = "UP$it", aspect = Aspect.LANDSCAPE) })))
                path == "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-$id", Mode.BILI, id, title = "作品", author = "UP", streamUrl = core.server.url("/a.mp4").toString(), durationSec = 600)))
                }
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
        prefs().edit().clear().commit()
        vm = core.readyVm(Mode.BILI)
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        prefs().edit().clear().commit()
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun prefs() = compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE)

    private fun open(isTv: Boolean = false) {
        compose.setContent { CompositionLocalProvider(LocalIsTv provides isTv) { AppRoot(vm) } }
        core.await { vm.feeds["bili/home"]?.load is Load.Ready }
    }

    private fun textHeight(text: String) = compose.onNodeWithText(text, useUnmergedTree = true).fetchSemanticsNode().size.height.toFloat()

    private fun pickScale(label: String) {
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("界面缩放"))
        compose.onNodeWithText("界面缩放").performSemanticsAction(SemanticsActions.OnClick)
        compose.idleMain()
        compose.onNodeWithText(label, useUnmergedTree = true).performClick()
        compose.idleMain()
    }

    @Test fun enlargingStopsWhereTheScreenHasNoRoomLeft() {
        assertEquals(1.1f, uiScalesFor(360).last())
        assertEquals(1.25f, uiScalesFor(411).last())
        assertEquals(1.5f, uiScalesFor(720).last())
        assertEquals("a folded phone draws less than was chosen unfolded", 1.1f, fittingUiScale(1.5f, 360))
        assertEquals(0.75f, fittingUiScale(0.75f, 360))
    }

    /** On a car's screen: 设置 › 界面缩放 enlarges the page it is on at once, the next start keeps it, and 100% is still in reach. */
    @Test fun aCarsScreenZoomsAtOnceAndForGood() {
        open()
        compose.runMain { vm.showPage(Page.SETTINGS) }
        compose.idleMain()
        val before = textHeight("外观与体验")
        pickScale("150%")
        assertEquals(before * 1.5f, textHeight("外观与体验"), 2f)
        compose.saveUiCapture("1758-car-settings-150")
        assertEquals(1.5f, AppViewModel(compose.activity.application, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") }).uiScale)

        compose.runMain { vm.showPage(Page.FEED) }
        compose.idleMain()
        compose.saveUiCapture("1758-car-browse-150")
        val card = MediaCard(Mode.BILI, "b1", "作品 1", aspect = Aspect.LANDSCAPE)
        compose.runMain { vm.openCard(card, listOf(card)) }
        core.await { vm.playback.session?.id == "b1" }
        compose.saveUiCapture("1758-car-player-150")
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }

        compose.runMain { vm.showPage(Page.SETTINGS) }
        compose.idleMain()
        pickScale("100%")
        assertEquals(before, textHeight("外观与体验"), 1f)
    }

    /** A dialog is a window of its own, which starts from the device's density. */
    @Test fun dialogsZoomToo() {
        open()
        compose.runMain { vm.openDiagnostics() }
        compose.idleMain()
        val before = textHeight("诊断信息")
        compose.runMain { vm.chooseUiScale(1.5f) }
        compose.idleMain()
        assertEquals(before * 1.5f, textHeight("诊断信息"), 2f)
    }

    @Test @Config(qualifiers = "w411dp-h891dp-port-xxhdpi")
    fun aPhoneKeepsItsDockAndWayBackAtTheLargestStep() {
        open()
        compose.runMain { vm.chooseUiScale(1.25f) }
        compose.idleMain()
        compose.saveUiCapture("1758-phone-browse-125")
        val window = compose.onRoot().fetchSemanticsNode().size
        val dock = compose.onNodeWithTag(PHONE_DOCK_TAG).fetchSemanticsNode().boundsInRoot
        assertTrue("$dock in $window", dock.left > 0f && dock.right < window.width && dock.bottom <= window.height)
        compose.onNodeWithText("设置").performClick()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("界面缩放"))
        compose.onNodeWithText("界面缩放").assertIsDisplayed()
        compose.saveUiCapture("1758-phone-settings-125")
        pickScale("75%")
        compose.saveUiCapture("1758-phone-settings-75")
        pickScale("100%")
        assertEquals(1f, vm.uiScale)
    }

    @Test @Config(qualifiers = "w960dp-h540dp-land-television-xhdpi")
    fun theTvInterfaceKeepsItsSize() {
        open(isTv = true)
        val before = textHeight("首页")
        compose.runMain { vm.chooseUiScale(1.5f) }
        compose.idleMain()
        assertEquals(before, textHeight("首页"), 0f)
    }
}
