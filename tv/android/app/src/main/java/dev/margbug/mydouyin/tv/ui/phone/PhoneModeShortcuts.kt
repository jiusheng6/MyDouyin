package dev.margbug.mydouyin.tv.ui.phone

import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Rect
import android.graphics.Typeface
import android.net.Uri
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import coil3.ImageLoader
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import coil3.request.allowHardware
import coil3.toBitmap
import dev.margbug.mydouyin.tv.AppActivity
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ModeGroup
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.modeIconUrl

/** An adaptive icon is 108 units across, of which launchers show the middle 72 under their own mask. */
private const val ICON_SIDE = 324
private const val ICON_INSET = ICON_SIDE * 18 / 108

/** The porcelain the platforms' own icons stand on, so a round or square mask shows no seam around them. */
private const val ICON_BASE = 0xFFE9EFF7.toInt()

/** 桌面快捷方式 (#1998): a home-screen icon that opens the app on [mode], through the `mydouyin://mode/<id>` link. */
internal fun modeShortcut(context: Context, mode: Mode, label: String, icon: Bitmap): ShortcutInfoCompat =
    ShortcutInfoCompat.Builder(context, "mode-${mode.id}")
        .setShortLabel(label)
        .setLongLabel(label)
        .setIcon(IconCompat.createWithAdaptiveBitmap(icon))
        .setIntent(Intent(Intent.ACTION_VIEW, Uri.parse("mydouyin://mode/${mode.id}"), context, AppActivity::class.java))
        .build()

/** [mode]'s own icon: the bundled one, a plugin's from the core, or its first letter where neither loads. */
internal suspend fun modeShortcutIcon(context: Context, mode: Mode, info: ModeInfo, apiBaseUrl: String?, loader: ImageLoader?): Bitmap {
    val bitmap = Bitmap.createBitmap(ICON_SIDE, ICON_SIDE, Bitmap.Config.ARGB_8888)
    val canvas = Canvas(bitmap)
    val shown = Rect(ICON_INSET, ICON_INSET, ICON_SIDE - ICON_INSET, ICON_SIDE - ICON_INSET)
    val url = modeIconUrl(info, apiBaseUrl)
    val bundled = if (mode.icon != 0) ContextCompat.getDrawable(context, mode.icon) else null
    val loaded = if (bundled == null && url.isNotEmpty() && loader != null) {
        val request = ImageRequest.Builder(context).data(url).size(shown.width()).allowHardware(false).build()
        (loader.execute(request) as? SuccessResult)?.image?.toBitmap()
    } else {
        null
    }
    when {
        bundled != null -> {
            canvas.drawColor(ICON_BASE)
            bundled.mutate().apply { bounds = shown }.draw(canvas)
        }
        loaded != null -> {
            canvas.drawColor(ICON_BASE)
            canvas.drawBitmap(loaded, null, shown, Paint(Paint.FILTER_BITMAP_FLAG))
        }
        else -> {
            canvas.drawColor(mode.fallbackAccent.toInt())
            val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
                color = android.graphics.Color.WHITE
                textSize = shown.width() * 0.5f
                textAlign = Paint.Align.CENTER
                typeface = Typeface.DEFAULT_BOLD
            }
            val letter = info.label.trim().take(1).ifEmpty { mode.id.take(1).uppercase() }
            canvas.drawText(letter, shown.exactCenterX(), shown.exactCenterY() - (paint.ascent() + paint.descent()) / 2, paint)
        }
    }
    return bitmap
}

/** Asks the launcher to put [shortcut] on the home screen; false where it takes none. Before Android 8 it is a broadcast. */
internal fun pinModeShortcut(context: Context, shortcut: ShortcutInfoCompat): Boolean = runCatching {
    ShortcutManagerCompat.isRequestPinShortcutSupported(context) && ShortcutManagerCompat.requestPinShortcut(context, shortcut, null)
}.getOrDefault(false)

/** 设置 → 桌面快捷方式: every shown platform, a tap puts it on the home screen. */
@Composable
internal fun PhoneModeShortcutsPage(vm: AppViewModel, onBack: () -> Unit) {
    val modes = vm.modeOrder.sorted(ModeGroup.visibleModes(vm.hiddenModes, vm.modes))
    val (plugins, builtIns) = modes.partition { vm.modeInfo(it).isPlugin }
    SubpageScaffold(SettingsSubpage.SHORTCUTS.title, onBack) {
        item(key = "hint") {
            SectionFooter("点一个平台，就能把它的图标放到手机桌面，以后从桌面直接打开这个平台。没有弹出确认框时，请到系统设置里允许本应用「桌面快捷方式」权限。")
        }
        listOf("内置平台" to builtIns, "插件" to plugins).filter { it.second.isNotEmpty() }.forEach { (title, group) ->
            item(key = title) {
                PhoneSectionGroup(title = title) {
                    group.forEachIndexed { i, m ->
                        if (i > 0) PhoneHairlineDivider(Modifier.padding(start = 58.dp))
                        ShortcutRow(vm, m)
                    }
                }
            }
        }
    }
}

@Composable
private fun ShortcutRow(vm: AppViewModel, mode: Mode) {
    val tokens = MyDouyinColors.current
    val info = vm.modeInfo(mode)
    val shape = RoundedCornerShape(8.dp)
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(role = Role.Button, onClickLabel = "添加到桌面") { vm.addModeShortcut(mode) }
            .padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        ModeIcon(mode, info, vm.client?.endpoint?.apiBaseUrl, Modifier.size(32.dp).clip(shape).border(1.dp, tokens.hairline, shape))
        PhoneText(info.label, Modifier.weight(1f), style = PhoneTypography.body.copy(fontWeight = FontWeight.Medium), color = tokens.textPrimary, maxLines = 1)
        PhoneIcon(PhoneIcons.Plus, null, Modifier.size(16.dp), tint = tokens.textSecondary)
        PhoneText("添加", style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
    }
}
