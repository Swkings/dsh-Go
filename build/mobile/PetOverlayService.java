package com.wails.app;

import android.app.AppOpsManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.content.res.Configuration;
import android.graphics.Insets;
import android.graphics.PixelFormat;
import android.graphics.Point;
import android.hardware.display.DisplayManager;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.view.Display;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewConfiguration;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.WindowMetrics;

public final class PetOverlayService extends Service {
    private static final String CHANNEL = "dsh-pet";
    private static final String STOP = "com.wails.app.action.STOP_PET";
    private static final int NOTICE = 3090;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final AppOpsManager.OnOpChangedListener permission =
            (op, pkg) -> main.post(() -> PetOverlay.changed(this));
    private AppOpsManager watcher;
    private WindowManager windows;
    private PetSprite pet;
    private WindowManager.LayoutParams layout;
    private int maxX, maxY;

    @Override public IBinder onBind(Intent intent) { return null; }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent == null || STOP.equals(intent.getAction()) || !PetOverlay.requested()) {
            PetOverlay.closed(this, "");
            stopSelf();
            return START_NOT_STICKY;
        }
        try {
            Notification notification = notification();
            if (Build.VERSION.SDK_INT >= 34) {
                startForeground(NOTICE, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            } else {
                startForeground(NOTICE, notification);
            }
            AppOpsManager ops = getSystemService(AppOpsManager.class);
            ops.startWatchingMode(AppOpsManager.OPSTR_SYSTEM_ALERT_WINDOW, getPackageName(), permission);
            watcher = ops;
        } catch (RuntimeException denied) {
            PetOverlay.closed(this, "service");
            stopSelf();
            return START_NOT_STICKY;
        }
        PetOverlay.started(this);
        return START_NOT_STICKY;
    }

    private Intent openApp() {
        return new Intent(this, MainActivity.class).addFlags(
                Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
    }

    private Notification notification() {
        NotificationChannel channel = new NotificationChannel(CHANNEL, getString(R.string.pet_overlay_channel),
                NotificationManager.IMPORTANCE_LOW);
        channel.setShowBadge(false);
        getSystemService(NotificationManager.class).createNotificationChannel(channel);
        PendingIntent open = PendingIntent.getActivity(this, NOTICE, openApp(), PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getService(this, NOTICE,
                new Intent(this, PetOverlayService.class).setAction(STOP), PendingIntent.FLAG_IMMUTABLE);
        return new Notification.Builder(this, CHANNEL)
                .setSmallIcon(R.mipmap.ic_launcher)
                .setContentTitle(getString(R.string.pet_overlay_title))
                .setContentText(getString(R.string.pet_overlay_hint))
                .setOngoing(true)
                .setContentIntent(open)
                .addAction(new Notification.Action.Builder(null, getString(R.string.pet_overlay_stop), stop).build())
                .build();
    }

    @Override public void onConfigurationChanged(Configuration config) {
        super.onConfigurationChanged(config);
        PetOverlay.changed(this);
    }

    @Override public void onTaskRemoved(Intent rootIntent) {
        PetOverlay.closed(this, "");
        super.onTaskRemoved(rootIntent);
    }

    @Override public void onDestroy() {
        hide();
        PetOverlay.destroyed(this);
        if (watcher != null) watcher.stopWatchingMode(permission);
        super.onDestroy();
    }

    void close() {
        hide();
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    boolean showing() { return pet != null && pet.isAttachedToWindow(); }

    private void hide() {
        if (pet == null) return;
        pet.cancelLongPress();
        try {
            windows.removeViewImmediate(pet);
        } catch (IllegalArgumentException detached) {
            // The system may have already removed the window on permission loss.
        }
        pet = null;
        windows = null;
    }

    private Context windowContext() {
        if (Build.VERSION.SDK_INT < 30) return this;
        Display display = getSystemService(DisplayManager.class).getDisplay(Display.DEFAULT_DISPLAY);
        return createDisplayContext(display).createWindowContext(
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, null);
    }

    // TOP|LEFT coordinates are relative to the system-bar-fitted window frame.
    @SuppressWarnings("deprecation")
    private Point usableSize() {
        Point size = new Point();
        if (Build.VERSION.SDK_INT >= 30) {
            WindowMetrics metrics = windows.getCurrentWindowMetrics();
            Insets insets = metrics.getWindowInsets().getInsetsIgnoringVisibility(
                    WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
            size.x = metrics.getBounds().width() - insets.left - insets.right;
            size.y = metrics.getBounds().height() - insets.top - insets.bottom;
        } else {
            windows.getDefaultDisplay().getSize(size);
        }
        return size;
    }

    void display(PetSprite.Animation animation) {
        if (animation == null) {
            hide();
            return;
        }
        boolean adding = pet == null;
        if (adding) {
            Context context = windowContext();
            windows = context.getSystemService(WindowManager.class);
            pet = new PetSprite(context, animation);
            pet.setContentDescription(getString(R.string.pet_overlay_title));
            pet.setOnClickListener(view -> {
                try {
                    startActivity(openApp());
                } catch (RuntimeException unavailable) {
                    PetOverlay.closed(this, "unavailable");
                }
            });
            pet.setOnLongClickListener(view -> {
                PetOverlay.closed(this, "");
                return true;
            });
            pet.setOnTouchListener(new Drag(context));
        } else {
            pet.setAnimation(animation);
        }
        Point size = usableSize();
        int dpi = pet.getResources().getDisplayMetrics().densityDpi;
        int width = animation.width(dpi), height = animation.height(dpi);
        maxX = Math.max(0, size.x - width);
        maxY = Math.max(0, size.y - height);
        if (layout == null) {
            layout = new WindowManager.LayoutParams(width, height,
                    WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
                    WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL,
                    PixelFormat.TRANSLUCENT);
            layout.gravity = Gravity.TOP | Gravity.LEFT;
            if (Build.VERSION.SDK_INT >= 34) layout.setCanPlayMoveAnimation(false);
            layout.x = maxX - Math.round(16f * dpi / 160);
            layout.y = maxY * 2 / 3;
        }
        layout.width = width;
        layout.height = height;
        position(layout.x, layout.y);
        if (adding) windows.addView(pet, layout);
        else windows.updateViewLayout(pet, layout);
    }

    private void position(int x, int y) {
        layout.x = Math.max(0, Math.min(x, maxX));
        layout.y = Math.max(0, Math.min(y, maxY));
    }

    // Leave taps and long presses to View. Only take over after crossing touch slop.
    private final class Drag implements View.OnTouchListener {
        private final int slop;
        private boolean moving;
        private float x, y;
        private int left, top;

        Drag(Context context) { slop = ViewConfiguration.get(context).getScaledTouchSlop(); }

        @Override public boolean onTouch(View view, MotionEvent event) {
            switch (event.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    moving = false;
                    x = event.getRawX();
                    y = event.getRawY();
                    left = layout.x;
                    top = layout.y;
                    return false;
                case MotionEvent.ACTION_MOVE:
                    float dx = event.getRawX() - x, dy = event.getRawY() - y;
                    if (!moving && Math.hypot(dx, dy) <= slop) return false;
                    moving = true;
                    view.cancelLongPress();
                    view.setPressed(false);
                    position(left + Math.round(dx), top + Math.round(dy));
                    try {
                        windows.updateViewLayout(view, layout);
                    } catch (RuntimeException rejected) {
                        PetOverlay.closed(PetOverlayService.this, "window");
                    }
                    return true;
                default:
                    return moving;
            }
        }
    }
}
