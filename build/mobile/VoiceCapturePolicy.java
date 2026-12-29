package com.wails.app;

/** Serial numbers are local to one document and one native permission grant. */
final class VoiceCapturePolicy {
    private long latest;
    private long interval;
    private boolean waiting;
    private boolean validAudio;
    boolean active;
    boolean muted;

    boolean start(long id, boolean foreground) {
        if (id <= latest || !foreground) return false;
        latest = id;
        interval = 0;
        active = muted = waiting = validAudio = false;
        return true;
    }

    boolean owns(long id) {
        return id == latest;
    }

    boolean mode(long number, boolean listen) {
        if (!active || number <= interval || (listen && muted)) return false;
        interval = number;
        if (listen) validAudio = true;
        waiting = false;
        return true;
    }

    // Leaving mute does not re-authorize speech recorded before it.
    boolean canSubmit(long number) {
        return active && validAudio && !muted && interval == number;
    }

    long sent() {
        waiting = true;
        return interval;
    }

    boolean acknowledge(long number) {
        if (!waiting || number != interval) return false;
        waiting = false;
        return true;
    }

    void setMuted(boolean value) {
        muted = value;
        if (muted) waiting = validAudio = false;
    }

    void newDocument() {
        latest = 0;
        active = false;
    }
}
