package dev.margbug.mydouyin.tv.ui

import android.graphics.Bitmap
import android.net.ConnectivityManager
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.core.view.drawToBitmap
import coil3.network.ConnectivityChecker
import coil3.request.ErrorResult
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.image.HeifDecodeException
import dev.margbug.mydouyin.tv.player.PlaybackDiagnostics
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import java.util.concurrent.CountDownLatch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeFalse
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

// Legacy Compose's captureToImage waits for a window redraw on Robolectric's paused main looper.
internal fun SemanticsNodeInteraction.renderedPixel(x: Int, y: Int): Color {
    val node = fetchSemanticsNode()
    val bitmap = (node.root as ViewRootForTest).view.drawToBitmap()
    val bounds = node.boundsInRoot
    return Color(bitmap.getPixel(bounds.left.toInt() + x, bounds.top.toInt() + y))
}

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CoverFallbackTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test fun onlyCoreImagesGetOneJpegRetry() {
        val url = "/api/v1/image?source=hongguo&url=https%3A%2F%2Fcdn.test%2Fa%3Fformat%3Djpeg"
        assertNull(jpegFallbackCoverUrl(url, java.net.SocketTimeoutException()))
        val error = HeifDecodeException(IllegalArgumentException())
        val retry = requireNotNull(jpegFallbackCoverUrl(url, error))
        assertEquals("$url&format=jpeg", retry)
        assertNull(jpegFallbackCoverUrl(retry, error))
        assertNull(jpegFallbackCoverUrl("$url&format=JPG&size=2", error))
        assertNull(jpegFallbackCoverUrl("https://cdn.test/cover.heic", error))
    }

    @Test fun loaderRetiresLegacyCoverCache() {
        val context = compose.activity
        val old = context.cacheDir.resolve("covers")
        old.mkdirs()
        old.resolve("poster.heic").writeText("stale")
        val client = CoreClient(CoreEndpoint(apiBaseUrl = "http://127.0.0.1/"))
        val loader = CoverImages.loader(context, client)
        try {
            assertEquals("covers-v2", loader.diskCache?.directory?.name)
            compose.waitUntil(60_000) { !old.exists() }
        } finally {
            loader.shutdown()
        }
    }

    @Config(sdk = [34])
    @Test fun loopbackCoverWorksWithoutActiveNetwork() {
        val context = compose.activity
        shadowOf(context.application).grantPermissions(android.Manifest.permission.ACCESS_NETWORK_STATE)
        val connectivity = context.application.getSystemService(ConnectivityManager::class.java)
        shadowOf(connectivity).clearAllNetworks()
        assertNull(connectivity.activeNetwork)
        assertFalse(ConnectivityChecker(context).isOnline())
        assertLoopbackCoverLoads()
    }

    @Test fun loopbackCoverWorksWithReadOnlyCache() {
        val dir = compose.activity.cacheDir.resolve("covers-v2")
        dir.mkdirs()
        assumeTrue(dir.setWritable(false, false))
        try {
            assumeFalse(dir.canWrite())
            assertLoopbackCoverLoads()
            assertTrue(CoverImages.diagnostics().contains("磁盘缓存不可用，仅用内存"))
        } finally {
            dir.setWritable(true)
        }
    }

    /** A TV whose HEVC decoder never answers the HEIF probe still gets its covers, as JPEG (#1873). */
    @Test fun coversLoadWhileTheHeifProbeHangs() {
        val release = CountDownLatch(1)
        try {
            assertLoopbackCoverLoads { release.await(); false }
            assertTrue(CoverImages.diagnostics().contains("HEIF 探测未返回"))
        } finally {
            release.countDown()
        }
    }

    private fun assertLoopbackCoverLoads(probeHeif: () -> Boolean = { false }) {
        val context = compose.activity
        MockWebServer().use { server ->
            server.start()
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
            val loader = CoverImages.loader(context, client, probeHeif)
            val url = server.url("/api/v1/image?source=hongguo&url=https%3A%2F%2Fcdn.test%2Fa.jpg")
            val request = ImageRequest.Builder(context).data(url.toString()).size(16, 16).build()
            val webp = Buffer().write(android.util.Base64.decode("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==", android.util.Base64.DEFAULT))
            server.enqueue(MockResponse().setHeader("Content-Type", "image/webp").setBody(webp))
            try {
                val result = runBlocking { withTimeout(20_000) { loader.execute(request) } }
                assertTrue((result as? ErrorResult)?.throwable.toString(), result is SuccessResult)
                assertEquals(1, server.requestCount)
            } finally {
                loader.shutdown()
            }
        }
    }

    @Test fun diagnosticsShowUpstreamFailureWithoutTheSignedUrl() {
        MockWebServer().use { server ->
            server.start()
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
            val loader = CoverImages.loader(compose.activity, client)
            val url = server.url("/api/v1/image").newBuilder()
                .addQueryParameter("url", "https://img9.doubanio.com/private.jpg?sign=hidden-query")
                .addQueryParameter("token", "hidden-core-value").build()
            val request = ImageRequest.Builder(compose.activity).data(url.toString()).size(16, 16).build()
            server.enqueue(MockResponse().setResponseCode(502).setHeader("X-Upstream-Status", "429"))
            try {
                assertTrue(runBlocking { loader.execute(request) } is ErrorResult)
                val report = PlaybackDiagnostics { null }.report(compose.activity)
                assertTrue(report.contains("img9.doubanio.com  HttpException  HTTP 502，上游 HTTP 429"))
                assertFalse(report.contains("private.jpg"))
                assertFalse(report.contains("hidden-"))
            } finally {
                loader.shutdown()
            }
        }
    }

    @Test fun corruptPosterDoesNotPoisonNextLoad() {
        MockWebServer().use { server ->
            server.start()
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
            val loader = CoverImages.loader(compose.activity, client)
            val url = server.url("/api/v1/image?source=tvbox&url=https%3A%2F%2Fimg9.doubanio.com%2Fp.jpg")
            val request = ImageRequest.Builder(compose.activity).data(url.toString()).size(16, 16).build()
            val jpeg = Buffer()
            Bitmap.createBitmap(16, 16, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.JPEG, 95, jpeg.outputStream())
            server.enqueue(MockResponse().setHeader("Content-Type", "image/jpeg").setBody("<html>blocked</html>"))
            server.enqueue(MockResponse().setHeader("Content-Type", "image/jpeg").setBody(jpeg))
            try {
                assertTrue(runBlocking { loader.execute(request) } is ErrorResult)
                assertTrue(runBlocking { loader.execute(request) } is SuccessResult)
                assertEquals(2, server.requestCount)
            } finally {
                loader.shutdown()
            }
        }
    }

    @Test fun failedCoverRetriesOnceAndDisplaysJpeg() {
        MockWebServer().use { server ->
            server.start()
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
            val loader = CoverImages.loader(compose.activity, client)
            val path = "/api/v1/image?source=hongguo&url=https%3A%2F%2Fcdn.test%2Fcover.heic"
            val url = server.url(path).toString()
            val jpeg = Buffer()
            Bitmap.createBitmap(16, 16, Bitmap.Config.ARGB_8888).apply {
                eraseColor(Color.Green.toArgb())
                compress(Bitmap.CompressFormat.JPEG, 95, jpeg.outputStream())
            }
            var placeholder = Color.Unspecified
            val supported = CoverImages.heifSupported.getAndSet(true)
            try {
                val truncated = Buffer().writeInt(24).writeUtf8("ftypheic")
                server.enqueue(MockResponse().setHeader("Content-Type", "image/heic").setBody(truncated))
                compose.setContent {
                    placeholder = TvColors.surfaceHigh
                    CompositionLocalProvider(LocalImageLoader provides loader) {
                        Cover(url, Modifier.size(48.dp).testTag("cover"))
                    }
                }
                compose.waitUntil(60_000) {
                    ShadowLooper.idleMainLooper()
                    server.requestCount >= 2
                }
                val first = server.takeRequest()
                val retry = server.takeRequest()
                assertEquals(path, first.path)
                assertEquals("image/heic,image/heif,image/webp,image/jpeg,image/png;q=0.9", first.getHeader("Accept"))
                assertEquals("$path&format=jpeg", retry.path)
                assertEquals("image/webp,image/jpeg,image/png;q=0.9", retry.getHeader("Accept"))
                val node = compose.onNodeWithTag("cover")
                assertEquals(placeholder, node.renderedPixel(10, 10))
                server.enqueue(MockResponse().setHeader("Content-Type", "image/jpeg").setBody(jpeg))
                compose.waitUntil(60_000) {
                    ShadowLooper.idleMainLooper()
                    val pixel = node.renderedPixel(10, 10)
                    pixel.green > 0.95f && pixel.red < 0.05f && pixel.blue < 0.05f
                }
                assertEquals(2, server.requestCount)
            } finally {
                loader.shutdown()
                CoverImages.heifSupported.set(supported)
            }
        }
    }
}
