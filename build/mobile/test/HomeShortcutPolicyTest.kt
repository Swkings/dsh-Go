package com.wails.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class HomeShortcutPolicyTest {
    @Test fun privateEntryIssuesOneUseTickets() {
        val policy = HomeShortcutPolicy()
        val voice = "com.wails.app.action.VOICE_INPUT"
        assertNull(policy.take(voice))
        val first = policy.issue(voice)
        assertNotNull(first)
        assertNull(policy.take(voice))
        assertNull(policy.take(first + ".replay"))
        assertEquals("voice", policy.take(first))
        assertNull(policy.take(first))
        val old = policy.issue(voice)
        val latest = policy.issue("com.wails.app.action.NEW_CHAT")
        assertNull(policy.take(old))
        assertEquals("new", policy.take(latest))
        assertNull(HomeShortcutPolicy().take(latest))
    }

    @Test fun noRawSessionOrScriptCanReachTheWebView() {
        val policy = HomeShortcutPolicy()
        for (key in listOf("session", "'".repeat(64), "a".repeat(63), "f".repeat(65), "g".repeat(64))) {
            assertNull(policy.issue(HomeShortcutPolicy.CHAT + key))
        }
        val key = "6c".repeat(32)
        val ticket = policy.issue(HomeShortcutPolicy.CHAT + key)
        assertNotNull(ticket)
        assertEquals("chat.$key", policy.take(ticket))
    }

    @Test fun launcherCapacityReservesBothStaticActions() {
        assertEquals(listOf(0, 0, 0, 1, 2, 3, 3), (0..6).map(HomeShortcutPolicy::capacity))
    }

    @Test fun labelsFollowTheOriginalCodePointLimits() {
        assertEquals("修复登录 重试", HomeShortcutPolicy.label("  修复登录\n\t重试 ", 10))
        assertEquals("🎉".repeat(9) + "…", HomeShortcutPolicy.label("🎉".repeat(12), 10))
        assertEquals("a".repeat(24) + "…", HomeShortcutPolicy.label("a".repeat(30), 25))
    }
}
