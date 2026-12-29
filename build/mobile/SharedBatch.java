package com.wails.app;

import android.content.ContentResolver;
import android.net.Uri;
import android.os.CancellationSignal;

import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.atomic.AtomicReference;

// URI access begins only on the first pull after the confirmed count/caption.
abstract class SharedBatch {
    final String kind;
    final List<Uri> sources;
    final AtomicReference<InputStream> sourceStream = new AtomicReference<>();
    final String caption;
    int index;
    private boolean started;

    SharedBatch(String kind, List<Uri> sources, String caption) {
        this.kind = kind;
        this.sources = sources;
        this.caption = caption;
    }

    void close() {
        InputStream stream = sourceStream.getAndSet(null);
        if (stream != null) {
            try { stream.close(); } catch (IOException ignored) {}
        }
    }

    final byte[] read(ContentResolver resolver, CancellationSignal stop) throws IOException {
        if (!started) {
            started = true;
            if (sources.size() > 9) return new byte[] {3};
            if (caption.length() > ShareInput.MAX_TEXT) return ReplayFile.TOO_LARGE;
            return header(resolver, stop);
        }
        stop.throwIfCanceled();
        return pull(resolver, stop);
    }

    byte[] header(ContentResolver resolver, CancellationSignal stop) throws IOException {
        return ("\0" + (char) sources.size() + caption).getBytes(StandardCharsets.UTF_8);
    }

    abstract byte[] pull(ContentResolver resolver, CancellationSignal stop) throws IOException;
}
