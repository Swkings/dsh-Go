package com.wails.app;

import android.app.Notification;
import android.content.Context;
import android.graphics.drawable.Icon;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.provider.Settings;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.Locale;

// HyperOS accepts the focus template only when SystemUI allows this package.
final class FocusProgress {
    private static final String PIC = "miui.focus.pic_icon";

    static int protocol(Context app) {
        String vendor = (Build.MANUFACTURER + " " + Build.BRAND).toLowerCase(Locale.ROOT);
        if (!vendor.contains("xiaomi") && !vendor.contains("redmi") && !vendor.contains("poco")) return 0;
        try {
            return Math.min(3, Settings.System.getInt(app.getContentResolver(), "notification_focus_protocol", 0));
        } catch (SecurityException denied) {
            return 0;
        }
    }

    static boolean allowed(Context app) {
        Bundle args = new Bundle();
        args.putString("package", app.getPackageName());
        try {
            Bundle result = app.getContentResolver().call(Uri.parse("content://miui.statusbar.notification.public"),
                    "canShowFocus", null, args);
            return result != null && result.getBoolean("canShowFocus", false);
        } catch (SecurityException | IllegalArgumentException unavailable) {
            return false;
        }
    }

    static void apply(Context app, Notification.Builder builder, int protocol, String text, String word, int extra) {
        try {
            JSONObject pic = new JSONObject().put("type", 1).put("pic", PIC);
            JSONObject left = new JSONObject().put("type", 1).put("picInfo", pic)
                    .put("textInfo", new JSONObject().put("title", word));
            JSONObject large = new JSONObject().put("imageTextInfoLeft", left);
            if (extra > 0) large.put("textInfo", new JSONObject().put("title", "+" + extra));
            JSONObject island = new JSONObject().put("islandProperty", 1).put("bigIslandArea", large)
                    .put("smallIslandArea", new JSONObject().put("picInfo", pic));
            JSONObject base = new JSONObject().put("type", 2).put("title", "DSH Go").put("content", text);
            JSONObject body = new JSONObject().put("protocol", protocol).put("business", "dsh_live")
                    .put("updatable", true).put("enableFloat", false).put("ticker", text).put("aodTitle", word)
                    .put("param_island", island).put("baseInfo", base);
            Bundle icons = new Bundle();
            icons.putParcelable(PIC, Icon.createWithResource(app, R.drawable.ic_stat_dsh));
            Bundle extras = new Bundle();
            extras.putBundle("miui.focus.pics", icons);
            extras.putString("miui.focus.param", new JSONObject().put("param_v2", body).toString());
            builder.addExtras(extras);
        } catch (JSONException invalid) {
            throw new IllegalStateException(invalid);
        }
    }
}
