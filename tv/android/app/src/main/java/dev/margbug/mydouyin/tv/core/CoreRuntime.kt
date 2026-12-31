package dev.margbug.mydouyin.tv.core

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context
import android.os.Build
import android.provider.Settings
import dev.margbug.mydouyin.tv.BuildConfig
import dev.margbug.mydouyin.tv.ui.detectIsTvDevice
import dev.margbug.mydouyin.tv.player.hevcDecoders
import java.io.File
import java.util.TimeZone
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** Outcome of starting the in-process Go core. */
sealed interface CoreStart {
    data class Ready(val endpoint: CoreEndpoint) : CoreStart
    /** The APK was built without libmydouyin_core.so (e.g. `--skip-core`). */
    data class LibraryMissing(val reason: String) : CoreStart
    data class Failed(val message: String) : CoreStart
}

/**
 * A native crash while starting kills the process before any catch runs (#224). A start notes the step it is in,
 * and how many processes in a row died in one, in a file that [leave] deletes once the start returns.
 * Swiping the app away or low memory kills a start just the same, so one death only starts again (#1808).
 * One instance lives as long as its process.
 */
internal class StartMarker {
    private var deaths = 0
    private var entered = false

    /** The step the last [DEATHS_TO_REPORT] processes died in, told once: the next launch starts again. */
    @Synchronized fun takeCrash(dataDir: File): String? {
        val file = dataDir.resolve(FILE)
        // A start of this process still running, begun for an activity since closed, is no crash.
        if (entered || !file.exists()) return null
        val note = file.readText().trim().split(' ')
        deaths = note.getOrNull(1)?.toIntOrNull() ?: 1 // up to 0.4.22 only the step was noted
        if (deaths < DEATHS_TO_REPORT) return null
        deaths = 0
        file.delete()
        return note[0]
    }

    @Synchronized fun enter(dataDir: File, step: String) {
        entered = true
        dataDir.resolve(FILE).writeText("$step ${deaths + 1}")
    }

    @Synchronized fun leave(dataDir: File) {
        deaths = 0
        dataDir.resolve(FILE).delete()
    }

    private companion object {
        const val FILE = "starting"
        const val DEATHS_TO_REPORT = 2
    }
}

/**
 * A call into a system service that may never answer, which a coroutine's timeout alone cannot leave: the thread
 * stays in the binder call. It runs outside the caller, and a call still stuck is waited for again, not made twice.
 */
internal class SystemRead<T : Any>(private val limitMs: Long, private val read: (Context) -> T?) {
    private var running: Deferred<T?>? = null

    /** Whether the last [get] gave up waiting. */
    @Volatile var timedOut = false
        private set

    /** What [read] answers, or null once [limitMs] have passed. */
    suspend fun get(context: Context): T? {
        val call = synchronized(this) {
            running?.takeIf { it.isActive } ?: scope.async { read(context) }.also { running = it }
        }
        timedOut = true
        return withTimeoutOrNull(limitMs) { call.await().also { timedOut = false } }
    }

    private companion object {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    }
}

/** Starts and stops the Go core through [CoreBridge]; both calls are idempotent on the Go side. */
object CoreRuntime {
    private val marker = StartMarker()

    /** cmd/tvcore writes Go's fatal error here; [NativeCrash] keeps the core's stderr for a crash before Go takes over. */
    private const val CRASH_LOG = "crash.log"
    private const val PHASE_LOAD = "load"
    private const val PHASE_CONFIG = "config"
    private const val PHASE_START = "start"
    private const val CRASH_LINES = 16
    private const val STDERR_LINES = 12

    // A Xiaomi on Android 11 never got past these two, not even with the app's data cleared, as what hangs is the
    // system's side (#1878). Without the first the core takes HEVC as playable; without the second it starts with
    // the logins sealed on disk left alone.
    private val decoders = SystemRead(5_000) { hevcDecoders() }
    private val secretKey = SystemRead(10_000, CoreSecretKey::get)

    /** Whether asking for the decoders hung this start: asked again, it would hang whoever asks. */
    val decodersHang: Boolean get() = decoders.timedOut

    /** The system services that did not answer the last start, for the diagnostics; null when all did. */
    fun unanswered(): String? = listOfNotNull(
        "解码器列表".takeIf { decoders.timedOut }, "登录密钥".takeIf { secretKey.timedOut },
    ).joinToString("、").ifEmpty { null }

    fun dataDir(context: Context): File = context.filesDir.resolve("core").apply { mkdirs() }

    internal fun hostPlatform(isTv: Boolean): String = if (isTv) "android_tv" else "android"

    /** "0.4.22" of a versionName such as "0.4.22-tv-api22". */
    internal fun hostVersion(versionName: String): String = versionName.substringBefore('-')

    suspend fun start(context: Context, systemProxy: String): CoreStart = withContext(Dispatchers.IO) {
        val dataDir = dataDir(context)
        dataDir.resolve(CRASH_LOG).delete()
        marker.enter(dataDir, PHASE_LOAD)
        try {
            CoreBridge.load(dataDir)?.let { return@withContext CoreStart.LibraryMissing(it.message ?: it.toString()) }
            marker.enter(dataDir, PHASE_CONFIG)
            val config = startConfig(context, systemProxy, decoders, secretKey)
            marker.enter(dataDir, PHASE_START)
            val raw = runCatching {
                CoreBridge.startCore(
                    dataDir.absolutePath,
                    context.cacheDir.resolve("core").apply { mkdirs() }.absolutePath,
                    CoreJson.encodeToString(CoreStartConfig.serializer(), config),
                )
            }.getOrElse { return@withContext CoreStart.Failed(it.message ?: it.toString()) }
            parse(raw)
        } finally {
            marker.leave(dataDir)
        }
    }

    internal suspend fun startConfig(
        context: Context,
        systemProxy: String,
        decoders: SystemRead<List<String>>,
        secretKey: SystemRead<String>,
    ): CoreStartConfig = coroutineScope {
        val hevc = async { decoders.get(context) }
        val key = async { secretKey.get(context) }
        CoreStartConfig(
            deviceId = deviceId(context),
            deviceName = deviceName(context),
            appVersion = BuildConfig.VERSION_NAME,
            platform = hostPlatform(detectIsTvDevice(context)),
            hostVersion = hostVersion(BuildConfig.VERSION_NAME),
            systemProxy = systemProxy,
            noHevc = hevc.await()?.isEmpty() == true,
            utcOffsetSec = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 1000,
            secretKey = key.await().orEmpty(),
        )
    }

    /** The step to pass [crashReport] when starts keep dying, else null: start the core. */
    fun takeCrash(context: Context): String? = marker.takeCrash(dataDir(context))

    /**
     * What to show for starts the process did not survive, [phase] being the step of the last. [exit] is
     * [lastExit]'s, and [nativeLines] is [NativeCrash.readCrashBuffer]'s, null while it is still being read.
     */
    fun crashReport(dataDir: File, phase: String, device: String, exit: String?, nativeLines: List<String>?): String {
        val step = when (phase) {
            PHASE_LOAD -> "加载 libmydouyin_core.so"
            PHASE_CONFIG -> "读取解码器和登录密钥"
            else -> "启动内核（startCore）"
        }
        val log = dataDir.resolve(CRASH_LOG).takeIf { it.exists() }?.readLines()?.filter { it.isNotBlank() }.orEmpty()
        // Go writes its fatal error to stderr too: the tail only adds something when crash.log is empty.
        val stderr = if (log.isEmpty()) NativeCrash.tail(dataDir.resolve(NativeCrash.STDERR_LOG), STDERR_LINES) else emptyList()
        val sections = listOfNotNull(
            "最近两次打开，应用都没能启动完就被关闭了，上次停在「$step」这一步。\n$device",
            exit?.let { "系统记录的退出原因：$it" },
            when {
                log.isNotEmpty() -> (log.take(CRASH_LINES) + listOfNotNull("…（共 ${log.size} 行）".takeIf { log.size > CRASH_LINES })).joinToString("\n")
                stderr.isNotEmpty() -> "内核 stderr 最后 ${stderr.size} 行：\n" + stderr.joinToString("\n")
                else -> null
            },
            when {
                nativeLines == null -> "正在读取系统崩溃记录…"
                nativeLines.isNotEmpty() -> "系统崩溃记录（logcat -b crash）：\n" + nativeLines.joinToString("\n")
                log.isEmpty() && stderr.isEmpty() -> "内核和系统都没有留下崩溃日志：可能被系统直接强杀。用 adb logcat 抓取 DEBUG 段可以看到原因。"
                else -> null
            },
            "把这一屏拍照发到 GitHub issue，可以帮助定位问题。",
        )
        return sections.joinToString("\n\n")
    }

    /** Why Android says the app's last process ended; null before Android 11, which keeps no record. */
    fun lastExit(context: Context): String? {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return null
        val exit = runCatching {
            context.getSystemService(ActivityManager::class.java).getHistoricalProcessExitReasons(null, 0, 0)
                .firstOrNull { it.processName == context.packageName }
        }.getOrNull() ?: return null
        val reason = when (exit.reason) {
            ApplicationExitInfo.REASON_ANR -> "无响应（ANR）"
            ApplicationExitInfo.REASON_CRASH -> "Java 崩溃"
            ApplicationExitInfo.REASON_CRASH_NATIVE -> "原生崩溃"
            ApplicationExitInfo.REASON_LOW_MEMORY -> "内存不足"
            ApplicationExitInfo.REASON_SIGNALED -> "被信号 ${exit.status} 结束"
            ApplicationExitInfo.REASON_USER_REQUESTED -> "用户清理或强行停止"
            else -> "代码 ${exit.reason}"
        }
        return listOfNotNull(reason, exit.description?.takeIf { it.isNotBlank() }).joinToString(" · ")
    }

    /** The device line of [crashReport]: what an issue about a crash on start needs to name. */
    fun deviceLine(context: Context): String {
        val abi = runningAbi(context).orEmpty()
        return "Android ${Build.VERSION.RELEASE}（API ${Build.VERSION.SDK_INT}）· $abi" +
            " · ${Build.MANUFACTURER} ${Build.MODEL} · ${BuildConfig.VERSION_NAME}"
    }

    fun parse(raw: String): CoreStart {
        val endpoint = runCatching { CoreJson.decodeFromString(CoreEndpoint.serializer(), raw) }
            .getOrElse { return CoreStart.Failed("startCore 返回了无法解析的结果") }
        return when {
            endpoint.error.isNotEmpty() -> CoreStart.Failed(endpoint.error)
            endpoint.apiBaseUrl.isEmpty() || endpoint.token.isEmpty() -> CoreStart.Failed("startCore 没有返回 apiBaseUrl/token")
            else -> CoreStart.Ready(endpoint)
        }
    }

    fun stop() {
        if (CoreBridge.isLoaded) runCatching { CoreBridge.stopCore() }
    }

    fun trimMemory(level: Int) {
        if (CoreBridge.isLoaded) runCatching { CoreBridge.trimMemory(level) }
    }

    private fun deviceId(context: Context): String {
        val prefs = context.getSharedPreferences("core", Context.MODE_PRIVATE)
        return prefs.getString("deviceId", null) ?: "android-tv-${UUID.randomUUID()}".also {
            prefs.edit().putString("deviceId", it).apply()
        }
    }

    private fun deviceName(context: Context): String {
        val name = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N_MR1) {
            runCatching { Settings.Global.getString(context.contentResolver, Settings.Global.DEVICE_NAME) }.getOrNull()
        } else {
            null
        }
        return name?.takeIf { it.isNotBlank() } ?: "${Build.MANUFACTURER} ${Build.MODEL}".trim()
    }
}
