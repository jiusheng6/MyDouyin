package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpRect
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.sp
import androidx.compose.ui.unit.width
import dev.margbug.mydouyin.tv.core.LiveGuest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

internal const val LIVE_GUEST_TAG = "live_guest"

/** A room swiped past is not asked about; the core asks 抖音 itself only when the picture shows other people. */
private const val GUESTS_FIRST_MS = 1_500L
private const val GUESTS_EVERY_MS = 4_000L

/** The narrowest seat a name fits in; a narrower one's goes to the row. */
private val MIN_SEAT_WIDTH = 64.dp

/** How far down an upright feed names may be: the chat's lines begin under it, and a room of four or eight ends over it. */
internal const val FEED_GUESTS_FLOOR = 0.67f

/** Who is on mic in the room playing (#1973), read again as it goes on; empty where the platform does not tell. */
@Composable
internal fun rememberLiveGuests(vm: AppViewModel, session: PlaySession?): List<LiveGuest> {
    val endpoint = session?.takeIf { it.isLive }?.liveGuestsEndpoint.orEmpty()
    var guests by remember(endpoint) { mutableStateOf(emptyList<LiveGuest>()) }
    val core = vm.client
    LaunchedEffect(core, endpoint) {
        if (core == null || endpoint.isEmpty()) return@LaunchedEffect
        delay(GUESTS_FIRST_MS)
        while (true) {
            try {
                guests = core.liveGuests(endpoint)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // The names are an extra: those known stay until the next answer.
            }
            delay(GUESTS_EVERY_MS)
        }
    }
    return guests
}

/** The guests whose names go in their own part of [picture], and those left for a [LiveGuestRow]. */
internal class SeatedGuests(val seated: List<Pair<LiveGuest, DpRect>>, val others: List<LiveGuest>)

/**
 * Seats [guests] on [picture], within a [stage] of that size: a name needs a part wide enough, and above [floor], where
 * the chat and the keys begin. [picture] is null for one that is turned or mirrored.
 */
internal fun seatGuests(guests: List<LiveGuest>, picture: DpRect?, stage: DpSize, floor: Dp): SeatedGuests {
    val (seated, others) = guests.map { g ->
        val s = g.seat
        g to if (s == null || picture == null) null else DpRect(
            left = (picture.left + picture.width * s.x).coerceAtLeast(0.dp),
            top = picture.top + picture.height * s.y,
            right = (picture.left + picture.width * (s.x + s.w)).coerceAtMost(stage.width),
            bottom = picture.top + picture.height * (s.y + s.h),
        ).takeIf { it.width >= MIN_SEAT_WIDTH && it.top >= 0.dp && it.bottom <= floor }
    }.partition { it.second != null }
    return SeatedGuests(seated.map { (g, at) -> g to at!! }, others.map { it.first })
}

/** Each name small in the lower right corner of its part of the picture, as 抖音 has them. */
@Composable
internal fun LiveGuestTags(seated: List<Pair<LiveGuest, DpRect>>, onOpen: (LiveGuest) -> Unit, modifier: Modifier = Modifier) {
    Box(modifier) {
        seated.forEach { (guest, at) ->
            Box(Modifier.offset(at.left, at.top).size(at.width, at.height), contentAlignment = Alignment.BottomEnd) {
                LiveGuestTag(guest, onOpen)
            }
        }
    }
}

/** The names the picture has no place for, in a line. */
@Composable
internal fun LiveGuestRow(guests: List<LiveGuest>, onOpen: (LiveGuest) -> Unit, modifier: Modifier = Modifier) {
    if (guests.isEmpty()) return
    Row(modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(0.dp)) {
        guests.forEach { LiveGuestTag(it, onOpen) }
    }
}

@Composable
private fun LiveGuestTag(guest: LiveGuest, onOpen: (LiveGuest) -> Unit) {
    // The finger's target reaches past the small pill.
    Box(Modifier.clickable(role = Role.Button, onClickLabel = if (guest.id.isEmpty()) "打开主页" else "进入直播间") { onOpen(guest) }.testTag(LIVE_GUEST_TAG).padding(start = 6.dp, end = 6.dp, top = 10.dp, bottom = 6.dp)) {
        PhoneText(
            guest.name,
            Modifier.background(Color(0x73000000), CircleShape).padding(horizontal = 8.dp, vertical = 3.dp),
            style = PhoneTypography.meta.copy(fontSize = 11.sp), color = Color(0xF2FFFFFF), maxLines = 1,
        )
    }
}
