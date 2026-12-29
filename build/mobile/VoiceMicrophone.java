package com.wails.app;

import android.media.AudioFormat;
import android.media.AudioRecord;
import android.media.MediaRecorder;
import android.os.Handler;
import android.os.Looper;
import android.util.Base64;

import java.util.concurrent.Semaphore;
import java.util.concurrent.TimeUnit;
import java.util.function.Consumer;

/** One listening interval. Only the main thread opens or releases the recorder. */
final class VoiceMicrophone {
    private static final int RATE = 16000;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Semaphore next = new Semaphore(1);
    private final AudioRecord record;
    private volatile boolean stopped;

    VoiceMicrophone(Consumer<String> send, Runnable interrupted) {
        int minimum = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT);
        if (minimum <= 0) throw new IllegalStateException("PCM capture unavailable");
        record = new AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, RATE,
                AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, Math.max(minimum, RATE));
        try {
            record.startRecording();
            if (record.getRecordingState() != AudioRecord.RECORDSTATE_RECORDING)
                throw new IllegalStateException("Microphone unavailable");
            new Thread(() -> read(send, interrupted), "VoiceCapture").start();
        } catch (RuntimeException failure) {
            record.release();
            throw failure;
        }
    }

    private void read(Consumer<String> send, Runnable interrupted) {
        // Five 20 ms frames. Keep at most one in-flight block and never
        // accumulate a backlog of speech if the WebView stops consuming it.
        byte[] block = new byte[RATE * 2 / 10];
        try {
            while (next.tryAcquire(2, TimeUnit.SECONDS) && !stopped) {
                int offset = 0;
                while (offset < block.length && !stopped) {
                    int n = record.read(block, offset, block.length - offset);
                    if (n <= 0) return;
                    offset += n;
                }
                if (stopped) return;
                String encoded = Base64.encodeToString(block, Base64.NO_WRAP);
                main.post(() -> {
                    if (!stopped) send.accept(encoded);
                });
            }
        } catch (InterruptedException cancelled) {
            Thread.currentThread().interrupt();
        } catch (IllegalStateException unavailable) {
            // Loss of the recorder closes the call in finally.
        } finally {
            main.post(() -> {
                if (!stopped) interrupted.run();
            });
        }
    }

    void acknowledge() {
        next.release();
    }

    void close() {
        stopped = true;
        next.release();
        record.release();
    }
}
