package com.wails.app

import org.junit.Assert.*
import org.junit.Test

class EngineRestartTest {
    @Test fun confirmationIsOnlyForOneReadyLaunch() {
        val restart = EngineRestart()
        restart.launched()
        val action = "restart:${restart.revision}"
        assertFalse(restart.request(action, "starting", 50))
        assertFalse(restart.request("restart:01", "ready", 50))
        assertFalse(restart.pending)
        assertTrue(restart.request(action, "ready", 50))
        assertFalse(restart.request(action, "stopping", 70))
        assertTrue(restart.pending)
        assertFalse(restart.expired(20_049))
        assertTrue(restart.expired(20_050))
        restart.cancel()
        assertFalse(restart.pending)
        restart.launched()
        assertFalse(restart.request(action, "ready", 30_000))
        assertFalse(restart.pending)
    }

    @Test fun stopOrLaunchConsumesTheRequest() {
        val restart = EngineRestart()
        restart.launched()
        val action = "restart:${restart.revision}"
        assertTrue(restart.request(action, "ready", 0))
        restart.cancel()
        assertFalse(restart.pending)
        assertFalse(restart.expired(60_000))
        assertTrue(restart.request(action, "ready", 60_000))
        restart.launched()
        assertFalse(restart.pending)
        assertFalse(restart.request(action, "ready", 61_000))
    }
}
