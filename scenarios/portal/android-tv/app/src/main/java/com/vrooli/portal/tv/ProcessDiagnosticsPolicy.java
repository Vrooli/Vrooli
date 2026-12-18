package com.vrooli.portal.tv;

import java.util.function.LongSupplier;

/** Stable, typed labels for Android process-exit history. No exception text is retained. */
final class ProcessDiagnosticsPolicy {
    static final class ExitSummary {
        final String state;
        final String reason;
        final int reasonCode;
        final int status;
        final int importance;
        final long timestampMs;

        ExitSummary(String state, String reason, int reasonCode, int status, int importance, long timestampMs) {
            this.state = state; this.reason = reason; this.reasonCode = reasonCode;
            this.status = status; this.importance = importance; this.timestampMs = timestampMs;
        }
    }

    static ExitSummary observed(String platformReason, int reasonCode, int status, int importance, long timestampMs) {
        if (timestampMs <= 0) return new ExitSummary("unknown", "unknown", reasonCode, status, importance, 0);
        return new ExitSummary("observed", classify(platformReason), reasonCode, status, importance, timestampMs);
    }

    static ExitSummary unavailable(String state) {
        return new ExitSummary(state, "unknown", -1, -1, -1, 0);
    }

    static long previousStart(LongSupplier read) {
        try { return Math.max(0, read.getAsLong()); }
        catch (RuntimeException unavailable) { return 0; }
    }

    static String classify(String reason) {
        if (reason == null) return "unknown";
        switch (reason) {
            case "crash": case "native_crash": case "anr": case "low_memory":
            case "excessive_resource": case "initialization_failure": case "permission_change":
            case "user_requested": case "user_stopped": case "dependency_died":
            case "signaled": case "exit_self": case "other":
                return reason;
            default: return "unknown";
        }
    }

    private ProcessDiagnosticsPolicy() {}
}
