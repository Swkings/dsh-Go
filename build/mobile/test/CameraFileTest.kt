package com.wails.app

import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.IOException

class CameraFileTest {
    @get:Rule val temp = TemporaryFolder()

    @Test fun replacesOnlyStaleCameraOutput() {
        val other = temp.newFile("unrelated")
        val stale = CameraFile(temp.root).create()
        stale.writeText("interrupted")
        val current = CameraFile(temp.root).create()
        assertTrue(other.exists())
        assertFalse(stale.exists())
        assertNotEquals(stale, current)
        assertEquals("chat-camera", current.parentFile.name)
        assertEquals(0L, current.length())
    }

    @Test fun unlinksTheSourceBeforeEncodingAndOnlyForwardsCleanChunks() {
        val file = CameraFile(temp.root).create()
        file.writeText("sensitive metadata")
        val chunks = mutableListOf<ByteArray>()
        CameraFile.deliver(file, { true }, { raw, out ->
            assertFalse(file.exists())
            assertEquals("sensitive metadata", raw.readLine())
            out.write(ByteArray(PhotoFile.CHUNK + 1) { 42 })
            false
        }) { chunks.add(it) }
        assertEquals(2, chunks.size)
        assertArrayEquals(byteArrayOf(0, 0) + ByteArray(PhotoFile.CHUNK) { 42 }, chunks.first())
        assertArrayEquals(byteArrayOf(0, 2, 42), chunks.last())
        assertEquals(0, file.parentFile.list()!!.size)
    }

    @Test fun cancelledOrFailedEncodesDoNotDeliverOrRetainOriginals() {
        val camera = CameraFile(temp.root)
        for (active in listOf(false, true)) {
            val file = camera.create()
            file.writeText("raw photo")
            assertThrows(IOException::class.java) {
                CameraFile.deliver(file, { active }, { _, out ->
                    assertTrue(active)
                    out.write(1)
                    throw IOException()
                }) { fail("unexpected photo") }
            }
            assertEquals(0, file.parentFile.list()!!.size)
        }
    }
}
