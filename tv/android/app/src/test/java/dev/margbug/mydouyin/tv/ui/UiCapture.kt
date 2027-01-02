package dev.margbug.mydouyin.tv.ui

import android.graphics.Bitmap
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.ViewRootForTest
import androidx.core.view.drawToBitmap
import dev.margbug.mydouyin.tv.BuildConfig
import kotlin.math.roundToInt
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.ComposeTestRule
import androidx.compose.ui.test.onRoot
import java.io.File

/** Legacy Compose waits for a PixelCopy callback that Robolectric never delivers. */
internal fun SemanticsNodeInteraction.capturePixels(): ImageBitmap {
    if (!BuildConfig.APPLICATION_ID.endsWith(".legacy")) return captureToImage()
    val node = fetchSemanticsNode()
    val bitmap = (node.root as ViewRootForTest).view.drawToBitmap()
    val rect = node.boundsInRoot
    return Bitmap.createBitmap(bitmap, rect.left.roundToInt(), rect.top.roundToInt(),
        rect.width.roundToInt(), rect.height.roundToInt()).asImageBitmap()
}

internal fun ComposeTestRule.saveUiCapture(name: String, node: () -> SemanticsNodeInteraction = { onRoot() }) {
    val directory = System.getenv("MYDOUYIN_SHOTS") ?: return
    val image = node().capturePixels().asAndroidBitmap()
    File(directory, "$name.png").outputStream().use { image.compress(Bitmap.CompressFormat.PNG, 100, it) }
}
