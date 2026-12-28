package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.hongguoUpdateBadge
import dev.margbug.mydouyin.tv.ui.hongguoUpdateStartIndex
import dev.margbug.mydouyin.tv.ui.ShortDrawerTab
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertTrue
import org.junit.Test

class HongguoRelatedWorksTest {
    private fun hgSession(episodeCount: Int = 3) = PlaySession(
        sessionId = "hg-1",
        source = Mode.HONGGUO,
        id = "7701",
        title = "好一个乖乖女",
        streamUrl = "http://127.0.0.1/hg.m3u8",
        episodes = List(episodeCount) { Episode(index = it, id = "ep-$it", title = "第${it + 1}集") },
        actions = PlayActions(canCollect = true),
    )

    private fun douyinSession() = PlaySession(
        sessionId = "dy-1",
        source = Mode.DOUYIN,
        id = "v1",
        title = "抖音视频",
        streamUrl = "http://127.0.0.1/dy.mp4",
    )

    @Test
    fun hongguoActionDockExposesRelatedWorksWithCountAndDouyinStaysClean() {
        val hgDefault = shortFeedButtons(hgSession(), clean = false, speed = 1f, relatedCount = 0)
        val relatedBtn = hgDefault.firstOrNull { it.action == DockAction.RelatedWorks }
        assertTrue("Hongguo dock must expose 相关作品", relatedBtn != null)
        assertEquals("相关作品", relatedBtn?.text)

        val hgLoaded = shortFeedButtons(hgSession(), clean = false, speed = 1f, relatedCount = 5)
        assertEquals("相关作品 (5)", hgLoaded.first { it.action == DockAction.RelatedWorks }.text)

        val dyDefault = shortFeedButtons(douyinSession(), clean = false, speed = 1f, relatedCount = 0)
        assertFalse("Douyin without related works should not add 相关作品", dyDefault.any { it.action == DockAction.RelatedWorks })
    }

    @Test
    fun followedHongguoUpdateStartsAtTheFirstUnseenEpisode() {
        val card = dev.margbug.mydouyin.tv.core.MediaCard(
            Mode.HONGGUO,
            "7701",
            episode = 2,
            extra = CoreJson.parseToJsonElement("""{"update":"更新至5集"}""").jsonObject,
        )
        val detail = Detail(
            resumeRouteId = "main",
            routes = listOf(Route("main", episodes = List(5) { Episode(it, "ep-$it") })),
        )
        assertEquals("更新至5集", card.hongguoUpdateBadge)
        assertEquals(2, hongguoUpdateStartIndex(card, detail))
    }

    @Test
    fun newSeasonUpdateStartsAtItsFirstEpisode() {
        val card = dev.margbug.mydouyin.tv.core.MediaCard(
            Mode.HONGGUO,
            "7701",
            episode = 5,
            extra = CoreJson.parseToJsonElement("""{"update":"有新季"}""").jsonObject,
        )
        val detail = Detail(routes = listOf(Route("main", episodes = listOf(Episode(0, "ep-0")))))
        assertEquals(0, hongguoUpdateStartIndex(card, detail))
    }

    @Test
    fun hongguoSideDrawerOffersEpisodesRelatedAndCommentsTabs() {
        assertEquals(
            listOf(ShortDrawerTab.EPISODES, ShortDrawerTab.RELATED, ShortDrawerTab.COMMENTS),
            shortDrawerTabs(hgSession(episodeCount = 10), hasCues = false, hasRelated = true),
        )
        assertEquals(
            listOf(ShortDrawerTab.RELATED, ShortDrawerTab.COMMENTS),
            shortDrawerTabs(hgSession(episodeCount = 1), hasCues = false, hasRelated = true),
        )
        assertEquals(
            emptyList<ShortDrawerTab>(),
            shortDrawerTabs(douyinSession(), hasCues = false, hasRelated = false),
        )
    }
}
