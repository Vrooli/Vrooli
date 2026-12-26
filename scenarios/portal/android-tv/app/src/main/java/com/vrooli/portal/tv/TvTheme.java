package com.vrooli.portal.tv;

import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Color;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PixelFormat;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

/** Native TV tokens and focus primitives. Layouts compose these without owning colors. */
final class TvTheme {
    static final int INK = 0xFF081320;
    static final int TEXT = 0xFFF5F5F2;
    static final int SECONDARY = 0xFFBBC9D9;
    static final int NAVIGATION_INACTIVE = TEXT;
    static final int ACCENT = 0xFFAFF0D0;
    static final int SURFACE = 0xE3102033;
    static final int OVERLAY = 0xF51A2938;
    static final int FOCUS = 0xFFF4EFDE;
    private static final int FOCUS_SURFACE = 0xF025394D;
    private static final int QUIET_SURFACE = 0x66304459;
    private static final int TITLE_SURFACE = 0xEF142333;
    private static final int TITLE_REST_SURFACE = 0xE6132232;
    private static final int NAVIGATION_SURFACE = 0xAD1F3448;
    static int dp(Context context, float value) {
        return Math.round(value * context.getResources().getDisplayMetrics().density);
    }
    static TextView text(Context context, String value, int size, int color) {
        TextView view = new TextView(context);
        view.setText(value);
        view.setTextColor(color);
        view.setTextSize(size);
        view.setFontFeatureSettings("kern");
        view.setIncludeFontPadding(false);
        view.setTypeface(Typeface.create("sans-serif", Typeface.NORMAL));
        return view;
    }
    static GradientDrawable surface(Context context, int color, boolean focused) {
        GradientDrawable result = new GradientDrawable();
        result.setColor(color);
        result.setCornerRadius(dp(context, 10));
        if (focused) result.setStroke(dp(context, 2), FOCUS);
        return result;
    }
    static GradientDrawable overlay(Context context) {
        GradientDrawable result = new GradientDrawable();
        result.setColor(OVERLAY);
        result.setCornerRadius(dp(context, 22));
        return result;
    }
    static GradientDrawable artworkShade(int lowerShade) {
        return new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,
                new int[]{0x68071322, 0x00071322, lowerShade});
    }
    static Drawable titleTab(Context context, boolean focused) {
        return new TitleTab(context, focused);
    }
    static void focusTitleTab(View view, boolean focused) {
        view.setBackground(titleTab(view.getContext(), focused));
        view.setElevation(dp(view.getContext(), focused ? 6 : 0));
    }
    static Drawable navigationSelection(Context context, boolean selected) {
        return selected ? surface(context, NAVIGATION_SURFACE, true) : null;
    }
    static int quietSurface() { return QUIET_SURFACE; }
    static int focusSurface() { return FOCUS_SURFACE; }
    static LinearLayout column(Context context) {
        LinearLayout result = new LinearLayout(context);
        result.setOrientation(LinearLayout.VERTICAL);
        result.setClipChildren(false);
        result.setClipToPadding(false);
        return result;
    }
    static TextView action(Context context, String label, Runnable action) {
        TextView result = text(context, label, 16, TEXT);
        result.setGravity(Gravity.CENTER);
        result.setPadding(dp(context, 16), dp(context, 9), dp(context, 16), dp(context, 9));
        result.setFocusable(true);
        result.setClickable(true);
        result.setBackgroundColor(Color.TRANSPARENT);
        result.setOnFocusChangeListener((v, focused) -> {
            v.setBackground(focused ? surface(context, FOCUS_SURFACE, true) : null);
        });
        result.setOnClickListener(v -> action.run());
        return result;
    }
    static void focus(View view, boolean focused) {
        focus(view, view, focused);
    }
    static void focus(View surface, View transformTarget, boolean focused) {
        surface.setBackground(TvTheme.surface(surface.getContext(), focused ? FOCUS_SURFACE : SURFACE, focused));
        transformTarget.animate().cancel();
        // System reduced-motion preference is authoritative; an outline is always immediate.
        float scale = focused && ValueAnimator.areAnimatorsEnabled() ? 1.025f : 1f;
        if (ValueAnimator.areAnimatorsEnabled()) transformTarget.animate().scaleX(scale).scaleY(scale).setDuration(100).start();
        else { transformTarget.setScaleX(scale); transformTarget.setScaleY(scale); }
        surface.setElevation(dp(surface.getContext(), focused ? 4 : 0));
    }
    private TvTheme() {}

    private static final class TitleTab extends Drawable {
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Path path = new Path();
        private final float radius;
        private final float notch;

        TitleTab(Context context, boolean focused) {
            radius = dp(context, 11);
            notch = dp(context, 8);
            paint.setStyle(Paint.Style.FILL);
            paint.setColor(focused ? TITLE_SURFACE : TITLE_REST_SURFACE);
        }

        @Override protected void onBoundsChange(android.graphics.Rect bounds) {
            float left = bounds.left, top = bounds.top, right = bounds.right, bottom = bounds.bottom;
            float r = Math.min(radius, Math.min((right - left) / 2f, (bottom - top) / 2f));
            float n = Math.min(notch, (bottom - top) / 3f);
            path.reset();
            path.moveTo(left + r, top);
            path.lineTo(right - r, top);
            path.quadTo(right, top, right, top + r);
            path.lineTo(right, bottom - n);
            path.cubicTo(right, bottom - n * 0.45f, right - n * 0.45f, bottom, right - n, bottom);
            path.lineTo(left + r, bottom);
            path.lineTo(left, bottom);
            path.lineTo(left, top + r);
            path.quadTo(left, top, left + r, top);
            path.close();
        }

        @Override public void draw(Canvas canvas) { canvas.drawPath(path, paint); }
        @Override public void setAlpha(int alpha) { paint.setAlpha(alpha); invalidateSelf(); }
        @Override public void setColorFilter(android.graphics.ColorFilter filter) { paint.setColorFilter(filter); invalidateSelf(); }
        @Override public int getOpacity() { return PixelFormat.TRANSLUCENT; }
    }
}
