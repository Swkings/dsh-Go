package com.wails.app;

// The same sheet may represent an idle pet and an active pet with no matching animation.
final class PetOverlayPolicy {
    static final float DIM_ALPHA = 0.6f;
    private static final long DIM_AFTER_MS = 10_000;

    private String mood;
    private boolean visible;
    private boolean touching;
    private long dimAt;

    // A null mood means the app owns the pet again. Screen-off pauses rendering
    // without resetting the idle deadline or consuming a later activity change.
    boolean update(String next, boolean interactive, boolean locked, long now) {
        if ("idle".equals(next) && !"idle".equals(mood)) dimAt = now + DIM_AFTER_MS;
        mood = next;
        visible = mood != null && interactive && !locked;
        if (!visible) touching = false;
        return visible;
    }

    void touch(boolean down, long now) {
        touching = down;
        dimAt = now + DIM_AFTER_MS;
    }

    // Negative means stay bright without polling. Zero means dim now.
    long dimIn(long now) {
        if (!visible || touching || !"idle".equals(mood)) return -1;
        return Math.max(0, dimAt - now);
    }
}
