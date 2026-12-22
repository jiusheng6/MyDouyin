package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.PluginSettingFieldWire
import dev.margbug.mydouyin.tv.core.PluginSettingListItemWire
import dev.margbug.mydouyin.tv.core.PluginSettingsSectionWire
import dev.margbug.mydouyin.tv.core.PluginSettingsWire
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSwitch
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims

internal fun pluginSettingsPasswordPlaceholder(field: PluginSettingFieldWire): String =
    if (field.hasSecret) field.placeholder.ifBlank { "已保存密钥（留空保持不变）" } else field.placeholder

internal fun initialPluginTextDrafts(schema: PluginSettingsWire): Map<String, String> = buildMap {
    schema.sections.forEach { sec ->
        sec.fields.forEach { field ->
            if (field.kind.equals("text", ignoreCase = true)) {
                put(field.key, field.value)
            }
        }
    }
}

internal fun initialPluginPasswordDrafts(schema: PluginSettingsWire): Map<String, String> = buildMap {
    schema.sections.forEach { sec ->
        sec.fields.forEach { field ->
            if (field.kind.equals("password", ignoreCase = true)) {
                put(field.key, "")
            }
        }
    }
}

/**
 * Bundles all current form drafts into an action payload:
 * - Every `text` field carries its current draft (falling back to schema value).
 * - Every `password` field is included ONLY when non-empty so empty submissions preserve saved secrets.
 * - `toggle` and `select` carry their current schema values.
 * - Explicit [extra] entries (e.g. `key`) override defaults.
 */
internal fun collectPluginActionPayload(
    schema: PluginSettingsWire,
    textDrafts: Map<String, String>,
    passwordDrafts: Map<String, String>,
    extra: Map<String, String> = emptyMap(),
): Map<String, String> {
    val out = LinkedHashMap<String, String>()
    schema.sections.forEach { sec ->
        sec.fields.forEach { field ->
            when (field.kind.trim().lowercase()) {
                "text" -> out[field.key] = textDrafts[field.key] ?: field.value
                "password" -> {
                    val secret = passwordDrafts[field.key].orEmpty()
                    if (secret.isNotEmpty()) out[field.key] = secret
                }
                "toggle" -> out[field.key] = field.boolValue.toString()
                "select" -> out[field.key] = field.value
            }
        }
    }
    out.putAll(extra)
    return out
}

private fun statusToneColor(tone: String, ok: Color, warn: Color, err: Color, muted: Color): Color =
    when (tone.trim().lowercase()) {
        "ok", "success" -> ok
        "warn", "warning" -> warn
        "error", "danger" -> err
        else -> muted
    }

/**
 * Touch + TV D-pad friendly declarative plugin settings sheet/dialog.
 * Renders all 6 field kinds (`text`, `password`, `toggle`, `select`, `button`, `list`)
 * plus a TV LAN Remote Web QR companion card for pasting long URLs & passwords from a phone.
 */
@Composable
fun PluginSettingsSheet(vm: AppViewModel) {
    val state = vm.pluginSettings
    if (!state.open) return
    if (LocalIsTv.current) {
        TvPluginSettingsDialog(vm, state)
    } else {
        PhonePluginSettingsSheet(vm, state)
    }
}

// ------------------------------------------------------------------ Phone / Tablet Sheet

@Composable
private fun PhonePluginSettingsSheet(
    vm: AppViewModel,
    state: PluginSettingsState,
) {
    val tokens = MyDouyinColors.current
    val targetMode = state.mode ?: vm.mode
    val schema = state.load.valueOrNull
    val title = schema?.title?.ifBlank { null } ?: "${vm.modeInfo(targetMode).label} 插件设置"

    val textDrafts = remember(targetMode, state.schemaGen) {
        mutableStateMapOf<String, String>().apply {
            if (schema != null) putAll(initialPluginTextDrafts(schema))
        }
    }
    val passwordDrafts = remember(targetMode, state.schemaGen) {
        mutableStateMapOf<String, String>().apply {
            if (schema != null) putAll(initialPluginPasswordDrafts(schema))
        }
    }

    PhoneBottomSheet(
        onDismiss = vm::closePluginSettings,
        detent = 0.88f,
    ) {
        Column(
            Modifier.fillMaxSize().padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(Modifier.weight(1f)) {
                    PhoneText(title, style = PhoneTypography.sheetTitle, color = tokens.textPrimary, maxLines = 1)
                    if (state.busy) {
                        PhoneText("正在应用设置…", style = PhoneTypography.meta, color = LocalAccent.current)
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    PhoneSecondaryButton(
                        label = "刷新",
                        onClick = vm::reloadPluginSettings,
                        leadingIcon = PhoneIcons.Refresh,
                        height = 34.dp,
                    )
                    PhoneSecondaryButton(
                        label = "关闭",
                        onClick = vm::closePluginSettings,
                        height = 34.dp,
                    )
                }
            }

            if (schema != null && schema.status.isNotBlank()) {
                val toneColor = statusToneColor(
                    schema.statusTone,
                    ok = tokens.positive,
                    warn = tokens.warning,
                    err = tokens.danger,
                    muted = tokens.textSecondary,
                )
                PhoneStatusBanner(schema.status, toneColor)
            }
            if (state.notice.isNotBlank()) {
                PhoneStatusBanner(state.notice, LocalAccent.current)
            }
            if (state.error.isNotBlank()) {
                PhoneStatusBanner(state.error, tokens.danger)
            }

            when (val load = state.load) {
                Load.Loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    PhoneText("正在加载插件设置…", style = PhoneTypography.caption, color = tokens.textSecondary)
                }
                is Load.Failed -> Column(
                    Modifier.fillMaxSize(),
                    verticalArrangement = Arrangement.Center,
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    PhoneText(load.error.message, style = PhoneTypography.caption, color = tokens.danger)
                    Spacer(Modifier.height(10.dp))
                    PhonePrimaryButton(label = "重试", onClick = vm::reloadPluginSettings)
                }
                is Load.Ready -> {
                    val ready = load.value
                    if (ready.sections.isEmpty()) {
                        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                            PhoneText("暂无可配置项", style = PhoneTypography.caption, color = tokens.textSecondary)
                        }
                    } else {
                        LazyColumn(
                            Modifier.fillMaxSize().testTag("plugin_settings_list"),
                            contentPadding = PaddingValues(bottom = 24.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            itemsIndexed(ready.sections, key = { i, s -> "${s.id}:$i" }) { _, section ->
                                PhonePluginSettingsSectionCard(
                                    vm = vm,
                                    schema = ready,
                                    section = section,
                                    busy = state.busy,
                                    textDrafts = textDrafts,
                                    passwordDrafts = passwordDrafts,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PhoneStatusBanner(text: String, color: Color) {
    val tokens = MyDouyinColors.current
    Box(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(color.copy(alpha = if (tokens.isDark) 0.16f else 0.10f))
            .border(1.dp, color.copy(alpha = 0.34f), RoundedCornerShape(10.dp))
            .padding(horizontal = 12.dp, vertical = 8.dp),
    ) {
        PhoneText(text, style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium), color = color)
    }
}

@Composable
private fun PhonePluginSettingsSectionCard(
    vm: AppViewModel,
    schema: PluginSettingsWire,
    section: PluginSettingsSectionWire,
    busy: Boolean,
    textDrafts: MutableMap<String, String>,
    passwordDrafts: MutableMap<String, String>,
) {
    val tokens = MyDouyinColors.current
    PhoneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (section.title.isNotBlank() || section.description.isNotBlank()) {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    if (section.title.isNotBlank()) {
                        PhoneText(
                            section.title,
                            style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
                            color = tokens.textPrimary,
                        )
                    }
                    if (section.description.isNotBlank()) {
                        PhoneText(section.description, style = PhoneTypography.meta, color = tokens.textSecondary)
                    }
                }
            }
            section.fields.forEachIndexed { idx, field ->
                if (idx > 0) PhoneHairlineDivider(Modifier.fillMaxWidth())
                PhonePluginSettingFieldView(
                    vm = vm,
                    schema = schema,
                    field = field,
                    busy = busy,
                    textDrafts = textDrafts,
                    passwordDrafts = passwordDrafts,
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PhonePluginSettingFieldView(
    vm: AppViewModel,
    schema: PluginSettingsWire,
    field: PluginSettingFieldWire,
    busy: Boolean,
    textDrafts: MutableMap<String, String>,
    passwordDrafts: MutableMap<String, String>,
) {
    val tokens = MyDouyinColors.current
    val actionId = field.actionId.ifBlank { field.key }
    val label = field.label.ifBlank { field.key }

    when (field.kind.trim().lowercase()) {
        "text", "password" -> {
            val isPassword = field.kind.equals("password", ignoreCase = true)
            val draft = if (isPassword) passwordDrafts[field.key].orEmpty() else textDrafts[field.key] ?: field.value
            val placeholder = if (isPassword) pluginSettingsPasswordPlaceholder(field) else field.placeholder
            val badgeText = field.badge.ifBlank { if (isPassword && field.hasSecret) "已保存" else "" }
            val hasInlineAction = field.buttonLabel.isNotBlank() || field.actionId.isNotBlank()
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PhoneText(label, style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium), color = tokens.textPrimary)
                    if (badgeText.isNotBlank()) {
                        PhoneText(
                            text = badgeText,
                            style = PhoneTypography.meta,
                            color = LocalAccent.current,
                            modifier = Modifier
                                .clip(RoundedCornerShape(6.dp))
                                .background(LocalAccent.current.copy(alpha = 0.14f))
                                .padding(horizontal = 7.dp, vertical = 2.dp),
                        )
                    }
                }
                if (field.description.isNotBlank()) {
                    PhoneText(field.description, style = PhoneTypography.meta, color = tokens.textSecondary)
                }
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PluginOutlinedInput(
                        value = draft,
                        onValueChange = { next ->
                            if (isPassword) passwordDrafts[field.key] = next else textDrafts[field.key] = next
                        },
                        placeholder = placeholder,
                        secret = isPassword,
                        isTv = false,
                        modifier = Modifier.weight(1f).testTag("plugin_field_${field.key}"),
                    )
                    if (hasInlineAction) {
                        PhoneSecondaryButton(
                            label = field.buttonLabel.ifBlank { "保存" },
                            onClick = {
                                if (!busy) {
                                    vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to draft))
                                }
                            },
                            height = 38.dp,
                        )
                    }
                }
            }
        }

        "toggle" -> {
            Row(
                Modifier
                    .fillMaxWidth()
                    .clickable(role = Role.Switch) {
                        if (!busy) {
                            val next = !field.boolValue
                            vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to next.toString()))
                        }
                    }
                    .semantics { toggleableState = ToggleableState(field.boolValue) }
                    .testTag("plugin_toggle_${field.key}"),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f).padding(end = 10.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    PhoneText(label, style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium), color = tokens.textPrimary)
                    if (field.description.isNotBlank()) {
                        PhoneText(field.description, style = PhoneTypography.meta, color = tokens.textSecondary)
                    }
                }
                PhoneSwitch(
                    checked = field.boolValue,
                    onCheckedChange = { next ->
                        if (!busy) {
                            vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to next.toString()))
                        }
                    },
                )
            }
        }

        "select" -> {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PhoneText(label, style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium), color = tokens.textPrimary)
                if (field.description.isNotBlank()) {
                    PhoneText(field.description, style = PhoneTypography.meta, color = tokens.textSecondary)
                }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    field.options.forEach { opt ->
                        PhoneChip(
                            label = opt.label.ifBlank { opt.value },
                            selected = field.value == opt.value,
                            onClick = {
                                if (!busy) {
                                    vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to opt.value))
                                }
                            },
                        )
                    }
                }
            }
        }

        "button" -> {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (field.description.isNotBlank()) {
                    PhoneText(field.description, style = PhoneTypography.meta, color = tokens.textSecondary)
                }
                PhonePrimaryButton(
                    label = if (busy) "处理中…" else field.buttonLabel.ifBlank { label },
                    onClick = {
                        if (!busy) {
                            val payload = collectPluginActionPayload(
                                schema = schema,
                                textDrafts = textDrafts,
                                passwordDrafts = passwordDrafts,
                                extra = mapOf("key" to field.key),
                            )
                            vm.callPluginSettingAction(actionId, payload)
                        }
                    },
                    modifier = Modifier.fillMaxWidth().testTag("plugin_button_${field.key}"),
                )
            }
        }

        "list" -> {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                PhoneText(label, style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium), color = tokens.textPrimary)
                if (field.description.isNotBlank()) {
                    PhoneText(field.description, style = PhoneTypography.meta, color = tokens.textSecondary)
                }
                if (field.items.isEmpty()) {
                    PhoneText("暂无条目", style = PhoneTypography.meta, color = tokens.textTertiary)
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        field.items.forEach { item ->
                            PhonePluginListItemRow(vm, field.key, actionId, item, busy)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PhonePluginListItemRow(
    vm: AppViewModel,
    fieldKey: String,
    actionId: String,
    item: PluginSettingListItemWire,
    busy: Boolean,
) {
    val tokens = MyDouyinColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(tokens.surfaceElevated)
            .border(1.dp, tokens.hairline, RoundedCornerShape(10.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                PhoneText(
                    item.title.ifBlank { item.id },
                    style = PhoneTypography.caption.copy(fontWeight = FontWeight.SemiBold),
                    color = tokens.textPrimary,
                    maxLines = 1,
                )
                if (item.badge.isNotBlank()) {
                    PhoneText(
                        item.badge,
                        style = PhoneTypography.meta,
                        color = LocalAccent.current,
                        modifier = Modifier
                            .clip(RoundedCornerShape(5.dp))
                            .background(LocalAccent.current.copy(alpha = 0.14f))
                            .padding(horizontal = 6.dp, vertical = 1.dp),
                    )
                }
            }
            if (item.subtitle.isNotBlank()) {
                PhoneText(item.subtitle, style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
            }
        }
        if (item.hasToggle) {
            PhoneSwitch(
                checked = item.enabled,
                onCheckedChange = { next ->
                    if (!busy) {
                        vm.callPluginSettingAction(
                            actionId,
                            mapOf(
                                "key" to fieldKey,
                                "item_id" to item.id,
                                "op" to "toggle",
                                "enabled" to next.toString(),
                            ),
                        )
                    }
                },
                modifier = Modifier.testTag("plugin_list_toggle_${item.id}"),
            )
        }
        if (item.removable) {
            PhoneSecondaryButton(
                label = "移除",
                onClick = {
                    if (!busy) {
                        vm.callPluginSettingAction(
                            actionId,
                            mapOf(
                                "key" to fieldKey,
                                "item_id" to item.id,
                                "op" to "remove",
                            ),
                        )
                    }
                },
                height = 32.dp,
                contentColor = tokens.danger,
                modifier = Modifier.testTag("plugin_list_remove_${item.id}"),
            )
        }
    }
}

// ------------------------------------------------------------------ Android TV Dialog

@Composable
private fun TvPluginSettingsDialog(
    vm: AppViewModel,
    state: PluginSettingsState,
) {
    val targetMode = state.mode ?: vm.mode
    val schema = state.load.valueOrNull
    val title = schema?.title?.ifBlank { null } ?: "${vm.modeInfo(targetMode).label} 插件设置"
    val refreshFocus = remember { FocusRequester() }

    val textDrafts = remember(targetMode, state.schemaGen) {
        mutableStateMapOf<String, String>().apply {
            if (schema != null) putAll(initialPluginTextDrafts(schema))
        }
    }
    val passwordDrafts = remember(targetMode, state.schemaGen) {
        mutableStateMapOf<String, String>().apply {
            if (schema != null) putAll(initialPluginPasswordDrafts(schema))
        }
    }

    Dialog(onDismissRequest = vm::closePluginSettings, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        LaunchedEffect(Unit) {
            repeat(3) {
                withFrameNanos { }
                if (runCatching { refreshFocus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
            }
        }
        Box(
            Modifier
                .fillMaxSize(0.92f)
                .background(TvColors.ground, RoundedCornerShape(20.dp))
                .border(1.dp, TvColors.border, RoundedCornerShape(20.dp))
                .onPreviewKeyEvent {
                    if (it.key != Key.Back && it.key != Key.Escape) return@onPreviewKeyEvent false
                    if (it.type == KeyEventType.KeyUp) vm.closePluginSettings()
                    true
                },
        ) {
            Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(title, style = MaterialTheme.typography.headlineSmall, color = TvColors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (state.busy) {
                            Text("正在应用设置…", style = MaterialTheme.typography.bodySmall, color = LocalAccent.current)
                        }
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        PillButton("刷新", vm::reloadPluginSettings, Modifier.focusRequester(refreshFocus))
                        PillButton("关闭", vm::closePluginSettings)
                    }
                }

                if (schema != null && schema.status.isNotBlank()) {
                    val toneColor = statusToneColor(
                        schema.statusTone,
                        ok = TvColors.ok,
                        warn = Color(0xFFF59E0B),
                        err = TvColors.danger,
                        muted = TvColors.textDim,
                    )
                    TvStatusBanner(schema.status, toneColor)
                }
                if (state.notice.isNotBlank()) {
                    TvStatusBanner(state.notice, LocalAccent.current)
                }
                if (state.error.isNotBlank()) {
                    TvStatusBanner(state.error, TvColors.danger)
                }

                when (val load = state.load) {
                    Load.Loading -> Text("正在加载插件设置…", color = TvColors.textDim)
                    is Load.Failed -> SettingRow(load.error.message, "重试", onClick = vm::reloadPluginSettings)
                    is Load.Ready -> {
                        val ready = load.value
                        LazyColumn(
                            Modifier.weight(1f).fillMaxWidth().testTag("plugin_settings_list"),
                            contentPadding = PaddingValues(bottom = 24.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            if (vm.remoteWebUrl.isNotBlank()) {
                                item(key = "tv-remote-qr-helper") {
                                    TvPluginRemoteQrCard(vm.remoteWebUrl)
                                }
                            }
                            if (ready.sections.isEmpty()) {
                                item(key = "empty") {
                                    Text("暂无可配置项", color = TvColors.textDim)
                                }
                            } else {
                                itemsIndexed(ready.sections, key = { i, s -> "${s.id}:$i" }) { _, section ->
                                    TvPluginSettingsSectionCard(
                                        vm = vm,
                                        schema = ready,
                                        section = section,
                                        busy = state.busy,
                                        textDrafts = textDrafts,
                                        passwordDrafts = passwordDrafts,
                                    )
                                }
                            }
                        }
                    }
                }
            }
            ToastHost(vm.toast, Modifier.align(Alignment.BottomCenter))
        }
    }
}

@Composable
private fun TvStatusBanner(text: String, color: Color) {
    Box(
        Modifier
            .fillMaxWidth()
            .background(color.copy(alpha = 0.14f), RoundedCornerShape(10.dp))
            .border(1.dp, color.copy(alpha = 0.36f), RoundedCornerShape(10.dp))
            .padding(horizontal = 14.dp, vertical = 8.dp),
    ) {
        Text(text, style = MaterialTheme.typography.bodyMedium, color = color)
    }
}

@Composable
private fun TvPluginRemoteQrCard(remoteWebUrl: String) {
    Row(
        Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .border(1.dp, TvColors.border, RoundedCornerShape(14.dp))
            .padding(14.dp)
            .testTag("tv_plugin_remote_qr_card"),
        horizontalArrangement = Arrangement.spacedBy(16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text("手机扫码一键输入长地址与密码", style = MaterialTheme.typography.titleSmall, color = TvColors.text)
            Text(
                "手机连同一 Wi-Fi 扫码后，切到「插件设置」粘贴服务器地址与密码，电视端将自动同步刷新。",
                style = MaterialTheme.typography.bodySmall,
                color = TvColors.textDim,
            )
            Text(remoteWebUrl, style = MaterialTheme.typography.labelSmall, color = TvColors.textFaint, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        QrCode(remoteWebUrl, 112.dp)
    }
}

@Composable
private fun TvPluginSettingsSectionCard(
    vm: AppViewModel,
    schema: PluginSettingsWire,
    section: PluginSettingsSectionWire,
    busy: Boolean,
    textDrafts: MutableMap<String, String>,
    passwordDrafts: MutableMap<String, String>,
) {
    Column(
        Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .border(1.dp, TvColors.border, RoundedCornerShape(14.dp))
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (section.title.isNotBlank() || section.description.isNotBlank()) {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                if (section.title.isNotBlank()) {
                    Text(section.title, style = MaterialTheme.typography.titleMedium, color = TvColors.text)
                }
                if (section.description.isNotBlank()) {
                    Text(section.description, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                }
            }
        }
        section.fields.forEach { field ->
            TvPluginSettingFieldView(
                vm = vm,
                schema = schema,
                field = field,
                busy = busy,
                textDrafts = textDrafts,
                passwordDrafts = passwordDrafts,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TvPluginSettingFieldView(
    vm: AppViewModel,
    schema: PluginSettingsWire,
    field: PluginSettingFieldWire,
    busy: Boolean,
    textDrafts: MutableMap<String, String>,
    passwordDrafts: MutableMap<String, String>,
) {
    val actionId = field.actionId.ifBlank { field.key }
    val label = field.label.ifBlank { field.key }

    when (field.kind.trim().lowercase()) {
        "text", "password" -> {
            val isPassword = field.kind.equals("password", ignoreCase = true)
            val draft = if (isPassword) passwordDrafts[field.key].orEmpty() else textDrafts[field.key] ?: field.value
            val placeholder = if (isPassword) pluginSettingsPasswordPlaceholder(field) else field.placeholder
            val badgeText = field.badge.ifBlank { if (isPassword && field.hasSecret) "已保存" else "" }
            val hasInlineAction = field.buttonLabel.isNotBlank() || field.actionId.isNotBlank()
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.text)
                    if (badgeText.isNotBlank()) {
                        Text(
                            badgeText,
                            style = MaterialTheme.typography.labelSmall,
                            color = LocalAccent.current,
                            modifier = Modifier
                                .background(LocalAccent.current.copy(alpha = 0.16f), RoundedCornerShape(6.dp))
                                .padding(horizontal = 8.dp, vertical = 2.dp),
                        )
                    }
                }
                if (field.description.isNotBlank()) {
                    Text(field.description, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                }
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PluginOutlinedInput(
                        value = draft,
                        onValueChange = { next ->
                            if (isPassword) passwordDrafts[field.key] = next else textDrafts[field.key] = next
                        },
                        placeholder = placeholder,
                        secret = isPassword,
                        isTv = true,
                        modifier = Modifier.weight(1f).testTag("plugin_field_${field.key}"),
                    )
                    if (hasInlineAction) {
                        PillButton(
                            text = field.buttonLabel.ifBlank { "保存" },
                            onClick = {
                                if (!busy) {
                                    vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to draft))
                                }
                            },
                        )
                    }
                }
            }
        }

        "toggle" -> {
            var focused by remember { mutableStateOf(false) }
            TvSurface(
                onClick = {
                    if (!busy) {
                        val next = !field.boolValue
                        vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to next.toString()))
                    }
                },
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics { toggleableState = ToggleableState(field.boolValue) }
                    .testTag("plugin_toggle_${field.key}"),
                focusScale = 1.0f,
                onFocus = { focused = it },
            ) {
                Row(
                    Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    val textColor = if (focused) TvColors.focusText else TvColors.text
                    Column(Modifier.weight(1f).padding(end = 12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(label, style = MaterialTheme.typography.bodyMedium, color = textColor)
                        if (field.description.isNotBlank()) {
                            Text(field.description, style = MaterialTheme.typography.bodySmall, color = if (focused) textColor else TvColors.textDim)
                        }
                    }
                    PhoneSwitch(
                        checked = field.boolValue,
                        onCheckedChange = { next ->
                            if (!busy) {
                                vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to next.toString()))
                            }
                        },
                    )
                }
            }
        }

        "select" -> {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.text)
                if (field.description.isNotBlank()) {
                    Text(field.description, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    field.options.forEach { opt ->
                        PillButton(
                            text = opt.label.ifBlank { opt.value },
                            onClick = {
                                if (!busy) {
                                    vm.callPluginSettingAction(actionId, mapOf("key" to field.key, "value" to opt.value))
                                }
                            },
                            selected = field.value == opt.value,
                        )
                    }
                }
            }
        }

        "button" -> {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (field.description.isNotBlank()) {
                    Text(field.description, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                }
                PillButton(
                    text = if (busy) "处理中…" else field.buttonLabel.ifBlank { label },
                    onClick = {
                        if (!busy) {
                            val payload = collectPluginActionPayload(
                                schema = schema,
                                textDrafts = textDrafts,
                                passwordDrafts = passwordDrafts,
                                extra = mapOf("key" to field.key),
                            )
                            vm.callPluginSettingAction(actionId, payload)
                        }
                    },
                    selected = true,
                    modifier = Modifier.testTag("plugin_button_${field.key}"),
                )
            }
        }

        "list" -> {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.text)
                if (field.description.isNotBlank()) {
                    Text(field.description, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                }
                if (field.items.isEmpty()) {
                    Text("暂无条目", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        field.items.forEach { item ->
                            TvPluginListItemRow(vm, field.key, actionId, item, busy)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TvPluginListItemRow(
    vm: AppViewModel,
    fieldKey: String,
    actionId: String,
    item: PluginSettingListItemWire,
    busy: Boolean,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .background(TvColors.surfaceHigh, RoundedCornerShape(10.dp))
            .border(1.dp, TvColors.border, RoundedCornerShape(10.dp))
            .padding(horizontal = 14.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(item.title.ifBlank { item.id }, style = MaterialTheme.typography.bodyMedium, color = TvColors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (item.badge.isNotBlank()) {
                    Text(
                        item.badge,
                        style = MaterialTheme.typography.labelSmall,
                        color = LocalAccent.current,
                        modifier = Modifier
                            .background(LocalAccent.current.copy(alpha = 0.16f), RoundedCornerShape(6.dp))
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            }
            if (item.subtitle.isNotBlank()) {
                Text(item.subtitle, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        if (item.hasToggle) {
            PillButton(
                text = if (item.enabled) "已启用" else "已停用",
                onClick = {
                    if (!busy) {
                        vm.callPluginSettingAction(
                            actionId,
                            mapOf(
                                "key" to fieldKey,
                                "item_id" to item.id,
                                "op" to "toggle",
                                "enabled" to (!item.enabled).toString(),
                            ),
                        )
                    }
                },
                selected = item.enabled,
                modifier = Modifier.testTag("plugin_list_toggle_${item.id}"),
            )
        }
        if (item.removable) {
            PillButton(
                text = "移除",
                onClick = {
                    if (!busy) {
                        vm.callPluginSettingAction(
                            actionId,
                            mapOf(
                                "key" to fieldKey,
                                "item_id" to item.id,
                                "op" to "remove",
                            ),
                        )
                    }
                },
                modifier = Modifier.testTag("plugin_list_remove_${item.id}"),
            )
        }
    }
}

// ------------------------------------------------------------------ Shared Outlined Input (Touch & TV Focus Ring)

@Composable
private fun PluginOutlinedInput(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    secret: Boolean,
    isTv: Boolean,
    modifier: Modifier = Modifier,
) {
    var focused by remember { mutableStateOf(false) }
    val tokens = MyDouyinColors.current
    val bgColor = if (isTv) TvColors.surfaceHigh else tokens.surfaceElevated
    val borderColor = when {
        focused && isTv -> TvColors.focusRing
        focused -> LocalAccent.current
        isTv -> TvColors.border
        else -> tokens.hairline
    }
    val borderWidth = if (focused) (if (isTv) TvDims.focusBorder else 1.5.dp) else 1.dp
    val textColor = if (isTv) TvColors.text else tokens.textPrimary
    val hintColor = if (isTv) TvColors.textFaint else tokens.textTertiary

    Box(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(bgColor)
            .border(borderWidth, borderColor, RoundedCornerShape(10.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        BasicTextField(
            value = value,
            onValueChange = { onValueChange(it.take(1024)) },
            singleLine = true,
            textStyle = TextStyle(color = textColor, fontSize = 14.sp),
            cursorBrush = SolidColor(LocalAccent.current),
            visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(
                keyboardType = if (secret) KeyboardType.Password else KeyboardType.Text,
                imeAction = ImeAction.Done,
                autoCorrectEnabled = false,
            ),
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 22.dp)
                .onFocusChanged { focused = it.isFocused },
            decorationBox = { inner ->
                Box(contentAlignment = Alignment.CenterStart) {
                    if (value.isEmpty() && placeholder.isNotEmpty()) {
                        Text(placeholder, style = MaterialTheme.typography.bodySmall, color = hintColor, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    inner()
                }
            },
        )
    }
}
