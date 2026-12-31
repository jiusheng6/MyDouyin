package dev.margbug.mydouyin.tv.ui

import android.app.Application
import android.net.Uri
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.AddSourceRequest
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.DiskEntry
import dev.margbug.mydouyin.tv.core.ImportSourcesRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.ToastLevel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal fun AppViewModel.refreshSourcesImpl() {
    val c = client ?: return
    viewModelScope.launch { sources = runCatching { c.tvboxSources() }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }) }
}

internal fun AppViewModel.addSourceImpl(
    kind: String,
    name: String,
    url: String,
    userAgent: String,
    type: String,
    username: String,
    password: String,
    token: String,
    onError: (String) -> Unit,
    onDone: () -> Unit,
) {
    val c = client ?: return
    val cleanUrl = url.trim()
    if (cleanUrl.isEmpty()) {
        onError("请填写片源地址")
        return
    }
    if (kind == "sub" && !isOneSourceAddress(cleanUrl)) return importSources(cleanUrl, name, onError, onDone)
    viewModelScope.launch {
        runCatching {
            c.addSource(
                AddSourceRequest(
                    kind = kind,
                    name = name.trim(),
                    url = cleanUrl,
                    userAgent = userAgent.trim(),
                    type = type,
                    username = username.trim(),
                    password = password,
                    token = token.trim(),
                ),
            )
        }.onSuccess { res ->
            showToast(res.name.takeIf { it.isNotBlank() && !it.contains("://") }?.let { "已添加 $it" } ?: "已添加片源")
            refreshSources()
            invalidateMode(Mode.TVBOX)
            if (kind == "sub") loadChannels(Mode.TVBOX)
            if (kind == "live") refreshLiveGroups()
            onDone()
        }.onFailure { err ->
            val message = errorOf(err).message
            // Older cores may include the entire subscription URL in a network error.
            onError(when {
                message.contains("x509:") -> "订阅站点的 HTTPS 证书异常。请检查地址或更换可信的镜像。"
                message.contains("://") || message.contains("token=", ignoreCase = true) -> "无法添加片源。请检查地址和网络设置后重试。"
                else -> message
            })
        }
    }
}

/**
 * Adds every subscription [text] names, or [text] itself where it is one configuration (#1514). Some that
 * failed go to [onError], with those added already in the list.
 */
fun AppViewModel.importSources(text: String, name: String = "", onError: (String) -> Unit = this::showErrorMessage, onDone: () -> Unit = {}) {
    val c = client ?: return onError("内核未就绪，请稍后重试")
    viewModelScope.launch {
        runCatching { c.importSources(ImportSourcesRequest(text, name.trim())) }.onSuccess { res ->
            if (res.added.isNotEmpty()) {
                refreshSources()
                invalidateMode(Mode.TVBOX)
                loadChannels(Mode.TVBOX)
            }
            if (res.failed.isNotEmpty()) {
                onError(importReport(res))
            } else {
                showToast(importSummary(res))
                onDone()
            }
        }.onFailure { onError(errorOf(it).message.ifEmpty { "导入失败，请稍后重试" }) }
    }
}

internal fun AppViewModel.importSourceFileImpl(uri: Uri, name: String, onError: (String) -> Unit, onDone: () -> Unit) {
    val resolver = getApplication<Application>().contentResolver
    viewModelScope.launch {
        val text = try {
            withContext(Dispatchers.IO) { sourceFileText(resolver.readDocument(uri, 2, "文件")) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: IllegalArgumentException) {
            return@launch onError(e.message ?: "无法读取文件")
        } catch (_: Exception) {
            return@launch onError("无法读取文件")
        }
        if (text.isBlank()) onError("这个文件是空的") else importSources(text, name, onError, onDone)
    }
}

internal fun AppViewModel.showErrorMessage(message: String) {
    if (message.isNotEmpty()) showToast(message, ToastLevel.ERROR)
}

internal fun AppViewModel.activateSourceImpl(id: String) = switchSource { it.activateSource(id) }

internal fun AppViewModel.activateDepotImpl(id: String) = switchSource { it.activateDepot(id) }

internal fun AppViewModel.switchSource(activate: suspend (CoreClient) -> Unit) {
    val c = client ?: return
    viewModelScope.launch {
        runCatching { activate(c) }.onSuccess {
            showToast("已切换片源")
            refreshSources()
            invalidateMode(Mode.TVBOX)
            loadChannels(Mode.TVBOX)
        }.onFailure { showError(it) }
    }
}

internal fun AppViewModel.deleteSourceImpl(id: String, kind: String) {
    val c = client ?: return
    viewModelScope.launch {
        runCatching { c.deleteSource(id, kind) }.onSuccess { showToast("已删除"); refreshSources() }.onFailure { showError(it) }
    }
}

internal fun AppViewModel.openDiskImpl(sourceId: String, name: String) {
    disk = DiskUi(sourceId, name)
    listDisk()
}

internal fun AppViewModel.diskEnterImpl(entry: DiskEntry) {
    val d = disk ?: return
    if (entry.isDir) {
        disk = d.copy(path = d.path + entry.path, entries = Load.Loading)
        listDisk()
    } else if (entry.isVideo && entry.id.isNotEmpty()) {
        restoreFocusKey = lastFocusKey
        playOrigin = MediaCard(source = Mode.TVBOX, id = entry.id, title = entry.name, cover = entry.cover)
        play(PlayRequest(Mode.TVBOX, entry.id), live = false)
    }
}

internal fun AppViewModel.diskUpImpl(): Boolean {
    val d = disk ?: return false
    if (d.path.size <= 1) {
        disk = null
        return true
    }
    disk = d.copy(path = d.path.dropLast(1), entries = Load.Loading)
    listDisk()
    return true
}

internal fun AppViewModel.listDisk() {
    val d = disk ?: return
    val c = client ?: return
    viewModelScope.launch {
        val r = runCatching { c.diskList(d.sourceId, d.path.last()) }
        if (disk?.path == d.path) disk = disk?.copy(entries = r.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }))
    }
}

internal fun AppViewModel.refreshLiveGroupsImpl() {
    val c = client ?: return
    viewModelScope.launch { liveGroups = runCatching { c.liveGroups() }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }) }
}
