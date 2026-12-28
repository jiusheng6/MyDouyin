package dev.margbug.mydouyin.tv.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.CompanionPeer
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import java.net.Inet4Address
import java.net.NetworkInterface
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.time.Instant

/** 上次同步's time on this device's clock, from the core's RFC 3339 one in UTC (#1677). */
internal fun companionSyncTime(at: String): String =
    SimpleDateFormat("MM-dd HH:mm", Locale.ROOT).format(Date(Instant.parse(at).toEpochMilliseconds()))

sealed interface ManualAddressResult {
    data class Valid(val host: String, val port: Int, val label: String) : ManualAddressResult
    data class Invalid(val message: String) : ManualAddressResult
}

private const val MAX_MANUAL_ADDR_LEN = 64

/**
 * Parses a manually entered desktop address ("192.168.31.88:54321" or "192.168.31.88").
 * Leaving out the port produces port = 0 so the Go core probes UDP 43219 for the live port.
 */
internal fun parseManualCompanionAddress(raw: String): ManualAddressResult {
    var s = raw.trim().replace('：', ':').replace('。', '.')
    for (prefix in listOf("http://", "https://")) {
        if (s.startsWith(prefix, ignoreCase = true)) {
            s = s.substring(prefix.length)
            break
        }
    }
    s = s.trimEnd('/')
    if (s.isEmpty()) {
        return ManualAddressResult.Invalid("请先输入电脑地址，例如 192.168.31.88:54321")
    }

    var hostPart = s
    var port = 0
    if (s.startsWith("[")) {
        val close = s.indexOf(']')
        if (close <= 1) {
            return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
        }
        hostPart = s.substring(1, close)
        val rest = s.substring(close + 1)
        if (rest.isNotEmpty()) {
            if (!rest.startsWith(":")) {
                return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
            }
            val parsedPort = rest.substring(1).toIntOrNull()
            if (parsedPort == null || parsedPort !in 1..65535) {
                return ManualAddressResult.Invalid("端口请填 1 到 65535 之间的数字")
            }
            port = parsedPort
        }
    } else {
        val colonCount = s.count { it == ':' }
        if (colonCount == 1) {
            val idx = s.indexOf(':')
            hostPart = s.substring(0, idx).trim()
            val portText = s.substring(idx + 1).trim()
            val parsedPort = portText.toIntOrNull()
            if (parsedPort == null || parsedPort !in 1..65535) {
                return ManualAddressResult.Invalid("端口请填 1 到 65535 之间的数字")
            }
            port = parsedPort
        } else if (colonCount > 1) {
            if (!isSimpleIpv6(s)) {
                return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
            }
            hostPart = s
        }
    }

    if (hostPart.isEmpty() || hostPart.any { it.isWhitespace() || it == '/' || it == '?' || it == '#' }) {
        return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
    }
    if (hostPart.all { it.isDigit() || it == '.' }) {
        if (!isValidIpv4(hostPart)) {
            return ManualAddressResult.Invalid("IP 地址格式不对，应为 4 段数字，例如 192.168.31.88")
        }
    } else if (!isSimpleIpv6(hostPart) && !isValidHostname(hostPart)) {
        return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
    }

    val label = if (port > 0) "$hostPart:$port" else hostPart
    return ManualAddressResult.Valid(host = hostPart, port = port, label = label)
}

private fun isValidIpv4(s: String): Boolean {
    val parts = s.split('.')
    if (parts.size != 4) return false
    return parts.all { seg ->
        if (seg.isEmpty() || seg.length > 3) return false
        val n = seg.toIntOrNull() ?: return false
        n in 0..255
    }
}

private fun isSimpleIpv6(s: String): Boolean =
    s.contains(':') && s.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' || it == ':' }

private fun isValidHostname(s: String): Boolean {
    if (s.startsWith('.') || s.endsWith('.') || s.startsWith('-') || s.endsWith('-')) return false
    return s.all { it.isLetterOrDigit() || it == '.' || it == '-' || it == '_' }
}

internal fun applyManualKey(current: String, key: String): String = when (key) {
    "删除" -> current.dropLast(1)
    "清空" -> ""
    else -> (current + key).take(MAX_MANUAL_ADDR_LEN)
}

internal fun lanPrefixFromIpv4(ip: String): String? {
    if (!isValidIpv4(ip)) return null
    val parts = ip.split('.').map { it.toInt() }
    val isPrivate = parts[0] == 10 ||
        (parts[0] == 192 && parts[1] == 168) ||
        (parts[0] == 172 && parts[1] in 16..31)
    if (!isPrivate) return null
    return "${parts[0]}.${parts[1]}.${parts[2]}."
}

private fun detectLocalLanPrefixes(): List<String> = runCatching {
    val ips = mutableListOf<String>()
    val ifaces = NetworkInterface.getNetworkInterfaces() ?: return emptyList()
    for (ifc in ifaces.toList()) {
        if (!ifc.isUp || ifc.isLoopback || ifc.isPointToPoint) continue
        for (addr in ifc.inetAddresses.toList()) {
            val v4 = addr as? Inet4Address ?: continue
            val host = v4.hostAddress ?: continue
            if (lanPrefixFromIpv4(host) != null) ips += host
        }
    }
    ips.sortedWith(
        compareBy<String>(
            { if (it.startsWith("192.168.")) 0 else if (it.startsWith("10.")) 1 else 2 },
            { it },
        ),
    ).mapNotNull(::lanPrefixFromIpv4).distinct().take(2)
}.getOrDefault(emptyList())

private fun hardwareKeyToManualChar(key: Key, shift: Boolean): String? = when (key) {
    Key.Zero, Key.NumPad0 -> "0"
    Key.One, Key.NumPad1 -> "1"
    Key.Two, Key.NumPad2 -> "2"
    Key.Three, Key.NumPad3 -> "3"
    Key.Four, Key.NumPad4 -> "4"
    Key.Five, Key.NumPad5 -> "5"
    Key.Six, Key.NumPad6 -> "6"
    Key.Seven, Key.NumPad7 -> "7"
    Key.Eight, Key.NumPad8 -> "8"
    Key.Nine, Key.NumPad9 -> "9"
    Key.Period, Key.NumPadDot -> "."
    Key.Semicolon -> if (shift) ":" else null
    Key.Backspace, Key.Delete -> "删除"
    else -> null
}

private val MANUAL_KEY_ROWS = listOf(
    listOf("1", "2", "3", "4", "5", "6"),
    listOf("7", "8", "9", "0", ".", ":"),
)

/** D-pad and touch friendly manual IP[:port] entry pad for Companion pairing. */
@Composable
internal fun ManualCompanionPad(
    value: String,
    onValueChange: (String) -> Unit,
    error: String,
    onError: (String) -> Unit,
    onConfirm: (CompanionPeer) -> Unit,
    onCancel: () -> Unit,
) {
    val isTv = LocalIsTv.current
    val accent = LocalAccent.current
    val prefixes = remember { detectLocalLanPrefixes().ifEmpty { listOf("192.168.") } }
    val firstFocus = remember { FocusRequester() }

    fun submit() {
        when (val res = parseManualCompanionAddress(value)) {
            is ManualAddressResult.Invalid -> onError(res.message)
            is ManualAddressResult.Valid -> {
                onError("")
                onConfirm(CompanionPeer(name = res.label, host = res.host, port = res.port))
            }
        }
    }

    LaunchedEffect(Unit) {
        runCatching { firstFocus.requestFocus() }
    }
    BackHandler { onCancel() }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .border(1.dp, TvColors.focusFill, RoundedCornerShape(14.dp))
            .padding(18.dp)
            .focusRestorer()
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                if (e.key == Key.Back || e.key == Key.Escape) {
                    onCancel()
                    return@onPreviewKeyEvent true
                }
                if (isTv) {
                    val ch = hardwareKeyToManualChar(e.key, e.isShiftPressed)
                    if (ch != null) {
                        onError("")
                        onValueChange(applyManualKey(value, ch))
                        return@onPreviewKeyEvent true
                    }
                }
                false
            },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text("手动输入电脑地址", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
        Text(
            "填写电脑「设置 › 客厅伴侣服务」里显示的 IP:端口（如 192.168.31.88:54321），也可只填 IP 自动查端口。",
            style = MaterialTheme.typography.bodySmall,
            color = TvColors.textDim,
        )
        if (isTv) {
            Text(
                value.ifEmpty { "例如 ${prefixes.first()}88:54321（遥控器方向键或数字键输入）" },
                style = MaterialTheme.typography.titleMedium,
                color = if (value.isEmpty()) TvColors.textFaint else TvColors.text,
                maxLines = 1,
                modifier = Modifier
                    .fillMaxWidth()
                    .background(TvColors.ground, RoundedCornerShape(10.dp))
                    .padding(horizontal = 14.dp, vertical = 12.dp),
            )
        } else {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(TvColors.ground, RoundedCornerShape(10.dp))
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                BasicTextField(
                    value = value,
                    onValueChange = {
                        onError("")
                        onValueChange(it.take(MAX_MANUAL_ADDR_LEN))
                    },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 28.dp).focusRequester(firstFocus),
                    singleLine = true,
                    textStyle = MaterialTheme.typography.titleMedium.copy(color = TvColors.text),
                    cursorBrush = SolidColor(accent),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { submit() }),
                    decorationBox = { field ->
                        Box(contentAlignment = Alignment.CenterStart) {
                            if (value.isEmpty()) {
                                Text("例如 ${prefixes.first()}88:54321（也可只填 IP）", color = TvColors.textFaint, style = MaterialTheme.typography.bodyMedium)
                            }
                            field()
                        }
                    },
                )
            }
        }
        if (error.isNotEmpty()) {
            Text(error, color = TvColors.danger, style = MaterialTheme.typography.bodySmall)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("快捷填入", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim)
            prefixes.forEachIndexed { idx, prefix ->
                PillButton(
                    text = prefix,
                    onClick = {
                        onError("")
                        onValueChange(prefix)
                    },
                    modifier = if (isTv && idx == 0) Modifier.focusRequester(firstFocus) else Modifier,
                )
            }
        }
        MANUAL_KEY_ROWS.forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { k ->
                    PillButton(k, {
                        onError("")
                        onValueChange(applyManualKey(value, k))
                    })
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            PillButton("删除", {
                onError("")
                onValueChange(applyManualKey(value, "删除"))
            })
            PillButton("清空", {
                onError("")
                onValueChange("")
            })
            PillButton("下一步：输入配对码", ::submit, selected = true)
            PillButton("取消", onCancel)
        }
    }
}
