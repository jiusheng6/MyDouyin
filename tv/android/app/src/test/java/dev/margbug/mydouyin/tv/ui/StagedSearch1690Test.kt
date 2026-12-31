package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1690: a 抖音 search shows its videos before its accounts and live rooms are there, which then go above them. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class StagedSearch1690Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val restArrives = CountDownLatch(1)

    private fun section(kind: String, id: String, next: String = "", rest: String = "") =
        SearchSection(Mode.DOUYIN, kind, kind, listOf(MediaCard(Mode.DOUYIN, id, id)), nextCursor = next, restCursor = rest)

    @Before fun start() {
        core.start()
        core.route = { req, _ ->
            val url = req.requestUrl!!
            if (url.encodedPath != "/api/v1/search") null else PhoneTestCore.json(CoreJson.encodeToString(SearchResponse(
                when (url.queryParameter("cursor")) {
                    "" -> if (url.queryParameter("staged") == "1") listOf(section("video", "v1", next = "p2", rest = "rest")) else emptyList()
                    "p2" -> listOf(section("video", "v2"))
                    else -> {
                        restArrives.await(30, TimeUnit.SECONDS)
                        listOf(section("user", "user:u"), section("live", "live:r"), SearchSection(Mode.DOUYIN))
                    }
                },
            )))
        }
    }

    @After fun stop() = core.stop()

    @Test fun theVideosDoNotWaitForTheRest() {
        val vm = core.readyVm(Mode.DOUYIN)
        fun shown() = vm.search.submission?.load?.valueOrNull?.sections.orEmpty().map { s -> s.kind to s.items.map { it.id } }
        compose.runMain { vm.openModeSearch(Mode.DOUYIN); vm.setSearchText("大肥鱼"); vm.submitSearch("大肥鱼") }
        core.await { shown() == listOf("video" to listOf("v1")) }
        // The list loads on in the meantime, and keeps what it got.
        compose.runMain { vm.loadMoreSearch(vm.search.submission!!.load.valueOrNull!!.sections.single()) }
        core.await { shown() == listOf("video" to listOf("v1", "v2")) }
        restArrives.countDown()
        core.await { shown().size > 1 }
        assertEquals(listOf("user" to listOf("user:u"), "live" to listOf("live:r"), "video" to listOf("v1", "v2")), shown())
    }
}
