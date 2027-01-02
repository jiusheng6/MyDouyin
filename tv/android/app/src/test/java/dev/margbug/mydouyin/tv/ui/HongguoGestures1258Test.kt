package dev.margbug.mydouyin.tv.ui

import android.content.ContextWrapper
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.click
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.stageSeekPreview
import dev.margbug.mydouyin.tv.player.stageSeekPreviewText
import dev.margbug.mydouyin.tv.player.tailSeekPositionMs
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.SocketPolicy
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

/**
 * #1258: Android phone 红果 short-drama playback gestures:
 * 1. Long-press 2× fast-forward stays active across automatic episode and next-season advance until pointer release/cancel.
 * 2. Swiping left past 00:00 on episode N > 1 crosses into episode N - 1's tail at (duration - overflow),
 *    while episode 1 clamps cleanly at 00:00.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoGestures1258Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    private val drama = MediaCard(Mode.HONGGUO, "hg-1258", "手势测试短剧", aspect = Aspect.VERTICAL, isVertical = true, totalEpisodes = 3)
    private val season2 = MediaCard(Mode.HONGGUO, "hg-1258-s2", "手势测试短剧 第二季", aspect = Aspect.VERTICAL, isVertical = true, totalEpisodes = 2)

    @Volatile private var ep0DurationSec = 90
    @Volatile private var ep0ResumeSec = 35
    @Volatile private var ep1ResumeSec = 5
    @Volatile private var includeNextSeason = false

    @Before fun setUp() {
        ep0DurationSec = 90
        ep0ResumeSec = 35
        ep1ResumeSec = 5
        includeNextSeason = false
        core.start()
        core.route = { req, body ->
            when {
                req.requestUrl!!.encodedPath == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    val s2 = r.id == season2.id
                    val episodes = if (s2) {
                        List(2) { Episode(index = it, id = "s2-ep$it", title = "第${it + 1}集", durationSec = 60) }
                    } else {
                        listOf(
                            Episode(index = 0, id = "ep0", title = "第1集", durationSec = ep0DurationSec),
                            Episode(index = 1, id = "ep1", title = "第2集", durationSec = 60),
                            Episode(index = 2, id = "ep2", title = "第3集", durationSec = 60),
                        )
                    }
                    val dur = if (!s2 && r.episodeIndex == 0) ep0DurationSec else 60
                    val resume = when {
                        s2 -> 0
                        r.episodeIndex == 0 -> ep0ResumeSec
                        r.episodeIndex == 1 -> ep1ResumeSec
                        else -> 0
                    }
                    val session = PlaySession(
                        sessionId = "s-${r.id}-${r.episodeIndex}",
                        source = Mode.HONGGUO,
                        id = r.id,
                        title = if (s2) season2.title else drama.title,
                        streamUrl = core.server.url("/${r.id}-${r.episodeIndex}.mp4").toString(),
                        isVertical = true,
                        durationSec = dur,
                        resumePositionSec = resume,
                        episodes = episodes,
                        currentEpisodeIndex = r.episodeIndex,
                        nextCard = if (!s2 && includeNextSeason && r.episodeIndex == 2) season2 else null,
                        actions = PlayActions(canFollow = true),
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(session))
                }
                req.requestUrl!!.encodedPath.endsWith(".mp4") -> MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE)
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun openHongguoEpisode(episodeIndex: Int, baseSpeed: Float = 1.25f): AppViewModel {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val card = drama.copy(episode = episodeIndex + 1)
        compose.runMain { vm.openCard(card, listOf(card), null) }
        core.await { vm.remote is RemoteState.ShortFeed && vm.playback.session?.currentEpisodeIndex == episodeIndex }
        compose.runMain {
            vm.playback.onFirstFrameRendered()
            vm.playback.setPlaybackSpeed(baseSpeed)
        }
        compose.idleMain()
        return vm
    }

    @Test fun stageSeekPreviewAndPreviousEpisodeInfoHandleBoundaryCases() {
        val crossedKnown = stageSeekPreview(5_000L, 60_000L, 800, -200f, canRewindPreviousEpisode = true, previousEpisodeNumber = 1, previousEpisodeDurationMs = 90_000L)
        assertTrue(crossedKnown.crossesToPreviousEpisode)
        assertEquals(10_000L, crossedKnown.previousEpisodeOverflowMs)
        assertEquals(80_000L, crossedKnown.targetMs)
        assertEquals("上一集 · 第 1 集  01:20 / 01:30 (-15s)", stageSeekPreviewText(crossedKnown))

        val crossedUnknown = stageSeekPreview(5_000L, 60_000L, 800, -200f, canRewindPreviousEpisode = true, previousEpisodeNumber = 1, previousEpisodeDurationMs = 0L)
        assertTrue(crossedUnknown.crossesToPreviousEpisode)
        assertEquals("上一集 · 第 1 集  末尾 -10s", stageSeekPreviewText(crossedUnknown))

        assertEquals(0L, tailSeekPositionMs(durationMs = 30_000L, overflowMs = 45_000L))
        assertEquals(80_000L, tailSeekPositionMs(durationMs = 90_000L, overflowMs = 10_000L))

        val clamped = stageSeekPreview(5_000L, 60_000L, 800, -200f, canRewindPreviousEpisode = false)
        assertFalse(clamped.crossesToPreviousEpisode)
        assertEquals(0L, clamped.targetMs)
        assertEquals("00:00 / 01:00 (-5s)", stageSeekPreviewText(clamped))

        val eps = List(3) { Episode(index = it, id = "ep$it", title = "第${it + 1}集", durationSec = 90) }
        val ep2 = PlaySession("s1", Mode.HONGGUO, "h1", streamUrl = "", episodes = eps, currentEpisodeIndex = 1)
        assertEquals(0, previousEpisodeInfo(ep2)?.episode?.index)
        assertEquals(1, previousEpisodeInfo(ep2)?.number)
        assertEquals(90_000L, previousEpisodeInfo(ep2)?.durationMs)
        assertNull(previousEpisodeInfo(ep2.copy(currentEpisodeIndex = 0)))
        assertNull(previousEpisodeInfo(ep2.copy(source = Mode.DOUYIN)))
    }

    @Test fun playbackControllerAppliesPendingTailSeekAndClearsBoostOnSuspend() {
        val pb = PlaybackController(ContextWrapper(null), CoroutineScope(Dispatchers.Unconfined), { null }, { TvSettings() }, {})
        val req = PlayRequest(Mode.HONGGUO, "h1", episodeIndex = 0)

        val unknownDur = PlaySession("s0", Mode.HONGGUO, "h1", streamUrl = "", durationSec = 0, resumePositionSec = 40)
        pb.applyOpenedState(unknownDur, req, seekFromEndMs = 12_000L)
        assertEquals(0L, pb.positionMs())
        assertEquals(63_000L, pb.applyPendingTailSeek(75_000L))
        assertEquals(63_000L, pb.positionMs())
        assertNull(pb.applyPendingTailSeek(75_000L))

        val knownDur = PlaySession("s0b", Mode.HONGGUO, "h1", streamUrl = "", durationSec = 90, resumePositionSec = 35)
        pb.applyOpenedState(knownDur, req, seekFromEndMs = 10_000L)
        assertEquals(80_000L, pb.positionMs())
        assertNull(pb.applyPendingTailSeek(90_400L))

        pb.setPlaybackSpeed(1.25f)
        pb.boost(true)
        assertEquals(2f, pb.rate)
        pb.suspend()
        assertFalse(pb.boosted)
        assertEquals(1.25f, pb.rate)
    }

    private fun tap(x: Float, y: Float, double: Boolean = false) {
        compose.onRoot().performTouchInput { Offset(width * x, height * y).let { if (double) doubleClick(it) else click(it) } }
        compose.mainClock.advanceTimeBy(600)
        compose.idleMain()
    }

    private fun AppViewModel.playsOn() = playback.player?.playWhenReady

    /** #2030: with 暂停手势 on its default 双击, one tap on the triangle in the middle plays on, as on iOS. */
    @Test fun aTapInTheMiddlePausesAndPlaysOnWhateverThePauseGestureIs() {
        val vm = openHongguoEpisode(episodeIndex = 0)
        assertEquals(TapToPause.DOUBLE, vm.settings.tapToPause)
        tap(0.5f, 0.5f)
        assertEquals(false, vm.playsOn())
        compose.onNodeWithContentDescription("已暂停").assertExists()
        compose.onNodeWithContentDescription("继续播放").assertExists()
        tap(0.5f, 0.5f)
        assertEquals(true, vm.playsOn())
        compose.onNodeWithContentDescription("已暂停").assertDoesNotExist()
        compose.onNodeWithContentDescription("暂停").assertExists()

        // Elsewhere the gesture chosen still rules while it plays: one tap hides and shows the controls, two pause.
        tap(0.25f, 0.3f)
        assertEquals(true, vm.playsOn())
        compose.onNodeWithContentDescription("暂停").assertDoesNotExist()
        // Hidden, the controls come back before the middle pauses.
        tap(0.5f, 0.5f)
        assertEquals(true, vm.playsOn())
        compose.onNodeWithContentDescription("暂停").assertExists()
        tap(0.25f, 0.3f, double = true)
        assertEquals(false, vm.playsOn())
        // Paused, one tap anywhere is enough.
        tap(0.25f, 0.3f)
        assertEquals(true, vm.playsOn())
    }

    /** #1960: without the triangle a paused drama still plays on from a tap on the middle, elsewhere, or the key. */
    @Test fun withoutThePauseIconEveryWayToPlayOnStays() {
        val vm = openHongguoEpisode(episodeIndex = 0)
        assertTrue("shown by default", vm.pauseIconShown)
        tap(0.5f, 0.5f)
        compose.onNodeWithContentDescription("已暂停").assertExists()
        compose.saveUiCapture("1960-icon-on")
        compose.runMain { vm.updatePauseIconShown(false) }
        compose.idleMain()
        compose.onNodeWithContentDescription("已暂停").assertDoesNotExist()
        compose.saveUiCapture("1960-icon-off")
        tap(0.5f, 0.5f)
        assertEquals(true, vm.playsOn())
        tap(0.5f, 0.5f)
        assertEquals(false, vm.playsOn())
        compose.onNodeWithContentDescription("已暂停").assertDoesNotExist()
        tap(0.25f, 0.3f)
        assertEquals(true, vm.playsOn())
        tap(0.5f, 0.5f)
        compose.onNodeWithContentDescription("继续播放").performClick()
        compose.idleMain()
        assertEquals(true, vm.playsOn())
        assertFalse("kept for the next run", core.readyVm(Mode.HONGGUO).also { vms += it }.pauseIconShown)
    }

    /** Two taps on the middle are the double tap they were, not a pause and its end. */
    @Test fun aDoubleTapInTheMiddleCountsOnce() {
        val vm = openHongguoEpisode(episodeIndex = 0)
        tap(0.5f, 0.5f, double = true)
        assertEquals(false, vm.playsOn())
        tap(0.5f, 0.5f, double = true)
        assertEquals(true, vm.playsOn())
    }

    @Test fun stageLongPressSpeedStaysActiveAcrossEpisodeAdvanceAndResetsOnReleaseAndCancel() {
        val vm = openHongguoEpisode(episodeIndex = 0, baseSpeed = 1.25f)
        val root = compose.onRoot()

        root.performTouchInput { down(Offset(width * 0.5f, height * 0.5f)) }
        compose.mainClock.advanceTimeBy(800)
        compose.runMain {
            assertTrue(vm.playback.boosted)
            assertEquals(2f, vm.playback.player?.playbackParameters?.speed)
        }
        compose.onNodeWithText("2× 倍速中").assertExists()

        // Auto-advance Episode 1 -> Episode 2 while finger stays pressed.
        compose.runMain { vm.onPlaybackEnded() }
        core.await { vm.playback.session?.currentEpisodeIndex == 1 && !vm.playback.switching }
        compose.idleMain()
        compose.runMain {
            assertTrue("2× must remain active on Episode 2 while held", vm.playback.boosted)
            assertEquals(2f, vm.playback.rate)
            assertEquals(2f, vm.playback.player?.playbackParameters?.speed)
        }
        compose.onNodeWithText("2× 倍速中").assertExists()

        root.performTouchInput { up() }
        compose.mainClock.advanceTimeBy(400)
        compose.idleMain()
        compose.runMain {
            assertFalse(vm.playback.boosted)
            assertEquals(1.25f, vm.playback.rate)
            assertEquals(1.25f, vm.playback.player?.playbackParameters?.speed)
        }
        compose.onNodeWithText("2× 倍速中").assertDoesNotExist()

        // Pointer cancel after Episode 2 -> Episode 3 advance also resets speed cleanly.
        root.performTouchInput { down(Offset(width * 0.5f, height * 0.5f)) }
        compose.mainClock.advanceTimeBy(800)
        compose.runMain { vm.onPlaybackEnded() }
        core.await { vm.playback.session?.currentEpisodeIndex == 2 && !vm.playback.switching }
        compose.idleMain()
        compose.runMain { assertTrue(vm.playback.boosted) }
        root.performTouchInput { cancel() }
        compose.mainClock.advanceTimeBy(400)
        compose.idleMain()
        compose.runMain {
            assertFalse(vm.playback.boosted)
            assertEquals(1.25f, vm.playback.rate)
        }
    }

    @Test fun railAndNextSeasonLongPressStayActiveAcrossAdvanceAndResetOnRelease() {
        includeNextSeason = true
        val vm = openHongguoEpisode(episodeIndex = 0, baseSpeed = 1.5f)
        val railButton = compose.onNodeWithContentDescription("评论")
        railButton.performTouchInput { down(center) }
        compose.mainClock.advanceTimeBy(800)
        compose.runMain { vm.onPlaybackEnded() }
        core.await { vm.playback.session?.currentEpisodeIndex == 1 && !vm.playback.switching }
        compose.idleMain()
        compose.runMain {
            assertTrue(vm.playback.boosted)
            assertEquals(2f, vm.playback.player?.playbackParameters?.speed)
        }
        railButton.performTouchInput { up() }
        compose.mainClock.advanceTimeBy(400)
        compose.idleMain()
        compose.runMain {
            assertFalse(vm.playback.boosted)
            assertEquals(1.5f, vm.playback.rate)
        }

        // Next-season transition (different drama id) while stage hold is active.
        compose.runMain { vm.playEpisode(2) }
        core.await { vm.playback.session?.currentEpisodeIndex == 2 && !vm.playback.switching }
        val root = compose.onRoot()
        root.performTouchInput { down(Offset(width * 0.5f, height * 0.5f)) }
        compose.mainClock.advanceTimeBy(800)
        compose.runMain { vm.onPlaybackEnded() }
        core.await { vm.playback.session?.id == season2.id && !vm.playback.switching }
        compose.idleMain()
        compose.runMain {
            assertTrue(vm.playback.boosted)
            assertEquals(2f, vm.playback.player?.playbackParameters?.speed)
        }
        root.performTouchInput { up() }
        compose.mainClock.advanceTimeBy(400)
        compose.idleMain()
        compose.runMain {
            assertFalse(vm.playback.boosted)
            assertEquals(1f, vm.playback.rate)
        }
    }

    @Test fun swipeLeftPastZeroCrossesToPreviousEpisodeTailAndCancelsIfDraggedBackRight() {
        ep0DurationSec = 90
        ep0ResumeSec = 20
        ep1ResumeSec = 5
        val vm = openHongguoEpisode(episodeIndex = 1, baseSpeed = 1f)
        val root = compose.onRoot()
        val size = root.fetchSemanticsNode().size
        val dragDx = -size.width * 0.25f

        // Crossing past 00:00 then dragging back right stays on Episode 2.
        root.performTouchInput {
            down(Offset(size.width * 0.7f, size.height * 0.5f))
            moveBy(Offset(dragDx / 3f, 0f))
            moveBy(Offset(dragDx * 2f / 3f, 0f))
            moveBy(Offset(-dragDx + size.width * 0.05f, 0f))
            up()
        }
        compose.idleMain()
        compose.runMain { assertEquals(1, vm.playback.session?.currentEpisodeIndex) }

        // Reset start position to 00:05 and drag left past 00:00 to cross into Episode 1 tail (90s - 10s = 80s).
        compose.runMain { vm.playback.seekTo(5_000L) }
        root.performTouchInput {
            down(Offset(size.width * 0.7f, size.height * 0.5f))
            moveBy(Offset(dragDx / 3f, 0f))
            moveBy(Offset(dragDx * 2f / 3f, 0f))
        }
        compose.idleMain()
        compose.onNodeWithText("上一集 · 第 1 集  01:20 / 01:30 (-15s)").assertExists()

        root.performTouchInput { up() }
        core.await { vm.playback.session?.currentEpisodeIndex == 0 && !vm.playback.switching }
        compose.idleMain()
        compose.runMain {
            assertEquals(0, vm.playback.session?.currentEpisodeIndex)
            assertEquals(80_000L, vm.playback.positionMs())
        }
    }

    @Test fun swipeLeftPastZeroWithUnknownDurationAndEpisodeOneClamping() {
        ep0DurationSec = 0
        ep0ResumeSec = 30
        ep1ResumeSec = 5
        val vm = openHongguoEpisode(episodeIndex = 1, baseSpeed = 1f)
        val root = compose.onRoot()
        val size = root.fetchSemanticsNode().size
        val dragDx = -size.width * 0.25f

        root.performTouchInput {
            down(Offset(size.width * 0.7f, size.height * 0.5f))
            moveBy(Offset(dragDx / 3f, 0f))
            moveBy(Offset(dragDx * 2f / 3f, 0f))
        }
        compose.idleMain()
        compose.onNodeWithText("上一集 · 第 1 集  末尾 -10s").assertExists()

        root.performTouchInput { up() }
        core.await { vm.playback.session?.currentEpisodeIndex == 0 && !vm.playback.switching }
        compose.runMain {
            assertEquals(65_000L, vm.playback.applyPendingTailSeek(75_000L))
            assertEquals(65_000L, vm.playback.positionMs())
        }

        // On Episode 1 (index 0), swiping left past 00:00 clamps at 00:00 without switching.
        ep0DurationSec = 60
        ep0ResumeSec = 5
        compose.runMain { vm.playback.applyOpenedState(vm.playback.session!!.copy(durationSec = 60, resumePositionSec = 5), vm.playback.request!!, startAtSec = 5) }
        compose.runMain { vm.playback.seekTo(5_000L) }
        compose.idleMain()
        root.performTouchInput {
            down(Offset(size.width * 0.7f, size.height * 0.5f))
            moveBy(Offset(dragDx / 3f, 0f))
            moveBy(Offset(dragDx * 2f / 3f, 0f))
        }
        compose.idleMain()
        compose.onNodeWithText("00:00 / 01:00 (-5s)").assertExists()
        root.performTouchInput { up() }
        compose.idleMain()
        compose.runMain {
            assertEquals(0, vm.playback.session?.currentEpisodeIndex)
            assertEquals(0L, vm.playback.positionMs())
        }
    }
}
