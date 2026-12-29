package com.wails.app;

import java.util.function.Consumer;

/** Call numbers are local to one document. A late hold must not undo a hang-up. */
final class VoiceScreenPolicy {
    private boolean granted;
    private boolean active;
    private long latest;
    private Consumer<String> owner;

    static boolean local(String scheme, String authority) {
        return "https".equals(scheme) && "wails.localhost".equals(authority);
    }

    void granted() {
        granted = true;
    }

    void pause() {
        granted = active = false;
        if (owner != null) {
            Consumer<String> reply = owner;
            owner = null;
            reply.accept("cancel:" + latest);
        }
    }

    void newDocument() {
        pause();
        latest = 0;
    }

    boolean update(String message, boolean foreground, boolean permitted, Consumer<String> reply) {
        if (!foreground || !permitted) pause();
        if (message == null) return active;
        int split = message.indexOf(':');
        if (split < 0) return active;
        long call;
        try {
            call = Long.parseLong(message.substring(split + 1));
        } catch (NumberFormatException invalid) {
            return active;
        }
        if (call < 1 || call < latest) return active;
        switch (message.substring(0, split)) {
            case "watch":
                if (call == latest) break;
                latest = call;
                owner = reply;
                active = false;
                // Pause can win the race between the mic grant and this message.
                if (!granted) pause();
                break;
            case "hold":
                if (call == latest && owner != null) active = true;
                break;
            case "release":
                latest = call;
                owner = null;
                active = false;
                break;
        }
        return active;
    }
}
