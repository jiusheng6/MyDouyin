package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.INCOGNITO_HISTORY_NOTE
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.modeSupportsAccount
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.valueOrNull

private val OwnChannels = setOf("mine", "subs", "shelf", "recent", "track", "history", "follow", "following", "favorites")

/** Those of a platform's [tabs] that hold what is the viewer's own: 收藏, 追剧, 书架, 订阅, 关注, 片源. */
internal fun personalChannels(mode: Mode, tabs: List<ChannelTab>): List<ChannelTab> = tabs.filter {
    it.kind == ChannelKind.MINE || it.kind == ChannelKind.SOURCES || it.id in OwnChannels || (mode == Mode.LIVE && it.id == "live")
}

/** 我的 on a platform with no page of the user's own (#2009): the login, its channels of theirs, and what they watched there. */
@Composable
internal fun PlatformMe(vm: AppViewModel, mode: Mode) {
    var menu by remember { mutableStateOf<CardMenuTarget?>(null) }
    val own = personalChannels(mode, vm.channels.valueOrNull.orEmpty())
    val history = vm.history
    val watched = history.valueOrNull.orEmpty().filter { it.source == mode }
    PhonePullToRefreshBox(refreshing = false, onRefresh = { vm.refreshHistory(pulled = true) }, modifier = Modifier.fillMaxSize()) {
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val style = phoneCardStyleFor(mode, hongguoList = false, sample = watched.firstOrNull())
            val columns = phoneGridColumns(style, maxWidth)
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(bottom = phoneListBottomPadding()),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                item("account") { AccountCard(vm, mode) }
                if (own.isNotEmpty()) item("own") {
                    Column(Modifier.padding(horizontal = 16.dp)) {
                        PhoneSectionGroup(title = stringResource(R.string.me_mine)) {
                            own.forEachIndexed { i, tab ->
                                if (i > 0) PhoneHairlineDivider()
                                // A channel called 我的, as B 站's, says nothing on a page of that name.
                                val title = if (tab.title == stringResource(R.string.me_title)) stringResource(R.string.me_saved_and_watched) else tab.title
                                SettingsValueRow(null, title, "") { vm.selectChannel(tab) }
                            }
                        }
                    }
                }
                item("watched") {
                    PhoneText(stringResource(R.string.me_watched), Modifier.padding(horizontal = 16.dp), style = PhoneTypography.sectionTitle)
                }
                phoneCardRows(
                    vm, "watched", style, watched, columns,
                    onClick = vm::openHistoryCard, onLongClick = { menu = CardMenuTarget(it, watched, null) },
                )
                if (watched.isEmpty()) item("status") {
                    when {
                        history is Load.Failed -> ErrorPane(vm, history.error, autoFocus = false, mode = mode) { vm.refreshHistory() }
                        history !is Load.Ready -> StatusMessage(stringResource(R.string.me_loading))
                        vm.settings.incognitoFor(mode) -> StatusMessage(INCOGNITO_HISTORY_NOTE)
                        else -> StatusMessage(stringResource(R.string.me_watched_empty))
                    }
                }
            }
        }
    }
    menu?.let { PhoneCardActionSheet(vm, it) { menu = null } }
}

@Composable
private fun AccountCard(vm: AppViewModel, mode: Mode) {
    val info = vm.modeInfo(mode)
    val signedIn = vm.isSignedIn(mode)
    val hasLogin = modeSupportsAccount(mode, info)
    PhoneCard(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
        Row(Modifier.fillMaxWidth().padding(16.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            ModeIcon(mode = mode, info = info, apiBaseUrl = vm.client?.endpoint?.apiBaseUrl, modifier = Modifier.size(52.dp).clip(RoundedCornerShape(14.dp)))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                PhoneText(vm.accountName(mode).ifBlank { info.label }, style = PhoneTypography.sectionTitle, maxLines = 1)
                val status = if (signedIn) R.string.me_signed_in else if (hasLogin) R.string.me_signed_out else R.string.me_no_login
                PhoneText(stringResource(status), style = PhoneTypography.meta, color = MyDouyinColors.current.textSecondary, maxLines = 2)
            }
            if (signedIn) PhoneSecondaryButton(stringResource(R.string.me_accounts), { vm.openAccount(mode) })
            else if (hasLogin) PhonePrimaryButton(stringResource(R.string.me_sign_in), { vm.openAccount(mode) })
        }
    }
}
