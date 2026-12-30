package com.wails.app;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationChannelGroup;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;
import android.provider.Settings;
import android.service.notification.StatusBarNotification;

import androidx.activity.result.ActivityResultLauncher;
import androidx.activity.result.contract.ActivityResultContracts;
import androidx.appcompat.app.AppCompatActivity;
import androidx.core.app.NotificationCompat;
import androidx.lifecycle.DefaultLifecycleObserver;
import androidx.lifecycle.Lifecycle;
import androidx.lifecycle.LifecycleOwner;

import static com.wails.app.ChatAlertPolicy.*;

final class ChatAlerts implements DefaultLifecycleObserver {
    private static final int NOTICE = 1;
    private static volatile Context app;
    private static volatile ChatAlerts current;
    private static native void bind();
    static native void clicked(String key);

    private final AppCompatActivity activity;
    private final ActivityResultLauncher<String> request;
    private final ActivityResultLauncher<Intent> settings;
    private volatile boolean requesting;

    static void attach(AppCompatActivity activity) {
        app = activity.getApplicationContext();
        current = new ChatAlerts(activity);
        bind();
    }

    private ChatAlerts(AppCompatActivity activity) {
        this.activity = activity;
        request = activity.registerForActivityResult(new ActivityResultContracts.RequestPermission(),
                granted -> requesting = false);
        settings = activity.registerForActivityResult(new ActivityResultContracts.StartActivityForResult(),
                result -> requesting = false);
        activity.getLifecycle().addObserver(this);
    }

    @Override public void onDestroy(LifecycleOwner owner) {
        if (current == this) current = null;
    }

    private void ask(NotificationManager manager, Prompt prompt) {
        requesting = true;
        activity.runOnUiThread(() -> {
            if (current != this || activity.getLifecycle().getCurrentState() != Lifecycle.State.RESUMED) {
                requesting = false;
                return;
            }
            try {
                if (prompt == Prompt.RUNTIME) {
                    request.launch(Manifest.permission.POST_NOTIFICATIONS);
                } else if (prompt == Prompt.FIRST_CHANNEL) {
                    channels(manager);
                    requesting = false;
                } else {
                    settings.launch(new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                            .putExtra(Settings.EXTRA_APP_PACKAGE, activity.getPackageName()));
                }
            } catch (RuntimeException unavailable) {
                requesting = false;
            }
        });
    }

    private static boolean open(NotificationManager manager, String id) {
        NotificationChannel channel = manager.getNotificationChannel(id);
        return channel == null || channel.getImportance() != NotificationManager.IMPORTANCE_NONE;
    }

    private static String permission(NotificationManager manager, boolean prompt) {
        boolean allowed = Build.VERSION.SDK_INT < 33 ||
                app.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED;
        ChatAlerts owner = current;
        NotificationChannelGroup group = Build.VERSION.SDK_INT >= 28 ? manager.getNotificationChannelGroup(GROUP) : null;
        String status = ChatAlertPolicy.permission(owner != null && owner.requesting, allowed,
                manager.areNotificationsEnabled(), group != null && group.isBlocked(),
                open(manager, DONE) || open(manager, FAILED) || open(manager, ATTENTION));
        int target = app.getApplicationInfo().targetSdkVersion;
        Prompt action = ChatAlertPolicy.prompt(prompt, status, target,
                prompt && !allowed && target < 33 && manager.getNotificationChannels().isEmpty());
        if (action == Prompt.NONE || owner == null) return status;
        owner.ask(manager, action);
        return "pending";
    }

    private static void channel(NotificationManager manager, String id, int name, int description) {
        NotificationChannel channel = new NotificationChannel(id, app.getString(name), NotificationManager.IMPORTANCE_HIGH);
        channel.setGroup(GROUP);
        channel.setDescription(app.getString(description));
        channel.setLockscreenVisibility(Notification.VISIBILITY_PRIVATE);
        manager.createNotificationChannel(channel);
    }

    private static void channels(NotificationManager manager) {
        manager.createNotificationChannelGroup(new NotificationChannelGroup(GROUP, app.getString(R.string.notify_group_chats)));
        channel(manager, DONE, R.string.notify_channel_done, R.string.notify_channel_done_description);
        channel(manager, FAILED, R.string.notify_channel_failed, R.string.notify_channel_failed_description);
        channel(manager, ATTENTION, R.string.notify_channel_attention, R.string.notify_channel_attention_description);
    }

    private static PendingIntent tap(String key, int flags) {
        Intent intent = new Intent(app, HomeShortcutEntry.class).setAction(HomeShortcutPolicy.ALERT + key)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        return PendingIntent.getActivity(app, 0, intent,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_ONE_SHOT | flags);
    }

    private static void dismiss(NotificationManager manager, String key) {
        manager.cancel(PREFIX + key, NOTICE);
        PendingIntent intent = tap(key, PendingIntent.FLAG_NO_CREATE);
        if (intent != null) intent.cancel();
    }

    // Serialized with clear/dismiss. The app also owns engine and voice service
    // notifications, so never cancelAll() or reuse an untagged notification ID.
    static synchronized String command(String action, String key, boolean option) {
        NotificationManager manager = app.getSystemService(NotificationManager.class);
        if (action.startsWith("live.")) return ChatProgress.command(app, manager, action, key);
        switch (action) {
            case "permission":
                return permission(manager, option);
            case "clear":
                ChatProgress.clear(manager);
                for (StatusBarNotification notice : manager.getActiveNotifications()) {
                    String tag = notice.getTag();
                    if (notice.getId() == NOTICE && tag != null && tag.startsWith(PREFIX))
                        dismiss(manager, tag.substring(PREFIX.length()));
                }
                return "ok";
            case "dismiss":
                dismiss(manager, key);
                return "ok";
        }
        String status = permission(manager, false);
        if (!"granted".equals(status)) return status;
        ChatAlertPolicy alert = ChatAlertPolicy.forKind(action);
        channels(manager);
        if (!open(manager, alert.channel)) return "disabled";

        boolean silent = option;
        String tag = PREFIX + key;
        if (!silent) {
            // Android will otherwise keep the old channel on an existing turn.
            for (StatusBarNotification notice : manager.getActiveNotifications()) {
                if (tag.equals(notice.getTag()) && !alert.channel.equals(notice.getNotification().getChannelId()))
                    manager.cancel(tag, NOTICE);
            }
        }
        String title = app.getString(alert.title);
        Notification redacted = new Notification.Builder(app, alert.channel)
                .setSmallIcon(R.drawable.ic_stat_dsh).setContentTitle(title).build();
        NotificationCompat.Builder post = new NotificationCompat.Builder(app, alert.channel)
                .setSmallIcon(R.drawable.ic_stat_dsh).setContentTitle(title)
                .setContentText(app.getString(R.string.pet_open_chat))
                .setVisibility(NotificationCompat.VISIBILITY_PRIVATE).setPublicVersion(redacted)
                .setContentIntent(tap(key, PendingIntent.FLAG_UPDATE_CURRENT)).setAutoCancel(true)
                .setOnlyAlertOnce(silent).setSilent(silent);
        if (ATTENTION.equals(alert.channel)) post.setCategory(Notification.CATEGORY_REMINDER);
        if (FAILED.equals(alert.channel)) post.setCategory(Notification.CATEGORY_ERROR);
        manager.notify(tag, NOTICE, post.build());
        return "ok";
    }
}
