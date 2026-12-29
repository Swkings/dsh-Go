package com.wails.app;

import java.util.UUID;

/** All dispatches and callbacks share the Activity and Service main thread. */
final class VoiceCallPolicy {
    interface Listener {
        void ready();
        void ended();
        void toggleMute();
    }

    interface Host {
        boolean promote();
        boolean refresh();
        void retire();
    }

    private Listener owner;
    private Host host;
    private String id;
    private long start;
    private boolean muted;

    String begin(Listener listener, long now) {
        if (owner != null) return null;
        owner = listener;
        start = now;
        muted = false;
        id = UUID.randomUUID().toString();
        return id;
    }

    boolean active() { return owner != null; }
    boolean muted() { return muted; }
    long startedAt() { return start; }

    // PendingIntent identity ignores extras. Include the call in the action itself.
    String toggle() { return "com.wails.app.VOICE_MUTE." + id + "." + muted; }
    String hangUp() { return "com.wails.app.VOICE_END." + id; }

    void start(Host service, String requested) {
        if (host != null) return;
        if (owner == null) {
            // Android still requires foreground promotion after a cancelled dispatch.
            service.promote();
            service.retire();
            return;
        }
        if (!id.equals(requested)) return;
        host = service;
        if (service.promote()) owner.ready();
        else ended(service);
    }

    void action(Host service, String action, boolean locked) {
        if (host != service) return;
        if (toggle().equals(action) && (!muted || !locked)) owner.toggleMute();
        else if (hangUp().equals(action)) ended(service);
    }

    void muted(Listener listener, boolean value) {
        if (listener != owner || muted == value) return;
        muted = value;
        if (host != null && !host.refresh()) ended(host);
    }

    void stop(Listener listener) {
        if (listener == owner) clear();
    }

    void ended(Host service) {
        if (service != host) return;
        Listener listener = owner;
        clear();
        listener.ended();
    }

    private void clear() {
        Host service = host;
        host = null;
        owner = null;
        id = null;
        if (service != null) service.retire();
    }
}
