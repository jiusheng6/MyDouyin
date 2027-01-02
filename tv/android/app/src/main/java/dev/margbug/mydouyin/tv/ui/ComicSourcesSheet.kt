package dev.margbug.mydouyin.tv.ui

import android.annotation.SuppressLint
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Build
import android.util.Base64
import android.view.View
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.Image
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
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.DialogProperties
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.ComicPromptReply
import dev.margbug.mydouyin.tv.core.ComicPromptRequest
import dev.margbug.mydouyin.tv.core.ComicRepoSubscription
import dev.margbug.mydouyin.tv.core.ComicSettingField
import dev.margbug.mydouyin.tv.core.ComicSourceMeta
import dev.margbug.mydouyin.tv.core.ComicSourcesPayload
import dev.margbug.mydouyin.tv.core.configureReverseWebView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSwitch
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

private enum class ComicSourcesTab(val label: String) {
    INSTALLED("已装漫源"),
    REPOS("漫源仓库"),
    DIRECT("添加地址"),
}

internal enum class ComicNetworkMode(val id: String, val label: String) {
    GLOBAL("global", "跟随全局"),
    DIRECT("direct", "直连"),
    CUSTOM("custom", "自定义代理"),
    ;

    companion object {
        fun fromWire(raw: String?): ComicNetworkMode = when (raw?.trim()?.lowercase()) {
            "direct" -> DIRECT
            "custom" -> CUSTOM
            else -> GLOBAL
        }
    }
}

internal fun defaultComicWebUrl(src: ComicSourceMeta): String =
    src.webLoginUrl.trim().ifEmpty { src.siteUrl.trim() }

private val NON_HTTP_SCHEME_RE = Regex("^[a-zA-Z][a-zA-Z0-9+.-]*:(?![0-9])")

internal fun normalizeComicWebUrl(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) return ""
    val lower = trimmed.lowercase()
    val candidate = when {
        lower.startsWith("http://") || lower.startsWith("https://") -> trimmed
        "://" in trimmed || NON_HTTP_SCHEME_RE.containsMatchIn(trimmed) -> return ""
        else -> "https://$trimmed"
    }
    val parsed = candidate.toHttpUrlOrNull() ?: return ""
    val scheme = parsed.scheme.lowercase()
    return if (scheme == "http" || scheme == "https") parsed.toString() else ""
}

private val COMIC_TWO_PART_TLDS = setOf(
    "co.jp", "ne.jp", "or.jp", "ac.jp",
    "co.uk", "org.uk", "ac.uk",
    "com.cn", "net.cn", "org.cn", "gov.cn", "edu.cn",
    "com.tw", "org.tw", "net.tw",
    "com.hk", "org.hk", "net.hk",
    "com.au", "net.au", "org.au",
    "co.kr", "or.kr",
    "com.br", "com.sg",
)

internal fun comicRootDomainHost(host: String): String? {
    val clean = host.trim().trimEnd('.').lowercase()
    if (clean.isEmpty() || clean == "localhost" || clean.contains(':') || clean.all { it.isDigit() || it == '.' }) {
        return null
    }
    val parts = clean.split('.').filter { it.isNotEmpty() }
    if (parts.size <= 2) return clean
    val lastTwo = "${parts[parts.size - 2]}.${parts[parts.size - 1]}"
    return if (lastTwo in COMIC_TWO_PART_TLDS && parts.size >= 3) {
        parts.takeLast(3).joinToString(".")
    } else {
        lastTwo
    }
}

internal fun comicCookieCandidateUrls(
    currentUrl: String,
    startUrl: String = "",
    siteUrl: String = "",
): List<String> {
    val result = LinkedHashSet<String>()
    fun addUrl(raw: String) {
        val parsed = raw.trim().toHttpUrlOrNull() ?: return
        val scheme = parsed.scheme.lowercase()
        if (scheme != "http" && scheme != "https") return
        val root = comicRootDomainHost(parsed.host)
        if (root != null && root != parsed.host.lowercase()) {
            result += "$scheme://$root/"
        }
        val portSuffix = if ((scheme == "https" && parsed.port == 443) || (scheme == "http" && parsed.port == 80)) {
            ""
        } else {
            ":${parsed.port}"
        }
        result += "$scheme://${parsed.host}$portSuffix/"
        result += parsed.toString()
    }
    addUrl(siteUrl)
    addUrl(startUrl)
    addUrl(currentUrl)
    return result.toList()
}

internal fun collectComicCookiesForUrl(
    currentUrl: String,
    startUrl: String = "",
    siteUrl: String = "",
    getCookie: (String) -> String?,
): String {
    val merged = LinkedHashMap<String, String>()
    for (candidate in comicCookieCandidateUrls(currentUrl, startUrl, siteUrl)) {
        val raw = runCatching { getCookie(candidate) }.getOrNull().orEmpty()
        for (part in raw.split(';')) {
            val trimmed = part.trim()
            val eq = trimmed.indexOf('=')
            if (eq > 0) {
                val name = trimmed.substring(0, eq).trim()
                if (name.isNotEmpty()) merged[name] = trimmed
            }
        }
    }
    return merged.values.joinToString("; ")
}

internal fun decodeDataUrlBase64(
    dataUrl: String,
    decoder: (String) -> ByteArray = { Base64.decode(it, Base64.DEFAULT) },
): ByteArray? {
    val trimmed = dataUrl.trim()
    if (trimmed.isEmpty()) return null
    val comma = trimmed.indexOf(',')
    if (comma < 0) return null
    val header = trimmed.substring(0, comma)
    if (!header.startsWith("data:image/", ignoreCase = true) || !header.contains(";base64", ignoreCase = true)) {
        return null
    }
    val payload = trimmed.substring(comma + 1).trim()
    if (payload.isEmpty()) return null
    return runCatching { decoder(payload) }
        .getOrNull()
        ?.takeIf { it.isNotEmpty() }
}

internal fun decodeDataUrlBitmap(dataUrl: String): Bitmap? {
    val bytes = decodeDataUrlBase64(dataUrl) ?: return null
    return runCatching { BitmapFactory.decodeByteArray(bytes, 0, bytes.size) }.getOrNull()
}

/**
 * Comic Sources Manager (Venera `index.json` repos, `.js` source install, enable/disable, allowLocal,
 * per-source network routing, dynamic `settingsSchema` editor, WebView Cloudflare/login cookie import,
 * interactive source prompt dialogs, source account login/cookie/logout, and shelf update check).
 * Renders as a [PhoneBottomSheet] on Phone/Tablet and a focusable [Dialog] on Android TV.
 */
@Composable
fun ComicSourcesSheet(vm: AppViewModel) {
    val state = vm.comicSources
    if (!state.open) return
    var webViewTarget by remember { mutableStateOf<Pair<ComicSourceMeta, String>?>(null) }
    val openWebView: (ComicSourceMeta, String) -> Unit = { src, url ->
        webViewTarget = src to url
    }
    if (LocalIsTv.current) {
        TvComicSourcesDialog(vm, state, openWebView)
    } else {
        PhoneComicSourcesSheet(vm, state, openWebView)
    }
    webViewTarget?.let { (src, url) ->
        ComicWebViewDialog(
            src = src,
            startUrl = url,
            onDismiss = { webViewTarget = null },
            onEmptyCookie = { vm.showToast("未检测到网页 Cookie，请先完成验证或登录") },
            onImport = { cookie, finalUrl, ua ->
                vm.authComicSource(
                    key = src.key,
                    action = "webview",
                    cookie = cookie,
                    url = finalUrl,
                    userAgent = ua,
                )
                webViewTarget = null
            },
        )
    }
    state.activePrompt?.let { prompt ->
        ComicPromptDialog(
            prompt = prompt,
            submitting = state.promptSubmitting,
            onSubmit = { reply -> vm.respondComicPrompt(prompt.id, reply) },
        )
    }
}

private fun JsonElement?.asSettingText(): String =
    runCatching { this?.jsonPrimitive?.contentOrNull }.getOrNull().orEmpty()

private fun JsonElement?.asSettingBool(): Boolean =
    runCatching { this?.jsonPrimitive?.booleanOrNull }.getOrNull()
        ?: asSettingText().equals("true", ignoreCase = true)

// ------------------------------------------------------------------ Phone / Tablet Sheet

@Composable
private fun PhoneComicSourcesSheet(
    vm: AppViewModel,
    state: ComicSourcesState,
    onOpenWebView: (ComicSourceMeta, String) -> Unit,
) {
    val tokens = MyDouyinColors.current
    var activeTab by rememberSaveable { mutableStateOf(ComicSourcesTab.INSTALLED) }
    var repoUrl by rememberSaveable { mutableStateOf("") }
    var sourceUrl by rememberSaveable { mutableStateOf("") }
    var sourceAllowLocal by rememberSaveable { mutableStateOf(false) }

    PhoneBottomSheet(
        onDismiss = vm::closeComicSources,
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
                    PhoneText("漫源管理", style = PhoneTypography.sheetTitle, color = tokens.textPrimary)
                    PhoneText("订阅 Venera index.json 仓库或安装 .js 漫源", style = PhoneTypography.meta, color = tokens.textSecondary)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    PhoneSecondaryButton(
                        label = if (state.checkingShelf) "检查中…" else "检查书架更新",
                        onClick = vm::checkComicShelfUpdates,
                        height = 34.dp,
                    )
                    PhoneSecondaryButton(
                        label = "刷新",
                        onClick = vm::refreshComicSources,
                        leadingIcon = PhoneIcons.Refresh,
                        height = 34.dp,
                    )
                }
            }

            if (state.shelfChecked) {
                val updated = state.shelfUpdates.filter { it.hasUpdate }
                PhoneCard(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        PhoneText(
                            text = if (updated.isEmpty()) "书架检查完成：暂无漫画更新" else "发现 ${updated.size} 部漫画有更新",
                            style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
                            color = if (updated.isEmpty()) tokens.textSecondary else LocalAccent.current,
                        )
                        updated.take(5).forEach { item ->
                            PhoneText(
                                text = "• ${item.title}" + item.latestUpdateTime.takeIf { it.isNotBlank() }?.let { " ($it)" }.orEmpty(),
                                style = PhoneTypography.meta,
                                color = tokens.textPrimary,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }

            PhoneSegmentedControl(
                items = ComicSourcesTab.entries,
                selected = activeTab,
                label = { it.label },
                onSelect = { activeTab = it },
                modifier = Modifier.fillMaxWidth(),
            )

            when (val load = state.load) {
                Load.Loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    PhoneText("正在加载漫源…", style = PhoneTypography.caption, color = tokens.textSecondary)
                }
                is Load.Failed -> Column(
                    Modifier.fillMaxSize(),
                    verticalArrangement = Arrangement.Center,
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    PhoneText(load.error.message, style = PhoneTypography.caption, color = tokens.danger)
                    Spacer(Modifier.height(10.dp))
                    PhonePrimaryButton(label = "重试", onClick = vm::refreshComicSources)
                }
                is Load.Ready -> {
                    val payload = load.value
                    when (activeTab) {
                        ComicSourcesTab.INSTALLED -> PhoneInstalledSourcesList(vm, state, payload, onOpenWebView)
                        ComicSourcesTab.REPOS -> PhoneReposList(
                            vm = vm,
                            state = state,
                            payload = payload,
                            repoUrl = repoUrl,
                            onRepoUrlChange = { repoUrl = it },
                        )
                        ComicSourcesTab.DIRECT -> PhoneDirectInstallPane(
                            vm = vm,
                            busy = state.busy,
                            repoUrl = repoUrl,
                            onRepoUrlChange = { repoUrl = it },
                            sourceUrl = sourceUrl,
                            onSourceUrlChange = { sourceUrl = it },
                            allowLocal = sourceAllowLocal,
                            onAllowLocalChange = { sourceAllowLocal = it },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun PhoneInstalledSourcesList(
    vm: AppViewModel,
    state: ComicSourcesState,
    payload: ComicSourcesPayload,
    onOpenWebView: (ComicSourceMeta, String) -> Unit,
) {
    val tokens = MyDouyinColors.current
    if (payload.sources.isEmpty()) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            PhoneText(
                "尚未安装任何漫源，切换到「漫源仓库」或「添加地址」安装",
                style = PhoneTypography.caption,
                color = tokens.textSecondary,
            )
        }
        return
    }
    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        items(payload.sources, key = { it.key }) { src ->
            PhoneComicSourceCard(vm, src, state.busy, onOpenWebView)
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PhoneComicSourceCard(
    vm: AppViewModel,
    src: ComicSourceMeta,
    busy: Boolean,
    onOpenWebView: (ComicSourceMeta, String) -> Unit,
) {
    val tokens = MyDouyinColors.current
    var showSettings by remember(src.key) { mutableStateOf(false) }
    var showAuth by remember(src.key) { mutableStateOf(false) }
    var username by remember(src.key) { mutableStateOf("") }
    var password by remember(src.key) { mutableStateOf("") }
    var cookieText by remember(src.key) { mutableStateOf("") }
    var selectedNetworkMode by remember(src.key, src.networkMode) {
        mutableStateOf(ComicNetworkMode.fromWire(src.networkMode))
    }
    var proxyDraft by remember(src.key, src.proxyUrl) { mutableStateOf(src.proxyUrl) }
    var webUrlDraft by remember(src.key, src.webLoginUrl, src.siteUrl) {
        mutableStateOf(defaultComicWebUrl(src))
    }

    PhoneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    PhoneText(
                        text = src.name.ifBlank { src.key } + src.version.takeIf { it.isNotBlank() }?.let { " v$it" }.orEmpty(),
                        style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
                        color = tokens.textPrimary,
                        maxLines = 1,
                    )
                    if (src.description.isNotBlank()) {
                        PhoneText(src.description, style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 2)
                    }
                }
                PhoneSwitch(
                    checked = src.enabled,
                    onCheckedChange = { if (!busy) vm.updateComicSource(src.key, enabled = it) },
                )
            }

            // Capability badges
            val caps = buildList {
                if (src.hasExplore) add("发现")
                if (src.hasCategory) add("分类")
                if (src.hasSearch) add("搜索")
                if (src.hasAccount) add(if (src.signedIn) "已登录" else "支持账号")
                if (src.allowLocal) add("允许内网")
                when (ComicNetworkMode.fromWire(src.networkMode)) {
                    ComicNetworkMode.DIRECT -> add("直连")
                    ComicNetworkMode.CUSTOM -> add("独立代理")
                    ComicNetworkMode.GLOBAL -> Unit
                }
            }
            if (caps.isNotEmpty()) {
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    caps.forEach { badge ->
                        PhoneText(
                            text = badge,
                            style = PhoneTypography.meta,
                            color = tokens.textSecondary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(6.dp))
                                .background(tokens.surfaceElevated)
                                .padding(horizontal = 7.dp, vertical = 3.dp),
                        )
                    }
                }
            }

            // Action chips row
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PhoneChip(
                    label = if (src.allowLocal) "允许内网：开" else "允许内网：关",
                    selected = src.allowLocal,
                    onClick = { if (!busy) vm.updateComicSource(src.key, allowLocal = !src.allowLocal) },
                )
                PhoneChip(
                    label = when {
                        showSettings -> "收起设置"
                        src.settingsSchema.isNotEmpty() -> "设置 (${src.settingsSchema.size})"
                        else -> "设置"
                    },
                    selected = showSettings,
                    onClick = { showSettings = !showSettings },
                )
                PhoneChip(
                    label = when {
                        src.signedIn -> "账号（已登录）"
                        src.hasAccount || src.hasAccountLogin || src.hasCookieLogin || src.hasWebLogin -> "账号 / 过盾"
                        else -> "网页过盾"
                    },
                    selected = showAuth || src.signedIn,
                    onClick = { showAuth = !showAuth },
                )
                PhoneChip(
                    label = "删除",
                    selected = false,
                    onClick = { if (!busy) vm.removeComicSource(src.key) },
                )
            }

            // Per-source network routing + dynamic Venera settingsSchema editor
            if (showSettings) {
                PhoneHairlineDivider(Modifier.fillMaxWidth())
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        PhoneText("网络路由", style = PhoneTypography.caption, color = tokens.textPrimary)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            ComicNetworkMode.entries.forEach { netMode ->
                                PhoneChip(
                                    label = netMode.label,
                                    selected = selectedNetworkMode == netMode,
                                    onClick = {
                                        if (busy) return@PhoneChip
                                        selectedNetworkMode = netMode
                                        if (netMode != ComicNetworkMode.CUSTOM) {
                                            vm.updateComicSource(src.key, networkMode = netMode.id)
                                        }
                                    },
                                )
                            }
                        }
                        if (selectedNetworkMode == ComicNetworkMode.CUSTOM) {
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                ComicInlineTextField(
                                    value = proxyDraft,
                                    onValueChange = { proxyDraft = it },
                                    placeholder = "http://127.0.0.1:7890 或 socks5://...",
                                    modifier = Modifier.weight(1f),
                                )
                                PhoneSecondaryButton(
                                    label = "保存",
                                    onClick = {
                                        if (busy) return@PhoneSecondaryButton
                                        val trimmed = proxyDraft.trim()
                                        if (trimmed.isEmpty()) {
                                            vm.showToast("请先填写代理地址")
                                        } else {
                                            vm.updateComicSource(
                                                src.key,
                                                networkMode = ComicNetworkMode.CUSTOM.id,
                                                proxyUrl = trimmed,
                                            )
                                        }
                                    },
                                    height = 36.dp,
                                )
                            }
                        }
                    }

                    src.settingsSchema.forEach { field ->
                        PhoneSettingFieldEditor(
                            field = field,
                            currentValue = src.settings[field.key] ?: field.default,
                            busy = busy,
                            onSave = { value ->
                                vm.updateComicSource(src.key, settings = mapOf(field.key to value))
                            },
                            onRunCallback = {
                                vm.updateComicSource(src.key, callbackKey = field.key)
                            },
                        )
                    }
                }
            }

            // WebView Cloudflare / web login + account login / cookie import / logout panel
            if (showAuth) {
                PhoneHairlineDivider(Modifier.fillMaxWidth())
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (src.signedIn) {
                        Row(
                            Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            PhoneText("当前状态：已登录", style = PhoneTypography.caption, color = LocalAccent.current)
                            PhoneSecondaryButton(
                                label = "退出登录",
                                onClick = { vm.authComicSource(src.key, action = "logout") },
                                height = 34.dp,
                            )
                        }
                    }
                    ComicInlineTextField(
                        value = webUrlDraft,
                        onValueChange = { webUrlDraft = it },
                        placeholder = "输入网页登录 / 过盾地址（https://...）",
                    )
                    PhoneSecondaryButton(
                        label = "网页登录 / 过盾",
                        onClick = {
                            val target = normalizeComicWebUrl(webUrlDraft.ifBlank { defaultComicWebUrl(src) })
                            if (target.isEmpty()) {
                                vm.showToast("请输入要打开的网址")
                            } else {
                                onOpenWebView(src, target)
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )
                    if (src.hasAccountLogin) {
                        ComicInlineTextField(
                            value = username,
                            onValueChange = { username = it },
                            placeholder = "账号 / 用户名",
                        )
                        ComicInlineTextField(
                            value = password,
                            onValueChange = { password = it },
                            placeholder = "密码",
                        )
                        PhonePrimaryButton(
                            label = "账号密码登录",
                            onClick = {
                                if (username.isNotBlank()) {
                                    vm.authComicSource(src.key, action = "login", username = username, password = password)
                                }
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    if (src.hasCookieLogin || !src.hasAccountLogin) {
                        ComicInlineTextField(
                            value = cookieText,
                            onValueChange = { cookieText = it },
                            placeholder = "粘贴 Cookie 字符串（k1=v1; k2=v2）",
                        )
                        PhoneSecondaryButton(
                            label = "导入 Cookie",
                            onClick = {
                                if (cookieText.isNotBlank()) {
                                    vm.authComicSource(src.key, action = "cookie", cookie = cookieText)
                                }
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PhoneSettingFieldEditor(
    field: ComicSettingField,
    currentValue: JsonElement?,
    busy: Boolean,
    onSave: (JsonElement) -> Unit,
    onRunCallback: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    val label = field.title.ifBlank { field.key }
    when (field.type.lowercase()) {
        "switch" -> {
            val checked = currentValue.asSettingBool()
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                PhoneText(label, style = PhoneTypography.caption, color = tokens.textPrimary, modifier = Modifier.weight(1f))
                PhoneSwitch(
                    checked = checked,
                    onCheckedChange = { if (!busy) onSave(JsonPrimitive(it)) },
                )
            }
        }
        "select" -> {
            val cur = currentValue.asSettingText()
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PhoneText(label, style = PhoneTypography.caption, color = tokens.textPrimary)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    field.options.forEach { opt ->
                        PhoneChip(
                            label = opt.text.ifBlank { opt.value },
                            selected = cur == opt.value,
                            onClick = { if (!busy) onSave(JsonPrimitive(opt.value)) },
                        )
                    }
                }
            }
        }
        "callback" -> {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                PhoneText(label, style = PhoneTypography.caption, color = tokens.textPrimary, modifier = Modifier.weight(1f))
                PhoneSecondaryButton(
                    label = "执行",
                    onClick = { if (!busy) onRunCallback() },
                    height = 34.dp,
                )
            }
        }
        else -> {
            var draft by remember(field.key, currentValue) { mutableStateOf(currentValue.asSettingText()) }
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                PhoneText(label, style = PhoneTypography.caption, color = tokens.textPrimary)
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    ComicInlineTextField(
                        value = draft,
                        onValueChange = { draft = it },
                        placeholder = "输入$label",
                        modifier = Modifier.weight(1f),
                    )
                    PhoneSecondaryButton(
                        label = "保存",
                        onClick = { if (!busy) onSave(JsonPrimitive(draft)) },
                        height = 36.dp,
                    )
                }
            }
        }
    }
}

@Composable
private fun PhoneReposList(
    vm: AppViewModel,
    state: ComicSourcesState,
    payload: ComicSourcesPayload,
    repoUrl: String,
    onRepoUrlChange: (String) -> Unit,
) {
    val tokens = MyDouyinColors.current
    val installedKeys = remember(payload.sources) { payload.sources.mapTo(HashSet()) { it.key } }

    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item(key = "add-repo-bar") {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ComicInlineTextField(
                    value = repoUrl,
                    onValueChange = onRepoUrlChange,
                    placeholder = "粘贴 Venera index.json 仓库 URL",
                    modifier = Modifier.weight(1f),
                )
                PhonePrimaryButton(
                    label = "添加",
                    onClick = {
                        if (repoUrl.isNotBlank() && !state.busy) {
                            vm.addComicRepo(repoUrl.trim())
                            onRepoUrlChange("")
                        }
                    },
                    height = 40.dp,
                )
            }
        }

        if (payload.repos.isEmpty()) {
            item(key = "no-repos") {
                PhoneText(
                    "还没有订阅漫源仓库，可在上方粘贴 Venera configs 的 index.json 地址",
                    style = PhoneTypography.caption,
                    color = tokens.textSecondary,
                    modifier = Modifier.padding(vertical = 24.dp),
                )
            }
        } else {
            items(payload.repos, key = { it.url }) { repo ->
                PhoneComicRepoCard(vm, repo, installedKeys, state.busy)
            }
        }
    }
}

@Composable
private fun PhoneComicRepoCard(
    vm: AppViewModel,
    repo: ComicRepoSubscription,
    installedKeys: Set<String>,
    busy: Boolean,
) {
    val tokens = MyDouyinColors.current
    var expanded by remember(repo.url) { mutableStateOf(true) }

    PhoneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(Modifier.weight(1f)) {
                    PhoneText(
                        text = repo.name.ifBlank { repo.url },
                        style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
                        color = tokens.textPrimary,
                        maxLines = 1,
                    )
                    PhoneText(
                        text = "${repo.sources.size} 个漫源 · ${repo.url}",
                        style = PhoneTypography.meta,
                        color = tokens.textSecondary,
                        maxLines = 1,
                    )
                }
                PhoneChip(if (expanded) "收起" else "展开", selected = false, onClick = { expanded = !expanded })
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PhoneChip("刷新仓库", selected = false, onClick = { if (!busy) vm.refreshComicRepo(repo.url) })
                PhoneChip("移除仓库", selected = false, onClick = { if (!busy) vm.removeComicRepo(repo.url) })
            }
            if (expanded && repo.sources.isNotEmpty()) {
                PhoneHairlineDivider(Modifier.fillMaxWidth())
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    repo.sources.forEach { entry ->
                        val installed = entry.key in installedKeys
                        Row(
                            Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Column(Modifier.weight(1f)) {
                                PhoneText(
                                    text = entry.name.ifBlank { entry.key } + entry.version.takeIf { it.isNotBlank() }?.let { " v$it" }.orEmpty(),
                                    style = PhoneTypography.caption.copy(fontWeight = FontWeight.Medium),
                                    color = tokens.textPrimary,
                                    maxLines = 1,
                                )
                                if (entry.description.isNotBlank()) {
                                    PhoneText(entry.description, style = PhoneTypography.meta, color = tokens.textSecondary, maxLines = 1)
                                }
                            }
                            PhoneSecondaryButton(
                                label = if (installed) "更新" else "安装",
                                onClick = {
                                    if (!busy) {
                                        vm.installComicSource(url = entry.url, repoUrl = repo.url)
                                    }
                                },
                                height = 32.dp,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PhoneDirectInstallPane(
    vm: AppViewModel,
    busy: Boolean,
    repoUrl: String,
    onRepoUrlChange: (String) -> Unit,
    sourceUrl: String,
    onSourceUrlChange: (String) -> Unit,
    allowLocal: Boolean,
    onAllowLocalChange: (Boolean) -> Unit,
) {
    val tokens = MyDouyinColors.current
    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item(key = "direct-repo") {
            PhoneCard(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    PhoneText("订阅 Venera 仓库 (index.json)", style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold), color = tokens.textPrimary)
                    ComicInlineTextField(
                        value = repoUrl,
                        onValueChange = onRepoUrlChange,
                        placeholder = "https://.../venera-configs/index.json",
                    )
                    PhonePrimaryButton(
                        label = if (busy) "处理中…" else "添加仓库",
                        onClick = {
                            if (repoUrl.isNotBlank() && !busy) {
                                vm.addComicRepo(repoUrl.trim())
                                onRepoUrlChange("")
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }
        item(key = "direct-source") {
            PhoneCard(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    PhoneText("直接安装单个 .js 漫源", style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold), color = tokens.textPrimary)
                    ComicInlineTextField(
                        value = sourceUrl,
                        onValueChange = onSourceUrlChange,
                        placeholder = "https://.../source.js",
                    )
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        PhoneText("允许访问局域网 / 本地服务 (allowLocal)", style = PhoneTypography.caption, color = tokens.textSecondary, modifier = Modifier.weight(1f))
                        PhoneSwitch(checked = allowLocal, onCheckedChange = onAllowLocalChange)
                    }
                    PhonePrimaryButton(
                        label = if (busy) "安装中…" else "安装漫源",
                        onClick = {
                            if (sourceUrl.isNotBlank() && !busy) {
                                vm.installComicSource(url = sourceUrl.trim(), allowLocal = allowLocal)
                                onSourceUrlChange("")
                            }
                        },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }
    }
}

@Composable
private fun ComicInlineTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
) {
    val tokens = MyDouyinColors.current
    Box(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(tokens.surfaceElevated)
            .border(1.dp, tokens.hairline, RoundedCornerShape(10.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        if (value.isEmpty()) {
            PhoneText(placeholder, style = PhoneTypography.caption, color = tokens.textTertiary, maxLines = 1)
        }
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = TextStyle(color = tokens.textPrimary, fontSize = 14.sp),
            cursorBrush = SolidColor(LocalAccent.current),
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

// ------------------------------------------------------------------ Android TV Dialog

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TvComicSourcesDialog(
    vm: AppViewModel,
    state: ComicSourcesState,
    onOpenWebView: (ComicSourceMeta, String) -> Unit,
) {
    var activeTab by remember { mutableStateOf(ComicSourcesTab.INSTALLED) }
    val tabRequesters = remember { ComicSourcesTab.entries.associateWith { FocusRequester() } }
    var repoUrl by remember { mutableStateOf("") }
    var sourceUrl by remember { mutableStateOf("") }
    var allowLocal by remember { mutableStateOf(false) }

    ScaledDialog(onDismissRequest = vm::closeComicSources, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        LaunchedEffect(Unit) {
            repeat(3) {
                withFrameNanos { }
                if (runCatching { tabRequesters.getValue(activeTab).requestFocus() }.getOrDefault(false)) return@LaunchedEffect
            }
        }
        Box(
            Modifier
                .fillMaxSize(0.92f)
                .background(TvColors.ground, RoundedCornerShape(20.dp))
                .border(1.dp, TvColors.border, RoundedCornerShape(20.dp))
                .onPreviewKeyEvent {
                    if (it.key != Key.Back && it.key != Key.Escape) return@onPreviewKeyEvent false
                    if (it.type == KeyEventType.KeyUp) vm.closeComicSources()
                    true
                },
        ) {
            Column(Modifier.fillMaxSize().padding(24.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("漫源管理", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        PillButton(
                            text = if (state.checkingShelf) "检查更新中…" else "检查书架更新",
                            onClick = vm::checkComicShelfUpdates,
                        )
                        PillButton("刷新", vm::refreshComicSources)
                        PillButton("关闭", vm::closeComicSources)
                    }
                }

                if (state.shelfChecked) {
                    val updated = state.shelfUpdates.filter { it.hasUpdate }
                    Text(
                        text = if (updated.isEmpty()) "书架检查完成：暂无新章节" else "发现 ${updated.size} 部漫画更新：${updated.take(4).joinToString("、") { it.title }}",
                        style = MaterialTheme.typography.bodyMedium,
                        color = if (updated.isEmpty()) TvColors.textDim else LocalAccent.current,
                    )
                }

                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    ComicSourcesTab.entries.forEach { tab ->
                        PillButton(
                            text = tab.label,
                            onClick = { activeTab = tab },
                            modifier = Modifier.focusRequester(tabRequesters.getValue(tab)),
                            selected = activeTab == tab,
                        )
                    }
                }

                when (val load = state.load) {
                    Load.Loading -> Text("正在加载漫源…", color = TvColors.textDim)
                    is Load.Failed -> SettingRow(load.error.message, "重试", onClick = vm::refreshComicSources)
                    is Load.Ready -> {
                        val payload = load.value
                        val installedKeys = remember(payload.sources) { payload.sources.mapTo(HashSet()) { it.key } }
                        when (activeTab) {
                            ComicSourcesTab.INSTALLED -> {
                                if (payload.sources.isEmpty()) {
                                    Text("暂无已安装漫源，请切换到「漫源仓库」或「添加地址」添加。", color = TvColors.textDim)
                                } else {
                                    LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.weight(1f)) {
                                        items(payload.sources, key = { it.key }) { src ->
                                            TvComicSourceCard(vm, src, state.busy, onOpenWebView)
                                        }
                                    }
                                }
                            }
                            ComicSourcesTab.REPOS -> {
                                if (payload.repos.isEmpty()) {
                                    Text("暂无已订阅仓库，请切换到「添加地址」输入 Venera index.json URL。", color = TvColors.textDim)
                                } else {
                                    LazyColumn(verticalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.weight(1f)) {
                                        items(payload.repos, key = { it.url }) { repo ->
                                            Column(
                                                Modifier
                                                    .fillMaxWidth()
                                                    .background(TvColors.surface, RoundedCornerShape(14.dp))
                                                    .border(1.dp, TvColors.border, RoundedCornerShape(14.dp))
                                                    .padding(14.dp),
                                                verticalArrangement = Arrangement.spacedBy(8.dp),
                                            ) {
                                                Row(
                                                    Modifier.fillMaxWidth(),
                                                    horizontalArrangement = Arrangement.SpaceBetween,
                                                    verticalAlignment = Alignment.CenterVertically,
                                                ) {
                                                    Column(Modifier.weight(1f)) {
                                                        Text(repo.name.ifBlank { repo.url }, style = MaterialTheme.typography.titleMedium, color = TvColors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                                        Text("${repo.sources.size} 个漫源 · ${repo.url}", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                                    }
                                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                                        PillButton("刷新", { if (!state.busy) vm.refreshComicRepo(repo.url) })
                                                        PillButton("移除", { if (!state.busy) vm.removeComicRepo(repo.url) })
                                                    }
                                                }
                                                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                                    repo.sources.forEach { entry ->
                                                        val installed = entry.key in installedKeys
                                                        PillButton(
                                                            text = "${entry.name.ifBlank { entry.key }} · ${if (installed) "更新" else "安装"}",
                                                            onClick = { if (!state.busy) vm.installComicSource(url = entry.url, repoUrl = repo.url) },
                                                            selected = installed,
                                                        )
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                            ComicSourcesTab.DIRECT -> {
                                LazyColumn(verticalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.weight(1f)) {
                                    item("tv-add-repo") {
                                        Column(
                                            Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(14.dp)).padding(16.dp),
                                            verticalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            Text("添加 Venera 漫源仓库 (index.json)", style = MaterialTheme.typography.titleSmall, color = TvColors.text)
                                            TvComicTextInput(repoUrl, { repoUrl = it }, "https://.../venera-configs/index.json")
                                            PillButton("添加仓库", {
                                                if (repoUrl.isNotBlank() && !state.busy) {
                                                    vm.addComicRepo(repoUrl.trim())
                                                    repoUrl = ""
                                                }
                                            }, selected = true)
                                        }
                                    }
                                    item("tv-add-js") {
                                        Column(
                                            Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(14.dp)).padding(16.dp),
                                            verticalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            Text("直接安装单个 .js 漫源", style = MaterialTheme.typography.titleSmall, color = TvColors.text)
                                            TvComicTextInput(sourceUrl, { sourceUrl = it }, "https://.../source.js")
                                            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                                PillButton(
                                                    text = if (allowLocal) "允许内网：开" else "允许内网：关",
                                                    onClick = { allowLocal = !allowLocal },
                                                    selected = allowLocal,
                                                )
                                                PillButton("安装漫源", {
                                                    if (sourceUrl.isNotBlank() && !state.busy) {
                                                        vm.installComicSource(url = sourceUrl.trim(), allowLocal = allowLocal)
                                                        sourceUrl = ""
                                                    }
                                                }, selected = true)
                                            }
                                        }
                                    }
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

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun TvComicSourceCard(
    vm: AppViewModel,
    src: ComicSourceMeta,
    busy: Boolean,
    onOpenWebView: (ComicSourceMeta, String) -> Unit,
) {
    var showSettings by remember(src.key) { mutableStateOf(false) }
    var showAuth by remember(src.key) { mutableStateOf(false) }
    var confirmDelete by remember(src.key) { mutableStateOf(false) }
    var username by remember(src.key) { mutableStateOf("") }
    var password by remember(src.key) { mutableStateOf("") }
    var cookieText by remember(src.key) { mutableStateOf("") }
    var selectedNetworkMode by remember(src.key, src.networkMode) {
        mutableStateOf(ComicNetworkMode.fromWire(src.networkMode))
    }
    var proxyDraft by remember(src.key, src.proxyUrl) { mutableStateOf(src.proxyUrl) }
    var webUrlDraft by remember(src.key, src.webLoginUrl, src.siteUrl) {
        mutableStateOf(defaultComicWebUrl(src))
    }

    Column(
        Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .border(1.dp, TvColors.border, RoundedCornerShape(14.dp))
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text(
                    text = src.name.ifBlank { src.key } + src.version.takeIf { it.isNotBlank() }?.let { " v$it" }.orEmpty(),
                    style = MaterialTheme.typography.titleMedium,
                    color = TvColors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (src.description.isNotBlank()) {
                    Text(src.description, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
            }
            Spacer(Modifier.width(12.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PillButton(
                    text = if (src.enabled) "已启用" else "已停用",
                    onClick = { if (!busy) vm.updateComicSource(src.key, enabled = !src.enabled) },
                    selected = src.enabled,
                )
                PillButton(
                    text = if (src.allowLocal) "内网：开" else "内网：关",
                    onClick = { if (!busy) vm.updateComicSource(src.key, allowLocal = !src.allowLocal) },
                    selected = src.allowLocal,
                )
                PillButton(if (showSettings) "收起设置" else "设置", { showSettings = !showSettings }, selected = showSettings)
                PillButton(
                    text = when {
                        src.signedIn -> "账号（已登录）"
                        src.hasAccount || src.hasAccountLogin || src.hasCookieLogin || src.hasWebLogin -> "账号 / 过盾"
                        else -> "网页过盾"
                    },
                    onClick = { showAuth = !showAuth },
                    selected = showAuth || src.signedIn,
                )
                PillButton(
                    text = if (confirmDelete) "确认删除" else "删除",
                    onClick = {
                        if (busy) return@PillButton
                        if (!confirmDelete) confirmDelete = true
                        else {
                            confirmDelete = false
                            vm.removeComicSource(src.key)
                        }
                    },
                )
            }
        }

        if (showSettings) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("网络路由", style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        ComicNetworkMode.entries.forEach { netMode ->
                            PillButton(
                                text = netMode.label,
                                onClick = {
                                    if (busy) return@PillButton
                                    selectedNetworkMode = netMode
                                    if (netMode != ComicNetworkMode.CUSTOM) {
                                        vm.updateComicSource(src.key, networkMode = netMode.id)
                                    }
                                },
                                selected = selectedNetworkMode == netMode,
                            )
                        }
                    }
                    if (selectedNetworkMode == ComicNetworkMode.CUSTOM) {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            TvComicTextInput(
                                value = proxyDraft,
                                onValueChange = { proxyDraft = it },
                                placeholder = "http://127.0.0.1:7890 或 socks5://...",
                                modifier = Modifier.weight(1f),
                            )
                            PillButton(
                                text = "保存",
                                onClick = {
                                    if (busy) return@PillButton
                                    val trimmed = proxyDraft.trim()
                                    if (trimmed.isEmpty()) {
                                        vm.showToast("请先填写代理地址")
                                    } else {
                                        vm.updateComicSource(
                                            src.key,
                                            networkMode = ComicNetworkMode.CUSTOM.id,
                                            proxyUrl = trimmed,
                                        )
                                    }
                                },
                                selected = true,
                            )
                        }
                    }
                }

                src.settingsSchema.forEach { field ->
                    val cur = src.settings[field.key] ?: field.default
                    val label = field.title.ifBlank { field.key }
                    when (field.type.lowercase()) {
                        "switch" -> {
                            val checked = cur.asSettingBool()
                            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                                PillButton(
                                    text = if (checked) "开启" else "关闭",
                                    onClick = { if (!busy) vm.updateComicSource(src.key, settings = mapOf(field.key to JsonPrimitive(!checked))) },
                                    selected = checked,
                                )
                            }
                        }
                        "select" -> {
                            val selectedVal = cur.asSettingText()
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    field.options.forEach { opt ->
                                        PillButton(
                                            text = opt.text.ifBlank { opt.value },
                                            onClick = { if (!busy) vm.updateComicSource(src.key, settings = mapOf(field.key to JsonPrimitive(opt.value))) },
                                            selected = selectedVal == opt.value,
                                        )
                                    }
                                }
                            }
                        }
                        "callback" -> {
                            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                                PillButton("执行", { if (!busy) vm.updateComicSource(src.key, callbackKey = field.key) })
                            }
                        }
                        else -> {
                            var draft by remember(field.key, cur) { mutableStateOf(cur.asSettingText()) }
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(label, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                                TvComicTextInput(draft, { draft = it }, "输入$label", Modifier.weight(1f))
                                PillButton("保存", { if (!busy) vm.updateComicSource(src.key, settings = mapOf(field.key to JsonPrimitive(draft))) })
                            }
                        }
                    }
                }
            }
        }

        if (showAuth) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (src.signedIn) {
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text("已登录", style = MaterialTheme.typography.bodyMedium, color = LocalAccent.current)
                        PillButton("退出登录", { vm.authComicSource(src.key, action = "logout") })
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    TvComicTextInput(webUrlDraft, { webUrlDraft = it }, "网页登录 / 过盾地址（https://...）", Modifier.weight(1f))
                    PillButton(
                        text = "网页登录 / 过盾",
                        onClick = {
                            val target = normalizeComicWebUrl(webUrlDraft.ifBlank { defaultComicWebUrl(src) })
                            if (target.isEmpty()) {
                                vm.showToast("请输入要打开的网址")
                            } else {
                                onOpenWebView(src, target)
                            }
                        },
                        selected = true,
                    )
                }
                if (src.hasAccountLogin) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        TvComicTextInput(username, { username = it }, "账号", Modifier.weight(1f))
                        TvComicTextInput(password, { password = it }, "密码", Modifier.weight(1f))
                        PillButton("登录", {
                            if (username.isNotBlank()) vm.authComicSource(src.key, action = "login", username = username, password = password)
                        }, selected = true)
                    }
                }
                if (src.hasCookieLogin || !src.hasAccountLogin) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        TvComicTextInput(cookieText, { cookieText = it }, "Cookie 字符串", Modifier.weight(1f))
                        PillButton("导入 Cookie", {
                            if (cookieText.isNotBlank()) vm.authComicSource(src.key, action = "cookie", cookie = cookieText)
                        })
                    }
                }
            }
        }
    }
}

// ------------------------------------------------------------------ WebView Cloudflare & Web Login Dialog

@SuppressLint("SetJavaScriptEnabled")
@Composable
internal fun ComicWebViewDialog(
    src: ComicSourceMeta,
    startUrl: String,
    onDismiss: () -> Unit,
    onEmptyCookie: () -> Unit,
    onImport: (cookie: String, currentUrl: String, userAgent: String) -> Unit,
) {
    val isTv = LocalIsTv.current
    val tokens = MyDouyinColors.current
    var currentUrl by remember(src.key, startUrl) { mutableStateOf(startUrl) }
    var userAgent by remember(src.key, startUrl) { mutableStateOf("") }
    var pageError by remember(src.key, startUrl) { mutableStateOf("") }
    var webViewUnavailable by remember(src.key, startUrl) { mutableStateOf(false) }
    var webViewRef by remember(src.key, startUrl) { mutableStateOf<WebView?>(null) }
    val remote = remember(src.key, startUrl) { WebDialogRemote() }

    fun importAndFinish() {
        val cookieManager = runCatching { CookieManager.getInstance() }.getOrNull()
        runCatching { cookieManager?.flush() }
        val cookieStr = if (cookieManager != null) {
            collectComicCookiesForUrl(
                currentUrl = currentUrl,
                startUrl = startUrl,
                siteUrl = src.siteUrl,
                getCookie = { u -> cookieManager.getCookie(u) },
            )
        } else {
            ""
        }
        if (cookieStr.isBlank()) {
            pageError = "未检测到网页 Cookie，请先完成验证或登录。"
            onEmptyCookie()
            return
        }
        val ua = runCatching { webViewRef?.settings?.userAgentString }.getOrNull().orEmpty().ifBlank { userAgent }
        onImport(cookieStr, currentUrl, ua)
    }

    ScaledDialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        val containerColor = if (isTv) TvColors.surface else tokens.surface
        val borderColor = if (isTv) TvColors.border else tokens.hairline
        Column(
            Modifier
                .widthIn(max = 1040.dp)
                .fillMaxWidth(0.95f)
                .fillMaxHeight(0.92f)
                .background(containerColor, RoundedCornerShape(18.dp))
                .border(1.dp, borderColor, RoundedCornerShape(18.dp))
                .padding(14.dp)
                .onPreviewKeyEvent {
                    if (isTv || it.key != Key.Back && it.key != Key.Escape) return@onPreviewKeyEvent false
                    if (it.type == KeyEventType.KeyUp) onDismiss()
                    true
                },
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    if (isTv) {
                        Text(
                            text = "${src.name.ifBlank { src.key }} · 网页登录 / 过盾",
                            style = MaterialTheme.typography.titleMedium,
                            color = TvColors.text,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = currentUrl,
                            style = MaterialTheme.typography.bodySmall,
                            color = TvColors.textDim,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    } else {
                        PhoneText(
                            text = "${src.name.ifBlank { src.key }} · 网页登录 / 过盾",
                            style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
                            color = tokens.textPrimary,
                            maxLines = 1,
                        )
                        PhoneText(
                            text = currentUrl,
                            style = PhoneTypography.meta,
                            color = tokens.textSecondary,
                            maxLines = 1,
                        )
                    }
                }
                if (isTv) {
                    WebDialogHint(remote)
                } else {
                    PhonePrimaryButton(label = "导入 Cookie 并完成", onClick = ::importAndFinish, height = 34.dp)
                    PhoneSecondaryButton(label = "关闭", onClick = onDismiss, height = 34.dp)
                }
            }

            val hint = if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
                "系统 WebView 版本较老，若验证页无法加载，请返回使用「导入 Cookie」手动粘贴。"
            } else {
                "请在下方网页完成 Cloudflare 过盾或登录，再点击「导入 Cookie 并完成」。"
            }
            if (isTv) {
                Text(hint, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
            } else {
                PhoneText(hint, style = PhoneTypography.meta, color = tokens.textSecondary)
            }

            if (webViewUnavailable) {
                Box(Modifier.fillMaxWidth().weight(1f), contentAlignment = Alignment.Center) {
                    val fallbackMsg = "此设备没有可用的 WebView，请关闭后使用「导入 Cookie」功能手动粘贴。"
                    if (isTv) {
                        Text(fallbackMsg, style = MaterialTheme.typography.bodyMedium, color = TvColors.danger)
                    } else {
                        PhoneText(fallbackMsg, style = PhoneTypography.caption, color = tokens.danger)
                    }
                }
            } else {
                AndroidView<View>(
                    factory = { context ->
                        val view = try {
                            WebView(context)
                        } catch (_: Throwable) {
                            webViewUnavailable = true
                            pageError = "此设备没有可用的 WebView。"
                            null
                        }
                        view?.apply {
                            webViewRef = this
                            remote.page = this
                            layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                            configureReverseWebView(this)
                            userAgent = settings.userAgentString.orEmpty()
                            settings.setSupportZoom(true)
                            settings.builtInZoomControls = true
                            settings.displayZoomControls = false
                            settings.allowFileAccess = false
                            settings.allowContentAccess = false
                            settings.mixedContentMode = WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
                            webChromeClient = WebChromeClient()
                            webViewClient = object : WebViewClient() {
                                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean =
                                    request.isForMainFrame && !isHttpUri(request.url)

                                @Suppress("OVERRIDE_DEPRECATION")
                                override fun shouldOverrideUrlLoading(view: WebView, url: String): Boolean =
                                    !isHttpUri(Uri.parse(url))

                                private fun isHttpUri(uri: Uri): Boolean {
                                    val scheme = uri.scheme?.lowercase()
                                    return scheme == "http" || scheme == "https"
                                }

                                override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {
                                    if (url.isNotBlank()) currentUrl = url
                                    pageError = ""
                                }

                                override fun onPageFinished(view: WebView, url: String) {
                                    if (url.isNotBlank()) currentUrl = url
                                    userAgent = view.settings.userAgentString.orEmpty()
                                    runCatching { CookieManager.getInstance().flush() }
                                }

                                override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                                    if (request.isForMainFrame) {
                                        pageError = "页面加载失败，可等待重试或返回手动导入 Cookie。"
                                    }
                                }

                                @Suppress("OVERRIDE_DEPRECATION")
                                override fun onReceivedError(view: WebView, code: Int, description: String?, failingUrl: String?) {
                                    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
                                        pageError = "页面加载失败，可等待重试或返回手动导入 Cookie。"
                                    }
                                }
                            }
                            loadUrl(startUrl)
                        } ?: View(context)
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f)
                        .clip(RoundedCornerShape(10.dp)),
                    onRelease = { view ->
                        if (view is WebView) {
                            if (webViewRef === view) webViewRef = null
                            view.stopLoading()
                            view.webViewClient = WebViewClient()
                            view.destroy()
                        }
                    },
                    update = {},
                )
            }

            if (pageError.isNotEmpty()) {
                if (isTv) {
                    Text(pageError, style = MaterialTheme.typography.bodySmall, color = TvColors.danger)
                } else {
                    PhoneText(pageError, style = PhoneTypography.meta, color = tokens.danger)
                }
            }
            if (isTv) WebDialogActions(remote, busy = false, progress = "") {
                PillButton("关闭", onDismiss)
                PillButton("导入 Cookie 并完成", ::importAndFinish, Modifier.firstAction(), selected = true)
            }
        }
    }
}

// ------------------------------------------------------------------ Interactive Source Prompt Dialog

@Composable
internal fun ComicPromptDialog(
    prompt: ComicPromptRequest,
    submitting: Boolean,
    onSubmit: (ComicPromptReply) -> Unit,
) {
    val isTv = LocalIsTv.current
    val tokens = MyDouyinColors.current
    val isSelect = prompt.kind.equals("select", ignoreCase = true)
    var inputValue by remember(prompt.id) { mutableStateOf("") }
    val captchaBitmap = remember(prompt.id, prompt.imageDataUrl) {
        decodeDataUrlBitmap(prompt.imageDataUrl)?.asImageBitmap()
    }
    val initialFocus = remember(prompt.id) { FocusRequester() }
    val cancel: () -> Unit = {
        if (!submitting) onSubmit(ComicPromptReply(cancelled = true))
    }

    ScaledDialog(onDismissRequest = cancel, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        if (isTv && isSelect && prompt.options.isNotEmpty()) {
            LaunchedEffect(prompt.id) {
                repeat(2) {
                    withFrameNanos { }
                    if (runCatching { initialFocus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
                }
            }
        }
        val bg = if (isTv) TvColors.surface else tokens.surface
        val border = if (isTv) TvColors.border else tokens.hairline
        Column(
            Modifier
                .widthIn(max = 520.dp)
                .fillMaxWidth(0.9f)
                .background(bg, RoundedCornerShape(18.dp))
                .border(1.dp, border, RoundedCornerShape(18.dp))
                .padding(20.dp)
                .onPreviewKeyEvent {
                    if (it.key != Key.Back && it.key != Key.Escape) return@onPreviewKeyEvent false
                    if (it.type == KeyEventType.KeyUp) cancel()
                    true
                },
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val heading = prompt.title.ifBlank { if (isSelect) "请选择" else "请输入" }
            val sourceTag = prompt.sourceName.ifBlank { prompt.sourceKey }
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (isTv) {
                    Text(heading, style = MaterialTheme.typography.titleLarge, color = TvColors.text)
                    if (sourceTag.isNotBlank()) {
                        Text(sourceTag, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                    }
                } else {
                    PhoneText(heading, style = PhoneTypography.sheetTitle, color = tokens.textPrimary)
                    if (sourceTag.isNotBlank()) {
                        PhoneText(sourceTag, style = PhoneTypography.meta, color = tokens.textSecondary)
                    }
                }
            }

            if (prompt.message.isNotBlank()) {
                if (isTv) {
                    Text(prompt.message, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
                } else {
                    PhoneText(prompt.message, style = PhoneTypography.caption, color = tokens.textSecondary)
                }
            }

            if (captchaBitmap != null) {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(Color.White)
                        .padding(8.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Image(
                        bitmap = captchaBitmap,
                        contentDescription = heading,
                        contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp, max = 180.dp),
                    )
                }
            }

            if (isSelect) {
                val highlightedIndex = prompt.initialIndex.coerceIn(0, (prompt.options.size - 1).coerceAtLeast(0))
                LazyColumn(
                    Modifier.fillMaxWidth().heightIn(max = 280.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    itemsIndexed(prompt.options, key = { i, opt -> "$i:$opt" }) { index, option ->
                        val isInitial = index == highlightedIndex
                        val focusMod = if (isTv && isInitial) Modifier.focusRequester(initialFocus) else Modifier
                        if (isTv) {
                            PillButton(
                                text = option,
                                onClick = {
                                    if (!submitting) {
                                        onSubmit(ComicPromptReply(cancelled = false, value = option, index = index))
                                    }
                                },
                                modifier = focusMod.fillMaxWidth(),
                                selected = isInitial,
                            )
                        } else {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(10.dp))
                                    .background(if (isInitial) LocalAccent.current.copy(alpha = 0.16f) else tokens.surfaceElevated)
                                    .border(
                                        1.dp,
                                        if (isInitial) LocalAccent.current else tokens.hairline,
                                        RoundedCornerShape(10.dp),
                                    )
                                    .clickable(enabled = !submitting) {
                                        onSubmit(ComicPromptReply(cancelled = false, value = option, index = index))
                                    }
                                    .padding(horizontal = 14.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween,
                            ) {
                                PhoneText(
                                    text = option,
                                    style = PhoneTypography.label.copy(
                                        fontWeight = if (isInitial) FontWeight.SemiBold else FontWeight.Normal,
                                    ),
                                    color = if (isInitial) LocalAccent.current else tokens.textPrimary,
                                    modifier = Modifier.weight(1f),
                                )
                                if (isInitial) {
                                    PhoneText("当前", style = PhoneTypography.meta, color = LocalAccent.current)
                                }
                            }
                        }
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    if (isTv) {
                        PillButton("取消", cancel)
                    } else {
                        PhoneSecondaryButton(label = "取消", onClick = cancel, height = 36.dp)
                    }
                }
            } else {
                if (isTv) {
                    TvComicTextInput(
                        value = inputValue,
                        onValueChange = { inputValue = it },
                        placeholder = "请输入内容",
                    )
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                    ) {
                        PillButton("取消", cancel)
                        PillButton(
                            text = if (submitting) "提交中…" else "提交",
                            onClick = {
                                if (!submitting) {
                                    onSubmit(ComicPromptReply(cancelled = false, value = inputValue.trim()))
                                }
                            },
                            selected = true,
                        )
                    }
                } else {
                    ComicInlineTextField(
                        value = inputValue,
                        onValueChange = { inputValue = it },
                        placeholder = "请输入内容",
                    )
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                    ) {
                        PhoneSecondaryButton(label = "取消", onClick = cancel, height = 36.dp)
                        PhonePrimaryButton(
                            label = if (submitting) "提交中…" else "提交",
                            onClick = {
                                if (!submitting) {
                                    onSubmit(ComicPromptReply(cancelled = false, value = inputValue.trim()))
                                }
                            },
                            height = 36.dp,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun TvComicTextInput(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(TvColors.surfaceHigh)
            .border(1.dp, TvColors.border, RoundedCornerShape(10.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        if (value.isEmpty()) {
            Text(placeholder, style = MaterialTheme.typography.bodySmall, color = TvColors.textFaint, maxLines = 1)
        }
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = TextStyle(color = TvColors.text, fontSize = 14.sp),
            cursorBrush = SolidColor(LocalAccent.current),
            modifier = Modifier.fillMaxWidth(),
        )
    }
}
