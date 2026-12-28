package com.wails.app;

import java.util.function.Consumer;

/** Main-thread ownership only. The reply text belongs to the visible view. */
final class PetReplyPolicy {
    private final Consumer<String> discard;
    private String current = "";
    private long until;

    PetReplyPolicy(Consumer<String> discard) { this.discard = discard; }

    void begin(String token) {
        dismiss();
        current = token;
    }

    // A cancelled worker can finish after a newer question has already been sent.
    boolean accept(String token, String text, boolean live, long arrived, long now) {
        if (current.isEmpty() || !current.equals(token) || until != 0) return false;
        until = arrived + 30_000;
        if (live && !text.trim().isEmpty() && remaining(now) > 0) return true;
        dismiss();
        return false;
    }

    long remaining(long now) { return Math.max(0, until - now); }

    // Transfer ownership before returning to the app, which dismisses all windows.
    boolean open(String token, boolean live, long now) {
        if (!current.equals(token) || until == 0) return false;
        if (!live || remaining(now) == 0) {
            dismiss();
            return false;
        }
        current = "";
        until = 0;
        return true;
    }

    void dismiss() {
        String token = current;
        current = "";
        until = 0;
        if (!token.isEmpty()) discard.accept(token);
    }

    // Both windows share the same system-bar-fitted frame. Never cover the pet.
    static int top(int y, int petHeight, int height, int screenHeight, int gap) {
        int above = y - gap - height;
        if (above >= gap) return above;
        int below = y + petHeight + gap;
        return below + height + gap <= screenHeight ? below : -1;
    }
}
