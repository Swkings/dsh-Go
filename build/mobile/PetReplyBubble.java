package com.wails.app;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.PixelFormat;
import android.graphics.Point;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Handler;
import android.os.SystemClock;
import android.text.Layout;
import android.text.StaticLayout;
import android.text.TextPaint;
import android.text.TextUtils;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.WindowManager;

import org.json.JSONObject;

import java.util.concurrent.Executor;
import java.util.concurrent.Executors;
import java.util.function.BooleanSupplier;
import java.util.function.Supplier;

final class PetReplyBubble {
    // A slow reply must never hold up the next question or its cancellation.
    private static final Executor REPLIES = Executors.newSingleThreadExecutor();
    private final PetReplyPolicy policy = new PetReplyPolicy(PetAsk::dismissPreview);
    private final Handler main;
    private final BooleanSupplier live;
    private final Runnable returnToApp;
    private final Runnable check = this::checkVisibility;
    private WindowManager windows;
    private PetAskButton bubble;

    PetReplyBubble(Handler main, BooleanSupplier live, Runnable returnToApp) {
        this.main = main;
        this.live = live;
        this.returnToApp = returnToApp;
    }

    void start(String token, Context context, WindowManager manager, WindowManager.LayoutParams pet,
               Supplier<Point> usableSize) {
        policy.begin(token);
        REPLIES.execute(() -> {
            JSONObject result = PetAsk.call("preview", token, "", "", "", -1);
            String text = result != null && result.optString("issue").isEmpty() ? result.optString("reply") : "";
            long arrived = SystemClock.elapsedRealtime();
            main.post(() -> {
                if (!policy.accept(token, text, live.getAsBoolean(), arrived, SystemClock.elapsedRealtime())) return;
                try {
                    show(token, text, context, manager, pet, usableSize.get());
                } catch (RuntimeException unavailable) {
                    // Losing a transient window does not undo the already accepted question.
                    dismiss();
                }
            });
        });
    }

    private void open(String token) {
        if (!policy.open(token, clickable(), SystemClock.elapsedRealtime())) return;
        PetAsk.openPreview(token);
        returnToApp.run();
    }

    private boolean clickable() {
        return bubble != null && bubble.isShown() && bubble.getWindowVisibility() == View.VISIBLE
                && live.getAsBoolean() && policy.remaining(SystemClock.elapsedRealtime()) > 0;
    }

    private void show(String token, String text, Context context, WindowManager manager,
                      WindowManager.LayoutParams pet, Point size) {
        float density = context.getResources().getDisplayMetrics().density;
        int gap = Math.round(8 * density), padding = Math.round(14 * density);
        boolean dark = PetAsk.dark(context);
        int limit = Math.min(size.x - 2 * gap, Math.round(240 * density));
        int target = Math.round(48 * density);
        if (limit < target) {
            dismiss();
            return;
        }
        TextPaint ink = new TextPaint(Paint.ANTI_ALIAS_FLAG);
        ink.setTextSize(TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, 14, context.getResources().getDisplayMetrics()));
        ink.setColor(dark ? 0xfff8f9fe : 0xff20242b);
        int width = Math.min(limit, Math.max(target, (int) Math.ceil(Layout.getDesiredWidth(text, ink)) + 2 * padding));
        StaticLayout lines = StaticLayout.Builder.obtain(text, 0, text.length(), ink, width - 2 * padding)
                .setMaxLines(2).setEllipsize(TextUtils.TruncateAt.END).build();
        int height = Math.max(target, lines.getHeight() + 2 * gap);
        int y = PetReplyPolicy.top(pet.y, pet.height, height, size.y, gap);
        if (y < 0) {
            dismiss();
            return;
        }
        // TextView exposes its text independently of the accessible label. Draw the
        // preview separately so TalkBack can open the conversation without reading it.
        PetAskButton view = new PetAskButton(context, "", this::clickable, () -> open(token));
        view.setContentDescription(context.getString(R.string.pet_ask_open_reply));
        view.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        view.setSaveEnabled(false);
        view.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
        if (Build.VERSION.SDK_INT >= 29) view.setImportantForContentCapture(View.IMPORTANT_FOR_CONTENT_CAPTURE_NO);
        GradientDrawable surface = new GradientDrawable() {
            @Override public void draw(Canvas canvas) {
                super.draw(canvas);
                int save = canvas.save();
                canvas.translate(padding, (height - lines.getHeight()) / 2f);
                lines.draw(canvas);
                canvas.restoreToCount(save);
            }
        };
        surface.setCornerRadius(padding);
        surface.setColor(dark ? 0xff20242b : 0xfff8f9fe);
        view.setBackground(surface);
        WindowManager.LayoutParams params = new WindowManager.LayoutParams(width, height,
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, WindowManager.LayoutParams.FLAG_SECURE
                | WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL,
                PixelFormat.TRANSLUCENT);
        params.gravity = Gravity.TOP | Gravity.LEFT;
        params.x = Math.max(gap, Math.min(pet.x + (pet.width - width) / 2, size.x - width - gap));
        params.y = y;
        manager.addView(view, params);
        windows = manager;
        bubble = view;
        view.arm();
        checkVisibility();
    }

    private void checkVisibility() {
        long left = policy.remaining(SystemClock.elapsedRealtime());
        if (left == 0 || !live.getAsBoolean()) {
            dismiss();
            return;
        }
        // The injection guard has no callback. Only check while a reply is visible.
        main.postDelayed(check, Math.min(left, 200));
    }

    void dismiss() {
        policy.dismiss();
        main.removeCallbacks(check);
        if (bubble == null) return;
        bubble.setEnabled(false);
        bubble.setBackground(null);
        try {
            windows.removeViewImmediate(bubble);
        } catch (IllegalArgumentException detached) {
            // Revocation may already have removed the window.
        }
        bubble = null;
        windows = null;
    }
}
