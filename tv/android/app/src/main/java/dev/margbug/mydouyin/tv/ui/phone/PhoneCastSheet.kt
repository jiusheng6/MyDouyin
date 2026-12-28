package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.CastDevice
import dev.margbug.mydouyin.tv.core.CastRequest
import dev.margbug.mydouyin.tv.core.CastSession
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/** 投屏 (#1587): the televisions the core finds on the LAN, and the one it is sending to. [scope] outlives the sheet. */
internal class CastStore(
    private val client: () -> CoreClient?,
    private val scope: CoroutineScope,
    private val notify: (String) -> Unit,
) {
    var devices by mutableStateOf<List<CastDevice>>(emptyList())
        private set
    var scanning by mutableStateOf(false)
        private set
    var casting by mutableStateOf<CastSession?>(null)
        private set
    /** The device a stream is on its way to. */
    var connecting by mutableStateOf<CastDevice?>(null)
        private set

    fun scan() {
        val c = client() ?: return
        if (scanning) return
        scanning = true
        scope.launch {
            runCatching { c.castDevices() }
                .onSuccess {
                    devices = it.devices
                    casting = it.casting
                }
                .onFailure { notify(it.message ?: "扫描失败") }
            scanning = false
        }
    }

    /** Sends [session]'s stream to [device]; [onStarted] runs once the television took it. */
    fun send(session: PlaySession, device: CastDevice, onStarted: () -> Unit) {
        val c = client() ?: return
        if (connecting != null) return
        connecting = device
        scope.launch {
            runCatching { c.cast(CastRequest(session.sessionId, device.id, castTitle(session))) }
                .onSuccess {
                    casting = it
                    notify("已投屏到「${device.name}」")
                    onStarted()
                }
                .onFailure { notify("投屏失败：${it.message}") }
            connecting = null
        }
    }

    fun stop() {
        val c = client() ?: return
        scope.launch {
            runCatching { c.stopCast() }
                .onSuccess {
                    casting = null
                    notify("已停止投屏")
                }
                .onFailure { notify("停止投屏失败：${it.message}") }
        }
    }
}

private fun castTitle(s: PlaySession): String {
    val episode = s.episodes.takeIf { it.size > 1 }?.firstOrNull { it.index == s.currentEpisodeIndex }?.title.orEmpty()
    return listOf(s.title, episode).filter { it.isNotBlank() }.distinct().joinToString(" · ")
}

@Composable
internal fun PhoneCastSheet(vm: AppViewModel) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val store = vm.cast
    val session = vm.playback.session
    LaunchedEffect(store) { store.scan() }
    PhoneBottomSheet(onDismiss = vm::closeModal) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 18.dp).padding(top = 4.dp, bottom = 18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PhoneIcon(PhoneIcons.Tv, null, Modifier.size(22.dp), tint = accent)
                PhoneText("投屏到电视", style = PhoneTypography.sheetTitle, modifier = Modifier.weight(1f))
                PhoneSecondaryButton(if (store.scanning) "扫描中…" else "重新扫描", store::scan, leadingIcon = PhoneIcons.Refresh, height = 36.dp)
            }
            store.casting?.let { now ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Column(Modifier.weight(1f)) {
                        PhoneText("正在投屏到「${now.device.name}」", style = PhoneTypography.label, color = accent, maxLines = 1)
                        PhoneText(now.title, style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
                    }
                    PhoneSecondaryButton("停止投屏", store::stop, height = 36.dp)
                }
            }
            store.devices.forEach { device ->
                Row(
                    Modifier
                        .fillMaxWidth()
                        .heightIn(min = 48.dp)
                        .clickable(enabled = session != null && store.connecting == null, role = Role.Button) {
                            session?.let { store.send(it, device) { vm.playback.playWhenReady(false) } }
                        },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    PhoneIcon(PhoneIcons.Tv, null, Modifier.size(18.dp), tint = tokens.textSecondary)
                    PhoneText(device.name, style = PhoneTypography.label.copy(fontSize = 15.sp), modifier = Modifier.weight(1f), maxLines = 1)
                    if (store.connecting?.id == device.id) PhoneText("连接中…", style = PhoneTypography.meta, color = accent)
                }
            }
            PhoneText(
                when {
                    store.devices.isNotEmpty() -> "投屏期间请让 MyDouyin 留在后台，不要划掉；切换视频后再点一次电视即可换片"
                    store.scanning -> "正在搜索局域网里的电视…"
                    else -> "没有发现可投屏的设备，请确认电视已开启投屏（DLNA），并和手机连着同一个 Wi-Fi"
                },
                style = PhoneTypography.caption,
                color = tokens.textSecondary,
            )
        }
    }
}
