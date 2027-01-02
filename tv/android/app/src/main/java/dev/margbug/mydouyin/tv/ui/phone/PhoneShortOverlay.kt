package dev.margbug.mydouyin.tv.ui.phone

import android.content.res.Resources
import android.text.format.DateUtils
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.horizontalDrag
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.PopupProperties
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.core.isDouyinShortVideo
import dev.margbug.mydouyin.tv.core.isShortDrama
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.VideoOrientationChoices
import dev.margbug.mydouyin.tv.ui.ScaledPopup
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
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
import dev.margbug.mydouyin.tv.ui.theme.TvIcons
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import kotlin.math.roundToInt
import kotlin.math.roundToLong

internal val ShortLikeRed = Color(0xFFFE2C55)
private val CollectAmber = Color(0xFFFBBF24)
private val FollowGreen = Color(0xFF22C55E)

private val VideoTextShadow = Shadow(color = Color(0xB3000000), offset = Offset(0f, 1f), blurRadius = 4f)

/** White text over video, with the shadow baked in so it reads on bright frames. */
internal fun onVideo(style: TextStyle): TextStyle = style.copy(color = Color.White, shadow = VideoTextShadow)

/** What a short-feed page shows around the video, as the iOS feed's four cell kinds. */
internal enum class ShortCellMode { SHORT_VIDEO, DRAMA_RECOMMEND, DRAMA_BINGE, LIVE }

/** Live rooms get the live cell; a short drama embedded in a channel recommends, opened alone it binges. */
internal fun shortCellMode(session: PlaySession?, card: MediaCard?, embedded: Boolean): ShortCellMode {
    return when {
        session?.isLive == true || (session == null && card?.isLive == true) -> ShortCellMode.LIVE
        session?.isShortDrama ?: card?.isShortDrama ?: false -> if (embedded) ShortCellMode.DRAMA_RECOMMEND else ShortCellMode.DRAMA_BINGE
        else -> ShortCellMode.SHORT_VIDEO
    }
}

/** When and where a short video was posted, "昨天 22:15 · 广东", after the author (#1966); what is unknown is left out. */
internal fun shortPostedText(session: PlaySession, res: Resources, nowMs: Long = System.currentTimeMillis()): String =
    listOf(if (session.publishedAt > 0) postedAgo(session.publishedAt * 1000, res, nowMs) else session.pubTime, session.ipLabel)
        .filter { it.isNotBlank() }.joinToString(" · ")

/**
 * [atMs] as 小红书 puts it: 刚刚, 5 分钟前, 3 小时前, 昨天 22:15, 2 to 5 天前, then the day, 12-20 within the year.
 * Days go by the calendar, so last night is 昨天 at any hour.
 */
internal fun postedAgo(atMs: Long, res: Resources, nowMs: Long): String {
    val at = Calendar.getInstance().apply { timeInMillis = atMs }
    val now = Calendar.getInstance().apply { timeInMillis = nowMs }
    fun Calendar.day() = (timeInMillis + get(Calendar.ZONE_OFFSET) + get(Calendar.DST_OFFSET)).floorDiv(DateUtils.DAY_IN_MILLIS)
    fun date(pattern: String) = SimpleDateFormat(pattern, Locale.ROOT).format(at.time)
    val days = now.day() - at.day()
    val minutes = (nowMs - atMs) / DateUtils.MINUTE_IN_MILLIS
    return when {
        days >= 0 && minutes < 1 -> res.getString(R.string.dy_posted_now)
        days >= 0 && minutes < 60 -> res.getString(R.string.dy_posted_minutes, minutes)
        days == 0L -> res.getString(R.string.dy_posted_hours, minutes / 60)
        days == 1L -> res.getString(R.string.dy_posted_yesterday, date("HH:mm"))
        days in 2L..5L -> res.getString(R.string.dy_posted_days, days)
        at.get(Calendar.YEAR) == now.get(Calendar.YEAR) -> date("MM-dd")
        else -> date("yyyy-MM-dd")
    }
}

/** 发布时间 to the second and IP 属地, for a look when asked for (#1865); what is unknown is left out. */
@Composable
private fun PostedDetails(session: PlaySession, color: Color) {
    if (session.publishedAt > 0) {
        val at = remember(session.publishedAt) { SimpleDateFormat("yyyy-MM-dd HH:mm:ss", Locale.ROOT).format(Date(session.publishedAt * 1000)) }
        PhoneText(stringResource(R.string.dy_posted_at, at), style = PhoneTypography.meta, color = color, maxLines = 1)
    }
    if (session.ipLabel.isNotBlank()) {
        PhoneText(stringResource(R.string.dy_posted_from, session.ipLabel), style = PhoneTypography.meta, color = color, maxLines = 1)
    }
}

/** "01:00 / 03:00 +15s" while scrubbing. */
internal fun scrubClockText(targetMs: Long, durationMs: Long, startMs: Long): String {
    val delta = ((targetMs - startMs) / 1000.0).roundToLong()
    val sign = if (delta >= 0) "+" else "-"
    return "${formatTime(targetMs / 1000)} / ${formatTime(durationMs / 1000)} $sign${kotlin.math.abs(delta)}s"
}

/** The rail's icon with its count under it, a baked shadow keeping both crisp over video. */
@Composable
private fun RailButton(
    icon: ImageVector,
    label: String,
    description: String,
    metrics: ShortRailMetrics,
    tint: Color = Color.White,
    selected: Boolean = false,
    onClick: () -> Unit,
) {
    Column(
        // The whole item, icon and count, is one generous target (iOS ShortRailActionButton).
        Modifier.widthIn(min = 56.dp).clip(RoundedCornerShape(12.dp))
            .semantics {
                contentDescription = description
                if (selected) this.selected = true
            }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(1.dp),
    ) {
        Box(contentAlignment = Alignment.Center) {
            PhoneIcon(icon, null, Modifier.size(metrics.icon).offset(0.dp, 1.dp), tint = Color(0x59000000))
            PhoneIcon(icon, null, Modifier.size(metrics.icon), tint = tint)
        }
        PhoneText(label, style = onVideo(PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold, fontFeatureSettings = "tnum")), maxLines = 1)
    }
}

/** Rail sizes: iOS's 32 dp glyphs beside a 48 dp avatar, tightened where the screen is short. */
internal data class ShortRailMetrics(val icon: Dp, val avatar: Dp, val spacing: Dp, val listen: Dp)

/**
 * The rail for a screen [heightDp] tall. Six items at full size need about 470 dp, so a landscape
 * phone (or a short split-screen window) gets the compact set instead of pushing the avatar off the top.
 */
internal fun shortRailMetrics(heightDp: Int): ShortRailMetrics = when {
    heightDp in 1 until 480 -> ShortRailMetrics(icon = 24.dp, avatar = 36.dp, spacing = 2.dp, listen = 32.dp)
    heightDp in 1 until 640 -> ShortRailMetrics(icon = 30.dp, avatar = 44.dp, spacing = 8.dp, listen = 40.dp)
    else -> ShortRailMetrics(icon = 32.dp, avatar = 48.dp, spacing = 14.dp, listen = 44.dp)
}

/**
 * The short feed's right rail: the creator's avatar with a follow dot (a drama's 出品方 where it is known, #1826), then like, comment,
 * collect (or 追剧, 选集 for dramas), share, and the listen badge. [compact] keeps like, collect and listen behind one key (#1845).
 */
@Composable
internal fun PhoneShortRail(
    mode: ShortCellMode,
    session: PlaySession,
    authorName: String,
    avatarUrl: String,
    onAvatar: (() -> Unit)?,
    onFollow: () -> Unit,
    onLike: () -> Unit,
    onComments: () -> Unit,
    onCollect: () -> Unit,
    onEpisodes: () -> Unit,
    onShare: () -> Unit,
    onListen: (() -> Unit)?,
    modifier: Modifier = Modifier,
    commentCount: Long = session.actions.commentCount,
    /** 评论, 弹幕 where the site has no comments but this has danmaku to list, null for neither. */
    commentLabel: String? = "评论",
    compact: Boolean = false,
) {
    val a: PlayActions = session.actions
    val m = shortRailMetrics(LocalConfiguration.current.screenHeightDp)
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(m.spacing)) {
        val drama = mode == ShortCellMode.DRAMA_BINGE || mode == ShortCellMode.DRAMA_RECOMMEND
        if (!drama || onAvatar != null) {
            Box(Modifier.padding(bottom = 6.dp), contentAlignment = Alignment.BottomCenter) {
                AvatarBadgeView(
                    authorName,
                    Modifier.border(1.5.dp, Color.White, CircleShape)
                        .semantics { contentDescription = if (drama) "出品方主页" else "作者主页" }
                        .then(if (onAvatar != null) Modifier.clickable(role = Role.Button, onClick = onAvatar) else Modifier),
                    url = avatarUrl,
                    size = m.avatar,
                )
                if (!drama && a.canFollow || session.source == Mode.DOUYIN && session.authorId.isNotEmpty()) {
                    Box(
                        Modifier.offset(y = 10.dp).size(20.dp).clip(CircleShape)
                            .background(if (a.followed) FollowGreen else ShortLikeRed)
                            .semantics {
                                contentDescription = if (a.followed) "已关注" else "关注"
                                selected = a.followed
                            }
                            .clickable(role = Role.Button, onClick = onFollow),
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(if (a.followed) PhoneIcons.Check else PhoneIcons.Plus, null, Modifier.size(12.dp), tint = Color.White)
                    }
                }
            }
        }
        // 追剧 is the rail's heart with how many follow, as on iOS: 红果 collects, other dramas follow.
        if (drama && (a.canCollect || a.canFollow)) {
            val tracked = if (a.canCollect) a.collected else a.followed
            RailButton(
                PhoneIcons.HeartFilled,
                if (a.canCollect && a.favoriteCount > 0) compactCount(a.favoriteCount) else if (tracked) "已追" else "追剧",
                if (tracked) "取消追剧" else "追剧",
                m,
                tint = if (tracked) ShortLikeRed else Color.White,
                selected = tracked,
                onClick = if (a.canCollect) onCollect else onFollow,
            )
        }
        // The site's counts show signed out too, as on iOS; a tap then says why it cannot act.
        if (!drama && !compact) LikeKey(a, m, onLike)
        if (commentLabel != null) RailButton(PhoneIcons.CommentFilled, if (commentCount > 0) compactCount(commentCount) else commentLabel, commentLabel, m, onClick = onComments)
        if (drama) {
            if (session.episodes.size > 1) RailButton(PhoneIcons.ListFilled, "选集", "选集", m, onClick = onEpisodes)
        } else if (compact) {
            RailMenu(session, m, onLike, onCollect, onListen)
        } else {
            CollectKey(a, m, onCollect)
        }
        RailButton(PhoneIcons.ShareFilled, if (a.shareCount > 0) compactCount(a.shareCount) else "分享", if (drama) "分享" else "分享和更多", m, onClick = onShare)
        if (onListen != null && !drama && !compact) {
            val label = if (session.source == Mode.TIKTOK) "听音频" else "听抖音"
            Box(
                Modifier.size(m.listen).clip(CircleShape).background(Color(0x66000000)).border(1.dp, Color(0x47FFFFFF), CircleShape)
                    .semantics { contentDescription = label }
                    .clickable(role = Role.Button, onClick = onListen),
                contentAlignment = Alignment.Center,
            ) {
                PhoneIcon(PhoneIcons.Headphones, null, Modifier.size(22.dp), tint = Color.White)
            }
        }
    }
}

@Composable
private fun LikeKey(a: PlayActions, m: ShortRailMetrics, onLike: () -> Unit) {
    if (!a.canLike && a.likeCount <= 0) return
    RailButton(
        PhoneIcons.HeartFilled,
        if (a.likeCount > 0) compactCount(a.likeCount) else "点赞",
        if (a.liked) "取消点赞" else "点赞",
        m,
        tint = if (a.liked) ShortLikeRed else Color.White,
        selected = a.liked,
        onClick = onLike,
    )
}

@Composable
private fun CollectKey(a: PlayActions, m: ShortRailMetrics, onCollect: () -> Unit) {
    if (!a.canCollect && a.favoriteCount <= 0) return
    RailButton(
        PhoneIcons.StarFilled,
        if (a.favoriteCount > 0) compactCount(a.favoriteCount) else if (a.collected) "已藏" else "收藏",
        if (a.collected) "取消收藏" else "收藏",
        m,
        tint = if (a.collected) CollectAmber else Color.White,
        selected = a.collected,
        onClick = onCollect,
    )
}

/** 精简右侧栏's 互动 key (#1845): a heart and a star, lit as liked and collected, that open 点赞, 收藏 and 听抖音 beside it, under when and where the video was posted (#1865). */
@Composable
private fun RailMenu(session: PlaySession, m: ShortRailMetrics, onLike: () -> Unit, onCollect: () -> Unit, onListen: (() -> Unit)?) {
    val a = session.actions
    var open by remember(session.sessionId) { mutableStateOf(false) }
    Box {
        RailButton(
            PhoneIcons.HeartFilled, stringResource(R.string.dy_rail_menu), stringResource(R.string.dy_rail_menu_open), m,
            tint = if (a.liked) ShortLikeRed else Color.White,
            selected = a.liked || a.collected,
        ) { open = true }
        // On the heart's lower right, with a dark rim to tell the two apart.
        Box(Modifier.align(Alignment.TopCenter).offset(x = m.icon * 0.42f, y = m.icon * 0.55f), contentAlignment = Alignment.Center) {
            PhoneIcon(PhoneIcons.StarFilled, null, Modifier.size(m.icon * 0.66f), tint = Color(0xB3000000))
            PhoneIcon(PhoneIcons.StarFilled, null, Modifier.size(m.icon * 0.5f), tint = if (a.collected) CollectAmber else Color.White)
        }
        if (open) {
            val aside = with(LocalDensity.current) { 64.dp.roundToPx() }
            ScaledPopup(Alignment.CenterEnd, IntOffset(-aside, 0), { open = false }, PopupProperties(focusable = true)) {
                Column(
                    Modifier.clip(RoundedCornerShape(16.dp)).background(Color(0xF01C1C1E)).padding(horizontal = 12.dp, vertical = 8.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    PostedDetails(session, Color(0xB8FFFFFF))
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        LikeKey(a, m) { open = false; onLike() }
                        CollectKey(a, m) { open = false; onCollect() }
                        if (onListen != null) RailButton(PhoneIcons.Headphones, "听抖音", "听抖音", m) { open = false; onListen() }
                    }
                }
            }
        }
    }
}

/** The caption under the author: two lines with 展开 ⌄, the whole text with 收起 ⌃, whose key takes [swipes] (#1844). */
@Composable
internal fun ExpandableCaption(text: String, swipes: Modifier) {
    if (text.isBlank()) return
    var expanded by remember(text) { mutableStateOf(false) }
    var overflows by remember(text) { mutableStateOf(false) }
    Column {
        androidx.compose.foundation.text.BasicText(
            text,
            style = onVideo(PhoneTypography.body.copy(fontSize = 14.5.sp, lineHeight = 20.sp)),
            maxLines = if (expanded) 12 else 2,
            overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!expanded) overflows = it.hasVisualOverflow },
        )
        if (overflows || expanded) {
            PhoneText(
                if (expanded) "收起 ⌃" else "展开 ⌄",
                swipes.padding(top = 2.dp).clickable(role = Role.Button) { expanded = !expanded },
                style = onVideo(PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold)),
            )
        }
    }
}

/**
 * The hairline progress at the bottom: 2dp, 4dp under a finger. A press jumps, a drag seeks as it
 * goes; [onScrub] gets the target while dragging (null on release) for the clock pill.
 */
@Composable
internal fun HairlineScrubber(
    positionMs: Long,
    durationMs: Long,
    scrubMs: Long?,
    onScrub: (Long?) -> Unit,
    onSeek: (Long) -> Unit,
    modifier: Modifier = Modifier,
    /** The played part at rest; 进度条颜色 picks a dimmer one against burn-in (#1120). */
    played: Color = ProgressColor.WHITE.color,
    /** The line across the middle of a taller touch area rather than along its bottom (#1124). */
    centered: Boolean = false,
) {
    val accent = LocalAccent.current
    val scrub by rememberUpdatedState(onScrub)
    val seek by rememberUpdatedState(onSeek)
    val shown = scrubMs ?: positionMs
    val fraction = (shown.toFloat() / durationMs.coerceAtLeast(1)).coerceIn(0f, 1f)
    val dragging = scrubMs != null
    Canvas(
        modifier.fillMaxWidth().height(22.dp)
            .semantics {
                contentDescription = "播放进度"
                progressBarRangeInfo = ProgressBarRangeInfo(fraction, 0f..1f)
                setProgress {
                    onSeek((it.coerceIn(0f, 1f) * durationMs).roundToLong())
                    true
                }
            }
            .pointerInput(durationMs) {
                awaitEachGesture {
                    val down = awaitFirstDown()
                    down.consume()
                    if (durationMs <= 0) return@awaitEachGesture
                    fun at(x: Float) = (x / size.width.coerceAtLeast(1)).coerceIn(0f, 1f).let { (it * durationMs).roundToLong() }
                    var target = at(down.position.x)
                    var lastSeekAt = 0L
                    scrub(target)
                    try {
                        val released = horizontalDrag(down.id) { change ->
                            target = at(change.position.x)
                            scrub(target)
                            if (change.uptimeMillis - lastSeekAt > 120) {
                                lastSeekAt = change.uptimeMillis
                                seek(target)
                            }
                            change.consume()
                        }
                        if (released) seek(target)
                    } finally {
                        scrub(null)
                    }
                }
            },
    ) {
        val h = (if (dragging) 4.dp else 2.dp).toPx()
        val y = if (centered) (size.height - h) / 2 else size.height - h
        drawRect(Color(0x40FFFFFF), topLeft = Offset(0f, y), size = Size(size.width, h))
        drawRect(if (dragging) accent else played, topLeft = Offset(0f, y), size = Size(size.width * fraction, h))
        if (dragging) drawCircle(Color.White, 6.dp.toPx(), Offset(size.width * fraction, y + h / 2))
    }
}

@Composable
internal fun ScrubClockPill(text: String, modifier: Modifier = Modifier) {
    PhoneText(
        text,
        modifier.clip(RoundedCornerShape(16.dp)).background(Color(0xA8000000)).padding(horizontal = 14.dp, vertical = 7.dp),
        style = PhoneTypography.label.copy(fontSize = 16.sp, fontWeight = FontWeight.SemiBold, fontFeatureSettings = "tnum"),
        color = Color.White,
        maxLines = 1,
    )
}

/** Floating bottom-right pill so clean-screen mode can always be left. */
@Composable
internal fun ExitCleanPill(onClick: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier.clip(CircleShape).background(Color(0x8C000000)).border(1.dp, Color(0x33FFFFFF), CircleShape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        PhoneIcon(PhoneIcons.EyeOff, null, Modifier.size(14.dp), tint = Color.White)
        PhoneText("退出清屏", style = PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold), color = Color.White)
    }
}

@Composable
internal fun TopPill(text: String, modifier: Modifier = Modifier) {
    PhoneText(
        text,
        modifier.clip(CircleShape).background(Color(0x8C000000)).padding(horizontal = 14.dp, vertical = 6.dp),
        style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
        color = Color.White,
        maxLines = 1,
    )
}

internal const val HEART_BURST_TAG = "short_heart_burst"

/** A heart popped at a tap, tilted, rising and fading out. */
internal data class HeartBurst(val id: Long, val at: Offset, val tilt: Float)

@Composable
internal fun HeartBurstView(burst: HeartBurst, onDone: () -> Unit) {
    val progress = remember(burst.id) { Animatable(0f) }
    val done by rememberUpdatedState(onDone)
    LaunchedEffect(burst.id) {
        progress.animateTo(1f, tween(720))
        done()
    }
    val density = LocalDensity.current
    val side = 96.dp
    val half = with(density) { side.toPx() / 2 }
    val p = progress.value
    val scale = if (p < 0.2f) 0.6f + p * 3f else 1.2f + (p - 0.2f) * 0.3f
    Box(
        Modifier.offset { IntOffset((burst.at.x - half).roundToInt(), (burst.at.y - half - p * half).roundToInt()) }
            .size(side)
            .testTag(HEART_BURST_TAG)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
                alpha = if (p < 0.6f) 1f else (1f - (p - 0.6f) / 0.4f).coerceIn(0f, 1f)
            }
            .rotate(burst.tilt),
    ) {
        PhoneIcon(PhoneIcons.HeartFilled, null, Modifier.size(side), tint = ShortLikeRed)
    }
}

/**
 * 红果's controls over the progress line, as iOS has them (`dramaBar`): play, danmaku, quality, speed, and the
 * drama's episodes. The swipe feed opens the drama, the standalone player opens its episodes.
 */
@Composable
internal fun DramaBar(
    session: PlaySession,
    embedded: Boolean,
    paused: Boolean,
    speed: Float,
    danmakuOn: Boolean,
    onPlayPause: () -> Unit,
    onLock: () -> Unit,
    onDanmaku: () -> Unit,
    onOptions: () -> Unit,
    onQuality: (String) -> Unit,
    onSpeed: (Float) -> Unit,
    onEpisodes: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val total = session.episodes.size
    Row(
        modifier.fillMaxWidth().height(40.dp).clip(RoundedCornerShape(12.dp)).background(Color(0x940F0F0F))
            .border(0.5.dp, Color(0x24FFFFFF), RoundedCornerShape(12.dp)).padding(horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        BarKey(if (paused) PhoneIcons.Play else PhoneIcons.Pause, if (paused) "继续播放" else "暂停", onPlayPause)
        BarKey(TvIcons.LockOpen, "锁定屏幕", onLock)
        Spacer(Modifier.weight(1f))
        if (session.danmaku.supported) {
            Box(
                Modifier.fillMaxHeight().toggleable(value = danmakuOn, role = Role.Switch, onValueChange = { onDanmaku() })
                    .semantics { contentDescription = "弹幕" }.padding(horizontal = 6.dp),
                contentAlignment = Alignment.Center,
            ) {
                PhoneText("弹", style = barStyle, color = if (danmakuOn) Color.White else Color(0x73FFFFFF), maxLines = 1)
            }
        }
        BarKey(PhoneIcons.Sliders, "播放设置", onOptions)
        if (session.qualities.isNotEmpty()) {
            val active = session.qualities.firstOrNull { it.active }
            BarMenu(
                // The bar has room for the resolution alone; 智能 says so in the menu.
                label = active?.label?.substringAfterLast("· ") ?: "清晰度",
                choices = session.qualities.map { q -> q.label to { if (!q.active) onQuality(q.id) } },
                chosen = active?.label,
            )
        }
        BarMenu(
            label = if (speed == 1f) "倍速" else "${speed}×",
            choices = PlaybackController.SPEEDS.map { s -> "${s}×" to { onSpeed(s) } },
            chosen = "${speed}×",
        )
        if (embedded || total > 1) {
            BarText(
                when {
                    !embedded -> "第 ${session.currentEpisodeIndex + 1} / $total 集"
                    total > 0 -> "选集($total)"
                    else -> "看剧"
                },
                onEpisodes,
            )
        }
    }
}

private val barStyle = PhoneTypography.label.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold, fontFeatureSettings = "tnum")

@Composable
private fun BarKey(icon: ImageVector, description: String, onClick: () -> Unit) {
    Box(
        Modifier.fillMaxHeight().width(32.dp).semantics { contentDescription = description }.clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PhoneIcon(icon, null, Modifier.size(17.dp), tint = Color.White)
    }
}

@Composable
private fun BarText(text: String, onClick: () -> Unit) {
    Box(Modifier.fillMaxHeight().clickable(role = Role.Button, onClick = onClick).padding(horizontal = 6.dp), contentAlignment = Alignment.Center) {
        PhoneText(text, style = barStyle, color = Color.White, maxLines = 1)
    }
}

/** A bar word that opens its choices just above it. */
@Composable
private fun BarMenu(label: String, choices: List<Pair<String, () -> Unit>>, chosen: String?) {
    var open by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxHeight()) {
        BarText(label) { open = true }
        if (open) {
            val lift = with(LocalDensity.current) { 44.dp.roundToPx() }
            ScaledPopup(Alignment.BottomCenter, IntOffset(0, -lift), { open = false }, PopupProperties(focusable = true)) {
                Column(
                    Modifier.width(IntrinsicSize.Max).heightIn(max = 320.dp).clip(RoundedCornerShape(12.dp)).background(Color(0xF01C1C1E))
                        .verticalScroll(rememberScrollState()).padding(vertical = 4.dp),
                ) {
                    choices.forEach { (text, pick) ->
                        PhoneText(
                            text,
                            Modifier.fillMaxWidth().clickable(role = Role.Button) { open = false; pick() }.padding(horizontal = 22.dp, vertical = 10.dp),
                            style = barStyle,
                            color = if (text == chosen) LocalAccent.current else Color.White,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

/** The live room's streamer pill: avatar, name, likes and a follow button. */
@Composable
internal fun LiveStreamerPill(
    name: String,
    avatarUrl: String,
    likes: Long,
    canFollow: Boolean,
    followed: Boolean,
    onFollow: () -> Unit,
    onOpen: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier.clip(CircleShape).background(Color(0x59000000))
            .then(if (onOpen != null) Modifier.clickable(role = Role.Button, onClick = onOpen) else Modifier)
            .padding(start = 3.dp, end = 4.dp, top = 3.dp, bottom = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(7.dp),
    ) {
        AvatarBadgeView(name, url = avatarUrl, size = 32.dp, live = true)
        Column(Modifier.widthIn(max = 120.dp)) {
            PhoneText(name, style = PhoneTypography.label.copy(fontSize = 13.sp), color = Color.White, maxLines = 1)
            if (likes > 0) PhoneText("${compactCount(likes)} 本场点赞", style = PhoneTypography.meta.copy(fontSize = 10.sp), color = Color(0xB3FFFFFF), maxLines = 1)
        }
        if (canFollow) {
            PhoneText(
                if (followed) "已关注" else "关注",
                Modifier.clip(CircleShape).background(if (followed) Color(0x33FFFFFF) else ShortLikeRed)
                    .clickable(role = Role.Button, onClick = onFollow)
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                style = PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold),
                color = Color.White,
            )
        }
    }
}

/** What the share/more sheet can do with the page on screen. */
internal class ShortMoreActions(
    val onQuality: (QualityOption) -> Unit,
    val onSpeed: (Float) -> Unit,
    val onScale: (VideoScaleMode) -> Unit,
    val onToggleClean: () -> Unit,
    val autoplayNext: Boolean?,
    val onAutoplayNext: (Boolean) -> Unit,
    /** 播完暂停 (#1820), null where the setting does not apply. */
    val pauseAtEnd: Boolean?,
    val onPauseAtEnd: (Boolean) -> Unit,
    /** 单视频循环 (#1974), null where the setting does not apply. */
    val loopSingle: Boolean?,
    val onLoopSingle: (Boolean) -> Unit,
    /** 精简右侧栏 (#1845), null where the setting does not apply. */
    val compactRail: Boolean?,
    val onCompactRail: (Boolean) -> Unit,
    /** 隐藏进度条 (#1500), null where the setting does not apply. */
    val progressHidden: Boolean?,
    val onProgressHidden: (Boolean) -> Unit,
    /** 界面显隐与防烧屏's 显示作者与简介, turned around (#1673). */
    val captionHidden: Boolean,
    val onCaptionHidden: (Boolean) -> Unit,
    val onDownload: (() -> Unit)?,
    /** Saves the post to the album (#1761, #1776). */
    val onSave: (() -> Unit)?,
    val onDownloadCover: (() -> Unit)?,
    /** 同音乐作品 (#1886), null where the post's music is not known. */
    val onMusic: (() -> Unit)?,
    val onShare: () -> Unit,
    val onRefresh: (() -> Unit)?,
    val onDislike: (() -> Unit)?,
    val onBlockAuthor: (() -> Unit)?,
    val onCast: () -> Unit,
    val onSleepTimer: () -> Unit,
    /** 锁屏 (#1119). */
    val onLock: () -> Unit,
    /** 定时 when off, else the running timer (定时 · 播完本集 / 定时 · 12:00). */
    val sleepLabel: String = "定时",
    /** The 弹幕 switch and its settings, where the video has danmaku (#1019). */
    val danmaku: (@Composable () -> Unit)? = null,
)

private class SheetActionItem(val icon: ImageVector, val label: String, val onClick: () -> Unit)

/**
 * Share / more: when and where it was posted, quality, speed, danmaku, picture, clean screen, offline download, cover, system share, 不感兴趣.
 * Portrait packs the actions four to a row; a short (landscape) screen puts them all on one smaller row,
 * and the body scrolls so 画质 and 倍速 are never cut off (#882).
 */
@Composable
internal fun PhoneShortMoreSheet(
    session: PlaySession,
    speed: Float,
    scale: VideoScaleMode,
    clean: Boolean,
    actions: ShortMoreActions,
    onDismiss: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val compact = LocalConfiguration.current.screenHeightDp in 1 until 480
    PhoneBottomSheet(onDismiss = onDismiss, containerColor = overVideoSheetColor()) {
        val sheet = this
        val items = listOfNotNull(
            SheetActionItem(PhoneIcons.Share, "分享", actions.onShare),
            if (session.photos.isEmpty()) SheetActionItem(PhoneIcons.Tv, "投屏", actions.onCast) else null,
            actions.onDownload?.let { SheetActionItem(PhoneIcons.Download, "离线下载", it) },
            actions.onSave?.let {
                val what = if (session.photos.isEmpty()) "视频" else if (session.photos.any { p -> p.isLive }) "实况" else "图片"
                SheetActionItem(PhoneIcons.Download, "保存$what", it)
            },
            actions.onDownloadCover?.let { SheetActionItem(PhoneIcons.Download, "下载封面", it) },
            actions.onMusic?.let { SheetActionItem(PhoneIcons.Music, stringResource(R.string.dy_same_music), it) },
            SheetActionItem(PhoneIcons.EyeOff, if (clean) "退出清屏" else "清屏", actions.onToggleClean),
            SheetActionItem(PhoneIcons.Lock, "锁屏", actions.onLock),
            actions.onDislike?.let { SheetActionItem(PhoneIcons.Close, "不感兴趣", it) },
            actions.onBlockAuthor?.let { SheetActionItem(PhoneIcons.User, stringResource(R.string.dy_block_author), it) },
            actions.onRefresh?.let { SheetActionItem(PhoneIcons.Refresh, "刷新推荐", it) },
            SheetActionItem(PhoneIcons.Timer, if (actions.sleepLabel == "定时") "定时关闭" else actions.sleepLabel, actions.onSleepTimer),
        )
        val perRow = if (compact) items.size else 4
        Column(
            Modifier.fillMaxWidth().weight(1f, fill = false).verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp).padding(bottom = 12.dp),
            verticalArrangement = Arrangement.spacedBy(if (compact) 6.dp else 10.dp),
        ) {
            if (session.publishedAt > 0 || session.ipLabel.isNotBlank()) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp), itemVerticalAlignment = Alignment.CenterVertically) { PostedDetails(session, tokens.textSecondary) }
            }
            items.chunked(perRow).forEach { row ->
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                    row.forEach { item -> SheetAction(item.icon, item.label, compact, Modifier.weight(1f)) { sheet.dismiss(item.onClick) } }
                    repeat(perRow - row.size) { Spacer(Modifier.weight(1f)) }
                }
            }
            if (session.qualities.isNotEmpty()) {
                SheetSection("画质")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    session.qualities.forEach { q -> PhoneChip(q.label, q.active, { sheet.dismiss { if (!q.active) actions.onQuality(q) } }) }
                }
            }
            if (!session.isLive && session.photos.isEmpty()) {
                SheetSection("倍速")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    PlaybackController.SPEEDS.forEach { s -> PhoneChip("${s}×", s == speed, { sheet.dismiss { actions.onSpeed(s) } }) }
                }
            }
            actions.autoplayNext?.let { enabled ->
                PhoneChip("自动连播下一集", enabled, { sheet.dismiss { actions.onAutoplayNext(!enabled) } })
            }
            actions.pauseAtEnd?.let { enabled ->
                PhoneChip(stringResource(R.string.dy_pause_at_end), enabled, { sheet.dismiss { actions.onPauseAtEnd(!enabled) } })
            }
            actions.loopSingle?.let { enabled ->
                PhoneChip(stringResource(R.string.dy_loop_single), enabled, { sheet.dismiss { actions.onLoopSingle(!enabled) } })
            }
            actions.compactRail?.let { on ->
                PhoneChip(stringResource(R.string.dy_compact_rail), on, { sheet.dismiss { actions.onCompactRail(!on) } })
            }
            actions.progressHidden?.let { hidden ->
                PhoneChip("隐藏进度条", hidden, { sheet.dismiss { actions.onProgressHidden(!hidden) } })
            }
            PhoneChip("隐藏作者与标题", actions.captionHidden, { sheet.dismiss { actions.onCaptionHidden(!actions.captionHidden) } })
            actions.danmaku?.invoke()
            SheetSection("画面缩放")
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                VideoScaleMode.entries.forEach { m -> PhoneChip(m.label, m == scale, { sheet.dismiss { actions.onScale(m) } }) }
            }
            if (session.photos.isEmpty()) {
                SheetSection("画面方向")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    VideoOrientationChoices { label, selected, pick -> PhoneChip(label, selected, { sheet.dismiss(pick) }) }
                }
            }
            PhoneText(
                listOf(session.title, session.author).filter { it.isNotBlank() }.joinToString(" · "),
                style = PhoneTypography.meta,
                color = tokens.textTertiary,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun ColumnScope.SheetSection(title: String) {
    PhoneText(title, Modifier.padding(top = 4.dp), style = PhoneTypography.label, color = MyDouyinColors.current.textSecondary)
}

@Composable
private fun SheetAction(icon: ImageVector, label: String, compact: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val tokens = MyDouyinColors.current
    Column(
        modifier.clip(RoundedCornerShape(12.dp)).clickable(role = Role.Button, onClick = onClick).padding(vertical = if (compact) 2.dp else 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(if (compact) 4.dp else 6.dp),
    ) {
        Box(Modifier.size(if (compact) 40.dp else 48.dp).clip(CircleShape).background(tokens.well), contentAlignment = Alignment.Center) {
            PhoneIcon(icon, null, Modifier.size(22.dp), tint = tokens.textPrimary)
        }
        PhoneText(label, style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
    }
}

/** True when the 不感兴趣 / 刷新推荐 pair applies: a Douyin short video in its feed. */
internal fun canDislike(session: PlaySession?): Boolean = session?.isDouyinShortVideo == true
