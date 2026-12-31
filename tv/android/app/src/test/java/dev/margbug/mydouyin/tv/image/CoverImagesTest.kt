package dev.margbug.mydouyin.tv.image

import java.util.Base64
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CoverImagesTest {
    @Test fun acceptReflectsPlatformVersionAndActualHeifSupport() {
        val basic = "image/webp,image/jpeg,image/png;q=0.9"
        assertEquals(basic, buildAcceptHeader(27, false))
        assertEquals(basic, buildAcceptHeader(27, true))
        assertEquals(basic, buildAcceptHeader(28, false))
        assertEquals("image/heic,image/heif,$basic", buildAcceptHeader(28, true))
        assertEquals("image/avif,$basic", buildAcceptHeader(31, false))
        assertEquals("image/avif,image/heic,image/heif,$basic", buildAcceptHeader(31, true))
    }

    /** #1819: a cover already downloaded is found again after a restart and by the next answer's signature. */
    @Test fun coverKeyOutlivesTokenPortAndSignature() {
        fun url(port: Int, token: String, name: String, expires: Int) = "http://127.0.0.1:$port/api/v1/image?source=hongguo&token=$token&url=" +
            java.net.URLEncoder.encode("https://p3.example/$name.heic?lk3s=1&x-expires=$expires&x-signature=s$expires", "UTF-8")
        val key = coverCacheKey(url(4001, "a", "one", 1))
        assertEquals(key, coverCacheKey(url(4002, "b", "one", 2)))
        assertFalse(key == coverCacheKey(url(4001, "a", "two", 1)))
        assertFalse(key == coverCacheKey(url(4001, "a", "one", 1) + "&format=jpeg"))
    }

    @Test fun recognizesProbeAndHeifBrandsWithoutConsumingSource() {
        val probe = Base64.getDecoder().decode(PROBE_HEIC_BASE64)
        val source = Buffer().write(probe)
        assertTrue(HeifDecoder.isHeif(source))
        assertEquals(probe.size.toLong(), source.size)
        for (brand in listOf("heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1")) {
            assertTrue(brand, HeifDecoder.isHeif(Buffer().writeInt(24).writeUtf8("ftyp$brand")))
        }
        assertFalse(HeifDecoder.isHeif(Buffer().writeInt(24).writeUtf8("ftypavif")))
    }
}
