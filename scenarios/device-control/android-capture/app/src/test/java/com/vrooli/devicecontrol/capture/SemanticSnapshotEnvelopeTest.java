package com.vrooli.devicecontrol.capture;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import java.util.Arrays;
import java.util.Random;
import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

public final class SemanticSnapshotEnvelopeTest {
    @Test public void appendsFreshnessWithoutChangingTheSnapshotBody() throws Exception {
        JSONObject body = new JSONObject();
        body.put("kind", "semantic_snapshot");
        body.put("change_id", 7L);
        body.put("observed_at_uptime_ms", 1200L);
        body.put("package_name", "com.example.app");
        body.put("truncated", false);
        JSONArray elements = new JSONArray();
        elements.put(new JSONObject().put("text", "A \"quoted\" label\nwith newline").put("editable", false));
        elements.put(new JSONObject().put("text", "").put("editable", true).put("text_redacted", true));
        body.put("elements", elements);

        String snapshot = body.toString();
        String actual = SemanticSnapshotEnvelope.withDeliveryMetadata(snapshot, 1250L, 50L, 91L);
        JSONObject delivered = new JSONObject(actual);

        assertEquals(body.getString("kind"), delivered.getString("kind"));
        assertEquals(body.getLong("change_id"), delivered.getLong("change_id"));
        assertEquals(body.getLong("observed_at_uptime_ms"), delivered.getLong("observed_at_uptime_ms"));
        assertEquals(body.getString("package_name"), delivered.getString("package_name"));
        assertEquals(body.getBoolean("truncated"), delivered.getBoolean("truncated"));
        assertEquals(elements.toString(), delivered.getJSONArray("elements").toString());
        assertEquals(1250L, delivered.getLong("served_at_uptime_ms"));
        assertEquals(50L, delivered.getLong("freshness_ms"));
        assertEquals(91L, delivered.getLong("request_id"));
    }

    @Test public void ordinaryPublishOmitsRequestIDAndClampsNegativeFreshness() throws Exception {
        String actual = SemanticSnapshotEnvelope.withDeliveryMetadata("{\"kind\":\"semantic_snapshot\"}", 10L, -4L, 0L);
        JSONObject delivered = new JSONObject(actual);
        assertEquals(10L, delivered.getLong("served_at_uptime_ms"));
        assertEquals(0L, delivered.getLong("freshness_ms"));
        assertFalse(delivered.has("request_id"));
    }

    @Test public void malformedBodyIsReturnedUnchangedLikeTheOldFallback() {
        for (String snapshot : Arrays.asList("", "null", "[1,2]")) {
            assertEquals(snapshot, SemanticSnapshotEnvelope.withDeliveryMetadata(snapshot, 5L, 0L, 0L));
        }
        assertEquals(null, SemanticSnapshotEnvelope.withDeliveryMetadata(null, 5L, 0L, 0L));
    }

    /**
     * Host-only microprofile of the exact old JSONObject parse/mutate/stringify
     * work versus the production envelope append. No device timing is implied.
     */
    @Test public void profileDeliveryMetadataForMaximumBoundedSnapshot() throws Exception {
        String snapshot = maximumSnapshot();
        final int warmup = 80;
        final int samples = 201;
        long[] oldNanos = new long[samples];
        long[] newNanos = new long[samples];
        for (int i = 0; i < warmup; i++) {
            legacy(snapshot, 9000L + i, 10L, 0L);
            SemanticSnapshotEnvelope.withDeliveryMetadata(snapshot, 9000L + i, 10L, 0L);
        }
        for (int i = 0; i < samples; i++) {
            long servedAt = 12000L + i;
            long started = System.nanoTime();
            String oldResult = legacy(snapshot, servedAt, 10L, 0L);
            oldNanos[i] = System.nanoTime() - started;
            started = System.nanoTime();
            String newResult = SemanticSnapshotEnvelope.withDeliveryMetadata(snapshot, servedAt, 10L, 0L);
            newNanos[i] = System.nanoTime() - started;
            JSONObject oldJson = new JSONObject(oldResult);
            JSONObject newJson = new JSONObject(newResult);
            assertEquals(oldJson.getLong("served_at_uptime_ms"), newJson.getLong("served_at_uptime_ms"));
            assertEquals(oldJson.getLong("freshness_ms"), newJson.getLong("freshness_ms"));
            assertEquals(oldJson.getJSONArray("elements").toString(), newJson.getJSONArray("elements").toString());
        }
        Arrays.sort(oldNanos);
        Arrays.sort(newNanos);
        System.out.println("semantic delivery envelope host microprofile (200 nodes, " + samples + " paired samples): old p50=" + oldNanos[samples / 2] / 1000 + "us, append p50=" + newNanos[samples / 2] / 1000 + "us, payload bytes=" + snapshot.length());
        assertTrue(snapshot.length() > 20000);
    }

    private static String legacy(String snapshot, long servedAt, long freshness, long requestID) throws Exception {
        JSONObject response = new JSONObject(snapshot);
        response.put("served_at_uptime_ms", servedAt);
        response.put("freshness_ms", Math.max(0L, freshness));
        if (requestID > 0L) response.put("request_id", requestID);
        return response.toString();
    }

    private static String maximumSnapshot() throws Exception {
        JSONObject body = new JSONObject();
        body.put("kind", "semantic_snapshot");
        body.put("change_id", 1000L);
        body.put("observed_at_uptime_ms", 12000L);
        body.put("package_name", "com.example.large.ui");
        body.put("truncated", false);
        JSONArray elements = new JSONArray();
        Random random = new Random(17L);
        for (int i = 0; i < 200; i++) {
            JSONObject element = new JSONObject();
            element.put("resource_id", "com.example.large:id/control_" + i);
            element.put("class", "android.widget.TextView");
            element.put("text", "Navigation control " + i + " value " + random.nextInt(100000));
            element.put("description", "Accessible control for menu item " + i);
            element.put("text_redacted", false);
            element.put("editable", false);
            element.put("clickable", i % 3 == 0);
            element.put("focusable", i % 2 == 0);
            element.put("focused", i == 75);
            element.put("selected", i == 75);
            element.put("checkable", false);
            element.put("checked", false);
            element.put("scrollable", i == 199);
            element.put("enabled", true);
            element.put("bounds", new JSONArray().put(i).put(i + 1).put(i + 40).put(i + 30));
            elements.put(element);
        }
        body.put("elements", elements);
        return body.toString();
    }
}
