package com.vrooli.portal.tv;

/** Turns persisted Home service failures into stable diagnostics and recovery steps. */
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
            case "redirect_safety_pause" -> "Home routing paused after repeated redirects. Open Android Home once, then reconnect the override.";
            case "accessibility_settings_unavailable" -> "Android Accessibility settings did not open. Open them from Android Settings, then reconnect the override.";
            case "previous_home_launch_failed" -> "Android could not open the previous Home app. Choose Home in Android Settings, then reconnect if needed.";
            case "service_connect_failed" -> "The Home service could not connect. Check its Accessibility setting, then reconnect the override.";
            case "foreground_start_failed", "service_start_failed" -> "Android could not start the Home service. Reconnect the override from Portal Settings.";
            case "home_launch_failed" -> "Portal could not open Home. Check the selected Home app in Android Settings, then reconnect.";
            default -> "Home override stopped after an unclassified issue. Reconnect it to retry.";
        };
    }

    private HomeOverrideRecoveryPolicy() {}
}
