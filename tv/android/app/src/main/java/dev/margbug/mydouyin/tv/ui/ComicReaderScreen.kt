package dev.margbug.mydouyin.tv.ui

import android.content.SharedPreferences
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroidSize
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import coil3.request.CachePolicy
import coil3.request.ImageRequest
import coil3.request.crossfade
import dev.margbug.mydouyin.tv.core.ComicChapter
import dev.margbug.mydouyin.tv.core.ComicPage
import dev.margbug.mydouyin.tv.core.ComicPromptRequest
import dev.margbug.mydouyin.tv.core.ComicShelfItem
import dev.margbug.mydouyin.tv.core.ComicSourcesPayload
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSlider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.phone.SheetField
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

/** Comic reading layout modes shared by Phone and Android TV. */
enum class ComicReadingMode(val id: String, val label: String) {
    WEBTOON("webtoon", "条漫"),
    LTR("ltr", "左开"),
    RTL("rtl", "右开"),
    ;

    companion object {
        fun fromId(raw: String?, default: ComicReadingMode): ComicReadingMode =
            entries.firstOrNull { it.id.equals(raw?.trim(), ignoreCase = true) } ?: default
    }
}

/** UI state for the full-screen comic reader (Plan C / Venera). */
data class ComicReaderState(
    val book: MediaCard,
    val chapter: Load<ComicChapter> = Load.Loading,
    val currentPageIndex: Int = 0,
    val scrollFraction: Double = 0.0,
    val readingMode: ComicReadingMode = ComicReadingMode.WEBTOON,
    val nightDimmer: Float = 0f,
    val hudVisible: Boolean = false,
    val tocVisible: Boolean = false,
    val routes: List<Route> = emptyList(),
    val activeRouteId: String = "",
    val tocLoading: Boolean = false,
    val gen: Int = 0,
) {
    val activeRoute: Route?
        get() = routes.firstOrNull { it.id == activeRouteId } ?: routes.firstOrNull()
}

/** UI state for the Venera comic sources & repos manager sheet/dialog. */
data class ComicSourcesState(
    val open: Boolean = false,
    val mode: Mode? = null,
    val load: Load<ComicSourcesPayload> = Load.Loading,
    val busy: Boolean = false,
    val checkingShelf: Boolean = false,
    val shelfUpdates: List<ComicShelfItem> = emptyList(),
    val shelfChecked: Boolean = false,
    val activePrompt: ComicPromptRequest? = null,
    val promptSubmitting: Boolean = false,
)

/** Navigation outcome when stepping a comic page visually (left/right) or logically (prev/next). */
internal sealed interface ComicNavOutcome {
    data class GoToPage(val index: Int) : ComicNavOutcome
    data class SwitchChapter(val delta: Int, val atEnd: Boolean) : ComicNavOutcome
    data object None : ComicNavOutcome
}

/**
 * Resolves a visual horizontal tap or D-pad key ([visualDirection]: `-1` = left, `+1` = right)
 * into a target page or chapter transition, reversing direction in [ComicReadingMode.RTL] manga mode.
 */
internal fun comicStepPage(
    currentPage: Int,
    totalPages: Int,
    visualDirection: Int,
    mode: ComicReadingMode,
): ComicNavOutcome {
    if (visualDirection == 0) return ComicNavOutcome.None
    val normalized = if (visualDirection < 0) -1 else +1
    val logicalDelta = if (mode == ComicReadingMode.RTL) -normalized else normalized
    return comicLogicalStep(currentPage, totalPages, logicalDelta)
}

/**
 * Resolves a logical step (`-1` = previous page/chapter, `+1` = next page/chapter).
 */
internal fun comicLogicalStep(
    currentPage: Int,
    totalPages: Int,
    logicalDelta: Int,
): ComicNavOutcome {
    if (logicalDelta == 0) return ComicNavOutcome.None
    val step = if (logicalDelta < 0) -1 else +1
    if (totalPages <= 0) return ComicNavOutcome.SwitchChapter(step, atEnd = step < 0)
    val clamped = currentPage.coerceIn(0, totalPages - 1)
    val next = clamped + step
    return when {
        next in 0 until totalPages -> ComicNavOutcome.GoToPage(next)
        next < 0 -> ComicNavOutcome.SwitchChapter(-1, atEnd = true)
        else -> ComicNavOutcome.SwitchChapter(+1, atEnd = false)
    }
}

private const val COMIC_PREF_READING_MODE = "comic_reading_mode"
private const val COMIC_PREF_NIGHT_DIMMER = "comic_night_dimmer"
internal const val COMIC_MAX_NIGHT_DIMMER = 0.75f

internal fun defaultComicReadingMode(isTv: Boolean): ComicReadingMode =
    if (isTv) ComicReadingMode.LTR else ComicReadingMode.WEBTOON

internal fun loadComicReadingMode(prefs: SharedPreferences, isTv: Boolean): ComicReadingMode =
    ComicReadingMode.fromId(prefs.getString(COMIC_PREF_READING_MODE, null), defaultComicReadingMode(isTv))

internal fun saveComicReadingMode(prefs: SharedPreferences, mode: ComicReadingMode): ComicReadingMode {
    prefs.edit().putString(COMIC_PREF_READING_MODE, mode.id).apply()
    return mode
}

internal fun loadComicNightDimmer(prefs: SharedPreferences): Float =
    prefs.getFloat(COMIC_PREF_NIGHT_DIMMER, 0f).coerceIn(0f, COMIC_MAX_NIGHT_DIMMER)

internal fun saveComicNightDimmer(prefs: SharedPreferences, alpha: Float): Float {
    val clamped = alpha.coerceIn(0f, COMIC_MAX_NIGHT_DIMMER)
    prefs.edit().putFloat(COMIC_PREF_NIGHT_DIMMER, clamped).apply()
    return clamped
}

/**
 * Full-screen Comic Reader supporting Phone (Webtoon vertical strip + LTR/RTL HorizontalPager with
 * pinch/double-tap zoom, floating HUD, TOC sheet, night dimmer) and Android TV (low-memory single-page
 * default + D-pad navigation + focusable HUD & TOC overlays).
 */
@Composable
fun ComicReaderScreen(vm: AppViewModel) {
    val state = vm.comicReader ?: return
    val isTv = LocalIsTv.current
    val context = LocalContext.current

    BackHandler {
        when {
            state.tocVisible -> vm.setComicTocVisible(false)
            state.hudVisible -> vm.setComicHudVisible(false)
            else -> vm.closeComicReader()
        }
    }

    // Prefetch next 3 pages on phone (or next 1 page on TV to keep RAM usage low on 1-2GB boxes).
    val readyChapter = state.chapter.valueOrNull
    LaunchedEffect(readyChapter?.chapterId, state.currentPageIndex, isTv) {
        val ch = readyChapter ?: return@LaunchedEffect
        val prefetchCount = if (isTv) 1 else 3
        val start = (state.currentPageIndex + 1).coerceAtLeast(0)
        if (start < ch.pages.size) {
            val urls = ch.pages.subList(start, minOf(ch.pages.size, start + prefetchCount))
                .map { it.url }
                .filter { it.isNotBlank() }
            if (urls.isNotEmpty()) CoverImages.prefetch(context, urls)
        }
    }

    StatusBarBackingEffect(dark = true)
    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black),
    ) {
        if (isTv) {
            TvComicReader(vm, state)
        } else {
            PhoneComicReader(vm, state)
        }
        if (state.nightDimmer > 0.01f) {
            Box(
                Modifier
                    .fillMaxSize()
                    .background(Color.Black.copy(alpha = state.nightDimmer.coerceIn(0f, COMIC_MAX_NIGHT_DIMMER))),
            )
        }
        if (!isTv) {
            PhoneComicHudOverlay(vm, state)
            if (state.tocVisible) PhoneComicTocSheet(vm, state)
        } else {
            if (state.hudVisible) TvComicHudOverlay(vm, state)
            if (state.tocVisible) TvComicTocOverlay(vm, state)
        }
    }
}

// ------------------------------------------------------------------ Phone Comic Reader

@Composable
private fun PhoneComicReader(vm: AppViewModel, state: ComicReaderState) {
    when (val load = state.chapter) {
        Load.Loading -> ComicStatusScreen(
            title = "正在加载「${state.book.title}」…",
            subtitle = null,
            onBack = vm::closeComicReader,
        )
        is Load.Failed -> ComicStatusScreen(
            title = "加载漫画章节失败",
            subtitle = load.error.message,
            actionLabel = "重试",
            onAction = vm::retryComicChapter,
            onBack = vm::closeComicReader,
        )
        is Load.Ready -> {
            val ch = load.value
            if (ch.pages.isEmpty()) {
                ComicStatusScreen(
                    title = ch.title.ifBlank { state.book.title },
                    subtitle = "本话暂无可显示的图片",
                    actionLabel = if (ch.nextId.isNotEmpty()) "下一话" else "重试",
                    onAction = {
                        if (ch.nextId.isNotEmpty()) vm.turnComicChapter(+1, atEnd = false)
                        else vm.retryComicChapter()
                    },
                    onBack = vm::closeComicReader,
                )
            } else if (state.readingMode == ComicReadingMode.WEBTOON) {
                // Each chapter loaded gets a reader of its own, which starts at the page the state holds.
                key(state.gen) { PhoneWebtoonReader(vm, state, ch) }
            } else {
                key(state.gen) { PhonePagedComicReader(vm, state, ch) }
            }
        }
    }
}

/** The page a strip of [total] pages shows, under [header] items: at its very end the last, however short. */
private fun LazyListState.comicPage(header: Int, total: Int): Int =
    if (canScrollBackward && !canScrollForward) total - 1 else (firstVisibleItemIndex - header).coerceIn(0, total - 1)

private fun comicFraction(page: Int, total: Int): Double = if (total <= 1) 0.0 else page.toDouble() / (total - 1)

@Composable
private fun PhoneWebtoonReader(
    vm: AppViewModel,
    state: ComicReaderState,
    ch: ComicChapter,
) {
    val hasPrevHeader = ch.prevId.isNotEmpty()
    val headerOffset = if (hasPrevHeader) 1 else 0
    val listState = rememberLazyListState(state.currentPageIndex + headerOffset)
    var scale by remember(ch.chapterId) { mutableFloatStateOf(1f) }
    var offsetX by remember(ch.chapterId) { mutableFloatStateOf(0f) }
    var offsetY by remember(ch.chapterId) { mutableFloatStateOf(0f) }

    // Respond to HUD page jumps.
    LaunchedEffect(listState) {
        vm.comicPageJumps.collect { listState.scrollToItem(it + headerOffset) }
    }

    // Track current visible page & scroll fraction.
    LaunchedEffect(listState, ch.chapterId, headerOffset) {
        snapshotFlow { listState.comicPage(headerOffset, ch.pages.size) }.distinctUntilChanged().collect { page ->
            vm.onComicPageChanged(page, comicFraction(page, ch.pages.size))
        }
    }

    BoxWithConstraints(
        Modifier
            .fillMaxSize()
            .clipToBounds()
            .pointerInput(ch.chapterId) {
                detectTapGestures(
                    onDoubleTap = {
                        if (scale > 1.05f) {
                            scale = 1f
                            offsetX = 0f
                            offsetY = 0f
                        } else {
                            scale = 2.2f
                        }
                    },
                    onTap = { vm.toggleComicHud() },
                )
            }
            .pointerInput(ch.chapterId) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    do {
                        val event = awaitPointerEvent()
                        val pressedCount = event.changes.count { it.pressed }
                        val zoomChange = event.calculateZoom()
                        val panChange = event.calculatePan()
                        if (pressedCount >= 2 || scale > 1.01f) {
                            val nextScale = (scale * zoomChange).coerceIn(1f, 3.2f)
                            val maxX = ((nextScale - 1f) * size.width / 2f).coerceAtLeast(0f)
                            val maxY = ((nextScale - 1f) * size.height / 2f).coerceAtLeast(0f)
                            if (nextScale <= 1.01f) {
                                scale = 1f
                                offsetX = 0f
                                offsetY = 0f
                            } else {
                                scale = nextScale
                                offsetX = (offsetX + panChange.x).coerceIn(-maxX, maxX)
                                offsetY = (offsetY + panChange.y).coerceIn(-maxY, maxY)
                            }
                            if (pressedCount >= 2 || abs(panChange.x) > abs(panChange.y)) {
                                event.changes.forEach { if (it.positionChanged()) it.consume() }
                            }
                        }
                    } while (event.changes.any { it.pressed })
                }
            },
    ) {
        val context = LocalContext.current
        val imageLoader = LocalImageLoader.current ?: coil3.SingletonImageLoader.get(context)
        LazyColumn(
            state = listState,
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = scale
                    scaleY = scale
                    translationX = offsetX
                    translationY = offsetY
                },
            verticalArrangement = Arrangement.spacedBy(0.dp),
            contentPadding = PaddingValues(0.dp),
        ) {
            if (hasPrevHeader) {
                item(key = "prev-chapter") {
                    ComicChapterBoundaryBar(
                        label = "上一话",
                        hint = "点击跳转到上一话",
                        onClick = { vm.turnComicChapter(-1, atEnd = false) },
                        modifier = Modifier.statusBarsPadding(),
                    )
                }
            }
            itemsIndexed(ch.pages, key = { i, p -> "${ch.chapterId}:${p.index}:$i" }) { _, page ->
                ComicWebtoonPageItem(page = page, imageLoader = imageLoader, context = context)
            }
            item(key = "next-chapter") {
                ComicChapterFooter(
                    chapter = ch,
                    onPrev = { vm.turnComicChapter(-1, atEnd = false) },
                    onNext = { vm.turnComicChapter(+1, atEnd = false) },
                    onExit = vm::closeComicReader,
                )
            }
        }
    }
}

@Composable
private fun ComicWebtoonPageItem(
    page: ComicPage,
    imageLoader: coil3.ImageLoader,
    context: android.content.Context,
) {
    val ratio = if (page.width > 0 && page.height > 0) {
        (page.width.toFloat() / page.height.toFloat()).coerceIn(0.12f, 4f)
    } else null
    val request = remember(page.url) {
        ImageRequest.Builder(context)
            .data(page.url)
            .crossfade(false)
            .build()
    }
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .then(if (ratio != null) Modifier.aspectRatio(ratio) else Modifier.heightIn(min = 240.dp))
            .background(Color(0xFF0E0E10)),
        contentAlignment = Alignment.Center,
    ) {
        AsyncImage(
            model = request,
            imageLoader = imageLoader,
            contentDescription = "第 ${page.index + 1} 页",
            contentScale = ContentScale.FillWidth,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun PhonePagedComicReader(
    vm: AppViewModel,
    state: ComicReaderState,
    ch: ComicChapter,
) {
    val rtl = state.readingMode == ComicReadingMode.RTL
    val initialPage = state.currentPageIndex.coerceIn(0, (ch.pages.size - 1).coerceAtLeast(0))
    val pagerState = rememberPagerState(initialPage = initialPage, pageCount = { ch.pages.size })
    val scope = rememberCoroutineScope()
    var zoom by remember(ch.chapterId, pagerState.currentPage) { mutableFloatStateOf(1f) }
    var pan by remember(ch.chapterId, pagerState.currentPage) { mutableStateOf(Offset.Zero) }

    LaunchedEffect(pagerState) {
        vm.comicPageJumps.collect { pagerState.scrollToPage(it) }
    }

    LaunchedEffect(pagerState, ch.chapterId) {
        snapshotFlow { pagerState.currentPage }.distinctUntilChanged().collect { page ->
            vm.onComicPageChanged(page, comicFraction(page, ch.pages.size))
        }
    }

    fun handleVisualStep(direction: Int) {
        when (val out = comicStepPage(pagerState.currentPage, ch.pages.size, direction, state.readingMode)) {
            is ComicNavOutcome.GoToPage -> scope.launch { pagerState.animateScrollToPage(out.index) }
            is ComicNavOutcome.SwitchChapter -> vm.turnComicChapter(out.delta, atEnd = out.atEnd)
            ComicNavOutcome.None -> Unit
        }
    }

    val context = LocalContext.current
    val imageLoader = LocalImageLoader.current ?: coil3.SingletonImageLoader.get(context)

    HorizontalPager(
        state = pagerState,
        reverseLayout = rtl,
        userScrollEnabled = zoom <= 1.02f,
        beyondViewportPageCount = 1,
        modifier = Modifier.fillMaxSize(),
    ) { pageIndex ->
        val page = ch.pages[pageIndex]
        val request = remember(page.url) {
            ImageRequest.Builder(context)
                .data(page.url)
                .crossfade(false)
                .build()
        }
        BoxWithConstraints(
            Modifier
                .fillMaxSize()
                .clipToBounds()
                .pointerInput(ch.chapterId, pageIndex, state.readingMode) {
                    detectTapGestures(
                        onDoubleTap = {
                            if (zoom > 1.05f) {
                                zoom = 1f
                                pan = Offset.Zero
                            } else {
                                zoom = 2.2f
                            }
                        },
                        onTap = { tap ->
                            if (zoom > 1.05f) {
                                vm.toggleComicHud()
                            } else {
                                val width = size.width.toFloat().coerceAtLeast(1f)
                                val frac = tap.x / width
                                when {
                                    frac < 0.30f -> handleVisualStep(-1)
                                    frac > 0.70f -> handleVisualStep(+1)
                                    else -> vm.toggleComicHud()
                                }
                            }
                        },
                    )
                }
                .pointerInput(ch.chapterId, pageIndex) {
                    awaitEachGesture {
                        awaitFirstDown(requireUnconsumed = false)
                        do {
                            val event = awaitPointerEvent()
                            val pressedCount = event.changes.count { it.pressed }
                            if (pressedCount >= 2 || zoom > 1.02f) {
                                val zoomDelta = event.calculateZoom()
                                val panDelta = event.calculatePan()
                                val centroidSize = event.calculateCentroidSize(useCurrent = false)
                                val nextZoom = (zoom * zoomDelta).coerceIn(1f, 3.5f)
                                if (nextZoom <= 1.02f) {
                                    zoom = 1f
                                    pan = Offset.Zero
                                } else {
                                    val maxX = ((nextZoom - 1f) * size.width / 2f).coerceAtLeast(0f)
                                    val maxY = ((nextZoom - 1f) * size.height / 2f).coerceAtLeast(0f)
                                    zoom = nextZoom
                                    pan = Offset(
                                        (pan.x + panDelta.x).coerceIn(-maxX, maxX),
                                        (pan.y + panDelta.y).coerceIn(-maxY, maxY),
                                    )
                                }
                                if (pressedCount >= 2 || centroidSize > 0f || zoom > 1.02f) {
                                    event.changes.forEach { if (it.positionChanged()) it.consume() }
                                }
                            }
                        } while (event.changes.any { it.pressed })
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            AsyncImage(
                model = request,
                imageLoader = imageLoader,
                contentDescription = "第 ${pageIndex + 1} 页",
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer {
                        scaleX = zoom
                        scaleY = zoom
                        translationX = pan.x
                        translationY = pan.y
                    },
            )
        }
    }
}

@Composable
private fun ComicChapterBoundaryBar(
    label: String,
    hint: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .background(Color(0xFF141418))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 20.dp, vertical = 18.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(2.dp)) {
            PhoneText(label, style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold), color = Color.White)
            PhoneText(hint, style = PhoneTypography.meta, color = Color(0xAAFFFFFF))
        }
    }
}

@Composable
private fun ComicChapterFooter(
    chapter: ComicChapter,
    onPrev: () -> Unit,
    onNext: () -> Unit,
    onExit: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(Color(0xFF141418))
            .navigationBarsPadding()
            .padding(horizontal = 20.dp, vertical = 28.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        PhoneText(
            text = if (chapter.nextId.isNotEmpty()) "本话已读完" else "已是最后一话",
            style = PhoneTypography.sectionTitle,
            color = Color.White,
        )
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (chapter.prevId.isNotEmpty()) {
                PhoneSecondaryButton(label = "上一话", onClick = onPrev)
            }
            if (chapter.nextId.isNotEmpty()) {
                PhonePrimaryButton(label = "下一话", onClick = onNext)
            } else {
                PhoneSecondaryButton(label = "返回详情", onClick = onExit)
            }
        }
    }
}

// ------------------------------------------------------------------ Phone Floating HUD & TOC Sheet

@Composable
private fun PhoneComicHudOverlay(vm: AppViewModel, state: ComicReaderState) {
    val ch = state.chapter.valueOrNull
    val totalPages = ch?.pages?.size ?: 0
    val currentPage = if (totalPages > 0) state.currentPageIndex.coerceIn(0, totalPages - 1) else 0
    val accent = LocalAccent.current
    var jumping by rememberSaveable { mutableStateOf(false) }

    Box(Modifier.fillMaxSize()) {
        // Top HUD bar
        AnimatedVisibility(
            visible = state.hudVisible,
            modifier = Modifier.align(Alignment.TopCenter),
            enter = slideInVertically { -it } + fadeIn(),
            exit = slideOutVertically { -it } + fadeOut(),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Brush.verticalGradient(listOf(Color(0xE60D0E12), Color(0xCC0D0E12))))
                    .statusBarsPadding()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                PhoneIconButton(
                    icon = PhoneIcons.ArrowLeft,
                    contentDescription = "返回",
                    onClick = vm::closeComicReader,
                    tint = Color.White,
                    containerColor = Color(0x26FFFFFF),
                    borderColor = Color(0x33FFFFFF),
                )
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    PhoneText(
                        text = ch?.bookTitle?.ifBlank { state.book.title } ?: state.book.title,
                        style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
                        color = Color.White,
                        maxLines = 1,
                    )
                    val subtitle = buildString {
                        val chapTitle = ch?.title.orEmpty()
                        if (chapTitle.isNotBlank()) append(chapTitle)
                        if (totalPages > 0) {
                            if (isNotEmpty()) append(" · ")
                            append("${currentPage + 1} / $totalPages")
                        }
                    }
                    if (subtitle.isNotEmpty()) {
                        PhoneText(subtitle, style = PhoneTypography.meta, color = Color(0xB8FFFFFF), maxLines = 1)
                    }
                }
                PhoneSecondaryButton(
                    label = "目录",
                    onClick = { vm.setComicTocVisible(true) },
                    leadingIcon = PhoneIcons.ListIcon,
                    height = 36.dp,
                )
            }
        }

        // Bottom HUD bar
        AnimatedVisibility(
            visible = state.hudVisible,
            modifier = Modifier.align(Alignment.BottomCenter),
            enter = slideInVertically { it } + fadeIn(),
            exit = slideOutVertically { it } + fadeOut(),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Color(0xEA0D0E12))
                    .border(1.dp, Color(0x22FFFFFF), RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp))
                    .navigationBarsPadding()
                    .padding(horizontal = 16.dp, vertical = 14.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (totalPages > 1) {
                    PhoneChip(
                        label = "${currentPage + 1} / $totalPages 页 · 跳转",
                        selected = false,
                        onClick = { jumping = true },
                        modifier = Modifier.align(Alignment.CenterHorizontally),
                    )
                }

                // Page scrubber + prev/next chapter buttons
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    PhoneChip(
                        label = "上一话",
                        selected = false,
                        onClick = { vm.turnComicChapter(-1, atEnd = false) },
                    )
                    if (totalPages > 1) {
                        PhoneSlider(
                            value = currentPage.toFloat() / (totalPages - 1).toFloat(),
                            onValueChange = { frac ->
                                val target = (frac * (totalPages - 1)).roundToInt().coerceIn(0, totalPages - 1)
                                vm.jumpComicPage(target)
                            },
                            modifier = Modifier.weight(1f),
                            accent = accent,
                        )
                    } else {
                        Spacer(Modifier.weight(1f))
                    }
                    PhoneChip(
                        label = "下一话",
                        selected = false,
                        onClick = { vm.turnComicChapter(+1, atEnd = false) },
                    )
                }

                // Reading mode selector
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    PhoneText("阅读模式", style = PhoneTypography.caption, color = Color(0xCCFFFFFF))
                    PhoneSegmentedControl(
                        items = ComicReadingMode.entries,
                        selected = state.readingMode,
                        label = { it.label },
                        onSelect = vm::setComicReadingMode,
                        modifier = Modifier.weight(1f),
                    )
                }

                // Night dimmer slider
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    PhoneText("夜间调暗", style = PhoneTypography.caption, color = Color(0xCCFFFFFF))
                    PhoneSlider(
                        value = (state.nightDimmer / COMIC_MAX_NIGHT_DIMMER).coerceIn(0f, 1f),
                        onValueChange = { vm.setComicNightDimmer(it * COMIC_MAX_NIGHT_DIMMER) },
                        modifier = Modifier.weight(1f),
                        accent = accent,
                    )
                    PhoneText(
                        "${((state.nightDimmer / COMIC_MAX_NIGHT_DIMMER) * 100f).roundToInt()}%",
                        style = PhoneTypography.tabularMeta(),
                        color = Color(0xCCFFFFFF),
                        modifier = Modifier.width(38.dp),
                        textAlign = TextAlign.End,
                    )
                }
            }
        }
        if (jumping && totalPages > 0) {
            PhoneComicJumpSheet(currentPage + 1, totalPages, onJump = vm::jumpComicPage) { jumping = false }
        }
    }
}

/** The 0-based page [typed] asks for, the nearest there is; null when nothing was typed. */
internal fun comicTypedPage(typed: String, total: Int): Int? = typed.toIntOrNull()?.coerceIn(1, total)?.minus(1)

private const val COMIC_PAGE_DIGITS = 6

@Composable
private fun PhoneComicJumpSheet(current: Int, total: Int, onJump: (Int) -> Unit, onDismiss: () -> Unit) {
    var typed by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        fun submit() {
            val page = comicTypedPage(typed, total) ?: return
            sheet.dismiss { onJump(page) }
        }
        Column(
            Modifier.fillMaxWidth().imePadding().navigationBarsPadding().padding(horizontal = 20.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            PhoneText("跳转到第几页", style = PhoneTypography.sheetTitle)
            SheetField(
                typed,
                { typed = it.filter(Char::isDigit).take(COMIC_PAGE_DIGITS) },
                "1 - $total，当前第 $current 页",
                keyboard = KeyboardType.Number,
                modifier = Modifier.focusRequester(focus),
                onDone = ::submit,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PhoneSecondaryButton(label = "取消", onClick = { sheet.dismiss() }, modifier = Modifier.weight(1f))
                PhonePrimaryButton(label = "跳转", onClick = ::submit, modifier = Modifier.weight(1f))
            }
        }
        LaunchedEffect(Unit) { focus.requestFocus() }
    }
}

@Composable
private fun PhoneComicTocSheet(vm: AppViewModel, state: ComicReaderState) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val ch = state.chapter.valueOrNull
    var reversed by remember { mutableStateOf(false) }
    val activeRoute = state.activeRoute
    val rawEpisodes = activeRoute?.episodes.orEmpty()
    val shown = remember(rawEpisodes, reversed) { if (reversed) rawEpisodes.asReversed() else rawEpisodes }

    PhoneBottomSheet(
        onDismiss = { vm.setComicTocVisible(false) },
        detent = 0.72f,
    ) {
        Column(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
            Row(
                Modifier.fillMaxWidth().padding(bottom = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(Modifier.weight(1f)) {
                    PhoneText("章节目录", style = PhoneTypography.sheetTitle, color = tokens.textPrimary)
                    PhoneText(
                        "${state.book.title} · 共 ${rawEpisodes.size} 话",
                        style = PhoneTypography.meta,
                        color = tokens.textSecondary,
                        maxLines = 1,
                    )
                }
                PhoneChip(
                    label = if (reversed) "倒序" else "正序",
                    selected = reversed,
                    onClick = { reversed = !reversed },
                )
            }

            if (state.routes.size > 1) {
                LazyRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    contentPadding = PaddingValues(bottom = 10.dp),
                ) {
                    itemsIndexed(state.routes, key = { i, r -> "${r.id}:$i" }) { _, route ->
                        val selected = route.id == activeRoute?.id
                        PhoneChip(
                            label = "${route.name.ifBlank { route.id }} (${route.episodes.size})",
                            selected = selected,
                            onClick = { vm.selectComicTocRoute(route.id) },
                        )
                    }
                }
            }

            PhoneHairlineDivider(Modifier.fillMaxWidth())

            when {
                state.tocLoading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    PhoneText("正在加载目录…", style = PhoneTypography.caption, color = tokens.textSecondary)
                }
                shown.isEmpty() -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    PhoneText("暂无章节目录", style = PhoneTypography.caption, color = tokens.textSecondary)
                }
                else -> LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(vertical = 8.dp),
                ) {
                    itemsIndexed(shown, key = { i, ep -> "${ep.id}:${ep.index}:$i" }) { _, ep ->
                        val current = ch != null && (ep.id == ch.chapterId || (ep.id.isEmpty() && ep.index == ch.index))
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(if (current) accent.copy(alpha = 0.14f) else Color.Transparent)
                                .clickable(role = Role.Button) { vm.openComicChapterById(ep.id) }
                                .padding(horizontal = 12.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            PhoneText(
                                text = "${ep.index + 1}",
                                style = PhoneTypography.tabularMeta(),
                                color = if (current) accent else tokens.textTertiary,
                                modifier = Modifier.width(34.dp),
                            )
                            PhoneText(
                                text = ep.title.ifBlank { "第 ${ep.index + 1} 话" },
                                style = PhoneTypography.label.copy(fontWeight = if (current) FontWeight.SemiBold else FontWeight.Normal),
                                color = if (current) accent else tokens.textPrimary,
                                maxLines = 1,
                                modifier = Modifier.weight(1f),
                            )
                            if (current) {
                                PhoneText("当前", style = PhoneTypography.meta, color = accent)
                            }
                        }
                        PhoneHairlineDivider(Modifier.padding(start = 46.dp))
                    }
                }
            }
        }
    }
}

// ------------------------------------------------------------------ Android TV Comic Reader

@Composable
private fun TvComicReader(vm: AppViewModel, state: ComicReaderState) {
    val readerFocus = remember { FocusRequester() }
    val scope = rememberCoroutineScope()
    val overlayOpen = state.hudVisible || state.tocVisible
    val ch = state.chapter.valueOrNull
    val webtoonListState = remember(state.gen, ch == null, state.readingMode) { LazyListState(state.currentPageIndex) }
    val density = LocalDensity.current
    var viewportPx by remember { mutableFloatStateOf(720f) }

    LaunchedEffect(overlayOpen, state.gen) {
        if (!overlayOpen) {
            withFrameNanos { }
            runCatching { readerFocus.requestFocus() }
        }
    }

    LaunchedEffect(webtoonListState) {
        if (ch == null || state.readingMode != ComicReadingMode.WEBTOON || ch.pages.isEmpty()) return@LaunchedEffect
        launch { vm.comicPageJumps.collect { webtoonListState.scrollToItem(it) } }
        snapshotFlow { webtoonListState.comicPage(0, ch.pages.size) }.distinctUntilChanged().collect { page ->
            vm.onComicPageChanged(page, comicFraction(page, ch.pages.size))
        }
    }

    fun applyOutcome(outcome: ComicNavOutcome) {
        when (outcome) {
            is ComicNavOutcome.GoToPage -> {
                val total = ch?.pages?.size ?: 0
                vm.onComicPageChanged(outcome.index, comicFraction(outcome.index, total))
                if (state.readingMode == ComicReadingMode.WEBTOON) {
                    scope.launch { webtoonListState.animateScrollToItem(outcome.index) }
                }
            }
            is ComicNavOutcome.SwitchChapter -> vm.turnComicChapter(outcome.delta, atEnd = outcome.atEnd)
            ComicNavOutcome.None -> Unit
        }
    }

    BoxWithConstraints(
        Modifier
            .fillMaxSize()
            .onSizeChanged { viewportPx = it.height.toFloat().coerceAtLeast(1f) }
            .focusRequester(readerFocus)
            .focusable()
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                if (overlayOpen) return@onPreviewKeyEvent false
                val total = ch?.pages?.size ?: 0
                when (e.key) {
                    Key.Back, Key.Escape -> {
                        vm.closeComicReader()
                        true
                    }
                    Key.DirectionCenter, Key.Enter, Key.Menu -> {
                        if (state.chapter is Load.Failed) {
                            vm.retryComicChapter()
                        } else {
                            vm.setComicHudVisible(true)
                        }
                        true
                    }
                    Key.DirectionLeft -> {
                        if (ch != null) applyOutcome(comicStepPage(state.currentPageIndex, total, -1, state.readingMode))
                        true
                    }
                    Key.DirectionRight -> {
                        if (ch != null) applyOutcome(comicStepPage(state.currentPageIndex, total, +1, state.readingMode))
                        true
                    }
                    Key.DirectionUp -> {
                        if (ch != null) {
                            if (state.readingMode == ComicReadingMode.WEBTOON) {
                                if (!webtoonListState.canScrollBackward) {
                                    vm.turnComicChapter(-1, atEnd = true)
                                } else {
                                    scope.launch { webtoonListState.scrollBy(-viewportPx * 0.65f) }
                                }
                            } else {
                                applyOutcome(comicLogicalStep(state.currentPageIndex, total, -1))
                            }
                        }
                        true
                    }
                    Key.DirectionDown -> {
                        if (ch != null) {
                            if (state.readingMode == ComicReadingMode.WEBTOON) {
                                if (!webtoonListState.canScrollForward) {
                                    vm.turnComicChapter(+1, atEnd = false)
                                } else {
                                    scope.launch { webtoonListState.scrollBy(viewportPx * 0.65f) }
                                }
                            } else {
                                applyOutcome(comicLogicalStep(state.currentPageIndex, total, +1))
                            }
                        }
                        true
                    }
                    else -> false
                }
            },
    ) {
        val screenW = with(density) { maxWidth.roundToPx().coerceAtLeast(1) }
        val screenH = with(density) { maxHeight.roundToPx().coerceAtLeast(1) }
        val context = LocalContext.current
        val imageLoader = LocalImageLoader.current ?: coil3.SingletonImageLoader.get(context)

        when (val load = state.chapter) {
            Load.Loading -> TvComicCenterMessage("正在打开「${state.book.title}」…")
            is Load.Failed -> TvComicCenterMessage("加载失败：${load.error.message}\n按确定键重试，返回键退出")
            is Load.Ready -> {
                val chapter = load.value
                if (chapter.pages.isEmpty()) {
                    TvComicCenterMessage("本话暂无可显示的图片\n按菜单键切换章节，返回键退出")
                } else if (state.readingMode == ComicReadingMode.WEBTOON) {
                    // Bounded-resolution webtoon scroll on TV to stay within 1-2GB TV box RAM limits.
                    val cappedWidthPx = minOf(screenW, 1280)
                    val cappedHeightPx = minOf((screenH * 1.5f).toInt(), 1920)
                    LazyColumn(
                        state = webtoonListState,
                        modifier = Modifier.fillMaxSize().padding(horizontal = 120.dp),
                        verticalArrangement = Arrangement.spacedBy(0.dp),
                    ) {
                        itemsIndexed(chapter.pages, key = { i, p -> "${chapter.chapterId}:${p.index}:$i" }) { _, page ->
                            val ratio = if (page.width > 0 && page.height > 0) {
                                (page.width.toFloat() / page.height.toFloat()).coerceIn(0.15f, 4f)
                            } else null
                            val req = remember(page.url, cappedWidthPx, cappedHeightPx) {
                                ImageRequest.Builder(context)
                                    .data(page.url)
                                    .size(cappedWidthPx, cappedHeightPx)
                                    .crossfade(false)
                                    .build()
                            }
                            Box(
                                Modifier
                                    .fillMaxWidth()
                                    .then(if (ratio != null) Modifier.aspectRatio(ratio) else Modifier.heightIn(min = 320.dp)),
                                contentAlignment = Alignment.Center,
                            ) {
                                AsyncImage(
                                    model = req,
                                    imageLoader = imageLoader,
                                    contentDescription = "第 ${page.index + 1} 页",
                                    contentScale = ContentScale.FillWidth,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        }
                    }
                } else {
                    // Low-memory single-page mode (default on TV): keeps only the active page bitmap decoded.
                    val idx = state.currentPageIndex.coerceIn(0, chapter.pages.lastIndex)
                    val page = chapter.pages[idx]
                    val req = remember(page.url, screenW, screenH) {
                        ImageRequest.Builder(context)
                            .data(page.url)
                            .size(screenW, screenH)
                            .memoryCachePolicy(CachePolicy.ENABLED)
                            .crossfade(false)
                            .build()
                    }
                    AsyncImage(
                        model = req,
                        imageLoader = imageLoader,
                        contentDescription = "第 ${idx + 1} 页",
                        contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxSize(),
                    )
                }

                // Subtle bottom TV status bar
                Row(
                    Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .background(Color(0x99000000))
                        .padding(horizontal = 32.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    val title = chapter.bookTitle.ifBlank { state.book.title }
                    Text(
                        text = "$title · ${chapter.title}",
                        style = MaterialTheme.typography.labelMedium,
                        color = Color(0xE6FFFFFF),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Spacer(Modifier.width(16.dp))
                    val pageText = if (chapter.pages.isNotEmpty()) {
                        "${state.currentPageIndex.coerceIn(0, chapter.pages.lastIndex) + 1} / ${chapter.pages.size}"
                    } else "0 / 0"
                    Text(
                        text = "$pageText · ${state.readingMode.label} · 方向键翻页 · 确定/菜单打开选项",
                        style = MaterialTheme.typography.labelSmall,
                        color = Color(0xB8FFFFFF),
                    )
                }
            }
        }
    }
}

@Composable
private fun TvComicCenterMessage(text: String) {
    Box(Modifier.fillMaxSize().padding(48.dp), contentAlignment = Alignment.Center) {
        Text(
            text = text,
            style = MaterialTheme.typography.titleMedium,
            color = Color(0xE6FFFFFF),
            textAlign = TextAlign.Center,
        )
    }
}

@Composable
private fun TvComicHudOverlay(vm: AppViewModel, state: ComicReaderState) {
    val firstFocus = remember { FocusRequester() }
    val ch = state.chapter.valueOrNull
    val dimPct = ((state.nightDimmer / COMIC_MAX_NIGHT_DIMMER) * 100f).roundToInt()
    val total = ch?.pages?.size ?: 0

    OverlayFrame(Color(0xB8000000), onClose = { vm.setComicHudVisible(false) }) {
        Column(
            Modifier
                .widthIn(max = 680.dp)
                .fillMaxWidth()
                .background(TvColors.surface, RoundedCornerShape(20.dp))
                .border(1.dp, TvColors.border, RoundedCornerShape(20.dp))
                .padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(
                    text = ch?.bookTitle?.ifBlank { state.book.title } ?: state.book.title,
                    style = MaterialTheme.typography.headlineSmall,
                    color = TvColors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val pageInfo = if (total > 0) "第 ${state.currentPageIndex.coerceIn(0, total - 1) + 1} / $total 页" else ""
                Text(
                    text = listOfNotNull(ch?.title?.takeIf { it.isNotBlank() }, pageInfo.takeIf { it.isNotEmpty() }).joinToString(" · "),
                    style = MaterialTheme.typography.bodyMedium,
                    color = TvColors.textDim,
                )
            }

            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("阅读模式", style = MaterialTheme.typography.labelLarge, color = TvColors.textDim, modifier = Modifier.width(72.dp))
                ComicReadingMode.entries.forEachIndexed { i, mode ->
                    PillButton(
                        text = mode.label,
                        onClick = { vm.setComicReadingMode(mode) },
                        modifier = if (i == 0) Modifier.focusRequester(firstFocus) else Modifier,
                        selected = state.readingMode == mode,
                    )
                }
            }

            if (total > 1) TvComicJumpRows(total) { page ->
                vm.setComicHudVisible(false)
                vm.jumpComicPage(page)
            }

            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("章节", style = MaterialTheme.typography.labelLarge, color = TvColors.textDim, modifier = Modifier.width(72.dp))
                PillButton("上一话", { vm.setComicHudVisible(false); vm.turnComicChapter(-1, atEnd = false) })
                PillButton("目录", { vm.setComicHudVisible(false); vm.setComicTocVisible(true) })
                PillButton("下一话", { vm.setComicHudVisible(false); vm.turnComicChapter(+1, atEnd = false) })
            }

            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("夜间调暗", style = MaterialTheme.typography.labelLarge, color = TvColors.textDim, modifier = Modifier.width(72.dp))
                PillButton("调亮", { vm.setComicNightDimmer((state.nightDimmer - 0.15f).coerceAtLeast(0f)) })
                Text("$dimPct%", style = MaterialTheme.typography.titleSmall, color = TvColors.text, modifier = Modifier.width(52.dp), textAlign = TextAlign.Center)
                PillButton("调暗", { vm.setComicNightDimmer((state.nightDimmer + 0.15f).coerceAtMost(COMIC_MAX_NIGHT_DIMMER)) })
            }

            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                PillButton("继续阅读", { vm.setComicHudVisible(false) }, selected = true)
                PillButton("退出阅读", vm::closeComicReader)
            }
        }
    }

    LaunchedEffect(Unit) {
        repeat(3) {
            withFrameNanos { }
            if (runCatching { firstFocus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
        }
    }
}

/** 页码: the digits of a page to go to, on screen for a remote without number keys, then 跳转. */
@Composable
private fun TvComicJumpRows(total: Int, onJump: (Int) -> Unit) {
    var open by remember { mutableStateOf(false) }
    var typed by remember { mutableStateOf("") }
    val firstDigit = remember { FocusRequester() }
    fun type(digit: String) { typed = (typed + digit).take(COMIC_PAGE_DIGITS) }
    fun submit() { comicTypedPage(typed, total)?.let(onJump) }
    Column(
        Modifier.onPreviewKeyEvent { e ->
            val digit = e.nativeKeyEvent.keyCode - android.view.KeyEvent.KEYCODE_0
            if (!open || e.type != KeyEventType.KeyDown || digit !in 0..9) return@onPreviewKeyEvent false
            type("$digit")
            true
        },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("页码", style = MaterialTheme.typography.labelLarge, color = TvColors.textDim, modifier = Modifier.width(72.dp))
            if (!open) {
                PillButton("跳转到指定页", { open = true })
            } else {
                Text("${typed.ifEmpty { "—" }} / $total", style = MaterialTheme.typography.titleSmall, color = TvColors.text, modifier = Modifier.width(120.dp))
                PillButton("跳转", ::submit, selected = true)
                PillButton("删除", { typed = typed.dropLast(1) })
            }
        }
        if (open) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                "1234567890".forEachIndexed { i, digit ->
                    PillButton("$digit", { type("$digit") }, if (i == 0) Modifier.focusRequester(firstDigit) else Modifier)
                }
            }
            LaunchedEffect(Unit) { firstDigit.requestFocus() }
        }
    }
}

@Composable
private fun TvComicTocOverlay(vm: AppViewModel, state: ComicReaderState) {
    val firstFocus = remember { FocusRequester() }
    val ch = state.chapter.valueOrNull
    var reversed by remember { mutableStateOf(false) }
    val activeRoute = state.activeRoute
    val rawEpisodes = activeRoute?.episodes.orEmpty()
    val shown = remember(rawEpisodes, reversed) { if (reversed) rawEpisodes.asReversed() else rawEpisodes }

    OverlayFrame(Color(0xC8000000), onClose = { vm.setComicTocVisible(false) }) {
        Column(
            Modifier
                .fillMaxSize(0.86f)
                .background(TvColors.ground, RoundedCornerShape(20.dp))
                .border(1.dp, TvColors.border, RoundedCornerShape(20.dp))
                .padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "目录 · ${state.book.title} (${rawEpisodes.size} 话)",
                    style = MaterialTheme.typography.headlineSmall,
                    color = TvColors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PillButton(if (reversed) "倒序" else "正序", { reversed = !reversed }, Modifier.focusRequester(firstFocus), selected = reversed)
                    PillButton("关闭", { vm.setComicTocVisible(false) })
                }
            }

            if (state.routes.size > 1) {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    itemsIndexed(state.routes, key = { i, r -> "${r.id}:$i" }) { _, route ->
                        PillButton(
                            text = "${route.name.ifBlank { route.id }} (${route.episodes.size})",
                            onClick = { vm.selectComicTocRoute(route.id) },
                            selected = route.id == activeRoute?.id,
                        )
                    }
                }
            }

            when {
                state.tocLoading -> Text("正在加载章节目录…", color = TvColors.textDim)
                shown.isEmpty() -> Text("暂无章节目录", color = TvColors.textDim)
                else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.weight(1f)) {
                    itemsIndexed(shown, key = { i, ep -> "${ep.id}:${ep.index}:$i" }) { _, ep ->
                        val current = ch != null && (ep.id == ch.chapterId || (ep.id.isEmpty() && ep.index == ch.index))
                        TvSurface(
                            onClick = { vm.openComicChapterById(ep.id) },
                            modifier = Modifier.fillMaxWidth(),
                            focusScale = 1f,
                            container = if (current) LocalAccent.current.copy(alpha = 0.22f) else TvColors.surface,
                        ) {
                            Row(
                                Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = "${ep.index + 1}. ${ep.title.ifBlank { "第 ${ep.index + 1} 话" }}",
                                    style = MaterialTheme.typography.titleSmall,
                                    color = TvColors.text,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (current) {
                                    Text("当前阅读", style = MaterialTheme.typography.labelMedium, color = LocalAccent.current)
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    LaunchedEffect(Unit) {
        repeat(3) {
            withFrameNanos { }
            if (runCatching { firstFocus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
        }
    }
}

@Composable
private fun ComicStatusScreen(
    title: String,
    subtitle: String?,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
    onBack: () -> Unit,
) {
    Box(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding()) {
        PhoneIconButton(
            icon = PhoneIcons.ArrowLeft,
            contentDescription = "返回",
            onClick = onBack,
            tint = Color.White,
            containerColor = Color(0x26FFFFFF),
            borderColor = Color(0x33FFFFFF),
            modifier = Modifier.align(Alignment.TopStart).padding(16.dp),
        )
        Column(
            Modifier.align(Alignment.Center).padding(horizontal = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            PhoneText(title, style = PhoneTypography.sectionTitle, color = Color.White, textAlign = TextAlign.Center)
            if (!subtitle.isNullOrBlank()) {
                PhoneText(subtitle, style = PhoneTypography.caption, color = Color(0xB8FFFFFF), textAlign = TextAlign.Center)
            }
            if (actionLabel != null && onAction != null) {
                PhonePrimaryButton(label = actionLabel, onClick = onAction)
            }
        }
    }
}
