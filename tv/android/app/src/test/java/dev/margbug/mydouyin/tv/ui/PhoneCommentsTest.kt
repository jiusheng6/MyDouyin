package dev.margbug.mydouyin.tv.ui

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentLikeResult
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CommentReply
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.AutoTranslateSwitch
import dev.margbug.mydouyin.tv.ui.phone.CommentRow
import dev.margbug.mydouyin.tv.ui.phone.CommentScope
import dev.margbug.mydouyin.tv.ui.phone.CommentThread
import dev.margbug.mydouyin.tv.ui.phone.CommentsController
import dev.margbug.mydouyin.tv.ui.phone.PhoneCommentsSheet
import dev.margbug.mydouyin.tv.ui.phone.commentRows
import dev.margbug.mydouyin.tv.ui.phone.commentTargetFor
import dev.margbug.mydouyin.tv.ui.phone.deleteEmoteBackward
import dev.margbug.mydouyin.tv.ui.phone.douyinCommentTime
import dev.margbug.mydouyin.tv.ui.phone.insertEmote
import dev.margbug.mydouyin.tv.ui.phone.orderComments
import dev.margbug.mydouyin.tv.ui.phone.orderReplyRows
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneCommentsTest {
    @get:Rule val compose = createComposeRule()

    private lateinit var server: MockWebServer
    private val posts = CopyOnWriteArrayList<String>()
    private val likes = CopyOnWriteArrayList<String>()
    @Volatile private var likeFails = false
    @Volatile private var translateFails = false
    @Volatile private var heldBack = false

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/modes/douyin/comments" -> if (request.method == "POST") {
                        posts += request.body.readUtf8()
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(Comment("mine", author = "我", text = "新评论")))
                    } else {
                        val page = CommentPage(
                            items = listOf(
                                Comment("a", author = "甲", text = "普通评论", likeCount = 3),
                                Comment("b", author = "乙", text = "置顶评论", likeCount = 1, pinned = true, replyCount = 4,
                                    replies = listOf(CommentReply("丙", "楼中楼", id = "b1"))),
                            ),
                            canPost = true,
                            canLike = true,
                            total = 2,
                        )
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(page))
                    }
                    "/api/v1/modes/douyin/comments/like" -> {
                        likes += request.body.readUtf8()
                        if (likeFails) MockResponse().addHeader("Connection", "close").setResponseCode(500).setBody("""{"code":"upstream","message":"点赞失败"}""")
                        else MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentLikeResult(liked = true)))
                    }
                    "/api/v1/modes/youtube/comments" -> MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(
                        if (url.queryParameter("id") == "uncounted") {
                            val from = url.queryParameter("cursor").orEmpty().toIntOrNull() ?: 0
                            CommentPage(List(20) { Comment("c${from + it}", text = "t") }, nextCursor = if (from == 0) "20" else "", hasMore = from == 0)
                        } else if (url.queryParameter("replyId") == null) CommentPage(items = listOf(
                            Comment("en", text = "So good", replyCount = 1, translatable = true),
                            Comment("zh", text = "真不错", likeCount = 7),
                        )) else CommentPage(items = listOf(Comment("en1", text = "Agreed", translatable = true))),
                    ))
                    "/api/v1/modes/youtube/comments/translate" -> {
                        val text = request.body.readUtf8()
                        if (translateFails) MockResponse().addHeader("Connection", "close").setResponseCode(502).setBody("""{"error":{"code":"upstream","message":"翻译服务暂不可用"}}""")
                        else MockResponse().addHeader("Connection", "close").setBody("""{"texts":["${if ("Agreed" in text) "同意" else "太棒了"}"]}""")
                    }
                    "/api/v1/modes/tiktok/comments" ->
                        if (heldBack) MockResponse().addHeader("Connection", "close").setResponseCode(503).setBody(
                            """{"error":{"code":"need_verify","message":"TikTok 要求先完成验证","action":"retry",""" +
                                """"verify":{"pageUrl":"https://www.tiktok.com/explore","probeUrl":"https://www.tiktok.com/api/comment/list/?aweme_id=v1"}}}""",
                        )
                        else MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(Comment("t", text = "hello")))))
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After fun tearDown() = server.shutdown()

    @Test fun pinnedLeadsAndRepliesShowInlineWithExpandLine() {
        val items = listOf(Comment("a", likeCount = 3), Comment("b", likeCount = 9), Comment("p", likeCount = 0, pinned = true))
        assertEquals(listOf("p", "b", "a"), orderComments(items, byTime = false).map { it.id })
        assertEquals(listOf("p", "a", "b"), orderComments(items, byTime = true).map { it.id })

        val root = Comment("r", replyCount = 3, replies = listOf(CommentReply("x", "一", id = "r1")))
        val rows = commentRows(listOf(root), CommentThread())
        assertEquals(listOf("c:r", "r:r:r1", "x:r"), rows.map { it.key })
        assertEquals(CommentRow.Controls("r", "展开更多", canCollapse = true), rows.last())
        val collapsed = commentRows(listOf(root), CommentThread(collapsed = setOf("r")))
        assertEquals(CommentRow.Controls("r", "展开 3 条回复", canCollapse = false), collapsed.last())
    }

    @Test fun emoteKeysTypeAtTheCaretAndDeleteWholeEmotes() {
        val typed = insertEmote(TextFieldValue("好看", TextRange(1)), "[赞]")
        assertEquals("好[赞]看", typed.text)
        assertEquals(TextRange(4), typed.selection)
        assertEquals("好看", deleteEmoteBackward(typed).text)
        assertEquals("好", deleteEmoteBackward(TextFieldValue("好😀", TextRange(3))).text)
    }

    @Test fun hongguoCommentsOpenOnTheEpisodeTab() {
        val session = PlaySession("s", Mode.HONGGUO, "series1", streamUrl = "", episodes = listOf(Episode(0, "ep1"), Episode(1, "ep2")), currentEpisodeIndex = 1)
        val target = commentTargetFor(session)
        assertTrue(target.hasEpisodeTab)
        assertEquals(2, target.episodeNumber)
        assertEquals("series1:ep2", target.idFor(CommentScope.EPISODE))
        assertEquals("series1", target.idFor(CommentScope.SERIES))
        assertEquals(false, commentTargetFor(session.copy(source = Mode.DOUYIN)).hasEpisodeTab)
    }

    @Test fun sheetLikesOptimisticallyRollsBackCopiesAllAndPosts() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        val messages = CopyOnWriteArrayList<String>()
        lateinit var controller: CommentsController
        compose.setContent {
            val scope = rememberCoroutineScope()
            controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.DOUYIN, "v1", streamUrl = "")), onMessage = { messages += it })
            }
            PhoneCommentsSheet(controller, core) {}
        }
        waitFor { compose.onAllNodes(hasText("普通评论")).fetchSemanticsNodes().isNotEmpty() }
        // Pinned first even though it has fewer likes; replies start collapsed like iOS until tapped.
        compose.onNodeWithText("展开 4 条回复").assertExists().performClick()
        compose.onNodeWithText("楼中楼").assertExists()
        compose.onNodeWithText("展开更多").assertExists()
        compose.onNodeWithText("收起").performClick()
        compose.onNodeWithText("展开 4 条回复").assertExists()

        likeFails = true
        compose.runOnIdle {
            controller.toggleLike("a")
            assertEquals(true, controller.thread.items.first { it.id == "a" }.liked)
        }
        waitFor { controller.thread.items.first { it.id == "a" }.liked.not() }
        assertEquals(3L, controller.thread.items.first { it.id == "a" }.likeCount)
        likeFails = false
        compose.runOnIdle { controller.toggleLike("a") }
        waitFor { controller.thread.items.first { it.id == "a" }.liked }
        assertEquals(4L, controller.thread.items.first { it.id == "a" }.likeCount)

        val row = compose.onNodeWithText("普通评论")
        row.performTouchInput { down(center) }
        compose.mainClock.advanceTimeBy(1_000)
        row.performTouchInput { up() }
        compose.onNodeWithText("复制全部评论").performTouchInput { click() }
        val clipboard = RuntimeEnvironment.getApplication().getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val copied = clipboard.primaryClip?.getItemAt(0)?.text?.toString().orEmpty()
        assertTrue(copied, copied.startsWith("乙：置顶评论\n\n甲：普通评论"))

        compose.onNodeWithContentDescription("评论输入框").performTextInput("新评论")
        compose.onNode(hasText("发送") and hasClickAction()).performClick()
        waitFor { posts.isNotEmpty() && compose.onAllNodes(hasText("新评论")).fetchSemanticsNodes().isNotEmpty() }
        assertTrue(posts.single(), posts.single().contains("\"text\":\"新评论\""))
        assertTrue(messages.contains("评论已发布"))
    }

    /** #2017: a heart is a button only where the site takes the like; a reply's says it is one. */
    @Test fun heartsAreButtonsOnlyWhereTheSiteTakesALike() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        var mode by mutableStateOf(Mode.DOUYIN)
        compose.setContent {
            val scope = rememberCoroutineScope()
            val controller = androidx.compose.runtime.remember(mode) {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", mode, "v1", streamUrl = "")))
            }
            PhoneCommentsSheet(controller, core) {}
        }
        fun hearts() = compose.onAllNodes(hasContentDescription("点赞评论")).fetchSemanticsNodes().size
        waitFor { hearts() == 2 }
        compose.onNodeWithText("展开 4 条回复").performClick()
        compose.onAllNodes(hasContentDescription("点赞评论"))[1].performClick()
        waitFor { likes.isNotEmpty() }
        assertEquals("""{"id":"v1","commentId":"b1","like":true,"reply":true}""", likes.single())

        mode = Mode.YOUTUBE
        waitFor { compose.onAllNodes(hasText("真不错")).fetchSemanticsNodes().isNotEmpty() }
        assertEquals(0, hearts())
        compose.onNodeWithText("7").assertExists()
    }

    /** #1605: a foreign comment or reply turns Chinese in place and back; a Chinese one offers nothing. */
    @Test fun foreignCommentsAndRepliesTranslateInPlaceAndBack() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        compose.setContent {
            val scope = rememberCoroutineScope()
            val controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.YOUTUBE, "v1", streamUrl = "")))
            }
            PhoneCommentsSheet(controller, core) {}
        }
        fun shown(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().size
        waitFor { shown("So good") == 1 && shown("真不错") == 1 }
        assertEquals("only the foreign comment", 1, shown("翻译"))

        translateFails = true
        compose.onNodeWithText("翻译").performClick()
        waitFor { shown("翻译失败，重试") == 1 }
        translateFails = false
        compose.onNodeWithText("翻译失败，重试").performClick()
        waitFor { shown("太棒了") == 1 && shown("So good") == 0 }
        compose.onNodeWithText("查看原文").performClick()
        compose.onNodeWithText("So good").assertExists()

        compose.onNodeWithText("翻译").performClick()
        compose.onNodeWithText("太棒了").assertExists()
        compose.onNodeWithText("展开 1 条回复").performClick()
        waitFor { shown("Agreed") == 1 }
        compose.onNodeWithText("翻译").performClick()
        waitFor { shown("同意") == 1 }
        assertEquals(2, shown("查看原文"))
    }

    /** #1651: with 自动翻译 on, the foreign comments, and replies once open, are Chinese without a tap, and back when it goes off. */
    @Test fun autoTranslateShowsForeignCommentsInChinese() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        val auto = object : AutoTranslateSwitch { override var on by mutableStateOf(false) }
        compose.setContent {
            val scope = rememberCoroutineScope()
            val controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.YOUTUBE, "v1", streamUrl = "")), autoTranslate = auto)
            }
            PhoneCommentsSheet(controller, core) {}
        }
        fun shown(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().size
        waitFor { shown("So good") == 1 }
        compose.onNodeWithText("自动翻译").performClick()
        waitFor { shown("太棒了") == 1 && shown("So good") == 0 }
        compose.onNodeWithText("展开 1 条回复").performClick()
        waitFor { shown("同意") == 1 }
        compose.onNodeWithText("自动翻译").performClick()
        waitFor { shown("So good") == 1 && shown("Agreed") == 1 }
    }

    /** #1863: a first page that names no total and has more after it is not the whole count. */
    @Test fun firstPageWithoutATotalDoesNotFixTheCount() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        val target = commentTargetFor(PlaySession("s", Mode.YOUTUBE, "uncounted", streamUrl = ""))
        lateinit var plain: CommentsController
        lateinit var seeded: CommentsController
        compose.setContent {
            val scope = rememberCoroutineScope()
            plain = androidx.compose.runtime.remember { CommentsController(core, scope, target) }
            seeded = androidx.compose.runtime.remember { CommentsController(core, scope, target.copy(seedCount = 500)) }
        }
        fun load(reset: Boolean, items: Int) {
            compose.runOnIdle { listOf(plain, seeded).forEach { it.load(CommentScope.SERIES, reset) } }
            waitFor { plain.thread.items.size == items && seeded.thread.items.size == items }
        }
        load(reset = true, items = 20)
        assertEquals(0L, plain.thread.total)
        assertEquals(500L, seeded.countFor(CommentScope.SERIES))
        load(reset = false, items = 40)
        assertEquals(40L, plain.countFor(CommentScope.SERIES))
        assertEquals(500L, seeded.countFor(CommentScope.SERIES))
    }

    /** #1616: TikTok holding back the comments themselves is passed on the phone, which then loads them. */
    @Test fun heldBackCommentsOfferVerificationAndLoadOncePassed() {
        heldBack = true
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        val asked = CopyOnWriteArrayList<Mode>()
        compose.setContent {
            val scope = rememberCoroutineScope()
            val controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.TIKTOK, "v1", streamUrl = "")))
            }
            PhoneCommentsSheet(controller, core, onVerify = { mode, _, retry ->
                asked += mode
                heldBack = false
                retry()
            }) {}
        }
        fun shown(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().size
        waitFor { shown("去验证") == 1 }
        compose.onNodeWithText("去验证").performClick()
        waitFor { shown("hello") == 1 }
        assertEquals(listOf(Mode.TIKTOK), asked.toList())
    }

    @Test fun douyinCommentTimeFormatsLikeIos() {
        val cal = java.util.Calendar.getInstance().apply { set(2026, java.util.Calendar.DECEMBER, 16, 12, 0, 0) }
        val now = cal.timeInMillis
        assertEquals("今天 09:30", douyinCommentTime("2026-12-16 09:30", now))
        assertEquals("昨天 21:15", douyinCommentTime("2026-12-15 21:15", now))
        assertEquals("11-05", douyinCommentTime("2026-11-05 03:46", now))
        assertEquals("2025-11-05", douyinCommentTime("2025-11-05 03:46", now))
        assertEquals("3小时前", douyinCommentTime("3小时前", now))
    }

    @Test fun orderReplyRowsNestsByReplyToReplyId() {
        fun rep(id: String, parent: String = "") = CommentReply(id = id, author = id, text = id, replyToReplyId = parent)
        val ordered = orderReplyRows(listOf(
            rep("a"), rep("b", "a"), rep("c", "b"), rep("d", "a"), rep("e", "missing"), rep("f", "b"),
        ))
        assertEquals(listOf("a", "b", "c", "f", "d", "e"), ordered.map { it.reply.id })
        assertEquals(listOf(0, 1, 2, 2, 1, 0), ordered.map { it.depth })
        assertTrue(orderReplyRows(emptyList()).isEmpty())

        val cyclic = orderReplyRows(listOf(rep("x", "y"), rep("y", "x"), rep("z", "z")))
        assertEquals(3, cyclic.size)
        assertEquals(0, cyclic.first { it.reply.id == "z" }.depth)
    }

    private fun waitFor(condition: () -> Boolean) {
        compose.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            condition()
        }
    }
}
