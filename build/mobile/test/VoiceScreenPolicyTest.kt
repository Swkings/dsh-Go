package com.wails.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceScreenPolicyTest {
    private val screen = VoiceScreenPolicy()

    @Test fun captureAndScreenShareThePackagedOrigin() {
        assertTrue(VoiceScreenPolicy.local("https", "wails.localhost"))
        assertFalse(VoiceScreenPolicy.local("http", "wails.localhost"))
        assertFalse(VoiceScreenPolicy.local("https", "wails.localhost:8080"))
        assertFalse(VoiceScreenPolicy.local("https", "wails.localhost.example"))
    }

    @Test fun holdNeedsBothTheWebViewGrantAndCurrentForegroundPermission() {
        assertFalse(screen.update("hold:1", true, true))
        screen.granted()
        assertFalse(screen.update("hold:1", true, true))
        assertFalse(screen.update("hold:2", false, true))
        assertFalse(screen.update("hold:3", true, false))
        assertFalse(screen.update("hold:bad", true, true))
        screen.granted()
        assertTrue(screen.update("hold:4", true, true))
        assertFalse(screen.update("release:4", true, true))
    }

    @Test fun permissionLossReleasesEvenOnADuplicateHold() {
        screen.granted()
        assertTrue(screen.update("hold:1", true, true))
        assertFalse(screen.update("hold:1", true, false))
        assertFalse(screen.update("hold:2", true, true))
        screen.granted()
        assertTrue(screen.update("hold:3", true, true))
        assertFalse(screen.update("release:2", false, true))
    }

    @Test fun callNumbersPreventDelayedMessagesFromReplacingTheCurrentOwner() {
        screen.granted()
        assertTrue(screen.update("hold:1", true, true))
        assertTrue(screen.update("hold:2", true, true))
        assertTrue(screen.update("release:1", true, true))
        assertFalse(screen.update("release:2", true, true))
        assertFalse(screen.update("hold:1", true, true))
        assertFalse(screen.update("hold:2", true, true))
        assertFalse(screen.update("release:3", true, true))
        assertFalse(screen.update("hold:3", true, true))
    }

    @Test fun nativePauseAndPageReplacementDropTheGrantWithoutAutomaticReacquisition() {
        screen.granted()
        assertTrue(screen.update("hold:1", true, true))
        screen.pause()
        assertFalse(screen.update("hold:2", true, true))
        screen.granted()
        assertTrue(screen.update("hold:3", true, true))
        screen.newDocument()
        assertFalse(screen.update("hold:1", true, true))
        screen.granted()
        assertTrue(screen.update("hold:2", true, true))
    }
}
