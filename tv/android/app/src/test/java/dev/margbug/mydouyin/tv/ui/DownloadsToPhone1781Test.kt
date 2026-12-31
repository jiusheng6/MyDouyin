package dev.margbug.mydouyin.tv.ui

import android.content.ContentUris
import android.provider.MediaStore.Video.Media
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DownloadItem
import dev.margbug.mydouyin.tv.core.DownloadsResponse
import dev.margbug.mydouyin.tv.core.Mode
import java.io.ByteArrayOutputStream
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** #1781: a finished MyTV download, one in segments too, is copied to Movies/MyDouyin; a stopped one tells what it kept. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class DownloadsToPhone1781Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @After fun stop() = core.stop()

    private fun open(vararg items: DownloadItem): AppViewModel {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/downloads" -> PhoneTestCore.json(CoreJson.encodeToString(DownloadsResponse(items.toList())))
                "/api/v1/downloads/ts/export" -> PhoneTestCore.json("G-segments")
                "/api/v1/downloads/split/export" -> PhoneTestCore.json("""{"error":{"code":"bad_request","message":"画面和声音是分开的"}}""", 400)
                else -> null
            }
        }
        core.start()
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.channels is Load.Ready }
        compose.onAllNodesWithText("片库").onFirst().performClick()
        compose.onNodeWithText("离线下载").performClick()
        core.await { vm.downloads.items.size == items.size }
        return vm
    }

    private fun film(job: String, status: String = "completed") = DownloadItem(
        job, Mode.TVBOX, "cms::$job", "片名", status = status, mediaType = "video", streamType = "hls",
        filePath = "/x/$job/hls/index.m3u8", bytesDone = 1L shl 20,
    )

    @Test fun aFilmInSegmentsIsCopiedToMoviesAsOneFile() {
        val resolver = shadowOf(compose.activity.contentResolver)
        resolver.setNextDatabaseIdForInserts(0)
        val out = ByteArrayOutputStream()
        resolver.registerOutputStream(ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, 1), out)
        val vm = open(film("ts"))
        compose.onNodeWithContentDescription("导出").performClick()
        compose.onNodeWithText("分享给其他应用").assertDoesNotExist()
        compose.onNodeWithText("存到手机").performClick()
        core.await { vm.toast?.message == "已存 1 个视频到 Movies/MyDouyin" }
        val values = resolver.insertStatements.single().contentValues
        assertEquals("Movies/MyDouyin/片名.ts", values.getAsString(Media.RELATIVE_PATH) + "/" + values.getAsString(Media.DISPLAY_NAME))
        assertEquals("G-segments", out.toString())
    }

    @Test fun oneThatCannotBeOneFileSaysWhy() {
        val vm = open(film("split"))
        compose.onNodeWithContentDescription("导出").performClick()
        compose.onNodeWithText("存到手机").performClick()
        core.await { vm.toast?.message == "已存 0 个视频，1 个失败：画面和声音是分开的" }
    }

    @Test fun aStoppedDownloadSaysItsRetryGoesOn() {
        open(film("half", "canceled"))
        compose.onNodeWithText("已取消 · 已下 1.0 MB，重试会接着下").assertExists()
    }
}
