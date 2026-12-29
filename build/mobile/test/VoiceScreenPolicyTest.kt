package com.wails.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceScreenPolicyTest {
    private val screen = VoiceScreenPolicy()
    private val replies = mutableListOf<String>()

    private fun send(message: String, foreground: Boolean = true, permitted: Boolean = true) =
        screen.update(message, foreground, permitted) { replies.add(it) }

    @Test fun captureAndScreenShareThePackagedOrigin() {
        assertTrue(VoiceScreenPolicy.local("https", "wails.localhost"))
        assertFalse(VoiceScreenPolicy.local("http", "wails.localhost"))
        assertFalse(VoiceScreenPolicy.local("https", "wails.localhost:8080"))
        assertFalse(VoiceScreenPolicy.local("https", "wails.localhost.example"))
    }

    @Test fun holdNeedsBothTheWebViewGrantAndCurrentForegroundPermission() {
        assertFalse(send("watch:1"))
        screen.granted()
        assertFalse(send("hold:1"))
        assertFalse(send("watch:2", foreground = false))
        screen.granted()
        assertFalse(send("watch:3", permitted = false))
        assertEquals(listOf("cancel:1", "cancel:2", "cancel:3"), replies)
        assertFalse(send("hold:bad"))
        screen.granted()
        assertFalse(send("watch:4"))
        assertTrue(send("hold:4"))
        assertFalse(send("release:4"))
    }

    @Test fun permissionLossReleasesEvenOnADuplicateHold() {
        screen.granted()
        assertFalse(send("watch:1"))
        assertTrue(send("hold:1"))
        assertFalse(send("hold:1", permitted = false))
        assertFalse(send("hold:1"))
        assertEquals(listOf("cancel:1"), replies)
    }

    @Test fun pauseWhilePromptingHasNoOwnerAndAReleasedCallCannotCancelDictation() {
        screen.pause()
        screen.granted()
        assertFalse(send("watch:1"))
        assertTrue(send("hold:1"))
        assertFalse(send("release:1"))
        screen.granted()
        screen.pause()
        assertTrue(replies.isEmpty())
    }

    @Test fun pauseAfterGrantCancelsEvenWhenRegistrationArrivesAfterResume() {
        screen.granted()
        screen.pause()
        assertFalse(send("watch:1"))
        assertFalse(send("hold:1"))
        screen.granted()
        assertFalse(send("watch:1"))
        assertFalse(send("hold:1"))
        assertEquals(listOf("cancel:1"), replies)
    }

    @Test fun pauseBeforeFirstFrameAndRepeatedStopCancelTheSameOwnerOnce() {
        screen.granted()
        assertFalse(send("watch:1"))
        screen.pause()
        screen.pause()
        assertFalse(send("hold:1"))
        assertFalse(send("release:1"))
        assertEquals(listOf("cancel:1"), replies)
    }

    @Test fun callNumbersPreventDelayedMessagesFromReplacingTheCurrentOwner() {
        screen.granted()
        assertFalse(screen.update("watch:1", true, true) { error("retired owner") })
        assertTrue(send("hold:1"))
        assertFalse(send("watch:2"))
        assertTrue(send("hold:2"))
        assertTrue(send("release:1"))
        assertTrue(send("watch:1"))
        assertTrue(send("hold:1"))
        screen.pause()
        assertEquals(listOf("cancel:2"), replies)
        assertFalse(send("hold:2"))
        assertFalse(send("release:3"))
        screen.granted()
        assertFalse(send("watch:3"))
        assertFalse(send("hold:3"))
    }

    @Test fun pageReplacementResetsCallNumbersButDoesNotRenewTheGrant() {
        screen.granted()
        assertFalse(send("watch:3"))
        assertTrue(send("hold:3"))
        screen.newDocument()
        assertFalse(send("watch:1"))
        assertFalse(send("hold:1"))
        assertEquals(listOf("cancel:3", "cancel:1"), replies)
        screen.granted()
        assertFalse(send("watch:2"))
        assertTrue(send("hold:2"))
    }
}
