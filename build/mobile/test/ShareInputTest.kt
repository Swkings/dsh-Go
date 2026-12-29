package com.wails.app

import java.io.ByteArrayInputStream
import java.io.IOException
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

    @Test fun regularDocumentsUseNarrowTypesAndOriginalBudgets() {
        val types = mapOf(
            "application/pdf" to ".pdf",
            "application/vnd.openxmlformats-officedocument.wordprocessingml.document" to ".docx",
            "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" to ".xlsx",
            "application/vnd.openxmlformats-officedocument.presentationml.presentation" to ".pptx",
        )
        for ((mime, suffix) in types) {
            assertTrue(ShareInput.documentType(mime))
            assertTrue(ShareInput.matchesDocument(mime, "example" + suffix.uppercase()))
            assertFalse(ShareInput.matchesDocument(mime, "example.txt"))
            assertFalse(ShareInput.matchesDocument("text/plain", "example$suffix"))
        }
        for (mime in listOf("application/zip", "application/x-executable", "application/msword", "*/*"))
            assertFalse(ShareInput.documentType(mime))
        assertTrue(ShareInput.matchesDocument("text/*", "document.md"))
        assertFalse(ShareInput.matchesDocument("text/plain", "example.dshgo"))
        assertEquals(200 shl 20, ShareInput.FILE_LIMIT)
        assertEquals(400 shl 20, ShareInput.TOTAL_LIMIT)
    }

    @Test fun mixedSharesClassifyEachItemAndKeepItsType() {
        assertTrue(ShareInput.multipleType("*/*"))
        assertTrue(ShareInput.multipleType("application/*"))
        assertFalse(ShareInput.documentType("*/*"))
        assertFalse(ShareInput.photoType("*/*"))
        assertFalse(ShareInput.multipleType(ReplayFile.TYPE))
        val items = listOf("application/pdf", "image/png", "text/plain", "image/jpeg", "text/csv")
        val parts = ShareInput.split(items.indices.toList()) { items[it] }
        assertEquals(listOf(1, 3), parts.images)
        assertEquals(listOf(0, 2, 4), parts.files)
        assertEquals(listOf("application/pdf", "text/plain", "text/csv"), parts.types)
        assertArrayEquals(byteArrayOf(0, 2, 3) + "备注".toByteArray(), parts.header("备注"))
        for (bad in listOf(null, "*/*", "text/*", "image/*", ReplayFile.TYPE, "application/zip", "image/svg+xml")) {
            assertThrows(IOException::class.java) {
                ShareInput.split(listOf("image/jpeg", bad, "text/plain")) { it }
            }
        }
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
