package com.vrooli.portal.tv;

public final class StatusValuePolicyTest {
    public static void main(String[] args) {
        equal("ready", StatusValuePolicy.read(() -> "ready", "unknown"));
        equal("unknown", StatusValuePolicy.read(() -> { throw new ClassCastException("wrong preference type"); }, "unknown"));
        equal(0L, StatusValuePolicy.read(() -> { throw new IllegalStateException("preferences unavailable"); }, 0L));
        System.out.println("PASS: malformed optional status values return safe defaults");
    }

    private static void equal(Object expected, Object actual) {
        if (expected == null ? actual != null : !expected.equals(actual)) {
            throw new AssertionError("expected " + expected + ", got " + actual);
        }
    }
}
