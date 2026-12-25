package com.wails.app;

import android.Manifest;
import android.webkit.PermissionRequest;
import android.webkit.WebChromeClient;

import androidx.activity.result.ActivityResultLauncher;
import androidx.activity.result.contract.ActivityResultContracts;
import androidx.appcompat.app.AppCompatActivity;

import java.util.Arrays;

class VoiceChromeClient extends WebChromeClient {
    private static final String[] AUDIO = {PermissionRequest.RESOURCE_AUDIO_CAPTURE};
    private final ActivityResultLauncher<String> permission;
    private PermissionRequest pending;

    VoiceChromeClient(AppCompatActivity activity) {
        permission = activity.registerForActivityResult(
            new ActivityResultContracts.RequestPermission(), allowed -> {
                PermissionRequest request = pending;
                pending = null;
                if (request == null) return;
                if (allowed) request.grant(AUDIO);
                else request.deny();
            });
    }

    @Override
    public void onPermissionRequest(PermissionRequest request) {
        // Do not extend microphone access to a dev server or other WebView origins.
        if (pending != null || !"https".equals(request.getOrigin().getScheme())
                || !"wails.localhost".equals(request.getOrigin().getAuthority())
                || !Arrays.equals(request.getResources(), AUDIO)) {
            request.deny();
            return;
        }
        pending = request;
        permission.launch(Manifest.permission.RECORD_AUDIO);
    }

    @Override
    public void onPermissionRequestCanceled(PermissionRequest request) {
        if (pending == request) pending = null;
    }
}
