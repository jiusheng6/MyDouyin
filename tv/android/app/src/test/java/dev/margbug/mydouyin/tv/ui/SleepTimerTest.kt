package dev.margbug.mydouyin.tv.ui

import android.content.ContextWrapper
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.drawerTabs
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteMachine
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SleepTimerTest {
    @Test
    fun presetsCoverOffEndOfEpisodeAndAllCountdownDurations() {
        assertEquals(
            listOf("关闭", "播完本集", "15 分钟", "30 分钟", "45 分钟", "60 分钟", "90 分钟", "120 分钟"),
            SleepTimerPreset.entries.map { it.label },
        )
        assertEquals(
            listOf(null, null, 15, 30, 45, 60, 90, 120),
            SleepTimerPreset.entries.map { it.durationMinutes },
        )
    }

    @Test
    fun countdownUpdatesRemainingTimeAndTriggersExpirationAtZero() = runTest {
        var expiredCount = 0
        val timer = SleepTimerController(
            scope = backgroundScope,
            nowMs = { testScheduler.currentTime },
            onExpired = { expiredCount++ },
        )

        assertEquals(SleepTimerState.Off, timer.state)
        assertTrue(shouldKeepScreenOn(timer.state))
        assertEquals("定时", sleepTimerButtonLabel(timer.state))
        assertEquals("已关闭", sleepTimerSettingsSummary(timer.state))

        timer.select(SleepTimerPreset.MIN_15)
        runCurrent()
        assertEquals(SleepTimerState.Countdown(SleepTimerPreset.MIN_15, 900), timer.state)
        assertEquals(SleepTimerPreset.MIN_15, timer.state.activePreset)
        assertEquals("定时 · 15:00", sleepTimerButtonLabel(timer.state))
        assertEquals("剩余 15:00", sleepTimerSettingsSummary(timer.state))

        advanceTimeBy(1_000L)
        runCurrent()
        assertEquals(899, timer.state.remainingSecondsOrNull)
        assertEquals("定时 · 14:59", sleepTimerButtonLabel(timer.state))
        assertEquals("剩余 14:59", sleepTimerSettingsSummary(timer.state))
        assertFalse("countdown does not intercept normal episode transitions", timer.onMediaEnded())
        assertEquals(0, expiredCount)

        // Advance right up to 1 second before expiration.
        advanceTimeBy(898_000L)
        runCurrent()
        assertEquals(1, timer.state.remainingSecondsOrNull)
        assertEquals(0, expiredCount)
        assertTrue(shouldKeepScreenOn(timer.state))

        // Final second expires the timer, clears active preset, and allows screen off.
        advanceTimeBy(1_000L)
        runCurrent()
        assertEquals(SleepTimerState.Expired, timer.state)
        assertEquals(SleepTimerPreset.OFF, timer.state.activePreset)
        assertFalse(timer.state.isActive)
        assertTrue(timer.state.isExpired)
        assertNull(timer.state.remainingSecondsOrNull)
        assertFalse(shouldKeepScreenOn(timer.state))
        assertEquals(1, expiredCount)

        // Dismissing returns cleanly to Off and re-enables keep-screen-on.
        timer.dismissExpired()
        assertEquals(SleepTimerState.Off, timer.state)
        assertTrue(shouldKeepScreenOn(timer.state))
    }

    @Test
    fun switchingOrCancelingCountdownStopsPreviousTicker() = runTest {
        var expiredCount = 0
        val timer = SleepTimerController(
            scope = backgroundScope,
            nowMs = { testScheduler.currentTime },
            onExpired = { expiredCount++ },
        )

        timer.select(SleepTimerPreset.MIN_15)
        runCurrent()
        advanceTimeBy(60_000L)
        runCurrent()
        assertEquals(840, timer.state.remainingSecondsOrNull)

        // Switching to 90 minutes replaces the 15-minute deadline cleanly.
        timer.select(SleepTimerPreset.MIN_90)
        runCurrent()
        assertEquals(5_400, timer.state.remainingSecondsOrNull)
        assertEquals("剩余 1:30:00", sleepTimerSettingsSummary(timer.state))

        advanceTimeBy(15 * 60_000L)
        runCurrent()
        assertEquals("old 15m timer must not fire", 0, expiredCount)
        assertEquals(4_500, timer.state.remainingSecondsOrNull)

        // Canceling clears state and stops expiration completely.
        timer.select(SleepTimerPreset.OFF)
        runCurrent()
        assertEquals(SleepTimerState.Off, timer.state)
        advanceTimeBy(120 * 60_000L)
        runCurrent()
        assertEquals(0, expiredCount)
    }

    @Test
    fun endOfEpisodeInterceptsCompletionOnceAndClearsActiveTimer() = runTest {
        var expiredCount = 0
        val timer = SleepTimerController(
            scope = backgroundScope,
            nowMs = { testScheduler.currentTime },
            onExpired = { expiredCount++ },
        )

        timer.select(SleepTimerPreset.END_OF_EPISODE)
        runCurrent()
        assertEquals(SleepTimerState.EndOfEpisode, timer.state)
        assertEquals("定时 · 播完本集", sleepTimerButtonLabel(timer.state))
        assertEquals("播完本集后暂停", sleepTimerSettingsSummary(timer.state))
        assertTrue(shouldKeepScreenOn(timer.state))

        // Time passing alone does not expire EndOfEpisode.
        advanceTimeBy(3 * 3600_000L)
        runCurrent()
        assertEquals(SleepTimerState.EndOfEpisode, timer.state)
        assertEquals(0, expiredCount)

        // Episode ending intercepts auto-advance and transitions to Expired.
        assertTrue(timer.onMediaEnded())
        assertEquals(SleepTimerState.Expired, timer.state)
        assertFalse(timer.state.isActive)
        assertFalse(shouldKeepScreenOn(timer.state))
        assertEquals(1, expiredCount)

        // A second end callback does not double-fire.
        assertFalse(timer.onMediaEnded())
        assertEquals(1, expiredCount)
    }

    @Test
    fun remoteMachineSleepModalPassesDpadAndReturnsToPlayerOnBack() {
        val shortFeed = RemoteState.ShortFeed(RemoteState.BrowseContent)
        val opened = RemoteMachine.onIntent(shortFeed, UiIntent.OpenModal(ModalKind.SLEEP_TIMER))
        assertEquals(RemoteState.Modal(ModalKind.SLEEP_TIMER, shortFeed), opened.state)

        val dpad = RemoteMachine.onKey(opened.state, KeyInput(RemoteKey.RIGHT))
        assertFalse("D-pad navigation stays with Compose inside the sleep modal", dpad.consumed)

        val closed = RemoteMachine.onKey(opened.state, KeyInput(RemoteKey.BACK))
        assertEquals(shortFeed, closed.state)
    }

    @Test
    fun drawerTabsAlwaysIncludeSleepTimerForVodAndLive() {
        val vod = PlaySession(sessionId = "vod", source = Mode.TVBOX, id = "1", streamUrl = "http://127.0.0.1/v.m3u8")
        val live = PlaySession(sessionId = "live", source = Mode.LIVE, id = "2", streamUrl = "http://127.0.0.1/l.m3u8", isLive = true)
        assertTrue(DrawerTab.SLEEP in drawerTabs(vod))
        assertTrue(DrawerTab.SLEEP in drawerTabs(live))
    }

    @Test
    fun playbackControllerPauseForSleepClearsBoostAndPlayingState() {
        val pb = PlaybackController(ContextWrapper(null), CoroutineScope(Dispatchers.Unconfined), { null }, { TvSettings() }, {})
        val session = PlaySession(sessionId = "s1", source = Mode.HONGGUO, id = "7701", streamUrl = "http://127.0.0.1/ep1.m3u8")
        pb.applyOpenedState(session, PlayRequest(Mode.HONGGUO, "7701"))
        pb.boost(true)
        assertTrue(pb.boosted)

        pb.pauseForSleep()
        assertFalse(pb.isPlaying)
        assertFalse(pb.boosted)
    }

    @Test
    fun aPhoneStaysAwakeOnlyForSomethingToWatch() {
        var settings = TvSettings()
        fun playing(source: Mode) = PlaybackController(ContextWrapper(null), CoroutineScope(Dispatchers.Unconfined), { null }, { settings }, {}).also {
            it.applyOpenedState(PlaySession(sessionId = "s", source = source, id = "1", streamUrl = "http://127.0.0.1/v.m3u8"), PlayRequest(source, "1"))
            it.prepareSwitch() // on to the next one, buffering
        }
        val video = playing(Mode.HONGGUO)
        assertTrue(isWatching(video, casting = false))
        video.failSwitch("没打开")
        assertFalse("stopped", isWatching(video, casting = false))
        assertTrue("a cast streams through the phone", isWatching(video, casting = true))
        assertFalse(isWatching(playing(Mode.XIMALAYA), casting = false))

        // The screen going off stops a station, unless 后台播放 is on.
        val radio = playing(Mode.of("radio"))
        assertTrue(isWatching(radio, casting = false))
        settings = TvSettings(backgroundPlayback = true)
        assertFalse(isWatching(radio, casting = false))

        assertFalse(shouldKeepScreenOn(SleepTimerState.Off, watching = false))
        assertTrue("the exit prompt", shouldKeepScreenOn(SleepTimerState.Exiting(15), watching = false))
    }
}
