package dev.margbug.mydouyin.tv.ui

import android.content.ComponentCallbacks2
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.ui.theme.TvIcons
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@Suppress("DEPRECATION")
class MemoryTrimTest {
    @Test fun coverCacheStaysBoundedDespiteLargeHeap() {
        val MiB = 1024L * 1024L
        assertEquals(24L * MiB, CoverImages.coverMemoryCacheMaxBytes(memoryClassMb = 256, lowRam = false))
        assertEquals(24L * MiB, CoverImages.coverMemoryCacheMaxBytes(memoryClassMb = 512, lowRam = false))
        assertEquals(19L * MiB + 209_715L, CoverImages.coverMemoryCacheMaxBytes(memoryClassMb = 128, lowRam = false))
        assertEquals(12L * MiB, CoverImages.coverMemoryCacheMaxBytes(memoryClassMb = 64, lowRam = false))
        assertEquals(16L * MiB, CoverImages.coverMemoryCacheMaxBytes(memoryClassMb = 192, lowRam = true))
        assertEquals(8L * MiB, CoverImages.coverMemoryCacheMaxBytes(memoryClassMb = 48, lowRam = true))
    }

    @Test fun foregroundLowAndCriticalLevelsActuallyTrimCaches() {
        val moderate = planMemoryTrim(ComponentCallbacks2.TRIM_MEMORY_RUNNING_MODERATE)
        assertEquals(ImageTrimAction.NONE, moderate.imageCache)
        assertFalse(moderate.clearPrefetched)
        assertFalse(moderate.evictInactiveModes)

        val low = planMemoryTrim(ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW)
        assertEquals(ImageTrimAction.HALF, low.imageCache)
        assertTrue(low.clearPrefetched)
        assertTrue(low.evictInactiveModes)
        assertFalse(low.evictInactiveChannels)

        for (lvl in listOf(
            ComponentCallbacks2.TRIM_MEMORY_RUNNING_CRITICAL,
            ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN,
            ComponentCallbacks2.TRIM_MEMORY_BACKGROUND,
            ComponentCallbacks2.TRIM_MEMORY_COMPLETE,
        )) {
            val critical = planMemoryTrim(lvl)
            assertEquals("level=$lvl", ImageTrimAction.CLEAR, critical.imageCache)
            assertTrue("level=$lvl", critical.clearPrefetched)
            assertTrue("level=$lvl", critical.evictInactiveModes)
            assertTrue("level=$lvl", critical.evictInactiveChannels)
        }
    }

    @Test fun feedEvictionPreservesActiveAndPlayingQueues() {
        val keys = setOf("bili/recommend", "bili/popular", "douyin/recommend", "douyin/author:a", "tvbox/movie")

        val lowEvict = feedKeysToEvict(
            keys = keys,
            activeMode = Mode.BILI,
            activeFeedKey = "bili/recommend",
            playingFeedKey = "douyin/recommend",
            creatorFeedKey = "douyin/author:a",
            evictInactiveChannels = false,
        )
        assertEquals(listOf("tvbox/movie"), lowEvict)

        val criticalEvict = feedKeysToEvict(
            keys = keys,
            activeMode = Mode.BILI,
            activeFeedKey = "bili/recommend",
            playingFeedKey = "douyin/recommend",
            creatorFeedKey = "douyin/author:a",
            evictInactiveChannels = true,
        )
        assertEquals(setOf("bili/popular", "tvbox/movie"), criticalEvict.toSet())
    }

    @Test fun inlinedTvIconsBuildWithNonEmpty24DpVectors() {
        val all = listOf(
            TvIcons.Menu,
            TvIcons.Search,
            TvIcons.History,
            TvIcons.Movie,
            TvIcons.Person,
            TvIcons.QrCode2,
            TvIcons.Computer,
            TvIcons.Settings,
            TvIcons.ViewModule,
            TvIcons.Lock,
            TvIcons.LockOpen,
        )
        assertEquals(11, all.size)
        for (ic in all) {
            assertEquals(ic.name, 24f, ic.viewportWidth, 0f)
            assertEquals(ic.name, 24f, ic.viewportHeight, 0f)
            assertTrue(ic.name, ic.root.size > 0)
        }
    }
}
