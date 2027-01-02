package dev.margbug.mydouyin.tv

import android.content.ComponentName
import android.content.Intent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [23])
class LegacyLauncherTest {
    @Test fun theDefaultIconLaunchesWithoutAliasResolution() {
        val activity = Robolectric.buildActivity(MainActivity::class.java).create().get()
        for (category in listOf(Intent.CATEGORY_LAUNCHER, Intent.CATEGORY_LEANBACK_LAUNCHER)) {
            val intent = Intent(Intent.ACTION_MAIN).addCategory(category).setPackage(activity.packageName)
            val entry = activity.packageManager.queryIntentActivities(intent, 0).single().activityInfo
            assertEquals(MainActivity::class.java.name, entry.name)
            assertNull(entry.targetActivity)
        }
        assertEquals(ComponentName(activity, AppActivity::class.java), shadowOf(activity).nextStartedActivity.component)
        assertTrue(activity.isFinishing)
    }
}
