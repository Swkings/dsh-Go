package com.wails.app

import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.ByteArrayInputStream
import java.io.IOException

class PhotoFileTest {
    @get:Rule val temp = TemporaryFolder()

    @Test fun formatsStreamOrderAndDuplicateGrants() {
        fun photos(extra: Any?, vararg clip: String) =
            ShareInput.attachments(extra, clip.toList(), String::class.java)
        val items = listOf("photo-a", "photo-b")
        assertEquals(items, photos(items, "photo-b", "photo-a"))
        assertEquals(items, photos(null, "photo-a", "photo-b", "photo-a"))
        assertEquals(listOf("one"), photos("one"))
        assertThrows(IllegalArgumentException::class.java) { photos(items, "other") }
        assertThrows(IllegalArgumentException::class.java) { photos(null) }
        for (valid in listOf("image/png", "image/jpeg", "image/*")) assertTrue(ShareInput.photoType(valid))
        for (other in listOf("image/gif", "image/svg+xml", "*/*", null)) assertFalse(ShareInput.photoType(other))
    }

    @Test fun preservesAspectAndSamplesBeforeDecoding() {
        assertEquals(2560, PhotoFile.fit(4032, 4032))
        assertEquals(1920, PhotoFile.fit(3024, 4032))
        assertEquals(1, PhotoFile.fit(1, 10000))
        assertEquals(320, PhotoFile.fit(320, 600))
        assertEquals(4, PhotoFile.sample(12000))
        assertEquals(1, PhotoFile.sample(2560))
    }

    @Test fun returnsOnlyEncodedPixelsInBoundedPartsAndKeepsNothingNamed() {
        val original = "metadata".toByteArray()
        val image = PhotoFile.prepare(temp.root, ByteArrayInputStream(original), { true }) { raw, out ->
            assertEquals(0, temp.root.list()!!.size)
            assertArrayEquals(original, ByteArray(original.size).also { raw.readFully(it) })
            out.write(ByteArray(PhotoFile.CHUNK + 1) { 42 })
            true
        }
        image.use {
            val first = it.next()
            assertEquals(PhotoFile.CHUNK + 2, first.size)
            assertEquals(0, first[0].toInt())
            assertEquals(1, first[1].toInt())
            assertTrue(first.drop(2).all { b -> b.toInt() == 42 })
            assertArrayEquals(byteArrayOf(0, 3, 42), it.next())
            assertThrows(IOException::class.java) { it.next() }
        }
        assertThrows(IOException::class.java) { image.next() }
        assertEquals(0, temp.root.list()!!.size)
    }

    @Test fun cancelledFailedOrOversizeEncodesNeverFallBackToOriginal() {
        val input = byteArrayOf(1, 2, 3)
        assertThrows(IOException::class.java) {
            PhotoFile.prepare(temp.root, ByteArrayInputStream(input), { false }) { _, _ -> error("cancelled") }
        }
        assertThrows(IOException::class.java) {
            PhotoFile.prepare(temp.root, ByteArrayInputStream(input), { true }) { _, out ->
                out.write(1)
                throw IOException()
            }
        }
        assertThrows(PhotoFile.TooLarge::class.java) {
            PhotoFile.prepare(temp.root, ByteArrayInputStream(input), { true }) { _, out ->
                val buffer = ByteArray(64 * 1024)
                repeat(1 + PhotoFile.MAX_OUTPUT / buffer.size) { out.write(buffer) }
                false
            }
        }
        assertEquals(0, temp.root.list()!!.size)
    }
}
