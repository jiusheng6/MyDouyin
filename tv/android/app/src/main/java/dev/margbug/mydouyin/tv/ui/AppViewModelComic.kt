package dev.margbug.mydouyin.tv.ui

import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.ComicProgress
import dev.margbug.mydouyin.tv.core.ComicPromptNotice
import dev.margbug.mydouyin.tv.core.ComicPromptReply
import dev.margbug.mydouyin.tv.core.ComicPromptsPayload
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Route
import kotlin.math.abs
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement

/**
 * Computes the next feed filter map for comic modes (`explore` multi-tab & `category` dynamic options):
 * - Changing `source` clears stale `tab`, `category`, `param`, and `opt*` keys belonging to the previous source.
 * - Changing `category` clears stale `param` and `opt*` keys belonging to the previous category.
 */
internal fun nextComicFilter(
    old: Map<String, String>,
    key: String,
    value: String,
): Map<String, String> {
    val base = when (key) {
        "source" -> old.filterKeys { k ->
            k != "tab" && k != "category" && k != "param" && !k.startsWith("opt")
        }
        "category" -> old.filterKeys { k ->
            k != "param" && !k.startsWith("opt")
        }
        else -> old
    }
    return base + (key to value)
}

internal data class ComicPromptPollUpdate(
    val state: ComicSourcesState,
    val toasts: List<String>,
)

internal fun reduceComicPromptsPayload(
    current: ComicSourcesState,
    payload: ComicPromptsPayload,
    seenNoticeIds: MutableSet<String>,
): ComicPromptPollUpdate {
    val toasts = mutableListOf<String>()
    for (notice in payload.notices) {
        if (notice.id.isNotEmpty() && !seenNoticeIds.add(notice.id)) continue
        if (seenNoticeIds.size > 128) {
            val it = seenNoticeIds.iterator()
            if (it.hasNext()) {
                it.next()
                it.remove()
            }
        }
        val text = formatComicNoticeToast(notice)
        if (text.isNotEmpty()) toasts += text
    }
    val nextPrompt = payload.prompts.firstOrNull()
    val nextState = if (current.activePrompt != nextPrompt) {
        current.copy(
            activePrompt = nextPrompt,
            promptSubmitting = if (current.activePrompt?.id == nextPrompt?.id) current.promptSubmitting else false,
        )
    } else {
        current
    }
    return ComicPromptPollUpdate(nextState, toasts)
}

internal fun formatComicNoticeToast(notice: ComicPromptNotice): String {
    val title = notice.title.trim()
    val msg = notice.message.trim()
    return when {
        title.isNotEmpty() && msg.isNotEmpty() && title != msg -> "$title：$msg"
        msg.isNotEmpty() -> msg
        else -> title
    }
}

internal fun AppViewModel.openComicReaderImpl(
    book: MediaCard,
    chapterId: String,
    routeId: String,
    routes: List<Route>,
) {
    if (unlockFirst(book.source) { openComicReader(book, chapterId, routeId, routes) }) return
    val initialRoutes = routes.ifEmpty {
        detail?.takeIf { it.card.source == book.source && it.card.id == book.id }
            ?.load?.valueOrNull?.routes.orEmpty()
    }
    val activeRouteId = routeId.ifEmpty { initialRoutes.firstOrNull()?.id.orEmpty() }
    val readingMode = loadComicReadingMode(readerPrefs, isTv)
    val dimmer = loadComicNightDimmer(readerPrefs)
    val gen = (comicReader?.gen ?: 0) + 1
    comicReader = ComicReaderState(
        book = book,
        chapter = Load.Loading,
        readingMode = readingMode,
        nightDimmer = dimmer,
        routes = initialRoutes,
        activeRouteId = activeRouteId,
        gen = gen,
    )
    loadComicChapter(book, chapterId, atEnd = false)
}

fun AppViewModel.retryComicChapter() {
    val cur = comicReader ?: return
    loadComicChapter(cur.book, comicLastChapterId, atEnd = false)
}

internal fun AppViewModel.loadComicChapter(book: MediaCard, chapterId: String, atEnd: Boolean) {
    val c = client ?: return
    val prev = comicReader ?: return
    val gen = prev.gen + 1
    comicLastChapterId = chapterId
    comicReader = prev.copy(chapter = Load.Loading, hudVisible = false, tocVisible = false, gen = gen)
    viewModelScope.launch {
        val res = runCatching { c.comicChapter(book.source, book.id, chapterId) }
        val current = comicReader ?: return@launch
        if (current.gen != gen) return@launch
        res.fold(
            onSuccess = { ch ->
                val maxIdx = (ch.pages.size - 1).coerceAtLeast(0)
                val startPage = when {
                    ch.pages.isEmpty() -> 0
                    atEnd -> maxIdx
                    else -> ch.pageIndex.coerceIn(0, maxIdx)
                }
                val startFrac = if (ch.pages.size <= 1) 0.0 else startPage.toDouble() / (ch.pages.size - 1).toDouble()
                comicReader = current.copy(
                    chapter = Load.Ready(ch),
                    currentPageIndex = startPage,
                    scrollFraction = startFrac,
                )
                saveComicProgressNow()
            },
            onFailure = { e ->
                if (e is CancellationException) throw e
                comicReader = current.copy(chapter = Load.Failed(errorOf(e)))
            },
        )
    }
}

fun AppViewModel.turnComicChapter(delta: Int, atEnd: Boolean = delta < 0) {
    val cur = comicReader ?: return
    val ch = cur.chapter.valueOrNull ?: return
    val targetId = if (delta > 0) ch.nextId else ch.prevId
    if (targetId.isEmpty()) {
        showToast(if (delta > 0) "已经是最后一话了" else "已经是第一话了")
        return
    }
    saveComicProgressNow()
    loadComicChapter(cur.book, targetId, atEnd = atEnd)
}

fun AppViewModel.openComicChapterById(chapterId: String) {
    val cur = comicReader ?: return
    comicReader = cur.copy(tocVisible = false, hudVisible = false)
    if (chapterId.isBlank() || chapterId == cur.chapter.valueOrNull?.chapterId) return
    saveComicProgressNow()
    loadComicChapter(cur.book, chapterId, atEnd = false)
}

fun AppViewModel.onComicPageChanged(pageIndex: Int, scrollFraction: Double = 0.0) {
    val cur = comicReader ?: return
    val total = cur.chapter.valueOrNull?.pages?.size ?: 0
    val clamped = if (total > 0) pageIndex.coerceIn(0, total - 1) else 0
    if (cur.currentPageIndex == clamped && abs(cur.scrollFraction - scrollFraction) < 0.005) return
    comicReader = cur.copy(currentPageIndex = clamped, scrollFraction = scrollFraction.coerceIn(0.0, 1.0))
    comicSaveJob?.cancel()
    comicSaveJob = viewModelScope.launch {
        delay(1_500)
        saveComicProgressNow()
    }
}

fun AppViewModel.jumpComicPage(pageIndex: Int) {
    val cur = comicReader ?: return
    val total = cur.chapter.valueOrNull?.pages?.size ?: 0
    if (total <= 0) return
    val target = pageIndex.coerceIn(0, total - 1)
    val frac = if (total <= 1) 0.0 else target.toDouble() / (total - 1).toDouble()
    onComicPageChanged(target, frac)
    comicJumps.tryEmit(target)
}

fun AppViewModel.setComicReadingMode(mode: ComicReadingMode) {
    saveComicReadingMode(readerPrefs, mode)
    comicReader = comicReader?.copy(readingMode = mode)
}

fun AppViewModel.setComicNightDimmer(alpha: Float) {
    val saved = saveComicNightDimmer(readerPrefs, alpha)
    comicReader = comicReader?.copy(nightDimmer = saved)
}

fun AppViewModel.setComicHudVisible(visible: Boolean) {
    comicReader = comicReader?.copy(hudVisible = visible)
}

fun AppViewModel.toggleComicHud() {
    val cur = comicReader ?: return
    comicReader = cur.copy(hudVisible = !cur.hudVisible)
}

fun AppViewModel.setComicTocVisible(visible: Boolean) {
    val cur = comicReader ?: return
    if (!visible) {
        comicReader = cur.copy(tocVisible = false)
        return
    }
    val needsLoad = cur.routes.isEmpty() && !cur.tocLoading
    comicReader = cur.copy(tocVisible = true, hudVisible = false, tocLoading = needsLoad)
    if (needsLoad) {
        val c = client ?: return
        val book = cur.book
        viewModelScope.launch {
            val det = runCatching { c.detail(book) }.getOrNull()
            val latest = comicReader ?: return@launch
            if (latest.book.id != book.id) return@launch
            val routes = det?.routes.orEmpty()
            val activeId = latest.activeRouteId.ifEmpty { det?.resumeRouteId.orEmpty().ifEmpty { routes.firstOrNull()?.id.orEmpty() } }
            comicReader = latest.copy(routes = routes, activeRouteId = activeId, tocLoading = false)
        }
    }
}

fun AppViewModel.selectComicTocRoute(routeId: String) {
    comicReader = comicReader?.copy(activeRouteId = routeId)
}

internal fun AppViewModel.saveComicProgressNow(): Job? {
    comicSaveJob?.cancel()
    val cur = comicReader ?: return null
    val ch = cur.chapter.valueOrNull ?: return null
    val c = client ?: return null
    val progress = ComicProgress(
        bookId = ch.bookId.ifBlank { cur.book.id },
        chapterId = ch.chapterId,
        chapterTitle = ch.title,
        chapterIndex = ch.index,
        pageIndex = cur.currentPageIndex,
        totalPages = ch.pages.size,
        scrollFraction = cur.scrollFraction,
    )
    return viewModelScope.launch {
        runCatching { c.saveComicProgress(cur.book.source, progress) }
    }
}

fun AppViewModel.closeComicReader() {
    val closing = comicReader ?: return
    val saved = saveComicProgressNow()
    comicReader = null
    viewModelScope.launch {
        saved?.join()
        invalidateMode(closing.book.source)
        refreshHistory()
        val d = detail
        if (d != null && d.card.source == closing.book.source && d.card.id == closing.book.id) {
            fetchDetail(d.card)
        }
    }
}

internal fun AppViewModel.openComicSourcesImpl(targetMode: Mode) {
    stopComicPromptPolling(clearPrompt = true)
    comicSources = ComicSourcesState(open = true, mode = targetMode, load = Load.Loading)
    refreshComicSources()
}

fun AppViewModel.closeComicSources() {
    val pending = comicSources.activePrompt
    val targetMode = comicSources.mode ?: mode
    stopComicPromptPolling(clearPrompt = true)
    comicSources = comicSources.copy(open = false, activePrompt = null, promptSubmitting = false)
    if (pending != null && pending.id.isNotBlank()) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.respondComicPrompt(targetMode, pending.id, ComicPromptReply(cancelled = true)) }
        }
    }
}

fun AppViewModel.refreshComicSources() {
    val targetMode = comicSources.mode ?: mode
    val c = client ?: return
    val keepReady = comicSources.load is Load.Ready
    if (!keepReady) comicSources = comicSources.copy(load = Load.Loading)
    viewModelScope.launch {
        val res = runCatching { c.comicSources(targetMode) }
        if (comicSources.mode != targetMode) return@launch
        comicSources = comicSources.copy(
            load = res.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }),
        )
    }
}

internal fun AppViewModel.startComicPromptPolling(c: CoreClient, targetMode: Mode, onNoticeEmitted: () -> Unit) {
    comicPromptPollJob?.cancel()
    comicPromptPollJob = viewModelScope.launch {
        while (true) {
            if (pollComicPromptsOnce(c, targetMode, drain = true)) onNoticeEmitted()
            delay(AppViewModel.COMIC_PROMPT_POLL_MS)
        }
    }
}

internal fun AppViewModel.stopComicPromptPolling(clearPrompt: Boolean = true) {
    comicPromptPollJob?.cancel()
    comicPromptPollJob = null
    if (clearPrompt && (comicSources.activePrompt != null || comicSources.promptSubmitting)) {
        comicSources = comicSources.copy(activePrompt = null, promptSubmitting = false)
    }
}

internal suspend fun AppViewModel.pollComicPromptsOnce(c: CoreClient, targetMode: Mode, drain: Boolean): Boolean {
    val payload = runCatching { c.comicPrompts(targetMode, drain = drain) }.getOrNull() ?: return false
    return applyComicPromptsPayload(payload)
}

internal fun AppViewModel.applyComicPromptsPayload(payload: ComicPromptsPayload): Boolean {
    val update = reduceComicPromptsPayload(comicSources, payload, seenComicNoticeIds)
    if (update.state != comicSources) comicSources = update.state
    update.toasts.forEach { showToast(it) }
    return update.toasts.isNotEmpty()
}

fun AppViewModel.respondComicPrompt(id: String, reply: ComicPromptReply) {
    val c = client ?: return
    val targetMode = comicSources.mode ?: mode
    if (id.isBlank()) return
    comicSources = comicSources.copy(promptSubmitting = true)
    viewModelScope.launch {
        runCatching { c.respondComicPrompt(targetMode, id, reply) }
            .onSuccess {
                comicSources = comicSources.copy(
                    activePrompt = if (comicSources.activePrompt?.id == id) null else comicSources.activePrompt,
                    promptSubmitting = false,
                )
                pollComicPromptsOnce(c, targetMode, drain = true)
            }
            .onFailure { e ->
                if (e is CancellationException) throw e
                comicSources = comicSources.copy(
                    activePrompt = if (e is CoreException && e.status == 404 && comicSources.activePrompt?.id == id) null else comicSources.activePrompt,
                    promptSubmitting = false,
                )
                showError(e)
            }
    }
}

internal fun AppViewModel.runComicSourceAction(
    successToast: String,
    reloadFeedAfter: Boolean = true,
    pollPrompts: Boolean = false,
    block: suspend (CoreClient, Mode) -> String?,
) {
    val c = client ?: return
    val targetMode = comicSources.mode ?: mode
    comicSources = comicSources.copy(busy = true)
    viewModelScope.launch {
        var emittedNotice = false
        if (pollPrompts) startComicPromptPolling(c, targetMode) { emittedNotice = true }
        val result = runCatching { block(c, targetMode) }
        if (pollPrompts) {
            stopComicPromptPolling(clearPrompt = true)
            if (pollComicPromptsOnce(c, targetMode, drain = true)) emittedNotice = true
        }
        result
            .onSuccess { customToast ->
                val custom = customToast?.trim().orEmpty()
                val toast = when {
                    custom.isNotEmpty() -> custom
                    emittedNotice -> ""
                    else -> successToast
                }
                if (toast.isNotBlank()) showToast(toast)
                runCatching { c.comicSources(targetMode) }.onSuccess { payload ->
                    comicSources = comicSources.copy(load = Load.Ready(payload), busy = false)
                }.onFailure {
                    comicSources = comicSources.copy(busy = false)
                }
                if (reloadFeedAfter) {
                    invalidateMode(targetMode)
                    if (mode == targetMode && page == Page.FEED) reloadFeed()
                }
            }
            .onFailure { e ->
                if (e is CancellationException) throw e
                comicSources = comicSources.copy(busy = false)
                showError(e)
            }
    }
}

fun AppViewModel.addComicRepo(url: String) = runComicSourceAction("已添加漫源仓库", reloadFeedAfter = false) { c, m ->
    c.addComicRepo(m, url)
    null
}

fun AppViewModel.refreshComicRepo(url: String) = runComicSourceAction("已刷新漫源仓库", reloadFeedAfter = false) { c, m ->
    c.refreshComicRepo(m, url)
    null
}

fun AppViewModel.removeComicRepo(url: String) = runComicSourceAction("已移除漫源仓库", reloadFeedAfter = false) { c, m ->
    c.removeComicRepo(m, url)
    null
}

fun AppViewModel.installComicSource(url: String = "", script: String = "", repoUrl: String = "", allowLocal: Boolean = false) =
    runComicSourceAction("已安装漫源") { c, m ->
        c.installComicSource(m, url = url, script = script, repoUrl = repoUrl, allowLocal = allowLocal)
        null
    }

fun AppViewModel.updateComicSource(
    key: String,
    enabled: Boolean? = null,
    allowLocal: Boolean? = null,
    networkMode: String? = null,
    proxyUrl: String? = null,
    settings: Map<String, JsonElement>? = null,
    callbackKey: String? = null,
) = runComicSourceAction(
    successToast = if (!callbackKey.isNullOrBlank()) "已执行漫源操作" else "已更新漫源设置",
    pollPrompts = !callbackKey.isNullOrBlank(),
) { c, m ->
    c.updateComicSource(
        mode = m,
        key = key,
        enabled = enabled,
        allowLocal = allowLocal,
        networkMode = networkMode,
        proxyUrl = proxyUrl,
        settings = settings,
        callbackKey = callbackKey,
    )
    null
}

fun AppViewModel.removeComicSource(key: String) = runComicSourceAction("已删除漫源") { c, m ->
    c.removeComicSource(m, key)
    null
}

fun AppViewModel.authComicSource(
    key: String,
    action: String,
    username: String = "",
    password: String = "",
    cookie: String = "",
    url: String = "",
    userAgent: String = "",
) = runComicSourceAction(
    successToast = when (action.lowercase()) {
        "logout" -> "已退出漫源账号"
        "cookie" -> "已导入漫源 Cookie"
        "webview" -> "已导入网页 Cookie 并完成验证"
        else -> "漫源登录成功"
    },
    pollPrompts = action.equals("login", ignoreCase = true),
) { c, m ->
    c.authComicSource(
        mode = m,
        key = key,
        action = action,
        username = username,
        password = password,
        cookie = cookie,
        url = url,
        userAgent = userAgent,
    ).message
}

fun AppViewModel.checkComicShelfUpdates() {
    val c = client ?: return
    val targetMode = comicSources.mode ?: mode
    if (comicSources.checkingShelf) return
    comicSources = comicSources.copy(checkingShelf = true)
    viewModelScope.launch {
        runCatching { c.checkComicShelfUpdates(targetMode) }
            .onSuccess { items ->
                val updatedCount = items.count { it.hasUpdate }
                comicSources = comicSources.copy(
                    checkingShelf = false,
                    shelfUpdates = items,
                    shelfChecked = true,
                )
                showToast(if (updatedCount > 0) "发现 $updatedCount 部漫画有更新" else "书架已是最新")
                invalidateMode(targetMode)
            }
            .onFailure { e ->
                if (e is CancellationException) throw e
                comicSources = comicSources.copy(checkingShelf = false)
                showError(e)
            }
    }
}
