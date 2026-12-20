package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.DramaInfo
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.DramaPills
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * #1122: 红果 刷剧 on a tablet shows the drama's season of how many, its score, and 追剧 with how
 * many follow it over the picture, as the desktop does, and 追剧 follows from there.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26], qualifiers = "w800dp-h1280dp-port-xhdpi")
class HongguoDramaPills1122Test {
    @get:Rule val compose = createComposeRule()

    private fun session(collected: Boolean, drama: DramaInfo?) = PlaySession(
        sessionId = "s", source = Mode.HONGGUO, id = "s2", streamUrl = "http://127.0.0.1/v",
        actions = PlayActions(canCollect = true, collected = collected, favoriteCount = 123_456),
        drama = drama,
    )

    @Test
    fun seasonScoreAndFollowShowAndFollowToggles() {
        var collected by mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            DramaPills(session(collected, DramaInfo(seasonNumber = 2, seasonCount = 3, score = "9.2"))) {
                clicks++
                collected = !collected
            }
        }
        compose.onNodeWithText("第 2/3 季").assertExists()
        compose.onNodeWithText("9.2 分").assertExists()
        compose.onNodeWithText("追剧 · 12.3万").assertExists()
        compose.onNodeWithContentDescription("追剧").performClick()
        assertEquals(1, clicks)
        compose.onNodeWithText("已追剧 · 12.3万").assertExists()
        compose.onNodeWithContentDescription("取消追剧").assertIsSelected()
    }

    @Test
    fun singleSeasonWithoutScoreShowsOnlyFollow() {
        compose.setContent { DramaPills(session(false, DramaInfo())) {} }
        compose.onNodeWithText("追剧 · 12.3万").assertExists()
        compose.onNodeWithText("季", substring = true).assertDoesNotExist()
        compose.onNodeWithText("分", substring = true).assertDoesNotExist()
    }
}
