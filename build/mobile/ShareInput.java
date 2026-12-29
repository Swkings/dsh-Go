package com.wails.app;

import java.io.InputStream;
import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.function.Function;

// Never coerce ClipData (which may fetch a URI), render HTML, or resolve a URL.
final class ShareInput {
    static final int MAX_TEXT = 200_000;

    static boolean external(String authority, String own) {
        if (authority == null || authority.isEmpty()) return false;
        for (String part : authority.split(";")) {
            String provider = part.substring(part.lastIndexOf('@') + 1);
            if (provider.equals(own) || provider.startsWith(own + ".")) return false;
        }
        return true;
    }

    static boolean photoType(String type) {
        return "image/*".equals(type) || "image/jpeg".equals(type) || "image/png".equals(type);
    }

    static final int FILE_LIMIT = 200 << 20, TOTAL_LIMIT = 400 << 20;

    private static String binaryExtension(String type) {
        if ("application/pdf".equals(type)) return ".pdf";
        if ("application/vnd.openxmlformats-officedocument.wordprocessingml.document".equals(type)) return ".docx";
        if ("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet".equals(type)) return ".xlsx";
        if ("application/vnd.openxmlformats-officedocument.presentationml.presentation".equals(type)) return ".pptx";
        return null;
    }

    static boolean documentType(String type) {
        return "text/*".equals(type) || "text/plain".equals(type) || "text/markdown".equals(type)
                || "text/csv".equals(type) || "application/json".equals(type) || binaryExtension(type) != null;
    }

    static boolean multipleType(String type) {
        return "*/*".equals(type) || "application/*".equals(type) || photoType(type) || documentType(type);
    }

    static final class Parts<T> {
        final List<T> images = new ArrayList<>();
        final List<T> files = new ArrayList<>();
        final List<String> types = new ArrayList<>();

        byte[] header(String caption) {
            return ("\0" + (char) images.size() + (char) files.size() + caption).getBytes(StandardCharsets.UTF_8);
        }
    }

    static <T> Parts<T> split(List<T> sources, Function<T, String> mime) throws IOException {
        Parts<T> parts = new Parts<>();
        for (T source : sources) {
            String type = mime.apply(source);
            if ("image/png".equals(type) || "image/jpeg".equals(type)) {
                parts.images.add(source);
            } else if (documentType(type) && !"text/*".equals(type)) {
                parts.files.add(source);
                parts.types.add(type);
            } else {
                throw new IOException();
            }
        }
        return parts;
    }

    static boolean matchesDocument(String type, String name) {
        String binary = binaryExtension(type);
        String lower = name.toLowerCase(Locale.ROOT);
        return binary != null ? lower.endsWith(binary) : lower.endsWith(".txt") || lower.endsWith(".md")
                || lower.endsWith(".csv") || lower.endsWith(".json");
    }

    static byte[] documentChunk(InputStream input, int remaining) throws IOException {
        byte[] part = new byte[1 + Math.min(3 << 17, remaining + 1)];
        int size = 0;
        while (size < part.length - 1) {
            int n = input.read(part, 1 + size, part.length - 1 - size);
            if (n < 0) break;
            if (n == 0) return ReplayFile.READ;
            size += n;
            if (size > remaining) return ReplayFile.TOO_LARGE;
        }
        return size == part.length - 1 ? part : java.util.Arrays.copyOf(part, size + 1);
    }

    // A sender may repeat URI grants in ClipData, but cannot add a hidden
    // item or substitute a different list for the preview.
    static <T> List<T> attachments(Object extra, List<T> clip, Class<T> type) {
        LinkedHashSet<T> sources = new LinkedHashSet<>();
        if (extra instanceof List<?>) {
            for (Object item : (List<?>) extra) sources.add(type.cast(item));
        } else if (extra != null) sources.add(type.cast(extra));
        if (sources.isEmpty()) sources.addAll(clip);
        if (sources.contains(null) || sources.isEmpty()
                || (!clip.isEmpty() && !sources.equals(new LinkedHashSet<>(clip)))) {
            throw new IllegalArgumentException();
        }
        return new ArrayList<>(sources);
    }

    // Android normally copies EXTRA_STREAM into ClipData. Two different
    // resources must not be collapsed into a single document confirmation.
    static <T> T stream(Object extra, List<T> clip, Class<T> type) {
        if (extra instanceof List<?>) {
            List<?> list = (List<?>) extra;
            if (list.size() > 1) throw new IllegalArgumentException();
            extra = list.isEmpty() ? null : list.get(0);
        }
        T uri = type.cast(extra);
        for (T item : clip) {
            if (uri != null && !uri.equals(item)) throw new IllegalArgumentException();
            uri = item;
        }
        return uri;
    }

    static String text(Object extra, List<CharSequence> clip, String subject) {
        StringBuilder out = new StringBuilder();
        if (extra instanceof List<?>) {
            List<?> list = (List<?>) extra;
            append(out, list);
        } else if (extra instanceof CharSequence) {
            append(out, java.util.Collections.singletonList(extra));
        }
        if (out.length() == 0) append(out, clip);
        String body = out.toString();
        String title = subject == null ? "" : subject.trim();
        if (body.isEmpty() || title.isEmpty() || body.contains(title)) return body;
        try {
            URI url = URI.create(body);
            if (url.getHost() != null && ("https".equalsIgnoreCase(url.getScheme())
                    || "http".equalsIgnoreCase(url.getScheme()))) return title + "\n" + body;
        } catch (IllegalArgumentException notALink) {
            // Ordinary prose can contain spaces or incomplete URI escapes.
        }
        return body;
    }

    private static void append(StringBuilder out, List<?> parts) {
        for (Object part : parts) {
            if (!(part instanceof CharSequence)) continue;
            String text = part.toString().trim();
            if (text.isEmpty()) continue;
            if (out.length() != 0) out.append("\n\n");
            out.append(text);
            if (out.length() > MAX_TEXT) break;
        }
    }

    static byte[] read(String text) {
        if (text.length() > MAX_TEXT) return ReplayFile.TOO_LARGE;
        // Same JNI status byte as ReplayFile. The native ticket, not the
        // contents of this text, selects the reader.
        return ("\0" + text).getBytes(StandardCharsets.UTF_8);
    }
}
