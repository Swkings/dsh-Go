package com.wails.app

import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.Base64
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PetSpeechTest {
    @Test fun onlyAnUnlockedForegroundWindowCanProceed() {
        fun allowed(visible: Boolean = true, pet: Boolean = true, screen: Boolean = true,
                    locked: Boolean = false, injecting: Boolean = false) =
            PetAskPolicy.voiceWindow(visible, pet, screen, locked, injecting)
        assertTrue(allowed())
        assertFalse(allowed(visible = false))
        assertFalse(allowed(pet = false))
        assertFalse(allowed(screen = false))
        assertFalse(allowed(locked = true))
        assertFalse(allowed(injecting = true))
    }

    @Test fun appendDoesNotReplaceANewerDraftOrTruncateText() {
        fun append(original: String, text: String) = PetAskPolicy.appendSpeech(original, original, text)
        assertEquals("测试🐋", append("", "测试🐋"))
        assertEquals(" 原 稿 \n测试🐋", append(" 原 稿 ", "测试🐋"))
        assertNull(PetAskPolicy.appendSpeech("before", "after", "text"))
        assertNull(append("old", " "))
        val before = "x".repeat(PetAskPolicy.MAX_TEXT - 3)
        assertEquals(before + "\n🐋", append(before, "🐋"))
        assertNull(append(before + "x", "🐋"))
    }

    @Test fun onlyActualBlocksAreIncludedInTheWave() {
        // Synthetic 300 ms fixture, manually stopped or stopped by the provider limit.
        for (limit in listOf(3, 600)) {
            val clip = PetSpeechClip(limit)
            val samples = ByteArray(9600) { it.toByte() }
            repeat(3) { index ->
                val block = samples.copyOfRange(index * 3200, (index + 1) * 3200)
                assertEquals(index + 1 == limit, clip.add(Base64.getEncoder().encodeToString(block)))
                assertEquals(index + 1, clip.frames())
            }
            val data = Base64.getDecoder().decode(clip.encoded())
            assertEquals(9644, data.size)
            val wav = ByteBuffer.wrap(data).order(ByteOrder.LITTLE_ENDIAN)
            assertEquals("RIFF", String(data, 0, 4, Charsets.US_ASCII))
            assertEquals(9636, wav.getInt(4))
            assertEquals("WAVEfmt ", String(data, 8, 8, Charsets.US_ASCII))
            assertEquals(16, wav.getInt(16))
            assertEquals(1, wav.getShort(20).toInt())
            assertEquals(1, wav.getShort(22).toInt())
            assertEquals(16000, wav.getInt(24))
            assertEquals(32000, wav.getInt(28))
            assertEquals(2, wav.getShort(32).toInt())
            assertEquals(16, wav.getShort(34).toInt())
            assertEquals("data", String(data, 36, 4, Charsets.US_ASCII))
            assertEquals(samples.size, wav.getInt(40))
            assertArrayEquals(samples, data.copyOfRange(44, data.size))
        }
    }
}
