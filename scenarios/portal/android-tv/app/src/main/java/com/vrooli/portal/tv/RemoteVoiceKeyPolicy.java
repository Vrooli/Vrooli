package com.vrooli.portal.tv;

import java.net.URI;

/** Narrow routing policy for the Android TV voice-assistant key. */
final class RemoteVoiceKeyPolicy {
    static final int KEYCODE_VOICE_ASSIST = 219; // Android KeyEvent.KEYCODE_VOICE_ASSIST
    static final int ACTION_DOWN = 0;

    private RemoteVoiceKeyPolicy() {}

    static boolean consume(int keyCode, boolean portalOwnedPage) {
        return portalOwnedPage && keyCode == KEYCODE_VOICE_ASSIST;
    }

    static boolean dispatchPress(int keyCode, int action, int repeatCount, boolean portalOwnedPage) {
        return consume(keyCode, portalOwnedPage) && action == ACTION_DOWN && repeatCount == 0;
    }

    static boolean portalOwnedPage(String address, String configuredOrigin) {
        if (address == null || configuredOrigin == null) return false;
        try {
            URI page = new URI(address), origin = new URI(configuredOrigin);
            return "https".equals(page.getScheme()) && "https".equals(origin.getScheme()) &&
                page.getRawUserInfo() == null && page.getRawFragment() == null && origin.getRawUserInfo() == null &&
                page.getHost() != null && page.getHost().equalsIgnoreCase(origin.getHost()) &&
                port(page) == port(origin) && (origin.getRawPath() == null || origin.getRawPath().isEmpty() || "/".equals(origin.getRawPath())) &&
                origin.getRawQuery() == null && origin.getRawFragment() == null;
        } catch (Exception ignored) { return false; }
    }

    private static int port(URI uri) { return uri.getPort() == -1 ? 443 : uri.getPort(); }

    static String parentMessageScript(String requestId) {
        if (requestId == null || !requestId.matches("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")) return "";
        return "window.postMessage({channel:'vrooli.portal.remote-voice.v1',action:'press',key:'Microphone',requestId:'" +
            requestId + "'},window.location.origin);";
    }
}
