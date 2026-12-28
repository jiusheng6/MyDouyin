package dev.margbug.mydouyin.tv.player

import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import kotlin.math.abs

/**
 * Codec-only Annex B initialization for the MStar half-interval timebase.
 * A stream can advertise its own timing in the SPS. If this disagrees with
 * MediaFormat, the driver may pace the Surface at the original frame rate.
 * Accept only a single matching progressive SPS. Never change picture data.
 */
internal object HevcSurfaceTiming {
    fun adapt(csd: ByteArray, rate: Int): ByteArray? {
        if (rate !in 48..60 || csd.size !in 16..65536) return null
        return try {
            val start = findStart(csd, 0)
            if (start != 0) return null
            var pos = start
            var result: ByteArray? = null
            while (pos < csd.size) {
                val header = pos + if (csd[pos + 2].toInt() == 1) 3 else 4
                val next = findStart(csd, header + 2)
                if (csd[header].toInt() == 66) {
                    if (result != null || csd[header + 1].toInt() != 1 || next - header !in 20..4096) return null
                    val payload = header + 2
                    val rbsp = unpack(csd, payload, next)
                    val bits = Bits(rbsp)
                    bits.toTiming()
                    val tick = bits.read(32)
                    val scale = bits.read(32)
                    if (tick <= 0 || scale !in 1..(Int.MAX_VALUE / 2) ||
                        abs(2.0 * scale / tick - rate) > 0.25) return null
                    val end = bits.pos
                    // Leave streams with a coupled picture/HRD clock alone.
                    if (bits.flag() || bits.flag()) return null
                    if (bits.flag()) {
                        bits.skip(3)
                        repeat(5) { bits.ue() }
                    }
                    if (bits.flag() || !bits.flag()) return null // extension, rbsp_stop_one_bit
                    while (bits.pos < rbsp.size * 8) if (bits.flag()) return null
                    val doubled = scale * 2
                    repeat(32) { i ->
                        val at = end - 32 + i
                        val shift = 7 - at % 8
                        val byte = rbsp[at / 8].toInt() and (1 shl shift).inv()
                        rbsp[at / 8] = (byte or (((doubled ushr (31 - i)) and 1) shl shift)).toByte()
                    }
                    result = csd.copyOfRange(0, payload) + pack(rbsp) + csd.copyOfRange(next, csd.size)
                }
                pos = next
            }
            result
        } catch (_: IndexOutOfBoundsException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        }
    }

    /**
     * Some first access units repeat the original SPS after csd-0. Align that
     * exact duplicate in the codec input slot only. Do not search slice data,
     * shift bytes, or accept a second/different parameter set.
     */
    class Repeat private constructor(private val source: ByteArray, private val target: ByteArray) {
        companion object {
            fun from(original: ByteArray, adapted: ByteArray): Repeat? {
                fun sps(data: ByteArray): ByteArray? {
                    var pos = findStart(data, 0)
                    while (pos < data.size) {
                        val header = pos + if (data[pos + 2].toInt() == 1) 3 else 4
                        if (header + 2 > data.size) return null
                        val next = findStart(data, header + 2)
                        if (data[header].toInt() == 66) return data.copyOfRange(header, next)
                        pos = next
                    }
                    return null
                }
                val source = sps(original) ?: return null
                val target = sps(adapted) ?: return null
                return if (source.size == target.size) Repeat(source, target) else null
            }
        }

        fun align(slot: ByteBuffer): Boolean {
            if (slot.isReadOnly) return false
            val end = minOf(slot.limit(), 8192)
            var match = -1
            var zeros = 0
            var header = -1
            for (i in 0 until end) {
                val b = slot.get(i).toInt() and 255
                if (b == 1 && zeros >= 2) {
                    if (i + 2 >= end) return false
                    if (header == match && match >= 0 && i - zeros != match + source.size) return false
                    header = i + 1
                    val type = (slot.get(header).toInt() ushr 1) and 63
                    if (type < 32) {
                        if (match < 0 || type !in 16..21 || header + 2 >= slot.limit()) return false
                        for (j in target.indices) slot.put(match + j, target[j])
                        return true
                    }
                    if (type == 33) {
                        if (match >= 0 || source.size > end - header) return false
                        for (j in source.indices) if (slot.get(header + j) != source[j]) return false
                        match = header
                    }
                } else if (header == -1 && b != 0) return false
                zeros = if (b == 0) zeros + 1 else 0
            }
            return false
        }
    }

    private fun findStart(data: ByteArray, from: Int): Int {
        for (i in from until data.size - 2) {
            if (data[i].toInt() != 0 || data[i + 1].toInt() != 0) continue
            if (data[i + 2].toInt() == 1 || (data[i + 2].toInt() == 0 &&
                    i + 3 < data.size && data[i + 3].toInt() == 1)) return i
        }
        return data.size
    }

    private fun unpack(data: ByteArray, start: Int, end: Int): ByteArray {
        val out = ByteArrayOutputStream()
        var zeros = 0
        for (i in start until end) {
            val b = data[i].toInt() and 255
            if (zeros == 2 && b == 3) {
                require(i + 1 < end && data[i + 1].toInt() in 0..3)
                zeros = 0
                continue
            }
            out.write(b)
            zeros = if (b == 0) zeros + 1 else 0
        }
        return out.toByteArray()
    }

    private fun pack(data: ByteArray): ByteArray {
        val out = ByteArrayOutputStream()
        var zeros = 0
        for (byte in data) {
            val b = byte.toInt() and 255
            if (zeros >= 2 && b <= 3) {
                out.write(3)
                zeros = 0
            }
            out.write(b)
            zeros = if (b == 0) zeros + 1 else 0
        }
        return out.toByteArray()
    }

    private class Bits(val data: ByteArray) {
        var pos = 0
        fun skip(n: Int) { pos += n }
        fun read(n: Int): Int {
            var value = 0
            repeat(n) {
                value = (value shl 1) or ((data[pos / 8].toInt() ushr (7 - pos % 8)) and 1)
                pos++
            }
            return value
        }
        fun flag() = read(1) != 0
        fun ue(): Int {
            var n = 0
            while (!flag()) require(++n <= 16)
            return (1 shl n) - 1 + read(n)
        }

        // H.265 sps_rbsp and vui_parameters. Reject unsupported profiles
        // instead of searching for a byte pattern in arbitrary codec data.
        fun toTiming() {
            skip(4)
            val layers = read(3)
            require(layers <= 6)
            skip(1 + 96)
            if (layers > 0) {
                val flags = read(16)
                repeat(layers) {
                    if (flags and (0x8000 ushr (2 * it)) != 0) skip(88)
                    if (flags and (0x4000 ushr (2 * it)) != 0) skip(8)
                }
            }
            require(ue() <= 15 && ue() == 1) // 4:2:0
            require(ue() in 1..1088 && ue() in 1..1952)
            if (flag()) repeat(4) { ue() }
            ue()
            ue()
            val poc = ue() + 4
            require(poc <= 16)
            repeat(if (flag()) layers + 1 else 1) { ue(); ue(); ue() }
            repeat(6) { ue() }
            require(!flag() || !flag()) // no custom scaling lists
            skip(2)
            if (flag()) {
                skip(8)
                ue()
                ue()
                skip(1)
            }
            val sets = ue()
            require(sets <= 64)
            var refs = 0
            repeat(sets) { index ->
                if (index > 0 && flag()) {
                    skip(1)
                    ue()
                    var count = 0
                    repeat(refs + 1) { if (flag() || flag()) count++ }
                    refs = count
                } else {
                    refs = ue() + ue()
                    require(refs <= 32)
                    repeat(refs) { ue(); skip(1) }
                }
            }
            if (flag()) {
                val count = ue()
                require(count <= 32)
                skip(count * (poc + 1))
            }
            skip(2)
            require(flag()) // vui_parameters_present_flag
            if (flag() && read(8) == 255) skip(32)
            if (flag()) skip(1)
            if (flag()) {
                skip(4)
                if (flag()) skip(24)
            }
            if (flag()) { ue(); ue() }
            skip(1)
            require(!flag()) // field_seq_flag
            skip(1)
            if (flag()) repeat(4) { ue() }
            require(flag()) // vui_timing_info_present_flag
        }
    }
}
