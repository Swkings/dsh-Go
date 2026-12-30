package com.wails.app;

import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.webkit.WebView;

import androidx.activity.result.ActivityResultLauncher;
import androidx.activity.result.contract.ActivityResultContracts;
import androidx.appcompat.app.AppCompatActivity;
import androidx.core.content.FileProvider;
import androidx.lifecycle.Lifecycle;
import androidx.webkit.JavaScriptReplyProxy;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;

import java.io.File;
import java.io.IOException;
import java.util.Collections;

// Delegate capture to the system camera. No camera permission, device
// library access, URI from the result intent or raw photo enters the page.
final class ChatCamera {
    private static final String NAME = "dshCamera";
    private static final int GRANTS = Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_WRITE_URI_PERMISSION;
    private final AppCompatActivity activity;
    private final WebView view;
    private final CameraFile files;
    private final ActivityResultLauncher<Uri> launch;
    private volatile JavaScriptReplyProxy owner;
    // Android can still return the old result after a page navigation.
    // Do not launch another request until the previous callback arrives.
    private boolean awaiting;
    private Uri grant;
    private File output;

    ChatCamera(AppCompatActivity activity, WebView view) {
        this.activity = activity;
        this.view = view;
        files = new CameraFile(activity.getCacheDir());
        if (!activity.getPackageManager().hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY) ||
                !WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER) ||
                !WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_ARRAY_BUFFER)) {
            launch = null;
            return;
        }
        launch = activity.registerForActivityResult(new ActivityResultContracts.TakePicture() {
            @Override public Intent createIntent(Context context, Uri uri) {
                Intent intent = super.createIntent(context, uri);
                intent.setClipData(ClipData.newRawUri("", uri));
                return intent.addFlags(GRANTS);
            }
        }, this::captured);
        WebViewCompat.addWebMessageListener(view, NAME, Collections.singleton("https://wails.localhost"),
            (source, message, origin, main, reply) -> {
                if (!main || !VoiceScreenPolicy.local(origin.getScheme(), origin.getAuthority())
                        || message.getType() != WebMessageCompat.TYPE_STRING || !"take".equals(message.getData())) return;
                if (awaiting || owner != null || !source.isShown() ||
                        activity.getLifecycle().getCurrentState() != Lifecycle.State.RESUMED) {
                    reply.postMessage("error");
                    return;
                }
                owner = reply;
                try {
                    output = files.create();
                    grant = FileProvider.getUriForFile(activity, activity.getPackageName() + ".chat-camera", output);
                    awaiting = true;
                    launch.launch(grant);
                } catch (IOException | RuntimeException failed) {
                    awaiting = false;
                    retire();
                    reply.postMessage("error");
                }
            });
    }

    private void revoke() {
        if (grant != null) {
            activity.revokeUriPermission(grant, GRANTS);
            grant = null;
        }
    }

    private void captured(boolean success) {
        awaiting = false;
        revoke();
        if (output == null) return;
        JavaScriptReplyProxy reply = owner;
        if (!success) {
            retire();
            reply.postMessage("cancel");
            return;
        }
        File file = output;
        output = null;
        new Thread(() -> {
            try {
                CameraFile.deliver(file, () -> owner == reply, SharedPhotos::encode, part ->
                    view.post(() -> {
                        if (owner != reply) return;
                        if ((part[1] & 2) != 0) owner = null;
                        reply.postMessage(part);
                    }));
            } catch (IOException | RuntimeException failed) {
                view.post(() -> {
                    if (owner != reply) return;
                    owner = null;
                    reply.postMessage("error");
                });
            }
        }, "chat-camera").start();
    }

    void retire() {
        owner = null;
        revoke();
        if (output != null) {
            output.delete();
            output = null;
        }
    }

    void close() {
        retire();
        if (launch != null) WebViewCompat.removeWebMessageListener(view, NAME);
    }
}
