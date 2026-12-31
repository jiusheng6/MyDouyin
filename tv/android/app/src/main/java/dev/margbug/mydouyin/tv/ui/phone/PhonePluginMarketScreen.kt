package dev.margbug.mydouyin.tv.ui.phone

import android.content.ActivityNotFoundException
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.CreateDocument
import androidx.activity.result.contract.ActivityResultContracts.OpenDocument
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.core.CAP_SETTINGS
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PluginMarketItem
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.DocumentBody
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSearchBar
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString

private fun parseAccent(hex: String): Color? =
    runCatching { Color(android.graphics.Color.parseColor(if (hex.startsWith("#")) hex else "#$hex")) }.getOrNull()

/** 设置 → 插件市场 (iOS `PluginMarketViewController`). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun PhonePluginMarketScreen(vm: AppViewModel, onBack: () -> Unit) {
    val tokens = MyDouyinColors.current
    val scope = rememberCoroutineScope()
    val store = remember { PluginMarketStore(vm.client, scope, notify = { vm.showToast(it) }, onModesChanged = vm::reloadModes) }
    var query by rememberSaveable { mutableStateOf("") }
    var filter by rememberSaveable { mutableStateOf(PluginFilter.ALL) }
    val resolver = LocalContext.current.contentResolver
    val file = rememberLauncherForActivityResult(OpenDocument()) { uri -> uri?.let { store.installFile(DocumentBody(resolver, it)) } }
    var confirmUninstall by remember { mutableStateOf<List<PluginMarketItem>>(emptyList()) }
    var showSources by rememberSaveable { mutableStateOf(false) }
    val sources = vm.settings.pluginMarketURLs
    fun addSources(text: String): Boolean {
        val found = marketUrlsIn(text)
        if (found.isEmpty()) vm.showToast("没有找到 http(s) 开头的订阅链接")
        else vm.setPluginMarketUrls((sources + found).distinct()) { store.refresh() }
        return found.isNotEmpty()
    }
    val importFile = rememberLauncherForActivityResult(OpenDocument()) { uri ->
        if (uri != null) scope.launch {
            withContext(Dispatchers.IO) { runCatching { resolver.openInputStream(uri)!!.use { it.readBytes().decodeToString() } } }
                .fold(::addSources) { vm.showToast("读取订阅文件失败") }
        }
    }
    val exportFile = rememberLauncherForActivityResult(CreateDocument("application/json")) { uri ->
        if (uri != null) scope.launch {
            val json = CoreJson.encodeToString(mapOf("pluginMarketURLs" to sources))
            val saved = withContext(Dispatchers.IO) { runCatching { resolver.openOutputStream(uri, "wt")!!.use { it.write(json.toByteArray()) } }.isSuccess }
            vm.showToast(if (saved) "已导出 ${sources.size} 个插件订阅" else "导出订阅失败")
        }
    }
    fun pick(launch: () -> Unit) = try {
        launch()
    } catch (_: ActivityNotFoundException) {
        vm.showToast("未找到系统文件选择器，请先安装文件管理器")
    }

    LaunchedEffect(store) { store.refresh() }

    Column(Modifier.fillMaxSize().background(tokens.canvas)) {
        SettingsSubpageHeader(title = "插件市场", onBack = onBack)
        PhonePullToRefreshBox(
            refreshing = store.refreshing,
            onRefresh = store::refresh,
            modifier = Modifier.fillMaxSize(),
        ) {
            LazyColumn(
                modifier = Modifier.fillMaxSize().padding(bottom = phoneListBottomPadding()),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                item(key = "search") {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        PhoneSearchBar(value = query, onValueChange = { query = it }, placeholder = "搜索插件名称、作者或功能")
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            PluginFilter.entries.forEach { f ->
                                PhoneChip(label = f.label, selected = filter == f, onClick = { filter = f })
                            }
                        }
                        val installing = LOCAL_FILE in store.busy
                        PhoneSecondaryButton(
                            label = if (installing) "正在安装…" else "从本地文件安装（.zip）",
                            onClick = {
                                if (!installing) pick { file.launch(arrayOf("*/*")) } // file managers do not know .mdp
                            },
                            leadingIcon = PhoneIcons.Plus,
                            height = 38.dp,
                        )
                        val updates = store.load.valueOrNull.orEmpty().inBatch(PluginState.UPDATE_AVAILABLE)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            PhoneSecondaryButton(
                                label = if (sources.isEmpty()) "插件订阅" else "插件订阅（${sources.size}）",
                                onClick = { showSources = !showSources }, height = 38.dp,
                            )
                            if (updates.isNotEmpty()) PhonePrimaryButton(label = "更新全部（${updates.size}）", onClick = { store.installAll(updates) }, height = 38.dp)
                        }
                        if (showSources) MarketSources(
                            sources = sources,
                            plugins = store.load.valueOrNull.orEmpty(),
                            warning = store.warning,
                            onAdd = ::addSources,
                            onRemove = { url -> vm.setPluginMarketUrls(sources - url) { store.refresh() } },
                            onInstall = store::installAll,
                            onUninstall = { confirmUninstall = it },
                            onImport = { pick { importFile.launch(arrayOf("*/*")) } },
                            onExport = { pick { exportFile.launch("mydouyin-plugin-sources.json") } },
                        )
                    }
                }
                when (val load = store.load) {
                    Load.Loading -> item(key = "loading") { MarketStatus("正在加载插件市场…") }
                    is Load.Failed -> item(key = "failed") {
                        MarketStatus("插件市场加载失败", load.error.message) {
                            PhonePrimaryButton(label = "重试", onClick = store::refresh, height = 38.dp)
                        }
                    }
                    is Load.Ready -> {
                        val shown = filterPlugins(load.value, query, filter)
                        if (shown.isEmpty()) {
                            item(key = "empty") {
                                MarketStatus(
                                    if (load.value.isEmpty()) "插件市场暂时没有插件" else "没有符合条件的插件",
                                    if (load.value.isEmpty()) "下拉可重新加载" else "换个关键词或筛选试试",
                                )
                            }
                        }
                        items(shown, key = { it.id }) { item ->
                            PluginMarketCard(
                                vm = vm,
                                item = item,
                                busy = item.id in store.busy,
                                onInstall = { store.install(item) },
                                onUninstall = { confirmUninstall = listOf(item) },
                            )
                        }
                    }
                }
                item(key = "footer") {
                    PhoneText(
                        "插件在内核里运行，安装后出现在模式切换面板里。切到支持 AI 找片的插件（如懂片帝）后，搜索页可选「AI 找片」。本地插件用的是和电脑上一样的 .zip 包，只装你信任的来源；也可以在电脑上装好，再用客厅伴侣同步过来。",
                        style = PhoneTypography.meta,
                        color = tokens.textTertiary,
                        modifier = Modifier.padding(horizontal = 4.dp),
                    )
                }
            }
        }
    }

    if (confirmUninstall.isNotEmpty()) {
        val items = confirmUninstall
        PhoneRootSheet {
            UninstallSheet(
                title = if (items.size == 1) "卸载「${items[0].label}」？" else "卸载这 ${items.size} 个插件？",
                detail = if (items.size == 1) "" else items.joinToString("、") { it.label } + "。",
                onDismiss = { confirmUninstall = emptyList() },
                onConfirm = { if (items.size == 1) store.uninstall(items[0]) else store.uninstallAll(items) },
            )
        }
    }
}

/** Asks before plugins are uninstalled, from the market or 切换平台's trash (#1908). */
@Composable
internal fun UninstallSheet(title: String, detail: String, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    val tokens = MyDouyinColors.current
    PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Column(
            Modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, top = 6.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            PhoneText(title, style = PhoneTypography.sheetTitle)
            PhoneText(
                detail + "对应的模式会从切换面板消失。市场里的插件可以随时重装，本地插件要重新导入。",
                style = PhoneTypography.caption,
                color = tokens.textSecondary,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PhoneSecondaryButton(label = "取消", onClick = { sheet.dismiss() }, modifier = Modifier.weight(1f), height = 44.dp)
                PhonePrimaryButton(
                    label = "卸载",
                    onClick = { sheet.dismiss(onConfirm) },
                    modifier = Modifier.weight(1f),
                    accent = tokens.danger,
                    onAccent = Color.White,
                )
            }
        }
    }
}

/** 插件订阅 (#1828): the user's own market indexes, each with what it carries and one tap for all of it. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MarketSources(
    sources: List<String>,
    plugins: List<PluginMarketItem>,
    warning: String,
    onAdd: (String) -> Boolean,
    onRemove: (String) -> Unit,
    onInstall: (List<PluginMarketItem>) -> Unit,
    onUninstall: (List<PluginMarketItem>) -> Unit,
    onImport: () -> Unit,
    onExport: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    var draft by rememberSaveable { mutableStateOf("") }
    fun add() { if (onAdd(draft)) draft = "" }
    PhoneCard(modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(MyDouyinRadius.group)) {
        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            SettingsTextField(draft, { draft = it }, "插件市场 index.json 链接", ::add, Modifier.fillMaxWidth())
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                PhonePrimaryButton(label = "添加订阅", onClick = ::add, height = 36.dp)
                PhoneSecondaryButton(label = "导入", onClick = onImport, height = 36.dp)
                if (sources.isNotEmpty()) PhoneSecondaryButton(label = "导出", onClick = onExport, height = 36.dp)
            }
            if (warning.isNotEmpty()) PhoneText("有来源读取失败：$warning", style = PhoneTypography.meta, color = tokens.danger)
            sources.forEach { url ->
                val carried = plugins.filter { it.source == url }
                val fresh = carried.inBatch(PluginState.NOT_INSTALLED)
                val updates = carried.inBatch(PluginState.UPDATE_AVAILABLE)
                val installed = carried.filter { it.pluginState != PluginState.NOT_INSTALLED && !it.replacesOfficial }
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    PhoneText(url, style = PhoneTypography.caption)
                    PhoneText("${carried.size} 个插件 · 已安装 ${installed.size}", style = PhoneTypography.meta, color = tokens.textTertiary)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        if (fresh.isNotEmpty()) PhoneSecondaryButton(label = "安装全部（${fresh.size}）", onClick = { onInstall(fresh) }, height = 34.dp)
                        if (updates.isNotEmpty()) PhoneSecondaryButton(label = "更新（${updates.size}）", onClick = { onInstall(updates) }, height = 34.dp)
                        if (installed.isNotEmpty()) PhoneSecondaryButton(label = "卸载全部（${installed.size}）", onClick = { onUninstall(installed) }, height = 34.dp, contentColor = tokens.danger)
                        PhoneSecondaryButton(label = "移除订阅", onClick = { onRemove(url) }, height = 34.dp)
                    }
                }
            }
            PhoneText("订阅里的插件由第三方提供，只添加你信任的链接。移除订阅不会卸载已装的插件。", style = PhoneTypography.meta, color = tokens.textTertiary)
        }
    }
}

@Composable
private fun MarketStatus(title: String, detail: String? = null, action: (@Composable () -> Unit)? = null) {
    val tokens = MyDouyinColors.current
    Column(
        Modifier.fillMaxWidth().padding(vertical = 28.dp, horizontal = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        PhoneText(title, style = PhoneTypography.label, color = tokens.textSecondary)
        if (!detail.isNullOrEmpty()) PhoneText(detail, style = PhoneTypography.meta, color = tokens.textTertiary)
        action?.invoke()
    }
}

/** One entry: icon, full name (never truncated), status, description, author and capability chips, then its action. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PluginMarketCard(
    vm: AppViewModel,
    item: PluginMarketItem,
    busy: Boolean,
    onInstall: () -> Unit,
    onUninstall: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val accent = parseAccent(item.accentColor) ?: LocalAccent.current
    val mode = Mode.fromId(item.id)?.takeIf { m -> vm.modes.any { it.id == m } }
    val state = item.pluginState
    val statusColor = when (state) {
        PluginState.NOT_INSTALLED -> tokens.textTertiary
        PluginState.INSTALLED -> tokens.positive
        PluginState.UPDATE_AVAILABLE -> accent
    }
    PhoneCard(modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(MyDouyinRadius.group)) {
        Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                if (mode != null) {
                    ModeIcon(mode, vm.modeInfo(mode), vm.client?.endpoint?.apiBaseUrl, Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)))
                } else {
                    Box(
                        Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)).background(accent),
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneText(item.label.take(1), style = PhoneTypography.sectionTitle, color = Color.White)
                    }
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    PhoneText(item.label, style = PhoneTypography.label.copy(fontSize = 16.sp, fontWeight = FontWeight.SemiBold))
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        MarketPill(item.statusLabel, statusColor)
                        if (item.official) MarketPill("官方", accent)
                        if (item.source.isNotEmpty()) MarketPill(if (item.replacesOfficial) "订阅 · 会替换官方版" else "订阅", if (item.replacesOfficial) tokens.danger else tokens.textSecondary)
                    }
                }
            }
            if (item.description.isNotEmpty()) {
                PhoneText(item.description, style = PhoneTypography.caption, color = tokens.textSecondary)
            }
            val chips = pluginCapabilityLabels(item.capabilities)
            if (item.author.isNotEmpty() || chips.isNotEmpty()) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (item.author.isNotEmpty()) {
                        PhoneText("作者 ${item.author}", style = PhoneTypography.meta, color = tokens.textTertiary, modifier = Modifier.padding(vertical = 3.dp))
                    }
                    chips.forEach { MarketPill(it, tokens.textSecondary, outlined = true) }
                }
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                when {
                    busy -> {
                        MarketSpinner(accent, 18.dp)
                        PhoneText(
                            if (state == PluginState.NOT_INSTALLED) "正在安装…" else "处理中…",
                            style = PhoneTypography.label,
                            color = accent,
                        )
                    }
                    state == PluginState.NOT_INSTALLED ->
                        PhonePrimaryButton(label = PluginAction.INSTALL.label, onClick = onInstall, accent = accent, height = 36.dp)
                    state == PluginState.UPDATE_AVAILABLE -> {
                        PhonePrimaryButton(label = PluginAction.UPDATE.label, onClick = onInstall, accent = accent, height = 36.dp)
                        if (item.capabilities.any { it.equals(CAP_SETTINGS, ignoreCase = true) }) {
                            PhoneSecondaryButton(
                                label = "插件设置",
                                onClick = { Mode.fromId(item.id)?.let(vm::openPluginSettings) },
                                height = 36.dp,
                            )
                        }
                        PhoneSecondaryButton(label = PluginAction.UNINSTALL.label, onClick = onUninstall, height = 36.dp, contentColor = tokens.danger)
                    }
                    else -> {
                        PhoneText("已安装", style = PhoneTypography.label, color = tokens.positive, modifier = Modifier.weight(1f))
                        if (item.capabilities.any { it.equals(CAP_SETTINGS, ignoreCase = true) }) {
                            PhoneSecondaryButton(
                                label = "插件设置",
                                onClick = { Mode.fromId(item.id)?.let(vm::openPluginSettings) },
                                height = 36.dp,
                            )
                        }
                        PhoneSecondaryButton(label = PluginAction.UNINSTALL.label, onClick = onUninstall, height = 36.dp, contentColor = tokens.danger)
                    }
                }
            }
        }
    }
}

@Composable
private fun MarketPill(text: String, color: Color, outlined: Boolean = false) {
    val tokens = MyDouyinColors.current
    val shape = RoundedCornerShape(MyDouyinRadius.badge)
    PhoneText(
        text,
        style = PhoneTypography.badge,
        color = color,
        modifier = Modifier
            .clip(shape)
            .then(
                if (outlined) Modifier.background(tokens.surfaceElevated).border(1.dp, tokens.hairline, shape)
                else Modifier.background(color.copy(alpha = if (tokens.isDark) 0.18f else 0.12f)),
            )
            .padding(horizontal = 7.dp, vertical = 3.dp),
    )
}

@Composable
private fun MarketSpinner(color: Color, size: Dp) {
    val spin = rememberInfiniteTransition(label = "pluginBusy")
    val angle by spin.animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing)), label = "pluginBusyAngle")
    Canvas(Modifier.size(size).graphicsLayer { rotationZ = angle }.semantics { contentDescription = "处理中" }) {
        drawArc(color, startAngle = -90f, sweepAngle = 280f, useCenter = false, style = Stroke(width = 2.2.dp.toPx(), cap = StrokeCap.Round))
    }
}
