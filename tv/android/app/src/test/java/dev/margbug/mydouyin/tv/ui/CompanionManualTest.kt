package dev.margbug.mydouyin.tv.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CompanionManualTest {
    @Test
    fun parsesIpWithPortAndHostOnly() {
        assertEquals(
            ManualAddressResult.Valid("192.168.31.88", 54321, "192.168.31.88:54321"),
            parseManualCompanionAddress("192.168.31.88:54321"),
        )
        assertEquals(
            ManualAddressResult.Valid("192.168.31.88", 0, "192.168.31.88"),
            parseManualCompanionAddress("192.168.31.88"),
        )
        assertEquals(
            ManualAddressResult.Valid("100.91.147.39", 54321, "100.91.147.39:54321"),
            parseManualCompanionAddress("http://100.91.147.39：54321/"),
        )
    }

    @Test
    fun parsesDomainNames() {
        val nas = ManualAddressResult.Valid("nas.my-home.example.com", 54321, "nas.my-home.example.com:54321")
        assertEquals(nas, parseManualCompanionAddress("nas.my-home.example.com:54321"))
        assertEquals(nas, parseManualCompanionAddress("http://nas.my-home.example.com:54321/"))
        assertEquals(ManualAddressResult.Valid("nas.example.com", 0, "nas.example.com"), parseManualCompanionAddress("nas.example.com"))
    }

    @Test
    fun rejectsMalformedIpOrPort() {
        assertTrue(parseManualCompanionAddress("") is ManualAddressResult.Invalid)
        assertTrue(parseManualCompanionAddress("192.168.31.") is ManualAddressResult.Invalid)
        assertTrue(parseManualCompanionAddress("192.168.999.1:54321") is ManualAddressResult.Invalid)
        assertTrue(parseManualCompanionAddress("192.168.31.88:0") is ManualAddressResult.Invalid)
        assertTrue(parseManualCompanionAddress("192.168.31.88:70000") is ManualAddressResult.Invalid)
        assertTrue(parseManualCompanionAddress("192.168.31.88:") is ManualAddressResult.Invalid)
    }

    @Test
    fun extractsPrivateLanPrefixOnly() {
        assertEquals("192.168.31.", lanPrefixFromIpv4("192.168.31.105"))
        assertEquals("10.0.1.", lanPrefixFromIpv4("10.0.1.8"))
        assertEquals("172.20.5.", lanPrefixFromIpv4("172.20.5.9"))
        assertNull(lanPrefixFromIpv4("169.254.1.2"))
        assertNull(lanPrefixFromIpv4("100.91.147.39"))
    }

    @Test
    fun appliesKeypadEdits() {
        var s = applyManualKey("192.168.31.", "8")
        s = applyManualKey(s, "8")
        s = applyManualKey(s, ":")
        s = applyManualKey(s, "5")
        assertEquals("192.168.31.88:5", s)
        assertEquals("192.168.31.88:", applyManualKey(s, "删除"))
        assertEquals("", applyManualKey(s, "清空"))
    }
}
