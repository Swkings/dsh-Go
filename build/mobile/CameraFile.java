package com.wails.app;

import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;

// Only a camera intent needs a named file. Retire orphaned output after
// process death; a new document cannot claim a previous camera selection.
final class CameraFile {
    private final File directory;

    CameraFile(File cache) {
        directory = new File(cache, "chat-camera");
        File[] stale = directory.listFiles();
        if (stale != null) for (File file : stale) file.delete();
    }

    File create() throws IOException {
        if (!directory.isDirectory() && !directory.mkdir()) throw new IOException();
        return File.createTempFile("photo-", ".jpg", directory);
    }

    static void deliver(File file, BooleanSupplier current, PhotoFile.Encoder encode,
                        Consumer<byte[]> send) throws IOException {
        try (FileInputStream input = new FileInputStream(file)) {
            if (!file.delete()) throw new IOException();
            try (PhotoFile clean = PhotoFile.prepare(file.getParentFile(), input, current, encode)) {
                while (current.getAsBoolean()) {
                    byte[] chunk = clean.next();
                    send.accept(chunk);
                    if ((chunk[1] & 2) != 0) break;
                }
            }
        } finally {
            file.delete();
        }
    }
}
