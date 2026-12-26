package com.vrooli.portal.tv;

/** Turns launcher and Home-override facts into one honest, early-warning health state. */
final class LauncherHealthPolicy {
    static final long RECENT_CRASH_MS = 24L * 60L * 60L * 1000L;

    static final class Health {
        final String state;
        final String label;
        final String message;
        final boolean alert;

        Health(String state, String label, String message, boolean alert) {
            this.state = state;
            this.label = label;
            this.message = message;
            this.alert = alert;
        }
    }

    static Health evaluate(boolean selected, boolean requested, boolean allowed, boolean connected,
                           String pauseReason, String exitReason, long exitAtMs, long nowMs) {
        boolean crash = recentCrash(exitReason, exitAtMs, nowMs);
        boolean paused = pauseReason != null && !pauseReason.trim().isEmpty() && !"none".equals(pauseReason);
        if (selected) {
            if (crash) {
                return new Health("recovered", "Recovered after a crash",
                        "Vrooli restarted after a crash. Home is active again; review Home settings if it repeats.", true);
            }
            if (requested && !allowed) {
                return new Health("healthy", "Home active",
                        "Portal is the selected Home app. The optional Home override permission is missing.", false);
            }
            return new Health("healthy", "Home active", "", false);
        }
        if (!requested) {
            return new Health("fallback", "Home override paused",
                    "Google TV is the active Home app. Enable the Portal TV launcher to use Vrooli as Home.", true);
        }
        if (!allowed) {
            return new Health("permission_needed", "Permission needed",
                    "Portal's Home override permission was removed. Allow the Vrooli Home override in Android Accessibility settings.", true);
        }
        if (!connected) {
            return new Health("disconnected", "Home override disconnected",
                    "Android has not connected the Home service. Open Accessibility to reconnect it, or make Portal the default Home app.", true);
        }
        if (paused) {
            return new Health("paused", "Home override recovering",
                    HomeOverrideRecoveryPolicy.message(pauseReason), true);
        }
        if (crash) {
            return new Health("recovered", "Recovered after a crash",
                    "Vrooli restarted after a crash and is watching Home again. Open Home settings if it repeats.", true);
        }
        return new Health("override", "Home override active",
                "Portal is using the Home button override while Google TV stays the selected Home app.", false);
    }

    static boolean recentCrash(String exitReason, long exitAtMs, long nowMs) {
        if (exitReason == null) return false;
        if (!"crash".equals(exitReason) && !"native_crash".equals(exitReason) && !"anr".equals(exitReason)) return false;
        return exitAtMs > 0 && nowMs >= exitAtMs && nowMs - exitAtMs < RECENT_CRASH_MS;
    }

    private LauncherHealthPolicy() {}
}
