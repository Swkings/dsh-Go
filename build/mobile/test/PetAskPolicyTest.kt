package com.wails.app

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PetAskPolicyTest {
    private fun pending(kind: String = "approval", body: String = "write {\"path\":\"x\",\"content\":\"y\"}") =
        JSONObject().put("eventId", "event").put("kind", kind).put("text", body)

    @Test fun onlyACompleteShortProjectionMayBeAnswered() {
        assertTrue(PetAskPolicy.actionable(pending()))
        assertFalse(PetAskPolicy.actionable(pending("open")))
        assertFalse(PetAskPolicy.actionable(pending().put("eventId", "")))
        assertFalse(PetAskPolicy.actionable(pending(body = "••••••")))
        assertFalse(PetAskPolicy.actionable(pending(body = "x\u202ey")))
        assertTrue(PetAskPolicy.actionable(pending(body = "🐋".repeat(120))))
        assertFalse(PetAskPolicy.actionable(pending(body = "🐋".repeat(121))))
    }

    @Test fun choicesAreAllOrNoneAndRetainTheirOriginalOrder() {
        fun choices(vararg labels: String): Boolean {
            val request = pending("question", "Which route?").put("choices", JSONArray(labels.toList()))
            val allowed = PetAskPolicy.actionable(request)
            val restored = request.getJSONArray("choices")
            assertEquals(labels.toList(), List(restored.length()) { restored.getString(it) })
            return allowed
        }
        assertTrue(choices("海", "空", "山"))
        assertTrue(choices("a".repeat(24)))
        assertFalse(choices())
        assertFalse(choices("海", "海"))
        assertFalse(choices("a", "b", "c", "d"))
        for (bad in listOf("a".repeat(25), "a\nb", "a\tb", " a", "a\u2069", "")) {
            assertFalse(choices("yes", bad))
        }
    }

    @Test fun computerPickerNeverReordersOrSkipsAnIdentity() {
        val a = "a123456789abcdef"
        val b = "b123456789abcdef"
        fun list(vararg ids: Any) = PetAskPolicy.computerIds(JSONObject().put("computers", JSONArray(ids.toList())))
        assertEquals(listOf(b, a), list(b, a)?.toList())
        assertTrue(PetAskPolicy.computerIds(JSONObject()).isEmpty())
        assertNull(PetAskPolicy.computerIds(JSONObject().put("issue", "failed")))
        assertNull(PetAskPolicy.computerIds(null))
        for (bad in listOf(a, 1234567890123456L, b + " ", "", b.drop(1), "a".repeat(15) + "\u202e")) {
            assertNull(list(a, bad, b))
        }
    }

    @Test fun evenAFourLinePromptMustBeCompletelyVisible() {
        assertTrue(PetAskPolicy.fits(4, 78, 78, false))
        assertFalse(PetAskPolicy.fits(4, 77, 78, false))
        assertFalse(PetAskPolicy.fits(4, 78, 78, true))
        assertFalse(PetAskPolicy.fits(5, 78, 78, false))
        assertFalse(PetAskPolicy.fits(0, 0, 0, false))
    }

    @Test fun aTouchStartedEarlyOrObscuredMidStrokeCannotRecoverUntilTheNextDown() {
        val gesture = PetAskPolicy.Gesture()
        fun touch(down: Boolean, time: Long = 800, live: Boolean = true, injecting: Boolean = false, flags: Int = 0) =
            gesture.accept(down, time, 200 + PetAskPolicy.DELAY_MS, live, injecting, flags)

        assertFalse(touch(true, 799))
        assertFalse(touch(false))
        for (flag in listOf(1, 2, 3)) {
            assertTrue(touch(true))
            assertFalse(touch(false, flags = flag))
            assertFalse(touch(false))
        }
        assertFalse(touch(true, injecting = true))
        assertFalse(touch(false))
        assertTrue(touch(true))
        assertFalse(touch(false, live = false))
        assertFalse(touch(false))
        assertTrue(touch(true))
        assertTrue(touch(false))
    }
}
