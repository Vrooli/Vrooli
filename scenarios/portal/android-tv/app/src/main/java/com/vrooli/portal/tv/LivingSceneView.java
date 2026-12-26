package com.vrooli.portal.tv;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffColorFilter;
import android.graphics.RadialGradient;
import android.graphics.RectF;
import android.graphics.Shader;
import android.os.SystemClock;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;

import java.time.LocalDate;
import java.time.LocalTime;
import java.util.Random;

/**
 * A locally drawn mountain valley. The expensive terrain, sky and forest are
 * cached into a bitmap and only rebuilt when the scene inputs or the minute
 * change; clouds, precipitation, water motion and wildlife are cheap dynamic
 * layers. No image decoding or network work happens on the launch path.
 */
final class LivingSceneView extends SurfaceView implements SurfaceHolder.Callback {
    private static final float W = 1920f;
    private static final float H = 1080f;
    private static final float HORIZON = H * 0.62f;
    private static final float LAKE_TOP = H * 0.79f;
    private static final float MAIN_BASE = H * 0.82f;
    private static final float MAIN_AMP = H * 0.52f;
    // Motion constants live in LivingSceneMotion so a verification test can
    // assert the per-frame budget without a device.
    private static final int FRAME_MS = LivingSceneMotion.FRAME_MS;
    private static final float CLOUD_DRIFT = LivingSceneMotion.CLOUD_DRIFT;
    private static final float WATER_DRIFT = LivingSceneMotion.WATER_DRIFT;
    private static final float FOG_DRIFT = LivingSceneMotion.FOG_DRIFT;

    private static final int[] FOREST_SPRING = {0xff3f6b4a, 0xff5a8659, 0xff7fa36a};
    private static final int[] FOREST_SUMMER = {0xff2f5c42, 0xff41734e, 0xff5b8a5f};
    private static final int[] FOREST_AUTUMN = {0xff6b4a36, 0xff9a5f3c, 0xffb97b45};
    private static final int[] FOREST_WINTER = {0xff2b4648, 0xff355354, 0xff466565};

    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.DITHER_FLAG);
    private final Path path = new Path();
    private final Path mainPath = new Path();
    private final Path foothillPath = new Path();
    private final Path lakePath = new Path();
    private final Path shorePath = new Path();
    private final Path bankPath = new Path();
    private final Path snowPath = new Path();
    private final Path moonPath = new Path();
    private final Path moonCut = new Path();
    private final RectF rect = new RectF();
    private final PorterDuffColorFilter[] tintFilters = new PorterDuffColorFilter[2];
    private final int[] tintColors = new int[2];

    private volatile String season = LivingSceneModel.WINTER;
    private volatile String condition = LivingSceneModel.CLEAR;
    private volatile boolean animationRequested;
    private volatile boolean reducedMotion;
    private volatile boolean surfaceReady;
    private volatile boolean viewVisible = true;
    private volatile boolean attached;
    private volatile boolean renderRequested = true;
    private volatile boolean firstFramePresented;
    private volatile Runnable firstFrameListener;
    private final Object renderLock = new Object();
    private Thread renderThread;
    private int surfaceWidth;
    private int surfaceHeight;
    private long perfWindowStart;
    private int perfWindowFrames;
    private long perfLockMs;
    private long perfStaticMs;
    private long perfDynamicMs;
    private long perfPostMs;
    private boolean daylightMismatchLogged;
    private boolean surfaceFailureLogged;
    private volatile long cachedMinute = Long.MIN_VALUE;
    private long staticMinute = Long.MIN_VALUE;
    private int staticWidth = -1, staticHeight = -1;
    private String staticSeason, staticCondition;
    private float sceneHour;
    private String paletteSeason, paletteCondition;
    private final LivingSceneModel.Palette palette = new LivingSceneModel.Palette();

    private Bitmap staticLayer;
    private Canvas staticCanvas;
    private float viewScale = 1f;
    private float viewDx, viewDy;

    private float[] ridgeX;
    private float[][] ridges;
    private Star[] stars;
    private Tree[] farTrees;
    private Tree[] nearTrees;
    private Blade[] blades;
    private Cloud[] clouds;
    private Flake[] flakes;
    private Drop[] drops;
    private Ring[] rings;
    private Bird[] birds;
    private Firefly[] fireflies;
    private float[] bolt;
    private Bitmap[] cloudSprites;

    private float celestialX = W * 0.5f;
    private float celestialY = HORIZON;
    private boolean celestialWarm;

    LivingSceneView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
        setFocusable(false);
        setClickable(false);
        setZOrderOnTop(false);
        getHolder().addCallback(this);
        buildGeometry();
    }

    void setScene(String nextSeason, String nextCondition) {
        String s = LivingSceneModel.season(nextSeason);
        String c = LivingSceneModel.condition(nextCondition);
        if (s.equals(season) && c.equals(condition)) return;
        season = s;
        condition = c;
        requestRender();
    }

    /** Request a clock-driven redraw even when animation frames are paused. */
    void refreshTimeOfDay() {
        cachedMinute = Long.MIN_VALUE;
        requestRender();
    }

    boolean hasPresentedFrame() { return firstFramePresented; }

    void setOnFirstFrameListener(Runnable listener) {
        firstFrameListener = listener;
        if (firstFramePresented && listener != null) post(listener);
    }

    void setAnimationEnabled(boolean enabled) {
        animationRequested = enabled;
        reducedMotion = animationsDisabled();
        requestRender();
    }

    private boolean animating() { return animationRequested && !reducedMotion; }

    private boolean renderable() { return surfaceReady && viewVisible && attached; }

    private void requestRender() {
        renderRequested = true;
        synchronized (renderLock) { renderLock.notifyAll(); }
    }

    private void startRenderer() {
        synchronized (renderLock) {
            if (renderThread != null && renderThread.isAlive()) {
                renderRequested = true;
                renderLock.notifyAll();
                return;
            }
            renderRequested = true;
            renderThread = new Thread(this::renderLoop, "PortalLivingScene");
            renderThread.setPriority(Thread.NORM_PRIORITY - 1);
            renderThread.start();
        }
    }

    private void stopRenderer() {
        Thread thread;
        synchronized (renderLock) {
            thread = renderThread;
            renderThread = null;
            renderRequested = true;
            renderLock.notifyAll();
        }
        if (thread != null && thread != Thread.currentThread()) {
            try { thread.join(1000L); }
            catch (InterruptedException interrupted) { Thread.currentThread().interrupt(); }
        }
    }

    private void renderLoop() {
        // Java's low Thread.NORM_PRIORITY mapping becomes a background Linux
        // nice value on Android TV, starving a small renderer behind launcher
        // UI work. Render above background priority so its 30 Hz pacing is
        // actually schedulable; it only owns this one full-screen layer.
        android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_DISPLAY);
        while (true) {
            synchronized (renderLock) {
                while (renderThread == Thread.currentThread() && !renderRequested
                        && !(animating() && renderable())) {
                    try { renderLock.wait(); }
                    catch (InterruptedException interrupted) { Thread.currentThread().interrupt(); return; }
                }
                if (renderThread != Thread.currentThread()) return;
                renderRequested = false;
            }
            if (!renderable()) continue;
            long frameStart = SystemClock.uptimeMillis();
            renderSurfaceFrame();
            if (animating() && renderable()) {
                long delay = FRAME_MS - (SystemClock.uptimeMillis() - frameStart);
                if (delay > 0L) {
                    try { Thread.sleep(delay); }
                    catch (InterruptedException interrupted) { Thread.currentThread().interrupt(); return; }
                }
            }
        }
    }

    private void renderSurfaceFrame() {
        if (surfaceWidth <= 0 || surfaceHeight <= 0) return;
        SurfaceHolder holder = getHolder();
        Canvas canvas = null;
        boolean posted = false;
        boolean rendered = false;
        long frameStarted = SystemClock.uptimeMillis();
        long lockFinished = frameStarted;
        long staticFinished = frameStarted;
        long dynamicFinished = frameStarted;
        long postFinished = frameStarted;
        try {
            canvas = holder.lockHardwareCanvas();
            lockFinished = SystemClock.uptimeMillis();
            if (canvas == null) return;
            int width = surfaceWidth, height = surfaceHeight;
            if (width <= 0 || height <= 0) return;
            updateTransform(width, height);
            long now = SystemClock.uptimeMillis();
            updatePalette();
            ensureStatic(width, height);
            canvas.drawBitmap(staticLayer, 0f, 0f, null);
            staticFinished = SystemClock.uptimeMillis();
            if (animating()) {
                int save = canvas.save();
                canvas.translate(viewDx, viewDy);
                canvas.scale(viewScale, viewScale);
                drawDynamic(canvas, palette, now);
                canvas.restoreToCount(save);
            }
            rendered = true;
            dynamicFinished = SystemClock.uptimeMillis();
        } catch (RuntimeException failure) {
            if (!surfaceFailureLogged) {
                surfaceFailureLogged = true;
                android.util.Log.w("PortalLivingScene", "Surface frame failed", failure);
            }
        } finally {
            if (canvas != null) {
                try { holder.unlockCanvasAndPost(canvas); posted = true; }
                catch (RuntimeException failure) {
                    android.util.Log.w("PortalLivingScene", "Surface post failed", failure);
                }
                postFinished = SystemClock.uptimeMillis();
            }
        }
        if (posted && rendered) recordRenderTiming(lockFinished - frameStarted, staticFinished - lockFinished,
                dynamicFinished - staticFinished, postFinished - dynamicFinished);
        if (posted && rendered && !firstFramePresented) {
            firstFramePresented = true;
            Runnable listener = firstFrameListener;
            if (listener != null) post(listener);
        }
    }

    private void recordRenderTiming(long lockMs, long staticMs, long dynamicMs, long postMs) {
        long now = SystemClock.uptimeMillis();
        if (perfWindowStart == 0L) perfWindowStart = now;
        perfWindowFrames++;
        perfLockMs += Math.max(0L, lockMs);
        perfStaticMs += Math.max(0L, staticMs);
        perfDynamicMs += Math.max(0L, dynamicMs);
        perfPostMs += Math.max(0L, postMs);
        if (now - perfWindowStart < 5000L) return;
        int count = Math.max(1, perfWindowFrames);
        android.util.Log.i("PortalLivingScenePerf", "frames=" + perfWindowFrames
                + " avgMs(lock/static/dynamic/post)=" + perfLockMs / count + "/"
                + perfStaticMs / count + "/" + perfDynamicMs / count + "/" + perfPostMs / count);
        perfWindowStart = now;
        perfWindowFrames = 0;
        perfLockMs = perfStaticMs = perfDynamicMs = perfPostMs = 0L;
    }

    private boolean animationsDisabled() {
        try {
            return android.provider.Settings.Global.getFloat(getContext().getContentResolver(),
                    android.provider.Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f;
        } catch (RuntimeException ignored) {
            return false;
        }
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        attached = true;
        if (surfaceReady) startRenderer();
    }

    @Override protected void onDetachedFromWindow() {
        attached = false;
        stopRenderer();
        super.onDetachedFromWindow();
    }

    @Override protected void onVisibilityChanged(View changedView, int visibility) {
        super.onVisibilityChanged(changedView, visibility);
        viewVisible = visibility == VISIBLE;
        if (viewVisible && surfaceReady && attached) startRenderer();
        else requestRender();
    }

    @Override public void surfaceCreated(SurfaceHolder holder) {
        surfaceReady = true;
        if (attached && viewVisible) startRenderer();
    }

    @Override public void surfaceChanged(SurfaceHolder holder, int format, int width, int height) {
        surfaceWidth = width;
        surfaceHeight = height;
        requestRender();
    }

    @Override public void surfaceDestroyed(SurfaceHolder holder) {
        surfaceReady = false;
        firstFramePresented = false;
        stopRenderer();
        Runnable listener = firstFrameListener;
        if (listener != null) listener.run();
    }

    private void updateTransform(int w, int h) {
        if (w <= 0 || h <= 0) return;
        viewScale = Math.max(w / W, h / H);
        viewDx = (w - W * viewScale) * 0.5f;
        viewDy = (h - H * viewScale) * 0.5f;
    }

    // ---------------------------------------------------------------- static

    private void updatePalette() {
        long minute = System.currentTimeMillis() / 60_000L;
        if (minute == cachedMinute && season.equals(paletteSeason)
                && condition.equals(paletteCondition)) return;
        LocalTime time = LocalTime.now();
        sceneHour = time.toSecondOfDay() / 3600f;
        LivingSceneModel.palette(sceneHour, season, condition, palette);
        cachedMinute = minute;
        paletteSeason = season;
        paletteCondition = condition;
    }

    private void ensureStatic(int width, int height) {
        if (staticLayer != null && staticMinute == cachedMinute && staticWidth == width
                && staticHeight == height && season.equals(staticSeason)
                && condition.equals(staticCondition)) return;
        if (staticLayer == null || staticLayer.getWidth() != width || staticLayer.getHeight() != height) {
            if (staticLayer != null) staticLayer.recycle();
            staticLayer = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
            staticCanvas = new Canvas(staticLayer);
        }
        staticCanvas.drawColor(Color.BLACK);
        resetPaintForStaticLayer();
        int save = staticCanvas.save();
        staticCanvas.translate(viewDx, viewDy);
        staticCanvas.scale(viewScale, viewScale);
        LivingSceneModel.Palette p = palette;
        if (!daylightMismatchLogged && sceneHour >= 8f && sceneHour < 17f && p.light < 0.35f) {
            daylightMismatchLogged = true;
            android.util.Log.w("PortalLivingScene", "Low scene light during local daytime: hour=" + sceneHour
                    + " season=" + season + " condition=" + condition + " light=" + p.light
                    + " skyTop=#" + Integer.toHexString(p.skyTop & 0x00ffffff));
        }
        drawSky(staticCanvas, p);
        drawStars(staticCanvas, p);
        drawCelestial(staticCanvas, p, sceneHour);
        drawFarRange(staticCanvas, 0, p);
        drawFarRange(staticCanvas, 1, p);
        drawMainRange(staticCanvas, p);
        drawFoothills(staticCanvas, p);
        drawFarShoreTrees(staticCanvas, p);
        drawLake(staticCanvas, p);
        drawNearForest(staticCanvas, p);
        drawBank(staticCanvas, p);
        drawAtmosphere(staticCanvas, p);
        drawScrim(staticCanvas, p);
        staticCanvas.restoreToCount(save);
        staticMinute = cachedMinute;
        staticWidth = width;
        staticHeight = height;
        staticSeason = season;
        staticCondition = condition;
    }

    private void resetPaintForStaticLayer() {
        // Dynamic water/weather passes leave translucent alpha and filters on
        // the shared Paint. A minute-triggered cache rebuild must start opaque.
        paint.setAlpha(255);
        paint.setColorFilter(null);
        paint.setShader(null);
        paint.setStyle(Paint.Style.FILL);
        paint.setStrokeWidth(1f);
        paint.setStrokeCap(Paint.Cap.BUTT);
        paint.setStrokeJoin(Paint.Join.MITER);
        paint.setFilterBitmap(false);
    }

    private void drawSky(Canvas c, LivingSceneModel.Palette p) {
        paint.setShader(new LinearGradient(0f, 0f, 0f, H * 0.74f,
                new int[]{p.skyTop, p.skyMid, p.skyHorizon},
                new float[]{0f, 0.56f, 1f}, Shader.TileMode.CLAMP));
        paint.setStyle(Paint.Style.FILL);
        c.drawRect(0f, 0f, W, H, paint);
        paint.setShader(null);
    }

    private void drawStars(Canvas c, LivingSceneModel.Palette p) {
        if (p.stars < 0.03f) return;
        for (Star star : stars) {
            int alpha = (int) (star.alpha * p.stars);
            if (alpha < 4) continue;
            paint.setShader(null);
            paint.setStyle(Paint.Style.FILL);
            paint.setColor(LivingSceneModel.withAlpha(0xfff4f7ff, alpha));
            c.drawCircle(star.x, star.y, star.radius, paint);
            if (star.bright) {
                paint.setStyle(Paint.Style.STROKE);
                paint.setStrokeWidth(1.1f);
                paint.setColor(LivingSceneModel.withAlpha(0xffdce8ff, (int) (alpha * 0.55f)));
                c.drawLine(star.x - star.radius * 4f, star.y, star.x + star.radius * 4f, star.y, paint);
                c.drawLine(star.x, star.y - star.radius * 4f, star.x, star.y + star.radius * 4f, paint);
            }
        }
        paint.setStyle(Paint.Style.FILL);
    }

    private void drawCelestial(Canvas c, LivingSceneModel.Palette p, float hour) {
        float sunProgress = LivingSceneModel.sunProgress(hour, season);
        float moonProgress = LivingSceneModel.moonProgress(hour, season);
        if (sunProgress >= 0f) {
            float altitude = (float) Math.sin(Math.PI * sunProgress);
            float x = W * 0.06f + W * 0.88f * sunProgress;
            float y = HORIZON - altitude * (HORIZON - H * 0.095f);
            celestialX = x;
            celestialY = y;
            celestialWarm = true;
            drawSun(c, p, x, y, altitude);
        } else if (moonProgress >= 0f) {
            float altitude = (float) Math.sin(Math.PI * moonProgress);
            float x = W * 0.08f + W * 0.84f * moonProgress;
            float y = HORIZON - altitude * (HORIZON - H * 0.12f);
            celestialX = x;
            celestialY = y;
            celestialWarm = false;
            drawMoon(c, p, x, y, altitude);
        }
    }

    private void drawSun(Canvas c, LivingSceneModel.Palette p, float x, float y, float altitude) {
        float glowRadius = 190f + (1f - altitude) * 140f;
        paint.setShader(new RadialGradient(x, y, glowRadius,
                new int[]{LivingSceneModel.withAlpha(p.sunGlow, 80),
                        LivingSceneModel.withAlpha(p.sunGlow, 26),
                        0x00ffffff},
                new float[]{0f, 0.42f, 1f}, Shader.TileMode.CLAMP));
        paint.setStyle(Paint.Style.FILL);
        c.drawCircle(x, y, glowRadius, paint);
        paint.setShader(null);
        float core = 34f + (1f - altitude) * 12f;
        paint.setShader(new RadialGradient(x, y, core,
                new int[]{0xffffffff, p.sunCore, LivingSceneModel.withAlpha(p.sunGlow, 210)},
                new float[]{0f, 0.55f, 1f}, Shader.TileMode.CLAMP));
        c.drawCircle(x, y, core, paint);
        paint.setShader(null);
        if (altitude < 0.16f) {
            paint.setShader(new LinearGradient(0f, y - 40f, 0f, y + 170f,
                    new int[]{LivingSceneModel.withAlpha(p.sunGlow, 0),
                            LivingSceneModel.withAlpha(p.sunGlow, 42),
                            LivingSceneModel.withAlpha(p.sunGlow, 0)},
                    new float[]{0f, 0.45f, 1f}, Shader.TileMode.CLAMP));
            c.drawRect(0f, y - 40f, W, y + 170f, paint);
            paint.setShader(null);
        }
    }

    private void drawMoon(Canvas c, LivingSceneModel.Palette p, float x, float y, float altitude) {
        float radius = 31f;
        float glowRadius = 150f + (1f - altitude) * 60f;
        paint.setShader(new RadialGradient(x, y, glowRadius,
                new int[]{LivingSceneModel.withAlpha(0xffcfe0f5, 54),
                        LivingSceneModel.withAlpha(0xffaac4e4, 18),
                        0x00ffffff},
                new float[]{0f, 0.5f, 1f}, Shader.TileMode.CLAMP));
        paint.setStyle(Paint.Style.FILL);
        c.drawCircle(x, y, glowRadius, paint);
        paint.setShader(null);

        float phase = (LocalDate.now().getDayOfMonth() - 1f) / 29f;
        float illumination = (1f - (float) Math.cos(Math.PI * 2f * phase)) * 0.5f;
        float offset = illumination * radius * 2.35f;
        float direction = phase < 0.5f ? 1f : -1f;
        moonPath.reset();
        moonPath.addCircle(x, y, radius, Path.Direction.CW);
        moonCut.reset();
        moonCut.addCircle(x + direction * offset, y - radius * 0.08f, radius * 1.02f, Path.Direction.CW);
        moonPath.op(moonCut, Path.Op.DIFFERENCE);
        if (!moonPath.isEmpty()) {
            paint.setShader(new RadialGradient(x - radius * 0.25f, y - radius * 0.28f, radius * 1.35f,
                    new int[]{0xfffdfbf0, 0xffe8eef2, 0xffc6d3df},
                    new float[]{0f, 0.62f, 1f}, Shader.TileMode.CLAMP));
            c.drawPath(moonPath, paint);
            paint.setShader(null);
            int save = c.save();
            c.clipPath(moonPath);
            paint.setColor(0x1f6f8498);
            c.drawCircle(x - radius * 0.32f, y - radius * 0.10f, radius * 0.20f, paint);
            c.drawCircle(x + radius * 0.18f, y + radius * 0.26f, radius * 0.15f, paint);
            c.drawCircle(x + radius * 0.34f, y - radius * 0.22f, radius * 0.11f, paint);
            c.restoreToCount(save);
        }
    }

    private void drawFarRange(Canvas c, int index, LivingSceneModel.Palette p) {
        float[] ys = ridges[index];
        int base = index == 0 ? 0xff2b3f50 : 0xff314744;
        int day = LivingSceneModel.mix(base, seasonRock(season), 0.24f);
        int rock = LivingSceneModel.mix(0xff14202e, day, p.light);
        rock = LivingSceneModel.mix(rock, p.haze, index == 0 ? 0.34f : 0.22f);
        int ridge = LivingSceneModel.mix(rock, 0xffe6f0f4, 0.18f + p.golden * 0.12f);
        int foot = LivingSceneModel.mix(rock, 0xff060f19, 0.38f);
        paint.setAlpha(255);
        paint.setColorFilter(null);
        paint.setShader(new LinearGradient(0f, H * 0.38f, 0f, H * 0.80f,
                new int[]{ridge, rock, foot}, new float[]{0f, 0.48f, 1f}, Shader.TileMode.CLAMP));
        buildRangePath(path, ys, H + 10f);
        c.drawPath(path, paint);
        paint.setShader(null);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(1.4f);
        paint.setColor(LivingSceneModel.withAlpha(LivingSceneModel.mix(ridge, 0xffffffff, 0.3f), 30));
        strokeRidge(c, ys);
        paint.setStyle(Paint.Style.FILL);
    }

    private void drawMainRange(Canvas c, LivingSceneModel.Palette p) {
        float[] ys = ridges[2];
        int rockDay = LivingSceneModel.mix(seasonRock(season), 0xff1f2d2d, 0.40f);
        int rock = LivingSceneModel.mix(0xff0d1824, rockDay, p.light);
        rock = LivingSceneModel.mix(rock, 0xffe0a878, p.golden * 0.12f);
        int lit = LivingSceneModel.mix(rock, 0xffe8dcc8, 0.30f + p.golden * 0.18f);
        int shadow = LivingSceneModel.mix(rock, 0xff02070e, 0.50f);
        paint.setAlpha(255);
        paint.setColorFilter(null);
        paint.setShader(new LinearGradient(0f, H * 0.20f, 0f, MAIN_BASE,
                new int[]{lit, rock, shadow}, new float[]{0f, 0.38f, 1f}, Shader.TileMode.CLAMP));
        buildRangePath(mainPath, ys, H + 20f);
        c.drawPath(mainPath, paint);
        paint.setShader(null);

        int save = c.save();
        c.clipPath(mainPath);
        float lightX = celestialX;
        int sunlit = LivingSceneModel.withAlpha(LivingSceneModel.mix(p.sunGlow, 0xffffffff, 0.30f),
                (int) (16f + p.light * 26f));
        int dark = LivingSceneModel.withAlpha(0xff020a13, (int) (46f + (1f - p.light) * 38f));
        int[] colors = lightX < W * 0.5f
                ? new int[]{sunlit, 0x00000000, dark}
                : new int[]{dark, 0x00000000, sunlit};
        paint.setShader(new LinearGradient(0f, 0f, W, 0f, colors,
                new float[]{0f, 0.50f, 1f}, Shader.TileMode.CLAMP));
        c.drawRect(0f, 0f, W, H, paint);
        paint.setShader(null);

        // Soft horizontal rock bands add texture without vertical artefacts.
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (int i = 0; i < 6; i++) {
            float baseY = H * (0.44f + i * 0.055f);
            path.reset();
            path.moveTo(-20f, baseY);
            for (float x = 0f; x <= W + 20f; x += 80f) {
                path.lineTo(x, baseY + (float) Math.sin(x * 0.009f + i * 1.7f) * 10f);
            }
            paint.setStrokeWidth(5f + (i % 2) * 3f);
            paint.setColor(LivingSceneModel.withAlpha(0xff020a12, 7 + (i % 3) * 3));
            c.drawPath(path, paint);
        }
        c.restoreToCount(save);

        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(2.4f);
        paint.setColor(LivingSceneModel.withAlpha(LivingSceneModel.mix(lit, 0xffffffff, 0.25f), 72));
        strokeRidge(c, ys);
        paint.setStyle(Paint.Style.FILL);

        if (p.snowDepth > 0.01f) {
            float snowline = MAIN_BASE - MAIN_AMP * p.snowDepth;
            buildSnowPath(ys, snowline);
            int snowTop = LivingSceneModel.mix(0xff738aa2, 0xfff7f8f3, p.light);
            int snowBottom = LivingSceneModel.mix(0xff4c637b, 0xffc2d3df, p.light);
            snowTop = LivingSceneModel.mix(snowTop, 0xffffd9b0, p.golden * 0.35f);
            snowBottom = LivingSceneModel.mix(snowBottom, 0xffcf9f86, p.golden * 0.22f);
            paint.setShader(new LinearGradient(0f, snowline - 240f, 0f, snowline + 10f,
                    new int[]{snowTop, snowBottom}, new float[]{0f, 1f}, Shader.TileMode.CLAMP));
            // Snow is terrain, not atmospheric haze: keep the base fill fully opaque.
            paint.setAlpha(255);
            paint.setColorFilter(null);
            c.drawPath(snowPath, paint);
            paint.setShader(null);
            save = c.save();
            c.clipPath(snowPath);
            int snowShade = LivingSceneModel.withAlpha(0xff38506a, (int) (20f + (1f - p.light) * 40f));
            int[] shade = lightX < W * 0.5f
                    ? new int[]{0x00000000, snowShade}
                    : new int[]{snowShade, 0x00000000};
            paint.setShader(new LinearGradient(0f, 0f, W, 0f, shade,
                    new float[]{0f, 1f}, Shader.TileMode.CLAMP));
            c.drawRect(0f, 0f, W, H, paint);
            paint.setShader(null);
            c.restoreToCount(save);
        }
    }

    private void drawFoothills(Canvas c, LivingSceneModel.Palette p) {
        float[] ys = ridges[3];
        int forest = forestTone(season, 0);
        int day = LivingSceneModel.mix(forest, 0xff162a2a, 0.18f);
        int color = LivingSceneModel.mix(0xff0a1618, day, p.light);
        color = LivingSceneModel.mix(color, 0xffe0a878, p.golden * 0.10f);
        paint.setAlpha(255);
        paint.setColorFilter(null);
        paint.setShader(new LinearGradient(0f, H * 0.76f, 0f, H,
                new int[]{LivingSceneModel.mix(color, 0xffd8e4dc, 0.10f), color,
                        LivingSceneModel.mix(color, 0xff030b0b, 0.4f)},
                new float[]{0f, 0.45f, 1f}, Shader.TileMode.CLAMP));
        buildRangePath(foothillPath, ys, H + 20f);
        c.drawPath(foothillPath, paint);
        paint.setShader(null);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(2.4f);
        paint.setColor(LivingSceneModel.withAlpha(LivingSceneModel.mix(color, 0xffd9e8d8, 0.35f), 42));
        strokeRidge(c, ys);
        paint.setStyle(Paint.Style.FILL);
        if (p.snowDepth > 0.3f) {
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(4f);
            paint.setColor(LivingSceneModel.withAlpha(0xffe8f0ef, 48));
            strokeRidge(c, ys);
            paint.setStyle(Paint.Style.FILL);
        }
    }

    private void drawFarShoreTrees(Canvas c, LivingSceneModel.Palette p) {
        for (Tree tree : farTrees) {
            int tone = forestTone(season, tree.tone);
            int color = LivingSceneModel.mix(0xff081312, tone, p.light * 0.82f);
            color = LivingSceneModel.mix(color, p.haze, 0.26f);
            color = LivingSceneModel.mix(color, 0xffe0a878, p.golden * 0.08f);
            if (tree.deciduous) drawDeciduous(c, tree, color, p);
            else drawConifer(c, tree, color, p, 0.7f);
        }
    }

    private void drawNearForest(Canvas c, LivingSceneModel.Palette p) {
        for (Tree tree : nearTrees) {
            int tone = forestTone(season, tree.tone);
            int color = LivingSceneModel.mix(0xff050c0b, tone, p.light * 0.58f);
            color = LivingSceneModel.mix(color, 0xffe0a878, p.golden * 0.07f);
            if (tree.deciduous) drawDeciduous(c, tree, color, p);
            else drawConifer(c, tree, color, p, 1f);
        }
    }

    private void drawConifer(Canvas c, Tree tree, int color, LivingSceneModel.Palette p, float depth) {
        float x = tree.x;
        float base = tree.base;
        float h = tree.height;
        float w = tree.width;
        int tiers = 5;
        path.reset();
        path.moveTo(x + tree.lean, base - h);
        for (int i = 1; i <= tiers; i++) {
            float t = i / (float) tiers;
            float y = base - h * (1f - t * 0.84f);
            float half = w * t * 0.5f;
            float droop = h * 0.045f * (0.6f + t * 0.7f);
            path.lineTo(x - half, y + droop);
            path.lineTo(x - half * 0.42f, y + droop * 0.25f);
        }
        path.lineTo(x - w * 0.075f, base);
        path.lineTo(x + w * 0.075f, base);
        for (int i = tiers; i >= 1; i--) {
            float t = i / (float) tiers;
            float y = base - h * (1f - t * 0.84f);
            float half = w * t * 0.5f;
            float droop = h * 0.045f * (0.6f + t * 0.7f);
            path.lineTo(x + half * 0.42f, y + droop * 0.25f);
            path.lineTo(x + half, y + droop);
        }
        path.close();
        paint.setShader(null);
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(color);
        c.drawPath(path, paint);

        int light = LivingSceneModel.mix(color, 0xffe8f0d8, 0.18f + p.golden * 0.12f);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(1.4f * depth);
        paint.setColor(LivingSceneModel.withAlpha(light, 34));
        c.drawPath(path, paint);
        paint.setStyle(Paint.Style.FILL);

        if (p.snowDepth > 0.3f && tree.dust) {
            paint.setColor(LivingSceneModel.withAlpha(0xffe9f1ee, 44 + (int) (p.light * 34)));
            for (int i = 2; i <= tiers; i += 2) {
                float t = i / (float) tiers;
                float y = base - h * (1f - t * 0.84f);
                float half = w * t * 0.5f;
                c.drawRect(x - half * 0.82f, y - 2.2f, x - half * 0.30f, y + 1.2f, paint);
                c.drawRect(x + half * 0.30f, y - 2.2f, x + half * 0.82f, y + 1.2f, paint);
            }
        }
    }

    private void drawDeciduous(Canvas c, Tree tree, int color, LivingSceneModel.Palette p) {
        float x = tree.x;
        float base = tree.base;
        float h = tree.height;
        paint.setShader(null);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(Math.max(2f, tree.width * 0.055f));
        paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setColor(LivingSceneModel.mix(color, 0xff060d0c, 0.35f));
        c.drawLine(x, base, x + tree.lean, base - h * 0.62f, paint);
        c.drawLine(x + tree.lean * 0.4f, base - h * 0.35f, x - tree.width * 0.30f, base - h * 0.58f, paint);
        c.drawLine(x + tree.lean * 0.6f, base - h * 0.42f, x + tree.width * 0.32f, base - h * 0.66f, paint);

        int canopy = season == LivingSceneModel.SPRING ? 0xffd8b7c4
                : season == LivingSceneModel.AUTUMN ? 0xffc98a55 : color;
        canopy = LivingSceneModel.mix(0xff111b18, canopy, p.light);
        canopy = LivingSceneModel.mix(canopy, 0xffe0a878, p.golden * 0.12f);
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(canopy);
        float cx = x + tree.lean;
        float cy = base - h * 0.70f;
        float r = tree.width * 0.30f;
        c.drawCircle(cx - r * 0.55f, cy + r * 0.10f, r * 0.72f, paint);
        c.drawCircle(cx + r * 0.50f, cy + r * 0.06f, r * 0.66f, paint);
        c.drawCircle(cx, cy - r * 0.28f, r * 0.78f, paint);
        if (season == LivingSceneModel.WINTER) {
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(1.5f);
            paint.setColor(LivingSceneModel.withAlpha(0xffe8f0ef, 40));
            c.drawCircle(cx, cy, r * 0.8f, paint);
            paint.setStyle(Paint.Style.FILL);
        }
    }

    private void drawLake(Canvas c, LivingSceneModel.Palette p) {
        int waterTop = LivingSceneModel.mix(p.waterTop, seasonWater(season), 0.34f);
        int waterBottom = LivingSceneModel.mix(p.waterBottom, seasonWater(season), 0.20f);
        paint.setShader(new LinearGradient(0f, LAKE_TOP, 0f, H,
                new int[]{LivingSceneModel.mix(waterTop, 0xffd9e6e8, 0.10f), waterTop, waterBottom},
                new float[]{0f, 0.28f, 1f}, Shader.TileMode.CLAMP));
        paint.setStyle(Paint.Style.FILL);
        c.drawPath(lakePath, paint);
        paint.setShader(null);

        int save = c.save();
        c.clipPath(lakePath);
        c.translate(0f, LAKE_TOP);
        c.scale(1f, -0.34f);
        c.translate(0f, -LAKE_TOP);
        int reflection = LivingSceneModel.mix(waterBottom, seasonRock(season), 0.58f);
        paint.setColor(LivingSceneModel.withAlpha(reflection, 78));
        c.drawPath(mainPath, paint);
        paint.setColor(LivingSceneModel.withAlpha(LivingSceneModel.mix(waterBottom, forestTone(season, 0), 0.55f), 62));
        c.drawPath(foothillPath, paint);
        c.restoreToCount(save);

        save = c.save();
        c.clipPath(lakePath);
        paint.setShader(new LinearGradient(0f, LAKE_TOP, 0f, H,
                new int[]{LivingSceneModel.withAlpha(waterTop, 18), LivingSceneModel.withAlpha(waterBottom, 78)},
                new float[]{0f, 1f}, Shader.TileMode.CLAMP));
        c.drawRect(0f, LAKE_TOP, W, H, paint);
        paint.setShader(null);

        int ripple = LivingSceneModel.mix(waterTop, 0xffe8f4f2, 0.32f);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (int i = 0; i < 26; i++) {
            float y = LAKE_TOP + 8f + i * 9.2f;
            float x = (i * 317f + 80f) % W;
            float length = 34f + (i % 7) * 22f;
            paint.setStrokeWidth(1f + (i % 3) * 0.55f);
            paint.setColor(LivingSceneModel.withAlpha(ripple, 22 + (i % 5) * 7));
            c.drawLine(x, y, x + length, y, paint);
        }
        if (celestialY < HORIZON + 30f) {
            int glitter = LivingSceneModel.mix(p.sunGlow, 0xffffffff, 0.34f);
            for (int i = 0; i < 20; i++) {
                float y = LAKE_TOP + 14f + i * 10.5f;
                float width = 16f + (i % 5) * 13f;
                float offset = (float) Math.sin(i * 1.7f) * 38f;
                paint.setStrokeWidth(1.2f + (i % 4) * 0.5f);
                paint.setColor(LivingSceneModel.withAlpha(glitter, 26 + (i % 4) * 12));
                c.drawLine(celestialX + offset - width * 0.5f, y, celestialX + offset + width * 0.5f, y, paint);
            }
        }
        if (season == LivingSceneModel.WINTER) {
            paint.setStyle(Paint.Style.FILL);
            paint.setColor(LivingSceneModel.withAlpha(0xffdce8ea, 40));
            c.drawOval(-40f, LAKE_TOP + 8f, W * 0.16f, LAKE_TOP + 40f, paint);
            c.drawOval(W * 0.86f, LAKE_TOP + 4f, W + 40f, LAKE_TOP + 34f, paint);
        }
        c.restoreToCount(save);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(3f);
        paint.setColor(LivingSceneModel.withAlpha(0xff0a1717, 120));
        c.drawPath(shorePath, paint);
        int shoreSave = c.save();
        c.translate(0f, 3.5f);
        paint.setStrokeWidth(1.5f);
        paint.setColor(LivingSceneModel.withAlpha(LivingSceneModel.mix(waterTop, 0xffffffff, 0.45f), 64));
        c.drawPath(shorePath, paint);
        c.restoreToCount(shoreSave);
        paint.setStyle(Paint.Style.FILL);
    }

    private void drawBank(Canvas c, LivingSceneModel.Palette p) {
        int meadow = seasonMeadow(season);
        int color = LivingSceneModel.mix(0xff06100d, meadow, p.light);
        color = LivingSceneModel.mix(color, 0xffe0a878, p.golden * 0.10f);
        paint.setShader(new LinearGradient(0f, H * 0.93f, 0f, H,
                new int[]{LivingSceneModel.mix(color, 0xffd8e4d8, 0.12f), color,
                        LivingSceneModel.mix(color, 0xff020807, 0.45f)},
                new float[]{0f, 0.35f, 1f}, Shader.TileMode.CLAMP));
        c.drawPath(bankPath, paint);
        paint.setShader(null);

        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (Blade blade : blades) {
            int tone = LivingSceneModel.mix(0xff07120e, forestTone(season, blade.tone), p.light);
            tone = LivingSceneModel.mix(tone, 0xffe0a878, p.golden * 0.12f);
            paint.setStrokeWidth(blade.width);
            paint.setColor(LivingSceneModel.withAlpha(tone, blade.alpha));
            float tipX = blade.x + blade.lean;
            float tipY = blade.base - blade.height;
            path.reset();
            path.moveTo(blade.x, blade.base);
            path.quadTo(blade.x + blade.lean * 0.35f, blade.base - blade.height * 0.55f, tipX, tipY);
            c.drawPath(path, paint);
        }
        paint.setStyle(Paint.Style.FILL);

        for (int i = 0; i < 5; i++) {
            float rx = i < 2 ? W * (0.04f + i * 0.05f) : W * (0.84f + (i - 2) * 0.05f);
            float ry = H * (0.965f + (i % 2) * 0.018f);
            float rw = 22f + (i % 3) * 15f;
            paint.setColor(LivingSceneModel.withAlpha(0xff1a2728, 170));
            c.drawOval(rx - rw, ry - rw * 0.32f, rx + rw, ry + rw * 0.32f, paint);
            paint.setColor(LivingSceneModel.withAlpha(0xff6d7d78, 40));
            c.drawOval(rx - rw * 0.62f, ry - rw * 0.26f, rx + rw * 0.16f, ry - rw * 0.02f, paint);
        }
    }

    private void drawAtmosphere(Canvas c, LivingSceneModel.Palette p) {
        for (int i = 0; i < 2; i++) {
            float y = H * (0.665f + i * 0.075f);
            paint.setShader(new LinearGradient(0f, y - 34f, 0f, y + 54f,
                    new int[]{LivingSceneModel.withAlpha(p.haze, 0),
                            LivingSceneModel.withAlpha(p.haze, 12 + i * 6),
                            LivingSceneModel.withAlpha(p.haze, 0)},
                    new float[]{0f, 0.5f, 1f}, Shader.TileMode.CLAMP));
            c.drawRect(0f, y - 34f, W, y + 54f, paint);
            paint.setShader(null);
        }
        if (p.golden > 0.02f) {
            paint.setShader(new RadialGradient(celestialX, HORIZON, W * 0.58f,
                    new int[]{LivingSceneModel.withAlpha(p.sunGlow, (int) (14f * p.golden)),
                            LivingSceneModel.withAlpha(p.sunGlow, 0)},
                    new float[]{0f, 1f}, Shader.TileMode.CLAMP));
            c.drawRect(0f, 0f, W, H * 0.80f, paint);
            paint.setShader(null);
        }
        if (LivingSceneModel.foggy(condition)) {
            paint.setShader(new LinearGradient(0f, H * 0.64f, 0f, H * 0.9f,
                    new int[]{LivingSceneModel.withAlpha(p.haze, 0),
                            LivingSceneModel.withAlpha(p.haze, 46),
                            LivingSceneModel.withAlpha(p.haze, 0)},
                    new float[]{0f, 0.45f, 1f}, Shader.TileMode.CLAMP));
            c.drawRect(0f, H * 0.64f, W, H * 0.9f, paint);
            paint.setShader(null);
        }
    }

    private void drawScrim(Canvas c, LivingSceneModel.Palette p) {
        int top = LivingSceneModel.scrimAlpha(p.light, 0x6a, 0x18);
        int lowerMiddle = LivingSceneModel.scrimAlpha(p.light, 0x5c, 0x12);
        int lowerBottom = LivingSceneModel.scrimAlpha(p.light, 0xc4, 0x35);
        int vignette = LivingSceneModel.scrimAlpha(p.light, 0x5c, 0x16);
        paint.setShader(new LinearGradient(0f, 0f, 0f, H * 0.20f,
                new int[]{LivingSceneModel.withAlpha(0xff040a12, top), 0x00040a12},
                new float[]{0f, 1f}, Shader.TileMode.CLAMP));
        c.drawRect(0f, 0f, W, H * 0.20f, paint);
        paint.setShader(null);
        paint.setShader(new LinearGradient(0f, H * 0.55f, 0f, H,
                new int[]{0x0006101a,
                        LivingSceneModel.withAlpha(0xff06101a, lowerMiddle),
                        LivingSceneModel.withAlpha(0xff06101a, lowerBottom)},
                new float[]{0f, 0.58f, 1f}, Shader.TileMode.CLAMP));
        c.drawRect(0f, H * 0.55f, W, H, paint);
        paint.setShader(null);
        paint.setShader(new RadialGradient(W * 0.5f, H * 0.42f, W * 0.78f,
                new int[]{0x00000000, 0x00000000,
                        LivingSceneModel.withAlpha(0xff030a14, vignette)},
                new float[]{0f, 0.58f, 1f}, Shader.TileMode.CLAMP));
        c.drawRect(0f, 0f, W, H, paint);
        paint.setShader(null);
    }

    // --------------------------------------------------------------- dynamic

    private void drawDynamic(Canvas c, LivingSceneModel.Palette p, long now) {
        float sec = now / 1000f;
        drawClouds(c, p, sec);
        drawBirds(c, p, sec);
        drawFog(c, p, sec);
        drawWaterMotion(c, p, sec);
        drawPrecipitation(c, p, sec, now);
        drawLightning(c, p, now);
        drawFireflies(c, p, sec);
    }

    private void drawClouds(Canvas c, LivingSceneModel.Palette p, float sec) {
        if (cloudSprites == null) buildCloudSprites();
        float cover = p.cloudCover;
        float speed = CLOUD_DRIFT * (LivingSceneMotion.CLOUD_WIND_BASE + LivingSceneModel.wind(condition) * LivingSceneMotion.CLOUD_WIND_SCALE);
        paint.setStyle(Paint.Style.FILL);
        paint.setFilterBitmap(true);
        paint.setColorFilter(filter(1, p.cloudLight));
        for (Cloud cloud : clouds) {
            if (cloud.layer == 1 && cover < 0.44f) continue;
            if (cloud.threshold > cover + 0.08f) continue;
            float x = wrap(cloud.baseX + sec * cloud.speed * speed, W + 900f) - 450f;
            float y = cloud.y + (float) Math.sin(sec * 0.11f + cloud.phase) * 8f;
            float alpha = cloud.alpha * (0.48f + cover * 0.52f) * (0.66f + p.light * 0.34f);
            float w = 512f * cloud.scale;
            float h = 256f * cloud.scale;
            if (x + w <= 0f || x >= W || y + h <= 0f || y >= H) continue;
            rect.set(x, y, x + w, y + h);
            paint.setAlpha((int) Math.min(255f, alpha));
            c.drawBitmap(cloudSprites[cloud.sprite], null, rect, paint);
        }
        paint.setColorFilter(null);
        paint.setAlpha(255);
        paint.setFilterBitmap(false);
    }

    private void drawBirds(Canvas c, LivingSceneModel.Palette p, float sec) {
        if (p.light < 0.18f || LivingSceneModel.raining(condition)
                || LivingSceneModel.foggy(condition) || LivingSceneModel.storming(condition)) return;
        paint.setShader(null);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeWidth(2.4f);
        paint.setStrokeCap(Paint.Cap.ROUND);
        paint.setColor(LivingSceneModel.withAlpha(0xff101b22, (int) (86f * p.light)));
        for (Bird bird : birds) {
            float x = wrap(bird.baseX + sec * bird.speed, W + 320f) - 160f;
            float y = bird.baseY + (float) Math.sin(sec * LivingSceneMotion.BIRD_BOB_RATE + bird.phase) * LivingSceneMotion.BIRD_BOB_AMPLITUDE;
            float flap = (float) Math.sin(sec * LivingSceneMotion.BIRD_FLAP_RATE + bird.phase);
            float span = LivingSceneMotion.BIRD_SPAN * bird.scale;
            float rise = LivingSceneMotion.BIRD_FLAP_AMPLITUDE * bird.scale * flap;
            c.drawLine(x, y, x - span, y - rise, paint);
            c.drawLine(x, y, x + span, y - rise, paint);
        }
        paint.setStyle(Paint.Style.FILL);
    }

    private void drawFog(Canvas c, LivingSceneModel.Palette p, float sec) {
        boolean fog = LivingSceneModel.foggy(condition);
        boolean wet = LivingSceneModel.raining(condition) || LivingSceneModel.snowing(condition);
        if (!fog && !wet) return;
        if (cloudSprites == null) buildCloudSprites();
        paint.setStyle(Paint.Style.FILL);
        paint.setFilterBitmap(true);
        paint.setColorFilter(filter(0, p.haze));
        int bands = fog ? 3 : 2;
        for (int i = 0; i < bands; i++) {
            float y = H * (0.675f + i * (fog ? 0.087f : 0.058f));
            float drift = wrap(sec * FOG_DRIFT * (LivingSceneMotion.FOG_SPEED_BASE - i * LivingSceneMotion.FOG_SPEED_STEP) + i * 410f, W * 1.5f) - W * 0.25f;
            float alpha = fog ? (58f - i * 9f) : 16f;
            paint.setAlpha((int) (alpha * (0.6f + p.light * 0.4f)));
            rect.set(drift, y, drift + W * 0.92f, y + H * 0.16f);
            c.drawBitmap(cloudSprites[0], null, rect, paint);
        }
        paint.setColorFilter(null);
        paint.setAlpha(255);
        paint.setFilterBitmap(false);
    }

    private void drawWaterMotion(Canvas c, LivingSceneModel.Palette p, float sec) {
        // Every animated water frame used to tessellate and apply the entire
        // shoreline Path just to clip short strokes well inside the lake.
        // The motion sits below the highest point of the cached shoreline, so
        // a rectangular clip preserves the visible result at a fraction of the
        // per-frame clip cost.
        int save = c.save();
        c.clipRect(0f, LAKE_TOP + 16f, W, H);
        int shimmer = LivingSceneModel.mix(p.waterTop, 0xffffffff, 0.36f);
        paint.setShader(null);
        paint.setStyle(Paint.Style.STROKE);
        paint.setStrokeCap(Paint.Cap.ROUND);
        for (int i = 0; i < 8; i++) {
            float y = LAKE_TOP + 22f + i * 10.4f;
            float x = wrap(i * 227f + sec * WATER_DRIFT * (LivingSceneMotion.WATER_SPEED_BASE + i % 5 * LivingSceneMotion.WATER_SPEED_STEP), W + 260f) - 130f;
            float length = 42f + (i % 6) * 26f;
            float alpha = 14f + (0.5f + 0.5f * (float) Math.sin(sec * 1.5f + i * 1.3f)) * 26f;
            paint.setStrokeWidth(1.1f + (i % 3) * 0.45f);
            paint.setColor(LivingSceneModel.withAlpha(shimmer, (int) alpha));
            c.drawLine(x, y, x + length, y, paint);
        }
        if (celestialY < HORIZON + 40f) {
            int glitter = LivingSceneModel.mix(p.sunGlow, 0xffffffff, 0.45f);
            for (int i = 0; i < 10; i++) {
                float y = LAKE_TOP + 16f + i * 12f;
                float sway = (float) Math.sin(sec * 1.8f + i * 0.8f) * 24f;
                float width = 10f + (i % 4) * 14f;
                float alpha = 22f + (0.5f + 0.5f * (float) Math.sin(sec * 2.6f + i)) * 34f;
                paint.setStrokeWidth(1.4f + (i % 3) * 0.5f);
                paint.setColor(LivingSceneModel.withAlpha(glitter, (int) alpha));
                c.drawLine(celestialX + sway - width * 0.5f, y, celestialX + sway + width * 0.5f, y, paint);
            }
        }
        if (LivingSceneModel.raining(condition)) {
            paint.setStyle(Paint.Style.STROKE);
            for (Ring ring : rings) {
                float phase = (sec / ring.period + ring.phase) % 1f;
                float radius = 3f + phase * 26f;
                int alpha = (int) ((1f - phase) * 46f);
                paint.setStrokeWidth(1.4f);
                paint.setColor(LivingSceneModel.withAlpha(0xffdceef2, alpha));
                c.drawOval(ring.x - radius, ring.y - radius * 0.34f, ring.x + radius, ring.y + radius * 0.34f, paint);
            }
        }
        c.restoreToCount(save);
        paint.setStyle(Paint.Style.FILL);
    }

    private void drawPrecipitation(Canvas c, LivingSceneModel.Palette p, float sec, long now) {
        if (LivingSceneModel.snowing(condition)) {
            paint.setShader(null);
            paint.setStyle(Paint.Style.FILL);
            float wind = 12f + LivingSceneModel.wind(condition) * 46f;
            for (Flake flake : flakes) {
                float x = wrap(flake.baseX + sec * wind + (float) Math.sin(sec * flake.sway + flake.phase) * flake.drift, W + 40f) - 20f;
                float y = (flake.baseY + sec * flake.speed) % (H + 60f) - 30f;
                int alpha = (int) Math.min(240f, flake.alpha * (0.62f + p.light * 0.38f));
                paint.setColor(LivingSceneModel.withAlpha(0xfff4f8f6, alpha));
                c.drawCircle(x, y, flake.radius, paint);
                if (flake.radius > 2.6f) {
                    paint.setStyle(Paint.Style.STROKE);
                    paint.setStrokeWidth(1f);
                    paint.setColor(LivingSceneModel.withAlpha(0xfff4f8f6, (int) (alpha * 0.55f)));
                    c.drawLine(x - flake.radius * 2.2f, y, x + flake.radius * 2.2f, y, paint);
                    c.drawLine(x, y - flake.radius * 2.2f, x, y + flake.radius * 2.2f, paint);
                    paint.setStyle(Paint.Style.FILL);
                }
            }
        } else if (LivingSceneModel.raining(condition)) {
            paint.setShader(null);
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeCap(Paint.Cap.ROUND);
            float wind = 30f + LivingSceneModel.wind(condition) * 130f;
            boolean storm = LivingSceneModel.storming(condition);
            for (Drop drop : drops) {
                float x = wrap(drop.baseX + sec * wind, W + 120f) - 60f;
                float y = (drop.baseY + sec * drop.speed) % (H + 120f) - 60f;
                paint.setStrokeWidth(drop.thickness);
                paint.setColor(LivingSceneModel.withAlpha(0xffc5e2ee, drop.alpha));
                c.drawLine(x, y, x - drop.length * 0.26f, y + drop.length, paint);
                if (storm && drop.alpha > 90) {
                    paint.setStrokeWidth(drop.thickness * 2.2f);
                    paint.setColor(LivingSceneModel.withAlpha(0xffdceff6, 24));
                    c.drawLine(x, y, x - drop.length * 0.26f, y + drop.length, paint);
                }
            }
            paint.setStyle(Paint.Style.FILL);
        }
    }

    private void drawLightning(Canvas c, LivingSceneModel.Palette p, long now) {
        if (!LivingSceneModel.storming(condition)) return;
        long cycle = 10500L;
        long t = now % cycle;
        float flash = 0f;
        if (t < 80L) flash = 1f - t / 80f;
        else if (t > 170L && t < 250L) flash = 0.55f * (1f - (t - 170L) / 80f);
        if (flash <= 0f) return;
        paint.setShader(null);
        paint.setStyle(Paint.Style.FILL);
        paint.setColor(LivingSceneModel.withAlpha(0xffdcecff, (int) (flash * 34f)));
        c.drawRect(0f, 0f, W, H, paint);
        if (t < 80L) {
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeJoin(Paint.Join.ROUND);
            paint.setStrokeCap(Paint.Cap.ROUND);
            paint.setStrokeWidth(7f);
            paint.setColor(LivingSceneModel.withAlpha(0xffbcdcff, (int) (flash * 28f)));
            path.reset();
            path.moveTo(bolt[0], bolt[1]);
            for (int i = 2; i < bolt.length; i += 2) path.lineTo(bolt[i], bolt[i + 1]);
            c.drawPath(path, paint);
            paint.setStrokeWidth(2.2f);
            paint.setColor(LivingSceneModel.withAlpha(0xfff4f9ff, (int) (flash * 150f)));
            c.drawPath(path, paint);
            paint.setStyle(Paint.Style.FILL);
        }
    }

    private void drawFireflies(Canvas c, LivingSceneModel.Palette p, float sec) {
        if (!LivingSceneModel.SUMMER.equals(season) || p.stars < 0.32f
                || LivingSceneModel.raining(condition) || LivingSceneModel.foggy(condition)
                || LivingSceneModel.storming(condition)) return;
        paint.setShader(null);
        paint.setStyle(Paint.Style.FILL);
        for (Firefly fly : fireflies) {
            float x = fly.x + (float) Math.sin(sec * 0.31f + fly.phase) * 34f;
            float y = fly.y + (float) Math.cos(sec * 0.24f + fly.phase) * 16f;
            float pulse = 0.35f + 0.65f * (0.5f + 0.5f * (float) Math.sin(sec * 1.35f + fly.phase));
            paint.setColor(LivingSceneModel.withAlpha(0xffeaff9a, (int) (pulse * 26f)));
            c.drawCircle(x, y, 8f, paint);
            paint.setColor(LivingSceneModel.withAlpha(0xfff4ffb0, (int) (pulse * 150f)));
            c.drawCircle(x, y, 2.1f, paint);
        }
    }

    // --------------------------------------------------------------- geometry

    private void buildGeometry() {
        int n = 96;
        ridgeX = new float[n + 1];
        for (int i = 0; i <= n; i++) ridgeX[i] = -40f + (W + 80f) * i / n;
        ridges = new float[4][];
        ridges[0] = ridge(new Random(0x51A7), n, H * 0.63f, H * 0.24f, 0.55f,
                new float[]{0.18f, 0.30f, 0.13f, 0.52f, 0.40f, 0.15f, 0.78f, 0.26f, 0.12f});
        ridges[1] = ridge(new Random(0x7C31), n, H * 0.70f, H * 0.29f, 0.58f,
                new float[]{0.32f, 0.34f, 0.12f, 0.68f, 0.44f, 0.13f, 0.90f, 0.24f, 0.09f});
        ridges[2] = ridge(new Random(0xB10D), n, MAIN_BASE, MAIN_AMP, 0.60f,
                new float[]{0.07f, 0.30f, 0.09f, 0.27f, 0.50f, 0.085f, 0.44f, 0.32f, 0.07f,
                        0.62f, 0.72f, 0.105f, 0.80f, 0.44f, 0.075f, 0.91f, 0.30f, 0.06f});
        ridges[3] = ridge(new Random(0x2E44), n, H * 0.88f, H * 0.18f, 0.52f,
                new float[]{0.12f, 0.32f, 0.12f, 0.45f, 0.24f, 0.10f, 0.76f, 0.30f, 0.13f, 0.95f, 0.26f, 0.10f});
        buildPaths();

        stars = new Star[150];
        Random starRandom = new Random(0x57A2);
        for (int i = 0; i < stars.length; i++) {
            float x = starRandom.nextFloat() * W;
            float y = starRandom.nextFloat() * H * 0.56f;
            float radius = 0.55f + starRandom.nextFloat() * 1.65f;
            int alpha = 70 + starRandom.nextInt(150);
            boolean bright = i < 10;
            if (bright) radius += 0.7f;
            stars[i] = new Star(x, y, radius, alpha, bright);
        }

        Random treeRandom = new Random(0x7EE5);
        farTrees = new Tree[30];
        for (int i = 0; i < farTrees.length; i++) {
            float x = -20f + (W + 40f) * (i + treeRandom.nextFloat() * 0.7f) / farTrees.length;
            float edge = Math.min(x, W - x) / (W * 0.5f);
            float height = 28f + treeRandom.nextFloat() * 38f + (1f - edge) * 38f;
            boolean deciduous = (i == 4 || i == 8 || i == 25) && season != LivingSceneModel.WINTER;
            farTrees[i] = new Tree(x, LAKE_TOP + 8f, height, height * 0.42f,
                    (treeRandom.nextFloat() - 0.5f) * 8f, treeRandom.nextInt(3),
                    deciduous, treeRandom.nextFloat() < 0.55f);
        }
        nearTrees = new Tree[18];
        for (int i = 0; i < nearTrees.length; i++) {
            boolean left = i % 2 == 0;
            float spread = left ? treeRandom.nextFloat() * W * 0.16f : W - treeRandom.nextFloat() * W * 0.16f;
            float base = H * (0.968f + treeRandom.nextFloat() * 0.075f);
            float height = 150f + treeRandom.nextFloat() * 150f;
            boolean deciduous = i == 6 || i == 13;
            nearTrees[i] = new Tree(spread, base, height, height * 0.40f,
                    (treeRandom.nextFloat() - 0.5f) * 12f, treeRandom.nextInt(3),
                    deciduous, treeRandom.nextFloat() < 0.7f);
        }

        blades = new Blade[72];
        Random bladeRandom = new Random(0x6A11);
        for (int i = 0; i < blades.length; i++) {
            float x = bladeRandom.nextFloat() * W;
            float base = H * (0.965f + bladeRandom.nextFloat() * 0.038f);
            float height = 14f + bladeRandom.nextFloat() * 44f;
            blades[i] = new Blade(x, base, height, (bladeRandom.nextFloat() - 0.5f) * height * 0.55f,
                    1.2f + bladeRandom.nextFloat() * 1.8f, bladeRandom.nextInt(3),
                    70 + bladeRandom.nextInt(100));
        }

        clouds = new Cloud[7];
        Random cloudRandom = new Random(0xC10D);
        for (int i = 0; i < clouds.length; i++) {
            boolean high = i < 4;
            float x = cloudRandom.nextFloat() * (W + 900f);
            float y = high ? 90f + cloudRandom.nextFloat() * 190f : 235f + cloudRandom.nextFloat() * 185f;
            float scale = high ? 0.42f + cloudRandom.nextFloat() * 0.42f : 0.78f + cloudRandom.nextFloat() * 0.82f;
            float speed = high ? LivingSceneMotion.CLOUD_SPEED_MIN_HIGH + cloudRandom.nextFloat() * 2.8f : LivingSceneMotion.CLOUD_SPEED_MIN_LOW + cloudRandom.nextFloat() * 7.5f;
            float alpha = high ? 42f + cloudRandom.nextFloat() * 46f : 58f + cloudRandom.nextFloat() * 66f;
            clouds[i] = new Cloud(x, y, scale, speed, alpha, cloudRandom.nextInt(3),
                    high ? 0 : 1, i / (float) clouds.length, cloudRandom.nextFloat() * 6.28f);
        }

        flakes = new Flake[48];
        Random flakeRandom = new Random(0x5F0A);
        for (int i = 0; i < flakes.length; i++) {
            flakes[i] = new Flake(flakeRandom.nextFloat() * W, flakeRandom.nextFloat() * H,
                    18f + flakeRandom.nextFloat() * 44f, 8f + flakeRandom.nextFloat() * 26f,
                    1.1f + flakeRandom.nextFloat() * 2.6f, 130 + flakeRandom.nextInt(100),
                    0.35f + flakeRandom.nextFloat() * 1.2f, flakeRandom.nextFloat() * 6.28f);
        }

        drops = new Drop[56];
        Random dropRandom = new Random(0x7A1B);
        for (int i = 0; i < drops.length; i++) {
            drops[i] = new Drop(dropRandom.nextFloat() * W, dropRandom.nextFloat() * H,
                    620f + dropRandom.nextFloat() * 520f, 16f + dropRandom.nextFloat() * 30f,
                    1.2f + dropRandom.nextFloat() * 1.6f, 46 + dropRandom.nextInt(88));
        }

        rings = new Ring[10];
        Random ringRandom = new Random(0x1C3D);
        for (int i = 0; i < rings.length; i++) {
            rings[i] = new Ring(W * (0.08f + ringRandom.nextFloat() * 0.84f),
                    LAKE_TOP + 20f + ringRandom.nextFloat() * (H - LAKE_TOP - 40f),
                    0.9f + ringRandom.nextFloat() * 0.9f, ringRandom.nextFloat());
        }

        birds = new Bird[4];
        Random birdRandom = new Random(0xB19D);
        for (int i = 0; i < birds.length; i++) {
            birds[i] = new Bird(birdRandom.nextFloat() * W, H * (0.20f + birdRandom.nextFloat() * 0.18f),
                    LivingSceneMotion.BIRD_SPEED_MIN + birdRandom.nextFloat() * LivingSceneMotion.BIRD_SPEED_SPAN,
                    0.7f + birdRandom.nextFloat() * 0.7f,
                    birdRandom.nextFloat() * 6.28f);
        }

        fireflies = new Firefly[18];
        Random flyRandom = new Random(0xF1E5);
        for (int i = 0; i < fireflies.length; i++) {
            fireflies[i] = new Firefly(flyRandom.nextFloat() * W,
                    H * (0.90f + flyRandom.nextFloat() * 0.09f), flyRandom.nextFloat() * 6.28f);
        }

        bolt = new float[]{W * 0.61f, H * 0.18f,
                W * 0.585f, H * 0.26f, W * 0.625f, H * 0.33f, W * 0.575f, H * 0.41f,
                W * 0.61f, H * 0.48f, W * 0.56f, H * 0.56f, W * 0.59f, H * 0.64f};
    }

    private void buildPaths() {
        buildRangePath(mainPath, ridges[2], H + 20f);
        buildRangePath(foothillPath, ridges[3], H + 20f);

        lakePath.reset();
        shorePath.reset();
        float startY = lakeTop(-40f);
        lakePath.moveTo(-40f, startY);
        shorePath.moveTo(-40f, startY);
        for (float x = -40f; x <= W + 40f; x += 16f) {
            float y = lakeTop(x);
            lakePath.lineTo(x, y);
            shorePath.lineTo(x, y);
        }
        lakePath.lineTo(W + 40f, H + 20f);
        lakePath.lineTo(-40f, H + 20f);
        lakePath.close();

        bankPath.reset();
        bankPath.moveTo(-40f, bankTop(-40f));
        for (float x = -40f; x <= W + 40f; x += 16f) bankPath.lineTo(x, bankTop(x));
        bankPath.lineTo(W + 40f, H + 20f);
        bankPath.lineTo(-40f, H + 20f);
        bankPath.close();
    }

    private static float lakeTop(float x) {
        return LAKE_TOP + (float) Math.sin(x * 0.0075f) * 9f + (float) Math.sin(x * 0.021f + 1.3f) * 4f;
    }

    private static float bankTop(float x) {
        return H * 0.965f + (float) Math.sin(x * 0.0068f + 0.6f) * 12f + (float) Math.sin(x * 0.024f) * 5f;
    }

    private static float[] ridge(Random random, int n, float baseY, float amplitude, float roughness, float[] peaks) {
        float[] noise = new float[n + 1];
        noise[0] = random.nextFloat();
        noise[n] = random.nextFloat();
        float amount = 1f;
        for (int step = n; step > 1; step /= 2) {
            for (int i = step / 2; i < n; i += step) {
                noise[i] = (noise[i - step / 2] + noise[i + step / 2]) * 0.5f
                        + (random.nextFloat() - 0.5f) * amount;
            }
            amount *= roughness;
        }
        float min = Float.MAX_VALUE, max = -Float.MAX_VALUE;
        for (float value : noise) { if (value < min) min = value; if (value > max) max = value; }
        float span = Math.max(0.0001f, max - min);
        float[] ys = new float[n + 1];
        for (int i = 0; i <= n; i++) {
            float x = (-40f + (W + 80f) * i / n) / W;
            float height = 0.28f + 0.24f * ((noise[i] - min) / span);
            for (int k = 0; k < peaks.length; k += 3) {
                float dx = (x - peaks[k]) / peaks[k + 2];
                float gaussian = (float) Math.exp(-dx * dx);
                float sharp = Math.max(0f, 1f - Math.abs(dx) * 1.08f);
                height += peaks[k + 1] * (0.32f * gaussian + 0.68f * sharp);
            }
            ys[i] = baseY - Math.min(1.18f, height) * amplitude;
        }
        for (int pass = 0; pass < 1; pass++) {
            for (int i = 1; i < n; i++) ys[i] = (ys[i - 1] + 2f * ys[i] + ys[i + 1]) * 0.25f;
        }
        return ys;
    }

    private void buildRangePath(Path target, float[] ys, float bottom) {
        target.reset();
        target.moveTo(ridgeX[0], ys[0]);
        for (int i = 1; i < ys.length; i++) target.lineTo(ridgeX[i], ys[i]);
        target.lineTo(ridgeX[ridgeX.length - 1], bottom);
        target.lineTo(ridgeX[0], bottom);
        target.close();
    }

    private void buildSnowPath(float[] ys, float snowline) {
        snowPath.reset();
        boolean inside = false;
        float startX = 0f;
        for (int i = 0; i < ys.length; i++) {
            boolean snowy = ys[i] < snowline;
            if (snowy && !inside) {
                startX = crossingX(ys, i, snowline);
                snowPath.moveTo(startX, snowline + 3f);
                inside = true;
            }
            if (snowy) snowPath.lineTo(ridgeX[i], ys[i]);
            else if (inside) {
                float endX = crossingX(ys, i, snowline);
                snowPath.lineTo(endX, snowline + 3f);
                float step = (endX - startX) / 10f;
                for (int k = 9; k >= 0; k--) {
                    float x = startX + step * k;
                    snowPath.lineTo(x, snowline + 4f + (float) Math.sin(x * 0.045f) * 5f);
                }
                snowPath.close();
                inside = false;
            }
        }
        if (inside) {
            snowPath.lineTo(ridgeX[ys.length - 1], snowline + 3f);
            snowPath.lineTo(startX, snowline + 3f);
            snowPath.close();
        }
    }

    private float crossingX(float[] ys, int index, float snowline) {
        if (index == 0) return ridgeX[0];
        float y0 = ys[index - 1], y1 = ys[index];
        float t = (snowline - y0) / (y1 - y0);
        t = LivingSceneModel.clamp(t, 0f, 1f);
        return ridgeX[index - 1] + (ridgeX[index] - ridgeX[index - 1]) * t;
    }

    private static float ridgeYAt(float[] ys, float x) {
        int count = ys.length;
        float position = (x + 40f) / (W + 80f) * (count - 1);
        int i = (int) Math.floor(position);
        if (i < 0) return ys[0];
        if (i >= count - 1) return ys[count - 1];
        float t = position - i;
        return ys[i] + (ys[i + 1] - ys[i]) * t;
    }

    private void strokeRidge(Canvas c, float[] ys) {
        path.reset();
        path.moveTo(ridgeX[0], ys[0]);
        for (int i = 1; i < ys.length; i++) path.lineTo(ridgeX[i], ys[i]);
        c.drawPath(path, paint);
    }

    private void buildCloudSprites() {
        cloudSprites = new Bitmap[3];
        for (int sprite = 0; sprite < cloudSprites.length; sprite++) {
            Bitmap bitmap = Bitmap.createBitmap(256, 128, Bitmap.Config.ARGB_8888);
            Canvas canvas = new Canvas(bitmap);
            canvas.scale(0.5f, 0.5f);
            Paint p = new Paint(Paint.ANTI_ALIAS_FLAG);
            Random random = new Random(0x9000 + sprite * 733);
            for (int i = 0; i < 13; i++) {
                float cx = 78f + random.nextFloat() * 356f;
                float cy = 92f + random.nextFloat() * 72f;
                float radius = 38f + random.nextFloat() * 68f;
                p.setShader(new RadialGradient(cx, cy, radius,
                        new int[]{0xffffffff, 0xd9ffffff, 0x00ffffff},
                        new float[]{0f, 0.52f, 1f}, Shader.TileMode.CLAMP));
                canvas.drawCircle(cx, cy, radius, p);
            }
            p.setShader(null);
            cloudSprites[sprite] = bitmap;
        }
    }

    private PorterDuffColorFilter filter(int slot, int color) {
        if (tintFilters[slot] == null || tintColors[slot] != color) {
            tintColors[slot] = color;
            tintFilters[slot] = new PorterDuffColorFilter(color, PorterDuff.Mode.SRC_IN);
        }
        return tintFilters[slot];
    }

    private static float wrap(float value, float span) {
        float result = value % span;
        return result < 0f ? result + span : result;
    }

    private static int seasonIndex(String season) {
        switch (season) {
            case LivingSceneModel.SPRING: return 0;
            case LivingSceneModel.SUMMER: return 1;
            case LivingSceneModel.AUTUMN: return 2;
            default: return 3;
        }
    }

    private int forestTone(String season, int tone) {
        int[] palette;
        switch (seasonIndex(season)) {
            case 0: palette = FOREST_SPRING; break;
            case 1: palette = FOREST_SUMMER; break;
            case 2: palette = FOREST_AUTUMN; break;
            default: palette = FOREST_WINTER; break;
        }
        return palette[Math.abs(tone) % palette.length];
    }

    private static int seasonRock(String season) {
        switch (seasonIndex(season)) {
            case 0: return 0xff5f6f6b;
            case 1: return 0xff556a66;
            case 2: return 0xff6b6259;
            default: return 0xff6d7b82;
        }
    }

    private static int seasonMeadow(String season) {
        switch (seasonIndex(season)) {
            case 0: return 0xff2e4a36;
            case 1: return 0xff26402f;
            case 2: return 0xff4a3a2c;
            default: return 0xff26383a;
        }
    }

    private static int seasonWater(String season) {
        switch (seasonIndex(season)) {
            case 0: return 0xff2f6a6e;
            case 1: return 0xff2c5a72;
            case 2: return 0xff4a5a68;
            default: return 0xff3f5a68;
        }
    }

    private static final class Star {
        final float x, y, radius;
        final int alpha;
        final boolean bright;
        Star(float x, float y, float radius, int alpha, boolean bright) {
            this.x = x; this.y = y; this.radius = radius; this.alpha = alpha; this.bright = bright;
        }
    }

    private static final class Tree {
        final float x, base, height, width, lean;
        final int tone;
        final boolean deciduous, dust;
        Tree(float x, float base, float height, float width, float lean, int tone, boolean deciduous, boolean dust) {
            this.x = x; this.base = base; this.height = height; this.width = width;
            this.lean = lean; this.tone = tone; this.deciduous = deciduous; this.dust = dust;
        }
    }

    private static final class Blade {
        final float x, base, height, lean, width;
        final int tone, alpha;
        Blade(float x, float base, float height, float lean, float width, int tone, int alpha) {
            this.x = x; this.base = base; this.height = height; this.lean = lean;
            this.width = width; this.tone = tone; this.alpha = alpha;
        }
    }

    private static final class Cloud {
        final float baseX, y, scale, speed, alpha;
        final int sprite, layer;
        final float threshold, phase;
        Cloud(float baseX, float y, float scale, float speed, float alpha, int sprite, int layer, float threshold, float phase) {
            this.baseX = baseX; this.y = y; this.scale = scale; this.speed = speed;
            this.alpha = alpha; this.sprite = sprite; this.layer = layer;
            this.threshold = threshold; this.phase = phase;
        }
    }

    private static final class Flake {
        final float baseX, baseY, speed, drift, radius, sway, phase;
        final int alpha;
        Flake(float baseX, float baseY, float speed, float drift, float radius, int alpha, float sway, float phase) {
            this.baseX = baseX; this.baseY = baseY; this.speed = speed; this.drift = drift;
            this.radius = radius; this.alpha = alpha; this.sway = sway; this.phase = phase;
        }
    }

    private static final class Drop {
        final float baseX, baseY, speed, length, thickness;
        final int alpha;
        Drop(float baseX, float baseY, float speed, float length, float thickness, int alpha) {
            this.baseX = baseX; this.baseY = baseY; this.speed = speed; this.length = length;
            this.thickness = thickness; this.alpha = alpha;
        }
    }

    private static final class Ring {
        final float x, y, period, phase;
        Ring(float x, float y, float period, float phase) {
            this.x = x; this.y = y; this.period = period; this.phase = phase;
        }
    }

    private static final class Bird {
        final float baseX, baseY, speed, scale, phase;
        Bird(float baseX, float baseY, float speed, float scale, float phase) {
            this.baseX = baseX; this.baseY = baseY; this.speed = speed; this.scale = scale; this.phase = phase;
        }
    }

    private static final class Firefly {
        final float x, y, phase;
        Firefly(float x, float y, float phase) { this.x = x; this.y = y; this.phase = phase; }
    }
}
