package dev.margbug.mydouyin.tv.player

import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SkipSegment
import dev.margbug.mydouyin.tv.core.TvSettings

/** What 空降助手 does with a type of segment, [key] in [TvSettings.biliSponsorPolicy] as on the desktop (#1716). */
internal enum class SponsorPolicy(val key: String, val label: String) {
    AUTO("auto", "自动跳过"),
    MANUAL("manual", "手动提示"),
    MARK("mark", "仅标色"),
    OFF("off", "关闭"),
}

/**
 * SponsorBlock's categories as 空降助手 shows them on Android (#758): the name a skip names, its color on the
 * progress bar (the desktop's), and what is done with it until the user picks: sponsors, intros and outros
 * skip; the rest are only colored.
 */
internal enum class SponsorCategory(val key: String, val label: String, val color: Color, val default: SponsorPolicy) {
    SPONSOR("sponsor", "赞助广告", Color(0xFF00D400), SponsorPolicy.AUTO),
    SELF_PROMO("selfpromo", "自我推广", Color(0xFFFFFF00), SponsorPolicy.MARK),
    INTERACTION("interaction", "三连提醒", Color(0xFFCC00FF), SponsorPolicy.MARK),
    INTRO("intro", "片头", Color(0xFF00FFFF), SponsorPolicy.AUTO),
    OUTRO("outro", "片尾", Color(0xFF0202ED), SponsorPolicy.AUTO),
    PREVIEW("preview", "预告回顾", Color(0xFF008FD6), SponsorPolicy.MARK),
    PADDING("padding", "凑时长", Color(0xFF9A9A9A), SponsorPolicy.MARK),
    MUSIC_OFFTOPIC("music_offtopic", "非音乐部分", Color(0xFFFF9900), SponsorPolicy.MARK),
    FILLER("filler", "离题闲聊", Color(0xFF7300FF), SponsorPolicy.MARK),
    ;

    companion object {
        fun of(key: String): SponsorCategory? = entries.firstOrNull { it.key == key }
    }
}

/** What 空降助手 does with [category], on B站 and YouTube alike. */
internal fun TvSettings.sponsorPolicy(category: SponsorCategory): SponsorPolicy =
    SponsorPolicy.entries.firstOrNull { it.key == biliSponsorPolicy[category.key] } ?: category.default

private fun TvSettings.sponsorPolicy(seg: SkipSegment): SponsorPolicy =
    SponsorCategory.of(seg.category)?.let { sponsorPolicy(it) } ?: SponsorPolicy.OFF

/**
 * Whether 空降助手 skips and colors [s]'s segments: YouTube's switch is this device's ([youtubeOn], #758),
 * B站's the core setting that has Core ask its server (#1140).
 */
internal fun skipsSponsors(s: PlaySession, youtubeOn: Boolean, settings: TvSettings): Boolean = when (s.source) {
    Mode.YOUTUBE -> youtubeOn
    Mode.BILI -> settings.biliSponsor
    else -> false
}

/** How long 撤销 stays offered after a skip. */
internal const val SPONSOR_UNDO_MS = 5_000L

/** A skip just made: what it skipped and where playback was, for 撤销. */
data class SponsorSkip(val label: String, val backMs: Long, val atMs: Long)

/** How long the skip of a [SponsorPolicy.MANUAL] segment stays offered. */
internal const val SPONSOR_OFFER_MS = 10_000L

/** A segment playing that the user may skip, since [atMs]. */
data class SponsorOffer(val segment: SkipSegment, val label: String, val atMs: Long)

/** The segment of [policy] whose stretch holds [positionMs], not in [done]. */
internal fun List<SkipSegment>.skipAt(positionMs: Long, done: Set<String>, settings: TvSettings, policy: SponsorPolicy): SkipSegment? = firstOrNull {
    it.action == "skip" && settings.sponsorPolicy(it) == policy && it.id !in done &&
        positionMs >= it.startSec * 1000 && positionMs < it.endSec * 1000 - 500
}

/** The segments of [s] the progress bar colors: none with 空降助手 off, else those of every type not turned off. */
internal fun coloredSegments(s: PlaySession, youtubeOn: Boolean, settings: TvSettings): List<SkipSegment> =
    if (skipsSponsors(s, youtubeOn, settings)) s.skipSegments.filter { settings.sponsorPolicy(it) != SponsorPolicy.OFF } else emptyList()

/** The stretches colored on the progress bar: each known category's, not a highlight point or a whole-video label. */
internal fun List<SkipSegment>.barSpans(): List<Pair<SkipSegment, Color>> = mapNotNull { seg ->
    val category = SponsorCategory.of(seg.category) ?: return@mapNotNull null
    (seg to category.color).takeIf { (seg.action == "skip" || seg.action == "mute") && seg.endSec > seg.startSec }
}

/** Colors [segments]' stretches over a progress track [thick] high, [inset] in from either side. */
internal fun DrawScope.drawSkipSegments(segments: List<SkipSegment>, durationMs: Long, thick: Float, inset: Float = 0f) {
    if (durationMs <= 0) return
    val track = size.width - inset * 2
    val top = center.y - thick / 2
    for ((seg, color) in segments.barSpans()) {
        val start = (seg.startSec * 1000 / durationMs).toFloat().coerceIn(0f, 1f)
        val end = (seg.endSec * 1000 / durationMs).toFloat().coerceIn(0f, 1f)
        if (end <= start) continue
        drawRoundRect(color, Offset(inset + track * start, top), Size(track * (end - start), thick), CornerRadius(thick / 2))
    }
}
