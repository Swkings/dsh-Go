package com.wails.app;

final class ChatAlertPolicy {
    static final String GROUP = "dsh-chat";
    static final String DONE = "dsh-chat-done-2";
    static final String FAILED = "dsh-chat-failed";
    static final String ATTENTION = "dsh-chat-attention";
    static final String PREFIX = "dsh-chat:";

    final String channel;
    final int title;

    private ChatAlertPolicy(String channel, int title) {
        this.channel = channel;
        this.title = title;
    }

    static ChatAlertPolicy forKind(String kind) {
        switch (kind) {
            case "approval": return new ChatAlertPolicy(ATTENTION, R.string.chat_alert_approval);
            case "question": return new ChatAlertPolicy(ATTENTION, R.string.chat_alert_question);
            case "completed": return new ChatAlertPolicy(DONE, R.string.chat_alert_done);
            case "stopped": return new ChatAlertPolicy(DONE, R.string.chat_alert_stopped);
            case "failed": return new ChatAlertPolicy(FAILED, R.string.chat_alert_failed);
            default: throw new IllegalArgumentException();
        }
    }

    enum Prompt { NONE, RUNTIME, FIRST_CHANNEL, SETTINGS }

    static String progress(boolean supported, boolean enabled, boolean permission, boolean open) {
        if (!supported) return "unsupported";
        return enabled && permission && open ? "granted" : "disabled";
    }

    // A Host snapshot can restore many sessions and requests at once.
    // Keep the last target without moving the deadline on each arrival.
    static final class ProgressTiming {
        private long nextPost;
        private int generation;

        int replace() { return ++generation; }
        int ticket() { return generation; }
        boolean current(int ticket) { return ticket == generation; }
        long delay(long now) { return Math.max(0, nextPost - now); }
        void posted(long now) { nextPost = now + 600; }

        void clear() {
            generation++;
            nextPost = 0;
        }
    }

    static Prompt prompt(boolean request, String status, int target, boolean noChannels) {
        if (!request || !"denied".equals(status)) return Prompt.NONE;
        if (target >= 33) return Prompt.RUNTIME;
        // For legacy targets Android owns the first-channel prompt. After a
        // denial only the app notification settings can change this grant.
        return noChannels ? Prompt.FIRST_CHANNEL : Prompt.SETTINGS;
    }

    static String permission(boolean pending, boolean allowed, boolean enabled, boolean groupBlocked, boolean open) {
        if (pending) return "pending";
        if (!allowed) return "denied";
        return enabled && !groupBlocked && open ? "granted" : "disabled";
    }
}
