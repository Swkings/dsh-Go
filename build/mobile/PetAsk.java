package com.wails.app;

import android.content.Context;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.graphics.PixelFormat;
import android.graphics.Rect;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.text.Editable;
import android.text.InputFilter;
import android.text.InputType;
import android.text.Layout;
import android.text.TextWatcher;
import android.view.ContextThemeWrapper;
import android.view.Gravity;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewTreeObserver;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.nio.charset.StandardCharsets;
import java.util.concurrent.Executor;
import java.util.concurrent.Executors;
import java.util.function.BooleanSupplier;

/** One focusable window per explicit long press. An offer never crosses windows. */
public final class PetAsk extends ScrollView {
    private static native byte[] exchange(byte[] request);
    private static final Executor WORKER = Executors.newSingleThreadExecutor();
    // Revocation must reach Go while the other worker is still verifying a send with the host.
    private static final Executor CLOSER = Executors.newSingleThreadExecutor();
    private static BooleanSupplier guard = () -> false;

    public static void setInjectionGuard(BooleanSupplier source) { guard = source; }
    static boolean injecting() { return guard.getAsBoolean(); }

    private final Handler main = new Handler(Looper.getMainLooper());
    private final PetOverlayService owner;
    private final WindowManager windows;
    private final SharedPreferences prefs;
    private final TextView target, status, previewHint;
    private final LinearLayout replies;
    private final Button change, home;
    private final EditText input;
    private final PetAskButton send, voice;
    private final PetComputerPicker computers;
    private volatile boolean retired;
    private boolean busy, loaded, fresh;
    private String offer = "";

    static boolean dark(Context ctx) {
        return (ctx.getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK)
                == Configuration.UI_MODE_NIGHT_YES;
    }

    PetAsk(PetOverlayService service, Context context, WindowManager manager) {
        super(new ContextThemeWrapper(context, dark(context)
                ? android.R.style.Theme_Material_NoActionBar : android.R.style.Theme_Material_Light_NoActionBar));
        owner = service;
        windows = manager;
        prefs = service.getSharedPreferences("pet_ask", Context.MODE_PRIVATE);
        setImportantForAutofill(IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS);
        if (Build.VERSION.SDK_INT >= 29) setImportantForContentCapture(IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS);
        GradientDrawable background = new GradientDrawable();
        background.setCornerRadius(dp(20));
        background.setColor(dark(context) ? 0xff20242b : 0xfff8f9fe);
        setBackground(background);
        setClipToOutline(true);
        LinearLayout sheet = column();
        sheet.setPadding(dp(12), dp(8), dp(12), dp(8));
        addView(sheet);
        TextView heading = label();
        heading.setText(R.string.pet_ask_title);
        heading.setTextSize(18);
        sheet.addView(row(heading, button(R.string.pet_ask_close, owner::dismissAsk)));
        LinearLayout body = column();
        sheet.addView(body);
        target = label();
        body.addView(target);
        status = label();
        status.setAccessibilityLiveRegion(ACCESSIBILITY_LIVE_REGION_POLITE);
        body.addView(status);
        replies = column();
        body.addView(replies);
        input = new EditText(getContext());
        input.setHint(R.string.pet_ask_title);
        input.setMaxLines(4);
        input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        input.setImeOptions(EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING | EditorInfo.IME_FLAG_NO_EXTRACT_UI);
        input.setFilters(new InputFilter[]{new InputFilter.LengthFilter(PetAskPolicy.MAX_TEXT)});
        input.setEnabled(false);
        body.addView(input);
        previewHint = label();
        previewHint.setTextSize(13);
        previewHint.setText(R.string.pet_ask_preview);
        body.addView(previewHint);
        change = button(R.string.pet_ask_new, () -> select(fresh ? "current" : "new"));
        change.setEnabled(false);
        send = new PetAskButton(getContext(), getResources().getString(R.string.pet_ask_send),
                () -> ready() && !input.getText().toString().trim().isEmpty(),
                () -> submit(input.getText().toString().trim(), "", "", -1));
        body.addView(row(change, send));
        voice = new PetAskButton(getContext(), getResources().getString(R.string.pet_ask_voice_open),
                () -> ready() && input.isEnabled(), () -> {
                    // Transfer the offer before returnToApp closes this window.
                    String ticket = offer;
                    offer = "";
                    PetSpeech.open(owner, ticket, input.getText().toString());
                });
        voice.setVisibility(GONE);
        body.addView(voice);
        computers = new PetComputerPicker(getContext(), body, WORKER, this::ready, this::chooseComputer);
        sheet.addView(computers);
        home = button(R.string.pet_ask_home, owner::returnToApp);
        sheet.addView(row(home, button(R.string.pet_ask_stop, () -> PetOverlay.closed(owner, ""))));
        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
            @Override public void afterTextChanged(Editable s) {
                prefs.edit().putString("draft", s.toString()).apply();
                send.refresh();
            }
        });
    }

    private int dp(int size) { return Math.round(size * getResources().getDisplayMetrics().density); }

    private TextView label() {
        TextView view = new TextView(getContext());
        view.setTextSize(15);
        view.setPadding(dp(6), dp(4), dp(6), dp(4));
        return view;
    }

    private Button button(int text, Runnable click) {
        Button b = new Button(getContext());
        b.setAllCaps(false);
        b.setSingleLine(false);
        b.setText(text);
        b.setOnClickListener(v -> { if (live() && !injecting()) click.run(); });
        return b;
    }

    private LinearLayout column() {
        LinearLayout group = new LinearLayout(getContext());
        group.setOrientation(LinearLayout.VERTICAL);
        return group;
    }

    private LinearLayout row(View a, View b) {
        LinearLayout row = new LinearLayout(getContext());
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.addView(a, new LinearLayout.LayoutParams(0, LayoutParams.WRAP_CONTENT, 1));
        row.addView(b, new LinearLayout.LayoutParams(0, LayoutParams.WRAP_CONTENT, 1));
        return row;
    }

    @SuppressWarnings("deprecation")
    void open(int width) {
        WindowManager.LayoutParams params = new WindowManager.LayoutParams(
                Math.min(width - dp(16), dp(360)), LayoutParams.WRAP_CONTENT,
                WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY, WindowManager.LayoutParams.FLAG_SECURE
                | WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL | WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH,
                PixelFormat.TRANSLUCENT);
        params.gravity = Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL;
        params.y = dp(8);
        // Fit the keyboard once in window coordinates. Never accumulate repeated inset callbacks.
        if (Build.VERSION.SDK_INT >= 30) {
            params.setFitInsetsTypes(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
            params.softInputMode = WindowManager.LayoutParams.SOFT_INPUT_ADJUST_NOTHING;
        } else {
            params.softInputMode = WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE;
        }
        windows.addView(this, params);
        // A local offer can arrive before WindowManager's first attach traversal.
        post(() -> {
            if (!live()) return;
            if (Build.VERSION.SDK_INT >= 33) {
                android.window.OnBackInvokedDispatcher back = findOnBackInvokedDispatcher();
                if (back != null) back.registerOnBackInvokedCallback(
                        android.window.OnBackInvokedDispatcher.PRIORITY_OVERLAY,
                        () -> { if (live()) owner.dismissAsk(); });
            }
            select("current");
        });
    }

    private boolean live() { return !retired && isAttachedToWindow() && owner.live(this); }
    private boolean ready() { return live() && !busy && !offer.isEmpty(); }

    @Override public boolean dispatchKeyEventPreIme(KeyEvent event) {
        if (event.getKeyCode() == KeyEvent.KEYCODE_BACK) return dispatchKeyEvent(event);
        return super.dispatchKeyEventPreIme(event);
    }

    @Override public boolean dispatchKeyEvent(KeyEvent event) {
        if (event.getKeyCode() != KeyEvent.KEYCODE_BACK) return super.dispatchKeyEvent(event);
        if (event.getAction() == KeyEvent.ACTION_UP && !event.isCanceled() && live()) owner.dismissAsk();
        return true;
    }

    @Override public boolean dispatchTouchEvent(MotionEvent event) {
        if (event.getActionMasked() == MotionEvent.ACTION_OUTSIDE) {
            if (live()) owner.dismissAsk();
            return true;
        }
        return super.dispatchTouchEvent(event);
    }

    void dismiss() {
        retired = true;
        release(offer);
        try {
            windows.removeViewImmediate(this);
        } catch (IllegalArgumentException detached) {
            // Permission loss may already have detached both overlay windows.
        }
    }

    static JSONObject call(String action, String offer, String text, String event, String decision, int index) {
        try {
            JSONObject request = new JSONObject().put("action", action).put("offer", offer);
            if ("send".equals(action)) request.put("text", text);
            if ("transcribe".equals(action)) request.put("audio", text);
            if ("chooseComputer".equals(action)) request.put("index", index);
            if ("respond".equals(action)) request.put("eventId", event).put("decision", decision).put("index", index);
            byte[] result = exchange(request.toString().getBytes(StandardCharsets.UTF_8));
            if (result != null) return new JSONObject(new String(result, StandardCharsets.UTF_8));
        } catch (JSONException | UnsatisfiedLinkError unavailable) {
            // Never log input, credentials or request contents.
        }
        return null;
    }

    static void release(String token) {
        if (!token.isEmpty()) CLOSER.execute(() -> call("close", token, "", "", "", -1));
    }

    static void dismissPreview(String token) {
        if (!token.isEmpty()) CLOSER.execute(() -> call("dismissPreview", token, "", "", "", -1));
    }

    static void openPreview(String token) {
        CLOSER.execute(() -> call("openPreview", token, "", "", "", -1));
    }

    private void chooseComputer(String token, int index) {
        if (!ready() || !token.equals(offer) || injecting()) return;
        // Enqueue the selection before returnToApp dismisses the offer on the same queue.
        CLOSER.execute(() -> call("chooseComputer", token, "", "", "", index));
        owner.returnToApp();
    }

    private void select(String action) {
        release(offer);
        offer = "";
        busy = true;
        computers.bind("");
        voice.setVisibility(GONE);
        change.setEnabled(false);
        send.setEnabled(false);
        input.setEnabled(false);
        target.setText("");
        replies.removeAllViews();
        status.setVisibility(VISIBLE);
        status.setText(R.string.pet_ask_loading);
        WORKER.execute(() -> {
            if (retired) return;
            JSONObject result = call(action, "", "", "", "", -1);
            main.post(() -> {
                if (!live()) {
                    if (result != null) release(result.optString("offer"));
                    return;
                }
                // Serialized behind any previous window's send acknowledgement.
                if (!loaded) {
                    loaded = true;
                    input.setText(prefs.getString("draft", ""));
                    input.setSelection(input.length());
                }
                display(result, false);
            });
        });
    }

    private void submit(String text, String event, String decision, int index) {
        if (!ready() || injecting()) return;
        String token = offer;
        boolean sending = decision.isEmpty();
        busy = true;
        computers.bind("");
        voice.setVisibility(GONE);
        change.setEnabled(false);
        send.setEnabled(false);
        input.setEnabled(false);
        replies.removeAllViews();
        status.setVisibility(VISIBLE);
        status.setText(R.string.pet_ask_wait);
        WORKER.execute(() -> {
            if (retired) return;
            JSONObject result = call(sending ? "send" : "respond", token, text, event, decision, index);
            main.post(() -> {
                boolean success = result != null && result.optString("issue").isEmpty();
                // No later window can edit this draft until its own select callback, queued after this one.
                if (success && sending) prefs.edit().remove("draft").apply();
                String preview = success && sending ? result.optString("preview") : "";
                if (!live()) {
                    dismissPreview(preview);
                    return;
                }
                if (success) {
                    owner.dismissAsk();
                    if (!preview.isEmpty()) owner.preview(preview);
                } else display(result, !sending);
            });
        });
    }

    private void display(JSONObject result, boolean answerFailed) {
        busy = false;
        String issue = result == null ? "failed" : result.optString("issue");
        String next = result == null ? "" : result.optString("offer");
        if (!next.isEmpty()) {
            if (!next.equals(offer)) release(offer);
            offer = next;
            fresh = result.optBoolean("new");
            String title = result.optString("title");
            if (fresh || title.isEmpty()) title = getResources().getString(fresh ? R.string.pet_ask_new : R.string.pet_ask_current);
            target.setText(result.optString("host") + " · " + title);
        }
        if (answerFailed || !issue.isEmpty() && !"failed".equals(issue) && !"busy".equals(issue)) {
            release(offer);
            offer = "";
        }
        if (offer.isEmpty() && issue.isEmpty()) issue = "failed";
        status.setVisibility(issue.isEmpty() ? GONE : VISIBLE);
        status.setText(issueText(issue));
        computers.bind(offer);
        change.setEnabled(true);
        if (offer.isEmpty()) fresh = true;
        change.setText(fresh ? R.string.pet_ask_current : R.string.pet_ask_new);
        JSONObject pending = result == null ? null : result.optJSONObject("pending");
        home.setText(pending == null && !answerFailed ? R.string.pet_ask_home : R.string.pet_ask_review);
        replies.removeAllViews();
        input.setVisibility(pending == null && !answerFailed ? VISIBLE : GONE);
        previewHint.setVisibility(input.getVisibility());
        send.setVisibility(input.getVisibility());
        voice.setVisibility(input.getVisibility() == VISIBLE && !offer.isEmpty() && result != null && result.optBoolean("dictation")
                ? VISIBLE : GONE);
        if (voice.getVisibility() == VISIBLE) voice.arm();
        if (answerFailed) return;
        if (pending != null) {
            if (!offer.isEmpty() && PetAskPolicy.actionable(pending)) showPrompt(pending);
            else reviewInApp();
        } else {
            input.setEnabled(true);
            send.arm();
            if (!offer.isEmpty()) input.post(() -> {
                if (!ready()) return;
                input.requestFocus();
                getContext().getSystemService(InputMethodManager.class).showSoftInput(input, 0);
            });
        }
    }

    private int issueText(String issue) {
        switch (issue) {
            case "offline": return R.string.pet_ask_offline;
            case "busy": return R.string.pet_ask_busy;
            case "stale": return R.string.pet_ask_stale;
            case "invalid": return R.string.pet_ask_invalid;
            default: return R.string.pet_ask_failed;
        }
    }

    private void reviewInApp() {
        replies.removeAllViews();
        status.setText(R.string.pet_ask_pending);
        status.setVisibility(VISIBLE);
    }

    private void showPrompt(JSONObject pending) {
        String event = pending.optString("eventId");
        TextView detail = label();
        detail.setText(pending.optString("text"));
        replies.addView(detail);
        if ("approval".equals(pending.optString("kind"))) {
            replies.addView(answer(getResources().getString(R.string.pet_ask_reject), event, "rejected", -1));
            replies.addView(answer(getResources().getString(R.string.pet_ask_once), event, "allowed-once", -1));
        } else {
            JSONArray choices = pending.optJSONArray("choices");
            for (int i = 0; i < choices.length(); i++) replies.addView(answer(choices.optString(i), event, "answer", i));
        }
        replies.getViewTreeObserver().addOnPreDrawListener(new ViewTreeObserver.OnPreDrawListener() {
            @Override public boolean onPreDraw() {
                replies.getViewTreeObserver().removeOnPreDrawListener(this);
                if (!live() || detail.getParent() != replies) return true;
                if (!complete()) {
                    reviewInApp();
                    return false;
                }
                for (int i = 1; i < replies.getChildCount(); i++) ((PetAskButton) replies.getChildAt(i)).arm();
                return true;
            }
        });
    }

    private PetAskButton answer(String text, String event, String decision, int index) {
        return new PetAskButton(getContext(), text, () -> ready() && complete(),
                () -> submit("", event, decision, index));
    }

    private boolean complete() {
        if (!whole(target)) return false;
        for (int i = 0; i < replies.getChildCount(); i++) if (!whole((TextView) replies.getChildAt(i))) return false;
        return replies.getChildCount() > 1;
    }

    private static boolean whole(TextView view) {
        Rect visible = new Rect();
        Layout layout = view.getLayout();
        if (layout == null || !view.getLocalVisibleRect(visible) || visible.width() != view.getWidth()
                || visible.height() != view.getHeight()) return false;
        int count = layout.getLineCount();
        if (count == 0) return false;
        boolean clipped = layout.getHeight() > view.getHeight() - view.getCompoundPaddingTop() - view.getCompoundPaddingBottom();
        for (int i = 0; i < count; i++) {
            clipped |= layout.getEllipsisCount(i) != 0 || layout.getLineWidth(i) > layout.getWidth() + 0.5f;
        }
        return PetAskPolicy.fits(count, layout.getLineEnd(count - 1), view.getText().length(), clipped);
    }
}
