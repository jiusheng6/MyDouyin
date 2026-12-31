package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.PluginMarketItem
import dev.margbug.mydouyin.tv.core.PluginMarketResponse
import dev.margbug.mydouyin.tv.ui.Load
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import okhttp3.RequestBody

/** A market entry's install state, from the core's `state` string. */
internal enum class PluginState { NOT_INSTALLED, INSTALLED, UPDATE_AVAILABLE }

internal val PluginMarketItem.pluginState: PluginState
    get() = when (state) {
        "installed" -> PluginState.INSTALLED
        "update_available" -> PluginState.UPDATE_AVAILABLE
        else -> PluginState.NOT_INSTALLED
    }

/** The button under an entry: install a new plugin, update an outdated one, or uninstall. */
internal enum class PluginAction(val label: String) { INSTALL("安装"), UPDATE("更新"), UNINSTALL("卸载") }

internal val PluginMarketItem.primaryAction: PluginAction
    get() = when (pluginState) {
        PluginState.NOT_INSTALLED -> PluginAction.INSTALL
        PluginState.UPDATE_AVAILABLE -> PluginAction.UPDATE
        PluginState.INSTALLED -> PluginAction.UNINSTALL
    }

/** The status line under the name: the version on offer, the installed one, or the update path. */
internal val PluginMarketItem.statusLabel: String
    get() = when (pluginState) {
        PluginState.NOT_INSTALLED -> "v$version"
        PluginState.INSTALLED -> "已安装 v${installedVersion.ifEmpty { version }}"
        PluginState.UPDATE_AVAILABLE -> "可更新 v$installedVersion → v$version"
    }

/** Chips for what a plugin declares (internal/plugin Cap* names); what every plugin has gets none. */
internal fun pluginCapabilityLabels(capabilities: List<String>): List<String> =
    capabilities.mapNotNull { cap ->
        when (cap.lowercase()) {
            "ai_search" -> "AI 找片"
            "search" -> "搜索"
            "short_drama" -> "短剧"
            "calendar" -> "追剧表"
            "danmaku" -> "弹幕"
            "cookie_auth" -> "账号登录"
            "comic" -> "漫画"
            "comic_sources" -> "漫源扩展"
            "live" -> "直播"
            "vod" -> "点播"
            "settings" -> "插件设置"
            "play_progress" -> "进度同步"
            else -> null
        }
    }.distinct().sorted()

/** The entries 更新全部 and a subscription's 安装全部 take: never one that would replace an official plugin unasked. */
internal fun List<PluginMarketItem>.inBatch(state: PluginState): List<PluginMarketItem> = filter { it.pluginState == state && !it.replacesOfficial }

/** The addresses in [text]: one pasted, several, or an exported subscription file. */
internal fun marketUrlsIn(text: String): List<String> =
    Regex("""https?://[^\s"'<>,，]+""").findAll(text).map { it.value }.distinct().toList()

/** The market's filter chips. */
internal enum class PluginFilter(val label: String) {
    ALL("全部"),
    INSTALLED("已安装"),
    UPDATES("可更新"),
    NOT_INSTALLED("未安装"),
}

/** Entries matching [filter] whose name, id, author or description contains [query]. */
internal fun filterPlugins(items: List<PluginMarketItem>, query: String, filter: PluginFilter): List<PluginMarketItem> {
    val q = query.trim()
    return items.filter { item ->
        val stateOk = when (filter) {
            PluginFilter.ALL -> true
            PluginFilter.INSTALLED -> item.pluginState != PluginState.NOT_INSTALLED
            PluginFilter.UPDATES -> item.pluginState == PluginState.UPDATE_AVAILABLE
            PluginFilter.NOT_INSTALLED -> item.pluginState == PluginState.NOT_INSTALLED
        }
        stateOk && (
            q.isEmpty() ||
                listOf(item.label, item.id, item.author, item.description).any { it.contains(q, ignoreCase = true) }
            )
    }
}

/** [PluginMarketStore.busy] while a local file installs: no plugin's id starts with a dot. */
internal const val LOCAL_FILE = ".file"

/**
 * 设置 → 插件市场 (iOS `PluginMarketViewController`): loads `GET /api/v1/plugins/market`, installs,
 * updates and uninstalls one entry at a time per id, and reloads the market after each change.
 * [notify] shows the outcome as a toast.
 */
internal class PluginMarketStore(
    private val client: CoreClient?,
    private val scope: CoroutineScope,
    private val notify: (String) -> Unit,
    private val onModesChanged: () -> Unit = {},
) {
    var load by mutableStateOf<Load<List<PluginMarketItem>>>(Load.Loading)
        private set
    var refreshing by mutableStateOf(false)
        private set
    /** Why the market or a subscription could not be read at the last load. */
    var warning by mutableStateOf("")
        private set
    /** Ids with an install, update or uninstall in flight, [LOCAL_FILE] for a file's. */
    var busy by mutableStateOf<Set<String>>(emptySet())
        private set

    fun refresh() {
        val c = client ?: run {
            load = Load.Failed(ErrorDetail(code = "core", message = "内核未就绪", action = ErrorAction.RETRY))
            return
        }
        if (load is Load.Ready) refreshing = true else load = Load.Loading
        scope.launch {
            runCatching { c.pluginMarket() }.fold(::show) { load = Load.Failed(errorOf(it)) }
            refreshing = false
        }
    }

    private fun show(market: PluginMarketResponse) {
        load = Load.Ready(market.plugins)
        warning = market.warning
    }

    /** Installs, or updates, [items] one after another; one that fails does not stop the rest (#1828). */
    fun installAll(items: List<PluginMarketItem>) = batch(items, "安装") { c, id -> c.installPlugin(id) }

    fun uninstallAll(items: List<PluginMarketItem>) = batch(items, "卸载") { c, id -> c.uninstallPlugin(id) }

    private fun batch(items: List<PluginMarketItem>, verb: String, act: suspend (CoreClient, String) -> Unit) {
        val c = client ?: return
        val todo = items.filter { it.id !in busy }
        if (todo.isEmpty()) return
        busy = busy + todo.map { it.id }
        scope.launch {
            val failed = mutableListOf<String>()
            for (item in todo) {
                runCatching { act(c, item.id) }.onFailure { failed += "「${item.label}」${errorOf(it).message}" }
                busy = busy - item.id
            }
            onModesChanged()
            notify("已$verb ${todo.size - failed.size} 个插件" + if (failed.isEmpty()) "" else "，${failed.size} 个失败：${failed.first()}")
            runCatching { c.pluginMarket() }.onSuccess(::show)
        }
    }

    fun install(item: PluginMarketItem) {
        val c = client ?: return
        if (item.id in busy) return
        val verb = if (item.pluginState == PluginState.UPDATE_AVAILABLE) "已更新" else "已安装"
        run(item.id) {
            runCatching { c.installPlugin(item.id) }
                .onSuccess {
                    notify("$verb「${item.label}」")
                    onModesChanged()
                }
                .onFailure { notify("安装失败：${errorOf(it).message}") }
        }
    }

    /** Installs a plugin from a file on the device (#1215). */
    fun installFile(file: RequestBody) {
        val c = client ?: return
        if (LOCAL_FILE in busy) return
        run(LOCAL_FILE) {
            runCatching { c.installPluginFile(file) }
                .onSuccess {
                    notify("已安装「${it.label}」")
                    onModesChanged()
                }
                .onFailure { notify("安装失败：${errorOf(it).message}") }
        }
    }

    fun uninstall(item: PluginMarketItem) {
        val c = client ?: return
        if (item.id in busy) return
        run(item.id) {
            runCatching { c.uninstallPlugin(item.id) }
                .onSuccess {
                    notify("已卸载「${item.label}」")
                    onModesChanged()
                }
                .onFailure { notify("卸载失败：${errorOf(it).message}") }
        }
    }

    private fun run(id: String, block: suspend () -> Unit) {
        busy = busy + id
        scope.launch {
            try {
                block()
                client?.let { c -> runCatching { c.pluginMarket() }.onSuccess(::show) }
            } finally {
                busy = busy - id
            }
        }
    }

    private fun errorOf(e: Throwable): ErrorDetail =
        (e as? CoreException)?.detail ?: ErrorDetail(code = "io", message = e.message ?: "网络错误", action = ErrorAction.RETRY)
}
