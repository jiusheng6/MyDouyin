package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.DramaInfo
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.PhoneShortRail
import dev.margbug.mydouyin.tv.ui.phone.ShortCellMode
import dev.margbug.mydouyin.tv.ui.phone.dramaMetaLine
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * #1122: 红果 刷剧 shows the drama's season of how many, its score, and 追剧 with how many follow it over the
 * picture: the first two in one line under the title, 追剧 on the rail's heart, which follows from there.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w800dp-h1280dp-port-xhdpi")
class HongguoDramaPills1122Test {
    @get:Rule val compose = createComposeRule()

    private fun session(collected: Boolean) = PlaySession(
        sessionId = "s", source = Mode.HONGGUO, id = "s2", streamUrl = "http://127.0.0.1/v",
        actions = PlayActions(canCollect = true, collected = collected, favoriteCount = 123_456),
    )

    @Test
    fun seasonAndScoreShareOneLine() {
        assertEquals("第 2/3 季 · 9.2 分", dramaMetaLine(DramaInfo(seasonNumber = 2, seasonCount = 3, score = "9.2")))
        assertEquals("", dramaMetaLine(DramaInfo()))
    }

    @Test
    fun theRailHeartFollowsTheDrama() {
        var collected by mutableStateOf(false)
        compose.setContent {
            PhoneShortRail(
                ShortCellMode.DRAMA_RECOMMEND, session(collected), authorName = "", avatarUrl = "", onAvatar = null, onFollow = {},
                onLike = {}, onComments = {}, onCollect = { collected = !collected }, onEpisodes = {}, onShare = {}, onListen = null,
            )
        }
        compose.onNodeWithText("12.3万").assertExists()
        compose.onNodeWithContentDescription("追剧").performClick()
        compose.onNodeWithContentDescription("取消追剧").assertIsSelected()
    }

    /** #1826: over 追剧 the drama's 出品方 opens its page, and one without leaves no gap; 分享 shares, 更多 being in the bar. */
    @Test
    fun theRailOpensTheProducerAndShares() {
        var opened = 0
        var shared = 0
        var known by mutableStateOf(true)
        compose.setContent {
            PhoneShortRail(
                ShortCellMode.DRAMA_RECOMMEND, session(false), authorName = "17K剧场", avatarUrl = "", onAvatar = if (known) ({ opened++ }) else null,
                onFollow = {}, onLike = {}, onComments = {}, onCollect = {}, onEpisodes = {}, onShare = { shared++ }, onListen = null,
            )
        }
        val avatar = compose.onNodeWithContentDescription("出品方主页")
        assertTrue(avatar.getUnclippedBoundsInRoot().bottom <= compose.onNodeWithContentDescription("追剧").getUnclippedBoundsInRoot().top)
        avatar.performClick()
        compose.onNodeWithContentDescription("分享").performClick()
        assertEquals(1 to 1, opened to shared)
        known = false
        avatar.assertDoesNotExist()
    }
}
