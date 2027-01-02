package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.designsystem.ArtworkBadge
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull

/** 关注 or 粉丝 of 我的 (#1986): a tap goes into the room of someone on air, and to the page of anyone else. */
@Composable
internal fun PhonePeoplePage(vm: AppViewModel, mode: Mode, people: MyPeople, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    val key = vm.feedKey(mode, people.channel)
    val feed = vm.feeds[key]
    val page = feed?.load?.valueOrNull
    val list = rememberLazyListState()
    LaunchedEffect(key) { vm.openMyPeople(mode, people) }
    Column(Modifier.fillMaxSize().background(MyDouyinColors.current.canvas)) {
        SettingsSubpageHeader(stringResource(people.label), onBack)
        PhonePullToRefreshBox(refreshing = feed?.refreshing == true, onRefresh = { vm.openMyPeople(mode, people) }, modifier = Modifier.fillMaxSize()) {
            if (page?.hasMore == true) LoadMoreNearEnd(list, key, page.nextCursor) { vm.loadMore(mode, people.channel) }
            LazyColumn(Modifier.fillMaxSize(), list, PaddingValues(bottom = phoneListBottomPadding())) {
                itemsIndexed(page?.items.orEmpty(), key = { i, c -> "${c.id}:$i" }) { _, card -> PersonRow(vm, card) }
                item("status") {
                    when (val load = feed?.load) {
                        is Load.Failed -> ErrorPane(vm, load.error, autoFocus = false, mode = mode) { vm.openMyPeople(mode, people) }
                        is Load.Ready -> when {
                            load.value.items.isEmpty() -> StatusMessage(stringResource(if (people == MyPeople.FOLLOWING) R.string.me_no_following else R.string.me_no_followers))
                            feed.loadMoreError != null -> ErrorPane(vm, feed.loadMoreError, autoFocus = false, mode = mode) { vm.loadMore(mode, people.channel) }
                            load.value.hasMore -> StatusMessage(stringResource(R.string.me_loading))
                            else -> Unit
                        }
                        else -> StatusMessage(stringResource(R.string.me_loading))
                    }
                }
            }
        }
    }
}

@Composable
private fun PersonRow(vm: AppViewModel, card: MediaCard) {
    val onAir = card.badge.isNotEmpty()
    Row(
        Modifier.fillMaxWidth().clickable(role = Role.Button) { vm.openPerson(card) }.padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        AvatarBadgeView(name = card.title, url = LocalCoverUrl.current(card), size = 50.dp, live = onAir)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                PhoneText(card.title, Modifier.weight(1f, fill = false), style = PhoneTypography.cardTitleCompact, maxLines = 1)
                if (onAir) ArtworkBadge(stringResource(R.string.me_live), fill = LocalAccent.current)
            }
            if (card.subtitle.isNotBlank()) PhoneText(card.subtitle, style = PhoneTypography.meta, color = MyDouyinColors.current.textSecondary, maxLines = 1)
        }
        if (onAir) PhoneSecondaryButton(stringResource(R.string.me_their_page), { vm.openCreator(card) })
        else PhoneIcon(PhoneIcons.ChevronRight, null, Modifier.size(15.dp), tint = MyDouyinColors.current.textTertiary)
    }
}
