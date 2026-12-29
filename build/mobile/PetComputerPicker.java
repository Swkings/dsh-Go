package com.wails.app;

import android.content.Context;
import android.view.View;
import android.view.inputmethod.InputMethodManager;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.concurrent.Executor;
import java.util.function.BiConsumer;
import java.util.function.BooleanSupplier;

final class PetComputerPicker extends LinearLayout {
    private final View question;
    private final Executor worker;
    private final BooleanSupplier ready;
    private final BiConsumer<String, Integer> choose;

    PetComputerPicker(Context context, View question, Executor worker,
                      BooleanSupplier ready, BiConsumer<String, Integer> choose) {
        super(context);
        this.question = question;
        this.worker = worker;
        this.ready = ready;
        this.choose = choose;
        setOrientation(VERTICAL);
    }

    void bind(String offer) {
        removeAllViews();
        question.setVisibility(VISIBLE);
        if (!offer.isEmpty()) action(getResources().getText(R.string.pet_ask_computers), () -> open(offer));
    }

    private void action(CharSequence label, Runnable click) {
        PetAskButton button = new PetAskButton(getContext(), label, ready, click);
        addView(button);
        button.arm();
    }

    private void open(String offer) {
        getContext().getSystemService(InputMethodManager.class).hideSoftInputFromWindow(getWindowToken(), 0);
        question.setVisibility(GONE);
        removeAllViews();
        action(getResources().getText(R.string.pet_ask_back_to_ask), () -> bind(offer));
        TextView status = new TextView(getContext());
        status.setAccessibilityLiveRegion(ACCESSIBILITY_LIVE_REGION_POLITE);
        status.setText("…");
        addView(status);
        worker.execute(() -> {
            String[] ids = PetAskPolicy.computerIds(PetAsk.call("computers", offer, "", "", "", -1));
            post(() -> {
                if (status.getParent() != this || !ready.getAsBoolean()) return;
                if (ids == null || ids.length == 0) {
                    status.setText(ids == null ? R.string.pet_ask_failed : R.string.pet_ask_no_computers);
                    return;
                }
                status.setText(R.string.pet_ask_choose_computer);
                for (int i = 0; i < ids.length; i++) {
                    int index = i;
                    action("DSH #" + ids[i], () -> choose.accept(offer, index));
                }
            });
        });
    }
}
