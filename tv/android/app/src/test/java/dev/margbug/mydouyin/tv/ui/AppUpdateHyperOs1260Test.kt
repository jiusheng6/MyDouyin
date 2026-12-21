package dev.margbug.mydouyin.tv.ui

import android.app.Activity
import android.content.ComponentName
import android.content.ContextWrapper
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageInstaller
import android.net.Uri
import androidx.core.content.FileProvider
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/**
 * Regression tests for #1260: Android 14 + Xiaomi HyperOS 2 in-app APK update launch.
 */
@RunWith(RobolectricTestRunner::class)
class AppUpdateHyperOs1260Test {

    @Before
    fun resetState() {
        FileProvider::class.java.getDeclaredField("sCache").apply {
            isAccessible = true
            (get(null) as? MutableMap<*, *>)?.clear()
        }
        ApkInstall.onAppForeground(RuntimeEnvironment.getApplication())
    }

    @After
    fun cleanUp() {
        ApkInstall.onAppForeground(RuntimeEnvironment.getApplication())
    }

    @Test
    @Config(sdk = [34])
    fun actionViewFallbackStagesApkToExternalCacheSetsClipDataAndGrantsInstallerPermission() {
        val base = RuntimeEnvironment.getApplication()
        val extCache = checkNotNull(base.externalCacheDir) { "Robolectric should provide externalCacheDir" }
        val stale = File(File(extCache, "update").apply { mkdirs() }, "mydouyin-tv-0.4.7-arm64-v8a.apk").apply {
            writeBytes(byteArrayOf(9, 9, 9))
        }
        val apkBytes = ByteArray(2048) { (it and 0xff).toByte() }
        val apk = File(File(base.cacheDir, "core/update/1").apply { mkdirs() }, "mydouyin-tv-0.4.8-arm64-v8a.apk")
            .apply { writeBytes(apkBytes) }

        val shadowPm = Shadows.shadowOf(base.packageManager)
        val installerComponent = ComponentName("com.miui.packageinstaller", "com.miui.packageinstaller.InstallStart")
        shadowPm.addActivityIfNotPresent(installerComponent)
        shadowPm.addIntentFilterForActivity(
            installerComponent,
            IntentFilter(Intent.ACTION_VIEW).apply {
                addCategory(Intent.CATEGORY_DEFAULT)
                addDataType("application/vnd.android.package-archive")
            },
        )

        val launched = mutableListOf<Intent>()
        val granted = mutableListOf<Triple<String, Uri, Int>>()
        val ctx = object : ContextWrapper(base) {
            override fun startActivity(intent: Intent) {
                launched += intent
            }

            override fun grantUriPermission(toPackage: String?, uri: Uri?, modeFlags: Int) {
                if (toPackage != null && uri != null) {
                    granted += Triple(toPackage, uri, modeFlags)
                }
            }
        }

        assertEquals(ApkInstallResult.StartedFallback, ApkInstall.startViaActionView(ctx, apk))

        val staged = File(File(extCache, "update"), apk.name)
        assertTrue("APK should be staged in externalCacheDir/update/", staged.isFile)
        assertArrayEquals(apkBytes, staged.readBytes())
        assertFalse("stale staged APK should be removed", stale.exists())

        val intent = launched.single()
        assertEquals(Intent.ACTION_VIEW, intent.action)
        assertEquals("application/vnd.android.package-archive", intent.type)
        val uri = checkNotNull(intent.data)
        assertEquals("content", uri.scheme)
        assertEquals("${base.packageName}.update", uri.authority)
        assertTrue("URI should point to external cache root, got $uri", uri.path?.startsWith("/ext_update/") == true)
        assertTrue(intent.flags and Intent.FLAG_GRANT_READ_URI_PERMISSION != 0)
        assertTrue(intent.flags and Intent.FLAG_ACTIVITY_NEW_TASK != 0)

        val clipData = intent.clipData
        assertNotNull("ClipData must carry the content URI for HyperOS trampoline forwarding", clipData)
        assertEquals(uri, clipData!!.getItemAt(0).uri)

        assertTrue(
            "expected explicit read grant to com.miui.packageinstaller, got $granted",
            granted.any { (pkg, grantedUri, flags) ->
                pkg == "com.miui.packageinstaller" &&
                    grantedUri == uri &&
                    (flags and Intent.FLAG_GRANT_READ_URI_PERMISSION) != 0
            },
        )
    }

    @Test
    @Config(sdk = [34])
    fun actionViewFallbackUsesCacheDirWhenExternalCacheUnavailable() {
        val base = RuntimeEnvironment.getApplication()
        val apk = File(File(base.cacheDir, "core/update/2").apply { mkdirs() }, "mydouyin-tv-0.4.8-arm64-v8a.apk")
            .apply { writeBytes(ByteArray(1024) { 3 }) }
        val launched = mutableListOf<Intent>()
        val ctx = object : ContextWrapper(base) {
            override fun getExternalCacheDir(): File? = null
            override fun startActivity(intent: Intent) {
                launched += intent
            }
        }

        assertEquals(ApkInstallResult.StartedFallback, ApkInstall.startViaActionView(ctx, apk))

        val intent = launched.single()
        val uri = checkNotNull(intent.data)
        assertEquals("content", uri.scheme)
        assertEquals("${base.packageName}.update", uri.authority)
        assertTrue("fallback URI should use cache-path root, got $uri", uri.path?.startsWith("/update/") == true)
        assertEquals(uri, intent.clipData?.getItemAt(0)?.uri)
    }

    @Test
    @Config(sdk = [34])
    fun receiverLaunchesConfirmationViaForegroundActivityOnAndroid14() {
        val base = RuntimeEnvironment.getApplication()
        val apk = File(File(base.cacheDir, "core/update/3").apply { mkdirs() }, "mydouyin-tv-0.4.8-arm64-v8a.apk")
            .apply { writeBytes(ByteArray(512) { 5 }) }

        val controller = Robolectric.buildActivity(Activity::class.java).setup()
        val activity = controller.get()
        val receiverLaunched = mutableListOf<Intent>()
        val receiverCtx = object : ContextWrapper(base) {
            override fun startActivity(intent: Intent) {
                receiverLaunched += intent
            }
        }

        ApkInstall.onAppForeground(activity)
        val confirm = Intent("android.content.pm.action.CONFIRM_INSTALL")
        ApkInstallReceiver().onReceive(
            receiverCtx,
            Intent(ApkInstall.ACTION_INSTALL_RESULT)
                .putExtra(PackageInstaller.EXTRA_SESSION_ID, 701)
                .putExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_PENDING_USER_ACTION)
                .putExtra(Intent.EXTRA_INTENT, confirm)
                .putExtra(ApkInstall.EXTRA_APK_PATH, apk.absolutePath),
        )

        assertTrue("BroadcastReceiver context must not be used when foreground Activity is live", receiverLaunched.isEmpty())
        val startedByActivity = Shadows.shadowOf(activity).nextStartedActivity
        assertNotNull("foreground Activity should launch confirmation UI", startedByActivity)
        assertEquals("android.content.pm.action.CONFIRM_INSTALL", startedByActivity.action)

        // Once the Activity is finishing, launch falls back to the caller context cleanly.
        activity.finish()
        ApkInstallReceiver().onReceive(
            receiverCtx,
            Intent(ApkInstall.ACTION_INSTALL_RESULT)
                .putExtra(PackageInstaller.EXTRA_SESSION_ID, 702)
                .putExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_PENDING_USER_ACTION)
                .putExtra(Intent.EXTRA_INTENT, confirm)
                .putExtra(ApkInstall.EXTRA_APK_PATH, apk.absolutePath),
        )
        assertEquals(1, receiverLaunched.size)
        assertEquals("android.content.pm.action.CONFIRM_INSTALL", receiverLaunched.single().action)
    }

    @Test
    @Config(sdk = [34])
    fun unpromptedInvalidAndAbortedSessionsFallBackWhileConfirmedAbortStaysCancelled() {
        val base = RuntimeEnvironment.getApplication()
        val apk = File(File(base.cacheDir, "core/update/4").apply { mkdirs() }, "mydouyin-tv-0.4.8-arm64-v8a.apk")
            .apply { writeBytes(ByteArray(512) { 7 }) }
        val launched = mutableListOf<Intent>()
        val ctx = object : ContextWrapper(base) {
            override fun startActivity(intent: Intent) {
                launched += intent
            }
        }
        val events = mutableListOf<ApkInstallEvent>()
        val job = CoroutineScope(Dispatchers.Unconfined).launch { ApkInstall.events.collect { events += it } }
        try {
            for ((sessionId, status) in listOf(
                801 to PackageInstaller.STATUS_FAILURE_INVALID,
                802 to PackageInstaller.STATUS_FAILURE_ABORTED,
            )) {
                launched.clear()
                ApkInstallReceiver().onReceive(
                    ctx,
                    Intent(ApkInstall.ACTION_INSTALL_RESULT)
                        .putExtra(PackageInstaller.EXTRA_SESSION_ID, sessionId)
                        .putExtra(PackageInstaller.EXTRA_STATUS, status)
                        .putExtra(PackageInstaller.EXTRA_STATUS_MESSAGE, "rejected by hyperos")
                        .putExtra(ApkInstall.EXTRA_APK_PATH, apk.absolutePath),
                )
                assertEquals("unprompted status=$status should fall back to ACTION_VIEW", 1, launched.size)
                assertEquals(Intent.ACTION_VIEW, launched.single().action)
                assertNotNull(launched.single().clipData)
            }

            // After confirmation UI was shown, ABORTED is a real user cancellation (no fallback).
            launched.clear()
            events.clear()
            ApkInstall.markSessionConfirmed(803)
            ApkInstallReceiver().onReceive(
                ctx,
                Intent(ApkInstall.ACTION_INSTALL_RESULT)
                    .putExtra(PackageInstaller.EXTRA_SESSION_ID, 803)
                    .putExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE_ABORTED)
                    .putExtra(ApkInstall.EXTRA_APK_PATH, apk.absolutePath),
            )
            assertTrue("confirmed abort should not relaunch ACTION_VIEW", launched.isEmpty())
            assertEquals(listOf<ApkInstallEvent>(ApkInstallEvent.Aborted), events)

            // Real deterministic errors (signature conflict, storage full, incompatible) must not fall back.
            for ((sessionId, status) in listOf(
                804 to PackageInstaller.STATUS_FAILURE_CONFLICT,
                805 to PackageInstaller.STATUS_FAILURE_STORAGE,
                806 to PackageInstaller.STATUS_FAILURE_INCOMPATIBLE,
            )) {
                launched.clear()
                events.clear()
                ApkInstallReceiver().onReceive(
                    ctx,
                    Intent(ApkInstall.ACTION_INSTALL_RESULT)
                        .putExtra(PackageInstaller.EXTRA_SESSION_ID, sessionId)
                        .putExtra(PackageInstaller.EXTRA_STATUS, status)
                        .putExtra(ApkInstall.EXTRA_APK_PATH, apk.absolutePath),
                )
                assertTrue("status=$status must report failure directly", launched.isEmpty())
                assertTrue(events.single() is ApkInstallEvent.Failed)
            }
        } finally {
            job.cancel()
        }
    }
}
