package dev.margbug.mydouyin.tv.image

import dev.margbug.mydouyin.tv.ui.runMain
import android.content.ContentUris
import android.media.ExifInterface
import android.os.Environment
import android.provider.MediaStore.Images.Media
import android.provider.MediaStore.Video
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.SessionPhoto
import dev.margbug.mydouyin.tv.player.DockAction
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.drawerTabs
import dev.margbug.mydouyin.tv.player.shortFeedButtons
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ChannelPane
import dev.margbug.mydouyin.tv.ui.ContextMenuModal
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.FeedState
import dev.margbug.mydouyin.tv.ui.FullscreenImageOverlay
import dev.margbug.mydouyin.tv.core.ToastLevel
import androidx.compose.runtime.mutableStateOf
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.buildContextMenu
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.OutputStream
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import okio.ByteString.Companion.decodeBase64
import okio.ByteString.Companion.decodeHex
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w360dp-h740dp-port-xhdpi")
class CoverDownloadTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val app get() = RuntimeEnvironment.getApplication()
    private val png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=".decodeBase64()!!
    private val mp4 = Buffer().writeInt(16).writeUtf8("ftypisom").writeInt(0x200).writeUtf8("moov").readByteString()
    private val path = "/api/v1/image?source=bili&url=https%3A%2F%2Fi0.hdslb.com%2Fposter.jpg"

    private fun MockWebServer.client() = CoreClient(CoreEndpoint(apiBaseUrl = url("/").toString(), token = "fixture"))

    private fun MockWebServer.viewModel(): AppViewModel {
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        compose.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.core != CoreUi.Starting
        }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, client())
        }
        return vm
    }

    @Test
    @Config(sdk = [28])
    fun phoneLongPressDownloadsOnlyTheSelectedCoverToAppPictures() {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody(Buffer().write(png)))
            val vm = server.viewModel()
            val card = MediaCard(Mode.BILI, "BV1", title = "示例视频", badge = "高清", cover = "https://i0.hdslb.com/poster.jpg")
            vm.onCardFocused(card.copy(cover = "  "), "empty")
            assertFalse(buildContextMenu(vm, RemoteState.BrowseContent).actions.any { it.id == "download_cover" })
            val tab = ChannelTab("videos", "视频")
            vm.feeds[vm.feedKey(vm.mode, tab.id)] = FeedState(load = Load.Ready(FeedPage(items = listOf(card))))
            compose.setContent {
                CompositionLocalProvider(LocalIsTv provides false) {
                    ChannelPane(vm, tab)
                    (vm.remote as? RemoteState.Modal)?.let { ContextMenuModal(vm, it.returnTo) }
                }
            }
            compose.onNode(hasText(card.badge) and hasClickAction()).performTouchInput { longClick() }
            compose.runMain { assertTrue(vm.remote is RemoteState.Modal) }
            compose.onNode(hasText("下载封面", substring = true) and hasClickAction()).performClick()
            compose.waitUntil(60_000) {
                ShadowLooper.idleMainLooper()
                vm.toast?.message?.startsWith("已保存封面：") == true
            }
            assertEquals(RemoteState.BrowseContent, vm.remote)
            val file = File(vm.toast!!.message.substringAfter('：'))
            assertEquals(app.getExternalFilesDir(Environment.DIRECTORY_PICTURES), file.parentFile)
            assertEquals("png", file.extension)
            assertArrayEquals(png.toByteArray(), file.readBytes())
            val request = requireNotNull(server.takeRequest(1, TimeUnit.SECONDS))
            assertEquals("/api/v1/image", request.requestUrl!!.encodedPath)
            assertEquals(card.cover, request.requestUrl!!.queryParameter("url"))
            assertEquals("bili", request.requestUrl!!.queryParameter("source"))
            assertTrue(request.getHeader("Authorization") != null)
            assertEquals(1, server.requestCount)
        }
    }

    @Test
    fun tvMenuSavesFocusedCardThroughRelativeCoreUrl() {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody(Buffer().write(png)))
            val vm = server.viewModel()
            val output = ByteArrayOutputStream()
            shadowOf(app.contentResolver).apply {
                setNextDatabaseIdForInserts(0)
                registerOutputStream(ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, 1), output)
            }
            val card = MediaCard(Mode.BILI, "BV2", title = "电视选中项", cover = path)
            compose.setContent {
                CompositionLocalProvider(LocalIsTv provides true) {
                    (vm.remote as? RemoteState.Modal)?.let { ContextMenuModal(vm, it.returnTo) }
                }
            }
            compose.runMain {
                vm.intent(UiIntent.FocusedContent)
                vm.onCardFocused(card, "video/2")
                vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
            }
            compose.onNode(hasText("下载封面", substring = true) and hasClickAction()).performClick()
            compose.waitUntil(60_000) {
                ShadowLooper.idleMainLooper()
                vm.toast?.message?.startsWith("已保存封面：Pictures/MyDouyin/") == true
            }
            assertEquals(path, server.takeRequest(1, TimeUnit.SECONDS)?.path)
            assertArrayEquals(png.toByteArray(), output.toByteArray())
            assertEquals(RemoteState.BrowseContent, vm.remote)
        }
    }

    /** Saves [playing] from the player, the core playing [saved] for it; the toast and what the album got, by name. */
    private fun savePost(playing: PlaySession, saved: (MockWebServer) -> PlaySession, seen: MutableList<String>, addMusic: AddMusic = { _, _, _, _ -> error("no music") }): Pair<String, Map<String, ByteArray>> =
        MockWebServer().use { server ->
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    val path = request.requestUrl!!.encodedPath
                    seen += "${request.method} $path" + if (path == "/api/v1/play") " " + CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8()).let { it.id + "@" + it.quality } else ""
                    val reply = MockResponse().addHeader("Connection", "close")
                    return when {
                        request.method == "DELETE" -> reply.setBody("{}")
                        path == "/api/v1/play" -> reply.setBody(CoreJson.encodeToString(PlaySession.serializer(), saved(server)))
                        path == "/api/v1/image" -> reply.setBody(Buffer().write(png))
                        path == "/clip.mp4" -> reply.setBody(Buffer().write(mp4))
                        else -> reply.setResponseCode(403)
                    }
                }
            }
            val resolver = shadowOf(app.contentResolver)
            resolver.setNextDatabaseIdForInserts(0)
            val outputs = List(8) { ByteArrayOutputStream() }
            outputs.forEachIndexed { i, out ->
                for (at in listOf(Media.EXTERNAL_CONTENT_URI, Video.Media.EXTERNAL_CONTENT_URI)) resolver.registerOutputStream(ContentUris.withAppendedId(at, i + 1L), out)
            }
            val vm = server.viewModel()
            compose.runMain {
                vm.playback.applyOpenedState(playing, PlayRequest(Mode.DOUYIN, playing.id), startAtSec = 0)
                assertTrue(canSavePost(playing))
                vm.savePost(playing, addMusic)
            }
            compose.waitUntil(60_000) {
                ShadowLooper.idleMainLooper()
                vm.toast?.message?.let { it.startsWith("已保存") || it.startsWith("保存失败") } == true
            }
            val files = resolver.insertStatements.mapIndexed { i, insert ->
                val v = insert.contentValues
                assertEquals(if (v.getAsString(Media.MIME_TYPE) == "video/mp4") Video.Media.EXTERNAL_CONTENT_URI else Media.EXTERNAL_CONTENT_URI, insert.uri)
                v.getAsString(Media.RELATIVE_PATH) + "/" + v.getAsString(Media.DISPLAY_NAME).replace(Regex("""\d{10,}"""), "T") to outputs[i].toByteArray()
            }.toMap()
            assertEquals("each is published once whole", files.size, resolver.updateStatements.size)
            vm.toast!!.message to files
        }

    /** #1761: a 抖音 video is saved in the quality on screen, through a play of its own that is closed after. */
    @Test
    fun aDouyinVideoIsSavedAsTheMp4ItPlays() {
        val seen = CopyOnWriteArrayList<String>()
        val playing = PlaySession(
            "on-screen", Mode.DOUYIN, "v1", title = "看日落/海边", author = "热可可", authorId = "sec", streamUrl = "http://127.0.0.1:1/v1.mp4",
            qualities = listOf(QualityOption("智能"), QualityOption("1080P", active = true)),
        )
        val (toast, files) = savePost(playing, { playing.copy(sessionId = "own", streamUrl = it.url("/clip.mp4").toString()) }, seen)
        assertEquals(setOf("Movies/MyDouyin/抖音_热可可_sec_看日落 海边.mp4"), files.keys)
        assertArrayEquals(mp4.toByteArray(), files.values.single())
        assertTrue(toast, toast.startsWith("已保存视频：Movies/MyDouyin/"))
        assertEquals(listOf("POST /api/v1/play v1@1080P", "GET /clip.mp4", "DELETE /api/v1/play/own"), seen.toList())
    }

    /** #1837: a 实况 picture is saved as one Motion Photo, its clip under the post's music last in the file; one without a clip stays still. */
    @Test
    fun aLivePostIsSavedAsMotionPhotos() {
        val playing = PlaySession("on-screen", Mode.DOUYIN, "n1", streamUrl = "http://127.0.0.1:1/music.mp3", photos = listOf(SessionPhoto(path)))
        val (toast, files) = savePost(playing, { server ->
            val still = SessionPhoto(server.url(path).toString())
            playing.copy(
                sessionId = "own", streamUrl = server.url("/clip.mp4").toString(),
                photos = listOf(still.copy(liveUrl = server.url("/clip.mp4").toString()), still, still.copy(liveUrl = server.url("/gone.mp4").toString())),
            )
        }, CopyOnWriteArrayList()) { _, clip, music, out -> out.writeBytes(clip.readBytes() + music.readBytes()) }
        assertEquals(
            listOf("Pictures/MyDouyin/抖音_1MP.jpg", "Pictures/MyDouyin/抖音_2.png", "Pictures/MyDouyin/抖音_3.png"),
            files.keys.toList(),
        )
        val motion = files.values.first()
        val clip = mp4.toByteArray() + mp4.toByteArray()
        assertArrayEquals("the clip ends the file", clip, motion.takeLast(clip.size).toByteArray())
        val xmp = motion.decodeToString()
        assertTrue(xmp.contains("""GCamera:MotionPhoto="1"""") && xmp.contains("""Item:Semantic="MotionPhoto" Item:Length="${clip.size}""""))
        val exif = ExifInterface(ByteArrayInputStream(motion))
        assertTrue(exif.getAttribute(ExifInterface.TAG_USER_COMMENT).orEmpty().contains("oplus_"))
        assertEquals("已保存 3 张图片到相册，其中 1 张动态照片；1 张实况没能存成动态", toast)
        assertFalse("a live room is not a post", canSavePost(playing.copy(isLive = true)))
        assertFalse("other platforms have 离线下载", canSavePost(playing.copy(source = Mode.BILI)))
        val note = PlaySession("s", Mode.of("xhs"), "v1", streamUrl = "http://127.0.0.1:1/v.mp4")
        assertTrue("a plugin's post (#1776)", canSavePost(note, ModeInfo(note.source, isPlugin = true, layout = "waterfall")))
        assertFalse("one in pieces is no single file", canSavePost(note.copy(streamType = "hls"), ModeInfo(note.source, isPlugin = true, layout = "waterfall")))
        assertFalse("a film plugin", canSavePost(note, ModeInfo(note.source, isPlugin = true)))
    }

    @Test
    fun galleryUsesImageBytesAndPublishesAfterWriting() {
        MockWebServer().use { server ->
            val client = server.client()
            assertEquals(server.url(path), client.resolveCoverUrl(path))
            assertEquals(server.url(path), client.resolveCoverUrl(server.url(path).toString()))
            val resolver = shadowOf(app.contentResolver)
            val images = listOf(
                Triple("png", "image/png", png),
                Triple("jpg", "image/jpeg", "ffd8ffe000104a46494600010100ffd9".decodeHex()),
                Triple("webp", "image/webp", "524946461c000000574542505650384c0f0000002f03c000000710e58ffe0722a2ff0100".decodeHex()),
            )
            images.forEachIndexed { index, (ext, mime, bytes) ->
                resolver.setNextDatabaseIdForInserts(index)
                val output = ByteArrayOutputStream()
                val uri = ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, index + 1L)
                resolver.registerOutputStream(uri, output)
                server.enqueue(MockResponse().addHeader("Connection", "close").setHeader("Content-Type", "application/octet-stream").setBody(Buffer().write(bytes)))
                val saved = saveImage(app, client, path)
                val values = resolver.insertStatements.last().contentValues
                assertEquals("Pictures/MyDouyin", values.getAsString(Media.RELATIVE_PATH))
                assertEquals(mime, values.getAsString(Media.MIME_TYPE))
                assertEquals("Pictures/MyDouyin/" + values.getAsString(Media.DISPLAY_NAME), saved)
                assertTrue(saved.endsWith(".$ext"))
                assertEquals(1, values.getAsInteger(Media.IS_PENDING))
                assertArrayEquals(bytes.toByteArray(), output.toByteArray())
                assertEquals(0, resolver.updateStatements.last().contentValues.getAsInteger(Media.IS_PENDING))
            }
        }
    }

    @Test
    fun badResponsesLeaveNoGalleryEntryAndFailedWriteRemovesPendingRow() {
        MockWebServer().use { server ->
            val client = server.client()
            val resolver = shadowOf(app.contentResolver)
            server.enqueue(MockResponse().addHeader("Connection", "close").setResponseCode(403))
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody("not a cover"))
            repeat(2) { assertThrows(IllegalStateException::class.java) { saveImage(app, client, path) } }
            assertTrue(resolver.insertStatements.isEmpty())
            resolver.setNextDatabaseIdForInserts(0)
            resolver.registerOutputStream(ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, 1), object : OutputStream() {
                override fun write(b: Int) = throw IOException("disk full")
            })
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody(Buffer().write(png)))
            assertThrows(IOException::class.java) { saveImage(app, client, path) }
            assertEquals(1, resolver.deleteStatements.size)
            assertTrue(resolver.updateStatements.isEmpty())
        }
    }

    @Test
    fun saveAllKeepsPostOrderAndCountsAPartialFailure() {
        assertEquals("已保存 5/5 张图片到相册" to ToastLevel.INFO, imageSaveSummary(5, 5))
        assertEquals("已保存 2/3 张图片，1 张失败" to ToastLevel.WARN, imageSaveSummary(2, 3))
        assertEquals(ToastLevel.ERROR, imageSaveSummary(0, 3).second)
        MockWebServer().use { server ->
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody(Buffer().write(png)))
            server.enqueue(MockResponse().addHeader("Connection", "close").setResponseCode(404))
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody(Buffer().write(png)))
            val vm = server.viewModel()
            val resolver = shadowOf(app.contentResolver)
            resolver.setNextDatabaseIdForInserts(0)
            listOf(1L, 2L).forEach { resolver.registerOutputStream(ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, it), ByteArrayOutputStream()) }
            compose.runMain { vm.downloadImages(listOf("one", "two", "three").map { "$path&n=$it" }, SavedPost("推特", "Yellow FQ", "davidella5", "试试水")) }
            compose.waitUntil(60_000) {
                ShadowLooper.idleMainLooper()
                vm.toast?.message?.contains("张失败") == true
            }
            assertEquals("已保存 2/3 张图片，1 张失败", vm.toast!!.message)
            val names = resolver.insertStatements.map { it.contentValues.getAsString(Media.DISPLAY_NAME) }
            assertEquals(2, names.size)
            assertEquals(listOf("推特_Yellow FQ_davidella5_试试水_1.png", "推特_Yellow FQ_davidella5_试试水_3.png"), names)
            assertEquals(listOf("one", "two", "three"), List(3) { server.takeRequest(1, TimeUnit.SECONDS)!!.requestUrl!!.queryParameter("n") })
        }
    }

    @Test
    fun lightboxOffersSaveForTheShownPictureAndSaveAllForSeveral() {
        val saved = mutableListOf<List<String>>()
        val images = mutableStateOf(listOf("a"))
        val tv = mutableStateOf(false)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides tv.value) {
                FullscreenImageOverlay(images.value, "返回", selectedIndex = images.value.size / 2, onSelect = {}, onStep = {}, onClose = {}, onSave = { saved += it })
            }
        }
        compose.onNode(hasText("保存全部")).assertDoesNotExist()
        compose.onNode(hasText("保存图片", substring = true) and hasClickAction()).performClick()
        compose.runMain { images.value = listOf("a", "b", "c") }
        compose.onNode(hasText("保存图片", substring = true) and hasClickAction()).performClick()
        compose.onNode(hasText("保存全部") and hasClickAction()).performClick()
        assertEquals(listOf(listOf("a"), listOf("b"), listOf("a", "b", "c")), saved)
        compose.runMain { tv.value = true }
        compose.onNode(hasText("保存图片", substring = true)).assertDoesNotExist()
    }

    @Test
    fun coverAloneEnablesLongAndShortPlayerActions() {
        val video = PlaySession("session", Mode.YOUTUBE, "1", streamUrl = "", cover = path)
        assertTrue(DrawerTab.INTERACT in drawerTabs(video))
        assertTrue(shortFeedButtons(video, false).any { it.action == DockAction.DownloadCover })
        val blank = video.copy(cover = " ")
        assertFalse(DrawerTab.INTERACT in drawerTabs(blank))
        assertFalse(shortFeedButtons(blank, false).any { it.action == DockAction.DownloadCover })
    }
}
