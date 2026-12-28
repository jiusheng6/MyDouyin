package dev.margbug.mydouyin.tv.ui

import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import kotlinx.serialization.Serializable

/** 私信 among 抖音's top tabs on a phone: a page of the app's own, so the core does not list it (#1708). */
internal val INBOX_TAB = ChannelTab("phone:inbox", "私信")

/** [m]'s [tabs] as the phone's top strip has them before the user arranges them: 抖音's with 私信 after 推荐. */
internal fun stripTabs(m: Mode, tabs: List<ChannelTab>): List<ChannelTab> {
    if (m != Mode.DOUYIN) return tabs
    val at = tabs.indexOfFirst { it.id == "recommend" }.let { if (it >= 0) it + 1 else tabs.size }
    return tabs.take(at) + INBOX_TAB + tabs.drop(at)
}

/** How the user arranged one mode's top tabs, by channel id (#1494). */
@Serializable
internal data class TabLayout(val order: List<String> = emptyList(), val hidden: List<String> = emptyList()) {
    /** [tabs] in the user's order; ones the core added since come last, in its order. */
    fun sorted(tabs: List<ChannelTab>): List<ChannelTab> =
        tabs.sortedBy { tab -> order.indexOf(tab.id).takeIf { it >= 0 } ?: order.size }

    /** [sorted] without the hidden ones; all of them when only hidden ones loaded, so a mode never opens with none. */
    fun shown(tabs: List<ChannelTab>): List<ChannelTab> =
        sorted(tabs).let { sorted -> sorted.filter { it.id !in hidden }.ifEmpty { sorted } }

    /** [id] swapped with its neighbour in [tabs]; tabs that did not load this time keep their places. */
    fun moved(tabs: List<ChannelTab>, id: String, step: Int): TabLayout {
        val ids = sorted(tabs).map { it.id }
        val from = ids.indexOf(id)
        val other = ids.getOrNull(from + step)
        if (from < 0 || other == null) return this
        return copy(order = (order + ids).distinct().map { if (it == id) other else if (it == other) id else it })
    }
}

private const val PREF_TAB_LAYOUTS = "tabLayouts"

/** Every mode's [TabLayout], kept on this device. */
internal class TabLayouts(private val prefs: SharedPreferences) {
    private var byMode by mutableStateOf(
        prefs.getString(PREF_TAB_LAYOUTS, null)
            ?.let { runCatching { CoreJson.decodeFromString<Map<String, TabLayout>>(it) }.getOrNull() }.orEmpty(),
    )

    fun of(m: Mode): TabLayout = byMode[m.id] ?: TabLayout()

    fun update(m: Mode, transform: (TabLayout) -> TabLayout) {
        byMode = byMode + (m.id to transform(of(m)))
        prefs.edit().putString(PREF_TAB_LAYOUTS, CoreJson.encodeToString(byMode)).apply()
    }
}
