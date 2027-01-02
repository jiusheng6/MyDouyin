package dev.margbug.mydouyin.tv.ui

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.Shader
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import coil3.ImageLoader
import coil3.decode.BitmapFactoryDecoder
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseSection
import dev.margbug.mydouyin.tv.ui.phone.PhoneCardStyle
import dev.margbug.mydouyin.tv.ui.phone.phoneBrowseSections
import dev.margbug.mydouyin.tv.ui.phone.phoneGridColumns
import java.io.ByteArrayOutputStream
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import okhttp3.mockwebserver.MockResponse
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1958: MyLive is two columns of rooms from the top, and a followed room off the air can be unfollowed. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h892dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneLiveGrid1958Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel
    @Volatile private var follows = listOf(
        room("bilibili:1", "跨年猪猪影院！", "Asaki大人", "B站", "独立游戏"),
        room("douyin:2", "木偶小猫", "饿思了", "抖音", ""),
        room("pandatv:3", "채인컴퍼니2기11회주차방지데이 오인혜X말랑채이X윤설X박하", "채인컴퍼니", "PandaTV", "506人气"),
        room("huya:4", "小芙星陪你一起跨年呀", "半糖织雪", "虎牙", "颜值 · 1.2万人气"),
        room("bilibili:21678026", "舰长有日历啦！~", "兔牙Sinar酱", "B站", "舞见", state = "offline"),
        room("douyu:6", "周末再播", "斗鱼老张", "斗鱼", "户外", state = "offline"),
    )

    private fun room(id: String, title: String, author: String, platform: String, sub: String, state: String = "live") = MediaCard(
        Mode.LIVE, id, title, subtitle = sub, author = author, isLive = state == "live",
        badge = "[$platform] ${if (state == "live") "直播中" else "未开播"}",
        extra = buildJsonObject {
            put("state", JsonPrimitive(state))
            put("followed", JsonPrimitive(true))
        },
    )

    private fun picture(hue: Float): ByteArray {
        val bitmap = Bitmap.createBitmap(320, 180, Bitmap.Config.ARGB_8888)
        val paint = Paint().apply {
            shader = LinearGradient(
                0f, 0f, 320f, 180f, android.graphics.Color.HSVToColor(floatArrayOf(hue, 0.35f, 0.95f)),
                android.graphics.Color.HSVToColor(floatArrayOf((hue + 50) % 360, 0.6f, 0.55f)), Shader.TileMode.CLAMP,
            )
        }
        Canvas(bitmap).drawRect(0f, 0f, 320f, 180f, paint)
        return ByteArrayOutputStream().also { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
    }

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/modes/live/channels" -> PhoneTestCore.json("""{"channels":[{"id":"live","title":"关注","kind":"live"},{"id":"rec_huya","title":"虎牙","kind":"live"}]}""")
                path == "/api/v1/modes/live/feed" -> {
                    val all = req.requestUrl!!.queryParameter("filter") == "follow=all"
                    val filter = FilterGroup("follow", "关注", listOf(FilterOption("live", "开播中"), FilterOption("all", "全部关注")))
                    val shown = follows.filter { all || it.isLive }
                        .mapIndexed { i, c -> c.copy(cover = core.server.url("/cover/${i * 55}.png").toString()) }
                    PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = shown, filters = listOf(filter))))
                }
                path == "/api/v1/play/interact" -> {
                    val r = CoreJson.decodeFromString(InteractRequest.serializer(), body)
                    if (!r.on) follows = follows.filterNot { it.id == r.id }
                    PhoneTestCore.json("""{"canFollow":true,"followed":${r.on}}""")
                }
                path.startsWith("/cover/") -> MockResponse().setHeader("Content-Type", "image/png")
                    .setBody(Buffer().write(picture(path.removePrefix("/cover/").removeSuffix(".png").toFloat())))
                else -> null
            }
        }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        core.stop()
    }

    private fun open() {
        vm = core.readyVm(Mode.LIVE)
        val http = vm.client!!.http
        core.setState<ImageLoader?>(vm, "imageLoader", ImageLoader.Builder(compose.activity).components {
            add(OkHttpNetworkFetcherFactory(callFactory = { http }))
            add(BitmapFactoryDecoder.Factory()) // Robolectric has no ImageDecoder
        }.build())
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { compose.onAllNodesWithText("木偶小猫").fetchSemanticsNodes().isNotEmpty() }
    }

    private fun showAllFollowed() {
        compose.onNodeWithText("全部关注").performClick()
        core.await { compose.onAllNodesWithText("舰长有日历啦！~").fetchSemanticsNodes().isNotEmpty() }
    }

    private fun settleCovers() = repeat(30) {
        Thread.sleep(20)
        compose.idleMain()
    }

    private fun top(text: String) = compose.onNodeWithText(text).getUnclippedBoundsInRoot().top
    private fun left(text: String) = compose.onNodeWithText(text).getUnclippedBoundsInRoot().left

    @Test fun roomsStandTwoAcrossFromTheTop() {
        open()
        compose.onNodeWithText("连看直播间").assertDoesNotExist()
        assertEquals("the first two share a row", top("跨年猪猪影院！"), top("木偶小猫"))
        assertTrue(left("木偶小猫") > left("跨年猪猪影院！") + 150.dp)
        assertEquals("the next row starts under the first", left("跨年猪猪影院！"), left(follows[2].title))
        assertTrue(top(follows[2].title) > top("跨年猪猪影院！"))
        assertTrue("the first row is at the top of the page", top("跨年猪猪影院！") < 320.dp)
        // The pill says it is on the air; the badge beside it only names the platform.
        compose.onNodeWithText("PandaTV").assertExists()
        compose.onNodeWithText("[PandaTV] 直播中").assertDoesNotExist()
        settleCovers()
        compose.saveUiCapture("1958-phone-live")
        showAllFollowed()
        settleCovers()
        compose.saveUiCapture("1958-phone-all-followed")
    }

    @Test fun tappingARoomOffTheAirOffersToUnfollowIt() {
        open()
        showAllFollowed()
        assertEquals(2, compose.onAllNodesWithText("未开播").fetchSemanticsNodes().size)
        compose.onNodeWithText("舰长有日历啦！~").performClick()
        core.await { compose.onAllNodesWithText("取消关注").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("仍要进入直播间").assertExists()
        compose.onNodeWithText("加入收藏").assertDoesNotExist()
        assertFalse("nothing was played", "/api/v1/play" in core.paths())
        compose.idleMain()
        compose.saveUiCapture("1958-phone-offline-sheet")
        compose.onNodeWithText("取消关注").performClick()
        core.await { compose.onAllNodesWithText("舰长有日历啦！~").fetchSemanticsNodes().isEmpty() }
        val sent = core.requests.single { it.first.requestUrl!!.encodedPath == "/api/v1/play/interact" }.second
            .let { CoreJson.decodeFromString(InteractRequest.serializer(), it) }
        assertEquals(InteractRequest(Mode.LIVE, "bilibili:21678026", InteractAction.FOLLOW, on = false), sent)
        compose.onNodeWithText("周末再播").assertExists()
    }

    @Test fun aRoomOnTheAirIsUnfollowedFromItsMenuAndATapStillPlaysIt() {
        open()
        compose.onNodeWithText("木偶小猫").performTouchInput { longClick() }
        core.await { compose.onAllNodesWithText("取消关注").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("取消关注").performClick()
        core.await { compose.onAllNodesWithText("木偶小猫").fetchSemanticsNodes().isEmpty() }
        compose.onNodeWithText("跨年猪猪影院！").performClick()
        core.await { "/api/v1/play" in core.paths() }
    }

    @Test @Config(qualifiers = "w1280dp-h800dp-land-xhdpi")
    fun aTabletFitsMoreAcross() {
        open()
        assertEquals(top("跨年猪猪影院！"), top(follows[2].title))
        showAllFollowed()
        settleCovers()
        compose.saveUiCapture("1958-tablet-all-followed")
    }

    @Test fun onlyMyLiveLosesItsBanner() {
        vm = core.readyVm(Mode.LIVE)
        val tab = ChannelTab("live", "关注", ChannelKind.LIVE)
        val grid = phoneBrowseSections(Mode.LIVE, tab, listOf(tab), FeedPage(items = follows), follows.size, false).single() as PhoneBrowseSection.Grid
        assertEquals(PhoneCardStyle.LIVE_ROOM to follows, grid.style to grid.items)
        assertEquals(2, phoneGridColumns(PhoneCardStyle.LIVE_ROOM, 380.dp))
        val bili = phoneBrowseSections(Mode.BILI, tab, listOf(tab), FeedPage(items = List(6) { MediaCard(Mode.BILI, "l$it", "房$it", isLive = true) }), 6, false)
        assertTrue(bili.first() is PhoneBrowseSection.Hero && bili[1] is PhoneBrowseSection.MultiLive)
    }
}
