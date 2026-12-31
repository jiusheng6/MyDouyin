package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SkipSegment
import dev.margbug.mydouyin.tv.core.TvSettings
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** #758: which SponsorBlock segments YouTube 空降助手 skips, and which it only colors. */
class SponsorBlock758Test {
    private val segments = listOf(
        SkipSegment("intro", "intro", "skip", 0.0, 30.0),
        SkipSegment("ad", "sponsor", "skip", 60.0, 90.0),
        SkipSegment("promo", "selfpromo", "skip", 120.0, 150.0),
        SkipSegment("outro", "outro", "skip", 580.0, 600.0),
        SkipSegment("hush", "sponsor", "mute", 200.0, 210.0),
        SkipSegment("best", "poi_highlight", "poi", 300.0, 300.0),
        SkipSegment("all", "exclusive_access", "full", 0.0, 0.0),
    )

    private fun skipAt(ms: Long, done: Set<String> = emptySet(), settings: TvSettings = TvSettings(), policy: SponsorPolicy = SponsorPolicy.AUTO) =
        segments.skipAt(ms, done, settings, policy)

    /** #1716: the action picked for a type replaces its default, and one turned off leaves the bar. */
    @Test fun eachTypeDoesWhatIsPickedForIt() {
        val picked = TvSettings(biliSponsor = true, biliSponsorPolicy = mapOf("intro" to "manual", "selfpromo" to "auto", "sponsor" to "off"))
        assertNull(skipAt(1_000, settings = picked))
        assertEquals("intro", skipAt(1_000, settings = picked, policy = SponsorPolicy.MANUAL)?.id)
        assertEquals("promo", skipAt(130_000, settings = picked)?.id)
        assertNull(skipAt(60_000, settings = picked))
        val s = PlaySession("s", Mode.BILI, "BV1", streamUrl = "", skipSegments = segments)
        assertEquals(listOf("intro", "promo", "outro"), coloredSegments(s, youtubeOn = false, picked).map { it.id })
    }

    @Test fun sponsorsIntrosAndOutrosSkipAndTheRestDoNot() {
        assertEquals("intro", skipAt(1_000, emptySet())?.id)
        assertEquals("ad", skipAt(60_000, emptySet())?.id)
        assertEquals("outro", skipAt(590_000, emptySet())?.id)
        assertNull("自我推广 is only colored", skipAt(130_000, emptySet()))
        assertNull("a mute is not a skip", skipAt(205_000, emptySet()))
        assertNull("between segments", skipAt(100_000, emptySet()))
    }

    @Test fun aSegmentSkipsOnceAndNotInItsLastHalfSecond() {
        assertNull("done, or gone back into by 撤销", skipAt(65_000, setOf("ad")))
        assertNull("too close to its end to be worth a seek", skipAt(89_600, emptySet()))
        assertEquals("ad", skipAt(89_400, emptySet())?.id)
    }

    @Test fun theBarColorsEveryTimedStretchOfAKnownCategory() {
        assertEquals(listOf("intro", "ad", "promo", "outro", "hush"), segments.barSpans().map { it.first.id })
        assertEquals(SponsorCategory.SPONSOR.color, segments.barSpans()[1].second)
    }
}
