package com.wails.app

/** Confined to RuntimeBridge's monitor. A confirmation belongs to one launch. */
internal class EngineRestart {
    var revision = 0L
        private set
    private var deadline = 0L
    val pending get() = deadline != 0L

    fun launched() {
        revision++
        cancel()
    }

    fun request(action: String, phase: String, now: Long): Boolean {
        if (phase != "ready" || action != "restart:$revision") return false
        deadline = now + 20_000
        return true
    }

    fun expired(now: Long) = pending && now >= deadline

    fun cancel() {
        deadline = 0L
    }
}
