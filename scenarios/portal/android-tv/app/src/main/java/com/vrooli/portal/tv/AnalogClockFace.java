package com.vrooli.portal.tv;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.View;
import java.time.LocalTime;

/** Small, legible clock face for the weather and time panel. */
final class AnalogClockFace extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final float density;

    AnalogClockFace(Context context) {
        super(context);
        density = context.getResources().getDisplayMetrics().density;
        setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    @Override protected void onDraw(Canvas canvas) {
        super.onDraw(canvas);
        float cx = getWidth() / 2f, cy = getHeight() / 2f;
        float radius = Math.min(getWidth(), getHeight()) * 0.44f;
        paint.setStyle(Paint.Style.FILL); paint.setColor(0xFF102033);
        canvas.drawCircle(cx, cy, radius + 4 * density, paint);
        paint.setStyle(Paint.Style.STROKE); paint.setStrokeWidth(1.5f * density); paint.setColor(0x667E9AB2);
        canvas.drawCircle(cx, cy, radius + 4 * density, paint);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (int i = 0; i < 60; i++) {
            double angle = Math.PI * i / 30.0 - Math.PI / 2.0;
            float outer = radius - 3 * density;
            float inner = radius - (i % 5 == 0 ? 12 : 6) * density;
            paint.setStrokeWidth((i % 5 == 0 ? 2 : 1) * density);
            paint.setColor(i % 5 == 0 ? 0xFFE5ECF2 : 0x667F94A9);
            canvas.drawLine(cx + (float) Math.cos(angle) * inner, cy + (float) Math.sin(angle) * inner,
                    cx + (float) Math.cos(angle) * outer, cy + (float) Math.sin(angle) * outer, paint);
        }
        LocalTime now = LocalTime.now();
        double minuteAngle = Math.PI * (now.getMinute() + now.getSecond() / 60.0) / 30.0 - Math.PI / 2.0;
        double hourAngle = Math.PI * ((now.getHour() % 12) + now.getMinute() / 60.0) / 6.0 - Math.PI / 2.0;
        hand(canvas, cx, cy, hourAngle, radius * 0.52f, 4 * density, 0xFFF4F0E6);
        hand(canvas, cx, cy, minuteAngle, radius * 0.76f, 2.5f * density, 0xFFAFF0D0);
        paint.setStyle(Paint.Style.FILL); paint.setColor(0xFFF4F0E6);
        canvas.drawCircle(cx, cy, 3.5f * density, paint);
    }

    private void hand(Canvas canvas, float cx, float cy, double angle, float length, float width, int color) {
        paint.setStyle(Paint.Style.STROKE); paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setStrokeWidth(width); paint.setColor(color);
        canvas.drawLine(cx, cy, cx + (float) Math.cos(angle) * length, cy + (float) Math.sin(angle) * length, paint);
    }
}
