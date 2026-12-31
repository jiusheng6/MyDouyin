package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.unit
import dev.margbug.mydouyin.tv.core.DownloadItem
import dev.margbug.mydouyin.tv.core.DownloadRequest
import dev.margbug.mydouyin.tv.core.Mode
import kotlinx.coroutines.Job
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal enum class DownloadPhase(val label: String) {
    ACTIVE("正在下载"),
    COMPLETED("已完成"),
    FAILED("有失败"),
}

internal val DownloadItem.phase: DownloadPhase
    get() = when (status) {
        "completed" -> DownloadPhase.COMPLETED
        "failed", "canceled" -> DownloadPhase.FAILED
        else -> DownloadPhase.ACTIVE
    }

internal enum class DownloadAction(val label: String) {
    CANCEL("取消"), RETRY("重试"), DELETE("删除");

    fun applies(item: DownloadItem) = when (this) {
        CANCEL -> item.phase == DownloadPhase.ACTIVE
        RETRY -> item.phase == DownloadPhase.FAILED
        DELETE -> item.phase != DownloadPhase.ACTIVE
    }
}

/** [item] replaces the job with its id in place, or goes first when it is new. */
internal fun List<DownloadItem>.upsert(item: DownloadItem): List<DownloadItem> {
    val i = indexOfFirst { it.jobId == item.jobId }
    return if (i < 0) listOf(item) + this else toMutableList().also { it[i] = item }
}

/**
 * The core's offline downloads (`/api/v1/downloads`), kept current by `download.updated` events
 * ([onUpdated]); the 离线下载 tab reads [items] and runs cancel, retry and delete through here.
 */
internal class DownloadsStore(
    private val scope: CoroutineScope,
    private val client: () -> CoreClient?,
    private val notify: (String) -> Unit,
) {
    var items by mutableStateOf<List<DownloadItem>>(emptyList())
        private set
    var expanded by mutableStateOf(emptySet<String>())
    var loading by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
        private set

    private var refreshJob: Job? = null

    fun refresh(hongguoChanged: Boolean = false) {
        val c = client() ?: return
        if (hongguoChanged) {
            refreshJob?.cancel()
            items = items.filterNot { it.source == Mode.HONGGUO }
        } else if (loading) return
        loading = true
        refreshJob = scope.launch {
            runCatching { c.downloads() }
                .onSuccess { items = it; error = null }
                .onFailure { if (it is CancellationException) throw it; error = messageOf(it) }
            loading = false
        }
    }

    fun onUpdated(item: DownloadItem) {
        items = items.upsert(item)
    }

    /**
     * Adds [requests] to the core's queue one by one, leaving out any already queued, downloading or done (#1068),
     * and says how many went in.
     */
    fun enqueue(requests: List<DownloadRequest>) {
        val c = client() ?: return notify("离线下载暂不可用")
        scope.launch {
            val snapshot = items
            val fresh = withContext(Dispatchers.Default) {
                val held = snapshot.asSequence().filter { it.phase != DownloadPhase.FAILED }
                    .mapTo(hashSetOf()) { Triple(it.source, it.id, it.episodeIndex) }
                requests.filter { held.add(Triple(it.source, it.id, it.episodeIndex)) }
            }
            if (fresh.isEmpty()) return@launch notify(if (requests.size == 1) "已在离线下载中" else "所选剧集已在离线下载中")
            var added = 0
            var unit = "集"
            for (request in fresh) {
                try {
                    onUpdated(c.enqueueDownload(request).also { unit = it.unit })
                    added++
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                }
            }
            val failed = fresh.size - added
            notify(
                when {
                    added == 0 -> "加入离线下载失败，请稍后重试"
                    requests.size == 1 -> "已加入离线下载"
                    failed > 0 -> "已加入 $added ${unit}到下载队列，$failed ${unit}失败"
                    else -> "已加入 $added ${unit}到下载队列"
                },
            )
        }
    }

    fun perform(action: DownloadAction, targets: List<DownloadItem>, wholeDrama: Boolean = false) {
        val c = client() ?: return notify("离线下载暂不可用")
        scope.launch {
            var done = 0
            var failed = 0
            for (target in targets) {
                val current = items.firstOrNull { it.jobId == target.jobId } ?: continue
                if (!action.applies(current)) continue
                try {
                    when (action) {
                        DownloadAction.CANCEL -> onUpdated(c.cancelDownload(current.jobId))
                        DownloadAction.RETRY -> onUpdated(c.retryDownload(current.jobId))
                        DownloadAction.DELETE -> c.deleteDownload(current.jobId)
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (e !is CoreException || e.status != 404) {
                        failed++
                        continue
                    }
                    if (action != DownloadAction.DELETE) {
                        items = items.filterNot { it.jobId == current.jobId }
                        continue
                    }
                }
                if (action == DownloadAction.DELETE) items = items.filterNot { it.jobId == current.jobId }
                done++
            }
            val unit = targets.firstOrNull()?.unit ?: "集"
            val summary = when {
                wholeDrama && failed == 0 && done == targets.size -> "已删除整部${if (unit == "话") "漫画" else "剧"} $done $unit"
                done == 0 && failed == 0 -> "没有可操作的下载"
                else -> "已${action.label} $done $unit"
            }
            notify(summary + if (failed > 0) "，$failed ${unit}失败" else "")
        }
    }

    private fun messageOf(e: Throwable): String = (e as? CoreException)?.detail?.message ?: e.message.orEmpty()
}
