package com.wails.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PetReplyPolicyTest {
    private val discarded = mutableListOf<String>()
    private val policy = PetReplyPolicy { discarded.add(it) }

    @Test fun cancellationRevokesTheWaitingPreviewAndLateResultsNeverWin() {
        policy.begin("first")
        policy.dismiss()
        policy.dismiss()
        assertEquals(listOf("first"), discarded)
        policy.begin("second")
        assertFalse(policy.accept("first", "late", true, 10, 11))
        assertTrue(policy.accept("second", "answer", true, 12, 15))
        assertFalse(policy.accept("second", "again", true, 30, 31))
        assertEquals(1L, policy.remaining(30_011))
        policy.dismiss()
        assertEquals(listOf("first", "second"), discarded)
        assertEquals(0L, policy.remaining(31))
    }

    @Test fun onlyTheCurrentVisibleReplyOpensOnceEvenWhenReturningToTheAppDismissesAllWindows() {
        policy.begin("first")
        assertTrue(policy.accept("first", "reply", true, 1, 1))
        policy.begin("second")
        assertFalse(policy.open("second", true, 5))
        assertTrue(policy.accept("second", "reply", true, 10, 10))
        assertFalse(policy.open("first", true, 11))
        assertTrue(policy.open("second", true, 30_009))
        assertFalse(policy.open("second", true, 30_009))
        policy.dismiss()
        assertEquals(0L, policy.remaining(30_009))
        assertEquals(listOf("first"), discarded)
    }

    @Test fun failedDisplayOrDismissalDiscardsTheAcceptedReplyExactlyOnce() {
        policy.begin("ready")
        assertTrue(policy.accept("ready", "reply", true, 1, 2))
        assertTrue(discarded.isEmpty())
        policy.dismiss()
        policy.dismiss()
        assertFalse(policy.open("ready", true, 3))
        assertEquals(listOf("ready"), discarded)
    }

    @Test fun expiredOrHiddenWindowCannotOpenBeforeTheNextVisibilityCheck() {
        policy.begin("expired")
        assertTrue(policy.accept("expired", "reply", true, 10, 10))
        assertFalse(policy.open("expired", true, 30_010))
        policy.begin("hidden")
        assertTrue(policy.accept("hidden", "reply", true, 50_000, 50_001))
        assertFalse(policy.open("hidden", false, 50_002))
        assertFalse(policy.open("hidden", true, 50_003))
        assertEquals(listOf("expired", "hidden"), discarded)
    }

    @Test fun hiddenOrEmptyRepliesAreConsumedWithoutReappearing() {
        for ((live, text) in listOf(false to "answer", true to "", true to "  \n")) {
            policy.begin("current")
            assertFalse(policy.accept("current", text, live, 20, 30))
            assertFalse(policy.accept("current", "again", true, 40, 50))
            assertEquals(0L, policy.remaining(60))
            policy.dismiss()
        }
        assertEquals(listOf("current", "current", "current"), discarded)
    }

    @Test fun delayedDeliveryDoesNotRestartTheThirtySecondLease() {
        policy.begin("one")
        assertTrue(policy.accept("one", "reply", true, 100, 3_100))
        assertEquals(27_000L, policy.remaining(3_100))
        assertEquals(0L, policy.remaining(30_100))
        policy.begin("two")
        assertFalse(policy.accept("two", "expired", true, 300, 30_300))
        assertEquals(0L, policy.remaining(30_301))
        assertEquals(listOf("one", "two"), discarded)
    }

    @Test fun bubbleClearsThePetOrStaysHiddenIfThereIsNoSpace() {
        assertEquals(132, PetReplyPolicy.top(200, 80, 60, 400, 8))
        assertEquals(88, PetReplyPolicy.top(0, 80, 60, 400, 8))
        assertEquals(-1, PetReplyPolicy.top(50, 80, 60, 200, 8))
    }
}
