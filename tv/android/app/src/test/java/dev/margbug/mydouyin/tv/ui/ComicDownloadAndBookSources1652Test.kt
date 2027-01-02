package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.*
import dev.margbug.mydouyin.tv.ui.phone.FanqieSourcesSheet
import dev.margbug.mydouyin.tv.ui.phone.downloadGroups
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class ComicDownloadAndBookSources1652Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val comic = Mode.of("comic")

    @After fun stop() = core.stop()

    @Test fun aComicsChaptersDownloadTogetherAndOpenInTheReader() {
        val card = MediaCard(comic, "src::c1", "晴天")
        val chapters = listOf("第1话", "第1.5话", "番外").mapIndexed { i, title -> Episode(i, "e$i|e$i", title) }
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path.endsWith("/detail") -> PhoneTestCore.json(CoreJson.encodeToString(Detail(card = card, routes = listOf(Route("auto", "目录", chapters)))))
                path == "/api/v1/downloads" && req.method == "POST" -> {
                    val r = CoreJson.decodeFromString<DownloadRequest>(body)
                    PhoneTestCore.json(CoreJson.encodeToString(DownloadItem("j${r.episodeIndex}", comic, card.id, "晴天", r.subtitle,
                        episodeIndex = r.episodeIndex, episodeId = r.episodeId, mediaType = "comic", status = "completed")))
                }
                else -> null
            }
        }
        core.start()
        val vm = core.readyVm(comic)
        core.setState(vm, "modes", vm.modes + ModeInfo(comic, "MyComic", "漫画", capabilities = listOf("comic", "comic_sources"), isPlugin = true))
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.touchRouting }
        compose.runMain { vm.openDetail(card) }
        core.await { vm.detail?.load is Load.Ready }
        compose.onNodeWithText("多选下载").performClick()
        compose.onNodeWithContentDescription("第1.5话").performClick()
        compose.onNodeWithContentDescription("番外").performClick()
        compose.onNodeWithText("下载所选 (2)").performClick()
        core.await { vm.toast?.message == "已加入 2 话到下载队列" }
        val group = downloadGroups(vm.downloads.items).single()
        assertTrue(group.subtitle, group.drama && group.subtitle.startsWith("已下载 2 话"))

        compose.runMain { vm.openDownload(vm.downloads.items.first { it.episodeIndex == 1 }) }
        core.await { core.paths().any { it.endsWith("/comic/chapter") } }
        val asked = core.requests.last { it.first.requestUrl!!.encodedPath.endsWith("/comic/chapter") }.first.requestUrl!!
        assertEquals("src::c1" to "e1|e1", asked.queryParameter("id") to asked.queryParameter("ep"))
        assertTrue(core.paths().none { it == "/api/v1/play" })
    }

    @Test fun bookSourcesImportTurnOffAndDelete() {
        val sheetReady = java.util.concurrent.CountDownLatch(1)
        var sources = emptyList<FanqieSource>()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            if (!path.startsWith("/api/v1/fanqie/sources")) null else {
                check(sheetReady.await(10, java.util.concurrent.TimeUnit.SECONDS))
                var added = 0
                when (req.method) {
                    "POST" -> { assertTrue(body, "https://books.example/s.json" in body); added = 1; sources = listOf(FanqieSource("demo", "演示书源", "https://books.example", true, true)) }
                    "PUT" -> sources = sources.map { it.copy(enabled = "true" in body) }
                    "DELETE" -> sources = emptyList()
                }
                PhoneTestCore.json(CoreJson.encodeToString(FanqieSources(sources, added)))
            }
        }
        core.start()
        val client = core.readyVm(Mode.FANQIE).client!!
        compose.setContent { FanqieSourcesSheet(client) {} }
        fun shown(text: String) = compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty()
        compose.onNodeWithText("请稍候").assertExists()
        sheetReady.countDown()
        core.await { shown("还没有自定义书源") }
        compose.onNode(hasSetTextAction()).performTextInput("https://books.example/s.json")
        compose.onNodeWithText("导入").performClick()
        core.await { shown("已导入 1 个书源") && shown("演示书源") }
        compose.onNodeWithText("演示书源").performClick()
        core.await { sources.single().enabled.not() }
        compose.onNodeWithContentDescription("删除书源 演示书源").performClick()
        core.await { shown("还没有自定义书源") }
    }
}
