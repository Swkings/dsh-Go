package com.wails.app;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.AppOpsManager;
import android.app.KeyguardManager;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.provider.Settings;
import android.view.View;
import android.view.WindowManager;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONObject;

import java.util.function.Consumer;

/** A single foreground handoff. No recording or draft goes through the WebView. */
final class PetSpeech {
    private static PetSpeech current;

    private final Handler main = new Handler(Looper.getMainLooper());
    private final Runnable expired = this::close;
    private final String ticket, original;
    private final SharedPreferences prefs;
    private Activity activity;
    private AlertDialog dialog;
    private LinearLayout body;
    private boolean requesting;
    private int frames;
    private AppOpsManager watcher;
    private final AppOpsManager.OnOpChangedListener permission = (op, pkg) -> main.post(this::close);
    private VoiceMicrophone microphone;
    private PetSpeechClip clip;
    private volatile boolean closed;

    private PetSpeech(Context owner, String ticket, String original) {
        this.ticket = ticket;
        this.original = original;
        prefs = owner.getSharedPreferences("pet_ask", Context.MODE_PRIVATE);
    }

    static boolean pending() { return current != null; }

    static void open(PetOverlayService owner, String ticket, String draft) {
        cancel();
        current = new PetSpeech(owner, ticket, draft);
        // An OEM may decline to bring the Activity forward.
        current.main.postDelayed(current.expired, 15000);
        owner.returnToApp();
    }

    static void resume(Activity activity) {
        if (current == null) return;
        PetSpeech speech = current;
        if (speech.activity == null) {
            speech.main.removeCallbacks(speech.expired);
            speech.activity = activity;
            if (!speech.available()) return;
            speech.show();
        } else if (speech.requesting && speech.available()) {
            speech.requesting = false;
            if (speech.allowed()) speech.ready();
            else speech.message(R.string.pet_ask_voice_permission);
        }
    }

    static void pause() {
        // The permission sheet pauses the Activity. A grant never starts recording.
        if (current != null && !current.requesting) cancel();
    }

    static void cancel() {
        if (current != null) current.close();
    }

    private void close() {
        if (closed) return;
        closed = true;
        current = null;
        main.removeCallbacks(expired);
        releaseMic();
        clip = null;
        if (watcher != null) watcher.stopWatchingMode(permission);
        PetAsk.release(ticket);
        if (body != null) body.removeAllViews();
        if (dialog != null) dialog.dismiss();
    }

    private boolean available() {
        if (closed) return false;
        if ((dialog != null && !dialog.isShowing()) || !PetAskPolicy.voiceWindow(PetOverlay.foreground(activity),
                Settings.canDrawOverlays(activity), activity.getSystemService(PowerManager.class).isInteractive(),
                activity.getSystemService(KeyguardManager.class).isKeyguardLocked(), PetAsk.injecting())) {
            close();
            return false;
        }
        return true;
    }

    private boolean allowed() {
        return activity.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED;
    }

    private boolean check() {
        if (!available()) return false;
        if (VoiceCallService.busy() || !allowed() || !original.equals(prefs.getString("draft", ""))) {
            close();
            return false;
        }
        return true;
    }

    private void show() {
        ScrollView scroll = new ScrollView(activity);
        scroll.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        if (Build.VERSION.SDK_INT >= 29) scroll.setImportantForContentCapture(View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS);
        body = new LinearLayout(activity);
        body.setOrientation(LinearLayout.VERTICAL);
        int pad = (int) (20 * activity.getResources().getDisplayMetrics().density);
        body.setPadding(pad, pad, pad, 0);
        scroll.addView(body);
        dialog = new AlertDialog.Builder(activity).setTitle(R.string.pet_ask_voice_title).setView(scroll)
                .setNegativeButton(android.R.string.cancel, (d, which) -> close()).create();
        dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        dialog.setOnDismissListener(d -> close());
        try {
            dialog.show();
        } catch (WindowManager.BadTokenException unavailable) {
            close();
            return;
        }
        dialog.getWindow().getDecorView().getViewTreeObserver().addOnWindowFocusChangeListener(focused -> {
            if (!focused && !requesting) close();
        });
        if (VoiceCallService.busy()) {
            message(R.string.pet_ask_voice_busy);
            return;
        }
        exchange("speech", null, result -> {
            frames = result.optInt("speechFrames");
            if (frames < 3) message(R.string.pet_ask_voice_missing);
            else ready();
        });
    }

    private TextView message(int id) {
        body.removeAllViews();
        TextView status = new TextView(activity);
        status.setTextSize(16);
        status.setText(id);
        body.addView(status);
        return status;
    }

    private void action(int id, Runnable run) {
        View step = body.getChildAt(0);
        PetAskButton button = new PetAskButton(activity, activity.getText(id),
                () -> step.getParent() == body && available(), run);
        body.addView(button);
        button.arm();
    }

    private void ready() {
        message(R.string.pet_ask_voice_hint);
        if (allowed()) action(R.string.pet_ask_voice_start, this::start);
        else action(R.string.pet_ask_voice_grant, () -> {
            requesting = true;
            message(R.string.pet_ask_voice_permission);
            try {
                activity.requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, 7011);
            } catch (SecurityException denied) {
                requesting = false;
            }
        });
    }

    private void start() {
        if (!check()) return;
        clip = new PetSpeechClip(frames);
        TextView status = message(R.string.pet_ask_voice_listening);
        action(R.string.pet_ask_voice_stop, this::stop);
        try {
            AppOpsManager ops = activity.getSystemService(AppOpsManager.class);
            ops.startWatchingMode(AppOpsManager.OPSTR_RECORD_AUDIO, activity.getPackageName(), permission);
            watcher = ops;
            microphone = new VoiceMicrophone(data -> {
                if (!check()) return;
                if (clip.add(data)) stop();
                else {
                    microphone.acknowledge();
                    if (clip.frames() % 10 == 0)
                        status.setText(activity.getString(R.string.pet_ask_voice_listening) + " " + (clip.frames() / 10) + " s");
                }
            }, this::interrupted);
        } catch (RuntimeException unavailable) {
            interrupted();
        }
    }

    private void releaseMic() {
        if (microphone != null) microphone.close();
        microphone = null;
    }

    private void interrupted() {
        releaseMic();
        clip = null;
        message(R.string.pet_ask_voice_failed);
    }

    private void stop() {
        releaseMic();
        if (!check()) return;
        if (clip.frames() < 3) {
            interrupted();
            return;
        }
        message(R.string.pet_ask_voice_confirm);
        action(R.string.pet_ask_voice_recognize, () -> {
            if (!check()) return;
            exchange("transcribe", clip, this::review);
            clip = null;
        });
    }

    private void review(JSONObject result) {
        String text = result.optString("transcript");
        String merged = PetAskPolicy.appendSpeech(original, prefs.getString("draft", ""), text);
        if (merged == null) {
            message(R.string.pet_ask_voice_length);
            return;
        }
        message(R.string.pet_ask_voice_review);
        TextView transcript = new TextView(activity);
        transcript.setText(text);
        transcript.setTextSize(18);
        body.addView(transcript);
        action(R.string.pet_ask_voice_append, () -> {
            if (!check()) return;
            // Pure nonblocking ownership check. Do not enqueue a later write behind a host switch.
            JSONObject resultNow = PetAsk.call("appendSpeech", ticket, "", "", "", -1);
            if (resultNow == null || !resultNow.optBoolean("canAppend")) {
                message(R.string.pet_ask_stale);
                return;
            }
            if (!check()) return;
            prefs.edit().putString("draft", merged).apply();
            message(R.string.pet_ask_voice_saved);
            dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setText(android.R.string.ok);
        });
    }

    private void exchange(String action, PetSpeechClip audio, Consumer<JSONObject> accept) {
        message(R.string.pet_ask_voice_wait);
        new Thread(() -> {
            String data = audio == null ? "" : audio.encoded();
            if (closed) return;
            JSONObject result = PetAsk.call(action, ticket, data, "", "", -1);
            main.post(() -> {
                boolean active = audio == null ? available() : check();
                if (!active) return;
                if (result == null || !result.optString("issue").isEmpty()) {
                    String issue = result == null ? "" : result.optString("issue");
                    message("voice".equals(issue) ? R.string.pet_ask_voice_missing :
                            "stale".equals(issue) ? R.string.pet_ask_stale : R.string.pet_ask_voice_failed);
                } else accept.accept(result);
            });
        }, "PetSpeech").start();
    }
}
