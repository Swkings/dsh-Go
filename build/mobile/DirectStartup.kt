package com.wails.app

import io.github.ccch1mneyyy.dsh_app.runtime.CrashClassifier
import io.github.ccch1mneyyy.dsh_app.runtime.FailureKind

/** Per Direct attempt. Keep only failure categories, never process output or a login URL. */
internal class DirectStartup {
    private val tail = ArrayDeque<FailureKind>()

    @Synchronized fun observe(storageLine: String) {
        // Classify the line as evidence for a non-zero exit. The actual
        // result, including a silent SIGSYS, is checked after both pipes drain.
        val evidence = CrashClassifier.classify(
            exitCode = 1, readyAt = null, now = 0, wallClock = 0,
            tail = listOf(storageLine), safeMode = false, directEngine = true,
        )
        tail.addLast(evidence.kind)
        if (tail.size > CrashClassifier.TAIL_LINES) tail.removeFirst()
    }

    @Synchronized fun retryWithProot(code: Int, direct: Boolean, expected: Boolean, phase: String): Boolean {
        if (!direct || expected || phase != "starting" || code == 0) return false
        if (FailureKind.STARTUP_FAILED in tail || FailureKind.NO_SPACE in tail) return false
        return code == CrashClassifier.SIGSYS_EXIT || FailureKind.LAUNCH_FAILED in tail
    }
}
