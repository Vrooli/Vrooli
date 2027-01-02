package com.vrooli.portal.tv;

public final class WebViewAudioPermissionPolicyTest {
    public static void main(String[] args) {
        String[] audio = {WebViewAudioPermissionPolicy.RESOURCE_AUDIO_CAPTURE};
        String[] video = {"android.webkit.resource.VIDEO_CAPTURE"};
        if (!WebViewAudioPermissionPolicy.isAudioCaptureRequest(audio)) throw new AssertionError("Audio capture resource must be recognized");
        if (WebViewAudioPermissionPolicy.isAudioCaptureRequest(video)) throw new AssertionError("Video capture must not be treated as audio");
        if (!WebViewAudioPermissionPolicy.isAudioCaptureRequest(new String[]{video[0], audio[0]})) throw new AssertionError("A mixed request that includes audio must still be recognized as audio");
        if (WebViewAudioPermissionPolicy.isAudioCaptureRequest(null)) throw new AssertionError("Null resources must not be audio");
        if (WebViewAudioPermissionPolicy.isAudioCaptureRequest(new String[0])) throw new AssertionError("Empty resources must not be audio");

        String page = "https://web-console.example:4201/apps/web-console?display=tv";
        if (!WebViewAudioPermissionPolicy.allowsAudioCapture("https://web-console.example:4201", page, false)) throw new AssertionError("The loaded HTTPS page origin must be allowed");
        if (!WebViewAudioPermissionPolicy.allowsAudioCapture("https://web-console.example", "https://web-console.example/apps/x", false)) throw new AssertionError("Implicit default ports must match");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://other.example:4201", page, false)) throw new AssertionError("A different host must be denied");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://web-console.example:9999", page, false)) throw new AssertionError("A different port must be denied");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://web-console.example:4201", page, false) == false) throw new AssertionError("Exact origin must be stable");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("http://web-console.example:4201", page, false)) throw new AssertionError("Cleartext must be denied in release");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://user@web-console.example:4201", page, false)) throw new AssertionError("Credentialed origins must be denied");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture(null, page, false)) throw new AssertionError("Missing origin must be denied");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://web-console.example:4201", null, false)) throw new AssertionError("Missing page must be denied");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://web-console.example:4201", "not a url", false)) throw new AssertionError("Malformed page must be denied");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("not a url", page, false)) throw new AssertionError("Malformed origin must be denied");
        // A subframe on another origin inside the loaded page is denied.
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("https://embedded.example:4202", page, false)) throw new AssertionError("A cross-origin subframe must be denied");

        String loop = "http://localhost:24965/apps/x";
        if (!WebViewAudioPermissionPolicy.allowsAudioCapture("http://localhost:24965", loop, true)) throw new AssertionError("Debug loopback page origin must be allowed");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("http://localhost:24965", loop, false)) throw new AssertionError("Debug loopback must be denied in release");
        if (WebViewAudioPermissionPolicy.allowsAudioCapture("http://192.168.1.20:24965", "http://192.168.1.20:24965/x", true)) throw new AssertionError("Only loopback may use cleartext in debug");
        System.out.println("PASS: WebView grants audio capture only to the exact loaded HTTPS origin");
    }
}
