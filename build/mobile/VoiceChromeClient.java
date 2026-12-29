package com.wails.app;

import android.Manifest;
import android.content.pm.PackageManager;
import android.webkit.PermissionRequest;
import android.webkit.WebChromeClient;
import android.webkit.WebView;

import androidx.activity.result.ActivityResultLauncher;
import androidx.activity.result.contract.ActivityResultContracts;
import androidx.appcompat.app.AppCompatActivity;
import androidx.lifecycle.DefaultLifecycleObserver;
import androidx.lifecycle.Lifecycle;
import androidx.lifecycle.LifecycleOwner;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;

import java.util.Arrays;
import java.util.Collections;

class VoiceChromeClient extends WebChromeClient implements DefaultLifecycleObserver {
    private static final String[] AUDIO = {PermissionRequest.RESOURCE_AUDIO_CAPTURE};
    private static final String SCREEN = "dshVoiceScreen";
    private final ActivityResultLauncher<String> permission;
    private final VoiceScreenPolicy screen = new VoiceScreenPolicy();
    private final WebView view;
    private VoiceBackground background;
    private boolean ownsFlag;
    private PermissionRequest pending;
    private boolean requesting;

    VoiceChromeClient(AppCompatActivity activity, WebView view) {
        this.view = view;
        permission = activity.registerForActivityResult(
            new ActivityResultContracts.RequestPermission(), allowed -> {
                PermissionRequest request = pending;
                pending = null;
                requesting = false;
                if (request == null) return;
                if (allowed) {
                    request.grant(AUDIO);
                    screen.granted();
                } else request.deny();
            });
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            activity.getLifecycle().addObserver(this);
            background = new VoiceBackground(activity, view, this::keepScreenOn);
            WebViewCompat.addWebMessageListener(view, SCREEN, Collections.singleton("https://wails.localhost"),
                (source, message, origin, main, reply) -> {
                    if (!main || !VoiceScreenPolicy.local(origin.getScheme(), origin.getAuthority())
                            || message.getType() != WebMessageCompat.TYPE_STRING) return;
                    boolean foreground = activity.getLifecycle().getCurrentState() == Lifecycle.State.RESUMED
                            && source.isShown();
                    boolean permitted = activity.checkSelfPermission(Manifest.permission.RECORD_AUDIO)
                            == PackageManager.PERMISSION_GRANTED;
                    keepScreenOn(screen.update(message.getData(), foreground, permitted, reply::postMessage));
                });
        }
    }

    // Only the visible Activity owns the screen flag, even during a background call.
    private void keepScreenOn(boolean on) {
        if (on && !view.getKeepScreenOn()) {
            view.setKeepScreenOn(true);
            ownsFlag = true;
        } else if (!on && ownsFlag) {
            view.setKeepScreenOn(false);
            ownsFlag = false;
        }
    }

    static void newDocument(WebView view) {
        WebChromeClient client = view.getWebChromeClient();
        if (client instanceof VoiceChromeClient) {
            VoiceChromeClient voice = (VoiceChromeClient) client;
            voice.pending = null;
            voice.screen.newDocument();
            if (voice.background != null) voice.background.newDocument();
            voice.keepScreenOn(false);
        }
    }

    @Override public void onPause(LifecycleOwner owner) {
        screen.pause();
        keepScreenOn(false);
    }

    @Override public void onStop(LifecycleOwner owner) {
        onPause(owner);
    }

    @Override public void onDestroy(LifecycleOwner owner) {
        pending = null;
        onPause(owner);
        WebViewCompat.removeWebMessageListener(view, SCREEN);
    }

    @Override
    public void onPermissionRequest(PermissionRequest request) {
        // Do not extend microphone access to a dev server or other WebView origins.
        if (requesting || !VoiceScreenPolicy.local(request.getOrigin().getScheme(), request.getOrigin().getAuthority())
                || !Arrays.equals(request.getResources(), AUDIO)) {
            request.deny();
            return;
        }
        pending = request;
        requesting = true;
        permission.launch(Manifest.permission.RECORD_AUDIO);
    }

    @Override
    public void onPermissionRequestCanceled(PermissionRequest request) {
        if (pending == request) pending = null;
    }
}
