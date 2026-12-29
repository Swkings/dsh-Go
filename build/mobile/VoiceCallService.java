package com.wails.app;

import android.Manifest;
import android.app.KeyguardManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;

public final class VoiceCallService extends Service implements VoiceCallPolicy.Host {
    interface Listener extends VoiceCallPolicy.Listener {}

    private static final VoiceCallPolicy call = new VoiceCallPolicy();
    private static final String START = "com.wails.app.VOICE_START";
    private static final String CHANNEL = "dsh-voice-call";
    private static final int NOTICE = 3094;
    private PowerManager.WakeLock wakeLock;
    private BroadcastReceiver blocks;

    static boolean notificationsEnabled(Context context) {
        NotificationManager manager = context.getSystemService(NotificationManager.class);
        NotificationChannel channel = manager.getNotificationChannel(CHANNEL);
        return manager.areNotificationsEnabled() &&
                (channel == null || channel.getImportance() != NotificationManager.IMPORTANCE_NONE);
    }

    private static boolean allowed(Context context) {
        return context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
                && notificationsEnabled(context);
    }

    static boolean busy() { return call.active(); }

    static boolean start(Context context, Listener listener) {
        if (PetSpeech.pending() || !allowed(context)) return false;
        String id = call.begin(listener, System.currentTimeMillis());
        if (id == null) return false;
        try {
            Intent intent = new Intent(context, VoiceCallService.class).setAction(START).putExtra("call", id);
            if (context.startForegroundService(intent) != null) return true;
        } catch (RuntimeException denied) {
            // The Activity may have lost permission to start a microphone service.
        }
        call.stop(listener);
        return false;
    }

    static void stop(Listener listener) { call.stop(listener); }

    static void muted(Listener listener, boolean value) { call.muted(listener, value); }

    @Override public IBinder onBind(Intent intent) { return null; }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent == null ? null : intent.getAction();
        if (START.equals(action)) call.start(this, intent.getStringExtra("call"));
        else if (call.active()) call.action(this, action, getSystemService(KeyguardManager.class).isKeyguardLocked());
        else stopSelf(startId);
        return START_NOT_STICKY;
    }

    @Override public boolean promote() {
        try {
            NotificationChannel channel = new NotificationChannel(CHANNEL, getString(R.string.voice_call_channel),
                    NotificationManager.IMPORTANCE_LOW);
            channel.setDescription(getString(R.string.voice_call_channel_description));
            channel.setShowBadge(false);
            getSystemService(NotificationManager.class).createNotificationChannel(channel);
            Notification notification = notification();
            if (Build.VERSION.SDK_INT >= 30) {
                startForeground(NOTICE, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE);
            } else {
                startForeground(NOTICE, notification);
            }
            if (!call.active()) return false;
            if (Build.VERSION.SDK_INT >= 28) watchBlocks();
            if (!allowed(this)) return false;
            wakeLock = getSystemService(PowerManager.class).newWakeLock(
                    PowerManager.PARTIAL_WAKE_LOCK, getPackageName() + ":voice-call");
            wakeLock.acquire();
            return true;
        } catch (RuntimeException denied) {
            return false;
        }
    }

    private void watchBlocks() {
        IntentFilter filter = new IntentFilter(NotificationManager.ACTION_APP_BLOCK_STATE_CHANGED);
        filter.addAction(NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED);
        BroadcastReceiver receiver = new BroadcastReceiver() {
            @Override public void onReceive(Context context, Intent intent) {
                if (!notificationsEnabled(context)) call.ended(VoiceCallService.this);
            }
        };
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(receiver, filter, RECEIVER_NOT_EXPORTED);
        else registerReceiver(receiver, filter);
        blocks = receiver;
    }

    @Override public boolean refresh() {
        try {
            if (!allowed(this)) return false;
            getSystemService(NotificationManager.class).notify(NOTICE, notification());
            return true;
        } catch (RuntimeException denied) {
            return false;
        }
    }

    @Override public void retire() {
        if (blocks != null) unregisterReceiver(blocks);
        blocks = null;
        if (wakeLock != null && wakeLock.isHeld()) wakeLock.release();
        wakeLock = null;
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    @Override public void onTaskRemoved(Intent rootIntent) {
        call.ended(this);
        super.onTaskRemoved(rootIntent);
    }

    @Override public void onDestroy() {
        call.ended(this);
        super.onDestroy();
    }

    private PendingIntent control(String action) {
        return PendingIntent.getService(this, NOTICE, new Intent(this, VoiceCallService.class).setAction(action),
                PendingIntent.FLAG_IMMUTABLE);
    }

    private Notification notification() {
        Notification.Builder notice = new Notification.Builder(this, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_dsh)
                .setContentTitle(getString(R.string.voice_call_title))
                .setCategory(Notification.CATEGORY_CALL)
                .setOngoing(true)
                .setOnlyAlertOnce(true);
        if (!call.active()) return notice.build();
        if (Build.VERSION.SDK_INT >= 31) {
            notice.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        }
        Intent open = new Intent(this, MainActivity.class)
                .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP);
        PendingIntent end = control(call.hangUp());
        String mute = getString(call.muted() ? R.string.voice_call_unmute : R.string.voice_call_mute);
        Notification.Action.Builder toggle = new Notification.Action.Builder(null, mute, control(call.toggle()));
        if (Build.VERSION.SDK_INT >= 31 && call.muted()) toggle.setAuthenticationRequired(true);
        return notice.setContentText(getString(call.muted() ? R.string.voice_call_muted : R.string.voice_call_running))
                .setWhen(call.startedAt())
                .setShowWhen(true)
                .setUsesChronometer(true)
                .setContentIntent(PendingIntent.getActivity(this, NOTICE, open, PendingIntent.FLAG_IMMUTABLE))
                .setDeleteIntent(end)
                .addAction(toggle.build())
                .addAction(new Notification.Action.Builder(null, getString(R.string.voice_call_hang_up), end).build())
                .build();
    }
}
