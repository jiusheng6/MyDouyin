package dev.margbug.mydouyin.tv.ui.phone

import android.content.res.Configuration
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.overVideoSheetColor
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent

internal const val EPISODE_RANGE_SIZE = 30

/** The 30-episode ranges of a drama as their labels ("1-30", "31-60", …) over list positions. */
internal fun episodeRanges(count: Int): List<IntRange> =
    (0 until count step EPISODE_RANGE_SIZE).map { it until minOf(it + EPISODE_RANGE_SIZE, count) }

/** How the episode grid packs its buttons: [columns] across, each [aspect] wide to its height. */
internal data class EpisodeGridSpec(val columns: Int, val aspect: Float, val fontSp: Int, val spacing: Dp)

/** Five roomy buttons a row in portrait; the short landscape sheet packs ten smaller ones a row (#882). */
internal fun episodeGridSpec(landscape: Boolean): EpisodeGridSpec =
    if (landscape) EpisodeGridSpec(columns = 10, aspect = 1.4f, fontSp = 14, spacing = 6.dp)
    else EpisodeGridSpec(columns = 5, aspect = 1.25f, fontSp = 16, spacing = 8.dp)

/**
 * The drama's episode picker at 68% of the window: 30-episode range tabs, 正序/倒序, and a
 * grid by [episodeGridSpec] with the playing episode marked. [onPick] gets the episode's index.
 */
@Composable
internal fun PhoneDramaEpisodeSheet(
    title: String,
    episodes: List<Episode>,
    currentIndex: Int,
    onPick: (Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val ranges = remember(episodes.size) { episodeRanges(episodes.size) }
    val currentPos = episodes.indexOfFirst { it.index == currentIndex }.coerceAtLeast(0)
    var range by remember(episodes.size) { mutableIntStateOf((currentPos / EPISODE_RANGE_SIZE).coerceIn(0, (ranges.size - 1).coerceAtLeast(0))) }
    var descending by remember { mutableStateOf(false) }
    val grid = episodeGridSpec(LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE)
    PhoneBottomSheet(onDismiss = onDismiss, detent = 0.68f, containerColor = overVideoSheetColor()) {
        Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 12.dp, top = 2.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            PhoneText("选集", style = PhoneTypography.sectionTitle, maxLines = 1)
            PhoneText(
                listOf(title, "全${episodes.size}集").filter { it.isNotBlank() }.joinToString(" · "),
                Modifier.padding(start = 8.dp).weight(1f),
                style = PhoneTypography.meta,
                color = tokens.textTertiary,
                maxLines = 1,
            )
            PhoneText(
                if (descending) "倒序" else "正序",
                Modifier.clip(CircleShape).border(1.dp, tokens.hairlineStrong, CircleShape)
                    .semantics { contentDescription = if (descending) "倒序排列" else "正序排列" }
                    .clickable(role = Role.Button) { descending = !descending }
                    .padding(horizontal = 12.dp, vertical = 5.dp),
                style = PhoneTypography.meta.copy(fontWeight = FontWeight.Medium),
                color = tokens.textSecondary,
            )
        }
        if (ranges.size > 1) {
            LazyRow(
                Modifier.fillMaxWidth().padding(bottom = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp),
            ) {
                itemsIndexed(ranges) { i, r ->
                    val active = i == range
                    PhoneText(
                        "${r.first + 1}-${r.last + 1}",
                        Modifier.clip(CircleShape)
                            .background(if (active) accent.copy(alpha = 0.16f) else tokens.well)
                            .semantics { selected = active }
                            .clickable(role = Role.Tab) { range = i }
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                        style = PhoneTypography.meta.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
                        color = if (active) accent else tokens.textSecondary,
                    )
                }
            }
        }
        val shown = ranges.getOrNull(range)?.let { r -> episodes.slice(r) }.orEmpty().let { if (descending) it.reversed() else it }
        LazyVerticalGrid(
            columns = GridCells.Fixed(grid.columns),
            modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(grid.spacing),
            verticalArrangement = Arrangement.spacedBy(grid.spacing),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(bottom = 16.dp),
        ) {
            items(shown, key = { it.index }) { ep ->
                val playing = ep.index == currentIndex
                Box(
                    Modifier.aspectRatio(grid.aspect).clip(RoundedCornerShape(10.dp))
                        .background(if (playing) accent.copy(alpha = 0.16f) else tokens.well)
                        .then(if (playing) Modifier.border(1.5.dp, accent, RoundedCornerShape(10.dp)) else Modifier)
                        .semantics {
                            contentDescription = "第${ep.index + 1}集"
                            selected = playing
                        }
                        .clickable(role = Role.Button) {
                            dismiss { if (!playing) onPick(ep.index) }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    PhoneText(
                        "${ep.index + 1}",
                        style = PhoneTypography.label.copy(fontSize = grid.fontSp.sp, fontWeight = if (playing) FontWeight.Bold else FontWeight.Medium),
                        color = if (playing) accent else tokens.textPrimary,
                    )
                    if (playing) {
                        Row(Modifier.align(Alignment.BottomEnd).padding(5.dp), horizontalArrangement = Arrangement.spacedBy(1.5.dp), verticalAlignment = Alignment.Bottom) {
                            listOf(6, 10, 7).forEach { h -> Box(Modifier.size(2.dp, h.dp).background(accent, RoundedCornerShape(1.dp))) }
                        }
                    }
                }
            }
        }
        Spacer(Modifier.size(4.dp))
    }
}
