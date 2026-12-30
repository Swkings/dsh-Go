package com.wails.app;

import android.content.Context;
import android.content.Intent;
import android.content.pm.ShortcutInfo;
import android.content.pm.ShortcutManager;
import android.graphics.drawable.Icon;
import android.text.TextUtils;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;

final class HomeShortcuts {
    private static final String PREFIX = "recent.";
    private static volatile Context app;
    private static native void bind();

    static void attach(Context context) {
        app = context.getApplicationContext();
        bind();
    }

    // Called from a Go worker. JNI modified UTF-8 cannot represent a title's
    // supplementary characters using the byte sequence produced by Go.
    static boolean publish(byte[] payload) {
        Context context = app;
        ShortcutManager manager = context.getSystemService(ShortcutManager.class);
        if (manager == null) return false;
        try {
            JSONArray rows = new JSONArray(new String(payload, StandardCharsets.UTF_8));
            int count = Math.min(rows.length(), HomeShortcutPolicy.capacity(manager.getMaxShortcutCountPerActivity()));
            List<ShortcutInfo> shortcuts = new ArrayList<>();
            for (int i = 0; i < count; i++) {
                JSONObject item = rows.getJSONObject(i);
                String key = item.getString("id");
                String title = item.getString("title");
                Intent open = new Intent(context, HomeShortcutEntry.class).setAction(HomeShortcutPolicy.CHAT + key);
                shortcuts.add(new ShortcutInfo.Builder(context, PREFIX + key)
                        .setShortLabel(HomeShortcutPolicy.label(title, 10))
                        .setLongLabel(HomeShortcutPolicy.label(title, 25))
                        .setIcon(Icon.createWithResource(context, R.drawable.ic_shortcut_chat))
                        .setRank(i).setIntent(open).build());
            }
            if (!shortcuts.isEmpty()) return manager.setDynamicShortcuts(shortcuts);
            manager.removeAllDynamicShortcuts();
            // Pinned copies survive removeAllDynamicShortcuts. On host changes
            // retain their opaque destination but remove the old chat titles.
            String neutral = context.getString(R.string.app_name);
            for (ShortcutInfo pin : manager.getPinnedShortcuts()) {
                if (!pin.getId().startsWith(PREFIX)) continue;
                if (TextUtils.equals(neutral, pin.getShortLabel()) && TextUtils.equals(neutral, pin.getLongLabel())) continue;
                shortcuts.add(new ShortcutInfo.Builder(context, pin.getId())
                        .setShortLabel(neutral).setLongLabel(neutral).build());
            }
            return shortcuts.isEmpty() || manager.updateShortcuts(shortcuts);
        } catch (RuntimeException | JSONException failure) {
            return false;
        }
    }
}
