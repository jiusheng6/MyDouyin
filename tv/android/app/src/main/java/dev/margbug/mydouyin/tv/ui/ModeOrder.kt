package dev.margbug.mydouyin.tv.ui

import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo

private const val PREF_MODE_ORDER = "modeOrder"

/** The order of 切换平台's cards, by mode id, kept on this device (#1791). */
internal class ModeOrder(private val prefs: SharedPreferences) {
    private var ids by mutableStateOf(prefs.getString(PREF_MODE_ORDER, null)?.split(',').orEmpty())

    /** [modes] as arranged; ones never listed yet come last. */
    fun sorted(modes: List<Mode>): List<Mode> = modes.sortedBy { m -> ids.indexOf(m.id).takeIf { it >= 0 } ?: ids.size }

    fun isDefault(infos: List<ModeInfo>): Boolean = defaultOrder(infos).let { sorted(it) == it }

    /** Takes in what the core lists: a plugin installed since goes after all the others. */
    fun add(infos: List<ModeInfo>) = save((ids + defaultOrder(infos).map { it.id }).distinct())

    /** Puts [group] in its new order, in the places its modes already have; the rest, hidden ones too, stay. */
    fun arrange(group: List<Mode>) {
        val moved = group.map { it.id }
        val next = moved.iterator()
        save((ids + moved).distinct().map { if (it in moved) next.next() else it })
    }

    fun reset(infos: List<ModeInfo>) = save(defaultOrder(infos).map { it.id })

    private fun save(order: List<String>) {
        ids = order
        prefs.edit().putString(PREF_MODE_ORDER, order.joinToString(",")).apply()
    }

    private fun defaultOrder(infos: List<ModeInfo>): List<Mode> = ModeGroup.entries.flatMap { it.modes(infos) }
}
