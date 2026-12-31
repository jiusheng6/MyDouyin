package dev.margbug.mydouyin.tv.ui

import android.content.res.Configuration
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import kotlin.math.roundToInt

/** 界面缩放's steps, the desktop's (internal/app uiScales). */
private val UI_SCALES = listOf(0.75f, 0.8f, 0.9f, 1f, 1.1f, 1.25f, 1.5f)

/** The narrowest window the touch layout is made for; Android's own display size setting stops there too. */
private const val MIN_WIDTH_DP = 320

/** The steps a screen [smallestWidthDp] wide has room for: enlarging stops where 设置 itself would no longer fit. */
internal fun uiScalesFor(smallestWidthDp: Int): List<Float> = UI_SCALES.filter { it <= 1f || smallestWidthDp / it >= MIN_WIDTH_DP }

/** [chosen], or the largest step below it that fits: a split window or a folded phone is narrower than where it was chosen. */
internal fun fittingUiScale(chosen: Float, smallestWidthDp: Int): Float = uiScalesFor(smallestWidthDp).last { it <= chosen }

internal fun uiScaleLabel(scale: Float): String = "${(scale * 100).roundToInt()}%"

private val LocalUiScale = staticCompositionLocalOf { 1f }

/** Draws the touch interface at 界面缩放 (#1758), as a browser zooms a page: text, icons and spacing alike. TV keeps its own size. */
@Composable
internal fun UiScaleRoot(vm: AppViewModel, content: @Composable () -> Unit) {
    val scale = if (LocalIsTv.current) 1f else fittingUiScale(vm.uiScale, LocalConfiguration.current.smallestScreenWidthDp)
    CompositionLocalProvider(LocalUiScale provides scale) { UiScaled(content) }
}

/**
 * Scales one window's density, and the window size layouts read to match. `smallestScreenWidthDp` stays the device's:
 * it decides whether a player turns the screen, which a car's cannot.
 */
@Composable
private fun UiScaled(content: @Composable () -> Unit) {
    val scale = LocalUiScale.current
    val density = LocalDensity.current
    val config = LocalConfiguration.current
    CompositionLocalProvider(
        LocalDensity provides remember(density, scale) { Density(density.density * scale, density.fontScale) },
        LocalConfiguration provides remember(config, scale) {
            Configuration(config).apply {
                screenWidthDp = (config.screenWidthDp / scale).roundToInt()
                screenHeightDp = (config.screenHeightDp / scale).roundToInt()
            }
        },
        content = content,
    )
}

/** A [Dialog] at 界面缩放: its window starts over from the device's density. */
@Composable
internal fun ScaledDialog(onDismissRequest: () -> Unit, properties: DialogProperties, content: @Composable () -> Unit) =
    Dialog(onDismissRequest, properties) { UiScaled(content) }

/** A [Popup] at 界面缩放, for the same reason. */
@Composable
internal fun ScaledPopup(
    alignment: Alignment = Alignment.TopStart,
    offset: IntOffset,
    onDismissRequest: () -> Unit,
    properties: PopupProperties,
    content: @Composable () -> Unit,
) = Popup(alignment, offset, onDismissRequest, properties) { UiScaled(content) }
