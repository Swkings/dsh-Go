package com.wails.app

import io.github.ccch1mneyyy.dsh_app.runtime.CrashClassifier
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DirectStartupTest {
    private val marker = "[dsh-app-direct] launch failed: direct DNS: resolv.conf has no nameserver"

    @Test fun silentLoaderKillAndDirectDiagnosticsUseCompatibleBoot() {
        val attempt = DirectStartup()
        assertTrue(attempt.retryWithProot(159, true, false, "starting"))
        assertFalse(attempt.retryWithProot(137, true, false, "starting"))
        attempt.observe(marker)
        assertTrue(attempt.retryWithProot(1, true, false, "starting"))
        repeat(CrashClassifier.TAIL_LINES) { attempt.observe("ordinary diagnostic") }
        assertFalse(attempt.retryWithProot(1, true, false, "starting"))
    }

    @Test fun stopReadyAndActualProotNeverRestart() {
        val attempt = DirectStartup()
        attempt.observe(marker)
        for (code in listOf(1, CrashClassifier.SIGSYS_EXIT)) {
            assertFalse(attempt.retryWithProot(code, true, true, "starting"))
            assertFalse(attempt.retryWithProot(code, true, false, "stopping"))
            assertFalse(attempt.retryWithProot(code, true, false, "ready"))
            assertFalse(attempt.retryWithProot(code, false, false, "starting"))
        }
        assertFalse(attempt.retryWithProot(0, true, false, "starting"))
    }

    @Test fun storageAndFatalFailuresTakePrecedenceOverLoaderEvidence() {
        for (line in listOf("ENOSPC: no space", "dsh: startup failed: plugin missing")) {
            val attempt = DirectStartup()
            attempt.observe(marker)
            attempt.observe(line)
            assertFalse(attempt.retryWithProot(1, true, false, "starting"))
            assertFalse(attempt.retryWithProot(159, true, false, "starting"))
        }
    }
}
