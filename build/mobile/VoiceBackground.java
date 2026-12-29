package com.wails.app;

import android.Manifest;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.webkit.WebView;

import androidx.activity.result.ActivityResultLauncher;
import androidx.activity.result.contract.ActivityResultContracts;
import androidx.appcompat.app.AppCompatActivity;
import androidx.lifecycle.DefaultLifecycleObserver;
import androidx.lifecycle.Lifecycle;
import androidx.lifecycle.LifecycleOwner;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewCompat;

import java.util.Collections;
import java.util.function.Consumer;

final class VoiceBackground implements DefaultLifecycleObserver {
    private static final String CHANNEL = "dshVoiceBackground";
    private final AppCompatActivity activity;
    private final WebView view;
    private final Consumer<Boolean> screen;
    private final ActivityResultLauncher<String[]> request;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final VoiceCapturePolicy policy = new VoiceCapturePolicy();
    private boolean requesting;
    private Call call;

    VoiceBackground(AppCompatActivity activity, WebView view, Consumer<Boolean> screen) {
        this.activity = activity;
        this.view = view;
        this.screen = screen;
        request = activity.registerForActivityResult(new ActivityResultContracts.RequestMultiplePermissions(), result -> {
            requesting = false;
            if (call == null) return;
            if (!allowed()) call.end("denied");
            else if (visible()) call.start();
        });
        activity.getLifecycle().addObserver(this);
        WebViewCompat.addWebMessageListener(view, CHANNEL, Collections.singleton("https://wails.localhost"),
            (source, message, origin, top, reply) -> {
                if (top && VoiceScreenPolicy.local(origin.getScheme(), origin.getAuthority())
                        && message.getType() == WebMessageCompat.TYPE_STRING)
                    receive(message.getData(), reply::postMessage);
            });
    }

    private boolean allowed() {
        return activity.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
                && VoiceCallService.notificationsEnabled(activity);
    }

    private boolean visible() {
        return activity.getLifecycle().getCurrentState() == Lifecycle.State.RESUMED && view.isShown();
    }

    private void receive(String message, Consumer<String> reply) {
        if (message == null) return;
        String[] parts = message.split(":", 3);
        if (parts.length < 2) return;
        long id, interval;
        try {
            id = Long.parseLong(parts[1]);
            interval = parts.length == 3 ? Long.parseLong(parts[2]) : 0;
        } catch (NumberFormatException malformed) {
            return;
        }
        String op = parts[0];
        if ("start".equals(op)) {
            if (call != null || requesting || !policy.start(id, visible())) {
                reply.accept("cancel:" + id);
                return;
            }
            call = new Call(id, reply);
            if (allowed()) call.start();
            else {
                requesting = true;
                String mic = Manifest.permission.RECORD_AUDIO;
                request.launch(Build.VERSION.SDK_INT >= 33
                        ? new String[]{mic, Manifest.permission.POST_NOTIFICATIONS} : new String[]{mic});
            }
            return;
        }
        if (call == null || !policy.owns(id)) return;
        if ("stop".equals(op)) call.end(null);
        else if (policy.active) call.update(op, interval);
    }

    @Override public void onResume(LifecycleOwner owner) {
        if (call == null || requesting) return;
        if (!allowed()) call.end("denied");
        else if (!call.dispatched) call.start();
        else if (call.received) screen.accept(true);
    }

    @Override public void onPause(LifecycleOwner owner) {
        // A system permission prompt pauses the Activity before delivering its result.
        if (call != null && !requesting && (!policy.active || !allowed())) call.end("cancel");
    }

    @Override public void onStop(LifecycleOwner owner) {
        if (call != null && !policy.active) call.end("cancel");
    }

    void newDocument() {
        if (call != null) call.end(null);
        policy.newDocument();
    }

    @Override public void onDestroy(LifecycleOwner owner) {
        newDocument();
        WebViewCompat.removeWebMessageListener(view, CHANNEL);
    }

    private final class Call implements VoiceCallService.Listener, Runnable {
        final long id;
        final Consumer<String> reply;
        boolean dispatched;
        boolean received;
        boolean answered;
        VoiceMicrophone mic;

        Call(long id, Consumer<String> reply) {
            this.id = id;
            this.reply = reply;
        }

        void start() {
            dispatched = true;
            if (!visible() || !VoiceCallService.start(activity, this)) end("denied");
        }

        @Override public void ready() {
            if (call != this) return;
            if (!visible() || !allowed()) {
                end("denied");
                return;
            }
            policy.active = answered = true;
            reply.accept("ready:" + id);
            main.postDelayed(this, 5000);
        }

        // During playback and mute there are no PCM acknowledgements. Do not
        // leave an orphaned microphone service if the renderer is suspended.
        @Override public void run() {
            if (call != this) return;
            if (!answered || !allowed()) {
                end("cancel");
                return;
            }
            answered = false;
            reply.accept("check:" + id);
            main.postDelayed(this, 5000);
        }

        void update(String op, long interval) {
            switch (op) {
                case "alive": answered = true; break;
                case "mute": setMuted(true); break;
                case "unmute": setMuted(false); break;
                case "confirm":
                    if (mic == null && policy.canSubmit(interval) && allowed())
                        reply.accept("confirmed:" + id + ":" + interval);
                    else end("cancel");
                    break;
                case "idle":
                    if (policy.mode(interval, false)) release();
                    break;
                case "listen":
                    if (!policy.mode(interval, true)) return;
                    if (mic != null) release();
                    try {
                        mic = new VoiceMicrophone(this::frame, this::ended);
                    } catch (RuntimeException unavailable) {
                        end("cancel");
                    }
                    break;
                case "ack":
                    if (mic != null && policy.acknowledge(interval)) mic.acknowledge();
                    break;
            }
        }

        private void frame(String data) {
            if (!received) {
                received = true;
                if (visible()) screen.accept(true);
            }
            reply.accept("pcm:" + id + ":" + policy.sent() + ":" + data);
        }

        @Override public void toggleMute() {
            if (call != this || !policy.active) return;
            setMuted(!policy.muted);
        }

        private void setMuted(boolean muted) {
            policy.setMuted(muted);
            if (policy.muted) release();
            VoiceCallService.muted(this, policy.muted);
            if (call == this) reply.accept((policy.muted ? "muted:" : "unmuted:") + id);
        }

        @Override public void ended() {
            if (call == this) end("cancel");
        }

        private void release() {
            if (mic != null) mic.close();
            mic = null;
        }

        void end(String reason) {
            call = null;
            policy.active = false;
            main.removeCallbacks(this);
            release();
            screen.accept(false);
            VoiceCallService.stop(this);
            if (reason != null) reply.accept(reason + ":" + id);
        }
    }
}
