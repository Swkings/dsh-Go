package com.wails.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceCallPolicyTest {
    private val call = VoiceCallPolicy()
    private val events = mutableListOf<String>()

    private inner class Owner(private val name: String) : VoiceCallPolicy.Listener {
        override fun ready() { events.add("ready $name") }
        override fun toggleMute() { events.add("toggle $name") }
        override fun ended() {
            assertFalse(call.active())
            events.add("ended $name")
        }
    }

    private inner class Service : VoiceCallPolicy.Host {
        var canPromote = true
        var canRefresh = true
        override fun promote(): Boolean {
            events.add("promote")
            return canPromote
        }
        override fun refresh(): Boolean {
            events.add("refresh")
            return canRefresh
        }
        override fun retire() { events.add("retire") }
    }

    private val first = Owner("first")
    private val second = Owner("second")
    private val service = Service()

    @Test fun onlyTheOwnerCommitsMuteAndAStaleMuteButtonCannotUnmute() {
        val id = call.begin(first, 100)
        assertNull(call.begin(second, 200))
        call.muted(first, true)
        call.action(service, call.toggle(), false)
        assertTrue(events.isEmpty())
        call.start(service, id)
        call.start(service, id)
        assertEquals(listOf("promote", "ready first"), events)
        assertEquals(100L, call.startedAt())
        val unmute = call.toggle()
        call.action(service, unmute, false)
        call.muted(second, false)
        assertTrue(call.muted())
        call.muted(first, false)
        call.muted(first, false)
        call.action(service, unmute, false)
        assertEquals(listOf("promote", "ready first", "toggle first", "refresh"), events)
        call.action(service, call.hangUp(), false)
        call.ended(service)
        assertEquals(listOf("retire", "ended first"), events.takeLast(2))
        assertFalse(call.active())
    }

    @Test fun lockedNotificationCanMuteAndHangUpButCannotReopenTheMic() {
        call.start(service, call.begin(first, 100))
        call.action(service, call.toggle(), true)
        assertEquals("toggle first", events.last())
        call.muted(first, true)
        call.action(service, call.toggle(), true)
        assertEquals("refresh", events.last())
        call.action(service, call.toggle(), false)
        assertEquals("toggle first", events.last())
        call.action(service, call.hangUp(), true)
        assertEquals("ended first", events.last())
    }

    @Test fun cancelledDispatchStillSatisfiesAndroidWithoutStartingCapture() {
        val id = call.begin(first, 100)
        call.stop(first)
        call.start(service, id)
        assertEquals(listOf("promote", "retire"), events)
        assertFalse(call.active())
    }

    @Test fun replacementIgnoresOldLaunchActionsOwnerAndServiceDestruction() {
        val old = call.begin(first, 100)
        val mute = call.toggle()
        val hangUp = call.hangUp()
        call.stop(first)
        val id = call.begin(second, 200)
        assertNotEquals(old, id)
        call.start(service, old)
        call.stop(first)
        assertTrue(events.isEmpty())
        call.start(service, id)
        call.ended(Service())
        call.action(service, mute, false)
        call.action(service, hangUp, false)
        call.action(Service(), call.hangUp(), false)
        call.stop(first)
        assertEquals(listOf("promote", "ready second"), events)
        call.stop(second)
        call.ended(service)
        assertEquals(listOf("promote", "ready second", "retire"), events)
    }

    @Test fun failedPromotionReleasesBeforeEndingAndAllowsANewCall() {
        service.canPromote = false
        call.start(service, call.begin(first, 100))
        assertEquals(listOf("promote", "retire", "ended first"), events)
        service.canPromote = true
        call.start(service, call.begin(second, 200))
        assertEquals(listOf("promote", "ready second"), events.takeLast(2))
    }

    @Test fun notificationLossEndsTheCallAndDestructionIsIdempotent() {
        call.start(service, call.begin(first, 100))
        service.canRefresh = false
        call.muted(first, true)
        call.ended(service)
        assertEquals(listOf("promote", "ready first", "refresh", "retire", "ended first"), events)
    }

    @Test fun taskRemovalAndServiceDeathOnlyNotifyOnce() {
        call.start(service, call.begin(first, 100))
        call.ended(service)
        call.ended(service)
        call.stop(first)
        assertEquals(listOf("promote", "ready first", "retire", "ended first"), events)
    }
}
