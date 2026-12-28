package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.FanqieSource
import dev.margbug.mydouyin.tv.core.FanqieSources
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.launch

/**
 * 番茄's 自定义书源 (#1652), as iOS `FanqieSourcesViewController`: adds the desktop's JSON sources from a link or pasted
 * text, and turns each on, off or deletes it. A search then looks in those that are on as well.
 */
@Composable
internal fun FanqieSourcesSheet(core: CoreClient, onDismiss: () -> Unit) {
    val tokens = MyDouyinColors.current
    val scope = rememberCoroutineScope()
    var sources by remember { mutableStateOf<List<FanqieSource>?>(null) }
    var draft by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf("") }
    var failed by remember { mutableStateOf(false) }

    fun run(done: (FanqieSources) -> String = { "" }, call: suspend () -> FanqieSources) {
        if (busy) return
        busy = true
        scope.launch {
            runCatching { call() }
                .onSuccess {
                    sources = it.sources
                    note = done(it)
                    failed = false
                }
                .onFailure {
                    if (it is CancellationException) throw it
                    note = it.message.orEmpty().ifBlank { "操作失败" }
                    failed = true
                }
            busy = false
        }
    }
    fun import() {
        val text = draft.trim()
        if (text.isNotEmpty()) run({ draft = ""; "已导入 ${it.added} 个书源" }) { core.importFanqieSources(text) }
    }
    LaunchedEffect(core) { run { core.fanqieSources() } }

    PhoneBottomSheet(onDismiss = onDismiss, detent = 0.68f) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp).navigationBarsPadding(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            PhoneText("自定义书源", style = PhoneTypography.sheetTitle)
            PhoneText(
                "与电脑版通用的 JSON / 正则书源，暂不支持 Legado（阅读）书源。启用后，搜索小说会一起查找，结果上标有书源名。",
                style = PhoneTypography.caption, color = tokens.textSecondary,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                SettingsTextField(draft, { draft = it }, "书源链接，或粘贴书源 JSON", ::import, Modifier.weight(1f), isError = failed)
                PhonePrimaryButton(if (busy) "请稍候" else "导入", ::import, height = 40.dp)
            }
            if (note.isNotEmpty()) PhoneText(note, style = PhoneTypography.meta, color = if (failed) tokens.danger else tokens.positive)
            val list = sources ?: return@Column
            if (list.isEmpty()) PhoneText("还没有自定义书源", style = PhoneTypography.meta, color = tokens.textTertiary)
            list.forEach { source ->
                PhoneHairlineDivider()
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        SettingsSwitchRow(
                            null, source.name, source.enabled,
                            subtitle = if (source.readable) source.baseUrl else "${source.baseUrl} · 只能搜索，缺少目录或正文规则",
                        ) { on -> run { core.setFanqieSourceEnabled(source.id, on) } }
                    }
                    PhoneIconButton(PhoneIcons.Trash, "删除书源 ${source.name}", { run { core.deleteFanqieSource(source.id) } }, size = 34.dp, iconSize = 16.dp)
                }
            }
        }
    }
}
