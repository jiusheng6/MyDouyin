package dev.margbug.mydouyin.tv.player

import android.content.ComponentName
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/**
 * Android crashes the app (ForegroundServiceDidNotStartInTimeException) when a service begun with
 * startForegroundService is stopped before it calls startForeground (#864): a pause, a switch or a
 * return to the app right after the notification started did that.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26, 34])
class AudioPlaybackServiceStartTest {

    private class RecordingContext(base: Context, private val refuseBackgroundStart: Boolean) : ContextWrapper(base) {
        val calls = mutableListOf<String>()

        override fun startService(service: Intent): ComponentName? {
            if (refuseBackgroundStart) throw IllegalStateException("Not allowed to start service: app is in background")
            calls += "startService"
            return service.component
        }

        override fun startForegroundService(service: Intent): ComponentName? {
            calls += "startForegroundService"
            return service.component
        }

        override fun stopService(name: Intent): Boolean {
            calls += "stopService"
            return true
        }
    }

    @Test
    fun stoppingRightAfterAStartNeverLeavesAForegroundStartPending() {
        val context = RecordingContext(RuntimeEnvironment.getApplication(), refuseBackgroundStart = false)

        assertTrue(AudioPlaybackService.startOrUpdate(context, "测试视频", "抖音作者", isPlaying = true, canSkip = true))
        AudioPlaybackService.stop(context)

        assertEquals(listOf("startService", "stopService"), context.calls)
    }

    @Test
    fun aBackgroundStartTheSystemRefusesStillStartsInTheForeground() {
        val context = RecordingContext(RuntimeEnvironment.getApplication(), refuseBackgroundStart = true)

        assertTrue(AudioPlaybackService.startOrUpdate(context, "第1集", "有声书", isPlaying = true))

        assertEquals(listOf("startForegroundService"), context.calls)
    }
}
