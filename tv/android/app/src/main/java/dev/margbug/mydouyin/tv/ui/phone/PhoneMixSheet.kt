package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.RouteOption
import dev.margbug.mydouyin.tv.core.mixLabel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.overVideoSheetColor
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull

/** 合集 · 某某某 · 第3集 › under a short video's caption (#1687); a tap lists the episodes. */
@Composable
internal fun MixBar(mix: RouteOption, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Row(
        modifier.clip(RoundedCornerShape(8.dp)).background(Color(0x5C000000)).clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        PhoneIcon(PhoneIcons.ListFilled, null, Modifier.size(14.dp), tint = Color.White)
        PhoneText(
            mix.mixLabel,
            Modifier.weight(1f, fill = false),
            style = PhoneTypography.meta.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
            color = Color.White,
            maxLines = 1,
            overflow = TextOverflow.MiddleEllipsis, // keeps the episode after a long name
        )
        PhoneIcon(PhoneIcons.ChevronRight, null, Modifier.size(14.dp), tint = Color(0xB8FFFFFF))
    }
}

/** Every episode of [mix], opened at [playingId], as iOS's 合集 tab lists them. [onPick] gets them all and the one tapped. */
@Composable
internal fun PhoneMixSheet(
    mix: RouteOption,
    playingId: String,
    load: suspend () -> Load<List<MediaCard>>,
    onPick: (List<MediaCard>, Int) -> Unit,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    var attempt by remember { mutableIntStateOf(0) }
    var episodes by remember { mutableStateOf<Load<List<MediaCard>>>(Load.Loading) }
    LaunchedEffect(mix.id, attempt) {
        episodes = Load.Loading
        episodes = load()
    }
    PhoneBottomSheet(onDismiss = onDismiss, detent = 0.68f, containerColor = overVideoSheetColor()) {
        val sheet = this
        when (val shown = episodes) {
            is Load.Ready -> {
                val cards = shown.value
                PhoneText(
                    "${mix.name} · 共 ${cards.size} 集",
                    Modifier.padding(start = 16.dp, end = 16.dp, top = 2.dp, bottom = 8.dp),
                    style = PhoneTypography.sectionTitle,
                    maxLines = 1,
                )
                val playing = cards.indexOfFirst { it.id == playingId }
                LazyColumn(Modifier.fillMaxWidth().weight(1f), state = rememberLazyListState((playing - 2).coerceAtLeast(0))) {
                    itemsIndexed(cards, key = { _, card -> card.id }) { i, card ->
                        MixEpisodeRow(card, i == playing) { sheet.dismiss { if (i != playing) onPick(cards, i) } }
                    }
                }
            }
            else -> Column(
                Modifier.fillMaxWidth().padding(vertical = 48.dp, horizontal = 32.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                val failed = shown as? Load.Failed
                PhoneText(failed?.let { "合集加载失败：${it.error.message}" } ?: "加载中…", style = PhoneTypography.body, color = tokens.textTertiary)
                if (failed != null) PhoneChip("重试", false, { attempt++ })
            }
        }
    }
}

/** 第12集 · 01:15 · 正在播放, the line under an episode's title. */
internal fun mixEpisodeMeta(card: MediaCard, playing: Boolean): String = listOfNotNull(
    card.mixEpisode,
    card.durationSec.takeIf { it > 0 }?.let { formatTime(it.toLong()) },
    "正在播放".takeIf { playing },
).joinToString(" · ")

internal val MediaCard.mixEpisode: String?
    get() = (extra["mixEpisode"] as? JsonPrimitive)?.intOrNull?.let { "第${it}集" }

@Composable
private fun MixEpisodeRow(card: MediaCard, playing: Boolean, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    Row(
        Modifier.fillMaxWidth().semantics { selected = playing }.clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.size(57.dp, 76.dp).clip(RoundedCornerShape(6.dp)).background(tokens.well)) {
            Cover(LocalCoverUrl.current(card), Modifier.matchParentSize())
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(5.dp)) {
            PhoneText(
                card.title.ifBlank { card.mixEpisode.orEmpty() },
                style = PhoneTypography.body.copy(fontWeight = if (playing) FontWeight.SemiBold else FontWeight.Normal),
                color = if (playing) accent else tokens.textPrimary,
                maxLines = 2,
            )
            PhoneText(
                mixEpisodeMeta(card, playing),
                style = PhoneTypography.meta,
                color = if (playing) accent else tokens.textTertiary,
                maxLines = 1,
            )
        }
    }
}
