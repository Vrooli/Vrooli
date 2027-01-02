package com.vrooli.portal.tv;

public final class HomeOverrideRecoveryPolicyTest {
    public static void main(String[] args) {
        equal("none", HomeOverrideRecoveryPolicy.code(""));
        equal("redirect_safety_pause", HomeOverrideRecoveryPolicy.code("routing-burst-limit"));
        equal("service_connect_failed", HomeOverrideRecoveryPolicy.code("connect-IllegalStateException"));
        equal("IllegalStateException", HomeOverrideRecoveryPolicy.causeType("connect-IllegalStateException"));
        equal("", HomeOverrideRecoveryPolicy.message(""));
        equal(true, HomeOverrideRecoveryPolicy.message("routing-burst-limit").contains("reconnect"));
        equal(true, HomeOverrideRecoveryPolicy.message("unknown-code").contains("unclassified"));
        equal(15000L, HomeOverrideRecoveryPolicy.retryDelayMs("routing-burst-limit", 0));
        equal(2000L, HomeOverrideRecoveryPolicy.retryDelayMs("launch-IllegalStateException", 0));
        equal(30000L, HomeOverrideRecoveryPolicy.retryDelayMs("launch-IllegalStateException", 99));
        System.out.println("PASS: Home override failures map to stable diagnostics, bounded retries and recovery guidance");
    }

    private static void equal(Object expected, Object actual) {
        if (expected == null ? actual != null : !expected.equals(actual)) {
            throw new AssertionError("expected " + expected + ", got " + actual);
        }
    }
}
