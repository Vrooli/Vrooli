package com.vrooli.portal.tv;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.ColorMatrix;
import android.graphics.ColorMatrixColorFilter;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffXfermode;
import android.graphics.Shader;
import android.view.View;

/**
 * Frosted backdrop rendered from a bounded screenshot of Portal Home while the
 * transparent voice WebView is open. The hold surface blurs only the bottom
 * fade; the sidebar dims and blurs the whole home scene like the concept.
 */
final class VoiceBackdropView extends View {
    enum Mode { NONE, HOLD, SIDEBAR }

    private static final float HOLD_VEIL_FRACTION = 450f / 1080f;
    private Bitmap blurred;
    private Mode mode = Mode.NONE;
    private final Paint bitmapPaint = new Paint(Paint.FILTER_BITMAP_FLAG | Paint.ANTI_ALIAS_FLAG);
    private final Paint maskPaint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final ColorMatrixColorFilter holdFilter;
    private final ColorMatrixColorFilter sidebarFilter;

    VoiceBackdropView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
        bitmapPaint.setFilterBitmap(true);
        maskPaint.setXfermode(new PorterDuffXfermode(PorterDuff.Mode.DST_IN));
        holdFilter = filter(0.9f, 0.95f);
        sidebarFilter = filter(0.58f, 0.86f);
    }

    private static ColorMatrixColorFilter filter(float brightness, float saturation) {
        ColorMatrix saturationMatrix = new ColorMatrix();
        saturationMatrix.setSaturation(saturation);
        ColorMatrix brightnessMatrix = new ColorMatrix();
        brightnessMatrix.setScale(brightness, brightness, brightness, 1f);
        saturationMatrix.postConcat(brightnessMatrix);
        return new ColorMatrixColorFilter(saturationMatrix);
    }

    void setBitmap(Bitmap bitmap) {
        if (blurred == bitmap) return;
        Bitmap previous = blurred;
        blurred = bitmap;
        if (previous != null && !previous.isRecycled()) previous.recycle();
        invalidate();
    }

    void setMode(Mode next) {
        if (mode == next) return;
        mode = next == null ? Mode.NONE : next;
        invalidate();
    }

    void clear() {
        setMode(Mode.NONE);
        setBitmap(null);
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        Bitmap source = blurred;
        if (source == null || source.isRecycled() || mode == Mode.NONE) return;
        int width = getWidth(), height = getHeight();
        if (width <= 0 || height <= 0) return;
        if (mode == Mode.SIDEBAR) {
            bitmapPaint.setColorFilter(sidebarFilter);
            bitmapPaint.setAlpha(255);
            canvas.drawBitmap(source, null, new android.graphics.Rect(0, 0, width, height), bitmapPaint);
            return;
        }
        int veilHeight = Math.max(1, Math.round(height * HOLD_VEIL_FRACTION));
        int fadeStart = height - veilHeight;
        int save = canvas.saveLayer(0, 0, width, height, null);
        bitmapPaint.setColorFilter(holdFilter);
        bitmapPaint.setAlpha(255);
        canvas.drawBitmap(source, null, new android.graphics.Rect(0, 0, width, height), bitmapPaint);
        LinearGradient mask = new LinearGradient(
                0, fadeStart, 0, height,
                new int[]{Color.argb(0, 0, 0, 0), Color.argb(133, 0, 0, 0), Color.argb(255, 0, 0, 0)},
                new float[]{0f, 0.12f, 0.28f},
                Shader.TileMode.CLAMP);
        maskPaint.setShader(mask);
        canvas.drawRect(0, 0, width, height, maskPaint);
        canvas.restoreToCount(save);
    }

    /** Downscale, box-blur and return the bitmap to be drawn with bilinear scaling. */
    static Bitmap frost(Bitmap source) {
        if (source == null || source.isRecycled()) return null;
        int width = Math.max(1, source.getWidth() / 8);
        int height = Math.max(1, source.getHeight() / 8);
        Bitmap small = Bitmap.createScaledBitmap(source, width, height, true);
        int[] pixels = new int[width * height];
        int[] scratch = new int[pixels.length];
        small.getPixels(pixels, 0, width, 0, 0, width, height);
        int radius = Math.max(2, Math.min(8, width / 40));
        for (int pass = 0; pass < 3; pass++) blurPass(pixels, scratch, width, height, radius);
        small.setPixels(pixels, 0, width, 0, 0, width, height);
        return small;
    }

    private static void blurPass(int[] pixels, int[] scratch, int width, int height, int radius) {
        int window = radius * 2 + 1;
        for (int y = 0; y < height; y++) {
            int row = y * width;
            long a = 0, r = 0, g = 0, b = 0;
            for (int x = -radius; x <= radius; x++) {
                int color = pixels[row + clamp(x, width)];
                a += (color >>> 24) & 0xFF; r += (color >> 16) & 0xFF;
                g += (color >> 8) & 0xFF; b += color & 0xFF;
            }
            for (int x = 0; x < width; x++) {
                scratch[row + x] = ((int) (a / window) << 24) | ((int) (r / window) << 16) |
                        ((int) (g / window) << 8) | (int) (b / window);
                int outColor = pixels[row + clamp(x - radius, width)];
                int inColor = pixels[row + clamp(x + radius + 1, width)];
                a += ((inColor >>> 24) & 0xFF) - ((outColor >>> 24) & 0xFF);
                r += ((inColor >> 16) & 0xFF) - ((outColor >> 16) & 0xFF);
                g += ((inColor >> 8) & 0xFF) - ((outColor >> 8) & 0xFF);
                b += (inColor & 0xFF) - (outColor & 0xFF);
            }
        }
        for (int x = 0; x < width; x++) {
            long a = 0, r = 0, g = 0, b = 0;
            for (int y = -radius; y <= radius; y++) {
                int color = scratch[clamp(y, height) * width + x];
                a += (color >>> 24) & 0xFF; r += (color >> 16) & 0xFF;
                g += (color >> 8) & 0xFF; b += color & 0xFF;
            }
            for (int y = 0; y < height; y++) {
                int index = y * width + x;
                pixels[index] = ((int) (a / window) << 24) | ((int) (r / window) << 16) |
                        ((int) (g / window) << 8) | (int) (b / window);
                int outColor = scratch[clamp(y - radius, height) * width + x];
                int inColor = scratch[clamp(y + radius + 1, height) * width + x];
                a += ((inColor >>> 24) & 0xFF) - ((outColor >>> 24) & 0xFF);
                r += ((inColor >> 16) & 0xFF) - ((outColor >> 16) & 0xFF);
                g += ((inColor >> 8) & 0xFF) - ((outColor >> 8) & 0xFF);
                b += (inColor & 0xFF) - (outColor & 0xFF);
            }
        }
    }

    private static int clamp(int value, int size) {
        return value < 0 ? 0 : Math.min(value, size - 1);
    }
}
