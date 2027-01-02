package com.vrooli.devicecontrol.capture;

/**
 * Adds delivery-time fields to an already serialized snapshot body.
 *
 * <p>The body is produced by {@code JSONObject.toString()} and contains only
 * stable snapshot fields. Appending numeric fields preserves all serialized
 * accessibility data while avoiding a second parse and serialization of up
 * to 200 semantic nodes for every publication.</p>
 */
final class SemanticSnapshotEnvelope {
    private SemanticSnapshotEnvelope() { }

    static String withDeliveryMetadata(String snapshot, long servedAtUptimeMs, long freshnessMs, long requestID) {
        if (snapshot == null || snapshot.length() < 2 || snapshot.charAt(0) != '{' || snapshot.charAt(snapshot.length() - 1) != '}') {
            return snapshot;
        }
        int objectEnd = snapshot.length() - 1;
        StringBuilder response = new StringBuilder(snapshot.length() + 96);
        response.append(snapshot, 0, objectEnd)
                .append(",\"served_at_uptime_ms\":").append(servedAtUptimeMs)
                .append(",\"freshness_ms\":").append(Math.max(0L, freshnessMs));
        if (requestID > 0L) response.append(",\"request_id\":").append(requestID);
        return response.append('}').toString();
    }
}
