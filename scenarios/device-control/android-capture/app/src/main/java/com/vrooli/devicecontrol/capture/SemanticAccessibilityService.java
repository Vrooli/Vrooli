package com.vrooli.devicecontrol.capture;

import android.accessibilityservice.AccessibilityService;
import android.graphics.Rect;
import android.os.Handler;
import android.os.Looper;
import android.os.Process;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;

import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.net.Credentials;
import org.json.JSONArray;
import org.json.JSONObject;

import java.io.BufferedWriter;
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.io.OutputStreamWriter;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayDeque;
import java.util.Collections;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Publishes changed, redacted accessibility snapshots over a local abstract
 * socket. It stores no screen content on disk and accepts only Android shell
 * peers, which is the identity used by an ADB-forwarded host connection.
 * Android requires the owner to enable this service explicitly in Settings.
 */
public final class SemanticAccessibilityService extends AccessibilityService {
    static final String SOCKET_NAME = "device-control-semantic-v1";
    private static final int MAX_NODES = 200;
    private static final int MAX_DEPTH = 24;
    private static final int MAX_LABEL_CHARS = 160;
    private static final char[] HEX = "0123456789abcdef".toCharArray();

    private final AtomicBoolean stopping = new AtomicBoolean(false);
    private final Set<LocalSocket> clients = Collections.newSetFromMap(new ConcurrentHashMap<>());
    private volatile Handler mainHandler;
    private volatile LocalServerSocket server;
    private volatile String latest = "";
    private volatile String lastFingerprint = "";
    private volatile long changeID;
    private volatile long latestObservedUptimeMs;
    private volatile long successfulSampleID;

    @Override public void onServiceConnected() {
        super.onServiceConnected();
        stopping.set(false);
        mainHandler = new Handler(Looper.getMainLooper());
        Thread thread = new Thread(this::serve, "device-control-semantic-socket");
        thread.setDaemon(true);
        thread.start();
    }

    @Override public void onAccessibilityEvent(AccessibilityEvent event) {
        if (event == null || stopping.get() || clients.isEmpty()) return;
        AccessibilityNodeInfo root = getRootInActiveWindow();
        if (root == null) return;
        CharSequence rootPackage = root.getPackageName();
        String activePackage = rootPackage == null ? "" : rootPackage.toString();
        JSONArray nodes = new JSONArray();
        boolean truncated = false;
        ArrayDeque<NodeDepth> pending = new ArrayDeque<>();
        pending.add(new NodeDepth(root, 0));
        int visited = 0;
        while (!pending.isEmpty()) {
            NodeDepth item = pending.removeFirst();
            AccessibilityNodeInfo node = item.node;
            if (++visited > MAX_NODES) {
                truncated = true;
                node.recycle();
                break;
            }
            nodes.put(encode(node));
            if (item.depth < MAX_DEPTH) {
                int children = node.getChildCount();
                int i = 0;
                for (; i < children && pending.size() + visited < MAX_NODES; i++) {
                    AccessibilityNodeInfo child = node.getChild(i);
                    if (child != null) pending.addLast(new NodeDepth(child, item.depth + 1));
                }
                if (i < children) truncated = true;
            } else if (node.getChildCount() > 0) {
                truncated = true;
            }
            node.recycle();
        }
        while (!pending.isEmpty()) pending.removeFirst().node.recycle();
        String packageName = activePackage;
        String fingerprint = sha256(packageName + "|" + nodes.toString() + "|" + truncated);
        long observedAt = android.os.SystemClock.uptimeMillis();
        latestObservedUptimeMs = observedAt;
        successfulSampleID++;
        if (fingerprint.equals(lastFingerprint)) {
            if (!latest.isEmpty()) publish(latestForClient());
            return;
        }
        lastFingerprint = fingerprint;
        JSONObject body = new JSONObject();
        try {
            body.put("kind", "semantic_snapshot");
            body.put("change_id", ++changeID);
            body.put("observed_at_uptime_ms", observedAt);
            body.put("package_name", packageName);
            body.put("truncated", truncated);
            body.put("elements", nodes);
        } catch (Exception ignored) { return; }
        latest = body.toString();
        publish(latestForClient());
    }

    private JSONObject encode(AccessibilityNodeInfo node) {
        JSONObject out = new JSONObject();
        boolean editable = node.isPassword() || node.isEditable();
        Rect bounds = new Rect();
        node.getBoundsInScreen(bounds);
        try {
            out.put("resource_id", clip(node.getViewIdResourceName()));
            out.put("class", clip(node.getClassName() == null ? "" : node.getClassName().toString()));
            out.put("text", editable ? "" : clip(node.getText() == null ? "" : node.getText().toString()));
            out.put("description", editable ? "" : clip(node.getContentDescription() == null ? "" : node.getContentDescription().toString()));
            out.put("text_redacted", editable && ((node.getText() != null && node.getText().length() > 0) || node.getContentDescription() != null));
            out.put("editable", editable);
            out.put("clickable", node.isClickable());
            out.put("focusable", node.isFocusable());
            out.put("focused", node.isFocused());
            out.put("selected", node.isSelected());
            out.put("checkable", node.isCheckable());
            out.put("checked", node.isChecked());
            out.put("scrollable", node.isScrollable());
            out.put("enabled", node.isEnabled());
            JSONArray rect = new JSONArray();
            rect.put(bounds.left).put(bounds.top).put(bounds.right).put(bounds.bottom);
            out.put("bounds", rect);
        } catch (Exception ignored) { }
        return out;
    }

    private void serve() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND);
        try (LocalServerSocket listener = new LocalServerSocket(SOCKET_NAME)) {
            server = listener;
            while (!stopping.get()) {
                LocalSocket client = listener.accept();
                if (!isHostPeer(client)) {
                    try { client.close(); } catch (Exception ignored) { }
                    continue;
                }
                clients.add(client);
                watchClient(client);
                requestCurrentSnapshot(0L);
            }
        } catch (Exception ignored) {
            // A stale socket name or disabled service leaves the fast path
            // unavailable; the caller uses the existing bounded dump route.
        } finally {
            server = null;
        }
    }

    private void requestCurrentSnapshot(long requestID) {
        Handler handler = mainHandler;
        if (handler == null) return;
        handler.post(() -> {
            long sampleBefore = successfulSampleID;
            AccessibilityEvent refresh = AccessibilityEvent.obtain(AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
            onAccessibilityEvent(refresh);
            refresh.recycle();
            if (requestID > 0L && successfulSampleID != sampleBefore) {
                String response = latestForClient(requestID);
                if (!response.isEmpty()) publish(response);
            }
        });
    }

    private String latestForClient() {
        return latestForClient(0L);
    }

    private String latestForClient(long requestID) {
        String snapshot = latest;
        long sampledAt = latestObservedUptimeMs;
        if (snapshot.isEmpty() || sampledAt <= 0L) return "";
        long servedAt = android.os.SystemClock.uptimeMillis();
        return SemanticSnapshotEnvelope.withDeliveryMetadata(snapshot, servedAt, Math.max(0L, servedAt - sampledAt), requestID);
    }

    private boolean isHostPeer(LocalSocket socket) {
        try {
            Credentials credentials = socket.getPeerCredentials();
            int uid = credentials.getUid();
            return uid == 2000 || uid == 0;
        } catch (Exception ignored) { return false; }
    }

    private void publish(String payload) {
        for (LocalSocket client : clients) write(client, payload);
    }

    private void write(LocalSocket client, String payload) {
        synchronized (client) {
            try {
                BufferedWriter writer = new BufferedWriter(new OutputStreamWriter(client.getOutputStream(), StandardCharsets.UTF_8));
                writer.write(payload);
                writer.newLine();
                writer.flush();
            } catch (Exception failure) {
                clients.remove(client);
                try { client.close(); } catch (Exception ignored) { }
            }
        }
    }

    private void watchClient(LocalSocket client) {
        Thread watcher = new Thread(() -> {
            try (BufferedReader reader = new BufferedReader(new InputStreamReader(client.getInputStream(), StandardCharsets.UTF_8))) {
                String command;
                while ((command = reader.readLine()) != null) {
                    if ("snapshot".equals(command)) {
                        requestCurrentSnapshot(0L);
                    } else if (command.startsWith("snapshot ")) {
                        try {
                            long requestID = Long.parseLong(command.substring("snapshot ".length()).trim());
                            if (requestID > 0L) requestCurrentSnapshot(requestID);
                        } catch (NumberFormatException ignored) { }
                    }
                }
            } catch (Exception ignored) { }
            clients.remove(client);
            try { client.close(); } catch (Exception ignored) { }
            if (clients.isEmpty()) clearSnapshot();
        }, "device-control-semantic-client");
        watcher.setDaemon(true);
        watcher.start();
    }

    private static String clip(String value) {
        if (value == null) return "";
        return value.length() <= MAX_LABEL_CHARS ? value : value.substring(0, MAX_LABEL_CHARS);
    }

    private static String sha256(String value) {
        try {
            byte[] bytes = MessageDigest.getInstance("SHA-256").digest(value.getBytes(StandardCharsets.UTF_8));
            StringBuilder result = new StringBuilder(bytes.length * 2);
            for (byte item : bytes) {
                int valueByte = item & 0xff;
                result.append(HEX[valueByte >>> 4]).append(HEX[valueByte & 0x0f]);
            }
            return result.toString();
        } catch (Exception ignored) { return value; }
    }

    @Override public void onInterrupt() { }

    @Override public boolean onUnbind(android.content.Intent intent) {
        stopService();
        return super.onUnbind(intent);
    }

    @Override public void onDestroy() {
        stopService();
        super.onDestroy();
    }

    private void stopService() {
        if (!stopping.compareAndSet(false, true)) return;
        LocalServerSocket current = server;
        if (current != null) try { current.close(); } catch (Exception ignored) { }
        for (LocalSocket client : clients) try { client.close(); } catch (Exception ignored) { }
        clients.clear();
        clearSnapshot();
    }

    private void clearSnapshot() {
        latest = "";
        lastFingerprint = "";
        latestObservedUptimeMs = 0L;
    }

    private static final class NodeDepth {
        final AccessibilityNodeInfo node;
        final int depth;
        NodeDepth(AccessibilityNodeInfo node, int depth) { this.node = node; this.depth = depth; }
    }
}
