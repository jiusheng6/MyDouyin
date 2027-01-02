package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.INCOGNITO_HISTORY_NOTE
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSearchBar
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull

private val Statuses = listOf("" to R.string.me_hg_all, "done" to R.string.me_hg_done, "unfinished" to R.string.me_hg_unfinished)

/**
 * 红果's 我的 (#1987), laid out as its own app's: the account, then 历史, 收藏, 追更, 预约 and the 出品方 followed, which a
 * status, a name and 编辑 narrow or clear. Signed out, this device's own history and 追剧 show all the same.
 */
@Composable
internal fun HongguoMe(vm: AppViewModel) {
    val mode = Mode.HONGGUO
    val me = vm.myPage
    val list = me.list
    val key = vm.feedKey(mode, list.channel)
    val feed = vm.feeds[key]
    val signedIn = vm.isSignedIn(mode)
    var query by rememberSaveable(list) { mutableStateOf<String?>(null) }
    var picked by remember(list) { mutableStateOf<Set<String>?>(null) }
    var menu by remember { mutableStateOf<CardMenuTarget?>(null) }
    val all = feed?.load?.valueOrNull?.items.orEmpty()
    val cards = query?.trim()?.ifEmpty { null }?.let { q -> all.filter { it.title.contains(q, ignoreCase = true) } } ?: all

    LaunchedEffect(signedIn, me.profiles[mode] == null) { if (signedIn && me.profiles[mode] == null) me.load(mode) }
    LaunchedEffect(list, feed == null) { vm.openMyList() }
    Column(Modifier.fillMaxSize()) {
        PhonePullToRefreshBox(refreshing = feed?.refreshing == true, onRefresh = vm::refreshMyPage, modifier = Modifier.weight(1f)) {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                LazyVerticalGrid(
                    GridCells.Fixed(phoneGridColumns(PhoneCardStyle.DRAMA_POSTER, maxWidth)),
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = phoneListBottomPadding()),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    item("header", { GridItemSpan(maxLineSpan) }) { HongguoAccount(vm, signedIn) }
                    item("lists", { GridItemSpan(maxLineSpan) }) {
                        val lists = MyList.of(mode)
                        val labels = lists.associateWith { stringResource(it.label) }
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            PhoneSegmentedControl(lists, list, { labels.getValue(it) }, { me.list = it }, Modifier.weight(1f))
                            PhoneIconButton(PhoneIcons.Search, stringResource(R.string.me_hg_search), { query = if (query == null) "" else null })
                        }
                    }
                    query?.let { q ->
                        item("search", { GridItemSpan(maxLineSpan) }) {
                            PhoneSearchBar(q, { query = it }, stringResource(R.string.me_hg_search), Modifier.fillMaxWidth())
                        }
                    }
                    if (list.hasStatus) item("status", { GridItemSpan(maxLineSpan) }) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            val status = feed?.filter?.get("status").orEmpty()
                            Statuses.forEach { (value, label) -> PhoneChip(stringResource(label), selected = status == value, onClick = { vm.setMyStatus(value) }) }
                            Spacer(Modifier.weight(1f))
                            if (list == MyList.DRAMAS_WATCHED && all.isNotEmpty()) {
                                PhoneChip(stringResource(if (picked == null) R.string.me_hg_edit else R.string.me_hg_edited), selected = false, onClick = { picked = if (picked == null) emptySet() else null })
                            }
                        }
                    }
                    itemsIndexed(cards, key = { i, c -> "${c.id}:$i" }) { _, card ->
                        val picks = picked
                        Box(Modifier.semantics { selected = picks != null && card.id in picks }) {
                            PhoneEditorialCard(
                                vm, PhoneCardStyle.DRAMA_POSTER, card,
                                onClick = {
                                    if (picks == null) vm.openCard(card, cards, key)
                                    else picked = if (card.id in picks) picks - card.id else picks + card.id
                                },
                                onLongClick = if (picks == null) ({ menu = CardMenuTarget(card, cards, key) }) else null,
                            )
                            if (picks != null) PickMark(card.id in picks, Modifier.align(Alignment.TopStart).padding(6.dp))
                        }
                    }
                    item("note", { GridItemSpan(maxLineSpan) }) {
                        when (val load = feed?.load) {
                            is Load.Failed -> ErrorPane(vm, load.error, autoFocus = false, mode = mode) { vm.refreshMyPage() }
                            is Load.Ready -> when {
                                cards.isNotEmpty() -> Unit
                                all.isNotEmpty() -> StatusMessage(stringResource(R.string.me_hg_no_match))
                                list == MyList.DRAMAS_WATCHED && vm.settings.incognitoFor(mode) -> StatusMessage(INCOGNITO_HISTORY_NOTE)
                                else -> StatusMessage(stringResource(R.string.me_empty))
                            }
                            else -> StatusMessage(stringResource(R.string.me_loading))
                        }
                    }
                }
            }
        }
        picked?.takeIf { it.isNotEmpty() }?.let { picks ->
            PhonePrimaryButton(
                stringResource(R.string.me_hg_delete, picks.size),
                { vm.deleteHistory(all.filter { it.id in picks }) { picked = null } },
                Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = phoneListBottomPadding()),
            )
        }
    }
    menu?.let { PhoneCardActionSheet(vm, it) { menu = null } }
}

@Composable
private fun PickMark(on: Boolean, modifier: Modifier) {
    Box(
        modifier.size(24.dp).clip(CircleShape).background(if (on) LocalAccent.current else Color(0x66000000)).border(1.5.dp, Color.White, CircleShape),
        contentAlignment = Alignment.Center,
    ) { if (on) PhoneIcon(PhoneIcons.Check, null, Modifier.size(14.dp), tint = Color.White) }
}

@Composable
private fun HongguoAccount(vm: AppViewModel, signedIn: Boolean) {
    val profile = vm.myPage.profiles[Mode.HONGGUO]?.valueOrNull.takeIf { signedIn }
    val name = profile?.name.orEmpty().ifBlank { vm.accountName(Mode.HONGGUO) }.ifBlank { stringResource(R.string.me_hg_account) }
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        AvatarBadgeView(name = name, url = profile?.avatar.orEmpty(), size = 64.dp)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            PhoneText(name, style = PhoneTypography.sectionTitle, maxLines = 1)
            PhoneText(
                stringResource(if (signedIn) R.string.me_signed_in else R.string.me_hg_signed_out),
                style = PhoneTypography.meta, color = MyDouyinColors.current.textSecondary, maxLines = 2,
            )
        }
        if (signedIn) PhoneSecondaryButton(stringResource(R.string.me_accounts), { vm.openAccount(Mode.HONGGUO) })
        else PhonePrimaryButton(stringResource(R.string.me_sign_in), { vm.openAccount(Mode.HONGGUO) })
    }
}
