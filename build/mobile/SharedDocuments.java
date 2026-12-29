package com.wails.app;

import android.content.ContentResolver;
import android.content.res.AssetFileDescriptor;
import android.database.Cursor;
import android.net.Uri;
import android.os.CancellationSignal;
import android.provider.OpenableColumns;

import java.io.IOException;
import java.io.InputStream;
import java.util.List;

// Each item starts with a display name. Go validates it before asking for
// bytes. An empty part ends a file, even if the provider supplied no size.
final class SharedDocuments extends SharedBatch {
    private boolean named;
    private int remaining = ReplayFile.LIMIT;

    SharedDocuments(List<Uri> sources, String caption) {
        super("documents:", sources, caption);
    }

    @Override byte[] pull(ContentResolver resolver, CancellationSignal stop) throws IOException {
        Uri uri = sources.get(index);
        if (!named) {
            String[] columns = {OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
            try (Cursor cursor = resolver.query(uri, columns, null, null, null, stop)) {
                if (cursor == null || !cursor.moveToFirst()) return ReplayFile.READ;
                int n = cursor.getColumnIndex(columns[0]), s = cursor.getColumnIndex(columns[1]);
                if (n < 0 || cursor.isNull(n)) return ReplayFile.READ;
                if (s >= 0 && !cursor.isNull(s) && cursor.getLong(s) > remaining) return ReplayFile.TOO_LARGE;
                named = true;
                return ShareInput.read(cursor.getString(n));
            }
        }
        InputStream input = sourceStream.get();
        if (input == null) {
            AssetFileDescriptor source = resolver.openAssetFileDescriptor(uri, "r", stop);
            if (source == null) return ReplayFile.READ;
            try {
                input = source.createInputStream();
            } catch (Exception failure) {
                source.close();
                throw failure;
            }
            sourceStream.set(input);
            stop.throwIfCanceled();
        }
        byte[] part = ShareInput.documentChunk(input, remaining);
        if (part.length == 1 && part[0] == 0) {
            close();
            index++;
            named = false;
        } else {
            remaining -= part.length - 1;
        }
        return part;
    }
}
