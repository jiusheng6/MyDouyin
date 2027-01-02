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
import androidx.compose.ui.unit.Dp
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

/** 界面字号's steps under 远距离 (#1941). */
internal val FAR_TEXT_SCALES = listOf(1f, 1.25f, 1.5f)

/** How much wider a card is under 远距离: six posters a row become four. */
private const val FAR_CARD_SCALE = 1.5f

/**
 * The size the interface is drawn at. Touch zooms whole, by [zoom]. A TV under 远距离 is [far]: its [text] alone
 * grows and layouts make room for it, so pictures, video and the safe area stay as they are (#1941).
 */
internal data class UiSize(val zoom: Float = 1f, val text: Float = 1f, val far: Boolean = false) {
    /** A length that holds text, grown with it. */
    fun forText(length: Dp): Dp = length * text

    /** The width of a card. */
    fun forCard(width: Dp): Dp = if (far) width * FAR_CARD_SCALE else width
}

internal val LocalUiSize = staticCompositionLocalOf { UiSize() }

/** Draws the touch interface at 界面缩放 (#1758), as a browser zooms a page: text, icons and spacing alike; a TV's at 远距离's 界面字号. */
@Composable
internal fun UiScaleRoot(vm: AppViewModel, content: @Composable () -> Unit) {
    val size = when {
        !LocalIsTv.current -> UiSize(zoom = fittingUiScale(vm.uiScale, LocalConfiguration.current.smallestScreenWidthDp))
        vm.tvFarView -> UiSize(text = vm.tvTextScale, far = true)
        else -> UiSize()
    }
    CompositionLocalProvider(LocalUiSize provides size) { UiScaled(content) }
}

/**
 * Scales one window's density, and the window size layouts read to match. `smallestScreenWidthDp` stays the device's:
 * it decides whether a player turns the screen, which a car's cannot.
 */
@Composable
private fun UiScaled(content: @Composable () -> Unit) {
    val size = LocalUiSize.current
    val scale = size.zoom
    val density = LocalDensity.current
    val config = LocalConfiguration.current
    CompositionLocalProvider(
        LocalDensity provides remember(density, size) { Density(density.density * scale, density.fontScale * size.text) },
        LocalConfiguration provides remember(config, scale) {
            Configuration(config).apply {
                screenWidthDp = (config.screenWidthDp / scale).roundToInt()
                screenHeightDp = (config.screenHeightDp / scale).roundToInt()
            }
        },
        content = content,
    )
}

/** Leaves out 界面字号, for text with a size setting of its own: 弹幕, 字幕, a book's page. */
@Composable
internal fun OwnTextSize(content: @Composable () -> Unit) {
    val density = LocalDensity.current
    val text = LocalUiSize.current.text
    CompositionLocalProvider(LocalDensity provides remember(density, text) { Density(density.density, density.fontScale / text) }, content = content)
}

/** Takes 界面字号 as a zoom of everything, for an overlay of tiles made to one size. */
@Composable
internal fun ZoomedWithText(content: @Composable () -> Unit) {
    val density = LocalDensity.current
    val text = LocalUiSize.current.text
    CompositionLocalProvider(
        LocalDensity provides remember(density, text) { Density(density.density * text, density.fontScale / text) },
        LocalUiSize provides LocalUiSize.current.copy(text = 1f),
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
