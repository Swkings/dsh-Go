package com.wails.app;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.HashSet;
import java.util.Set;
import java.util.regex.Pattern;

/** Go verifies the underlying request. Android only acts on a complete, readable projection. */
final class PetAskPolicy {
    static final long DELAY_MS = 600;
    static final int MAX_TEXT = 4000;
    private static final Pattern HIDDEN = Pattern.compile("[\u061c\u200b-\u200f\u202a-\u202e\u2066-\u2069]|••••••");

    private static boolean readable(String text, int limit) {
        return !text.trim().isEmpty() && text.codePointCount(0, text.length()) <= limit
                && !HIDDEN.matcher(text).find();
    }

    // The selection index refers to the original list. Never filter out
    // an unreadable item and accidentally shift a later choice into its slot.
    static String[] computerIds(JSONObject result) {
        if (result == null || !result.optString("issue").isEmpty()) return null;
        if (!result.has("computers")) return new String[0];
        JSONArray ids = result.optJSONArray("computers");
        if (ids == null) return null;
        String[] values = new String[ids.length()];
        Set<String> seen = new HashSet<>();
        for (int i = 0; i < values.length; i++) {
            Object raw = ids.opt(i);
            if (!(raw instanceof String) || !((String) raw).matches("[0-9a-f]{16}") || !seen.add((String) raw)) return null;
            values[i] = (String) raw;
        }
        return values;
    }

    static boolean voiceWindow(boolean foreground, boolean overlay, boolean interactive, boolean locked, boolean injecting) {
        return foreground && overlay && interactive && !locked && !injecting;
    }

    static String appendSpeech(String original, String current, String text) {
        if (!original.equals(current)) return null;
        String next = original.isEmpty() ? text : original + "\n" + text;
        return text.trim().isEmpty() || next.length() > MAX_TEXT ? null : next;
    }

    static boolean actionable(JSONObject pending) {
        String kind = pending.optString("kind");
        if (pending.optString("eventId").isEmpty() || !readable(pending.optString("text"), 120)) return false;
        JSONArray choices = pending.optJSONArray("choices");
        if ("approval".equals(kind)) return choices == null || choices.length() == 0;
        if (!"question".equals(kind) || choices == null || choices.length() < 1 || choices.length() > 3) return false;
        Set<String> seen = new HashSet<>();
        for (int i = 0; i < choices.length(); i++) {
            String label = choices.optString(i);
            if (!readable(label, 24) || !label.trim().equals(label) || !seen.add(label)
                    || label.contains("\n") || label.contains("\r") || label.contains("\t")) return false;
        }
        return true;
    }

    static boolean fits(int lines, int end, int length, boolean clipped) {
        return lines > 0 && lines <= 4 && end == length && !clipped;
    }

    // A gesture beginning before the buttons arm, or obscured even briefly, stays rejected.
    static final class Gesture {
        private boolean rejected;
        boolean accept(boolean down, long downTime, long armedAt, boolean active, boolean injecting, int flags) {
            if (down) rejected = downTime < armedAt;
            // Bit 2 is FLAG_WINDOW_IS_PARTIALLY_OBSCURED from API 29.
            rejected |= !active || injecting || (flags & 3) != 0;
            return !rejected;
        }
    }
}
