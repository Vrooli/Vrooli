package com.vrooli.portal.tv;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.PorterDuff;
import android.graphics.drawable.Drawable;
import android.widget.TextView;

/** Icon-only navigation keeps page selection separate from remote focus. */
final class NavigationTab extends TextView {
    private final Paint focusRing = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Drawable icon;
    NavigationTab(Context context, String label, int iconResource) {
        super(context);
        this.icon = context.getDrawable(iconResource);
        int iconSize = TvTheme.dp(context, 28);
        icon.setBounds(0, 0, iconSize, iconSize);
        setText("");
        setContentDescription(label);
        setTextSize(18);
        setTextColor(TvTheme.SECONDARY);
        setIncludeFontPadding(false);
        setGravity(android.view.Gravity.CENTER);
        setFocusable(true);
        setClickable(true);
        focusRing.setColor(TvTheme.ACCENT);
        focusRing.setStyle(Paint.Style.STROKE);
        focusRing.setStrokeWidth(TvTheme.dp(context, 2));
        updateIconTint();
    }

    @Override protected void drawableStateChanged() {
        super.drawableStateChanged();
        updateIconTint();
        invalidate();
    }

    private void updateIconTint() {
        int color = isSelected() ? TvTheme.ACCENT : TvTheme.NAVIGATION_INACTIVE;
        icon.setColorFilter(color, PorterDuff.Mode.SRC_IN);
    }

    @Override protected void onDraw(Canvas canvas) {
        float left = (getWidth() - icon.getBounds().width()) * 0.5f;
        float top = (getHeight() - icon.getBounds().height()) * 0.5f;
        canvas.save();
        canvas.translate(left, top);
        icon.draw(canvas);
        canvas.restore();
        if (isFocused()) {
            float radius = Math.min(getWidth(), getHeight()) * 0.5f - focusRing.getStrokeWidth();
            canvas.drawCircle(getWidth() * 0.5f, getHeight() * 0.5f, radius, focusRing);
        }
    }
}
