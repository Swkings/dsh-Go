package com.wails.app

import java.io.ByteArrayInputStream
import org.junit.Assert.*
import org.junit.Test

class ReplayFileTest {
    @Test fun onlyReadGrantsForSupportedContent() {
        for (type in listOf(ReplayFile.TYPE, "application/octet-stream", null)) {
            assertTrue(ReplayFile.accepts("content", type, true))
            assertFalse(ReplayFile.accepts("content", type, false))
            for (scheme in listOf("file", "https", "dshgo", null)) {
                assertFalse(ReplayFile.accepts(scheme, type, true))
            }
        }
        assertFalse(ReplayFile.accepts("content", "text/plain", true))
    }

    @Test fun refusesCancellationWrongNameAndKnownOversizeBeforeOpening() {
        fun blocked(name: String?, known: Long = -1, current: Boolean = true) =
            ReplayFile.read(name, false, known, { current }) { error("unexpected open") }
        assertNull(blocked("ok.dshgo", current = false))
        assertSame(ReplayFile.READ, blocked(null))
        assertSame(ReplayFile.READ, blocked("wrong.dshgo.exe"))
        assertSame(ReplayFile.TOO_LARGE, blocked("x.dshgo", ReplayFile.LIMIT + 1L))
    }

    @Test fun onlyReadOneByteBeyondLimitEvenWhenSizeIsWrong() {
        val bytes = ByteArray(ReplayFile.LIMIT + 1024) { it.toByte() }
        val exact = ReplayFile.read("回放.DSHGO", false, -1, { true }) {
            ByteArrayInputStream(bytes, 0, ReplayFile.LIMIT)
        }
        assertEquals(ReplayFile.LIMIT + 1, exact.size)
        assertEquals(0, exact[0].toInt())
        assertArrayEquals(bytes.copyOf(ReplayFile.LIMIT), exact.copyOfRange(1, exact.size))
        val input = ByteArrayInputStream(bytes)
        assertSame(ReplayFile.TOO_LARGE, ReplayFile.read(null, true, 1, { true }) { input })
        assertEquals(1023, input.available())
    }

    @Test fun stopsReadingWhenAReplacementArrives() {
        var closed = false
        val input = object : ByteArrayInputStream(ByteArray(50000)) {
            override fun close() { closed = true }
        }
        assertNull(ReplayFile.read(null, true, -1, { input.available() == 50000 }) { input })
        assertTrue(closed)
        assertTrue(input.available() in 1..49999)
    }
}
