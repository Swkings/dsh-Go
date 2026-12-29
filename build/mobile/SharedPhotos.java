package com.wails.app;

import android.content.ContentResolver;
import android.content.res.AssetFileDescriptor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Matrix;
import android.graphics.ColorSpace;
import android.media.ExifInterface;
import android.net.Uri;
import android.os.CancellationSignal;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.RandomAccessFile;
import java.util.List;
import java.util.concurrent.atomic.AtomicReference;

// The first approved read returns the caption and count. Subsequent pulls
// encode one photo at a time; no app-supplied name, URI or EXIF crosses JNI.
final class SharedPhotos extends SharedBatch {
    private final File cache;
    private final AtomicReference<PhotoFile> active = new AtomicReference<>();

    SharedPhotos(File cache, List<Uri> sources, String caption) {
        super("photos:", sources, caption);
        this.cache = cache;
    }

    @Override void close() {
        super.close();
        PhotoFile image = active.getAndSet(null);
        if (image != null) {
            try { image.close(); } catch (IOException ignored) {}
        }
    }

    @Override byte[] pull(ContentResolver resolver, CancellationSignal stop) throws IOException {
        PhotoFile image = active.get();
        if (image == null) {
            try (AssetFileDescriptor source = resolver.openAssetFileDescriptor(sources.get(index), "r", stop)) {
                if (source == null) throw new IOException();
                if (source.getLength() > PhotoFile.MAX_INPUT) throw new PhotoFile.TooLarge();
                try (InputStream in = source.createInputStream()) {
                    sourceStream.set(in);
                    image = PhotoFile.prepare(cache, in, () -> !stop.isCanceled(), SharedPhotos::encode);
                    active.set(image);
                } finally {
                    sourceStream.set(null);
                }
            }
        }
        stop.throwIfCanceled();
        byte[] part = image.next();
        if ((part[1] & 2) != 0) {
            index++;
            close();
        }
        return part;
    }

    private static boolean encode(RandomAccessFile raw, OutputStream out) throws IOException {
        BitmapFactory.Options options = new BitmapFactory.Options();
        options.inJustDecodeBounds = true;
        BitmapFactory.decodeFileDescriptor(raw.getFD(), null, options);
        if (options.outWidth <= 0 || options.outHeight <= 0 ||
                !("image/jpeg".equals(options.outMimeType) || "image/png".equals(options.outMimeType))) {
            throw new IOException();
        }
        int longest = Math.max(options.outWidth, options.outHeight);
        int w = PhotoFile.fit(options.outWidth, longest), h = PhotoFile.fit(options.outHeight, longest);
        raw.seek(0);
        int turn;
        try {
            turn = new ExifInterface(raw.getFD()).getAttributeInt(ExifInterface.TAG_ORIENTATION, 1);
        } catch (IOException noOrientation) {
            turn = 1;
        }
        raw.seek(0);
        options.inSampleSize = PhotoFile.sample(longest);
        options.inPreferredColorSpace = ColorSpace.get(ColorSpace.Named.SRGB);
        options.inJustDecodeBounds = false;
        Bitmap decoded = BitmapFactory.decodeFileDescriptor(raw.getFD(), null, options);
        if (decoded == null) throw new IOException();
        Bitmap image = decoded;
        try {
            Matrix transform = new Matrix();
            transform.setScale((float) w / decoded.getWidth(), (float) h / decoded.getHeight());
            switch (turn) {
                case 3: case 4: transform.postRotate(180); break;
                case 5: case 6: transform.postRotate(90); break;
                case 7: case 8: transform.postRotate(270); break;
            }
            if (turn == 2 || turn == 4 || turn == 5 || turn == 7) transform.postScale(-1, 1);
            image = Bitmap.createBitmap(decoded, 0, 0, decoded.getWidth(), decoded.getHeight(), transform, true);
            // Re-encode even small images. Copying original bytes could attach
            // GPS coordinates, embedded thumbnails and PNG character cards.
            boolean png = image.hasAlpha() || ("image/png".equals(options.outMimeType) && longest <= PhotoFile.SIDE);
            if (!image.compress(png ? Bitmap.CompressFormat.PNG : Bitmap.CompressFormat.JPEG, 88, out))
                throw new IOException();
            return png;
        } finally {
            if (image != decoded) image.recycle();
            decoded.recycle();
        }
    }
}
