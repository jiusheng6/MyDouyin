package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography

internal const val OVERLAY_PREVIEW_TAG = "overlay_preview"
internal const val QUADRANT_PREVIEW_TAG = "quadrant_preview"

internal fun overlaySummary(a: OverlayAppearance): String = if (a.isDefault) "默认" else "已自定义"

internal fun quadrantSummary(g: QuadrantGestures): String = if (g.enabled) "已开启" else "未开启"

internal fun topBarPicker(prefs: PhoneOverlayPrefs) = SettingsPicker(
    title = "顶部导航栏",
    message = "推荐、刷剧等滑动页上方的平台切换、频道与搜索",
    options = listOf(
        PickerOption(OverlayTopBar.SHOW.name, OverlayTopBar.SHOW.label, "平台切换、频道和按钮都在"),
        PickerOption(OverlayTopBar.SEARCH_ONLY.name, OverlayTopBar.SEARCH_ONLY.label, "只在右上角留一个搜索按钮"),
        PickerOption(OverlayTopBar.HIDDEN.name, OverlayTopBar.HIDDEN.label, "按返回键可临时唤出顶部栏"),
    ),
    selected = prefs.appearance.topBar.name,
    onSelect = { name ->
        OverlayTopBar.entries.firstOrNull { it.name == name }?.let { bar -> prefs.updateAppearance { it.copy(topBar = bar) } }
    },
)

internal fun gestureSlotPicker(prefs: PhoneOverlayPrefs, slot: GestureSlot) = SettingsPicker(
    title = slot.label,
    message = if (slot.gesture == QuadrantGesture.DOUBLE_TAP) "默认行为：双击点赞" else "默认行为：长按 2× 倍速，松手恢复",
    options = GestureAction.entries.filter(slot.gesture::offers).map { PickerOption(it.name, it.label) },
    selected = prefs.gestures.actionFor(slot).name,
    onSelect = { name ->
        GestureAction.entries.firstOrNull { it.name == name }?.let { action -> prefs.updateGestures { it.with(slot, action) } }
    },
)

// ------------------------------------------------------------------ 界面显隐与防烧屏

@Composable
internal fun PhoneOverlaySettingsPage(vm: AppViewModel, onBack: () -> Unit, openPicker: (SettingsPicker) -> Unit) {
    val prefs = vm.phoneOverlay
    val a = prefs.appearance
    fun set(transform: (OverlayAppearance) -> OverlayAppearance) = prefs.updateAppearance(transform)
    SubpageScaffold(SettingsSubpage.OVERLAY.title, onBack, pinned = { OverlayPreview(a) }) {
        item(key = "top") {
            PhoneSectionGroup(title = "顶部导航栏") {
                SettingsValueRow(PhoneIcons.Search, "显示方式", a.topBar.label) { openPicker(topBarPicker(prefs)) }
                PhoneHairlineDivider()
                SettingsSliderRow("顶部透明度", formatPct(a.topAlpha), a.topAlpha, MIN_OVERLAY_ALPHA, 1f, a.topBar != OverlayTopBar.HIDDEN) { v ->
                    set { it.copy(topAlpha = v) }
                }
            }
        }
        item(key = "rail") {
            PhoneSectionGroup(title = "右侧操作栏") {
                SettingsSwitchRow(PhoneIcons.Heart, "显示操作栏", a.railShown, subtitle = "头像、点赞、评论、收藏、分享") { on -> set { it.copy(railShown = on) } }
                PhoneHairlineDivider()
                SettingsSliderRow("操作栏透明度", formatPct(a.railAlpha), a.railAlpha, MIN_OVERLAY_ALPHA, 1f, a.railShown) { v -> set { it.copy(railAlpha = v) } }
            }
        }
        item(key = "caption") {
            PhoneSectionGroup(title = "底部作者与简介") {
                SettingsSwitchRow(PhoneIcons.Subtitles, "显示作者与简介", a.captionShown) { on -> set { it.copy(captionShown = on) } }
                PhoneHairlineDivider()
                SettingsSliderRow("简介透明度", formatPct(a.captionAlpha), a.captionAlpha, MIN_OVERLAY_ALPHA, 1f, a.captionShown) { v ->
                    set { it.copy(captionAlpha = v) }
                }
            }
        }
        item(key = "reset") {
            Column {
                PhoneSecondaryButton("恢复默认", { prefs.resetAppearance() }, Modifier.fillMaxWidth().alpha(if (a.isDefault) 0.45f else 1f))
                SectionFooter(
                    "适用于手机上的抖音、红果等滑动播放页，只保存在本机。隐藏顶部栏后，在推荐页按返回键会临时唤出它；" +
                        "全屏播放页的「返回」栏只跟随透明度、不会被隐藏，返回键和左滑返回始终可用，随时可回到这里恢复默认。",
                )
            }
        }
    }
}

/** A phone frame with the three overlays at their current look, so a fade can be judged before going back to the feed. */
@Composable
private fun OverlayPreview(a: OverlayAppearance) {
    val ink = Color.White
    Box(
        Modifier.fillMaxWidth().height(164.dp).background(Color.Black, RoundedCornerShape(14.dp))
            .border(1.dp, MyDouyinColors.current.hairline, RoundedCornerShape(14.dp))
            .testTag(OVERLAY_PREVIEW_TAG)
            .semantics { contentDescription = overlayPreviewDescription(a) }
            .padding(10.dp),
    ) {
        when (a.topBar) {
            OverlayTopBar.SHOW -> Row(Modifier.align(Alignment.TopStart).fillMaxWidth().alpha(a.topAlpha), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                PreviewBar(36, ink)
                PreviewBar(22, ink)
                PreviewBar(22, ink)
                Spacer(Modifier.weight(1f))
                PreviewDot(ink)
            }
            OverlayTopBar.SEARCH_ONLY -> Box(Modifier.align(Alignment.TopEnd).alpha(a.topAlpha)) { PreviewDot(ink) }
            OverlayTopBar.HIDDEN -> Unit
        }
        if (a.railShown) {
            Column(Modifier.align(Alignment.CenterEnd).alpha(a.railAlpha), verticalArrangement = Arrangement.spacedBy(7.dp)) {
                repeat(4) { PreviewDot(ink) }
            }
        }
        if (a.captionShown) {
            Column(Modifier.align(Alignment.BottomStart).alpha(a.captionAlpha), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                PreviewBar(48, ink)
                PreviewBar(120, ink)
            }
        }
    }
}

internal fun overlayPreviewDescription(a: OverlayAppearance): String = buildString {
    append("预览：顶部栏").append(a.topBar.label)
    if (a.topBar != OverlayTopBar.HIDDEN) append(" ").append(formatPct(a.topAlpha))
    append("，操作栏").append(if (a.railShown) formatPct(a.railAlpha) else "隐藏")
    append("，简介").append(if (a.captionShown) formatPct(a.captionAlpha) else "隐藏")
}

@Composable
private fun PreviewBar(widthDp: Int, ink: Color) =
    Box(Modifier.width(widthDp.dp).height(8.dp).background(ink.copy(alpha = 0.85f), CircleShape))

@Composable
private fun PreviewDot(ink: Color) = Box(Modifier.size(16.dp).background(ink.copy(alpha = 0.85f), CircleShape))

// ------------------------------------------------------------------ 四象限自定义手势

@Composable
internal fun PhoneQuadrantSettingsPage(vm: AppViewModel, onBack: () -> Unit, openPicker: (SettingsPicker) -> Unit) {
    val prefs = vm.phoneOverlay
    val g = prefs.gestures
    SubpageScaffold(SettingsSubpage.GESTURES.title, onBack, pinned = { QuadrantPreview(g) }) {
        item(key = "switch") {
            Column {
                PhoneSectionGroup {
                    SettingsSwitchRow(
                        PhoneIcons.Grid, "启用四象限手势", g.enabled,
                        subtitle = "按画面中线分成四块，各自设定双击与长按",
                    ) { on -> prefs.updateGestures { it.copy(enabled = on) } }
                }
                SectionFooter("关闭时与原来完全一致：双击点赞，长按 2× 倍速。")
            }
        }
        Quadrant.entries.forEach { q ->
            item(key = q.name) {
                PhoneSectionGroup(title = q.label) {
                    QuadrantGesture.entries.forEachIndexed { i, gesture ->
                        if (i > 0) PhoneHairlineDivider()
                        val slot = GestureSlot(q, gesture)
                        SettingsValueRow(
                            if (gesture == QuadrantGesture.DOUBLE_TAP) PhoneIcons.Heart else PhoneIcons.SkipForward,
                            "${q.label}${gesture.label}",
                            g.actionFor(slot).label,
                        ) { if (g.enabled) openPicker(gestureSlotPicker(prefs, slot)) else vm.showToast("先打开「启用四象限手势」") }
                    }
                }
            }
        }
        item(key = "reset") {
            Column {
                PhoneSecondaryButton("恢复默认", { prefs.resetGestures() }, Modifier.fillMaxWidth().alpha(if (g.isDefault) 0.45f else 1f))
                SectionFooter("例如右下双击设为「打开评论」、长按设为「分享」，隐藏右侧操作栏后也能单手完成全部操作。")
            }
        }
    }
}

@Composable
private fun QuadrantPreview(g: QuadrantGestures) {
    val tokens = MyDouyinColors.current
    Column(
        Modifier.fillMaxWidth().height(150.dp).background(Color.Black, RoundedCornerShape(14.dp))
            .border(1.dp, tokens.hairline, RoundedCornerShape(14.dp))
            .testTag(QUADRANT_PREVIEW_TAG)
            .alpha(if (g.enabled) 1f else 0.5f),
    ) {
        listOf(Quadrant.TOP_LEFT to Quadrant.TOP_RIGHT, Quadrant.BOTTOM_LEFT to Quadrant.BOTTOM_RIGHT).forEachIndexed { row, (l, r) ->
            if (row > 0) Box(Modifier.fillMaxWidth().height(0.5.dp).background(Color(0x40FFFFFF)))
            Row(Modifier.weight(1f).fillMaxWidth()) {
                QuadrantCell(g, l, Modifier.weight(1f))
                Box(Modifier.width(0.5.dp).fillMaxHeight().background(Color(0x40FFFFFF)))
                QuadrantCell(g, r, Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun QuadrantCell(g: QuadrantGestures, q: Quadrant, modifier: Modifier) {
    Column(modifier.fillMaxHeight().padding(8.dp), verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally) {
        PhoneText(q.label, style = PhoneTypography.meta.copy(fontSize = 11.sp), color = Color(0x99FFFFFF))
        QuadrantGesture.entries.forEach { gesture ->
            val action = if (g.enabled) g.actionFor(GestureSlot(q, gesture)) else GestureAction.DEFAULT
            PhoneText(
                "${gesture.label} · ${action.label.substringBefore("（")}",
                style = PhoneTypography.meta.copy(fontSize = 12.sp), color = Color.White, maxLines = 1,
            )
        }
    }
}
