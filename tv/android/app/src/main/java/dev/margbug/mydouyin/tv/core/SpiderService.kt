package dev.margbug.mydouyin.tv.core

import android.app.Service
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Binder
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Parcel
import android.os.ParcelFileDescriptor
import android.system.Os
import android.system.OsConstants
import android.webkit.WebView
import java.io.FileInputStream
import java.io.FileOutputStream
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okio.AsyncTimeout

/**
 * Runs this thread's looper in the place of the one that called, and goes on after a message throws. Plugins
 * post dialogs to the main thread, where one that fails, as without [SpiderActivity], would end the process (#1611).
 */
internal fun surviveCrashes(onCrash: (Throwable) -> Unit) {
    while (true) {
        try { return Looper.loop() } catch (t: Throwable) { onCrash(t) }
    }
}

// Native plugins can abort ART. Only this private process loads their code.
class SpiderService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val spider by lazy { LocalSpider(application) }
    private val endpoint = object : Binder() {
        override fun onTransact(code: Int, data: Parcel, reply: Parcel?, flags: Int): Boolean {
            if (code != IBinder.FIRST_CALL_TRANSACTION) return super.onTransact(code, data, reply, flags)
            val socket = data.readFileDescriptor() ?: return false
            scope.launch {
                socket.use {
                    runCatching {
                        val frame = FileInputStream(it.fileDescriptor).bufferedReader().readLine() ?: return@runCatching
                        val request = CoreJson.decodeFromString<BridgeRequest>(frame)
                        val result = spider.handle(request.method, request.params)
                        FileOutputStream(it.fileDescriptor).write(result.toString().toByteArray())
                    }
                }
            }
            return true
        }
    }

    override fun onCreate() {
        super.onCreate()
        // A plugin's WebView would crash this process for sharing the app's data directory.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) runCatching { WebView.setDataDirectorySuffix("tvbox_dex") }
        Handler(Looper.getMainLooper()).post { surviveCrashes(spider::crashedOnMain) }
    }

    override fun onBind(intent: Intent): IBinder = endpoint

    override fun onDestroy() {
        scope.cancel()
        spider.close()
        SpiderScreen.close()
        super.onDestroy()
    }
}

internal class SpiderConnection(private val context: Context) : ServiceConnection {
    private var bound = false
    private var closed = false
    private var service = CompletableDeferred<IBinder>()

    @Synchronized private fun connect(): CompletableDeferred<IBinder> {
        check(!closed)
        if (!bound) {
            bound = context.bindService(Intent(context, SpiderService::class.java), this, Context.BIND_AUTO_CREATE)
            check(bound)
        }
        return service
    }

    @Synchronized override fun onServiceConnected(name: ComponentName, binder: IBinder) {
        service.complete(binder)
    }

    @Synchronized override fun onServiceDisconnected(name: ComponentName) {
        service.cancel()
        service = CompletableDeferred()
    }

    @Synchronized fun close() {
        closed = true
        service.cancel()
        if (bound) context.unbindService(this)
        bound = false
    }

    // Send only a socket descriptor through Binder. Spider responses can exceed
    // its shared 1 MiB transaction limit. Process death closes the peer on EOF.
    suspend fun handle(request: BridgeRequest): JsonObject {
        if (request.method == "/health") return buildJsonObject { put("status", "ok"); put("version", "android-dex") }
        val binder = withTimeout(5_000) { connect().await() }
        val (client, remote) = ParcelFileDescriptor.createSocketPair()
        return client.use {
            remote.use {
                val data = Parcel.obtain()
                try {
                    data.writeFileDescriptor(remote.fileDescriptor)
                    check(binder.transact(IBinder.FIRST_CALL_TRANSACTION, data, null, IBinder.FLAG_ONEWAY))
                } finally {
                    data.recycle()
                }
            }
            val fd = client.fileDescriptor
            // setsockoptTimeval is public only from API 29. Shutdown also unblocks a stalled write.
            val timeout = object : AsyncTimeout() {
                override fun timedOut() {
                    runCatching { Os.shutdown(fd, OsConstants.SHUT_RDWR) }
                }
            }
            timeout.timeout(LocalSpider.LIMIT_MS + 2_000, TimeUnit.MILLISECONDS)
            val result = timeout.withTimeout {
                FileOutputStream(fd).write((CoreJson.encodeToString(BridgeRequest.serializer(), request) + "\n").toByteArray())
                FileInputStream(fd).bufferedReader().readLine()
            }
            if (result == null) buildJsonObject { put("code", 1); put("stage", "process") }
            else CoreJson.decodeFromString<JsonObject>(result)
        }
    }
}
