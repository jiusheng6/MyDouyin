package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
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

internal const val MODE_DECK_GRID_TAG = "mode_deck_grid"

/**
 * The platform switcher (iOS `ModeDeckSheetController`): every visible platform as a card in a grid, plugins under
 * the built-ins. The sheet grows with them, and the grid scrolls once they fill the screen (#1717).
 */
@Composable
internal fun PhoneModeDeckSheet(
    vm: AppViewModel,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val modes = ModeGroup.visibleGroups(vm.hiddenModes, vm.modes).flatMap { it.visibleModes(vm.hiddenModes, vm.modes) }
    val (plugins, builtIns) = modes.partition { vm.modeInfo(it).isPlugin }

    PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Row(
            modifier = Modifier.fillMaxWidth().padding(start = 20.dp, end = 12.dp, top = 4.dp, bottom = 4.dp),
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
        LazyVerticalGrid(
            columns = GridCells.Adaptive(76.dp),
            modifier = Modifier.fillMaxWidth().weight(1f, fill = false).testTag(MODE_DECK_GRID_TAG),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 16.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            listOf("内置平台" to builtIns, "插件" to plugins).filter { it.second.isNotEmpty() }.forEach { (title, group) ->
                item(key = title, span = { GridItemSpan(maxLineSpan) }) {
                    PhoneText(
                        title,
                        Modifier.padding(start = 4.dp, top = 8.dp),
                        style = PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold),
                        color = tokens.textTertiary,
                    )
                }
                items(group, key = { it.id }) { mode ->
                    ModeCard(vm, mode) {
                        sheet.dismiss {
                            vm.chooseMode(mode)
                            vm.intent(UiIntent.ModeChosen)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ModeCard(vm: AppViewModel, mode: Mode, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    val info = vm.modeInfo(mode)
    val active = vm.mode == mode
    val accent = modeAccentFor(mode, info, tokens.isDark)
    val shape = RoundedCornerShape(12.dp)
    Column(
        modifier = Modifier
            .clip(shape)
            .background(if (active) accent.copy(alpha = if (tokens.isDark) 0.14f else 0.08f) else tokens.surfaceElevated)
            .border(if (active) 1.5.dp else 1.dp, if (active) accent else tokens.hairline, shape)
            .semantics { selected = active }
            .clickable(role = Role.Button, onClick = onClick)
            // One height for all: a Latin name's line is shorter than a Chinese one's.
            .height(98.dp)
            .padding(start = 4.dp, top = 11.dp, end = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        ModeIcon(mode = mode, info = info, apiBaseUrl = vm.client?.endpoint?.apiBaseUrl, modifier = Modifier.size(48.dp).clip(RoundedCornerShape(11.dp)))
        PhoneText(
            shortModeLabel(mode, info),
            style = PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = if (active) FontWeight.Bold else FontWeight.Medium),
            color = tokens.textPrimary,
            maxLines = 1,
        )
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
