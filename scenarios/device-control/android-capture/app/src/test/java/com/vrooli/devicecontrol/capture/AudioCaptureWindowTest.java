package com.vrooli.devicecontrol.capture;

import org.junit.Test;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public final class AudioCaptureWindowTest {
    @Test public void sixtySecondRequestDoesNotHitCompanionSafetyStop() {
        assertFalse("the old 40-second cap would terminate required audio early",
                AudioCaptureWindow.safetyLimitReached(40_000L));
        assertFalse("the companion must remain alive through the requested 60 seconds",
                AudioCaptureWindow.safetyLimitReached(60_000L));
        assertTrue("the companion retains a bounded fail-safe after the host stop window",
                AudioCaptureWindow.safetyLimitReached(65_000L));
    }
}
