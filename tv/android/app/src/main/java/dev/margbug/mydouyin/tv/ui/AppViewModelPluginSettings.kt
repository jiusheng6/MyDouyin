package dev.margbug.mydouyin.tv.ui

import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PluginSettingsWire
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

data class PluginSettingsState(
    val open: Boolean = false,
    val mode: Mode? = null,
    val load: Load<PluginSettingsWire> = Load.Loading,
    val busy: Boolean = false,
    val notice: String = "",
    val error: String = "",
    val schemaGen: Int = 0,
)

internal fun AppViewModel.openPluginSettingsImpl(target: Mode) {
    pluginSettings = PluginSettingsState(
        open = true,
        mode = target,
        load = Load.Loading,
        schemaGen = pluginSettings.schemaGen + 1,
    )
    reloadPluginSettings()
}

fun AppViewModel.closePluginSettings() {
    pluginSettings = pluginSettings.copy(open = false, busy = false)
}

fun AppViewModel.reloadPluginSettings() {
    val target = pluginSettings.mode ?: mode
    val c = client ?: return
    val keepReady = pluginSettings.load is Load.Ready
    if (!keepReady) pluginSettings = pluginSettings.copy(load = Load.Loading, error = "")
    viewModelScope.launch {
        val res = runCatching { c.pluginSettings(target) }
        if (pluginSettings.mode != target) return@launch
        res.fold(
            onSuccess = { schema ->
                pluginSettings = pluginSettings.copy(
                    load = Load.Ready(schema),
                    error = "",
                    schemaGen = pluginSettings.schemaGen + 1,
                )
            },
            onFailure = { e ->
                if (e is CancellationException) throw e
                val err = errorOf(e)
                pluginSettings = if (pluginSettings.load is Load.Ready) {
                    pluginSettings.copy(error = err.message)
                } else {
                    pluginSettings.copy(load = Load.Failed(err), error = err.message)
                }
            },
        )
    }
}

fun AppViewModel.callPluginSettingAction(actionId: String, payload: Map<String, String>) {
    val trimmed = actionId.trim()
    if (trimmed.isEmpty() || pluginSettings.busy) return
    val target = pluginSettings.mode ?: mode
    val c = client ?: return
    pluginSettings = pluginSettings.copy(busy = true, error = "")
    viewModelScope.launch {
        val res = runCatching { c.pluginSettingAction(target, trimmed, payload) }
        if (pluginSettings.mode != target) return@launch
        res.fold(
            onSuccess = { out ->
                val nextNotice = out.message.trim().ifEmpty { pluginSettings.notice }
                if (out.schema != null) {
                    pluginSettings = pluginSettings.copy(
                        load = Load.Ready(out.schema),
                        busy = false,
                        notice = nextNotice,
                        error = "",
                        schemaGen = pluginSettings.schemaGen + 1,
                    )
                } else {
                    pluginSettings = pluginSettings.copy(
                        busy = false,
                        notice = nextNotice,
                        error = "",
                    )
                    reloadPluginSettings()
                }
                if (out.reload) {
                    onPluginSettingsReloaded(target)
                }
            },
            onFailure = { e ->
                if (e is CancellationException) throw e
                pluginSettings = pluginSettings.copy(
                    busy = false,
                    error = errorOf(e).message,
                )
            },
        )
    }
}

internal fun AppViewModel.onPluginSettingsReloaded(target: Mode) {
    viewModelScope.launch {
        loadModes()
        refreshAuth()
        invalidateAllModes()
        if (target == mode) {
            loadChannels(target)
            if (page == Page.FEED) channelId?.let { ensureFeed(target, it) }
        }
    }
}
