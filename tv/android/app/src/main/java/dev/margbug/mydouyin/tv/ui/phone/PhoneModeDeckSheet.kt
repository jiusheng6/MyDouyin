package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ModeGroup
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor

private val ModeTileWidth = 74.dp
internal const val MODE_DECK_ROW_TAG = "mode_deck_row"

/** The platform switcher (iOS `ModeDeckSheetController`, #1575): every visible platform in one row that scrolls. */
@Composable
internal fun PhoneModeDeckSheet(
    vm: AppViewModel,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val modes = ModeGroup.visibleGroups(vm.hiddenModes, vm.modes).flatMap { it.visibleModes(vm.hiddenModes, vm.modes) }
    val apiBaseUrl = vm.client?.endpoint?.apiBaseUrl

    PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Row(
            modifier = Modifier.fillMaxWidth().padding(start = 20.dp, end = 12.dp, top = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            PhoneText("切换平台", Modifier.weight(1f), style = PhoneTypography.sectionTitle, maxLines = 1)
            PhoneIconButton(
                icon = PhoneIcons.Close,
                contentDescription = "关闭",
                onClick = { sheet.dismiss() },
                size = 34.dp,
                iconSize = 16.dp,
                containerColor = tokens.surfaceElevated,
                borderColor = Color.Transparent,
                tint = tokens.textSecondary,
            )
        }
        // Opens with the platform in use in view, two tiles in from the edge.
        LazyRow(
            state = rememberLazyListState((modes.indexOf(vm.mode) - 2).coerceAtLeast(0)),
            modifier = Modifier.fillMaxWidth().padding(top = 12.dp, bottom = 16.dp).testTag(MODE_DECK_ROW_TAG),
            contentPadding = PaddingValues(horizontal = 16.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            items(modes, key = { it.id }) { mode ->
                val info = vm.modeInfo(mode)
                val active = vm.mode == mode
                val accent = modeAccentFor(mode, info, tokens.isDark)
                val shape = RoundedCornerShape(12.dp)
                Column(
                    modifier = Modifier
                        .width(ModeTileWidth)
                        .clip(shape)
                        .background(if (active) accent.copy(alpha = if (tokens.isDark) 0.14f else 0.08f) else Color.Transparent)
                        .border(1.5.dp, if (active) accent else Color.Transparent, shape)
                        .semantics { selected = active }
                        .clickable(role = Role.Button) {
                            sheet.dismiss {
                                vm.chooseMode(mode)
                                vm.intent(UiIntent.ModeChosen)
                            }
                        }
                        .padding(horizontal = 4.dp, vertical = 9.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    ModeIcon(mode = mode, info = info, apiBaseUrl = apiBaseUrl, modifier = Modifier.size(48.dp).clip(RoundedCornerShape(11.dp)))
                    PhoneText(
                        shortModeLabel(mode, info),
                        style = PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = if (active) FontWeight.Bold else FontWeight.Medium),
                        color = tokens.textPrimary,
                        maxLines = 1,
                    )
                }
            }
        }
    }
}

private fun shortModeLabel(mode: Mode, info: ModeInfo): String = when (mode) {
    Mode.BILI -> "B 站"
    Mode.RENREN -> "人人"
    Mode.TVBOX -> "影视"
    Mode.DONGPIAN -> "懂片帝"
    Mode.FANQIE -> "番茄"
    Mode.XIMALAYA -> "喜马拉雅"
    else -> info.label
}
