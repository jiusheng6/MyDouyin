package dev.margbug.mydouyin.tv.core

import android.app.Activity
import android.app.ActivityManager
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.Process
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull

/**
 * The window a plugin's dialogs belong to (#1943). Plugins take no Activity from their host: their own
 * Init.getActivity() looks through the Activities of its process for one that is not paused. So this is a real one
 * in :tvbox_dex, see-through and empty, in front only while [SpiderScreen] has a use for it.
 */
class SpiderActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Android brings it back after the process died, when no plugin waits for it any more.
        if (savedInstanceState != null) finish()
    }

    override fun onResume() {
        super.onResume()
        SpiderScreen.resumed(this)
    }

    override fun onPause() {
        SpiderScreen.paused(this)
        super.onPause()
    }

    /** A dialog takes the focus, and its end gives it back. */
    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        SpiderScreen.focused(hasFocus)
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        SpiderScreen.dismiss()
        finish()
    }
}

/** Opens [SpiderActivity] for the calls that need it, and closes it once they and their dialogs are over. */
internal object SpiderScreen {
    private const val OPEN_MS = 5_000L
    /** Between two dialogs, such as a list of netdisks and the code of the one picked. */
    private const val SETTLE_MS = 3_000L
    /** A dialog posted just before the reply takes the focus only now. */
    private const val RELEASE_MS = 500L

    private class User(val onDismiss: () -> Unit, var dialog: Boolean)

    private val main = Handler(Looper.getMainLooper())
    private val front = MutableStateFlow<SpiderActivity?>(null)
    private val users = mutableMapOf<Any, User>()
    private val close = Runnable {
        val activity = front.value
        if (activity != null && activity.hasWindowFocus() && synchronized(users) { users.isEmpty() }) activity.finish()
    }

    /** Keeps the screen in front for [user] until [release]. [onDismiss] runs when Back closes it before that. */
    suspend fun open(context: Context, user: Any, onDismiss: () -> Unit): Boolean {
        val open = front.value
        if (open == null) {
            if (!appInFront(context)) return false
            // NO_USER_ACTION: the app would take the start for the user leaving it, and go into picture-in-picture.
            val intent = Intent(context, SpiderActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_ANIMATION or Intent.FLAG_ACTIVITY_NO_USER_ACTION)
            try { context.startActivity(intent) } catch (_: ActivityNotFoundException) { return false }
        }
        synchronized(users) { users[user] = User(onDismiss, dialog = open != null && !open.hasWindowFocus()) }
        return (withTimeoutOrNull(OPEN_MS) { front.first { it != null } } != null).also { if (!it) release(user) }
    }

    fun release(user: Any) {
        if (synchronized(users) { users.remove(user) } != null) closeIn(RELEASE_MS)
    }

    /** Whether a dialog has come up since [user] opened the screen. */
    fun showedDialog(user: Any): Boolean = synchronized(users) { users[user]?.dialog == true }

    fun focused(hasFocus: Boolean) {
        if (hasFocus) closeIn(SETTLE_MS) else synchronized(users) { users.values.forEach { it.dialog = true } }
    }

    private fun closeIn(ms: Long) {
        main.removeCallbacks(close)
        main.postDelayed(close, ms)
    }

    fun dismiss() = synchronized(users) { users.values.toList().also { users.clear() } }.forEach { it.onDismiss() }

    /** Closes the screen with the engine whose plugins it serves. */
    fun close() {
        main.post { front.value?.finish() }
    }

    // Android marks an Activity as no longer paused only after onResume, and plugins go by that mark.
    fun resumed(activity: SpiderActivity) {
        main.post { if (!activity.isFinishing) front.value = activity }
    }

    fun paused(activity: SpiderActivity) {
        front.compareAndSet(activity, null)
    }

    /** Older Androids let a background app start an Activity over whatever is on the screen. */
    private fun appInFront(context: Context): Boolean {
        val manager = context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        return manager.runningAppProcesses.orEmpty().any {
            it.uid == Process.myUid() && it.importance == ActivityManager.RunningAppProcessInfo.IMPORTANCE_FOREGROUND
        }
    }
}
