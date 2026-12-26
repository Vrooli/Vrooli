package com.vrooli.portal.tv;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;

/** Shell/system-only status metadata. No account, Portal, text or mutation surface. */
public final class StatusProvider extends ContentProvider {
    @Override public boolean onCreate() { return true; }
    @Override public Cursor query(Uri uri, String[] projection, String selection, String[] args, String sort) {
        if (!"/state".equals(uri.getPath()) || selection != null || args != null || sort != null) throw new IllegalArgumentException("status_state_only");
        android.content.SharedPreferences p = StatusValuePolicy.read(
                () -> getContext().getSharedPreferences("portal-tv", android.content.Context.MODE_PRIVATE), null);
        MatrixCursor c = new MatrixCursor(new String[]{"key", "value"});
        boolean portalHomeSelected = StatusValuePolicy.read(() -> {
            android.content.Intent homeIntent = new android.content.Intent(android.content.Intent.ACTION_MAIN).addCategory(android.content.Intent.CATEGORY_HOME);
            android.content.pm.ResolveInfo selectedHome = getContext().getPackageManager().resolveActivity(homeIntent, 0);
            return selectedHome != null && selectedHome.activityInfo != null
                    && getContext().getPackageName().equals(selectedHome.activityInfo.packageName);
        }, false);
        boolean requested = booleanValue(p, HomeOverrideService.ENABLED, false);
        boolean allowed = StatusValuePolicy.read(() -> HomeIntegration.overrideAllowed(getContext()), false);
        boolean connected = HomeOverrideService.connected();
        String pauseReason = stringValue(p, "home-override-pause", "none");
        String exitReason = stringValue(p, "process.exit.reason", "unknown");
        long exitAt = longValue(p, "process.exit.timestamp_ms", 0);
        LauncherHealthPolicy.Health health = LauncherHealthPolicy.evaluate(portalHomeSelected, requested, allowed,
                connected, pauseReason, exitReason, exitAt, System.currentTimeMillis());
        c.addRow(new Object[]{"home.selected", Boolean.toString(portalHomeSelected)});
        c.addRow(new Object[]{"home.active", Boolean.toString(portalHomeSelected || (requested && connected))});
        c.addRow(new Object[]{"home.health", health.state});
        c.addRow(new Object[]{"home.alert", Boolean.toString(health.alert)});
        c.addRow(new Object[]{"launcher.foreground", Boolean.toString(booleanValue(p, "launcher.foreground", false))});
        c.addRow(new Object[]{"launcher.last_resumed_at_ms", Long.toString(longValue(p, "launcher.last_resumed_at_ms", 0))});
        c.addRow(new Object[]{"launcher.last_paused_at_ms", Long.toString(longValue(p, "launcher.last_paused_at_ms", 0))});
        c.addRow(new Object[]{"home.requested", Boolean.toString(requested)});
        c.addRow(new Object[]{"home.allowed", Boolean.toString(allowed)});
        c.addRow(new Object[]{"home.connected", Boolean.toString(connected)});
        c.addRow(new Object[]{"home.foreground", Boolean.toString(HomeOverrideService.foreground())});
        c.addRow(new Object[]{"home.pause_reason", pauseReason});
        c.addRow(new Object[]{"home.last_failure_at_ms", Long.toString(longValue(p, "home-override-last-failure-at-ms", 0))});
        c.addRow(new Object[]{"home.retry_at_ms", Long.toString(longValue(p, "home-override-retry-at-ms", 0))});
        c.addRow(new Object[]{"home.previous", stringValue(p, "previous-home", "unknown")});
        c.addRow(new Object[]{"home.last_stock_class", HomeOverrideService.lastStockClass()});
        c.addRow(new Object[]{"home.boot_seen", Integer.toString(intValue(p, "home-override-boot", -1))});
        c.addRow(new Object[]{"home.broadcast_boot", Integer.toString(intValue(p, "home-override-broadcast-boot", -1))});
        c.addRow(new Object[]{"home.broadcast_state", stringValue(p, "home-override-broadcast-state", "unknown")});
        c.addRow(new Object[]{"home.broadcast_time_ms", Long.toString(longValue(p, "home-override-broadcast-time", 0))});
        c.addRow(new Object[]{"home.connected_boot", Integer.toString(intValue(p, "home-override-connected-boot", -1))});
        c.addRow(new Object[]{"home.last_event", stringValue(p, "home-override-last-event", "unknown")});
        c.addRow(new Object[]{"home.last_event_time_ms", Long.toString(longValue(p, "home-override-last-event-time", 0))});
        c.addRow(new Object[]{"process.started_at_ms", Long.toString(longValue(p, "process.started_at_ms", 0))});
        c.addRow(new Object[]{"process.started_boot_count", Integer.toString(intValue(p, "process.started_boot_count", -1))});
        c.addRow(new Object[]{"process.build_version_code", Integer.toString(intValue(p, "process.build_version_code", -1))});
        c.addRow(new Object[]{"process.build_version_name", stringValue(p, "process.build_version_name", "unknown")});
        c.addRow(new Object[]{"process.exit.history_state", stringValue(p, "process.exit.state", "unrecorded")});
        c.addRow(new Object[]{"process.exit.history_reason", stringValue(p, "process.exit.reason", "unknown")});
        c.addRow(new Object[]{"process.exit.history_reason_code", Integer.toString(intValue(p, "process.exit.reason_code", -1))});
        c.addRow(new Object[]{"process.exit.history_status", Integer.toString(intValue(p, "process.exit.status", -1))});
        c.addRow(new Object[]{"process.exit.history_importance", Integer.toString(intValue(p, "process.exit.importance", -1))});
        c.addRow(new Object[]{"process.exit.history_timestamp_ms", Long.toString(longValue(p, "process.exit.timestamp_ms", 0))});
        c.addRow(new Object[]{"process.exit.history_observed_at_ms", Long.toString(longValue(p, "process.exit.observed_at_ms", 0))});
        c.addRow(new Object[]{"process.crash.class", stringValue(p, "process.crash.class", "none")});
        c.addRow(new Object[]{"process.crash.thread", stringValue(p, "process.crash.thread", "none")});
        c.addRow(new Object[]{"process.crash.stack_hash", stringValue(p, "process.crash.stack_hash", "none")});
        c.addRow(new Object[]{"process.crash.at_ms", Long.toString(longValue(p, "process.crash.at_ms", 0))});
        for (java.util.Map.Entry<String, String> metric : UiTimings.snapshot().entrySet()) c.addRow(new Object[]{metric.getKey(), metric.getValue()});
        return c;
    }
    private static boolean booleanValue(android.content.SharedPreferences p, String key, boolean fallback) {
        return StatusValuePolicy.read(() -> p.getBoolean(key, fallback), fallback);
    }
    private static int intValue(android.content.SharedPreferences p, String key, int fallback) {
        return StatusValuePolicy.read(() -> p.getInt(key, fallback), fallback);
    }
    private static long longValue(android.content.SharedPreferences p, String key, long fallback) {
        return StatusValuePolicy.read(() -> p.getLong(key, fallback), fallback);
    }
    private static String stringValue(android.content.SharedPreferences p, String key, String fallback) {
        return StatusValuePolicy.read(() -> p.getString(key, fallback), fallback);
    }
    @Override public String getType(Uri uri) { return "vnd.android.cursor.dir/vnd.vrooli.status"; }
    @Override public Uri insert(Uri uri, ContentValues values) { throw new UnsupportedOperationException("read_only"); }
    @Override public int update(Uri uri, ContentValues values, String selection, String[] args) { throw new UnsupportedOperationException("read_only"); }
    @Override public int delete(Uri uri, String selection, String[] args) { throw new UnsupportedOperationException("read_only"); }
}
