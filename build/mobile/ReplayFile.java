package com.wails.app;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.function.BooleanSupplier;

final class ReplayFile {
    static final String TYPE = "application/vnd.dshgo+json";
    static final int LIMIT = 4 * 1024 * 1024;
    // JNI passes a status byte followed by the untouched file bytes. A null
    // response denotes a stale grant or cancellation.
    static final byte[] READ = {1}, TOO_LARGE = {2};

    static boolean accepts(String scheme, String type, boolean granted) {
        return granted && "content".equals(scheme)
                && (type == null || TYPE.equals(type) || "application/octet-stream".equals(type));
    }

    interface Source { InputStream open() throws IOException; }

    static byte[] read(String name, boolean typed, long size, BooleanSupplier current, Source source)
            throws IOException {
        if (!current.getAsBoolean()) return null;
        if (!typed && (name == null || !name.regionMatches(true, name.length() - 6, ".dshgo", 0, 6))) return READ;
        if (size > LIMIT) return TOO_LARGE;
        try (InputStream stream = source.open()) {
            if (stream == null) return READ;
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            out.write(0);
            byte[] chunk = new byte[16384];
            while (current.getAsBoolean()) {
                int n = stream.read(chunk, 0, Math.min(chunk.length, LIMIT + 2 - out.size()));
                if (n < 0) return out.toByteArray();
                if (n == 0) return READ;
                if (out.size() + n > LIMIT + 1) return TOO_LARGE;
                out.write(chunk, 0, n);
            }
            return null;
        }
    }
}
