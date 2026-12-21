package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.phone.dynamicCommentTarget
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class BiliPhoneGroup24Test {
    private fun card(id: String) = MediaCard(source = Mode.BILI, id = id, title = id)

    @Test
    fun homeRefreshPutsNewBatchFirstAndKeepsOldCardsOnce() {
        val previous = FeedPage(items = listOf(card("old-1"), card("shared"), card("old-2")), nextCursor = "page-2", hasMore = true)
        val first = FeedPage(items = listOf(card("new-1"), card("shared"), card("new-2")), nextCursor = "page-2", hasMore = true)

        val merged = mergeBiliHomeRefresh(previous, first)

        assertEquals(listOf("new-1", "shared", "new-2", "old-1", "old-2"), merged.items.map { it.id })
        assertEquals("page-2", merged.nextCursor)
        assertTrue(merged.hasMore)

        val second = mergeBiliHomeRefresh(
            merged,
            FeedPage(items = listOf(card("newer"), card("new-1"), card("old-1")), nextCursor = "page-3", hasMore = true),
        )
        assertEquals(listOf("newer", "new-1", "old-1", "shared", "new-2", "old-2"), second.items.map { it.id })
        assertEquals(second.items.size, second.items.distinctBy { "${it.source.id}:${it.id}" }.size)
        assertEquals("page-3", second.nextCursor)
    }

    @Test
    fun homeRefreshCapStillAllowsPaginationToAppendOnlyUnseenCards() {
        val previous = FeedPage(items = List(705) { card("old-$it") })
        val first = FeedPage(items = listOf(card("fresh"), card("old-10")), nextCursor = "next", hasMore = true)
        val refreshed = mergeBiliHomeRefresh(previous, first)
        val next = FeedPage(items = listOf(card("old-10"), card("page-2")), hasMore = false)
        val paged = refreshed.copy(items = dedupCards(refreshed.items, next.items), nextCursor = next.nextCursor, hasMore = next.hasMore)

        assertEquals(700, refreshed.items.size)
        assertEquals("fresh", refreshed.items.first().id)
        assertEquals(701, paged.items.size)
        assertEquals("page-2", paged.items.last().id)
    }

    @Test
    fun dynamicCommentTargetRequiresBiliTypeAndOid() {
        val target = dynamicCommentTarget(
            MediaCard(
                source = Mode.BILI,
                id = "dyn:200",
                extra = buildJsonObject { put("commentTarget", "comment:11:998877665544332211") },
            ),
        )
        assertEquals("comment:11:998877665544332211", target?.itemId)

        assertNull(dynamicCommentTarget(MediaCard(Mode.BILI, "dyn:200")))
        assertNull(
            dynamicCommentTarget(
                MediaCard(
                    source = Mode.TVBOX,
                    id = "dyn:200",
                    extra = buildJsonObject { put("commentTarget", "comment:11:99") },
                ),
            ),
        )
    }
}
