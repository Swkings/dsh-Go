package com.wails.app;

import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.CancellationSignal;
import android.os.Process;

import java.io.IOException;
import java.util.List;

// Android may describe unlike items with a wildcard on SEND_MULTIPLE.
// Ask each provider only after approval. Both readers share one ticket and
// budget and run in the composer's order: inline images, then ordinary files.
final class SharedMixed extends SharedBatch {
    private final Context context;
    private volatile SharedPhotos photos;
    private volatile SharedDocuments documents;

    SharedMixed(Context context, List<Uri> sources, String caption) {
        super("mixed:", sources, caption);
        this.context = context;
    }

    @Override byte[] header(ContentResolver resolver, CancellationSignal stop) throws IOException {
        ShareInput.Parts<Uri> items = ShareInput.split(sources, uri -> {
            stop.throwIfCanceled();
            if (context.checkUriPermission(uri, Process.myPid(), Process.myUid(),
                    Intent.FLAG_GRANT_READ_URI_PERMISSION) != PackageManager.PERMISSION_GRANTED) {
                throw new SecurityException();
            }
            return resolver.getType(uri);
        });
        stop.throwIfCanceled();
        photos = new SharedPhotos(context.getCacheDir(), items.images, "");
        documents = new SharedDocuments(items.files, "", items.types);
        return items.header(caption);
    }

    @Override byte[] pull(ContentResolver resolver, CancellationSignal stop) throws IOException {
        if (photos.index < photos.sources.size()) {
            byte[] part = photos.pull(resolver, stop);
            if (part[0] == 0) documents.charge(part.length - 2);
            return part;
        }
        return documents.pull(resolver, stop);
    }

    @Override void close() {
        if (photos != null) photos.close();
        if (documents != null) documents.close();
    }
}
