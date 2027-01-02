package dev.margbug.mydouyin.tv.ui

import android.content.Context
import android.view.View
import android.view.inputmethod.InputMethodManager
import android.webkit.WebView
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.unit.dp
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors

internal const val WEB_DIALOG_PAGE_HINT = "按返回键选择下方按钮"
internal const val WEB_DIALOG_ACTIONS_HINT = "左右键选择，确认键执行；上键回到网页，返回键关闭"

/**
 * A remote's way between a dialog's web page and the buttons under it (#1940). The page keeps the arrow keys to
 * itself, so Back leaves it for the buttons with everything done in it kept; ↑ goes back in, and only Back on the
 * buttons closes the dialog.
 */
internal class WebDialogRemote {
    /** The page, once there is one to go back to. */
    var page by mutableStateOf<WebView?>(null)
    var onActions by mutableStateOf(false)
    private val firstAction = FocusRequester()

    /** Marks the button Back lands on. */
    fun Modifier.firstAction(): Modifier = focusRequester(firstAction)

    fun focusPage() {
        val page = page ?: return
        // Else the page's first link takes the focus from the field it was left in.
        page.settings.setNeedInitialFocus(false)
        page.requestFocus()
    }

    fun focusActions(): Boolean = runCatching { firstAction.requestFocus() }.getOrDefault(false)
}

/** What Back does now, for a remote's user to read. Nothing on a touch screen. */
@Composable
internal fun WebDialogHint(remote: WebDialogRemote) {
    if (!LocalIsTv.current || remote.page == null) return
    Text(
        if (remote.onActions) WEB_DIALOG_ACTIONS_HINT else WEB_DIALOG_PAGE_HINT,
        style = MaterialTheme.typography.labelLarge,
        color = LocalAccent.current,
        maxLines = 1,
    )
}

/** The buttons under the page; [busy], [progress] stands in their place and Back closes as before. */
@Composable
internal fun WebDialogActions(
    remote: WebDialogRemote,
    busy: Boolean,
    progress: String,
    buttons: @Composable WebDialogRemote.() -> Unit,
) {
    val isTv = LocalIsTv.current
    BackHandler(enabled = isTv && !busy && !remote.onActions && remote.page != null) {
        if (remote.page?.hideKeyboard() != true) remote.focusActions()
    }
    Row(
        Modifier.fillMaxWidth()
            .onFocusChanged { remote.onActions = it.hasFocus }
            .onPreviewKeyEvent {
                if (!isTv || it.key != Key.DirectionUp) return@onPreviewKeyEvent false
                if (it.type == KeyEventType.KeyDown) remote.focusPage()
                true
            },
        horizontalArrangement = Arrangement.spacedBy(10.dp, Alignment.End),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (busy) Text(progress, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim) else remote.buttons()
    }
    // A login turned down brings the buttons back, and the focus they took with them.
    var wasBusy by remember { mutableStateOf(false) }
    if (isTv) LaunchedEffect(busy) {
        if (!busy && wasBusy) {
            withFrameNanos { }
            remote.focusActions()
        }
        wasBusy = busy
    }
}

/** Puts the soft keyboard away; false when none is up. Most keyboards take Back for this before the app sees it. */
private fun View.hideKeyboard(): Boolean {
    if (ViewCompat.getRootWindowInsets(this)?.isVisible(WindowInsetsCompat.Type.ime()) != true) return false
    return (context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager).hideSoftInputFromWindow(windowToken, 0)
}
