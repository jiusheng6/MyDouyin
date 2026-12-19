package dev.margbug.mydouyin.tv.ui.phone

import android.content.Context
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.unit.IntSize
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1032: the overlay's look and the quadrant gestures, their defaults, what they keep on this device and how they dispatch. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class PhoneOverlayPrefs1032Test {
    private val prefs = ApplicationProvider.getApplicationContext<Context>().getSharedPreferences("browsing", Context.MODE_PRIVATE)
    private val size = IntSize(1080, 2340)

    private fun reopen() = PhoneOverlayPrefs(prefs)

    @Test fun everythingStartsAsTheFeedAlwaysWas() {
        val p = reopen()
        assertEquals(OverlayAppearance(OverlayTopBar.SHOW, 1f, true, 1f, true, 1f), p.appearance)
        assertTrue(p.appearance.isDefault)
        assertFalse("quadrant gestures start off", p.gestures.enabled)
        assertTrue(p.gestures.isDefault)
        assertFalse(p.topPeek)
    }

    @Test fun topBarModesAndFadesAreKeptAndClampedAndReset() {
        val p = reopen()
        for (bar in OverlayTopBar.entries) {
            p.updateAppearance { it.copy(topBar = bar) }
            assertEquals(bar, reopen().appearance.topBar)
        }
        p.updateAppearance { it.copy(topAlpha = 0.35f, railShown = false, railAlpha = 0.2f, captionShown = false, captionAlpha = 0.6f) }
        val kept = reopen().appearance
        assertEquals(OverlayTopBar.HIDDEN, kept.topBar)
        assertEquals(0.35f, kept.topAlpha)
        assertFalse(kept.railShown)
        assertEquals(0.2f, kept.railAlpha)
        assertFalse(kept.captionShown)
        assertEquals(0.6f, kept.captionAlpha)
        assertFalse(kept.isDefault)

        p.updateAppearance { it.copy(topAlpha = 0f, railAlpha = 3f, captionAlpha = -1f) }
        assertEquals("no fade below 10%", MIN_OVERLAY_ALPHA, p.appearance.topAlpha)
        assertEquals(1f, p.appearance.railAlpha)
        assertEquals(MIN_OVERLAY_ALPHA, reopen().appearance.captionAlpha)

        p.resetAppearance()
        assertTrue(p.appearance.isDefault)
        assertTrue("恢复默认 is kept too", reopen().appearance.isDefault)
    }

    @Test fun quadrantsSplitAtTheMiddle() {
        assertEquals(Quadrant.TOP_LEFT, quadrantAt(Offset(10f, 10f), size))
        assertEquals(Quadrant.TOP_RIGHT, quadrantAt(Offset(1070f, 10f), size))
        assertEquals(Quadrant.BOTTOM_LEFT, quadrantAt(Offset(10f, 2330f), size))
        assertEquals(Quadrant.BOTTOM_RIGHT, quadrantAt(Offset(1070f, 2330f), size))
        assertEquals(Quadrant.TOP_LEFT, quadrantAt(Offset(539f, 1169f), size))
        assertEquals("the middle lines are the right's and the bottom's", Quadrant.BOTTOM_RIGHT, quadrantAt(Offset(540f, 1170f), size))
        assertEquals(Quadrant.TOP_RIGHT, quadrantAt(Offset(540f, 1169f), size))
        assertEquals(Quadrant.BOTTOM_LEFT, quadrantAt(Offset(539f, 1170f), size))
    }

    @Test fun slotsResolveOnlyWhileOnAndKeepAcrossLaunches() {
        val p = reopen()
        val bound = QuadrantGestures()
            .with(GestureSlot(Quadrant.BOTTOM_RIGHT, QuadrantGesture.DOUBLE_TAP), GestureAction.COMMENTS)
            .with(GestureSlot(Quadrant.BOTTOM_RIGHT, QuadrantGesture.LONG_PRESS), GestureAction.SHARE)
            .with(GestureSlot(Quadrant.TOP_LEFT, QuadrantGesture.LONG_PRESS), GestureAction.BOOST)
        p.updateGestures { bound }
        val corner = Offset(1000f, 2000f)
        assertEquals("off, every slot is the default", GestureAction.DEFAULT, p.gestures.resolve(QuadrantGesture.DOUBLE_TAP, corner, size))

        p.updateGestures { it.copy(enabled = true) }
        val g = reopen().gestures
        assertTrue(g.enabled)
        assertEquals(GestureAction.COMMENTS, g.resolve(QuadrantGesture.DOUBLE_TAP, corner, size))
        assertEquals(GestureAction.SHARE, g.resolve(QuadrantGesture.LONG_PRESS, corner, size))
        assertEquals(GestureAction.BOOST, g.resolve(QuadrantGesture.LONG_PRESS, Offset(5f, 5f), size))
        assertEquals("an unbound slot keeps its default", GestureAction.DEFAULT, g.resolve(QuadrantGesture.DOUBLE_TAP, Offset(5f, 5f), size))

        p.resetGestures()
        assertTrue(reopen().gestures.isDefault)
    }

    @Test fun twoTimesSpeedIsAHoldsAlone() {
        val slot = GestureSlot(Quadrant.TOP_RIGHT, QuadrantGesture.DOUBLE_TAP)
        assertEquals(GestureAction.DEFAULT, QuadrantGestures().with(slot, GestureAction.BOOST).actionFor(slot))
        assertFalse(QuadrantGesture.DOUBLE_TAP.offers(GestureAction.BOOST))
        assertTrue(QuadrantGesture.LONG_PRESS.offers(GestureAction.BOOST))
        // A stored 2× on a double tap (a hand-edited file) reads back as the default.
        prefs.edit().putString("quadrant.TOP_RIGHT.DOUBLE_TAP", "BOOST").putString("quadrant.TOP_RIGHT.LONG_PRESS", "nonsense").commit()
        assertEquals(GestureAction.DEFAULT, reopen().gestures.actionFor(slot))
        assertEquals(GestureAction.DEFAULT, reopen().gestures.actionFor(GestureSlot(Quadrant.TOP_RIGHT, QuadrantGesture.LONG_PRESS)))
    }

    @Test fun eachActionRunsItsHandlerAndTheDefaultsAreLeftToTheCaller() {
        val ran = mutableListOf<String>()
        val actions = QuadrantActions(
            like = { ran += "like@${it.x.toInt()}" },
            comments = { ran += "comments" },
            collect = { ran += "collect" },
            share = { ran += "share" },
            creator = { ran += "creator" },
            clean = { ran += "clean" },
            playPause = { ran += "playPause" },
            step = { ran += "step$it" },
        )
        assertFalse(actions.run(GestureAction.DEFAULT, Offset.Zero))
        assertFalse(actions.run(GestureAction.BOOST, Offset.Zero))
        assertTrue(ran.isEmpty())
        assertTrue(actions.run(GestureAction.NONE, Offset.Zero))
        assertTrue("无 does nothing", ran.isEmpty())
        GestureAction.entries.filter { it != GestureAction.DEFAULT && it != GestureAction.BOOST && it != GestureAction.NONE }
            .forEach { assertTrue(actions.run(it, Offset(7f, 0f))) }
        assertEquals(listOf("like@7", "comments", "collect", "share", "creator", "clean", "playPause", "step1", "step-1"), ran)
    }
}
