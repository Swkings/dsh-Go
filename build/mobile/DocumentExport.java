package com.wails.app;

import android.app.Activity;
import android.content.ContentResolver;
import android.content.Intent;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;

import androidx.activity.result.ActivityResult;
import androidx.activity.result.ActivityResultLauncher;
import androidx.activity.result.contract.ActivityResultContracts;
import androidx.appcompat.app.AppCompatActivity;
import androidx.lifecycle.DefaultLifecycleObserver;
import androidx.lifecycle.LifecycleOwner;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.io.OutputStream;
import java.lang.ref.WeakReference;

/** Go serializes requests. Keep the temporary path across activity recreation, never in saved state. */
final class DocumentExport implements DefaultLifecycleObserver {
    private static WeakReference<DocumentExport> current = new WeakReference<>(null);
    private static File pending;
    private final ActivityResultLauncher<Intent> picker;
    private final ContentResolver resolver;

    private static native void bind(String cache);
    private static native void complete(int status);

    static void attach(AppCompatActivity activity) {
        bind(activity.getCacheDir().getAbsolutePath());
        current = new WeakReference<>(new DocumentExport(activity));
    }

    private DocumentExport(AppCompatActivity activity) {
        resolver = activity.getContentResolver();
        picker = activity.registerForActivityResult(new ActivityResultContracts.StartActivityForResult(), this::result);
        activity.getLifecycle().addObserver(this);
    }

    @Override public void onDestroy(LifecycleOwner owner) {
        if (current.get() != this) return;
        current.clear();
        if (pending != null && !((Activity) owner).isChangingConfigurations()) {
            pending = null;
            complete(0);
        }
    }

    static boolean save(byte[] path) {
        return new Handler(Looper.getMainLooper()).post(() -> {
            DocumentExport host = current.get();
            if (host == null) {
                complete(-2);
                return;
            }
            pending = new File(new String(path, StandardCharsets.UTF_8));
            String name = pending.getName();
            Intent intent = new Intent(Intent.ACTION_CREATE_DOCUMENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType(name.endsWith(".txt") ? "text/plain" : "application/octet-stream")
                    .putExtra(Intent.EXTRA_TITLE, name);
            try {
                host.picker.launch(intent);
            } catch (RuntimeException failure) {
                pending = null;
                complete(-2);
            }
        });
    }

    private void result(ActivityResult result) {
        File source = pending;
        if (source == null) return;
        pending = null;
        if (result.getResultCode() != Activity.RESULT_OK) {
            complete(0);
            return;
        }
        Intent data = result.getData();
        Uri uri = data == null ? null : data.getData();
        if (uri == null || !"content".equals(uri.getScheme())) {
            complete(-1);
            return;
        }
        new Thread(() -> {
            try (OutputStream stream = resolver.openOutputStream(uri, "wt")) {
                if (stream == null) throw new IOException();
                Files.copy(source.toPath(), stream);
            } catch (IOException | RuntimeException error) {
                complete(-1);
                return;
            }
            complete(1);
        }, "DSH export").start();
    }
}
