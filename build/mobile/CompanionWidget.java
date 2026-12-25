package com.wails.app;

import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.view.View;
import android.widget.RemoteViews;

import java.util.Calendar;

public final class CompanionWidget extends AppWidgetProvider {
    static final String OPEN = "com.wails.app.action.OPEN_COMPANION";
    private static final String STORE = "dsh_go_companion_widget";
    private static volatile Context app;

    private static native void bind();

    static void attach(Context context) {
        app = context.getApplicationContext();
        bind();
    }

    enum Face {
        SNACK(R.string.companion_widget_status_snack, R.drawable.companion_widget_happy),
        PLAY(R.string.companion_widget_status_play, R.drawable.companion_widget_happy),
        REST(R.string.companion_widget_status_rest, R.drawable.companion_widget_sleeping),
        IDLE(R.string.companion_widget_status_idle, R.drawable.companion_widget_idle),
        WAITING(R.string.companion_widget_waiting, R.drawable.companion_widget_idle),
        ASLEEP(R.string.companion_widget_asleep, R.drawable.companion_widget_sleeping);

        final int status;
        final int image;

        Face(int status, int image) {
            this.status = status;
            this.image = image;
        }

        static Face activity(String name) {
            if ("snack".equals(name)) return SNACK;
            if ("play".equals(name)) return PLAY;
            if ("rest".equals(name)) return REST;
            if ("idle".equals(name)) return IDLE;
            return null;
        }

        static Face at(String name, long until, long now, int hour) {
            Face active = activity(name);
            if (active != null && until > now) return active;
            return hour >= 23 || hour < 6 ? ASLEEP : WAITING;
        }
    }

    // Only a relative duration crosses the bridge. Host time may differ from device time.
    static synchronized boolean update(String activity, long remainingMs) {
        Context context = app;
        if (context == null || Face.activity(activity) == null || remainingMs < 0) return false;
        try {
            long until = Math.addExact(System.currentTimeMillis(), remainingMs);
            if (!context.getSharedPreferences(STORE, Context.MODE_PRIVATE).edit()
                    .putString("activity", activity).putLong("untilMs", until).commit()) return false;
            AppWidgetManager manager = AppWidgetManager.getInstance(context);
            int[] ids = manager.getAppWidgetIds(new ComponentName(context, CompanionWidget.class));
            return draw(context, manager, ids);
        } catch (RuntimeException failure) {
            return false;
        }
    }

    @Override public void onUpdate(Context context, AppWidgetManager manager, int[] ids) {
        // A launcher refresh can start the process before MainActivity or Go exists.
        draw(context, manager, ids);
    }

    private static synchronized boolean draw(Context context, AppWidgetManager manager, int[] ids) {
        if (ids.length == 0) return true;
        try {
            SharedPreferences prefs = context.getSharedPreferences(STORE, Context.MODE_PRIVATE);
            Calendar clock = Calendar.getInstance();
            Face face = Face.at(prefs.getString("activity", null), prefs.getLong("untilMs", 0),
                    clock.getTimeInMillis(), clock.get(Calendar.HOUR_OF_DAY));
            Intent open = new Intent(context, MainActivity.class).setAction(OPEN)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP);
            PendingIntent tap = PendingIntent.getActivity(context, 0, open,
                    PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
            RemoteViews views = new RemoteViews(context.getPackageName(), R.layout.companion_widget);
            views.setTextViewText(R.id.companion_widget_name, context.getString(R.string.companion_widget_name));
            views.setTextViewText(R.id.companion_widget_status, context.getString(face.status));
            views.setViewVisibility(R.id.companion_widget_bond, View.GONE);
            views.setViewVisibility(R.id.companion_widget_line, View.GONE);
            views.setImageViewResource(R.id.companion_widget_whale, face.image);
            views.setOnClickPendingIntent(R.id.companion_widget_root, tap);
            manager.updateAppWidget(ids, views);
            return true;
        } catch (RuntimeException failure) {
            return false;
        }
    }
}
