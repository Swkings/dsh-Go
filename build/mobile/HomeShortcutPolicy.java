package com.wails.app;

import java.util.UUID;

/** Only the non-exported Activity can arm a launch. The exported MainActivity
 *  receives a single-use ticket, never a host, session ID or composer text. */
final class HomeShortcutPolicy {
    static final String CHAT = "com.wails.app.action.OPEN_CHAT.";
    static final String ALERT = "com.wails.app.action.CHAT_ALERT.";
    private String ticket, pending;

    String issue(String action) {
        if ("com.wails.app.action.NEW_CHAT".equals(action)) pending = "new";
        else if ("com.wails.app.action.VOICE_INPUT".equals(action)) pending = "voice";
        else if (action != null && (action.startsWith(CHAT) || action.startsWith(ALERT))) {
            boolean alert = action.startsWith(ALERT);
            String key = action.substring(alert ? ALERT.length() : CHAT.length());
            if (!key.matches("[0-9a-f]{64}")) return null;
            pending = (alert ? "alert." : "chat.") + key;
        } else return null;
        ticket = "com.wails.app.entry." + UUID.randomUUID();
        return ticket;
    }

    String take(String action) {
        if (ticket == null || !ticket.equals(action)) return null;
        ticket = null;
        String result = pending;
        pending = null;
        return result;
    }

    static int capacity(int maximum) {
        return Math.max(0, Math.min(3, maximum - 2));
    }

    // ShortcutLabels.kt uses 10/25 code points, including the final ellipsis.
    static String label(String title, int limit) {
        String text = title.replaceAll("\\s+", " ").trim();
        if (text.codePointCount(0, text.length()) <= limit) return text;
        return text.substring(0, text.offsetByCodePoints(0, limit - 1)).trim() + "…";
    }
}
