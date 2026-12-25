package com.wails.app;

import android.content.Context;
import android.os.Bundle;
import android.os.SystemClock;
import android.view.MotionEvent;
import android.view.accessibility.AccessibilityManager;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.Button;

import java.util.function.BooleanSupplier;

final class PetAskButton extends Button {
    private final PetAskPolicy.Gesture gesture = new PetAskPolicy.Gesture();
    private final BooleanSupplier active;
    private long armedAt = Long.MAX_VALUE;

    PetAskButton(Context context, CharSequence text, BooleanSupplier active, Runnable click) {
        super(context);
        this.active = active;
        setEnabled(false);
        setFilterTouchesWhenObscured(true);
        setAllCaps(false);
        setSingleLine(false);
        setEllipsize(null);
        setText(text);
        setOnClickListener(v -> click.run());
    }

    void arm() {
        setEnabled(false);
        armedAt = SystemClock.uptimeMillis() + PetAskPolicy.DELAY_MS;
        postDelayed(this::refresh, PetAskPolicy.DELAY_MS);
    }

    void refresh() {
        setEnabled(isAttachedToWindow() && SystemClock.uptimeMillis() >= armedAt && active.getAsBoolean());
    }

    @Override public boolean dispatchTouchEvent(MotionEvent event) {
        if (!gesture.accept(event.getActionMasked() == MotionEvent.ACTION_DOWN, event.getDownTime(), armedAt,
                isEnabled() && active.getAsBoolean() && event.getPointerCount() == 1,
                PetAsk.injecting(), event.getFlags())) {
            setPressed(false);
            cancelLongPress();
            return true;
        }
        return super.dispatchTouchEvent(event);
    }

    @Override public boolean performClick() {
        return isEnabled() && SystemClock.uptimeMillis() >= armedAt && active.getAsBoolean()
                && !PetAsk.injecting() && super.performClick();
    }

    @Override public boolean performAccessibilityAction(int action, Bundle arguments) {
        if (action == AccessibilityNodeInfo.ACTION_CLICK || action == AccessibilityNodeInfo.ACTION_LONG_CLICK) {
            AccessibilityManager a11y = getContext().getSystemService(AccessibilityManager.class);
            if (!a11y.isTouchExplorationEnabled() || !isEnabled() || PetAsk.injecting()
                    || SystemClock.uptimeMillis() < armedAt || !active.getAsBoolean()) return false;
        }
        return super.performAccessibilityAction(action, arguments);
    }
}
