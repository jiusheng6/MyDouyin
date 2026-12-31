package dev.margbug.mydouyin.tv.ui

import android.content.SharedPreferences
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadProgress
import dev.margbug.mydouyin.tv.player.READER_AUDIO_DEFAULT_TONE_ID
import dev.margbug.mydouyin.tv.player.READER_AUDIO_SPEEDS
import dev.margbug.mydouyin.tv.player.normalizeReaderAudioSpeed
import dev.margbug.mydouyin.tv.remote.UiIntent
import kotlin.math.abs
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Reading position anchor within a chapter: paragraph index + character offset in normalized paragraph text. */
data class ReaderAnchor(val paragraphIndex: Int = 0, val charOffset: Int = 0)

/** The book open in the reader; [top] is the paragraph to resume at once [chapter] shows ([READER_AT_END]: its last page). */
data class ReaderUi(
    val book: MediaCard,
    val chapter: Load<ReadChapter>,
    val top: Int = 0,
    val topCharOffset: Int = 0,
    val gen: Int = 0,
)

/** In-reader chapter TOC state, preserving manual scroll offset and sort order within the same book session. */
data class ReaderTocUi(
    val bookId: String,
    val load: Load<List<Episode>> = Load.Loading,
    val reversed: Boolean = false,
    val firstVisibleIndex: Int = 0,
    val firstVisibleOffset: Int = 0,
    val hasManualScroll: Boolean = false,
)

const val READER_AT_END = -1
const val READER_FONT_MIN = 20
const val READER_FONT_MAX = 44
const val READER_FONT_DEFAULT = 28
const val READER_TOUCH_FONT_MIN = 14
const val READER_TOUCH_FONT_MAX = 36
const val READER_TOUCH_FONT_DEFAULT = 18

internal const val READER_PREF_PAPER_THEME = "paperTheme"

internal fun loadReaderPaperTheme(prefs: SharedPreferences): dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme? =
    dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme.fromId(prefs.getString(READER_PREF_PAPER_THEME, null))

internal fun saveReaderPaperTheme(
    prefs: SharedPreferences,
    theme: dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme,
): dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme {
    prefs.edit().putString(READER_PREF_PAPER_THEME, theme.id).apply()
    return theme
}

internal const val READER_PREF_FONT_SP = "fontSp"
internal const val READER_PREF_WIDTH_PRESET = "widthPreset"
internal const val READER_PREF_MODE = "readerMode"
internal const val READER_PREF_LINE_HEIGHT = "lineHeight"
internal const val READER_PREF_PAGE_TRANSITION = "pageTransition"
internal const val READER_PREF_ANTI_MISTOUCH = "antiMistouch"
internal const val READER_PREF_AUTO_SCROLL = "autoScrollSpeed"
internal const val READER_PREF_AUDIO_TONE_ID = "audioToneId"
internal const val READER_PREF_AUDIO_SPEED = "audioSpeed"
internal const val READER_PREF_AUDIO_STREAM_TTS = "audioStreamTts"
internal const val READER_PREF_ANCHOR_PREFIX = "anchor_"

enum class ReaderMode(val id: String, val label: String) {
    PAGED("paged", "分页"),
    SCROLL("scroll", "滚动");

    companion object {
        val DEFAULT = PAGED
        fun fromId(id: String?): ReaderMode = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

enum class ReaderPageTransition(val id: String, val label: String) {
    NONE("none", "无"),
    SLIDE("slide", "平移");

    companion object {
        val DEFAULT = SLIDE
        fun fromId(id: String?): ReaderPageTransition = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

enum class ReaderLineHeight(val id: String, val label: String, val multiplier: Float) {
    COMPACT("1.4", "1.4×", 1.4f),
    COMFY("1.6", "1.6×", 1.6f),
    STANDARD("1.8", "1.8×", 1.8f),
    LOOSE("2.0", "2.0×", 2.0f);

    companion object {
        val DEFAULT = STANDARD
        fun fromId(id: String?): ReaderLineHeight = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

enum class ReaderAutoScrollSpeed(val id: String, val label: String, val dpPerSec: Float) {
    OFF("off", "关闭", 0f),
    SLOW("slow", "慢", 32f),
    MEDIUM("medium", "中", 58f),
    FAST("fast", "快", 96f);

    companion object {
        val DEFAULT = OFF
        fun fromId(id: String?): ReaderAutoScrollSpeed = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

data class ReaderFontBounds(val minSp: Int, val maxSp: Int, val defaultSp: Int) {
    fun load(savedSp: Int?): Int = (savedSp ?: defaultSp).coerceIn(minSp, maxSp)
    fun step(currentSp: Int, delta: Int): Int = (currentSp + delta).coerceIn(minSp, maxSp)
}

fun readerFontBounds(isTv: Boolean): ReaderFontBounds =
    if (isTv) ReaderFontBounds(READER_FONT_MIN, READER_FONT_MAX, READER_FONT_DEFAULT)
    else ReaderFontBounds(READER_TOUCH_FONT_MIN, READER_TOUCH_FONT_MAX, READER_TOUCH_FONT_DEFAULT)

/** Single-side horizontal margin presets for the reader on phones/tablets and 10-foot TVs. */
enum class ReaderWidth(
    val id: String,
    val label: String,
    private val touchListPaddingDp: Int,
    private val tvListPaddingDp: Int,
) {
    WIDE("wide", "宽", touchListPaddingDp = 0, tvListPaddingDp = 8),
    MEDIUM("medium", "适中", touchListPaddingDp = 8, tvListPaddingDp = 72),
    NARROW("narrow", "窄", touchListPaddingDp = 28, tvListPaddingDp = 144);

    fun outerHorizontalPaddingDp(isTv: Boolean): Int = if (isTv) 48 else 16

    fun listHorizontalPaddingDp(isTv: Boolean): Int = if (isTv) tvListPaddingDp else touchListPaddingDp

    fun totalHorizontalPaddingDp(isTv: Boolean): Int = outerHorizontalPaddingDp(isTv) + listHorizontalPaddingDp(isTv)

    companion object {
        val DEFAULT = MEDIUM

        fun fromId(id: String?): ReaderWidth = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

internal fun loadReaderFontSp(prefs: SharedPreferences, isTv: Boolean): Int {
    val bounds = readerFontBounds(isTv)
    val saved = if (prefs.contains(READER_PREF_FONT_SP)) prefs.getInt(READER_PREF_FONT_SP, bounds.defaultSp) else null
    return bounds.load(saved)
}

internal fun saveReaderFontSp(prefs: SharedPreferences, currentSp: Int, delta: Int, isTv: Boolean): Int {
    val next = readerFontBounds(isTv).step(currentSp, delta)
    prefs.edit().putInt(READER_PREF_FONT_SP, next).apply()
    return next
}

internal fun loadReaderWidth(prefs: SharedPreferences): ReaderWidth =
    ReaderWidth.fromId(prefs.getString(READER_PREF_WIDTH_PRESET, null))

internal fun saveReaderWidth(prefs: SharedPreferences, width: ReaderWidth): ReaderWidth {
    prefs.edit().putString(READER_PREF_WIDTH_PRESET, width.id).apply()
    return width
}

internal fun loadReaderMode(prefs: SharedPreferences): ReaderMode =
    ReaderMode.fromId(prefs.getString(READER_PREF_MODE, null))

internal fun saveReaderMode(prefs: SharedPreferences, mode: ReaderMode): ReaderMode {
    prefs.edit().putString(READER_PREF_MODE, mode.id).apply()
    return mode
}

internal fun loadReaderLineHeight(prefs: SharedPreferences): ReaderLineHeight =
    ReaderLineHeight.fromId(prefs.getString(READER_PREF_LINE_HEIGHT, null))

internal fun saveReaderLineHeight(prefs: SharedPreferences, lineHeight: ReaderLineHeight): ReaderLineHeight {
    prefs.edit().putString(READER_PREF_LINE_HEIGHT, lineHeight.id).apply()
    return lineHeight
}

internal fun loadReaderPageTransition(prefs: SharedPreferences): ReaderPageTransition =
    ReaderPageTransition.fromId(prefs.getString(READER_PREF_PAGE_TRANSITION, null))

internal fun saveReaderPageTransition(prefs: SharedPreferences, transition: ReaderPageTransition): ReaderPageTransition {
    prefs.edit().putString(READER_PREF_PAGE_TRANSITION, transition.id).apply()
    return transition
}

internal fun loadReaderAntiMistouch(prefs: SharedPreferences): Boolean =
    prefs.getBoolean(READER_PREF_ANTI_MISTOUCH, true)

internal fun saveReaderAntiMistouch(prefs: SharedPreferences, enabled: Boolean): Boolean {
    prefs.edit().putBoolean(READER_PREF_ANTI_MISTOUCH, enabled).apply()
    return enabled
}

internal fun loadReaderAutoScrollSpeed(prefs: SharedPreferences): ReaderAutoScrollSpeed =
    ReaderAutoScrollSpeed.fromId(prefs.getString(READER_PREF_AUTO_SCROLL, null))

internal fun saveReaderAutoScrollSpeed(prefs: SharedPreferences, speed: ReaderAutoScrollSpeed): ReaderAutoScrollSpeed {
    prefs.edit().putString(READER_PREF_AUTO_SCROLL, speed.id).apply()
    return speed
}

internal fun loadReaderAudioToneId(prefs: SharedPreferences): Long =
    prefs.getLong(READER_PREF_AUDIO_TONE_ID, READER_AUDIO_DEFAULT_TONE_ID)
        .takeIf { it > 0L } ?: READER_AUDIO_DEFAULT_TONE_ID

internal fun saveReaderAudioToneId(prefs: SharedPreferences, toneId: Long): Long {
    val safe = if (toneId > 0L) toneId else READER_AUDIO_DEFAULT_TONE_ID
    prefs.edit().putLong(READER_PREF_AUDIO_TONE_ID, safe).apply()
    return safe
}

internal fun loadReaderAudioSpeed(prefs: SharedPreferences): Float =
    normalizeReaderAudioSpeed(prefs.getFloat(READER_PREF_AUDIO_SPEED, 1.0f))

internal fun saveReaderAudioSpeed(prefs: SharedPreferences, speed: Float): Float {
    val safe = normalizeReaderAudioSpeed(speed)
    prefs.edit().putFloat(READER_PREF_AUDIO_SPEED, safe).apply()
    return safe
}

internal fun loadReaderAudioStreamTts(prefs: SharedPreferences): Boolean =
    prefs.getBoolean(READER_PREF_AUDIO_STREAM_TTS, false)

internal fun saveReaderAudioStreamTts(prefs: SharedPreferences, enabled: Boolean): Boolean {
    prefs.edit().putBoolean(READER_PREF_AUDIO_STREAM_TTS, enabled).apply()
    return enabled
}

internal fun saveReaderAnchor(prefs: SharedPreferences, bookId: String, itemId: String, anchor: ReaderAnchor) {
    if (bookId.isEmpty() || itemId.isEmpty()) return
    prefs.edit()
        .putString("$READER_PREF_ANCHOR_PREFIX$bookId", "$itemId|${anchor.paragraphIndex.coerceAtLeast(0)}|${anchor.charOffset.coerceAtLeast(0)}")
        .apply()
}

internal fun loadReaderCharOffset(prefs: SharedPreferences, bookId: String, itemId: String, paragraphIndex: Int): Int {
    if (bookId.isEmpty() || itemId.isEmpty()) return 0
    val raw = prefs.getString("$READER_PREF_ANCHOR_PREFIX$bookId", null) ?: return 0
    val parts = raw.split('|')
    if (parts.size != 3) return 0
    val savedItemId = parts[0]
    val savedParagraph = parts[1].toIntOrNull() ?: return 0
    val savedChar = parts[2].toIntOrNull() ?: return 0
    return if (savedItemId == itemId && savedParagraph == paragraphIndex) savedChar.coerceAtLeast(0) else 0
}

/** The chapter of [bookId] last read on this device, "" for none: a plugin keeps its place to itself, so its detail names none. */
internal fun AppViewModel.lastReadChapter(bookId: String): String =
    readerPrefs.getString("$READER_PREF_ANCHOR_PREFIX$bookId", null).orEmpty().substringBefore('|')

internal fun AppViewModel.openReaderImpl(book: MediaCard, itemId: String) {
    if (unlockFirst(book.source) { openReader(book, itemId) }) return
    continueReaderAudioAfterLoad = false
    readerUpdateCheckJob?.cancel()
    readerAudio.stop()
    if (readerToc?.bookId != book.id) readerToc = null
    intent(UiIntent.OpenReader)
    loadChapter(book, itemId, atEnd = false, refresh = book.source == Mode.FANQIE)
}

internal fun AppViewModel.loadChapter(book: MediaCard, itemId: String, atEnd: Boolean, audioPrivacy: PlaybackPrivacy? = null, refresh: Boolean = false) {
    val c = client ?: return
    val previous = reader
    readerUpdateCheckJob?.cancel()
    val gen = (reader?.gen ?: 0) + 1
    val ready = if (refresh) null else readerNext?.takeIf { itemId.isNotEmpty() && it.itemId == itemId }
    readerNext = null
    if (ready != null && audioPrivacy == null) return showChapter(book, ready, atEnd, gen)
    val pending = ReaderUi(book, Load.Loading, gen = gen)
    reader = pending
    viewModelScope.launch {
        val r = runCatching { ready ?: c.readChapter(book.id, itemId, book.source, refresh = refresh) }
        val allowed = audioPrivacy == null || awaitPlaybackSettings(audioPrivacy)
        if (reader !== pending) return@launch
        // showChapter saves the new position as well as starting the next audio track.
        if (!allowed) {
            continueReaderAudioAfterLoad = false
            reader = previous?.copy(gen = gen)
            return@launch
        }
        r.fold(
            { showChapter(book, it, atEnd, gen) },
            {
                continueReaderAudioAfterLoad = false
                reader = ReaderUi(book, Load.Failed(errorOf(it)), gen = gen)
            },
        )
    }
}

internal fun AppViewModel.showChapter(book: MediaCard, ch: ReadChapter, atEnd: Boolean, gen: Int) {
    val startParagraph = if (atEnd) ch.paragraphs.lastIndex.coerceAtLeast(0) else ch.paragraph
    val startChar = if (atEnd) 0 else loadReaderCharOffset(readerPrefs, book.id, ch.itemId, startParagraph)
    readerAnchor = ReaderAnchor(startParagraph, startChar)
    reader = ReaderUi(
        book = book,
        chapter = Load.Ready(ch),
        top = if (atEnd) READER_AT_END else startParagraph,
        topCharOffset = startChar,
        gen = gen,
    )
    saveReading()
    if (!book.isLocalBook) readerAudio.loadTones(book.id)
    if (continueReaderAudioAfterLoad) {
        continueReaderAudioAfterLoad = false
        if (!ch.locked && ch.paragraphs.isNotEmpty()) {
            startReaderAudioFor(ch, startParagraph = 0)
        } else if (ch.locked) {
            showToast(ch.notice.ifBlank { "该章节需要登录后解锁" })
        }
    }
    if (ch.nextId.isEmpty()) return
    val c = client ?: return
    viewModelScope.launch {
        val next = runCatching { c.readChapter(book.id, ch.nextId, book.source) }.getOrNull()
        if (reader?.gen == gen) readerNext = next
    }
}

/** A page turn from the remote or a tap; a chapter that failed to load loads again. */
fun AppViewModel.turnPage(delta: Int) {
    val r = reader ?: return
    when (r.chapter) {
        is Load.Ready -> _readerPages.tryEmit(delta)
        is Load.Failed -> loadChapter(r.book, "", atEnd = false)
        Load.Loading -> Unit
    }
}

internal fun AppViewModel.turnChapterImpl(delta: Int, atEnd: Boolean) {
    turnChapterInternal(delta, atEnd, stopAudio = true)
}

internal fun AppViewModel.turnChapterInternal(delta: Int, atEnd: Boolean, stopAudio: Boolean, audioPrivacy: PlaybackPrivacy? = null) {
    val r = reader ?: return
    val ch = r.chapter.valueOrNull ?: return
    val id = if (delta > 0) ch.nextId else ch.prevId
    if (id.isEmpty()) {
        if (delta > 0 && ch.bookStatus != "已完结" && r.book.source == Mode.FANQIE) {
            checkReaderUpdates(advanceToNext = true, stopAudio = stopAudio)
        } else {
            showToast(
                when {
                    delta <= 0 -> "已经是第一章了"
                    ch.bookStatus == "已完结" -> "已读完全书"
                    else -> "已经是最新章节了"
                },
            )
        }
        return
    }
    if (stopAudio) {
        continueReaderAudioAfterLoad = false
        readerAudio.stop()
    }
    loadChapter(r.book, id, atEnd, audioPrivacy)
}

/** Refreshes the open book's catalog from upstream to pick up newly published chapters (#1319). */
fun AppViewModel.checkReaderUpdates(advanceToNext: Boolean = false, stopAudio: Boolean = true) {
    val c = client ?: return
    val r = reader ?: return
    val ch = r.chapter.valueOrNull ?: return
    if (readerUpdateCheckJob?.isActive == true) return
    val gen = r.gen
    readerUpdateCheckJob = viewModelScope.launch {
        val result = runCatching { c.readChapter(r.book.id, ch.itemId, r.book.source, refresh = true) }
        val cur = reader ?: return@launch
        if (cur.gen != gen || cur.chapter.valueOrNull?.itemId != ch.itemId) return@launch
        result.fold(
            onSuccess = { fresh ->
                readerNext = null
                if (fresh.nextId.isNotEmpty()) {
                    if (readerToc?.bookId == r.book.id) readerToc = null
                    reader = cur.copy(chapter = Load.Ready(fresh))
                    if (advanceToNext) {
                        if (stopAudio) {
                            continueReaderAudioAfterLoad = false
                            readerAudio.stop()
                        }
                        showToast("发现新章节，正在加载下一章")
                        loadChapter(r.book, fresh.nextId, atEnd = false)
                    } else {
                        showToast("发现新章节，共 ${fresh.total} 章")
                    }
                } else {
                    if (fresh.bookStatus != ch.bookStatus || fresh.total != ch.total) {
                        reader = cur.copy(chapter = Load.Ready(fresh))
                    }
                    showToast(if (fresh.bookStatus == "已完结") "已读完全书" else "暂无更新，已是最新章节")
                }
            },
            onFailure = {
                showToast("检查更新失败：${errorOf(it).message}")
            },
        )
    }
}

/** Opens the in-reader vertical TOC drawer without closing the reader (#481). */
fun AppViewModel.openReaderToc() {
    val book = reader?.book ?: return
    intent(UiIntent.OpenReaderToc)
    val ch = reader?.chapter?.valueOrNull
    val needFresh = book.source == Mode.FANQIE && (ch == null || ch.nextId.isEmpty())
    val existing = readerToc
    if (!needFresh && existing != null && existing.bookId == book.id && existing.load is Load.Ready) {
        if (ch == null || existing.load.value.size >= ch.total) return
    }
    val cachedEpisodes = detail?.takeIf { it.card.id == book.id }
        ?.load?.valueOrNull
        ?.routes?.firstOrNull()?.episodes
    if (!needFresh && !cachedEpisodes.isNullOrEmpty() && (ch == null || cachedEpisodes.size >= ch.total)) {
        readerToc = ReaderTocUi(bookId = book.id, load = Load.Ready(cachedEpisodes))
        return
    }
    fetchReaderToc(book, refresh = book.source == Mode.FANQIE)
}

internal fun AppViewModel.reloadReaderTocImpl() {
    val book = reader?.book ?: return
    fetchReaderToc(book, refresh = book.source == Mode.FANQIE)
}

internal fun AppViewModel.fetchReaderToc(book: MediaCard, refresh: Boolean = false) {
    val c = client ?: return
    val prev = readerToc?.takeIf { it.bookId == book.id }
    readerToc = (prev ?: ReaderTocUi(bookId = book.id)).copy(load = Load.Loading)
    viewModelScope.launch {
        val r = runCatching { c.detail(book, refresh = refresh) }
        if (reader?.book?.id != book.id) return@launch
        val cur = readerToc?.takeIf { it.bookId == book.id } ?: ReaderTocUi(bookId = book.id)
        readerToc = r.fold(
            { det ->
                val eps = det.routes.firstOrNull()?.episodes.orEmpty()
                syncReaderChapterFromToc(book.id, eps, det.tags)
                cur.copy(load = Load.Ready(eps))
            },
            { cur.copy(load = Load.Failed(errorOf(it))) },
        )
    }
}

internal fun AppViewModel.syncReaderChapterFromToc(bookId: String, episodes: List<Episode>, tags: List<String>) {
    val r = reader?.takeIf { it.book.id == bookId } ?: return
    val ch = r.chapter.valueOrNull ?: return
    if (episodes.isEmpty()) return
    val idx = episodes.indexOfFirst { it.id == ch.itemId }
    if (idx < 0) return
    val nextId = episodes.getOrNull(idx + 1)?.id.orEmpty()
    val prevId = episodes.getOrNull(idx - 1)?.id.orEmpty()
    val status = when {
        "已完结" in tags -> "已完结"
        "连载中" in tags -> "连载中"
        else -> ch.bookStatus
    }
    if (nextId != ch.nextId || prevId != ch.prevId || episodes.size != ch.total || status != ch.bookStatus) {
        readerNext = null
        reader = r.copy(
            chapter = Load.Ready(
                ch.copy(
                    index = idx,
                    total = episodes.size,
                    prevId = prevId,
                    nextId = nextId,
                    bookStatus = status,
                ),
            ),
        )
    }
}

internal fun AppViewModel.toggleReaderTocOrderImpl() {
    val cur = readerToc ?: return
    readerToc = cur.copy(reversed = !cur.reversed, hasManualScroll = false, firstVisibleIndex = 0, firstVisibleOffset = 0)
}

internal fun AppViewModel.onReaderTocScrolledImpl(firstVisibleIndex: Int, firstVisibleOffset: Int) {
    val cur = readerToc ?: return
    if (cur.hasManualScroll && cur.firstVisibleIndex == firstVisibleIndex && cur.firstVisibleOffset == firstVisibleOffset) return
    readerToc = cur.copy(
        firstVisibleIndex = firstVisibleIndex.coerceAtLeast(0),
        firstVisibleOffset = firstVisibleOffset.coerceAtLeast(0),
        hasManualScroll = true,
    )
}

internal fun AppViewModel.resetReaderTocScrollImpl() {
    val cur = readerToc ?: return
    readerToc = cur.copy(hasManualScroll = false)
}

internal fun AppViewModel.openReaderChapterImpl(itemId: String) {
    val r = reader ?: return
    intent(UiIntent.CloseReaderToc)
    if (itemId.isEmpty() || itemId == r.chapter.valueOrNull?.itemId) return
    continueReaderAudioAfterLoad = false
    readerAudio.stop()
    loadChapter(r.book, itemId, atEnd = false)
}

/** 目录 in the reader's panel: opens the in-reader vertical TOC drawer. */
fun AppViewModel.readerContents() = openReaderToc()

/** The reader settled on [paragraph] + [charOffset]; saved once it rests 1.5 s. */
fun AppViewModel.onReaderAt(paragraph: Int, charOffset: Int = 0) {
    val next = ReaderAnchor(paragraph.coerceAtLeast(0), charOffset.coerceAtLeast(0))
    if (next == readerAnchor) return
    readerAnchor = next
    readerSaveJob?.cancel()
    readerSaveJob = viewModelScope.launch {
        delay(1_500)
        saveReading()
    }
}

internal fun AppViewModel.saveReading(): Job? {
    readerSaveJob?.cancel()
    val ch = reader?.chapter?.valueOrNull ?: return null
    val anchor = readerAnchor
    saveReaderAnchor(readerPrefs, ch.bookId, ch.itemId, anchor)
    val c = client ?: return null
    val p = ReadProgress(ch.bookId, ch.itemId, anchor.paragraphIndex)
    return viewModelScope.launch { runCatching { c.saveReadProgress(p, reader?.book?.source ?: dev.margbug.mydouyin.tv.core.Mode.FANQIE) } }
}

internal fun AppViewModel.toggleReaderAudioImpl() {
    if (readerAudio.active) {
        stopReaderAudio()
        return
    }
    val ch = reader?.chapter?.valueOrNull ?: return
    if (ch.locked) {
        showToast(ch.notice.ifBlank { "当前章节暂不可朗读" })
        return
    }
    if (ch.paragraphs.isEmpty()) {
        showToast("当前章节暂无可朗读正文")
        return
    }
    val startPara = readerAnchor.paragraphIndex.coerceIn(0, ch.paragraphs.lastIndex)
    startReaderAudioFor(ch, startPara)
}

fun AppViewModel.toggleReaderAudioPlayPause() {
    if (!readerAudio.active) {
        toggleReaderAudio()
    } else {
        readerAudio.togglePlayPause()
    }
}

fun AppViewModel.stopReaderAudio() {
    continueReaderAudioAfterLoad = false
    readerAudio.stop()
}

fun AppViewModel.stepReaderAudioParagraph(delta: Int) {
    readerAudio.stepParagraph(delta)
}

internal fun AppViewModel.cycleReaderAudioSpeedImpl() {
    val idx = READER_AUDIO_SPEEDS.indexOfFirst { abs(it - readerAudioSpeed) < 0.01f }
    val next = READER_AUDIO_SPEEDS[(idx + 1) % READER_AUDIO_SPEEDS.size]
    selectReaderAudioSpeed(next)
}

fun AppViewModel.selectReaderAudioSpeed(speed: Float) {
    readerAudioSpeed = saveReaderAudioSpeed(readerPrefs, speed)
    readerAudio.updateSpeed(readerAudioSpeed)
}

internal fun AppViewModel.selectReaderAudioToneImpl(toneId: Long) {
    val next = saveReaderAudioToneId(readerPrefs, toneId)
    val changed = next != readerAudioToneId || (readerAudio.active && next != readerAudio.toneId)
    readerAudioToneId = next
    readerAudio.updateToneId(next)
    if (readerAudio.active && changed) {
        val ch = reader?.chapter?.valueOrNull ?: return
        val startPara = (readerAudio.spokenParagraph ?: readerAnchor.paragraphIndex)
            .coerceIn(0, ch.paragraphs.lastIndex.coerceAtLeast(0))
        startReaderAudioFor(ch, startPara)
    }
}

internal fun AppViewModel.toggleReaderAudioStreamTtsImpl() {
    readerAudioStreamTts = saveReaderAudioStreamTts(readerPrefs, !readerAudioStreamTts)
    if (readerAudio.active) {
        val ch = reader?.chapter?.valueOrNull ?: return
        val startPara = (readerAudio.spokenParagraph ?: readerAnchor.paragraphIndex)
            .coerceIn(0, ch.paragraphs.lastIndex.coerceAtLeast(0))
        startReaderAudioFor(ch, startPara)
    }
}

internal fun AppViewModel.startReaderAudioFor(ch: ReadChapter, startParagraph: Int) {
    resolveJob?.cancel()
    playback.close()
    val bookId = ch.bookId.ifEmpty { reader?.book?.id.orEmpty() }
    if (bookId.isEmpty() || ch.itemId.isEmpty()) return
    readerAudio.start(
        bookId = bookId,
        itemId = ch.itemId,
        paragraphs = ch.paragraphs,
        startParagraph = startParagraph,
        toneId = readerAudioToneId,
        speed = readerAudioSpeed,
        preferStreamTts = readerAudioStreamTts,
    )
}

/** Leaving the reader: once the place is saved, the detail page and the shelves show it. */
internal fun AppViewModel.closeReader() {
    continueReaderAudioAfterLoad = false
    readerUpdateCheckJob?.cancel()
    readerAudio.stop()
    if (sleepTimerFromReader) {
        sleepTimerFromReader = false
        sleepTimer.clear()
    }
    val book = reader?.book
    val saved = saveReading()
    reader = null
    readerToc = null
    readerNext = null
    viewModelScope.launch {
        saved?.join()
        if (book == null || book.source == Mode.FANQIE) {
            invalidateFanqieShelves()
        } else {
            // The list on screen stays up while it is read again: blanked, it would lose a remote's focus.
            val shown = channelId?.takeIf { book.source == mode && page == Page.FEED }?.let { feedKey(mode, it) }
            feeds.keys.filter { it.startsWith("${book.source.id}/") && it != shown }.forEach(feeds::remove)
            if (shown != null) reloadFeed()
        }
        refreshHistory()
        val d = detail
        if (book != null && d != null && d.card.id == book.id) fetchDetail(d.card)
    }
}
