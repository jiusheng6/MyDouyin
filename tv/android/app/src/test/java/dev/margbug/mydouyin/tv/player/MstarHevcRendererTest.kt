package dev.margbug.mydouyin.tv.player

import android.media.MediaCodec
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.exoplayer.mediacodec.MediaCodecAdapter
import java.lang.reflect.Proxy
import androidx.media3.common.util.UnstableApi
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26])
@OptIn(UnstableApi::class)
class MstarHevcRendererTest {
    // HEVC headers from the generated 25 fps test clip. Expected SPS cross-checked
    // with FFmpeg hevc_metadata=tick_rate=50/1, retaining the original VPS/PPS.
    private fun hex(value: String) = value.chunked(2).map { it.toInt(16).toByte() }.toByteArray()
    private val csd = "0000000140010c01ffff016000000300900000030000030078959409" +
        "00000001420101016000000300900000030000030078a0021c801e0596565924caf0168080000003008000000c84" +
        "000000014401c172b46240"

    @Test fun surfaceTimingOnlyChangesPrivateSpsTimeScale() {
        for ((source, expected, rate) in listOf(
            Triple("0c84", "1904", 50), Triple("0f04", "1e04", 60), Triple("0c04", "1804", 48)
        )) {
            val bytes = hex(csd.replace("0c84", source))
            val copy = bytes.copyOf()
            val adapted = requireNotNull(HevcSurfaceTiming.adapt(bytes, rate))
            assertTrue(adapted.contentEquals(hex(csd.replace("0c84", expected))))
            assertTrue(copy.contentEquals(bytes))
            assertNull(HevcSurfaceTiming.adapt(adapted, rate))
        }
    }

    @Test fun repeatedSpsMatchesPrivateTimingWithoutMovingOrChangingPictureBytes() {
        val original = hex(csd)
        val adapted = requireNotNull(HevcSurfaceTiming.adapt(original, 50))
        val repeat = requireNotNull(HevcSurfaceTiming.Repeat.from(original, adapted))
        for (delimiter in listOf("000001", "00000001")) {
            val sample = hex(csd.replace("00000001", delimiter) + delimiter + "2601aabc")
            val slot = java.nio.ByteBuffer.allocateDirect(sample.size)
            slot.put(sample)
            slot.flip()
            assertTrue(repeat.align(slot))
            assertEquals(0, slot.position())
            assertEquals(sample.size, slot.limit())
            assertFalse(repeat.align(slot))
            val bytes = ByteArray(sample.size)
            slot.get(bytes)
            assertTrue(hex(csd.replace("0c84", "1904").replace("00000001", delimiter) +
                delimiter + "2601aabc").contentEquals(bytes))
        }
        assertTrue(hex(csd).contentEquals(original))
    }

    @Test fun ambiguousAndIncompleteFirstAccessUnitsPassThroughUnchanged() {
        val original = hex(csd)
        val adapted = requireNotNull(HevcSurfaceTiming.adapt(original, 50))
        val repeat = requireNotNull(HevcSurfaceTiming.Repeat.from(original, adapted))
        val irap = "0000012601aabc"
        for (bad in listOf(csd + csd + irap, csd.replace("0c84", "0f04") + irap,
            csd + "0000010201aabb", irap + csd + irap, csd + "00000126",
            csd.replace("0c84", "0c84ab") + irap, csd, irap, "")) {
            val bytes = hex(bad)
            assertFalse(repeat.align(java.nio.ByteBuffer.wrap(bytes)))
            assertTrue(hex(bad).contentEquals(bytes))
        }
        assertFalse(repeat.align(java.nio.ByteBuffer.wrap(hex(csd + irap)).asReadOnlyBuffer()))
        assertNull(HevcSurfaceTiming.Repeat.from(original, hex(csd.replace("0c84", "190411"))))
    }

    @Test fun surfaceTimingRejectsMissingConflictingOrTruncatedInitialization() {
        val sample = hex(csd)
        assertNull(HevcSurfaceTiming.adapt(sample, 60))
        assertNull(HevcSurfaceTiming.adapt(sample + sample, 50))
        assertNull(HevcSurfaceTiming.adapt(ByteArray(65_537), 50))
        assertNull(HevcSurfaceTiming.adapt(hex(csd.replace("0c84", "0ca4")), 50))
        repeat(sample.size - 11) { len ->
            assertNull(HevcSurfaceTiming.adapt(sample.copyOf(len), 50))
        }
    }

    @Test fun onlyPortraitMstarHevcWithinDisplayBudgetGetsTheHint() {
        val name = "OMX.MS.HEVC.Decoder"
        val format = Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H265)
            .setWidth(1080).setHeight(1924).setFrameRate(25f).build()
        assertEquals(50, mstarSurfaceRate(name, format, 60f))
        assertEquals(0, mstarSurfaceRate("OMX.vendor.HEVC", format, 60f))
        assertEquals(0, mstarSurfaceRate(name, format, 48f))
        assertEquals(0, mstarSurfaceRate(name, format.buildUpon().setHeight(720).build(), 60f))
        assertEquals(0, mstarSurfaceRate(name, format.buildUpon().setFrameRate(60f).build(), 60f))
        assertEquals(0, mstarSurfaceRate(name,
            format.buildUpon().setSampleMimeType(MimeTypes.VIDEO_H264).build(), 60f))
    }

    @Test fun adapterRestoresReorderedOutputTimesWithoutChangingConfigOrEos() {
        val times = ArrayList<Long>()
        val type = MediaCodecAdapter::class.java
        val fake = Proxy.newProxyInstance(type.classLoader, arrayOf(type)) { _, method, args ->
            when (method.name) {
                "queueInputBuffer" -> times.add(args[3] as Long)
                "dequeueOutputBufferIndex" -> 1
                "flush" -> times.clear()
                else -> error(method.name)
            }
        } as MediaCodecAdapter
        val bytes = hex(csd)
        val adapted = requireNotNull(HevcSurfaceTiming.adapt(bytes, 50))
        val adapter = MstarAdapter(fake, requireNotNull(HevcSurfaceTiming.Repeat.from(bytes, adapted)))
        val config = MediaCodec.BUFFER_FLAG_CODEC_CONFIG
        val eos = MediaCodec.BUFFER_FLAG_END_OF_STREAM
        repeat(2) {
            adapter.queueInputBuffer(0, 0, 10, 301L, config)
            adapter.queueInputBuffer(0, 0, 10, 80_001L, 0)
            adapter.queueInputBuffer(0, 0, 10, 40_001L, 0)
            adapter.queueInputBuffer(0, 0, 0, 123L, eos)
            assertEquals(listOf(301L, 40_000L, 20_000L, 123L), times)
            fun output(index: Int, flags: Int): Long {
                val info = MediaCodec.BufferInfo()
                info.set(0, if (flags == eos) 0 else 10, times[index], flags)
                assertEquals(1, adapter.dequeueOutputBufferIndex(info))
                return info.presentationTimeUs
            }
            assertEquals(301L, output(0, config))
            assertEquals(40_001L, output(2, 0))
            assertEquals(80_001L, output(1, 0))
            assertEquals(123L, output(3, eos))
            adapter.flush()
        }
    }

    @Test fun codecTimebaseIsExactForReorderedAndRoundedTimestampsAcrossFlushes() {
        val map = CodecTimebase()
        repeat(300) { gop ->
            val start = 1_000_000_001L + gop * 160_000L
            val times = listOf(start, start + 120_001, start + 40_001, start + 80_000)
            val encoded = times.map(map::encode)
            assertEquals(60_001L, encoded[1] - encoded[0])
            for (i in listOf(0, 2, 3, 1)) assertEquals(times[i], map.restore(encoded[i]))
        }
        val points = listOf(-21L, -1L, 0L, 1L, 2L, 2L, 33_333L, 66_667L)
        val keys = points.map(map::encode)
        assertEquals(points.size, keys.distinct().size)
        for (i in points.indices.reversed()) assertEquals(points[i], map.restore(keys[i]))
        map.encode(200L)
        map.reset()
        assertEquals(100L, map.encode(201L))
        assertEquals(201L, map.restore(100L))
    }
}
