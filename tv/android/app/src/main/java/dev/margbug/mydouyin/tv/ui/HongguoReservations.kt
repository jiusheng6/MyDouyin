package dev.margbug.mydouyin.tv.ui

import android.content.SharedPreferences
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.hongguoReservationOnline
import dev.margbug.mydouyin.tv.core.hongguoSubscribeItemId
import dev.margbug.mydouyin.tv.core.isHongguoReservation
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

/** A 红果 drama or season still to come: OK on it offers the reservation instead of playing. */
internal val MediaCard.hongguoUpcoming: Boolean
    get() = source == Mode.HONGGUO && !hongguoReservationOnline && (reservationOnly() || isHongguoReservation || badge == "待上线")

/** 第2季, for one season of several. */
internal val MediaCard.seasonLabel: String
    get() = extra["seasonLabel"]?.jsonPrimitive?.contentOrNull.orEmpty()

private val SEASON_IN_TITLE = Regex("第\\s*[0-9一二三四五六七八九十百]+\\s*[季部]")

/** The drama and its season, which most titles already name. */
private fun nameWithSeason(title: String, season: String): String =
    if (season.isEmpty() || SEASON_IN_TITLE.containsMatchIn(title)) title else "$title $season"

/** When it is to come out, in 红果's words; empty when they give no date. */
private val MediaCard.releaseText: String
    get() = subtitle.removePrefix("同系列 · ").takeIf { "上线" in it && "未上线" !in it && "待上线" !in it }.orEmpty()

/**
 * One reservation as this TV knows it. [reservedAtMs] is when it was made here, 0 once the account
 * lists it; [notified] once it came out and the TV said so.
 */
@Serializable
internal data class HongguoReservation(
    val id: String,
    val itemId: String,
    val title: String,
    val season: String = "",
    val release: String = "",
    val reservedAtMs: Long = 0,
    val notified: Boolean = false,
) {
    /** The account lists a drama to come by its own number, and by the series once it is out. */
    fun matches(card: MediaCard): Boolean {
        val ids = setOf(card.id.removePrefix("reservation:"), card.hongguoSubscribeItemId)
        return card.source == Mode.HONGGUO && (id in ids || itemId in ids)
    }
}

private fun reservationOf(card: MediaCard, known: HongguoReservation? = null) = HongguoReservation(
    id = card.id.removePrefix("reservation:"),
    itemId = card.hongguoSubscribeItemId,
    title = card.title,
    season = card.seasonLabel.ifEmpty { known?.season.orEmpty() },
    release = card.releaseText.ifEmpty { known?.release.orEmpty() },
)

/** [changed] once this dialog reserved or cancelled: the focus then waits on 关闭, not on undoing it. */
internal data class ReservationUi(val card: MediaCard, val busy: Boolean = false, val changed: Boolean = false, val error: String = "")

/** A reserved drama that came out, under the name the reminder gives it. */
internal data class HongguoRelease(val card: MediaCard, val name: String)

private const val PREF_RESERVATIONS = "hongguoReservations"

/** How long a reservation just made may be missing from the account's list before it counts as cancelled elsewhere. */
private const val UNLISTED_GRACE_MS = 10 * 60_000L

/**
 * 预约 on the TV (#1942). The account's 我的预约 is the truth; this device keeps what it saw there
 * still to come, so that whatever comes out, even while the TV is off, is announced once.
 */
internal class HongguoReservations(private val vm: AppViewModel, private val prefs: SharedPreferences, private val scope: CoroutineScope) {
    private var known by mutableStateOf(
        prefs.getString(PREF_RESERVATIONS, null)
            ?.let { runCatching { CoreJson.decodeFromString<List<HongguoReservation>>(it) }.getOrNull() }.orEmpty(),
    )

    var dialog by mutableStateOf<ReservationUi?>(null)

    /** Out and not yet announced; [announce] moves them to [announced]. */
    var due by mutableStateOf<List<HongguoRelease>>(emptyList())
        private set
    var announced by mutableStateOf<List<HongguoRelease>>(emptyList())
        private set

    private var checkJob: Job? = null

    fun waiting(card: MediaCard): HongguoReservation? =
        if (vm.isSignedIn(Mode.HONGGUO)) known.firstOrNull { !it.notified && it.matches(card) } else null

    /** [card] as lists show it: 已预约 instead of 待上线 once it is. */
    fun marked(card: MediaCard): MediaCard =
        if (card.hongguoUpcoming && card.badge != "已预约" && waiting(card) != null) card.copy(badge = "已预约") else card

    private fun save(next: List<HongguoReservation>) {
        if (next == known) return
        known = next
        prefs.edit().putString(PREF_RESERVATIONS, CoreJson.encodeToString(next)).apply()
    }

    fun open(card: MediaCard) {
        if (card.isHongguoReservation) {
            val old = known.firstOrNull { it.matches(card) }
            save(known.filterNot { it.matches(card) } + reservationOf(card, old))
        }
        dialog = ReservationUi(card)
        vm.openPlayerModal(ModalKind.HONGGUO_RESERVATION)
        check()
    }

    fun check() {
        val c = vm.client ?: return
        if (vm.touchRouting || checkJob?.isActive == true) return
        checkJob = scope.launch {
            val listed = runCatching { c.hongguoReservations() }.getOrNull() ?: return@launch
            ensureActive()
            sync(listed)
        }
    }

    /** The account changed: what an earlier check still brings is of the last one. */
    fun recheck() {
        checkJob?.cancel()
        checkJob = null
        check()
    }

    /** The check while the TV is on, whatever is open: nothing to ask when nothing is awaited. */
    fun checkWaiting() {
        if (known.any { !it.notified }) check()
    }

    private fun sync(listed: List<MediaCard>) {
        val now = System.currentTimeMillis()
        val out = mutableListOf<HongguoRelease>()
        val next = listed.mapNotNull { card ->
            val old = known.firstOrNull { it.matches(card) }
            when {
                !card.hongguoReservationOnline -> reservationOf(card, old)
                // One this TV never saw to come has been out all along.
                old == null -> null
                else -> old.also { if (!it.notified) out += HongguoRelease(card, nameWithSeason(card.title.ifEmpty { it.title }, it.season)) }
            }
        }
        val unlisted = known.filter { old -> !old.notified && now - old.reservedAtMs in 0..UNLISTED_GRACE_MS && listed.none(old::matches) }
        save(next + unlisted)
        due = out
    }

    /** Shows what is [due] and records it as told, so that it comes up once. */
    fun announce() {
        if (due.isEmpty()) return
        announced = due
        due = emptyList()
        save(known.map { r -> if (announced.any { r.matches(it.card) }) r.copy(notified = true) else r })
        vm.intent(UiIntent.OpenModal(ModalKind.HONGGUO_RELEASE))
    }

    fun play(release: HongguoRelease) {
        vm.dismissContextMenuForAction()
        vm.openCard(release.card)
    }

    /** Cancelled here, from the dialog or the card's menu. */
    fun forget(card: MediaCard) {
        checkJob?.cancel()
        save(known.filterNot { it.matches(card) })
        due = due.filterNot { it.card.id == card.id }
    }

    fun toggle() {
        val ui = dialog?.takeIf { !it.busy } ?: return
        val c = vm.client ?: return
        val card = ui.card
        val booked = waiting(card)
        dialog = ui.copy(busy = true, error = "")
        // A list read before this change would undo it here.
        checkJob?.cancel()
        scope.launch {
            val name = nameWithSeason(card.title, card.seasonLabel)
            runCatching {
                if (booked != null) c.deleteHongguoReservation(itemId = booked.itemId, seriesId = booked.id, online = false)
                else c.createHongguoReservation(card.id.removePrefix("reservation:"))
            }.onSuccess {
                if (booked != null) {
                    forget(card)
                    // Its card leaves 我的预约, so the dialog over it closes first.
                    if (card.isHongguoReservation && dialog?.card == card) vm.closeModal()
                    vm.dropHongguoReservationCard(card)
                    vm.showToast("已取消预约「$name」")
                } else {
                    save(known.filterNot { it.matches(card) } + reservationOf(card).copy(reservedAtMs = System.currentTimeMillis()))
                    vm.refreshHongguoReservationTab()
                    vm.showToast("已预约「$name」，上线后会提醒你")
                    recheck()
                }
                if (dialog?.card == card) dialog = ReservationUi(card, changed = true)
            }.onFailure {
                if (dialog?.card == card) dialog = ReservationUi(card, error = vm.errorOf(it).message)
            }
        }
    }

    /** The login ends whatever 红果 plays, so from a player it opens over the drama's page, where the dialog waits. */
    fun login() {
        val card = dialog?.card ?: return
        val under = (vm.remote as? RemoteState.Modal)?.returnTo
        if (under is RemoteState.ShortFeed || under is RemoteState.LongPlayer) {
            vm.playbackQueue?.current?.let {
                vm.openDetail(it)
                open(card)
            }
        }
        vm.startLogin(Mode.HONGGUO)
    }
}

@Composable
internal fun HongguoReservationModal(vm: AppViewModel) {
    val reservations = vm.hongguoReservations
    val ui = reservations.dialog ?: return
    val signedIn = vm.isSignedIn(Mode.HONGGUO)
    val booked = reservations.waiting(ui.card)
    val primary = remember { FocusRequester() }
    ModalFrame(
        if (booked != null) "已预约" else "预约上线提醒",
        vm::closeModal,
        initialFocus = primary.takeUnless { ui.changed },
        focusKey = signedIn to (booked != null),
    ) {
        DramaSummary(ui.card, nameWithSeason(ui.card.title, ui.card.seasonLabel)) {
            val release = booked?.release.orEmpty().ifEmpty { ui.card.releaseText }
            Text(
                if (release.isEmpty()) "上线时间待定" else "上线时间：$release",
                style = MaterialTheme.typography.bodyLarge,
                color = TvColors.text,
            )
            Text(
                when {
                    !signedIn -> "登录红果后即可预约，预约会同步到账号的「我的预约」"
                    booked != null && booked.reservedAtMs > 0 -> "红果已接受预约，正在账号里确认"
                    booked != null -> "已同步到红果「我的预约」，上线后会在电视上提醒你"
                    else -> "预约后同步到红果「我的预约」，上线时在电视上提醒你"
                },
                style = MaterialTheme.typography.bodyMedium,
                color = TvColors.textDim,
            )
            if (ui.error.isNotEmpty()) Text(ui.error, style = MaterialTheme.typography.bodyMedium, color = TvColors.danger)
        }
        PillButton(
            when {
                !signedIn -> "扫码登录红果"
                ui.busy -> "请稍候…"
                booked != null -> "取消预约"
                else -> "确认预约"
            },
            { if (signedIn) reservations.toggle() else reservations.login() },
            Modifier.focusRequester(primary),
            selected = booked == null,
        )
    }
}

@Composable
internal fun HongguoReleaseModal(vm: AppViewModel) {
    val releases = vm.hongguoReservations.announced
    val first = releases.firstOrNull() ?: return
    val primary = remember { FocusRequester() }
    // It comes up on its own: an OK already held down is not an answer to it.
    Box(Modifier.onlyFreshOk()) {
        ModalFrame("预约的短剧上线了", vm::closeModal, initialFocus = primary, closeLabel = "稍后再看") {
            if (releases.size == 1) {
                DramaSummary(first.card, first.name) {
                    Text("现在就可以看了", style = MaterialTheme.typography.bodyLarge, color = TvColors.textDim)
                }
                PillButton("立即观看", { vm.hongguoReservations.play(first) }, Modifier.focusRequester(primary), selected = true, leading = Glyph.Play)
            } else {
                Column(
                    Modifier.heightIn(max = 260.dp).verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    releases.forEachIndexed { i, release ->
                        PillButton(
                            release.name,
                            { vm.hongguoReservations.play(release) },
                            if (i == 0) Modifier.focusRequester(primary) else Modifier,
                            leading = Glyph.Play,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun DramaSummary(card: MediaCard, name: String, lines: @Composable () -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(20.dp), verticalAlignment = Alignment.CenterVertically) {
        if (card.cover.isNotBlank()) Cover(LocalCoverUrl.current(card), Modifier.size(width = 108.dp, height = 144.dp).clip(RoundedCornerShape(10.dp)))
        Column(Modifier.widthIn(max = 420.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(name, style = MaterialTheme.typography.titleLarge, color = TvColors.text, maxLines = 2, overflow = TextOverflow.Ellipsis)
            lines()
        }
    }
}
