package com.wails.app;

/** Call numbers are local to one document. A late hold must not undo a hang-up. */
final class VoiceScreenPolicy {
    private boolean granted;
    private boolean active;
    private long latest;

    static boolean local(String scheme, String authority) {
        return "https".equals(scheme) && "wails.localhost".equals(authority);
    }

    void granted() {
        granted = true;
    }

    void pause() {
        granted = active = false;
    }

    void newDocument() {
        pause();
        latest = 0;
    }

    boolean update(String message, boolean foreground, boolean permitted) {
        if (!permitted) pause();
        if (!foreground) active = false;
        if (message == null) return active;
        boolean hold = message.startsWith("hold:");
        if (!hold && !message.startsWith("release:")) return active;
        long call;
        try {
            call = Long.parseLong(message.substring(hold ? 5 : 8));
        } catch (NumberFormatException invalid) {
            return active;
        }
        if (call < 1 || call < latest || (hold && call == latest)) return active;
        latest = call;
        active = hold && granted && foreground && permitted;
        return active;
    }
}
