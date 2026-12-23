package com.vrooli.portal.tv;

import java.net.URI;

/**
 * Origin-scoped WebView audio capture for an application the Portal shell opened.
 *
 * The app WebView loads an owner document (a scenario) directly. Without a
 * permission handler, Android's default WebChromeClient denies every request,
 * so a scenario that calls getUserMedia can never reach a microphone even
 * though the shell holds RECORD_AUDIO. This policy grants the microphone only
 * to the document the shell itself loaded — never a navigated page, subframe,
 * or any non-audio resource — and only over HTTPS (or a debug loopback tunnel).
 */
final class WebViewAudioPermissionPolicy {
    /** Android's PermissionRequest.RESOURCE_AUDIO_CAPTURE, kept literal for pure tests. */
    static final String RESOURCE_AUDIO_CAPTURE = "android.webkit.resource.AUDIO_CAPTURE";

    private WebViewAudioPermissionPolicy() {}

    /** Only audio capture is ever granted; every other resource stays denied. */
    static boolean isAudioCaptureRequest(String[] resources) {
        if (resources == null) return false;
        for (String resource : resources) {
            if (RESOURCE_AUDIO_CAPTURE.equals(resource)) return true;
        }
        return false;
    }

    /**
     * Grant the microphone only when the request origin is exactly the origin of
     * the page the shell loaded, and that origin is HTTPS (or a debug loopback
     * tunnel). A subframe, a navigated page, or a downgraded scheme is denied.
     */
    static boolean allowsAudioCapture(String requestOrigin, String pageAddress, boolean allowDebugLoopback) {
        if (requestOrigin == null || pageAddress == null) return false;
        try {
            URI request = new URI(requestOrigin), page = new URI(pageAddress);
            if (request.getHost() == null || page.getHost() == null) return false;
            if (request.getRawUserInfo() != null || page.getRawUserInfo() != null) return false;
            if (!secureOrigin(page, allowDebugLoopback) || !secureOrigin(request, allowDebugLoopback)) return false;
            return request.getScheme().equalsIgnoreCase(page.getScheme())
                && request.getHost().equalsIgnoreCase(page.getHost())
                && port(request) == port(page);
        } catch (Exception ignored) { return false; }
    }

    private static boolean secureOrigin(URI uri, boolean allowDebugLoopback) {
        if ("https".equals(uri.getScheme())) return true;
        return allowDebugLoopback && "http".equals(uri.getScheme()) && loopbackHost(uri.getHost());
    }

    private static boolean loopbackHost(String host) {
        return "localhost".equalsIgnoreCase(host) || "127.0.0.1".equals(host) || "::1".equals(host) || "[::1]".equals(host);
    }

    private static int port(URI uri) {
        if (uri.getPort() != -1) return uri.getPort();
        return "http".equalsIgnoreCase(uri.getScheme()) ? 80 : 443;
    }
}
