package com.wails.app;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.os.SystemClock;
import android.view.View;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.Arrays;

public final class PetSprite extends View {
    public static final class Animation {
        private final Motion motion;
        private final Bitmap bitmap;

        private Animation(Motion motion, Bitmap bitmap) {
            this.motion = motion;
            this.bitmap = bitmap;
        }

        String mood() { return motion.mood; }
        boolean paused() { return motion.paused; }
        public int width(int densityDpi) { return motion.pixels(motion.canvasW, densityDpi); }
        public int height(int densityDpi) { return motion.pixels(motion.canvasH, densityDpi); }
    }

    // One decoded sheet, never a bitmap per frame. Use the original overlay's
    // 6 MiB budget and derive all source edges from the actual decoded size.
    public static Animation decode(String json, byte[] sheet) {
        if (sheet == null || sheet.length == 0) throw new IllegalArgumentException();
        BitmapFactory.Options opts = new BitmapFactory.Options();
        opts.inJustDecodeBounds = true;
        BitmapFactory.decodeByteArray(sheet, 0, sheet.length, opts);
        Motion motion = Motion.parse(json, opts.outWidth, opts.outHeight);
        opts.inJustDecodeBounds = false;
        opts.inScaled = false;
        opts.inPreferredConfig = Bitmap.Config.ARGB_8888;
        opts.inSampleSize = motion.sampleSize();
        Bitmap bitmap = BitmapFactory.decodeByteArray(sheet, 0, sheet.length, opts);
        if (bitmap == null) throw new IllegalArgumentException();
        return new Animation(motion, bitmap);
    }

    // The sheet is a grid in source pixels. The box can be fractional and
    // describes where a cell belongs on the logical canvas, not its crop.
    static final class Motion {
        final int sheetW, sheetH, frameW, frameH, cols, canvasW, canvasH, size;
        final double left, top, right, bottom;
        final String mood;
        final boolean pixelArt, paused, loop;
        final int[] cells;
        private final long[] ends;
        private final int count;
        private final long duration;

        static Motion parse(String json, int width, int height) {
            if (json == null || width <= 0 || height <= 0) throw new IllegalArgumentException();
            try {
                return new Motion(new JSONObject(json), width, height);
            } catch (JSONException error) {
                throw new IllegalArgumentException(error);
            }
        }

        private static double number(JSONObject data, String key) throws JSONException {
            Object raw = data.get(key);
            if (!(raw instanceof Number)) throw new IllegalArgumentException(key);
            double value = ((Number) raw).doubleValue();
            if (!Double.isFinite(value)) throw new IllegalArgumentException(key);
            return value;
        }

        private static int integer(JSONObject data, String key, int min) throws JSONException {
            double value = number(data, key);
            if (value < min || value != (int) value) throw new IllegalArgumentException(key);
            return (int) value;
        }

        private Motion(JSONObject data, int width, int height) throws JSONException {
            sheetW = width;
            sheetH = height;
            frameW = integer(data, "frameW", 1);
            frameH = integer(data, "frameH", 1);
            cols = integer(data, "cols", 1);
            if (cols > width / frameW) throw new IllegalArgumentException("cols");
            size = integer(data, "size", 1);
            mood = data.getString("mood");
            pixelArt = data.getBoolean("pixelArt");
            paused = data.getBoolean("paused");
            loop = data.getBoolean("loop");
            JSONObject canvas = data.getJSONObject("canvas");
            canvasW = integer(canvas, "w", 1);
            canvasH = integer(canvas, "h", 1);
            JSONObject box = data.getJSONObject("box");
            double x = number(box, "x"), y = number(box, "y");
            double w = number(box, "w"), h = number(box, "h");
            if (w <= 0 || h <= 0) throw new IllegalArgumentException("box");
            left = x / canvasW;
            top = y / canvasH;
            right = (x + w) / canvasW;
            bottom = (y + h) / canvasH;

            JSONArray frames = data.getJSONArray("frames");
            if (frames.length() == 0) throw new IllegalArgumentException("frames");
            cells = new int[frames.length()];
            ends = new long[frames.length()];
            int n = 0;
            long total = 0;
            for (int i = 0; i < frames.length(); i++) {
                JSONObject frame = frames.getJSONObject(i);
                int cell = integer(frame, "i", 0);
                if (cell / cols >= height / frameH) throw new IllegalArgumentException("i");
                total += integer(frame, "ms", 1);
                // Consecutive holds need only one wake-up.
                if (n == 0 || cells[n - 1] != cell) cells[n++] = cell;
                ends[n - 1] = total;
            }
            count = n;
            duration = total;
        }

        int pixels(int side, int densityDpi) {
            double scale = size * (double) densityDpi / 160 / Math.max(canvasW, canvasH);
            return Math.max(1, (int) Math.round(side * scale));
        }

        int sampleSize() {
            int sample = 1;
            while (4L * sheetW * sheetH > (6L << 20) * sample * sample) sample *= 2;
            return sample;
        }

        int column(int col, int width) { return (int) Math.round(col * frameW * (double) width / sheetW); }
        int row(int row, int height) { return (int) Math.round(row * frameH * (double) height / sheetH); }

        int frameAt(long elapsed) {
            if (paused) return 0;
            if (!loop && elapsed >= duration) return count - 1;
            // Exact boundaries belong to the following frame.
            int i = Arrays.binarySearch(ends, 0, count, elapsed % duration);
            return i >= 0 ? i + 1 : ~i;
        }

        long nextIn(int frame, long elapsed) {
            if (paused || count == 1 || (!loop && frame == count - 1)) return 0;
            long delay = ends[frame] - elapsed % duration;
            if (frame == count - 1 && cells[frame] == cells[0]) delay += ends[0];
            return delay;
        }
    }

    private final Rect source = new Rect();
    private final Rect destination = new Rect();
    private final Paint paint = new Paint();
    private final Runnable tick = this::invalidate;
    private Animation current;
    private long started;

    public PetSprite(Context context, Animation animation) {
        super(context);
        setAnimation(animation);
    }

    public void setAnimation(Animation animation) {
        if (current == animation) return;
        removeCallbacks(tick);
        current = animation;
        started = -1;
        paint.setFilterBitmap(!animation.motion.pixelArt);
        requestLayout();
        invalidate();
    }

    @Override protected void onMeasure(int widthSpec, int heightSpec) {
        int dpi = getResources().getDisplayMetrics().densityDpi;
        setMeasuredDimension(resolveSize(current.width(dpi), widthSpec), resolveSize(current.height(dpi), heightSpec));
    }

    @Override public void onVisibilityAggregated(boolean visible) {
        super.onVisibilityAggregated(visible);
        if (visible) invalidate();
        else removeCallbacks(tick);
    }

    @Override protected void onDetachedFromWindow() {
        removeCallbacks(tick);
        super.onDetachedFromWindow();
    }

    @Override protected void onDraw(Canvas canvas) {
        Motion m = current.motion;
        Bitmap bitmap = current.bitmap;
        long now = SystemClock.uptimeMillis();
        if (started < 0) started = now;
        long elapsed = now - started;
        int frame = m.frameAt(elapsed);
        int col = m.cells[frame] % m.cols, row = m.cells[frame] / m.cols;
        int w = bitmap.getWidth(), h = bitmap.getHeight();
        source.set(m.column(col, w), m.row(row, h), m.column(col + 1, w), m.row(row + 1, h));
        destination.set((int) Math.round(m.left * getWidth()), (int) Math.round(m.top * getHeight()),
                (int) Math.round(m.right * getWidth()), (int) Math.round(m.bottom * getHeight()));
        canvas.drawBitmap(bitmap, source, destination, paint);

        removeCallbacks(tick);
        long delay = m.nextIn(frame, elapsed);
        if (delay > 0) postDelayed(tick, delay);
    }
}
