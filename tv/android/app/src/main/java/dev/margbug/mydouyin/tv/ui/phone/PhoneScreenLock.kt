package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.runtime.Composable
import dev.margbug.mydouyin.tv.player.TouchLock
import dev.margbug.mydouyin.tv.player.TouchLockLayer

/**
 * 锁定屏幕 on a phone player (#164, #1119): [TouchLockLayer] over the whole player, and while locked a back press
 * does not leave either; it brings up the unlock key with its hint, as a tap does. The state lives in the player
 * screen, so leaving the player unlocks.
 */
@Composable
internal fun BoxScope.PhoneScreenLock(lock: TouchLock, controlsShown: Boolean, onChange: (TouchLock) -> Unit) {
    BackHandler(enabled = lock.locked) { onChange(lock.screenTapped()) }
    TouchLockLayer(lock, controlsShown, onChange)
}
