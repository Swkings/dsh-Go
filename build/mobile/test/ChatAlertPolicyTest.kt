package com.wails.app

import com.wails.app.ChatAlertPolicy.Prompt
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ChatAlertPolicyTest {
    @Test fun burstKeepsOnlyTheLatestTargetAndClearRetiresIt() {
        val timing = ChatAlertPolicy.ProgressTiming()
        assertEquals(0L, timing.delay(100))
        timing.posted(100)
        val running = timing.replace()
        assertEquals(500L, timing.delay(200))
        val waiting = timing.replace()
        assertEquals(false, timing.current(running))
        assertEquals(true, timing.current(waiting))
        assertEquals(1L, timing.delay(699))
        assertEquals(0L, timing.delay(700))
        timing.clear()
        assertEquals(false, timing.current(waiting))
        assertEquals(0L, timing.delay(701))
        timing.posted(710)
        val renewal = timing.replace()
        timing.clear()
        assertEquals(false, timing.current(renewal))
        assertEquals(0L, timing.delay(720))
    }

    @Test fun progressRequiresPromotionAndAnOpenChannel() {
        assertEquals("unsupported", ChatAlertPolicy.progress(false, false, true, true))
        assertEquals("disabled", ChatAlertPolicy.progress(true, false, true, true))
        assertEquals("disabled", ChatAlertPolicy.progress(true, true, false, true))
        assertEquals("disabled", ChatAlertPolicy.progress(true, true, true, false))
        assertEquals("granted", ChatAlertPolicy.progress(true, true, true, true))
    }

    private val key = "13af".repeat(16)

    @Test fun onlyPrivateTicketsCanOpenAChatNotice() {
        val launch = HomeShortcutPolicy()
        val action = HomeShortcutPolicy.ALERT + key
        assertNull(launch.take(action))
        for (invalid in listOf("", key.uppercase(), key.drop(1), key + "0", "session", "g".repeat(64))) {
            assertNull(launch.issue(HomeShortcutPolicy.ALERT + invalid))
        }
        val ticket = launch.issue(action)
        assertNull(HomeShortcutPolicy().take(ticket))
        assertEquals("alert.$key", launch.take(ticket))
        assertNull(launch.take(ticket))
        val old = launch.issue(action)
        val shortcut = launch.issue(HomeShortcutPolicy.CHAT + key)
        assertNull(launch.take(old))
        assertEquals("chat.$key", launch.take(shortcut))
    }

    @Test fun originalChatChannelsAndPrivateText() {
        val entries = mapOf(
            "approval" to (ChatAlertPolicy.ATTENTION to R.string.chat_alert_approval),
            "question" to (ChatAlertPolicy.ATTENTION to R.string.chat_alert_question),
            "completed" to (ChatAlertPolicy.DONE to R.string.chat_alert_done),
            "stopped" to (ChatAlertPolicy.DONE to R.string.chat_alert_stopped),
            "failed" to (ChatAlertPolicy.FAILED to R.string.chat_alert_failed),
        )
        for ((kind, target) in entries) {
            val policy = ChatAlertPolicy.forKind(kind)
            assertEquals(target, policy.channel to policy.title)
        }
    }

    @Test fun refreshAndPostingNeverAskForAccessOrOpenSettings() {
        for (target in listOf(28, 36)) {
            for (empty in listOf(false, true)) {
                assertEquals(Prompt.NONE, ChatAlertPolicy.prompt(false, "denied", target, empty))
                for (status in listOf("granted", "pending", "disabled")) {
                    assertEquals(Prompt.NONE, ChatAlertPolicy.prompt(true, status, target, empty))
                }
            }
        }
        assertEquals(Prompt.FIRST_CHANNEL, ChatAlertPolicy.prompt(true, "denied", 28, true))
        assertEquals(Prompt.SETTINGS, ChatAlertPolicy.prompt(true, "denied", 28, false))
        assertEquals(Prompt.RUNTIME, ChatAlertPolicy.prompt(true, "denied", 36, false))
    }

    @Test fun permissionSeparatesRuntimeConsentAndDisabledChannels() {
        assertEquals("granted", ChatAlertPolicy.permission(false, true, true, false, true))
        assertEquals("pending", ChatAlertPolicy.permission(true, false, false, false, true))
        assertEquals("denied", ChatAlertPolicy.permission(false, false, false, false, true))
        assertEquals("disabled", ChatAlertPolicy.permission(false, true, false, false, true))
        assertEquals("disabled", ChatAlertPolicy.permission(false, true, true, true, true))
        assertEquals("disabled", ChatAlertPolicy.permission(false, true, true, false, false))
    }
}
