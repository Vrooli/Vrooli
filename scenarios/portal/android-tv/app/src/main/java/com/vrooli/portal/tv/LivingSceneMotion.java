package com.vrooli.portal.tv;

/**
 * The living scene's motion budget, kept apart from the SurfaceView so a
 * verification test can assert it without a device.
 *
 * <p>Every dynamic layer must move enough to be visible between two frames. At
 * 30 Hz a drift below about one pixel per frame rasterises to a near-identical
 * image, so the compositor posts thirty copies of one picture and the eye
 * reads the scene as frozen — the bug where "the birds look like a few fps".
 * The pre-fix velocities were 7-14 px/s for a bird (0.33 px/frame, a 3.2-minute
 * crossing) and 0.9-6 px/s for a cloud (0.03-0.2 px/frame). These constants are
 * the visible range; {@code LivingSceneMotionTest} fails if any of them drops
 * back toward a still image.
 */
final class LivingSceneMotion {
    private LivingSceneMotion() {}

    /** The scene's target frame interval. 33 ms is 30 Hz. */
    static final int FRAME_MS = 33;
    static final float FPS = 1000f / FRAME_MS;

    // Per-layer drift scales, applied to the base velocities in LivingSceneView.
    static final float CLOUD_DRIFT = 8f;
    static final float WATER_DRIFT = 4f;
    static final float FOG_DRIFT = 4f;

    // Base velocities before a drift scale is applied.
    static final float CLOUD_WIND_BASE = 0.55f;
    static final float CLOUD_WIND_SCALE = 1.25f;
    static final float CLOUD_SPEED_MIN_HIGH = 1.6f;   // buildGeometry, high layer
    static final float CLOUD_SPEED_MIN_LOW = 3.6f;    // buildGeometry, low layer
    static final float WATER_SPEED_BASE = 9f;
    static final float WATER_SPEED_STEP = 4f;
    static final float FOG_SPEED_BASE = 7f;
    static final float FOG_SPEED_STEP = 2.2f;

    // Birds. A bird crosses the 1920 px valley in about twenty to thirty seconds.
    static final float BIRD_SPEED_MIN = 58f;
    static final float BIRD_SPEED_SPAN = 46f;
    static final float BIRD_SPAN = 13f;
    static final float BIRD_FLAP_RATE = 8.5f;         // rad/s, ~1.35 flaps a second
    static final float BIRD_FLAP_AMPLITUDE = 9f;      // px at scale 1
    static final float BIRD_BOB_RATE = 0.7f;
    static final float BIRD_BOB_AMPLITUDE = 20f;

    static float pixelsPerFrame(float pixelsPerSecond) { return pixelsPerSecond / FPS; }

    /** Pixels the slowest bird travels in one frame. */
    static float birdPixelsPerFrame() { return pixelsPerFrame(BIRD_SPEED_MIN); }

    /** Peak pixels the wingtip travels in one frame. */
    static float wingtipPixelsPerFrame() { return pixelsPerFrame(BIRD_FLAP_AMPLITUDE * BIRD_FLAP_RATE); }

    /** Pixels the slowest water shimmer travels in one frame. */
    static float waterPixelsPerFrame() { return pixelsPerFrame(WATER_SPEED_BASE * WATER_DRIFT); }

    /** Pixels the slowest fog band travels in one frame. */
    static float fogPixelsPerFrame() { return pixelsPerFrame(FOG_SPEED_BASE * FOG_DRIFT); }

    /** Pixels the slowest cloud travels in one frame, in calm wind. */
    static float cloudPixelsPerFrame(float cloudSpeed) {
        return pixelsPerFrame(CLOUD_DRIFT * CLOUD_WIND_BASE * cloudSpeed);
    }
}
