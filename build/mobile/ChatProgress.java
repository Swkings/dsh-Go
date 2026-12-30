package com.wails.app;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Bundle;
import android.os.SystemClock;

import java.util.Collections;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.ScheduledThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

final class ChatProgress {
    private static final String CHANNEL = "dsh-live";
    private static final int ID = 3083;
    private static final ScheduledThreadPoolExecutor updates = new ScheduledThreadPoolExecutor(1);
    private static final ChatAlertPolicy.ProgressTiming timing = new ChatAlertPolicy.ProgressTiming();
    private static ScheduledFuture<?> pending;

    static {
        updates.setRemoveOnCancelPolicy(true);
    }

    // Go sends changes only. Refresh long runs before the ten-minute system
    // expiry, but never resurrect an item after a host switch or logout.
    private static void schedule(Context app, NotificationManager manager, String action, String value, long delay) {
        int ticket = timing.ticket();
        pending = updates.schedule(() -> {
            synchronized (ChatAlerts.class) {
                if (timing.current(ticket)) command(app, manager, action, value);
            }
        }, delay, TimeUnit.MILLISECONDS);
    }

    static void clear(NotificationManager manager) {
        timing.clear();
        if (pending != null) pending.cancel(false);
        pending = null;
        manager.cancel(CHANNEL, ID);
    }

    private static boolean promoted(NotificationManager manager) {
        if (Build.VERSION.SDK_INT < 36) return false;
        try {
            return manager.canPostPromotedNotifications();
        } catch (SecurityException denied) {
            return false;
        }
    }

    static String command(Context app, NotificationManager manager, String action, String value) {
        if ("live.clear".equals(action)) {
            clear(manager);
            return "ok";
        }

        boolean query = "live.status".equals(action);
        if (!query) {
            if (pending != null) pending.cancel(false);
            timing.replace();
            long delay = timing.delay(SystemClock.elapsedRealtime());
            if (delay > 0) {
                schedule(app, manager, action, value, delay);
                return "ok";
            }
        }
        int protocol = FocusProgress.protocol(app);
        int focus = protocol > 0 && FocusProgress.allowed(app) ? protocol : 0;
        boolean supported = Build.VERSION.SDK_INT >= 36 || protocol > 0;
        boolean enabled = promoted(manager) || focus > 0;
        boolean permission = Build.VERSION.SDK_INT < 33 ||
                app.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED;
        NotificationChannel channel = manager.getNotificationChannel(CHANNEL);
        boolean open = channel == null || channel.getImportance() > NotificationManager.IMPORTANCE_MIN;
        String status = ChatAlertPolicy.progress(supported, enabled, permission && manager.areNotificationsEnabled(), open);
        if (query) return status;
        if (!"granted".equals(status)) {
            clear(manager);
            return status;
        }

        // On target 28 the system can prompt as soon as the first channel
        // exists. This point is reachable only with the notification grant.
        channel = new NotificationChannel(CHANNEL, app.getString(R.string.live_channel),
                NotificationManager.IMPORTANCE_DEFAULT);
        channel.setSound(null, null);
        channel.enableVibration(false);
        channel.setShowBadge(false);
        manager.createNotificationChannel(channel);
        String[] fields = value.split(":");
        String key = fields[0];
        long since = Long.parseLong(fields[1]);
        int extra = Integer.parseInt(fields[2]);
        boolean running = "live.running".equals(action);
        boolean approval = "live.approval".equals(action);
        String text = app.getString(running ? R.string.live_publicrunning : R.string.live_publicwaiting);
        String chip = app.getString(running ? R.string.live_chipworking :
                approval ? R.string.live_chipapproval : R.string.live_chipquestion);
        Intent launch = new Intent(app, HomeShortcutEntry.class).setAction(HomeShortcutPolicy.ALERT + key)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        PendingIntent tap = PendingIntent.getActivity(app, ID, launch,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Bundle extras = new Bundle();
        extras.putBoolean("android.requestPromotedOngoing", true);
        Notification.Builder builder = new Notification.Builder(app, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_dsh).setContentTitle("DSH Go").setContentText(text)
                .setCategory(Notification.CATEGORY_STATUS).setContentIntent(tap)
                .setOngoing(true).setOnlyAlertOnce(true).setTimeoutAfter(600_000)
                .setShowWhen(since > 0).setUsesChronometer(since > 0).addExtras(extras);
        if (since > 0) builder.setWhen(since);
        if (extra > 0) builder.setSubText("+" + extra);
        if (Build.VERSION.SDK_INT >= 36) {
            builder.setShortCriticalText(chip);
            if (running) builder.setStyle(new Notification.ProgressStyle()
                    .setProgressSegments(Collections.singletonList(new Notification.ProgressStyle.Segment(1)))
                    .setProgressIndeterminate(true));
        } else if (running) {
            builder.setProgress(0, 0, true);
        }
        if (!running) builder.setStyle(new Notification.BigTextStyle().bigText(text));
        if (focus > 0) {
            String word = app.getString(running ? R.string.live_focuschipworking :
                    approval ? R.string.live_focuschipapproval : R.string.live_focuschipquestion);
            FocusProgress.apply(app, builder, focus, text, word, extra);
        }
        manager.notify(CHANNEL, ID, builder.build());
        timing.posted(SystemClock.elapsedRealtime());
        schedule(app, manager, action, value, TimeUnit.MINUTES.toMillis(4));
        return "ok";
    }
}
