package com.vrooli.portal.tv;

import android.app.ActivityManager;
import android.app.ApplicationExitInfo;
import android.content.Context;
import android.content.SharedPreferences;
import android.os.Build;
import android.provider.Settings;

import java.util.Comparator;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** Persists non-sensitive boot/build identity and the latest typed prior exit. */
final class ProcessDiagnostics {
    private static final String PREFS = "portal-tv";
    private static final String PREFIX = "process.exit.";
    private static final ExecutorService WORKER = Executors.newSingleThreadExecutor();

    static void recordStartup(Context context) {
        Context app = context.getApplicationContext();
        SharedPreferences preferences = app.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        long previousStart = ProcessDiagnosticsPolicy.previousStart(() -> preferences.getLong("process.started_at_ms", 0));
        long now = System.currentTimeMillis();
        try {
            preferences.edit()
                    .putLong("process.started_at_ms", now)
                    .putInt("process.build_version_code", BuildConfig.VERSION_CODE)
                    .putString("process.build_version_name", BuildConfig.VERSION_NAME)
                    .apply();
        } catch (RuntimeException unavailable) {
            android.util.Log.w("PortalTV", "Process startup marker could not be saved (" + unavailable.getClass().getSimpleName() + ")");
        }
        try { WORKER.execute(() -> recordPriorExit(app, previousStart, now)); }
        catch (RuntimeException unavailable) {
            android.util.Log.w("PortalTV", "Process exit history could not be scheduled (" + unavailable.getClass().getSimpleName() + ")");
        }
    }

    private static void recordPriorExit(Context context, long previousStart, long now) {
        SharedPreferences preferences = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        int boot = readBootCount(context);
        ProcessDiagnosticsPolicy.ExitSummary exit = previousStart <= 0
                ? ProcessDiagnosticsPolicy.unavailable("no_prior_start")
                : readLatestExit(context, previousStart);
        android.content.SharedPreferences.Editor editor = preferences.edit()
                .putInt("process.started_boot_count", boot)
                .putString(PREFIX + "state", exit.state)
                .putString(PREFIX + "reason", exit.reason)
                .putInt(PREFIX + "reason_code", exit.reasonCode)
                .putInt(PREFIX + "status", exit.status)
                .putInt(PREFIX + "importance", exit.importance)
                .putLong(PREFIX + "timestamp_ms", exit.timestampMs)
                .putLong(PREFIX + "observed_at_ms", now);
        if (!"crash".equals(exit.reason) && !"native_crash".equals(exit.reason) && !"anr".equals(exit.reason)) {
            editor.remove("process.crash.class").remove("process.crash.thread")
                    .remove("process.crash.stack_hash").remove("process.crash.at_ms");
        }
        editor.apply();
    }

    /** Diagnostics must never prevent Portal from starting when boot metadata is unavailable. */
    private static int readBootCount(Context context) {
        try { return Settings.Global.getInt(context.getContentResolver(), Settings.Global.BOOT_COUNT, -1); }
        catch (RuntimeException unavailable) { return -1; }
    }

    private static ProcessDiagnosticsPolicy.ExitSummary readLatestExit(Context context, long previousStart) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return ProcessDiagnosticsPolicy.unavailable("unsupported_api");
        try {
            ActivityManager manager = context.getSystemService(ActivityManager.class);
            if (manager == null) return ProcessDiagnosticsPolicy.unavailable("unavailable");
            List<ApplicationExitInfo> exits = manager.getHistoricalProcessExitReasons(context.getPackageName(), 0, 16);
            if (exits == null || exits.isEmpty()) return ProcessDiagnosticsPolicy.unavailable("no_history_returned");
            ApplicationExitInfo latest = exits.stream().filter(exit -> exit.getTimestamp() >= previousStart)
                    .max(Comparator.comparingLong(ApplicationExitInfo::getTimestamp)).orElse(null);
            if (latest == null) return ProcessDiagnosticsPolicy.unavailable("no_history_returned");
            return ProcessDiagnosticsPolicy.observed(reasonName(latest.getReason()), latest.getReason(), latest.getStatus(), latest.getImportance(), latest.getTimestamp());
        } catch (RuntimeException unavailable) {
            return ProcessDiagnosticsPolicy.unavailable("query_failed");
        }
    }

    private static String reasonName(int reason) {
        switch (reason) {
            case ApplicationExitInfo.REASON_CRASH: return "crash";
            case ApplicationExitInfo.REASON_CRASH_NATIVE: return "native_crash";
            case ApplicationExitInfo.REASON_ANR: return "anr";
            case ApplicationExitInfo.REASON_LOW_MEMORY: return "low_memory";
            case ApplicationExitInfo.REASON_EXCESSIVE_RESOURCE_USAGE: return "excessive_resource";
            case ApplicationExitInfo.REASON_INITIALIZATION_FAILURE: return "initialization_failure";
            case ApplicationExitInfo.REASON_PERMISSION_CHANGE: return "permission_change";
            case ApplicationExitInfo.REASON_USER_REQUESTED: return "user_requested";
            case ApplicationExitInfo.REASON_USER_STOPPED: return "user_stopped";
            case ApplicationExitInfo.REASON_DEPENDENCY_DIED: return "dependency_died";
            case ApplicationExitInfo.REASON_SIGNALED: return "signaled";
            case ApplicationExitInfo.REASON_EXIT_SELF: return "exit_self";
            case ApplicationExitInfo.REASON_OTHER: return "other";
            default: return "unknown";
        }
    }

    private ProcessDiagnostics() {}
}
