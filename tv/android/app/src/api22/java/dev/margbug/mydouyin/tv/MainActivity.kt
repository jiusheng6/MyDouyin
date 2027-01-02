package dev.margbug.mydouyin.tv

import android.app.Activity
import android.content.Intent
import android.os.Bundle

/** Old Coocaa launchers need a real activity (#2018). Keep the component AppIcon toggles (#1650). */
class MainActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        startActivity(Intent(this, AppActivity::class.java))
        finish()
    }
}
