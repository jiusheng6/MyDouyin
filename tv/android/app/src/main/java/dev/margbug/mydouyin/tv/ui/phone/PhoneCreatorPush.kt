package dev.margbug.mydouyin.tv.ui.phone

import android.view.View
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.SidewaysPan
import dev.margbug.mydouyin.tv.player.SidewaysSwipe
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.CreatorUi
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

private const val PUSH_MS = 280

/**
 * The author's page coming in from the right over the swipe player (#1660): it follows a leftward drag, or slides
 * in at a tap. The video plays on under it, and the player is left only once the page covers it.
 */
@Stable
internal class CreatorPush(
    private val vm: AppViewModel,
    private val scope: CoroutineScope,
    private val view: View,
    private val swipePx: Float,
) : SidewaysPan {
    /** The page coming in, null when none is. */
    var page by mutableStateOf<CreatorUi?>(null)
        private set
    var offsetPx by mutableFloatStateOf(0f)
        private set

    /** How much of the page is on screen, 0 to 1. */
    val shown: Float get() = 1f - offsetPx / view.width.coerceAtLeast(1)

    override fun begin() {
        offsetPx = view.width.toFloat()
        page = vm.playerCreator()
    }

    override fun moveTo(dx: Float) {
        offsetPx = (view.width + dx).coerceIn(0f, view.width.toFloat())
    }

    override fun release(dx: Float) = settle(open = dx <= -swipePx)

    fun open() {
        if (page != null) return
        begin()
        settle(open = true)
    }

    private fun settle(open: Boolean) {
        val ui = page ?: return
        if (open) vm.ensureCreatorFeed(ui)
        scope.launch {
            animate(offsetPx, if (open) 0f else view.width.toFloat(), animationSpec = tween(PUSH_MS)) { v, _ -> offsetPx = v }
            if (open) vm.openCreator(ui)
            page = null
        }
    }
}

/** The one [dev.margbug.mydouyin.tv.ui.AppRoot] draws, null on a TV. */
internal val LocalCreatorPush = staticCompositionLocalOf<CreatorPush?> { null }

@Composable
internal fun rememberCreatorPush(vm: AppViewModel): CreatorPush {
    val scope = rememberCoroutineScope()
    val view = LocalView.current
    val swipePx = with(LocalDensity.current) { SidewaysSwipe.toPx() }
    return remember(vm, view, swipePx) { CreatorPush(vm, scope, view, swipePx) }
}

/** Opens the page of the author of the video on screen, sliding in where [LocalCreatorPush] is. */
@Composable
internal fun playerCreatorOpener(vm: AppViewModel): () -> Unit {
    val push = LocalCreatorPush.current ?: return vm::openCurrentPlayerCreator
    return push::open
}

/** The cover of a video left for a page over it, as the player shows it until the video is back. */
@Composable
internal fun LeftVideoCover(vm: AppViewModel, card: MediaCard) = Box(Modifier.fillMaxSize().background(Color.Black)) {
    val wide = PlaybackController.expectedAspectFor(card) > 1f
    Cover(vm.coverUrl(card), Modifier.fillMaxSize(), contentScale = if (wide) ContentScale.Fit else ContentScale.Crop)
}
