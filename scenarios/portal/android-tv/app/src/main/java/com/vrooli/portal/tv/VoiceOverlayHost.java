package com.vrooli.portal.tv;

import android.Manifest;
import android.app.Activity;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.view.PixelCopy;
import android.view.View;
import android.view.inputmethod.InputMethodManager;
import android.webkit.JavascriptInterface;
import android.webkit.PermissionRequest;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;

import java.util.ArrayDeque;
import java.util.Deque;

/**
 * Owns the transparent Portal TV voice WebView and scoped microphone permission.
 * The page is part of Portal's exact configured HTTPS origin; native only forwards
 * the remote microphone key gesture and asks for audio capture when that page asks.
 */
final class VoiceOverlayHost {
    static final int RECORD_AUDIO_REQUEST = 4801;
    private static final int MAX_PENDING_SCRIPTS = 16;

    private final MainActivity activity;
    private final String origin;
    private final FrameLayout layer;
    private final VoiceBackdropView backdrop;
    private final WebView web;
    private final Deque<String> pendingScripts = new ArrayDeque<>();
    private final String launchToken = java.util.UUID.randomUUID().toString();
    private boolean ready;
    private boolean visible;
    private boolean showing;
    private boolean destroyed;
    private int captureGeneration;
    private PermissionRequest pendingPermission;
    private View previousFocus;

    static VoiceOverlayHost create(MainActivity activity, FrameLayout root, String origin) {
        return create(activity, root, origin, false);
    }

    static VoiceOverlayHost create(MainActivity activity, FrameLayout root, String origin, boolean allowDebugLoopback) {
        if (activity == null || root == null || origin == null) return null;
        String pageUrl = origin + "/?tvVoice=1";
        if (!RemoteVoiceKeyPolicy.portalOwnedPage(pageUrl, origin, allowDebugLoopback)) return null;
        return new VoiceOverlayHost(activity, root, origin, pageUrl, allowDebugLoopback);
    }

    private final boolean allowDebugLoopback;

    @SuppressWarnings("SetJavaScriptEnabled")
    private VoiceOverlayHost(MainActivity activity, FrameLayout root, String origin, String pageUrl, boolean allowDebugLoopback) {
        this.activity = activity;
        this.origin = origin;
        this.allowDebugLoopback = allowDebugLoopback;
        layer = new FrameLayout(activity);
        layer.setBackgroundColor(Color.TRANSPARENT);
        layer.setVisibility(View.GONE);
        backdrop = new VoiceBackdropView(activity);
        layer.addView(backdrop, new FrameLayout.LayoutParams(-1, -1));
        web = new WebView(activity);
        web.setBackgroundColor(Color.TRANSPARENT);
        web.setFocusable(true);
        web.setFocusableInTouchMode(true);
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setMediaPlaybackRequiresUserGesture(false);
        web.addJavascriptInterface(new Bridge(), "PortalVoiceHost");
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return request == null || request.getUrl() == null || !RemoteVoiceKeyPolicy.portalOwnedPage(request.getUrl().toString(), origin, allowDebugLoopback);
            }

            @Override public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (view == web && request != null && request.isForMainFrame()) {
                    android.util.Log.w("PortalTV", "Voice overlay failed to load (" + error.getErrorCode() + ")");
                }
            }

            @Override public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
                activity.runOnUiThread(() -> hide());
                return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public void onPermissionRequest(PermissionRequest request) {
                if (request == null) return;
                if (!allowsAudioCapture(request)) {
                    request.deny();
                    return;
                }
                if (activity.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
                    request.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                    return;
                }
                if (pendingPermission != null) pendingPermission.deny();
                pendingPermission = request;
                activity.requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, RECORD_AUDIO_REQUEST);
            }

            @Override public void onPermissionRequestCanceled(PermissionRequest request) {
                if (pendingPermission == request) pendingPermission = null;
            }
        });
        layer.addView(web, new FrameLayout.LayoutParams(-1, -1));
        root.addView(layer, new FrameLayout.LayoutParams(-1, -1));
        web.loadUrl(pageUrl);
    }

    private boolean allowsAudioCapture(PermissionRequest request) {
        Uri requestOrigin = request.getOrigin();
        if (requestOrigin == null) return false;
        if (!RemoteVoiceKeyPolicy.portalOwnedPage(requestOrigin.toString(), origin, allowDebugLoopback)) return false;
        String[] resources = request.getResources();
        if (resources == null) return false;
        for (String resource : resources) {
            if (PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(resource)) return true;
        }
        return false;
    }

    boolean isVisible() {
        return visible;
    }

    void show() {
        if (destroyed) return;
        if (visible) {
            web.requestFocus();
            return;
        }
        if (showing) return;
        showing = true;
        previousFocus = activity.getCurrentFocus();
        final int generation = ++captureGeneration;
        int width = activity.getWindow().getDecorView().getWidth();
        int height = activity.getWindow().getDecorView().getHeight();
        if (width <= 0 || height <= 0) {
            reveal(generation);
            return;
        }
        try {
            Bitmap shot = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888);
            PixelCopy.request(activity.getWindow(), shot, result -> {
                if (generation != captureGeneration || destroyed) {
                    shot.recycle();
                    return;
                }
                if (result == PixelCopy.SUCCESS) {
                    Bitmap frost = VoiceBackdropView.frost(shot);
                    shot.recycle();
                    backdrop.setBitmap(frost);
                } else shot.recycle();
                reveal(generation);
            }, new Handler(Looper.getMainLooper()));
        } catch (RuntimeException unsupported) {
            reveal(generation);
        }
    }

    private void reveal(int generation) {
        if (destroyed || generation != captureGeneration) return;
        showing = false;
        layer.setVisibility(View.VISIBLE);
        visible = true;
        web.requestFocus();
    }

    void sendKey(String action, String requestId) {
        if (destroyed) return;
        String script = RemoteVoiceKeyPolicy.parentMessageScript(action, requestId);
        if (script.isEmpty()) return;
        if (!ready) {
            if (pendingScripts.size() >= MAX_PENDING_SCRIPTS) pendingScripts.removeFirst();
            pendingScripts.addLast(script);
            return;
        }
        web.evaluateJavascript(script, null);
    }

    void dismiss() {
        if (destroyed || !visible) return;
        if (ready) {
            // Let the page stop capture and clear its own state through the same
            // path as a local Escape press before hiding the WebView.
            web.evaluateJavascript("window.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape'}));", null);
        }
        hide();
    }

    private void hide() {
        if (destroyed) return;
        captureGeneration++;
        showing = false;
        pendingScripts.clear();
        layer.setVisibility(View.GONE);
        visible = false;
        backdrop.clear();
        InputMethodManager keyboard = (InputMethodManager) activity.getSystemService(Activity.INPUT_METHOD_SERVICE);
        if (keyboard != null && web.getWindowToken() != null) keyboard.hideSoftInputFromWindow(web.getWindowToken(), 0);
        View restore = previousFocus;
        previousFocus = null;
        if (restore != null && restore.getWindowToken() != null) restore.requestFocus();
    }

    boolean onPermissionResult(int requestCode, int[] grantResults) {
        if (requestCode != RECORD_AUDIO_REQUEST) return false;
        PermissionRequest request = pendingPermission;
        pendingPermission = null;
        if (request != null) {
            boolean granted = grantResults != null && grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED;
            if (granted) request.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
            else request.deny();
        }
        return true;
    }

    void destroy() {
        if (destroyed) return;
        destroyed = true;
        if (pendingPermission != null) {
            pendingPermission.deny();
            pendingPermission = null;
        }
        pendingScripts.clear();
        backdrop.clear();
        if (layer.getParent() instanceof FrameLayout) ((FrameLayout) layer.getParent()).removeView(layer);
        web.removeJavascriptInterface("PortalVoiceHost");
        web.stopLoading();
        web.destroy();
    }

    private void markReady() {
        if (destroyed) return;
        // JavascriptInterface is exposed to every frame. Only give the top-level
        // overlay the capability to ask for a launcher action.
        if ((origin + "/?tvVoice=1").equals(web.getUrl())) {
            web.evaluateJavascript("window.portalOpenTvApp = name => window.PortalVoiceHost.openApp('"
                    + launchToken + "', name);", null);
        }
        ready = true;
        while (!pendingScripts.isEmpty()) web.evaluateJavascript(pendingScripts.removeFirst(), null);
    }

    private final class Bridge {
        @JavascriptInterface public void openApp(String token, String key) {
            if (!launchToken.equals(token)) return;
            activity.runOnUiThread(() -> {
                if (destroyed || !visible || !web.hasWindowFocus() || !(origin + "/?tvVoice=1").equals(web.getUrl())) return;
                dismiss();
                activity.openVoiceApplication(key);
            });
        }

        @JavascriptInterface public void ready() {
            activity.runOnUiThread(VoiceOverlayHost.this::markReady);
        }

        @JavascriptInterface public void mode(String mode) {
            activity.runOnUiThread(() -> {
                if (destroyed) return;
                if ("hold".equals(mode)) backdrop.setMode(VoiceBackdropView.Mode.HOLD);
                else if ("sidebar".equals(mode)) backdrop.setMode(VoiceBackdropView.Mode.SIDEBAR);
                else backdrop.setMode(VoiceBackdropView.Mode.NONE);
            });
        }

        @JavascriptInterface public void close() {
            activity.runOnUiThread(VoiceOverlayHost.this::hide);
        }
    }
}
