package com.wails.app;

import android.app.Activity;
import android.content.ClipData;
import android.content.ContentResolver;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.CancellationSignal;
import android.os.Process;
import android.provider.OpenableColumns;

import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicReference;

// Offered grants belong to one foreground Wails document. Only the native
// ticket and source kind cross the bridge before explicit preview.
final class ReplayIntake {
    private static native void notice(String id, boolean withdraw);
    private static native void pageGone();
    private static final AtomicReference<Request> current = new AtomicReference<>();
    private Request pending;
    private String offered;
    private boolean ready, resumed;

    void receive(Activity activity, Intent intent) {
        if (intent == null || (intent.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        String action = intent.getAction();
        boolean view = Intent.ACTION_VIEW.equals(action);
        if (!view && !Intent.ACTION_SEND.equals(action) && !Intent.ACTION_SEND_MULTIPLE.equals(action)) return;
        clear();
        try {
            pending = parse(activity, intent, view);
        } catch (RuntimeException malformed) {
            return;
        }
        publish();
    }

    @SuppressWarnings("deprecation")
    private static Request parse(Activity activity, Intent intent, boolean view) {
        Uri uri = intent.getData();
        ClipData clip = intent.getClipData();
        String type = intent.getType();
        if (view) {
            if (uri == null || intent.hasExtra(Intent.EXTRA_STREAM)) return null;
            if (clip != null && (clip.getItemCount() != 1 || !uri.equals(clip.getItemAt(0).getUri()))) return null;
        } else {
            if (uri != null) return null;
            ArrayList<Uri> streams = new ArrayList<>();
            ArrayList<CharSequence> texts = new ArrayList<>();
            if (clip != null) for (int i = 0; i < clip.getItemCount(); i++) {
                ClipData.Item item = clip.getItemAt(i);
                if (item.getIntent() != null) return null;
                if (item.getUri() != null) streams.add(item.getUri());
                else if (item.getText() != null) texts.add(item.getText());
            }
            android.os.Bundle extras = intent.getExtras();
            Object extra = extras == null ? null : extras.get(Intent.EXTRA_STREAM);
            boolean photos = ShareInput.photoType(type);
            boolean hasFiles = !streams.isEmpty() || (extra instanceof List<?> ? !((List<?>) extra).isEmpty() : extra != null);
            boolean multiple = Intent.ACTION_SEND_MULTIPLE.equals(intent.getAction()) && ShareInput.multipleType(type);
            if (photos || (hasFiles && (multiple || ShareInput.documentType(type)))) {
                List<Uri> files = ShareInput.attachments(extra, streams, Uri.class);
                for (Uri source : files) if (!granted(activity, intent, source)) return null;
                String caption = ShareInput.text(extras == null ? null : extras.get(Intent.EXTRA_TEXT),
                        texts, intent.getStringExtra(Intent.EXTRA_SUBJECT));
                android.content.Context context = activity.getApplicationContext();
                SharedBatch batch;
                if (multiple && files.size() > 1) batch = new SharedMixed(context, files, caption);
                else if (photos) batch = new SharedPhotos(context.getCacheDir(), files, caption);
                else if (ShareInput.documentType(type)) batch = new SharedDocuments(files, caption, type);
                else return null;
                return new Request(context.getContentResolver(), null, false, null, batch);
            }
            uri = ShareInput.stream(extra, streams, Uri.class);
            if (uri == null) {
                if (type == null || !type.startsWith("text/")) return null;
                String text = ShareInput.text(extras == null ? null : extras.get(Intent.EXTRA_TEXT),
                        texts, intent.getStringExtra(Intent.EXTRA_SUBJECT));
                return text.isEmpty() ? null : new Request(null, null, false, text, null);
            }
        }
        if (!ReplayFile.accepts(uri.getScheme(), type, granted(activity, intent, uri))) return null;
        return new Request(activity.getApplicationContext().getContentResolver(), uri, ReplayFile.TYPE.equals(type), null, null);
    }

    private static boolean granted(Activity activity, Intent intent, Uri uri) {
        int read = Intent.FLAG_GRANT_READ_URI_PERMISSION;
        return "content".equals(uri.getScheme()) && ShareInput.external(uri.getAuthority(), activity.getPackageName())
                && (intent.getFlags() & read) != 0
                && activity.checkUriPermission(uri, Process.myPid(), Process.myUid(), read) == PackageManager.PERMISSION_GRANTED;
    }

    void page(boolean trusted) {
        boolean leaving = ready && !trusted;
        ready = trusted;
        if (!trusted && offered != null) clear();
        if (leaving) pageGone();
        publish();
    }

    void foreground(boolean visible) {
        resumed = visible;
        if (!visible && offered != null) clear();
        publish();
    }

    private void publish() {
        if (!ready || !resumed || pending == null) return;
        Request previous = current.getAndSet(pending);
        if (previous != null) previous.cancel();
        offered = pending.id;
        pending = null;
        notice(offered, false);
    }

    void clear() {
        pending = null;
        Request file = current.get();
        if (offered != null) notice(offered, true);
        if (file != null && file.id.equals(offered) && current.compareAndSet(file, null)) file.cancel();
        offered = null;
    }

    // Called on a Go worker thread. An external provider may omit or understate
    // the size, and may be active during a replacement or Activity teardown.
    static byte[] resolve(String id, boolean accept) {
        Request file = current.get();
        if (file == null || !file.id.equals(id)) return null;
        byte[] result = null;
        try {
            if (accept) result = file.read();
            if (file.batch != null && result != null && result[0] == 0 && current.get() == file) return result;
        } catch (PhotoFile.TooLarge oversized) {
            result = ReplayFile.TOO_LARGE;
        } catch (Exception | OutOfMemoryError unreadable) {
            result = ReplayFile.READ;
        }
        file.cancel();
        return current.compareAndSet(file, null) ? result : null;
    }

    private static final class Request {
        final String id;
        final String text;
        final SharedBatch batch;
        final CancellationSignal stop = new CancellationSignal();
        final ContentResolver resolver;
        final Uri uri;
        final boolean typed;

        Request(ContentResolver resolver, Uri uri, boolean typed, String text, SharedBatch batch) {
            this.id = (batch != null ? batch.kind : text == null ? "" : "text:") + UUID.randomUUID();
            this.batch = batch;
            this.text = text;
            this.resolver = resolver;
            this.uri = uri;
            this.typed = typed;
        }

        void cancel() {
            stop.cancel();
            if (batch != null) batch.close();
        }

        byte[] read() throws Exception {
            if (batch != null) return batch.read(resolver, stop);
            if (text != null) return ShareInput.read(text);
            String[] columns = {OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
            String name = null;
            long size = -1;
            try (Cursor cursor = resolver.query(uri, columns, null, null, null, stop)) {
                if (cursor != null && cursor.moveToFirst()) {
                    int n = cursor.getColumnIndex(columns[0]), s = cursor.getColumnIndex(columns[1]);
                    if (n >= 0) name = cursor.getString(n);
                    if (s >= 0 && !cursor.isNull(s)) size = cursor.getLong(s);
                }
            }
            if (name == null) name = uri.getLastPathSegment();
            return ReplayFile.read(name, typed, size, () -> current.get() == this, () -> {
                android.content.res.AssetFileDescriptor file = resolver.openAssetFileDescriptor(uri, "r", stop);
                if (file == null) return null;
                try {
                    return file.createInputStream();
                } catch (Exception failure) {
                    file.close();
                    throw failure;
                }
            });
        }
    }
}
