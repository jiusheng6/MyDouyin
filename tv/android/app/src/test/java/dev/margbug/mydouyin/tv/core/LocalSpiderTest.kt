package dev.margbug.mydouyin.tv.core

import android.app.ActivityManager
import android.app.AlertDialog
import android.app.Application
import android.content.Context
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import com.github.catvod.spider.Init
import com.github.catvod.spider.LocalFixture
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.ConnectException
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLClassLoader
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import okio.ByteString.Companion.encodeUtf8
import okio.ByteString.Companion.toByteString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.android.controller.ActivityController
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowAlertDialog

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class LocalSpiderTest {
    private val context = RuntimeEnvironment.getApplication()
    private val server = MockWebServer().apply { start() }
    private val loaders = mutableListOf<URLClassLoader>()
    private val fixture = LocalFixture::class.java
    private val jarUrl = server.url("/fixture.jar").toString()
    private var pluginInit: Class<*>? = null
    private val runtime = LocalSpider(context) { file ->
        check(!file.canWrite() && file.name.matches(Regex("[0-9a-f]{64}\\.jar")))
        // Robolectric runs on a JVM. Load the fixture bytecode from the downloaded archive.
        object : URLClassLoader(arrayOf(file.toURI().toURL()), fixture.classLoader) {
            override fun loadClass(name: String, resolve: Boolean): Class<*> =
                when {
                    name == Init::class.java.name -> pluginInit ?: super.loadClass(name, resolve)
                    isHostClass(name) -> super.loadClass(name, resolve)
                    else -> findLoadedClass(name) ?: try { findClass(name) } catch (_: ClassNotFoundException) {
                        super.loadClass(name, resolve)
                    }
                }
        }.also { loaders.add(it) }
    }

    @After fun close() {
        runtime.close()
        loaders.forEach { it.close() }
        server.shutdown()
    }

    private fun jar(dex: ByteArray? = "dex\n035\u0000".toByteArray().copyOf(112), traversal: Boolean = false): ByteArray {
        val bytes = ByteArrayOutputStream()
        ZipOutputStream(bytes).use { zip ->
            // The JAR also brings an okhttp of its own, and a Spider that must lose to the host's.
            for (name in listOf(fixture.name, "okhttp3.Headers", "com.github.catvod.crawler.Spider")) {
                val path = name.replace('.', '/') + ".class"
                zip.putNextEntry(ZipEntry(path))
                fixture.getResourceAsStream("/$path")!!.use { it.copyTo(zip) }
            }
            if (dex != null) {
                zip.putNextEntry(ZipEntry("classes.dex"))
                zip.write(dex)
            }
            if (traversal) zip.putNextEntry(ZipEntry("../escape"))
        }
        return bytes.toByteArray()
    }

    private fun serve(bytes: ByteArray) = server.enqueue(MockResponse().addHeader("Connection", "close").setBody(Buffer().write(bytes)))

    private fun params(method: String = "homeContent", ext: String = "site", jar: String = jarUrl, wd: String = "电影") = buildJsonObject {
        put("rpcId", "call1"); put("jar", jar); put("siteKey", "fixture"); put("ext", ext)
        put("api", "csp_LocalFixture"); put("method", method); put("timeoutMs", "60000")
        put("wd", wd); put("pg", "2"); put("tid", "tv"); put("extend", """{"year":"2026"}"""); put("id", "42")
    }

    private suspend fun call(args: JsonObject) = runtime.handle("/spider/call", args)
    private fun JsonObject.field(key: String) = getValue(key).jsonPrimitive.content

    @Test fun bridgeRequiresOptInAndAbiSurvivesMinification() = runBlocking {
        val bridge = NativeReverseBridge(context, CoreClient(CoreEndpoint(apiBaseUrl = jarUrl, token = "")), this)
        suspend fun request(method: String) = bridge.handle("""{"id":"1","method":"$method","params":${params()}}""")
        assertTrue(request("/spider/call").contains("disabled"))
        bridge.setLocalT3(true)
        assertTrue(request("/health").contains("android-dex"))
        bridge.setLocalT3(false)
        assertTrue(request("/spider/call").contains("disabled"))
        assertEquals(0, server.requestCount)
        val rules = File("proguard-rules.pro").readLines()
        assertTrue(rules.contains("-keep class com.github.catvod.** { *; }"))
        assertTrue(rules.contains("-keep class com.google.gson.** { *; }"))
        assertTrue(rules.contains("-keep class com.google.zxing.** { *; }"))
    }

    object ApplicationInit {
        var app: Application? = null
        @JvmStatic fun init(application: Application) { app = application }
        @JvmStatic fun get(): Application? = app
    }

    object ThrowingInit {
        @JvmStatic fun init(context: Context) { error("no signature for ${context.packageName}") }
    }

    object BrokenInit {
        @JvmStatic fun init(context: Context) { check(context is Application) }
        @JvmStatic fun context(): Context? = null
    }

    /** A guard JAR whose DEX did not unpack: its context is set, its loader is not. */
    object UnloadedInit {
        private var app: Context? = null
        @JvmStatic fun init(context: Context) { app = context; error("DEX not unpacked") }
        @JvmStatic fun context(): Context? = app
        @JvmStatic fun loader(): URLClassLoader? = null
    }

    @Test fun pluginContextMustBeReadyBeforeConstruction() = runBlocking {
        serve(jar())
        pluginInit = UnloadedInit::class.java
        call(params()).let { assertEquals("init" to "Init.loader returned null", it.field("stage") to it.field("error")) }
        pluginInit = BrokenInit::class.java
        assertEquals("init", call(params()).field("stage"))
        pluginInit = ApplicationInit::class.java
        assertEquals("0", call(params()).field("code"))
        assertTrue(ApplicationInit.get() === context)
        runtime.reset()
        pluginInit = ThrowingInit::class.java
        assertEquals("0", call(params()).field("code"))
    }

    @Test fun jarsUseTheirOwnLibrariesAndTheHostsSpider() = runBlocking {
        serve(jar())
        assertEquals("0", call(params()).field("code"))
        val plugin = loaders.single()
        assertTrue(plugin.loadClass("okhttp3.Headers").classLoader === plugin)
        assertTrue(plugin.loadClass("okhttp3.Request").classLoader !== plugin)
        assertTrue(plugin.loadClass("com.google.gson.Gson").classLoader !== plugin)
        assertTrue(plugin.loadClass("com.google.zxing.MultiFormatWriter").classLoader !== plugin)
        assertTrue(plugin.loadClass("com.github.catvod.crawler.Spider") === com.github.catvod.crawler.Spider::class.java)
    }

    @Test fun interruptedPluginIsSkippedAcrossRestartButUpdatedJarCanRun() = runBlocking {
        val dir = context.codeCacheDir.resolve("tvbox-dex").apply { mkdirs() }
        val marker = dir.resolve("$jarUrl\nLocalFixture".encodeUtf8().sha256().hex() + ".running")
        marker.writeText("2") // the process died twice in a row while it ran
        assertEquals("quarantine", call(params()).field("stage"))
        assertEquals(0, server.requestCount)
        serve(jar())
        assertEquals("0", call(params(jar = "$jarUrl?v=2")).field("code"))
        assertEquals(listOf(marker), dir.listFiles()!!.filter { it.extension == "running" })
        // Once may have been Android or the user ending the process.
        marker.writeText("1")
        serve(jar())
        assertEquals("0", call(params()).field("code"))
        assertFalse(marker.exists())
    }

    @Test fun jarKeepsLoadingWhenItsCallerGivesUp() = runBlocking {
        server.enqueue(MockResponse().setBody(Buffer().write(jar())).setBodyDelay(1, TimeUnit.SECONDS))
        val impatient = JsonObject(params() + ("timeoutMs" to kotlinx.serialization.json.JsonPrimitive("200")))
        assertEquals("loading", call(impatient).field("stage"))
        assertEquals("0", call(params()).field("code"))
        assertEquals(1, server.requestCount)
        assertEquals("okhttp/3.15", server.takeRequest().getHeader("User-Agent"))
    }

    /** [bytes] behind [prefix], with the directory's offsets counted from the start of the file. */
    private fun shifted(prefix: ByteArray, bytes: ByteArray): ByteArray {
        val zip = ByteBuffer.wrap(bytes.copyOf()).order(ByteOrder.LITTLE_ENDIAN)
        val end = bytes.size - 22
        var at = zip.getInt(end + 16)
        zip.putInt(end + 16, at + prefix.size)
        while (at < end) {
            zip.putInt(at + 42, zip.getInt(at + 42) + prefix.size)
            at += 46 + zip.getShort(at + 28) + zip.getShort(at + 30) + zip.getShort(at + 32)
        }
        return prefix + zip.array()
    }

    @Test fun acceptsDisguisedJarsAndLooseMd5Marks() = runBlocking {
        val picture = byteArrayOf(0x89.toByte(), 'P'.code.toByte(), 'N'.code.toByte(), 'G'.code.toByte()) + ByteArray(500)
        val disguised = picture + jar()
        val md5 = disguised.toByteString().md5().hex().uppercase()
        val refs = listOf("$jarUrl;MD5;$md5;extra" to disguised, "$jarUrl;md5;" to shifted(picture, jar()), "$jarUrl;md5;abcdef" to jar())
        for ((ref, bytes) in refs) {
            serve(bytes)
            assertEquals(ref, "0", call(params(jar = ref)).field("code"))
        }
        val files = context.codeCacheDir.resolve("tvbox-dex").listFiles()!!
        assertEquals(refs.size, files.size)
        for (file in files) assertEquals("PK\u0003\u0004", file.readBytes().copyOf(4).decodeToString())
    }

    private fun fetch(url: String): Pair<Int, String> {
        val http = URL(url).openConnection() as HttpURLConnection
        http.setRequestProperty("Range", "bytes=0-")
        return http.responseCode to (http.errorStream ?: http.inputStream).use { it.readBytes().decodeToString() }
    }

    @Test fun proxyUrlsAreServedBySpiderUntilReset() = runBlocking {
        serve(jar())
        val scheme = call(params("playerContent", ext = "proxy")).field("data")
        val built = call(params("playerContent", ext = "getUrl")).field("data")
        val url = CoreJson.parseToJsonElement(scheme).jsonObject.field("url")
        assertTrue(url, url.startsWith("http://127.0.0.1:"))
        assertEquals(206 to "proxy:play:42:bytes=0-", fetch(url)) // though the other spider ran last
        val other = CoreJson.parseToJsonElement(built).jsonObject.getValue("url").jsonArray[1].jsonPrimitive.content
        assertEquals(206 to "getUrl:play:42:bytes=0-", fetch(other))
        val base = url.substringBefore('?')
        assertEquals(200 to "ok", fetch("$base?do=ck"))
        assertEquals(404, fetch(base.removeSuffix("/proxy") + "/other").first)
        runtime.reset()
        assertThrows(ConnectException::class.java) { fetch(url) }
        Unit
    }

    @Test fun invokesDownloadedFixtureAndResetsInstancesButKeepsReadOnlyCache() = runBlocking {
        val bytes = jar()
        serve(bytes)
        val ref = "$jarUrl;md5;${bytes.toByteString().md5().hex()}"
        suspend fun data(method: String) = call(params(method, jar = ref)).field("data")
        assertTrue(data("homeContent").contains("site-1"))
        assertTrue(data("homeContent").contains("site-2"))
        assertTrue(data("categoryContent").contains("tv22026"))
        assertTrue(data("searchContent").contains("电影"))
        assertTrue(data("detailContent").contains("42"))
        assertTrue(data("playerContent").contains("42.mp4"))
        assertEquals("0", runtime.handle("/spider/reset", params()).field("code"))
        assertTrue(data("homeContent").contains("site-1"))
        assertEquals(2, loaders.size)
        assertEquals(1, server.requestCount)
    }

    @Test fun rejectsJvmCorruptionTraversalAndWrongDigestBeforeLoading() = runBlocking {
        for (bad in listOf(jar(null), byteArrayOf(1, 2), jar(ByteArray(120)), jar(traversal = true))) {
            serve(bad)
            assertEquals("init", call(params()).field("stage"))
        }
        serve(jar())
        assertEquals("md5 mismatch", call(params(jar = "$jarUrl;md5;${"0".repeat(32)}")).field("error"))
        server.enqueue(MockResponse().setResponseCode(403))
        assertEquals("HTTP 403", call(params()).field("error"))
        assertEquals("init", call(params(jar = "file:///tmp/test.jar")).field("stage"))
        assertEquals(6, server.requestCount)
        assertTrue(loaders.isEmpty())
    }

    @Test fun failedSpidersAreIsolatedWithinOneJar() = runBlocking {
        serve(jar())
        for ((ext, error) in mapOf("native" to "UnsatisfiedLinkError", "signature" to "SecurityException", "missing" to "NoClassDefFoundError")) {
            val reply = call(params(ext = ext))
            assertEquals("init", reply.field("stage"))
            assertEquals("java.lang.$error", reply.field("error"))
        }
        assertEquals("java.lang.LinkageError", call(params("searchContent", wd = "throw")).field("error"))
        assertEquals("0", call(params()).field("code"))
        assertEquals(1, server.requestCount)
    }

    /** [call] off the main thread, whose messages run here as [surviveCrashes] runs them on a device. */
    private fun callWithMain(args: JsonObject): JsonObject = runBlocking {
        val reply = async(Dispatchers.IO) { call(args) }
        while (!reply.isCompleted) {
            try { shadowOf(Looper.getMainLooper()).idle() } catch (t: Throwable) { runtime.crashedOnMain(t) }
            delay(5)
        }
        reply.await()
    }

    @Test fun pluginDialogsFailTheirCallAsUi() {
        serve(jar())
        assertEquals("ui", callWithMain(params("searchContent", wd = "window")).field("stage"))
        assertEquals("ui", callWithMain(params("searchContent", wd = "dialog")).field("stage"))
        assertEquals("0", callWithMain(params("searchContent", wd = "dialog, then a result")).field("code"))
        assertEquals("0", callWithMain(params()).field("code"))
        assertTrue(context.getDatabasePath("tv").parentFile!!.isDirectory)
    }

    /** Plays the netdisk fixture, whose code is answered by [answer]. Gives the reply and how many screens came up. */
    private fun playWithCode(args: JsonObject, answer: (SpiderActivity, AlertDialog) -> Unit): Pair<JsonObject, Int> = runBlocking {
        val app = shadowOf(context)
        while (app.nextStartedActivity != null) { }
        val main = shadowOf(Looper.getMainLooper())
        val screens = mutableListOf<ActivityController<SpiderActivity>>()
        var answered: AlertDialog? = null
        val reply = async(Dispatchers.IO) { call(args) }
        while (!reply.isCompleted) {
            main.idle()
            val started = app.nextStartedActivity
            if (started?.component?.className == SpiderActivity::class.java.name) {
                screens += Robolectric.buildActivity(SpiderActivity::class.java, started).setup()
            }
            val dialog = ShadowAlertDialog.getLatestAlertDialog()
            if (dialog != null && dialog !== answered && dialog.isShowing) {
                answered = dialog
                screens.last().windowFocusChanged(false)
                answer(screens.last().get(), dialog)
                screens.last().windowFocusChanged(true)
            }
            delay(5)
        }
        main.idleFor(5, TimeUnit.SECONDS)
        for (screen in screens) {
            assertTrue("the screen stays in front", screen.get().isFinishing)
            screen.pause().stop().destroy()
        }
        reply.await() to screens.size
    }

    @Config(sdk = [28, 35])
    @Test fun netdiskCodeShowsOnAScreenOfTheEnginesProcess() {
        serve(jar())
        val play = params("playerContent", ext = "scan")
        val scan = { _: SpiderActivity, dialog: AlertDialog -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).performClick(); Unit }
        // Tried without a screen first, which uses up the plugin's one code.
        val (quiet, screens) = playWithCode(play, scan)
        assertTrue(quiet.toString(), quiet.field("data").contains("42.mp4"))
        assertEquals(1, screens)
        // Core knows a netdisk's line. A code closed unscanned ends the play, and the next play shows another.
        val marked = JsonObject(play + ("screen" to JsonPrimitive("1")))
        runtime.reset()
        val (closed, one) = playWithCode(marked) { _, dialog -> dialog.cancel() }
        assertTrue(closed.toString(), closed.field("data").contains("未扫码"))
        assertEquals(1, one)
        assertTrue(playWithCode(marked, scan).first.field("data").contains("42.mp4"))
    }

    @Test fun backOnTheScreenEndsItsCall() {
        serve(jar())
        val marked = JsonObject(params("playerContent", ext = "scan") + ("screen" to JsonPrimitive("1")))
        val (reply, _) = playWithCode(marked) { screen, _ -> @Suppress("DEPRECATION") screen.onBackPressed() }
        assertEquals("dismissed", reply.field("stage"))
    }

    @Test fun onlyPlaysThatNeedAScreenOpenOne() {
        serve(jar())
        val none = { _: SpiderActivity, _: AlertDialog -> error("no dialog") }
        for (method in listOf("homeContent", "detailContent", "searchContent", "playerContent")) {
            val (reply, screens) = playWithCode(params(method), none)
            assertEquals(method, "0" to 0, reply.field("code") to screens)
        }
        // Nothing comes up over another app.
        shadowOf(context.getSystemService(ActivityManager::class.java)).setProcesses(emptyList())
        val (reply, screens) = playWithCode(params("playerContent", ext = "scan"), none)
        assertTrue(reply.field("data").contains("未扫码"))
        assertEquals(0, screens)
    }

    @Test fun looperOutlivesACrashingMessage() {
        val thread = HandlerThread("ui").apply { start() }
        val handler = Handler(thread.looper)
        val crashes = LinkedBlockingQueue<String>()
        handler.post { surviveCrashes { crashes += it.message!! } }
        repeat(2) { i ->
            // An Error: Robolectric empties the queue of a looper that threw an Exception.
            handler.post { throw LinkageError("dialog $i") }
            assertEquals("dialog $i", crashes.poll(5, TimeUnit.SECONDS))
        }
        thread.quit()
        thread.join(5_000)
        assertFalse(thread.isAlive)
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test fun cancelAndDeadlineReleaseTheCaller() {
        serve(jar())
        runBlocking { assertEquals("0", call(params()).field("code")) }
        runTest {
            val slow = params("searchContent", wd = "wait")
            val first = async(start = CoroutineStart.UNDISPATCHED) { call(slow) }
            runtime.handle("/spider/cancel", slow)
            assertEquals("cancel", first.await().field("stage"))
            val second = async(start = CoroutineStart.UNDISPATCHED) { call(slow) }
            advanceTimeBy(44_999)
            assertFalse(second.isCompleted)
            advanceTimeBy(2)
            assertEquals("timeout", second.await().field("stage"))
        }
        runBlocking { assertEquals("0", call(params()).field("code")) }
    }
}
