package com.vrooli.devicecontrol.capture;

/** Timing policy for the audio companion's fail-safe stop. */
final class AudioCaptureWindow {
    static final long COMPANION_SAFETY_LIMIT_MS = 65_000L;

    private AudioCaptureWindow() { }

    static boolean safetyLimitReached(long elapsedMs) {
        return elapsedMs >= COMPANION_SAFETY_LIMIT_MS;
    }
}
