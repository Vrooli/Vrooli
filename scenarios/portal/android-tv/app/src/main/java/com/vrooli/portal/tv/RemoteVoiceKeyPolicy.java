package com.vrooli.portal.tv;

import java.net.URI;
import java.util.UUID;

/** Narrow routing policy for the Android TV voice-assistant key. */
final class RemoteVoiceKeyPolicy {
    static final int KEYCODE_VOICE_ASSIST = 219; // Android KeyEvent.KEYCODE_VOICE_ASSIST
    static final int KEYCODE_IR_VOICE = 4355; // Hisense/MediaTek IR remote assistant key
    static final int ACTION_DOWN = 0;
    static final int ACTION_UP = 1;
    static final String ACTION_KEY_DOWN = "down";
    static final String ACTION_KEY_UP = "up";
    static final String ACTION_LEGACY_PRESS = "press";

    private RemoteVoiceKeyPolicy() {}

    /** Consume a remote voice key only while Portal owns the active surface. */
    static boolean consume(int keyCode, boolean portalOwned) {
        return portalOwned && isVoiceKey(keyCode);
    }

    /** Standard Android assistant plus the TV remote's IR voice key. */
    static boolean isVoiceKey(int keyCode) {
        return keyCode == KEYCODE_VOICE_ASSIST || keyCode == KEYCODE_IR_VOICE;
    }

    /** Start one gesture on the initial key-down edge, never on repeats. */
    static boolean shouldStart(boolean active, int keyCode, int action, int repeatCount, boolean portalOwned) {
        return !active && action == ACTION_DOWN && repeatCount == 0 && consume(keyCode, portalOwned);
    }

    /** Finish the gesture that was started on key-down. */
    static boolean shouldFinish(boolean active, int keyCode, int action) {
        return active && isVoiceKey(keyCode) && action == ACTION_UP;
    }

    /** Portal owns the native launcher surface and this exact configured origin WebView page. */
    static boolean portalSurface(boolean nativePortalShell, String pageAddress, String configuredOrigin) {
        return portalSurface(nativePortalShell, pageAddress, configuredOrigin, false);
    }

    static boolean portalSurface(boolean nativePortalShell, String pageAddress, String configuredOrigin, boolean allowDebugLoopback) {
        return nativePortalShell || portalOwnedPage(pageAddress, configuredOrigin, allowDebugLoopback);
    }

    static boolean portalOwnedPage(String address, String configuredOrigin) {
        return portalOwnedPage(address, configuredOrigin, false);
    }

    /**
     * Debug previews may use http://localhost through an ADB reverse tunnel.
     * Release builds and every non-loopback origin still require exact HTTPS.
     */
    static boolean portalOwnedPage(String address, String configuredOrigin, boolean allowDebugLoopback) {
        if (address == null || configuredOrigin == null) return false;
        try {
            URI page = new URI(address), origin = new URI(configuredOrigin);
            boolean https = "https".equals(page.getScheme()) && "https".equals(origin.getScheme());
            boolean debugLoopback = allowDebugLoopback && "http".equals(page.getScheme()) && "http".equals(origin.getScheme()) &&
                loopbackHost(origin.getHost());
            return (https || debugLoopback) &&
                page.getRawUserInfo() == null && page.getRawFragment() == null && origin.getRawUserInfo() == null &&
                page.getHost() != null && page.getHost().equalsIgnoreCase(origin.getHost()) &&
                port(page) == port(origin) && (origin.getRawPath() == null || origin.getRawPath().isEmpty() || "/".equals(origin.getRawPath())) &&
                origin.getRawQuery() == null && origin.getRawFragment() == null;
        } catch (Exception ignored) { return false; }
    }

    private static boolean loopbackHost(String host) {
        return "localhost".equalsIgnoreCase(host) || "127.0.0.1".equals(host) || "::1".equals(host) || "[::1]".equals(host);
    }

    private static int port(URI uri) { return uri.getPort() == -1 ? 443 : uri.getPort(); }

    static String newRequestId() {
        return UUID.randomUUID().toString();
    }

    static boolean validRequestId(String requestId) {
        return requestId != null && requestId.matches("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}");
    }

    static String parentMessageScript(String action, String requestId) {
        if (!(ACTION_KEY_DOWN.equals(action) || ACTION_KEY_UP.equals(action) || ACTION_LEGACY_PRESS.equals(action)) ||
            !validRequestId(requestId)) return "";
        return "window.postMessage({channel:'vrooli.portal.remote-voice.v1',action:'" + action +
            "',key:'Microphone',requestId:'" + requestId + "'},window.location.origin);";
    }
}
