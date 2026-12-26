package com.vrooli.portal.tv;

/** Turns persisted Home service failures into stable diagnostics, retry timing and recovery steps. */
final class HomeOverrideRecoveryPolicy {
    static String code(String reason) {
        if (reason == null || reason.trim().isEmpty() || "none".equals(reason)) return "none";
        if (reason.startsWith("routing-burst")) return "redirect_safety_pause";
        if (reason.startsWith("settings-launch-")) return "accessibility_settings_unavailable";
        if (reason.startsWith("previous-home-launch-")) return "previous_home_launch_failed";
        if (reason.startsWith("connect-")) return "service_connect_failed";
        if (reason.startsWith("foreground-")) return "foreground_start_failed";
        if (reason.startsWith("start-")) return "service_start_failed";
        if (reason.startsWith("launch-")) return "home_launch_failed";
        return "unknown";
    }

    static String causeType(String reason) {
        if (reason == null) return "";
        for (String prefix : new String[]{"settings-launch-", "previous-home-launch-", "connect-", "foreground-", "start-", "launch-"}) {
            if (reason.startsWith(prefix)) return reason.substring(prefix.length());
        }
        return "";
    }

    static String message(String reason) { return messageForCode(code(reason)); }

    static String messageForCode(String code) {
        return switch (code == null ? "unknown" : code) {
            case "none" -> "";
            case "redirect_safety_pause" -> "Home routing paused briefly after repeated redirects. It will retry automatically; open Android Home once, then reconnect the override if it continues.";
            case "accessibility_settings_unavailable" -> "Android Accessibility settings did not open. Open them from Android Settings, then reconnect the override.";
            case "previous_home_launch_failed" -> "Android could not open the previous Home app. Choose Home in Android Settings, then reconnect if needed.";
            case "service_connect_failed" -> "The Home service could not connect. Check its Accessibility setting, then reconnect the override.";
            case "foreground_start_failed", "service_start_failed" -> "Android could not start the Home service. It will retry automatically; reconnect the override from Portal Settings if needed.";
            case "home_launch_failed" -> "Portal could not open Home. It will retry automatically; check the selected Home app in Android Settings if needed.";
            default -> "Home override stopped after an unclassified issue. It will retry automatically; reconnect it if needed.";
        };
    }

    /** Transient routing errors keep retrying with bounded backoff instead of silently disabling Home. */
    static long retryDelayMs(String reason, int attempt) {
        String code = code(reason);
        if ("redirect_safety_pause".equals(code)) return 15_000L;
        int bounded = Math.max(0, Math.min(attempt, 4));
        return switch (bounded) {
            case 0 -> 2_000L;
            case 1 -> 5_000L;
            case 2 -> 15_000L;
            default -> 30_000L;
        };
    }

    private HomeOverrideRecoveryPolicy() {}
}
