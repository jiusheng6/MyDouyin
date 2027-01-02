package dev.margbug.mydouyin.tv.player

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SubtitleTrack
import dev.margbug.mydouyin.tv.ui.AppViewModel
import kotlinx.coroutines.delay

/** The words of a song (#1918): the track an audio plugin names `lyrics` or labels 歌词. */
internal val PlaySession.lyricsTrack: SubtitleTrack?
    get() = subtitles.firstOrNull { it.id == "lyrics" || "歌词" in it.label }

internal data class LyricLine(val startMs: Long, val text: String, val translation: String?)

private val LRC_STAMP = Regex("""\[(\d{1,3}:\d{2}(?:[.:]\d{1,3})?)]""")

/** VTT and SRT as subtitles are read, else LRC, which the core passes on as the plugin gave it. */
internal fun lyricsOf(text: String): List<LyricLine> {
    val cues = SubtitleParser.parse(text)
    if (cues.isNotEmpty()) return cues.map { LyricLine(it.startMs, it.lines.first(), it.lines.getOrNull(1)) }
    return text.lines().flatMap { raw ->
        val words = raw.replace(LRC_STAMP, "").trim()
        if (words.isEmpty()) emptyList() else LRC_STAMP.findAll(raw).map { it.groupValues[1] }.map { stamp ->
            val (min, sec) = stamp.split(':', limit = 2)
            SubtitleParser.timestamp("$min:${sec.replace(':', '.')}") to words
        }.toList()
    }.groupBy({ it.first }, { it.second }).toSortedMap().map { (at, words) -> LyricLine(at, words[0], words.getOrNull(1)) }
}

/** [session]'s lyrics once read; empty without any, or when they do not load. */
@Composable
internal fun rememberLyrics(vm: AppViewModel, session: PlaySession?): List<LyricLine> {
    val url = session?.lyricsTrack?.url
    var lines by remember(session?.sessionId, url) { mutableStateOf(emptyList<LyricLine>()) }
    LaunchedEffect(session?.sessionId, url) {
        if (url != null) lines = runCatching { vm.client?.subtitleText(url)?.let(::lyricsOf) }.getOrNull().orEmpty()
    }
    return lines
}

/**
 * Lyrics that follow the song, the line being sung in the middle; a click on one goes there. A remote's keys stay the
 * player's, so no line takes the focus.
 */
@Composable
internal fun LyricsColumn(lines: List<LyricLine>, pb: PlaybackController, large: Boolean, modifier: Modifier = Modifier, seekable: Boolean = true) {
    fun sung() = pb.positionMs().let { at -> lines.indexOfLast { it.startMs <= at + 120 } }
    var active by remember(lines) { mutableIntStateOf(sung()) }
    val list = rememberLazyListState(active.coerceAtLeast(0))
    LaunchedEffect(lines) {
        while (true) {
            active = sung()
            delay(150)
        }
    }
    LaunchedEffect(lines, active) { if (!list.isScrollInProgress) list.animateScrollToItem(active.coerceAtLeast(0)) }
    BoxWithConstraints(modifier) {
        LazyColumn(
            Modifier.fillMaxSize(),
            state = list,
            contentPadding = PaddingValues(vertical = maxHeight * 0.42f),
            verticalArrangement = Arrangement.spacedBy(if (large) 18.dp else 12.dp),
        ) {
            itemsIndexed(lines) { i, line ->
                val now = i == active
                val color = if (now) Color.White else Color(0x80E8E0D0)
                val size = if (large) (if (now) 30 else 23) else (if (now) 21 else 16)
                Column(
                    Modifier.fillMaxWidth().focusProperties { canFocus = false }.semantics { selected = now }
                        .clickable(enabled = seekable) { pb.seekTo(line.startMs) },
                ) {
                    Text(line.text, color = color, style = TextStyle(fontSize = size.sp, lineHeight = (size * 1.35f).sp, fontWeight = if (now) FontWeight.Bold else FontWeight.Normal))
                    line.translation?.let { Text(it, color = color, style = TextStyle(fontSize = (size * 0.7f).sp, lineHeight = size.sp)) }
                }
            }
        }
    }
}
