package com.vrooli.portal.tv;

public final class ProcessDiagnosticsPolicyTest {
    public static void main(String[] args) {
        equal(123L, ProcessDiagnosticsPolicy.previousStart(() -> 123L), "valid prior-start time is retained");
        equal(0L, ProcessDiagnosticsPolicy.previousStart(() -> { throw new IllegalStateException("bad preference type"); }),
                "corrupt diagnostics preferences never block startup");
        ProcessDiagnosticsPolicy.ExitSummary anr = ProcessDiagnosticsPolicy.observed("anr", 6, 0, 100, 1234);
        equal("observed", anr.state, "known prior exit is observed");
        equal("anr", anr.reason, "ANR is typed");
        equal(6, anr.reasonCode, "platform reason code is retained");
        equal(1234L, anr.timestampMs, "exit timestamp is retained");

        ProcessDiagnosticsPolicy.ExitSummary crash = ProcessDiagnosticsPolicy.observed("crash", 4, 9, 200, 4321);
        equal("crash", crash.reason, "Java crash is typed");
        equal(9, crash.status, "exit status is retained separately");

        ProcessDiagnosticsPolicy.ExitSummary unknown = ProcessDiagnosticsPolicy.observed("future_reason", 99, 0, 100, 5555);
        equal("unknown", unknown.reason, "unknown platform reasons remain unknown");
        equal("observed", unknown.state, "unknown reason still preserves that an exit was observed");

        ProcessDiagnosticsPolicy.ExitSummary noTimestamp = ProcessDiagnosticsPolicy.observed("anr", 6, 0, 100, 0);
        equal("unknown", noTimestamp.state, "invalid timestamps cannot look like observed history");
        equal("unsupported_api", ProcessDiagnosticsPolicy.unavailable("unsupported_api").state,
                "unsupported OS history is distinct from no prior crash");
    }

    private static void equal(Object expected, Object actual, String message) {
        if (expected == null ? actual != null : !expected.equals(actual)) {
            throw new AssertionError(message + ": expected " + expected + ", got " + actual);
        }
    }
}
