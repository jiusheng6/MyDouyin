package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.runtime.mutableStateListOf
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.ui.CreatorUi
import dev.margbug.mydouyin.tv.ui.DetailUi
import dev.margbug.mydouyin.tv.ui.LiveList
import dev.margbug.mydouyin.tv.ui.PlaybackQueue

/** A page pushed above the touch shell. Each keeps the state needed to show it again when popped back to. */
sealed interface PhoneRoute {
    data class Detail(val ui: DetailUi) : PhoneRoute
    data class Creator(val ui: CreatorUi) : PhoneRoute

    /** A post that was open as a modal when another page was pushed from it. */
    data class DynamicPost(val card: MediaCard) : PhoneRoute

    /** The swipe player an author's page was opened from (#1593): [request], once it had opened, at [positionSec]. */
    data class ShortFeed(val queue: PlaybackQueue, val request: PlayRequest?, val positionSec: Int) : PhoneRoute

    /** The long player another page was opened from (#1715), playing [request] of [card] at [positionSec]. */
    data class LongPlayer(
        val card: MediaCard?,
        val queue: PlaybackQueue?,
        val liveList: LiveList?,
        val request: PlayRequest,
        val live: Boolean,
        val positionSec: Int,
    ) : PhoneRoute
}

/**
 * The touch push stack (iOS: the tab's `UINavigationController`). The remote state machine
 * shows one detail or creator layer at a time; this remembers the pages under it so Back,
 * the header back button and the edge swipe step Detail → Creator → Detail one page at a time.
 * The bottom entry is the page opened from the tabs; an empty stack means the tabs are on top.
 */
class PhoneNavStack {
    private val entries = mutableStateListOf<PhoneRoute>()

    val depth: Int get() = entries.size
    val top: PhoneRoute? get() = entries.lastOrNull()

    /** The page [top] was opened from. */
    val below: PhoneRoute? get() = entries.getOrNull(entries.lastIndex - 1)

    fun push(route: PhoneRoute) {
        entries += route
    }

    /** Refreshes the top entry with the page's current state before it is covered. */
    fun replaceTop(route: PhoneRoute) {
        if (entries.isNotEmpty()) entries[entries.lastIndex] = route
    }

    /** Drops the top entry and returns the one now on top. */
    fun pop(): PhoneRoute? {
        if (entries.isNotEmpty()) entries.removeAt(entries.lastIndex)
        return entries.lastOrNull()
    }

    fun clearLocalWatches() {
        for (i in entries.indices) {
            val route = entries[i] as? PhoneRoute.Detail ?: continue
            if (route.ui.locallyWatched.isNotEmpty()) entries[i] = PhoneRoute.Detail(route.ui.copy(locallyWatched = emptySet()))
        }
    }

    fun clear() = entries.clear()
}
