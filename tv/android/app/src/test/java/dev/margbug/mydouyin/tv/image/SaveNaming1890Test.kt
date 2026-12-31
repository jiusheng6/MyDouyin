package dev.margbug.mydouyin.tv.image

import android.content.ContentUris
import android.provider.MediaStore.Images.Media
import android.provider.MediaStore.Video
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.phone.PhoneDynamicPostSheet
import dev.margbug.mydouyin.tv.ui.phone.PhoneSettingsScreen
import dev.margbug.mydouyin.tv.ui.runMain
import dev.margbug.mydouyin.tv.ui.saveUiCapture
import java.io.ByteArrayOutputStream
import java.io.File
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import okhttp3.mockwebserver.MockResponse
import okio.Buffer
import okio.ByteString.Companion.decodeBase64
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1890: saved videos, pictures and covers are named by a template the user sets. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class SaveNaming1890Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=".decodeBase64()!!
    private val mp4 = Buffer().writeInt(16).writeUtf8("ftypisom").writeInt(0x200).writeUtf8("moov").readByteString()

    @Before fun setUp() {
        core.start()
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/play" -> PhoneTestCore.json(CoreJson.encodeToString(tweet("own")))
                "/api/v1/image" -> MockResponse().addHeader("Connection", "close").setBody(Buffer().write(png))
                "/clip.mp4" -> MockResponse().addHeader("Connection", "close").setBody(Buffer().write(mp4))
                else -> null
            }
        }
        val resolver = shadowOf(RuntimeEnvironment.getApplication().contentResolver)
        resolver.setNextDatabaseIdForInserts(0)
        for (at in listOf(Media.EXTERNAL_CONTENT_URI, Video.Media.EXTERNAL_CONTENT_URI)) {
            (1L..8L).forEach { resolver.registerOutputStream(ContentUris.withAppendedId(at, it), ByteArrayOutputStream()) }
        }
    }

    @After fun tearDown() = core.stop()

    private fun savedNames() = shadowOf(RuntimeEnvironment.getApplication().contentResolver).insertStatements
        .map { it.contentValues.getAsString(Media.DISPLAY_NAME) }

    private val post = SavedPost("抖音", "热可可", "keke", "看日落", "694", "2021-04-11")

    @Test fun theTemplateFillsItsTagsAndNumbersSeveralPictures() {
        val default = SaveNaming()
        assertEquals("抖音_热可可_keke_看日落", default.name(post))
        assertEquals("抖音_热可可_keke_看日落_封面", default.name(post, cover = true))
        assertEquals(listOf("抖音_热可可_keke_看日落_1", "抖音_热可可_keke_看日落_2"), List(2) { default.name(post, it, 2) })
        assertEquals("2021-04-11 694 (2) {nope}", SaveNaming("{date} {id} ({index}) {nope}").name(post, 1, 3))
        assertEquals("an empty template is the default", "抖音_热可可_keke_看日落", SaveNaming(" ").name(post))
        assertEquals("a missing part leaves no gap", "抖音_看日落", default.name(post.copy(author = "", authorId = "")))
        assertTrue(SaveNaming("{author}").name(post.copy(author = "//")).startsWith("MyDouyin_"))
    }

    @Test fun whatAFileNameCannotHoldIsLeftOut() {
        val name = SaveNaming().name(post.copy(author = "a/b\\c:d*e", title = "行一\n行二?\"<x>|\u202E #话题\u0000"))
        assertEquals("抖音_a b c d e_keke_行一 行二 x 话题", name)
        val long = SaveNaming(titleMax = 60).name(post.copy(author = "名".repeat(40), title = "🌊".repeat(80)), 11, 12)
        assertTrue("${long.toByteArray().size} bytes", long.toByteArray().size <= 230)
        assertTrue(long.endsWith("_12"))
        assertEquals("no character is cut in half", long, String(long.toByteArray()))
    }

    @Test fun aLongDescriptionEndsAtAPause() {
        assertEquals("短的，全部保留。", shortTitle("短的，全部保留。", 10))
        assertEquals("马上夏天了，终于到了", shortTitle("马上夏天了，终于到了，不靠颜值比拼的时候", 14))
        assertEquals("马上夏天了 终于到了", shortTitle("马上夏天了 终于到了 不靠颜值比拼的时候", 14))
        assertEquals("第一行字", shortTitle("第一行字\n第二行一直写下去没有停顿", 10))
        assertEquals("Hello wide", shortTitle("Hello wide world again", 14))
        assertEquals("without a pause it is cut", "一二三四五六七八九十", shortTitle("一二三四五六七八九十十一十二", 10))
        assertEquals("a pause at the very start is none", "哈，一二三四五六七八", shortTitle("哈，一二三四五六七八九十十一", 10))
        assertEquals("a number is not broken", "价格只要一共一3.5", shortTitle("价格只要一共一3.5元起步价", 10))
    }

    @Test fun aSecondFileOfTheSameNameIsNumbered() {
        val dir = File(RuntimeEnvironment.getApplication().cacheDir, "names").apply { mkdirs() }
        assertEquals(listOf("a.mp4", "a (1).mp4", "a (2).mp4"), List(3) { newFile(dir, "a", "mp4").name })
    }

    private val timeline = Mode.of("some-timeline")

    private fun tweet(session: String) = PlaySession(
        session, timeline, "1612", title = "试试水", author = "Yellow FQ", authorId = "davidella5",
        streamUrl = core.server.url("/clip.mp4").toString(), streamType = "mp4",
    )

    /** 推特 is a plugin of posts like any other: its video takes the handle its card carries. */
    @Test fun aTimelinePluginsVideoIsNamedByTheTemplate() {
        val vm = core.readyVm(Mode.DOUYIN)
        compose.runMain {
            vm.updateSaveNaming(SaveNaming("{author}(@{author_id})_{title}"))
            vm.playOrigin = MediaCard(timeline, "1612", "试试水", author = "Yellow FQ", authorId = "44", extra = buildJsonObject { put("authorHandle", "@davidella5") })
            vm.playback.applyOpenedState(tweet("on-screen"), PlayRequest(timeline, "1612"), startAtSec = 0)
            vm.savePost(tweet("on-screen"))
        }
        core.await { vm.toast?.message?.startsWith("已保存视频") == true }
        assertEquals(listOf("Yellow FQ(@davidella5)_试试水.mp4"), savedNames())
        compose.runMain { vm.playback.close() }
    }

    /** The post's own button saves them all, numbered. */
    @Test fun aTimelinePluginsPicturesAreNumbered() {
        val vm = core.readyVm(Mode.DOUYIN)
        val images = List(2) { core.server.url("/api/v1/image?source=x&url=$it").toString() }
        val card = MediaCard(timeline, "1613", "试试水", author = "Yellow FQ", authorId = "davidella5", extra = buildJsonObject {
            put("dynamicType", "draw"); put("text", "试试水"); putJsonArray("images") { images.forEach { add(it) } }
        })
        compose.setContent { PhoneDynamicPostSheet(vm) }
        compose.runMain { vm.openDynamicPost(card) }
        compose.idle()
        compose.onNodeWithText("保存全部 2 张图片").performClick()
        core.await { vm.toast?.message == "已保存 2/2 张图片到相册" }
        assertEquals(List(2) { "${timeline.fallbackLabel}_Yellow FQ_davidella5_试试水_${it + 1}.png" }, savedNames())
        // One picture alone keeps the number it has in the post.
        compose.runMain { vm.downloadImages(listOf(images[1]), vm.savedPost(card), images) }
        core.await { savedNames().size == 3 }
        assertTrue(savedNames().last().endsWith("_2.png"))
    }

    @Test fun settingsEditTheTemplateWithAPreview() {
        val vm = core.readyVm(Mode.DOUYIN)
        compose.setContent { PhoneSettingsScreen(vm) }
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(hasText("保存文件命名"))
        compose.idle()
        compose.saveUiCapture("1890-settings-entry")
        compose.onNodeWithText("保存文件命名").performClick()
        compose.idle()
        compose.onNodeWithText("推特_Yellow FQ_davidella5_试试水_2.jpg").assertExists()
        compose.onNodeWithText("抖音_热可可_rekeke2021_马上夏天了，终于到了不靠颜值比拼的时候了！今天带大家去海边看日落.mp4").assertExists()
        compose.saveUiCapture("1890-settings-naming")

        compose.onNodeWithText("{date}").performClick()
        compose.idle()
        assertEquals("{platform}_{author}_{author_id}_{title}_{date}", vm.saveNaming.template)
        compose.onNodeWithText("推特_Yellow FQ_davidella5_试试水_2026-12-30_2.jpg").assertExists()
        compose.onNode(hasScrollToNodeAction()).performScrollToNode(hasText("60 字"))
        compose.idle()
        compose.saveUiCapture("1890-settings-naming-bottom")
        compose.onNodeWithText("20 字").performClick()
        compose.idle()
        assertEquals("kept for the next start", vm.saveNaming, core.readyVm(Mode.DOUYIN).saveNaming)

        compose.onNode(hasScrollToNodeAction()).performScrollToNode(hasText("恢复默认"))
        compose.onNodeWithText("恢复默认").performClick()
        compose.idle()
        assertEquals(SaveNaming(), vm.saveNaming)
    }

    private fun androidx.compose.ui.test.junit4.ComposeTestRule.idle() = waitForIdle()
}
