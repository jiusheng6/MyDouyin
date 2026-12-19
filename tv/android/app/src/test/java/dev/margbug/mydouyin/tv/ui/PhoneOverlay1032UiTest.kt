package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.GestureAction
import dev.margbug.mydouyin.tv.ui.phone.GestureSlot
import dev.margbug.mydouyin.tv.ui.phone.OVERLAY_PREVIEW_TAG
import dev.margbug.mydouyin.tv.ui.phone.OverlayAppearance
import dev.margbug.mydouyin.tv.ui.phone.OverlayTopBar
import dev.margbug.mydouyin.tv.ui.phone.Quadrant
import dev.margbug.mydouyin.tv.ui.phone.QuadrantGesture
import dev.margbug.mydouyin.tv.ui.phone.QuadrantGestures
import dev.margbug.mydouyin.tv.ui.phone.SHORT_CAPTION_TAG
import dev.margbug.mydouyin.tv.ui.phone.SHORT_RAIL_TAG
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * #1032 on the phone swipe feed: 界面显隐与防烧屏 hides or fades the top bar, the rail and the caption, with a back
 * press bringing a hidden top bar back; 四象限自定义手势 runs what each quadrant's double tap and hold are bound to,
 * and with nothing bound the feed likes and plays at 2× as before. Both are set in 设置 → 播放与弹幕.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneOverlay1032UiTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private fun douyin(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", authorId = "sec-$i", aspect = Aspect.VERTICAL, isVertical = true)

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 3).map(::douyin))))
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s = PlaySession(
                        "s-${r.id}", Mode.DOUYIN, r.id, author = "作者", authorId = "sec-${r.id}",
                        streamUrl = core.server.url("/${r.id}.mp4").toString(), isVertical = true, durationSec = 15,
                        actions = PlayActions(canLike = true, canCollect = true, likeCount = 3),
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(s))
                }
                path == "/api/v1/play/interact" ->
                    PhoneTestCore.json(CoreJson.encodeToString(PlayActions(canLike = true, canCollect = true, liked = true, likeCount = 4)))
                path.endsWith(".mp4") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    /** The likes sent to the site. */
    private fun likes() = core.requests.count { it.first.requestUrl!!.encodedPath == "/api/v1/play/interact" && it.second.contains("\"action\":\"like\"") }

    @After fun tearDown() {
        compose.runOnIdle { vms.forEach { it.playback.close() } }
        repeat(20) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(10)
        }
        core.stop()
    }

    private fun recommend(setup: (AppViewModel) -> Unit = {}): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        setup(vm)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" }
        compose.runOnIdle { vm.playback.onFirstFrameRendered() }
        compose.waitForIdle()
        return vm
    }

    private fun pushed(setup: (AppViewModel) -> Unit = {}): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        setup(vm)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val cards = (0 until 3).map(::douyin)
        compose.runOnIdle { vm.openCard(cards[0], cards, null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.id == "d0" }
        compose.runOnIdle { vm.playback.onFirstFrameRendered() }
        compose.waitForIdle()
        return vm
    }

    private fun count(description: String, substring: Boolean = false) =
        compose.onAllNodes(hasContentDescription(description, substring = substring)).fetchSemanticsNodes().size

    private fun modePill() = count("切换平台", substring = true)
    private fun search() = count("搜索")
    private fun phase(vm: AppViewModel) = (vm.remote as? RemoteState.ShortFeed)?.phase

    /** The brightest red in [node]'s pixels: white icons at full strength are near 255, faded ones far below. */
    private fun brightest(node: SemanticsNodeInteraction): Int = node.captureToImage().toPixelMap().let { map ->
        var max = 0
        for (x in 0 until map.width) for (y in 0 until map.height) max = maxOf(max, (map[x, y].red * 255).toInt())
        max
    }

    // ------------------------------------------------------------------ 界面显隐与防烧屏

    @Test fun topBarShowsWholeOrItsSearchAloneOrNothingAndBackBringsItBack() {
        val vm = recommend()
        assertEquals("the default header has the mode pill", 1, modePill())
        assertEquals(1, search())

        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(topBar = OverlayTopBar.SEARCH_ONLY) } }
        compose.waitForIdle()
        assertEquals("仅保留搜索 drops the mode pill and the tabs", 0, modePill())
        assertEquals(1, search())
        compose.onNodeWithContentDescription("搜索").performClick()
        compose.waitForIdle()
        assertEquals("the search kept still searches", Page.SEARCH, vm.page)
        compose.runOnIdle { vm.showPage(Page.FEED) }
        core.await { vm.embeddedFeedKey == "douyin/recommend" }

        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(topBar = OverlayTopBar.HIDDEN) } }
        compose.waitForIdle()
        assertEquals(0, modePill())
        assertEquals(0, search())

        // The way out: back brings the whole header back at full strength.
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertTrue(vm.phoneOverlay.topPeek)
        assertEquals(1, modePill())
        assertEquals(1, search())
        assertEquals("the setting itself is kept", OverlayTopBar.HIDDEN, vm.phoneOverlay.appearance.topBar)
    }

    @Test fun railAndCaptionHideAndFade() {
        val vm = recommend()
        compose.onNodeWithTag(SHORT_RAIL_TAG).assertExists()
        compose.onNodeWithTag(SHORT_CAPTION_TAG).assertExists()
        val railFull = brightest(compose.onNodeWithTag(SHORT_RAIL_TAG))
        val captionFull = brightest(compose.onNodeWithTag(SHORT_CAPTION_TAG))

        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(railAlpha = 0.1f, captionAlpha = 0.1f) } }
        compose.waitForIdle()
        val railFaint = brightest(compose.onNodeWithTag(SHORT_RAIL_TAG))
        val captionFaint = brightest(compose.onNodeWithTag(SHORT_CAPTION_TAG))
        assertTrue("rail fades: $railFull → $railFaint", railFull > 200 && railFaint < railFull / 2)
        assertTrue("caption fades: $captionFull → $captionFaint", captionFull > 200 && captionFaint < captionFull / 2)
        assertEquals("faded, the rail still taps", 1, count("评论"))

        compose.runOnIdle { vm.phoneOverlay.updateAppearance { it.copy(railShown = false, captionShown = false) } }
        compose.waitForIdle()
        compose.onNodeWithTag(SHORT_RAIL_TAG).assertDoesNotExist()
        compose.onNodeWithTag(SHORT_CAPTION_TAG).assertDoesNotExist()
        assertEquals(0, count("评论"))

        compose.runOnIdle { vm.phoneOverlay.resetAppearance() }
        compose.waitForIdle()
        compose.onNodeWithTag(SHORT_RAIL_TAG).assertExists()
        compose.onNodeWithTag(SHORT_CAPTION_TAG).assertExists()
    }

    /** All hidden in the full-screen feed, back still leaves it. */
    @Test fun everythingHiddenStillLeavesOnBack() {
        val vm = pushed {
            it.phoneOverlay.updateAppearance { a -> a.copy(topBar = OverlayTopBar.HIDDEN, railShown = false, captionShown = false, topAlpha = 0.1f) }
        }
        compose.onNodeWithTag(SHORT_RAIL_TAG).assertDoesNotExist()
        assertEquals(0, modePill())
        // As MainActivity's back handler sends it.
        compose.runOnIdle {
            vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN))
            vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.UP))
        }
        core.await { vm.remote !is RemoteState.ShortFeed }
    }

    // ------------------------------------------------------------------ 四象限自定义手势

    private fun bind(vararg pairs: Pair<GestureSlot, GestureAction>): (AppViewModel) -> Unit = { vm ->
        vm.phoneOverlay.updateGestures { pairs.fold(QuadrantGestures(enabled = true)) { g, (slot, action) -> g.with(slot, action) } }
    }

    private fun doubleTapAt(x: Float, y: Float) {
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput { doubleClick(Offset(width * x, height * y)) }
        compose.mainClock.advanceTimeBy(100)
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
    }

    private fun holdAt(node: SemanticsNodeInteraction = compose.onRoot(), x: Float = 0.5f, y: Float = 0.5f, whileHeld: () -> Unit) {
        node.performTouchInput { down(Offset(width * x, height * y)) }
        compose.mainClock.advanceTimeBy(800)
        compose.waitForIdle()
        whileHeld()
        node.performTouchInput { up() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
    }

    @Test fun onWithNothingBoundTheDoubleTapLikesAndTheHoldIs2x() {
        val vm = pushed(bind())
        doubleTapAt(0.3f, 0.3f)
        core.await { likes() == 1 }
        holdAt(x = 0.6f, y = 0.7f) { compose.runOnIdle { assertTrue(vm.playback.boosted) } }
        compose.runOnIdle { assertFalse(vm.playback.boosted) }
    }

    @Test fun boundDoubleTapsRunTheirQuadrantsAction() {
        val vm = pushed(
            bind(
                GestureSlot(Quadrant.BOTTOM_RIGHT, QuadrantGesture.DOUBLE_TAP) to GestureAction.COMMENTS,
                GestureSlot(Quadrant.TOP_RIGHT, QuadrantGesture.DOUBLE_TAP) to GestureAction.CLEAN,
                GestureSlot(Quadrant.TOP_LEFT, QuadrantGesture.DOUBLE_TAP) to GestureAction.NONE,
            ),
        )
        doubleTapAt(0.6f, 0.62f)
        assertEquals("右下双击 opens the comments", ShortPhase.SIDE_DRAWER, phase(vm))
        compose.runOnIdle { vm.intent(UiIntent.PickedFromList) }
        compose.waitForIdle()
        assertEquals(ShortPhase.FEED_PLAYING, phase(vm))

        doubleTapAt(0.2f, 0.3f)
        assertEquals(ShortPhase.FEED_PLAYING, phase(vm))

        doubleTapAt(0.7f, 0.3f)
        compose.onNodeWithText("退出清屏").assertExists()
        assertEquals("the left bottom keeps its like", ShortPhase.FEED_PLAYING, phase(vm))
        compose.onNodeWithText("退出清屏").performClick()
        compose.waitForIdle()
        ShadowLooper.idleMainLooper()
        assertEquals("右下、左上、右上 never liked", 0, likes())
        doubleTapAt(0.2f, 0.62f)
        core.await { likes() == 1 }
    }

    @Test fun boundHoldsRunTheirActionInsteadOf2x() {
        val vm = pushed(
            bind(
                GestureSlot(Quadrant.TOP_LEFT, QuadrantGesture.LONG_PRESS) to GestureAction.SHARE,
                GestureSlot(Quadrant.TOP_RIGHT, QuadrantGesture.LONG_PRESS) to GestureAction.NONE,
                GestureSlot(Quadrant.BOTTOM_LEFT, QuadrantGesture.LONG_PRESS) to GestureAction.BOOST,
            ),
        )
        holdAt(x = 0.7f, y = 0.3f) { compose.runOnIdle { assertFalse("右上长按 bound to 无", vm.playback.boosted) } }
        assertEquals(ShortPhase.FEED_PLAYING, phase(vm))

        holdAt(x = 0.2f, y = 0.62f) { compose.runOnIdle { assertTrue("左下长按 bound to 2×", vm.playback.boosted) } }
        compose.runOnIdle { assertFalse(vm.playback.boosted) }

        holdAt(x = 0.25f, y = 0.3f) { compose.runOnIdle { assertFalse("左上长按 shares instead", vm.playback.boosted) } }
        assertEquals("左上长按 opens share and more", ShortPhase.OPTIONS, phase(vm))
    }

    @Test fun aHoldOnTheRailFollowsTheQuadrantUnderIt() {
        val vm = pushed(
            bind(
                GestureSlot(Quadrant.TOP_RIGHT, QuadrantGesture.LONG_PRESS) to GestureAction.COMMENTS,
                GestureSlot(Quadrant.BOTTOM_RIGHT, QuadrantGesture.LONG_PRESS) to GestureAction.COMMENTS,
            ),
        )
        // The rail leaves with the drawer the hold opens, so the press is made on the root over the button.
        val share = compose.onNodeWithContentDescription("分享和更多").fetchSemanticsNode().boundsInRoot.center
        val root = compose.onRoot().fetchSemanticsNode().size
        holdAt(x = share.x / root.width, y = share.y / root.height) { compose.runOnIdle { assertFalse(vm.playback.boosted) } }
        assertEquals("the hold opens the comments, not the share sheet under the finger", ShortPhase.SIDE_DRAWER, phase(vm))
    }

    // ------------------------------------------------------------------ 设置

    private fun openSettings(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle { vm.showPage(Page.SETTINGS) }
        compose.waitForIdle()
        return vm
    }

    private fun tapRow(text: String) {
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(text))
        compose.onNodeWithText(text).performSemanticsAction(SemanticsActions.OnClick)
        compose.waitForIdle()
    }

    private fun exists(text: String) = compose.onAllNodes(hasText(text), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    @Test fun overlayPageSetsEachPartAndRestoresTheDefaults() {
        val vm = openSettings()
        tapRow("界面显隐与防烧屏")
        compose.onNodeWithTag(OVERLAY_PREVIEW_TAG).assertExists()

        tapRow("显示方式")
        listOf("显示", "仅保留搜索", "全部隐藏").forEach { assertTrue(exists(it)) }
        compose.onNodeWithText("仅保留搜索", useUnmergedTree = true).performClick()
        compose.waitForIdle()
        assertEquals(OverlayTopBar.SEARCH_ONLY, vm.phoneOverlay.appearance.topBar)

        tapRow("显示操作栏")
        assertFalse(vm.phoneOverlay.appearance.railShown)
        tapRow("显示作者与简介")
        assertFalse(vm.phoneOverlay.appearance.captionShown)
        compose.onNode(hasContentDescription("操作栏隐藏", substring = true)).assertExists()

        tapRow("恢复默认")
        assertEquals(OverlayAppearance(), vm.phoneOverlay.appearance)
        compose.onNode(hasContentDescription("预览：顶部栏显示 100%，操作栏100%，简介100%")).assertExists()
    }

    @Test fun quadrantPageBindsSlotsOnlyOnceOnAndOffers2xToHoldsAlone() {
        val vm = openSettings()
        tapRow("四象限自定义手势")
        tapRow("右下双击")
        assertFalse("off, a slot opens no sheet", exists("打开评论"))

        tapRow("启用四象限手势")
        assertTrue(vm.phoneOverlay.gestures.enabled)
        tapRow("右下双击")
        assertTrue(exists("打开评论"))
        assertFalse("2× is not a double tap's", exists("2× 倍速（长按有效）"))
        compose.onNodeWithText("打开评论", useUnmergedTree = true).performClick()
        compose.waitForIdle()
        assertEquals(GestureAction.COMMENTS, vm.phoneOverlay.gestures.actionFor(GestureSlot(Quadrant.BOTTOM_RIGHT, QuadrantGesture.DOUBLE_TAP)))

        tapRow("右下长按")
        assertTrue(exists("2× 倍速（长按有效）"))
        compose.onNodeWithText("分享", useUnmergedTree = true).performClick()
        compose.waitForIdle()
        assertEquals(GestureAction.SHARE, vm.phoneOverlay.gestures.actionFor(GestureSlot(Quadrant.BOTTOM_RIGHT, QuadrantGesture.LONG_PRESS)))
        assertNotEquals(QuadrantGestures(), vm.phoneOverlay.gestures)

        tapRow("恢复默认")
        assertTrue(vm.phoneOverlay.gestures.isDefault)
    }
}
