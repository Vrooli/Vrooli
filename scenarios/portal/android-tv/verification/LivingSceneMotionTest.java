package com.vrooli.portal.tv;

/**
 * Guards the living scene's motion budget. A layer that drifts less than about
 * one pixel per frame rasterises to a near-identical image, so the scene reads
 * as a still picture and the operator reports that the animation "looks like a
 * few fps". The thresholds are set above the values that produced that report
 * (birds 0.33 px/frame, clouds 0.03-0.2 px/frame) so a regression toward a
 * frozen scene fails the build.
 */
public final class LivingSceneMotionTest {
    private LivingSceneMotionTest() {}

    private static void require(String what, float actual, float minimum) {
        if (actual < minimum) {
            throw new AssertionError(what + " is " + actual + " px/frame, below the visible minimum " + minimum);
        }
    }

    public static void main(String[] args) {
        require("bird travel", LivingSceneMotion.birdPixelsPerFrame(), 1.0f);
        require("bird wingtip", LivingSceneMotion.wingtipPixelsPerFrame(), 1.0f);
        require("water shimmer", LivingSceneMotion.waterPixelsPerFrame(), 1.0f);
        require("fog drift", LivingSceneMotion.fogPixelsPerFrame(), 0.8f);
        // Distant high clouds are allowed to be the slowest layer, but they must
        // still move: the pre-fix value was 0.05 px/frame.
        require("high cloud drift", LivingSceneMotion.cloudPixelsPerFrame(LivingSceneMotion.CLOUD_SPEED_MIN_HIGH), 0.2f);
        require("low cloud drift", LivingSceneMotion.cloudPixelsPerFrame(LivingSceneMotion.CLOUD_SPEED_MIN_LOW), 0.5f);

        // The flap must complete a beat in a human-visible time, not the 2.2 s
        // cycle that made the wingtip a static smudge.
        float flapPeriod = (float) (2 * Math.PI / LivingSceneMotion.BIRD_FLAP_RATE);
        if (flapPeriod > 1.2f) throw new AssertionError("bird flap period is " + flapPeriod + " s, too slow to read as flight");

        System.out.println("PASS: living scene motion stays above the visible per-frame minimum");
    }
}
