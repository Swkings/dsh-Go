package com.wails.app;

import java.io.Closeable;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.RandomAccessFile;
import java.util.function.BooleanSupplier;

// Seekable for bounds, EXIF and pixels from the same read. Unlink before
// writing any bytes. Closing the handle (including process death) frees it.
final class PhotoFile implements Closeable {
    static final int MAX_INPUT = 200 << 20, MAX_OUTPUT = 20 << 20, SIDE = 2560;
    // A multiple of three lets the WebView join base64 pieces without padding.
    static final int CHUNK = 3 << 17;
    static final class TooLarge extends IOException {}

    private final RandomAccessFile file;
    private final boolean png;

    private PhotoFile(RandomAccessFile file, boolean png) {
        this.file = file;
        this.png = png;
    }

    static int fit(int side, int longest) {
        if (longest <= SIDE) return side;
        return Math.max(1, (int) Math.round((double) side * SIDE / longest));
    }

    static int sample(int longest) {
        int step = 1;
        while (longest / (step * 2) >= SIDE) step *= 2;
        return step;
    }

    private static RandomAccessFile temporary(File cache) throws IOException {
        File path = File.createTempFile("shared-", ".tmp", cache);
        RandomAccessFile file = new RandomAccessFile(path, "rw");
        if (!path.delete()) {
            file.close();
            throw new IOException();
        }
        return file;
    }

    interface Encoder {
        boolean png(RandomAccessFile raw, OutputStream target) throws IOException;
    }

    static PhotoFile prepare(File cache, InputStream input, BooleanSupplier current, Encoder encode) throws IOException {
        try (RandomAccessFile raw = temporary(cache)) {
            byte[] buf = new byte[64 << 10];
            while (current.getAsBoolean()) {
                int n = input.read(buf, 0, (int) Math.min(buf.length, MAX_INPUT + 1 - raw.length()));
                if (n < 0) break;
                if (n == 0) throw new IOException();
                if (raw.length() + n > MAX_INPUT) throw new TooLarge();
                raw.write(buf, 0, n);
            }
            if (!current.getAsBoolean() || raw.length() == 0) throw new IOException();
            raw.seek(0);
            RandomAccessFile clean = temporary(cache);
            boolean complete = false;
            try {
                OutputStream sink = new OutputStream() {
                    @Override public void write(int b) throws IOException { write(new byte[] {(byte) b}); }
                    @Override public void write(byte[] b, int off, int len) throws IOException {
                        if (!current.getAsBoolean()) throw new IOException();
                        if (clean.length() + len > MAX_OUTPUT) throw new TooLarge();
                        clean.write(b, off, len);
                    }
                };
                boolean png = encode.png(raw, sink);
                if (!current.getAsBoolean() || clean.length() == 0) throw new IOException();
                clean.seek(0);
                complete = true;
                return new PhotoFile(clean, png);
            } finally {
                if (!complete) clean.close();
            }
        }
    }

    byte[] next() throws IOException {
        long remaining = file.length() - file.getFilePointer();
        if (remaining < 1) throw new IOException();
        byte[] part = new byte[2 + (int) Math.min(CHUNK, remaining)];
        // First byte is the existing JNI success code. The next encodes
        // format (bit 0) and end of this photo (bit 1).
        part[1] = (byte) ((png ? 1 : 0) | (remaining <= CHUNK ? 2 : 0));
        file.readFully(part, 2, part.length - 2);
        return part;
    }

    @Override public void close() throws IOException { file.close(); }
}
