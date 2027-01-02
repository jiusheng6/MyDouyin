package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.SurfaceView
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.text.TextLayoutResult
import androidx.core.view.allViews
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.player.Cue
import dev.margbug.mydouyin.tv.player.CueTrack
import dev.margbug.mydouyin.tv.remote.UiIntent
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

/** 远距离 (#1941) on a 1080p TV: fewer and larger, with nothing the remote stands on cut off, and 标准 one press away. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class FarView1941Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private val longTitle = "名侦探与失落的海上列车之谜 第"

    private val films = List(24) { MediaCard(Mode.TVBOX, "f$it", "$longTitle${it + 1}部", subtitle = "2026 · 悬疑", badge = "HD", aspect = Aspect.POSTER) }
    private val filters = listOf(
        FilterGroup("type", "分类", listOf("电影", "剧集", "综艺", "动漫", "纪录片", "短剧", "体育赛事", "少儿节目", "戏曲", "演唱会").map { FilterOption(it, it) }),
        FilterGroup("year", "年代", List(12) { FilterOption("${2026 - it}", "${2026 - it}") }),
    )
    private val detail = Detail(
        card = films[0], description = "一列不该存在的列车。", canCollect = true, canFollow = true,
        resumeEpisodeIndex = 11, resumePositionSec = 754,
        routes = listOf(
            Route("a", "高清线路一", List(40) { Episode(index = it, id = "e$it", title = if (it == 1) "第2集 暴风雨之夜消失在隧道尽头的末班列车与七位乘客" else "第${it + 1}集") }),
            Route("b", "蓝光线路二", List(40) { Episode(index = it, id = "g$it", title = "第${it + 1}集") }),
        ),
    )

    @Before fun setUp() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/tvbox/channels" -> PhoneTestCore.json("""{"channels":[{"id":"library","title":"片库","kind":"grid"},{"id":"sources","title":"片源管理与订阅","kind":"grid"}]}""")
                "/api/v1/modes/tvbox/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = films, filters = filters)))
                "/api/v1/modes/tvbox/detail" -> PhoneTestCore.json(CoreJson.encodeToString(detail))
                else -> null
            }
        }
        core.start()
        prefs().edit().clear().commit()
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        prefs().edit().clear().commit()
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun prefs() = compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE)

    /** The app started on a TV that was left at 远距离 and [text], or at 标准 without. */
    private fun library(text: Float? = null): AppViewModel {
        if (text != null) prefs().edit().putBoolean("tvFarView", true).putFloat("tvTextScale", text).commit()
        val vm = core.readyVm(Mode.TVBOX).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        core.await { vm.feeds["tvbox/library"]?.load is Load.Ready }
        compose.idleMain()
        return vm
    }

    private fun press(key: Key) {
        compose.onRoot().performKeyInput { pressKey(key) }
        repeat(3) { compose.idleMain() }
    }

    private fun focus(label: String) {
        compose.onNode(hasText(label) and hasClickAction()).performSemanticsAction(SemanticsActions.RequestFocus)
        repeat(3) { compose.idleMain() }
    }

    private fun texts(what: SemanticsMatcher) = compose.onAllNodes(what, useUnmergedTree = true).fetchSemanticsNodes()

    private fun layoutOf(node: SemanticsNode): TextLayoutResult =
        mutableListOf<TextLayoutResult>().also { node.config[SemanticsActions.GetTextLayoutResult].action!!.invoke(it) }.single()

    private fun bounds(node: SemanticsNode) = Rect(node.positionInRoot, androidx.compose.ui.geometry.Size(node.size.width.toFloat(), node.size.height.toFloat()))

    /** Every line of [node] is drawn, on the screen and inside [frame]. */
    private fun assertWhole(node: SemanticsNode, frame: Rect = Rect(0f, 0f, 1920f, 1080f)) {
        val label = node.config.getOrNull(SemanticsProperties.Text)?.joinToString()
        val at = bounds(node)
        assertTrue("$label is cut at $at in $frame", !layoutOf(node).hasVisualOverflow)
        assertTrue(
            "$label at $at leaves $frame",
            at.left >= frame.left - 1 && at.top >= frame.top - 1 && at.right <= frame.right + 1 && at.bottom <= frame.bottom + 1,
        )
    }

    private fun focusedNode() = compose.onNode(isFocused()).fetchSemanticsNode()

    /** What the remote stands on is on the screen, its label whole and inside its button. */
    private fun assertFocusedLabelWhole() {
        val id = focusedNode().id
        val button = compose.onNode(isFocused(), useUnmergedTree = true).fetchSemanticsNode()
        val screen = Rect(0f, 0f, 1920f, 1080f)
        val frame = bounds(button)
        assertTrue("$id at $frame leaves the screen", frame.top >= 0 && frame.left >= 0 && frame.right <= screen.right && frame.bottom <= screen.bottom)
        fun visit(node: SemanticsNode) {
            if (node.config.contains(SemanticsActions.GetTextLayoutResult)) assertWhole(node, frame)
            node.children.forEach(::visit)
        }
        visit(button)
    }

    private fun titles() = texts(hasText(longTitle, substring = true))
    private fun columns() = titles().groupBy { (it.positionInRoot.y / 20).toInt() }.minBy { it.key }.value.size

    @Test fun theStandardLibraryStaysSixAcrossOnOneLine() {
        library()
        assertEquals(6, columns())
        assertEquals(1, layoutOf(titles().first()).lineCount)
        compose.saveUiCapture("1941-library-standard")
    }

    @Test fun farPostersAreFourAcrossWithTheirTitlesOnTwoLines() {
        val vm = library(1f)
        assertEquals(4, columns())
        val title = titles().first()
        assertEquals(2, layoutOf(title).lineCount)
        assertWhole(title)
        compose.runMain { vm.cycleTvTextScale() }
        repeat(3) { compose.idleMain() }
        assertEquals(1.25f, vm.tvTextScale)
        assertEquals(4, columns())
        compose.saveUiCapture("1941-library-far-125")
    }

    @Test fun atTheLargestTextTheTitleUnderTheRemoteIsAlwaysWhole() {
        library(1.5f)
        focus("电影")
        repeat(4) {
            press(Key.DirectionDown)
            val cover = bounds(focusedNode())
            val under = titles().filter { t -> bounds(t).let { it.top >= cover.bottom - 1 && it.left < cover.right && it.right > cover.left } }.minBy { bounds(it).top }
            if (it > 0) {
                assertWhole(under)
                assertEquals("all of it at once, not scrolling by", 3, layoutOf(under).lineCount)
            }
        }
        compose.saveUiCapture("1941-library-far-150")
    }

    @Test fun theRailAndTheFiltersShowTheirLabelsWhole() {
        library(1.5f)
        focus("2026")
        repeat(11) {
            press(Key.DirectionRight)
            assertFocusedLabelWhole()
        }
        repeat(14) { press(Key.DirectionLeft) }
        compose.saveUiCapture("1941-rail-far-150")
        repeat(12) { press(Key.DirectionUp) }
        repeat(14) {
            assertFocusedLabelWhole()
            press(Key.DirectionDown)
        }
        compose.onNode(hasText("设置") and hasClickAction()).assertIsFocused()
    }

    @Test fun aDetailPagesButtonsAndEpisodesAreAllInReach() {
        val vm = library(1.5f)
        compose.runMain { vm.openDetail(films[0]) }
        core.await { vm.detail?.load is Load.Ready }
        repeat(4) { compose.idleMain() }
        compose.saveUiCapture("1941-detail-far-150")
        val seen = linkedSetOf<String>()
        fun note() {
            assertFocusedLabelWhole()
            seen += focusedNode().config.getOrNull(SemanticsProperties.Text)?.joinToString().orEmpty()
        }
        note()
        repeat(3) { press(Key.DirectionRight); note() }
        press(Key.DirectionDown); note()
        listOf("蓝光线路二 (40)", "第1集").forEach { focus(it); note() }
        repeat(6) { press(Key.DirectionRight); note() }
        compose.saveUiCapture("1941-episodes-far-150")
        assertTrue("$seen", seen.any { it.startsWith("继续播放") } && "第2集 暴风雨之夜消失在隧道尽头的末班列车与七位乘客" in seen && "第7集" in seen)
    }

    /** 设置 › 通用与播放 › 外观, by remote: the page it is on changes at once, a restart keeps it, one more press undoes it. */
    @Test fun settingsSwitchItAtOnceForGoodAndBack() {
        val vm = library()
        compose.runMain { vm.showPage(Page.SETTINGS) }
        compose.idleMain()
        fun textHeight() = texts(hasText("观看距离")).single().size.height
        compose.onAllNodes(hasScrollToNodeAction())[1].performScrollToNode(hasText("观看距离"))
        focus("观看距离")
        val standard = textHeight()
        compose.saveUiCapture("1941-settings-standard")

        press(Key.DirectionCenter)
        assertTrue("larger at once", textHeight() > standard * 1.15f)
        compose.onNode(hasText("观看距离") and hasClickAction()).assertIsFocused()
        press(Key.DirectionDown)
        compose.onNode(hasText("界面字号") and hasClickAction()).assertIsFocused()
        press(Key.DirectionCenter)
        assertTrue(texts(hasText("150%")).isNotEmpty())
        assertTrue(textHeight() > standard * 1.4f)
        compose.saveUiCapture("1941-settings-far-150")

        val restarted = core.readyVm(Mode.TVBOX).also { vms += it }
        assertEquals(true to 1.5f, restarted.tvFarView to restarted.tvTextScale)

        press(Key.DirectionUp)
        press(Key.DirectionCenter)
        assertEquals(standard, textHeight())
        assertTrue(texts(hasText("界面字号")).isEmpty())
    }

    /** The picture, 弹幕 and 字幕 of a film, where the player's own title is larger. */
    @Test fun thePlayersPictureDanmakuAndSubtitlesStayAsTheyAre() {
        val vm = library()
        val film = PlaySession(
            "film", Mode.TVBOX, "f0", title = "名侦探", streamUrl = "",
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
        )
        // The danmaku layer draws every frame, so the clock never idles on its own.
        compose.mainClock.autoAdvance = false
        fun settle() = repeat(30) {
            compose.mainClock.advanceTimeByFrame()
            ShadowLooper.idleMainLooper()
        }
        compose.activity.runOnUiThread {
            vm.updateSettings { it.copy(danmakuEnabled = true, subtitlesEnabled = true) }
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(film, PlayRequest(film.source, film.id))
            vm.playback.onVideoSize(VideoSize(1920, 804))
            @Suppress("UNCHECKED_CAST")
            val cues = vm.playback.javaClass.getDeclaredField("cues\$delegate").apply { isAccessible = true }.get(vm.playback) as MutableState<CueTrack?>
            cues.value = CueTrack(listOf(Cue(0, 600_000, listOf("列车没有停"))), bilingual = false)
        }
        settle()
        fun picture() = compose.activity.window.decorView.allViews.single { it is SurfaceView }.let { it.width to it.height }
        fun height(text: String) = texts(hasText(text)).first().size.height
        // Robolectric never draws, and the danmaku's rows are counted as they are drawn.
        fun rows(): Int {
            val root = compose.activity.window.decorView
            root.draw(Canvas(Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)))
            return vm.playback.danmaku.laneCount
        }
        fun look() = Triple(picture(), rows(), height("列车没有停"))
        val standard = look()
        val title = height("名侦探")
        assertEquals(1920 to 804, standard.first)
        compose.activity.runOnUiThread {
            vm.toggleTvFarView()
            vm.cycleTvTextScale()
        }
        settle()
        assertEquals(1.5f, vm.tvTextScale)
        assertTrue(height("名侦探") > title * 1.1f)
        assertEquals(standard, look())
        compose.saveUiCapture("1941-player-far-150")
    }
}
