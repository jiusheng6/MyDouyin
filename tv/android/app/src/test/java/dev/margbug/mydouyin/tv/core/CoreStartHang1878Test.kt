package dev.margbug.mydouyin.tv.core

import android.content.Context
import androidx.test.core.app.ApplicationProvider
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
class CoreStartHang1878Test {
    private val context = ApplicationProvider.getApplicationContext<Context>()

    private fun config(decoders: SystemRead<List<String>>, key: SystemRead<String>) =
        runBlocking(Dispatchers.IO) { CoreRuntime.startConfig(context, "", decoders, key) }

    @Test
    fun aSystemServiceThatNeverAnswersDoesNotHoldTheStart() {
        val asked = AtomicInteger()
        val decoders = SystemRead<List<String>>(200) { hang(); emptyList() }
        val key = SystemRead(200) { asked.incrementAndGet(); hang(); "key" }

        val began = System.nanoTime()
        val config = config(decoders, key)
        val tookMs = (System.nanoTime() - began) / 1_000_000
        assertTrue("the start waited $tookMs ms", tookMs < HANG_MS / 2)
        assertEquals("", config.secretKey)
        assertFalse("unknown decoders are not none", config.noHevc)
        assertTrue(decoders.timedOut && key.timedOut)

        // 重试 waits for the call under way: two at once would each make a key, and one would be lost.
        config(decoders, key)
        assertEquals(1, asked.get())
    }

    @Test fun whatTheSystemAnswersReachesTheCore() {
        val decoders = SystemRead(20_000) { emptyList<String>() }
        val key = SystemRead(20_000) { "key" }
        val config = config(decoders, key)
        assertEquals("key", config.secretKey)
        assertTrue(config.noHevc)
        assertFalse(decoders.timedOut || key.timedOut)
    }

    /** Does not mind an interrupt, as a binder call. */
    private fun hang() {
        val until = System.nanoTime() + HANG_MS * 1_000_000
        while (System.nanoTime() < until) runCatching { Thread.sleep(50) }
    }

    private companion object {
        const val HANG_MS = 6_000L
    }
}
