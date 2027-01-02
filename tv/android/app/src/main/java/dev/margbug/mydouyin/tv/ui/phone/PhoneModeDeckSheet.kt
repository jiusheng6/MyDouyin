package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInParent
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.unit.toOffset
import androidx.compose.ui.unit.toSize
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ModeGroup
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.designsystem.rememberPhoneHaptics

internal const val MODE_DECK_GRID_TAG = "mode_deck_grid"
internal const val MODE_DECK_TRASH_TAG = "mode_deck_trash"
private const val HELD_SCALE = 1.1f
private val ModeCardShape = RoundedCornerShape(12.dp)

/** The card held in the 切换平台 grid and its group as the finger has arranged it so far (#1791). */
private class ModeDrag(val grid: LazyGridState) {
    var mode by mutableStateOf<Mode?>(null)
        private set
    var group by mutableStateOf(emptyList<Mode>())
        private set

    /** The grid's index of the group's first card. */
    private var first = 0

    /** Where the held card's corner is in the viewport, whatever place the grid gives it meanwhile. */
    private var corner by mutableStateOf(Offset.Zero)

    /** Where the finger holds the card, from its corner. */
    private var grip = Offset.Zero
    var width = 0
        private set

    /** The grid's first cell and the trash, in the box that holds both. No trash is out for a built-in. */
    var origin by mutableStateOf(Offset.Zero)
    var trash by mutableStateOf<Rect?>(null)

    /** The held card's corner in that box. */
    val floating: Offset get() = origin + corner

    /**
     * The finger is on the trash: letting go asks to uninstall the plugin (#1908). The trash reaches a little over
     * the grid, where a card may be picked up, so only its part above the grid counts.
     */
    val overTrash by derivedStateOf {
        val finger = floating + grip
        mode != null && finger.y < origin.y && trash?.contains(finger) == true
    }

    private fun item(m: Mode?) = grid.layoutInfo.visibleItemsInfo.firstOrNull { it.key == m?.id }

    fun start(m: Mode, modes: List<Mode>, at: Offset) {
        val held = item(m) ?: return
        corner = held.offset.toOffset()
        grip = at
        width = held.size.width
        trash = null
        first = held.index - modes.indexOf(m)
        group = modes
        mode = m
    }

    fun stop() {
        mode = null
    }

    fun by(delta: Offset) {
        corner += delta
        makeRoom()
    }

    /** Moves the held card to the place its centre is over: by index, right even before the grid lays out the last move. */
    private fun makeRoom() {
        if (overTrash) return
        val held = item(mode) ?: return
        val info = grid.layoutInfo
        // A card held off the grid's edge is over the row at that edge.
        val center = Offset(
            corner.x + held.size.width / 2f,
            (corner.y + held.size.height / 2f).coerceIn(info.viewportStartOffset + 1f, info.viewportEndOffset - 1f),
        )
        val over = info.visibleItemsInfo.firstOrNull { Rect(it.offset.toOffset(), it.size.toSize()).contains(center) } ?: return
        val from = group.indexOf(mode)
        val to = over.index - first
        if (to == from || to !in group.indices) return
        // The grid would follow its first card to that card's new place.
        grid.requestScrollToItem(grid.firstVisibleItemIndex, grid.firstVisibleItemScrollOffset)
        group = group.toMutableList().apply { add(to, removeAt(from)) }
    }

    /**
     * How far the held card is past the grid's top (negative) or bottom edge; 0 once its place falls two rows
     * behind, for its group ends there and scrolling on would take that place, and the drag with it, off screen.
     */
    private fun past(): Float {
        if (overTrash) return 0f
        val held = item(mode) ?: return 0f
        val info = grid.layoutInfo
        val (top, bottom) = info.viewportStartOffset to info.viewportEndOffset
        val height = held.size.height
        return when {
            corner.y < top && held.offset.y < top + 2 * height -> corner.y - top
            corner.y + height > bottom && held.offset.y + height > bottom - 2 * height -> corner.y + height - bottom
            else -> 0f
        }
    }

    val pastEdge by derivedStateOf { past() != 0f }

    /** Scrolls the grid on towards the edge the card is held past. */
    suspend fun scrollOn(maxStep: Float) {
        while (true) {
            withFrameNanos { }
            if (grid.scrollBy(past().coerceIn(-maxStep, maxStep)) != 0f) makeRoom()
        }
    }
}

/**
 * The platform switcher (iOS `ModeDeckSheetController`): every visible platform as a card in a grid, plugins under
 * the built-ins. The sheet grows with them, and the grid scrolls once they fill the screen (#1717). Holding a card
 * and dragging it arranges its group (#1791); a plugin's can also go to the trash that comes out over the header,
 * clear of every place a card can be sorted to (#1908).
 */
@Composable
internal fun PhoneModeDeckSheet(
    vm: AppViewModel,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val modes = vm.modeOrder.sorted(ModeGroup.visibleGroups(vm.hiddenModes, vm.modes).flatMap { it.visibleModes(vm.hiddenModes, vm.modes) })
    val (plugins, builtIns) = modes.partition { vm.modeInfo(it).isPlugin }

    val grid = rememberLazyGridState()
    val drag = remember { ModeDrag(grid) }
    val haptics = rememberPhoneHaptics()
    val edgeStep = with(LocalDensity.current) { 10.dp.toPx() }
    if (drag.pastEdge) LaunchedEffect(Unit) { drag.scrollOn(edgeStep) }
    if (drag.overTrash) LaunchedEffect(Unit) { haptics.tick() }
    val gridInset = with(LocalDensity.current) { 16.dp.toPx() }
    var uninstalling by remember { mutableStateOf<Mode?>(null) }

    PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Box(Modifier.weight(1f, fill = false)) {
            Column {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(start = 20.dp, end = 12.dp, top = 4.dp, bottom = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PhoneText("切换平台", Modifier.weight(1f), style = PhoneTypography.sectionTitle, maxLines = 1)
                    PhoneText(
                        "添加到桌面",
                        Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { sheet.dismiss(vm::openModeShortcuts) }
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                        style = PhoneTypography.meta,
                        color = tokens.textSecondary,
                        maxLines = 1,
                    )
                    val arranged = !vm.modeOrder.isDefault(vm.modes)
                    PhoneText(
                        if (arranged) "恢复默认顺序" else "长按拖动排序",
                        Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .then(if (arranged) Modifier.clickable(role = Role.Button) { vm.modeOrder.reset(vm.modes) } else Modifier)
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                        style = PhoneTypography.meta,
                        color = if (arranged) tokens.textSecondary else tokens.textTertiary,
                        maxLines = 1,
                    )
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
                    state = grid,
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .onPlaced { drag.origin = it.positionInParent() + Offset(gridInset, 0f) }
                        .testTag(MODE_DECK_GRID_TAG),
                    contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    listOf("内置平台" to builtIns, "插件" to plugins).filter { it.second.isNotEmpty() || it.second === plugins }.forEach { (title, group) ->
                        item(key = title, span = { GridItemSpan(maxLineSpan) }) {
                            Row(Modifier.padding(start = 4.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                                PhoneText(
                                    title,
                                    Modifier.weight(1f),
                                    style = PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold),
                                    color = tokens.textTertiary,
                                )
                                if (group === plugins) {
                                    PhoneSecondaryButton("安装插件", { sheet.dismiss(vm::openPluginMarket) }, leadingIcon = PhoneIcons.Plus, height = 34.dp)
                                }
                            }
                        }
                        items(if (drag.mode in group) drag.group else group, key = { it.id }) { mode ->
                            val held = drag.mode == mode
                            val current by rememberUpdatedState(group)
                            ModeCard(
                                vm, mode, held,
                                // The held card floats above the sheet and leaves its place empty; the others slide to theirs.
                                modifier = Modifier
                                    .animateItem(placementSpec = if (held) null else spring(stiffness = Spring.StiffnessMediumLow))
                                    .graphicsLayer { alpha = if (held) 0f else 1f },
                                dragging = Modifier.pointerInput(mode) {
                                    detectDragGesturesAfterLongPress(
                                        onDragStart = { at ->
                                            haptics.longPress()
                                            drag.start(mode, current, at)
                                        },
                                        onDragEnd = {
                                            if (drag.overTrash) uninstalling = mode
                                            else if (drag.group != current) vm.modeOrder.arrange(drag.group)
                                            drag.stop()
                                        },
                                        onDragCancel = drag::stop,
                                        onDrag = { change, delta ->
                                            change.consume()
                                            drag.by(delta)
                                        },
                                    )
                                },
                            ) {
                                sheet.dismiss {
                                    vm.chooseMode(mode)
                                    vm.intent(UiIntent.ModeChosen)
                                }
                            }
                        }
                    }
                }
            }
            drag.mode?.let { mode ->
                if (mode in plugins) DeckTrash(drag.overTrash, Modifier.onPlaced { drag.trash = it.boundsInParent() })
                ModeCard(
                    vm, mode, held = true,
                    modifier = Modifier
                        .width(with(LocalDensity.current) { drag.width.toDp() })
                        .graphicsLayer {
                            translationX = drag.floating.x
                            translationY = drag.floating.y
                            // Small over the trash, to leave what it says in view.
                            scaleX = if (drag.overTrash) 0.55f else HELD_SCALE
                            scaleY = scaleX
                            shape = ModeCardShape
                            shadowElevation = 10.dp.toPx()
                        }
                        .clearAndSetSemantics { },
                    dragging = Modifier,
                    onClick = {},
                )
            }
        }
    }

    uninstalling?.let { mode ->
        UninstallSheet(
            title = "确认卸载「${vm.modeInfo(mode).label}」？",
            detail = "",
            onDismiss = { uninstalling = null },
            onConfirm = { vm.uninstallPlugin(mode) },
        )
    }
}

/** The trash a held plugin is dropped on, over the sheet's header; [armed] while the finger is on it. */
@Composable
private fun DeckTrash(armed: Boolean, modifier: Modifier) {
    val tokens = MyDouyinColors.current
    val ink = if (armed) Color.White else tokens.danger
    val shape = RoundedCornerShape(16.dp)
    Row(
        modifier = modifier
            .testTag(MODE_DECK_TRASH_TAG)
            .fillMaxWidth()
            .height(71.dp)
            .padding(horizontal = 4.dp)
            .background(tokens.surfacePopover) // down to the first cards, over the header and 内置平台
            .padding(bottom = 7.dp)
            .padding(horizontal = if (armed) 8.dp else 12.dp, vertical = if (armed) 2.dp else 5.dp)
            .background(if (armed) tokens.danger else tokens.danger.copy(alpha = 0.12f), shape)
            .border(1.5.dp, tokens.danger, shape),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        PhoneIcon(PhoneIcons.Trash, null, Modifier.size(if (armed) 26.dp else 22.dp), tint = ink)
        PhoneText(if (armed) "松手卸载" else "拖到这里卸载", style = PhoneTypography.label, color = ink, maxLines = 1)
    }
}

@Composable
private fun ModeCard(vm: AppViewModel, mode: Mode, held: Boolean, modifier: Modifier, dragging: Modifier, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    val info = vm.modeInfo(mode)
    val active = vm.mode == mode
    val accent = modeAccentFor(mode, info, tokens.isDark)
    val shape = ModeCardShape
    Column(
        modifier = modifier
            .clip(shape)
            .background(tokens.surfacePopover)
            .background(if (active) accent.copy(alpha = if (tokens.isDark) 0.14f else 0.08f) else tokens.surfaceElevated)
            .border(if (active || held) 1.5.dp else 1.dp, if (active || held) accent else tokens.hairline, shape)
            .semantics { selected = active }
            .clickable(role = Role.Button, onClick = onClick)
            // Inside the click, so letting a held card go does not open its platform.
            .then(dragging)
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
