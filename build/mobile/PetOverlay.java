package com.wails.app;

import android.app.Activity;
import android.app.Application;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.Settings;

import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/** The user's opt-in and animation live only in this process. All transitions run on main. */
public final class PetOverlay implements Application.ActivityLifecycleCallbacks {
    private static final PetOverlay state = new PetOverlay();
    private final Handler main = new Handler(Looper.getMainLooper());
    private Application app;
    private Activity resumed;
    private int visible;
    private boolean background;
    private volatile boolean granted;
    private PetOverlayService service;
    private volatile PetSprite.Animation animation;
    private CompletableFuture<String> starting;
    private String issue = "";

    private PetOverlay() {}

    private static native void bind();

    public static void attach(Activity activity) {
        if (state.app == null) {
            state.app = activity.getApplication();
            state.app.registerActivityLifecycleCallbacks(state);
            bind();
        }
    }

    // JNI calls from a Go worker. Only the worker waits for Android's service callback.
    public static String control(String action, String animation, byte[] sheet) {
        boolean ui = Looper.myLooper() == Looper.getMainLooper();
        PetSprite.Animation previous = state.animation;
        PetSprite.Animation decoded = null;
        if ("enable".equals(action) || ("sync".equals(action) && previous != null)) {
            if (ui) return state.status("unavailable");
            try {
                decoded = PetSprite.decode(animation, sheet);
            } catch (IllegalArgumentException badImage) {
                action = "image";
            }
        }
        String command = action;
        PetSprite.Animation next = decoded;
        CompletableFuture<String> result = new CompletableFuture<>();
        if (ui) {
            state.apply(command, previous, next, result);
            return result.getNow(null);
        }
        state.main.post(() -> {
            if (!result.isCancelled() || "disable".equals(command)) {
                state.apply(command, previous, next, result);
            }
        });
        try {
            // Bound the JNI wait even when the system loses a service launch callback.
            return result.get(5, TimeUnit.SECONDS);
        } catch (InterruptedException interrupted) {
            Thread.currentThread().interrupt();
        } catch (TimeoutException | ExecutionException failed) {
            // A late launch must not turn an unsuccessful request into a floating window.
        }
        if (!result.cancel(false)) return result.getNow(null);
        state.main.post(() -> {
            if (state.starting == result) state.stop("service");
        });
        return json(state.granted, false, false, "service");
    }

    private void apply(String action, PetSprite.Animation previous, PetSprite.Animation next,
                       CompletableFuture<String> result) {
        if (app == null) {
            result.complete(status("unavailable"));
            return;
        }
        permission();
        if ("disable".equals(action)) {
            stop("");
        } else if ("settings".equals(action)) {
            if (resumed == null || resumed.isFinishing()) {
                result.complete(status("unavailable"));
                return;
            }
            try {
                resumed.startActivity(new Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                        Uri.parse("package:" + app.getPackageName())));
                issue = "";
            } catch (RuntimeException unavailable) {
                issue = "unavailable";
            }
        } else if ("enable".equals(action)) {
            if (!granted || resumed == null || resumed.isFinishing()) {
                result.complete(status(granted ? "unavailable" : "permission"));
                return;
            }
            animation = next;
            issue = "";
            if (service == null && starting == null) {
                starting = result;
                try {
                    if (app.startForegroundService(new Intent(app, PetOverlayService.class)) == null) {
                        stop("service");
                    }
                } catch (RuntimeException denied) {
                    stop("service");
                }
                return;
            }
        } else if ("sync".equals(action)) {
            // A stop or newer update may have won while this sheet was decoding.
            if (previous != null && animation == previous) {
                animation = next;
                issue = "";
                render();
            }
        } else if (!"status".equals(action)) {
            result.complete(status("image".equals(action) ? "image" : "unavailable"));
            return;
        }
        result.complete(status(issue));
    }

    private boolean permission() {
        granted = Settings.canDrawOverlays(app);
        if (!granted && animation != null) stop("permission");
        if (granted && "permission".equals(issue)) issue = "";
        return granted;
    }

    private String status(String error) {
        boolean enabled = granted && animation != null && service != null;
        return json(granted, enabled, enabled && service.showing(), error);
    }

    private static String json(boolean granted, boolean enabled, boolean showing, String error) {
        return "{\"granted\":" + granted + ",\"enabled\":" + enabled
                + ",\"showing\":" + showing + ",\"issue\":\"" + error + "\"}";
    }

    static boolean requested() {
        return state.animation != null && (state.starting == null || !state.starting.isCancelled());
    }

    static void started(PetOverlayService owner) {
        state.service = owner;
        state.render();
        state.finishStart();
    }

    private void finishStart() {
        if (starting != null) {
            CompletableFuture<String> result = starting;
            starting = null;
            if (!result.complete(status(issue)) && service != null) stop("service");
        }
    }

    static void changed(PetOverlayService owner) {
        if (state.service == owner) state.render();
    }

    static boolean foreground(Activity activity) {
        return state.resumed == activity && requested() && !activity.isFinishing();
    }

    static boolean inBackground(PetOverlayService owner) {
        return state.service == owner && state.background && requested();
    }

    private void render() {
        if (service == null || !permission()) return;
        try {
            service.display(background ? animation : null);
        } catch (RuntimeException rejected) {
            if (permission()) stop("window");
        }
    }

    static void closed(PetOverlayService owner, String error) {
        if (state.service == owner || state.starting != null) state.stop(error);
    }

    static void destroyed(PetOverlayService owner) {
        if (state.service == owner) {
            state.service = null;
            state.stop("");
        }
    }

    private void stop(String error) {
        PetSpeech.cancel();
        issue = error;
        animation = null;
        if (service != null) {
            PetOverlayService current = service;
            service = null;
            current.close();
        }
        finishStart();
    }

    @Override public void onActivityStarted(Activity activity) {
        if (activity instanceof MainActivity && ++visible == 1) {
            background = false;
            render();
        }
    }

    @Override public void onActivityStopped(Activity activity) {
        if (!(activity instanceof MainActivity)) return;
        PetSpeech.cancel();
        if (--visible == 0 && !activity.isChangingConfigurations()) {
            background = true;
            if (activity.isFinishing()) stop("");
            else render();
        }
    }

    @Override public void onActivityResumed(Activity activity) {
        if (activity instanceof MainActivity) {
            resumed = activity;
            if (permission()) PetSpeech.resume(activity);
        }
    }

    @Override public void onActivityPaused(Activity activity) {
        if (resumed == activity) {
            resumed = null;
            PetSpeech.pause();
        }
    }

    @Override public void onActivityDestroyed(Activity activity) {
        if (resumed == activity) resumed = null;
        if (activity instanceof MainActivity && activity.isFinishing() && visible == 0) stop("");
    }

    @Override public void onActivityCreated(Activity activity, Bundle saved) {}
    @Override public void onActivitySaveInstanceState(Activity activity, Bundle saved) {}
}
