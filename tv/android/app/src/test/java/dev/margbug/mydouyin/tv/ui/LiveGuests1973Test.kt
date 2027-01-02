package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.DpRect
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.LiveGuest
import dev.margbug.mydouyin.tv.core.LiveGuestsResponse
import dev.margbug.mydouyin.tv.core.LiveSeat
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.phone.FEED_GUESTS_FLOOR
import dev.margbug.mydouyin.tv.ui.phone.LIVE_GUEST_TAG
import dev.margbug.mydouyin.tv.ui.phone.LiveGuestTags
import dev.margbug.mydouyin.tv.ui.phone.seatGuests
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #1973: in a PK of 抖音 each of the others has their name on their part of the picture, which opens their room. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveGuests1973Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var vm: AppViewModel? = null

    /** 子龙 on the left, as in the issue's picture, and two others one above the other on the right. */
    private val right = listOf(
        LiveGuest("live:2", "叶清清", "sec-2", seat = LiveSeat(0.5f, 0.19f, 0.5f, 0.2f)),
        LiveGuest("", "路瑶", "sec-3", seat = LiveSeat(0.5f, 0.39f, 0.5f, 0.2f)),
    )
    @Volatile private var guests = right

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession(
                        "s-${r.id}", Mode.DOUYIN, r.id, title = "百强第一", author = if (r.id == "live:1") "子龙" else "叶清清", authorId = "sec-host",
                        isLive = true, isVertical = true, aspectRatio = 9f / 16f, streamUrl = core.server.url("/live.m3u8").toString(), streamType = "hls",
                        liveGuestsEndpoint = if (r.id == "live:1") "/api/v1/live/guests?session=s-1" else "",
                    )))
                }
                path == "/api/v1/live/guests" -> PhoneTestCore.json(CoreJson.encodeToString(LiveGuestsResponse(guests)))
                path.endsWith(".m3u8") -> PhoneTestCore.json("#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nsegment-that-is-slow.ts\n")
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vm?.playback?.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private val card = MediaCard(Mode.DOUYIN, "live:1", "百强第一", author = "子龙", authorId = "sec-host", isLive = true, isVertical = true)

    private fun open(list: List<MediaCard>): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { this.vm = it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.openCard(card, list, "douyin/recommend") }
        core.await { vm.playback.session?.id == "live:1" }
        compose.runMain { vm.playback.onFirstFrameRendered() }
        compose.idleMain()
        compose.mainClock.advanceTimeBy(2_000)
        core.await { "/api/v1/live/guests" in core.paths() }
        compose.waitUntil(10_000) { names().isNotEmpty() }
        return vm
    }

    private fun names() = compose.onAllNodes(hasTestTag(LIVE_GUEST_TAG)).fetchSemanticsNodes()
    private fun centerOf(name: String): Offset = compose.onNodeWithText(name, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot.center

    private val feed get() = listOf(card, MediaCard(Mode.DOUYIN, "d1", "抖音短片"))

    @Test fun eachNameIsInTheLowerRightOfItsPartOfThePicture() {
        open(feed)
        compose.saveUiCapture("1973-feed-seats")
        assertEquals(2, names().size)
        val dp = compose.density.density
        // 390 × 693 dp of picture, 75 dp down an 844 dp screen
        val top = (844 - 390 * 16 / 9f) / 2
        for ((name, seat) in right.map { it.name to it.seat!! }) {
            val at = centerOf(name) / dp
            val bottom = top + 390 * 16 / 9f * (seat.y + seat.h)
            assertTrue("$name at $at, its part ends at $bottom", at.x > 390 * 0.75f && at.y < bottom && at.y > bottom - 40)
        }
    }

    @Test fun aNameOpensTheirRoomOrTheirPage() {
        val vm = open(feed)
        compose.onNodeWithText("路瑶", useUnmergedTree = true).performClick()
        core.await { vm.remote is RemoteState.CreatorSheet }
        assertEquals("sec-3", vm.creator?.authorId)
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK)) }
        core.await { vm.remote is RemoteState.ShortFeed }
        compose.idleMain()
        compose.waitUntil(10_000) { compose.mainClock.advanceTimeBy(500); names().size == 2 }
        compose.onNodeWithText("叶清清", useUnmergedTree = true).performClick()
        core.await { vm.playback.session?.id == "live:2" }
    }

    /** Where the stream tells no layout, or the part is under the chat and the keys, the names are in a line above the chat. */
    @Test fun namesWithoutAPlaceAreInALine() {
        guests = listOf(right[0].copy(seat = null), right[1].copy(seat = LiveSeat(0.72f, 0.68f, 0.25f, 0.2f)))
        open(feed)
        compose.saveUiCapture("1973-feed-row")
        assertEquals(centerOf("叶清清").y, centerOf("路瑶").y, 1f)
        assertTrue(centerOf("叶清清").x < centerOf("路瑶").x)
    }

    @Test fun clearScreenTakesTheNamesAway() {
        open(feed)
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("清屏").performClick()
        compose.waitUntil(10_000) { names().isEmpty() }
        compose.saveUiCapture("1973-feed-clear")
    }

    /** The 直播 channel plays rooms in the long player, turned sideways too. */
    @Test @Config(qualifiers = "zh-rCN-w844dp-h390dp-land-xhdpi") fun theLongPlayerHasThemWithItsControls() {
        val vm = open(listOf(card))
        assertTrue("${vm.remote}", vm.remote is RemoteState.LongPlayer)
        compose.saveUiCapture("1973-long-land")
        assertEquals(2, names().size)
    }

    @Test fun theLongPlayerHasThemUpright() {
        open(listOf(card))
        compose.saveUiCapture("1973-long-port")
        assertEquals(2, names().size)
    }

    /** A room of eight: a long name ends within its own part, over a bright picture too. */
    @Test fun aLongNameStaysInItsPart() {
        val eight = List(8) { i ->
            LiveGuest("live:$i", if (i % 3 == 0) "一个名字特别特别特别长的主播$i" else "主播$i", seat = LiveSeat(i % 4 * 0.25f, 0.19f + i / 4 * 0.25f, 0.25f, 0.25f))
        }
        val stage = DpSize(390.dp, 844.dp)
        val seats = seatGuests(eight, DpRect(0.dp, 75.dp, 390.dp, 768.dp), stage, floor = 844.dp * FEED_GUESTS_FLOOR)
        assertEquals(8, seats.seated.size)
        compose.setContent {
            Box(Modifier.size(stage.width, stage.height).background(Color(0xFF20222C))) {
                seats.seated.forEachIndexed { i, (_, at) ->
                    Box(Modifier.offset(at.left, at.top).size(at.width, at.height).background(listOf(Color(0xFFF2D9C9), Color(0xFF9DB7D5), Color(0xFFFFFFFF))[i % 3]))
                }
                LiveGuestTags(seats.seated, {}, Modifier.matchParentSize())
            }
        }
        compose.saveUiCapture("1973-eight-bright")
        val dp = compose.density.density
        names().forEachIndexed { i, tag ->
            val part = seats.seated[i].second
            assertTrue("$i: ${tag.boundsInRoot} leaves $part", tag.boundsInRoot.left / dp >= part.left.value - 0.5f && tag.boundsInRoot.right / dp <= part.right.value + 0.5f)
        }
    }
}
