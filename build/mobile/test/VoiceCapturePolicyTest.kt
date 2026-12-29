package com.wails.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceCapturePolicyTest {
    private val policy = VoiceCapturePolicy()

    @Test fun captureRequiresVisibleStartAndServiceConfirmation() {
        assertFalse(policy.start(1, false))
        assertTrue(policy.start(1, true))
        assertFalse(policy.mode(1, true))
        policy.active = true
        assertTrue(policy.mode(1, true))
        policy.active = false
        assertFalse(policy.mode(2, true))
        assertFalse(policy.start(1, true))
        assertTrue(policy.start(2, true))
        assertFalse(policy.owns(1))
        assertTrue(policy.owns(2))
        assertFalse(policy.mode(1, true))
    }

    @Test fun oneAcknowledgementPerBlockInTheCurrentInterval() {
        policy.start(1, true)
        policy.active = true
        assertTrue(policy.mode(1, true))
        assertFalse(policy.acknowledge(1))
        assertEquals(1L, policy.sent())
        assertTrue(policy.acknowledge(1))
        assertFalse(policy.acknowledge(1))
        policy.sent()
        assertTrue(policy.mode(2, false))
        assertFalse(policy.acknowledge(1))
        assertTrue(policy.mode(3, true))
        policy.sent()
        assertFalse(policy.acknowledge(1))
        assertTrue(policy.acknowledge(3))
        assertFalse(policy.mode(2, false))
    }

    @Test fun lateTranscriptionCannotBeSentAfterNotificationMuteEvenWhenUnmuted() {
        policy.start(1, true)
        policy.active = true
        assertFalse(policy.canSubmit(0))
        policy.mode(1, true)
        policy.mode(2, false)
        assertTrue(policy.canSubmit(2))
        policy.setMuted(true)
        policy.setMuted(false)
        assertFalse(policy.canSubmit(2))
        policy.mode(3, true)
        policy.mode(4, false)
        assertFalse(policy.canSubmit(2))
        assertTrue(policy.canSubmit(4))
        policy.active = false
        assertFalse(policy.canSubmit(4))
    }

    @Test fun muteStopsDeliveryAndCannotBeUndoneByAQueuedListen() {
        policy.start(2, true)
        policy.active = true
        policy.mode(1, true)
        policy.sent()
        policy.setMuted(true)
        policy.setMuted(true)
        assertTrue(policy.muted)
        assertFalse(policy.acknowledge(1))
        assertFalse(policy.mode(2, true))
        policy.setMuted(false)
        assertFalse(policy.muted)
        assertFalse(policy.mode(1, true))
        assertTrue(policy.mode(3, true))
        policy.newDocument()
        assertFalse(policy.owns(2))
        assertFalse(policy.mode(4, true))
        assertTrue(policy.start(1, true))
    }
}
