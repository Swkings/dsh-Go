package com.wails.app

import java.io.ByteArrayInputStream
import org.junit.Assert.*
import org.junit.Test

class ShareInputTest {
    @Test fun textFromExtrasThenClipAndBareWebTitles() {
        fun text(extra: Any?, title: String? = null, vararg clip: CharSequence) =
            ShareInput.text(extra, clip.toList(), title)
        assertEquals("", text(null, "Subject only"))
        assertEquals("one\n\ntwo", text(listOf(" one ", "", "two"), "Subject", "clip"))
        assertEquals("one\n\ntwo", text(null, null, " one ", "two"))
        val url = "https://example.invalid/page"
        assertEquals("Title\n$url", text(url, " Title "))
        assertEquals(url, text(url, "page"))
        assertEquals("see $url", text("see $url", "Title"))
        assertEquals("dshgo://example", text("dshgo://example", "Title"))
        assertEquals("<b>example</b>", text("<b>example</b>", "Title"))
    }

    @Test fun actualUTF8StatusAndLimit() {
        val text = "🎵".repeat(ShareInput.MAX_TEXT / 2)
        val data = ShareInput.read(text)
        assertEquals(0, data.first().toInt())
        assertEquals(text, String(data, 1, data.size - 1, Charsets.UTF_8))
        assertSame(ReplayFile.TOO_LARGE, ShareInput.read(text + "!"))
        assertSame(ReplayFile.TOO_LARGE, ShareInput.read(ShareInput.text(listOf(text, "extra"), emptyList(), null)))
    }

    @Test fun onlyBoundedTextDocuments() {
        for (type in listOf("text/plain", "text/csv", "text/markdown", "text/*", "application/json"))
            assertTrue(ShareInput.documentType(type))
        for (type in listOf(null, "*/*", "text/html", "application/octet-stream", "image/png", ReplayFile.TYPE))
            assertFalse(ShareInput.documentType(type))
        val size = 3 shl 17
        val data = ByteArray(size + 2) { it.toByte() }
        val stream = object : ByteArrayInputStream(data) {
            override fun read(b: ByteArray, off: Int, len: Int): Int = super.read(b, off, minOf(len, 113))
        }
        val first = ShareInput.documentChunk(stream, data.size)
        val last = ShareInput.documentChunk(stream, 2)
        assertEquals(size + 1, first.size)
        assertEquals(0, first[0].toInt())
        assertArrayEquals(data, first.copyOfRange(1, first.size) + last.copyOfRange(1, last.size))
        assertArrayEquals(byteArrayOf(0), ShareInput.documentChunk(stream, 0))
        assertSame(ReplayFile.TOO_LARGE, ShareInput.documentChunk(data.inputStream(), 0))
        assertSame(ReplayFile.TOO_LARGE, ShareInput.documentChunk(data.inputStream(), 15))
    }

    @Test fun streamMustBeSingleAndMatchClipGrant() {
        fun stream(extra: Any?, vararg clip: String): String? =
            ShareInput.stream(extra, clip.toList(), String::class.java)
        val file = "content://external/one"
        assertEquals(file, stream(file, file))
        assertEquals(file, stream(listOf(file)))
        assertEquals(file, stream(null, file))
        assertNull(stream(null))
        assertThrows(IllegalArgumentException::class.java) { stream(listOf(file, "other")) }
        assertThrows(IllegalArgumentException::class.java) { stream(file, "other") }
        assertThrows(IllegalArgumentException::class.java) { stream(null, file, "other") }
        assertThrows(ClassCastException::class.java) { stream(false) }
        val app = "org.example"
        for (own in listOf(null, "", app, "$app.files", "7@$app.files", "other;$app"))
            assertFalse(ShareInput.external(own, app))
        assertTrue(ShareInput.external("org.example2", app))
    }
}
