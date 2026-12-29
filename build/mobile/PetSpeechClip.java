package com.wails.app;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.Base64;

/** VoiceMicrophone supplies 100 ms blocks of mono PCM16 at 16 kHz. */
final class PetSpeechClip {
    private static final int FRAME = 3200;
    private final ByteBuffer wav;

    PetSpeechClip(int frames) {
        wav = ByteBuffer.allocate(44 + FRAME * frames).order(ByteOrder.LITTLE_ENDIAN);
        wav.position(44);
    }

    boolean add(String encoded) {
        wav.put(Base64.getDecoder().decode(encoded));
        return !wav.hasRemaining();
    }

    int frames() { return (wav.position() - 44) / FRAME; }

    String encoded() {
        int length = wav.position();
        wav.flip();
        wav.put("RIFF".getBytes(StandardCharsets.US_ASCII)).putInt(length - 8);
        wav.put("WAVEfmt ".getBytes(StandardCharsets.US_ASCII));
        wav.putInt(16).putShort((short) 1).putShort((short) 1).putInt(16000).putInt(32000);
        wav.putShort((short) 2).putShort((short) 16);
        wav.put("data".getBytes(StandardCharsets.US_ASCII)).putInt(length - 44);
        return Base64.getEncoder().encodeToString(Arrays.copyOf(wav.array(), length));
    }
}
