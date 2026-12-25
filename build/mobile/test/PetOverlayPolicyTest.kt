package com.wails.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PetOverlayPolicyTest {
    private val policy = PetOverlayPolicy()

    @Test fun screenOnDoesNotShowThePetUntilUnlockedAndInBackground() {
        assertTrue(policy.update("working", true, false, 0))
        assertFalse(policy.update("working", false, false, 1))
        assertFalse(policy.update("working", true, true, 2))
        assertFalse(policy.update("idle", true, true, 3))
        assertEquals(-1L, policy.dimIn(4))
        assertTrue(policy.update("idle", true, false, 5))
        assertEquals(9_998L, policy.dimIn(5))
        assertFalse(policy.update(null, true, false, 6))
        assertFalse(policy.update(null, false, true, 7))
        assertFalse(policy.update(null, true, false, 8))
        assertEquals(-1L, policy.dimIn(9))
    }

    @Test fun repeatedIdleDoesNotExtendTheDeadlineAndNewBackgroundStartsBright() {
        policy.update("idle", true, false, 100)
        policy.update("idle", true, false, 10_099)
        assertEquals(1L, policy.dimIn(10_099))
        assertEquals(0L, policy.dimIn(10_100))
        assertEquals(0.6f, PetOverlayPolicy.DIM_ALPHA, 0f)
        policy.update(null, true, false, 10_101)
        policy.update("idle", true, false, 10_102)
        assertEquals(10_000L, policy.dimIn(10_102))
    }

    @Test fun activityRestoresBrightnessUntilTenSecondsAfterItEnds() {
        for (mood in listOf("working", "thinking", "notification", "attention", "error")) {
            val machine = PetOverlayPolicy()
            machine.update("idle", true, false, 0)
            assertEquals(0L, machine.dimIn(10_000))
            machine.update(mood, true, false, 10_001)
            assertEquals(mood, -1L, machine.dimIn(90_000))
            machine.update("idle", true, false, 90_001)
            assertEquals(1L, machine.dimIn(100_000))
            assertEquals(0L, machine.dimIn(100_001))
        }
    }

    @Test fun dragRestartsTheDeadlineAndScreenOffCancelsTheGesture() {
        policy.update("idle", true, false, 0)
        policy.touch(true, 10_000)
        assertEquals(-1L, policy.dimIn(30_000))
        policy.touch(false, 31_000)
        assertEquals(1L, policy.dimIn(40_999))
        assertEquals(0L, policy.dimIn(41_000))
        policy.touch(true, 50_000)
        assertFalse(policy.update("idle", false, true, 51_000))
        assertEquals(-1L, policy.dimIn(61_000))
        assertTrue(policy.update("idle", true, false, 62_000))
        assertEquals(0L, policy.dimIn(62_000))
    }
}
