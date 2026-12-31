package dev.margbug.mydouyin.tv.core

import org.junit.Assert.assertEquals
import org.junit.Test

/** Verifies the platform and plain version passed to Go core for plugin host.env(). */
class PluginWebLoginTest {
    @Test
    fun pluginsReadThePlatformAndThePlainVersion() {
        assertEquals("android", CoreRuntime.hostPlatform(isTv = false))
        assertEquals("android_tv", CoreRuntime.hostPlatform(isTv = true))
        assertEquals("0.4.22", CoreRuntime.hostVersion("0.4.22-tv-api22"))
        assertEquals("0.4.22", CoreRuntime.hostVersion("0.4.22"))
    }
}
