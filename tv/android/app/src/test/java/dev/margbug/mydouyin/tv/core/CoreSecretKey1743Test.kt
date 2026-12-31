package dev.margbug.mydouyin.tv.core

import android.content.Context
import android.util.Base64
import androidx.test.core.app.ApplicationProvider
import java.security.ProviderException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
class CoreSecretKey1743Test {
    private val prefs = ApplicationProvider.getApplicationContext<Context>().getSharedPreferences("core", Context.MODE_PRIVATE)

    private class Fake(val gone: Boolean = false, val fails: Boolean = false) : KeyWrap {
        override fun wrap(key: ByteArray) = if (fails) throw ProviderException("busy") else key.reversedArray()
        override fun unwrap(wrapped: ByteArray) =
            if (fails) throw ProviderException("busy") else if (gone) null else wrapped.reversedArray()
    }

    @Test
    fun theKeyIsMadeOnceAndKeptOnlyWrapped() {
        val key = CoreSecretKey.get(prefs, Fake())
        assertEquals(32, Base64.decode(key, Base64.NO_WRAP).size)
        assertEquals(key, CoreSecretKey.get(prefs, Fake()))
        assertEquals(emptyList<Any?>(), prefs.all.values.filter { it == key })
    }

    /** A keystore busy at one start must not cost the logins sealed before. */
    @Test
    fun aFailingKeystoreKeepsTheKeyForTheNextStart() {
        val key = CoreSecretKey.get(prefs, Fake())
        assertEquals("", CoreSecretKey.get(prefs, Fake(fails = true)))
        assertEquals(key, CoreSecretKey.get(prefs, Fake()))
    }

    @Test
    fun aLostKeystoreKeyIsReplaced() {
        val key = CoreSecretKey.get(prefs, Fake())
        val next = CoreSecretKey.get(prefs, Fake(gone = true))
        assertEquals(32, Base64.decode(next, Base64.NO_WRAP).size)
        assertNotEquals(key, next)
        assertEquals(next, CoreSecretKey.get(prefs, Fake()))
    }
}
