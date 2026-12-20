package com.vrooli.portal.tv;

public final class LauncherHealthPolicyTest {
    public static void main(String[] args) {
        long now = 10_000_000L;
        equal("healthy", LauncherHealthPolicy.evaluate(true, true, true, true, "none", "none", 0, now).state);
        equal(false, LauncherHealthPolicy.evaluate(true, true, true, true, "none", "none", 0, now).alert);
        equal("fallback", LauncherHealthPolicy.evaluate(false, false, false, false, "none", "none", 0, now).state);
        equal(true, LauncherHealthPolicy.evaluate(false, false, false, false, "none", "none", 0, now).alert);
        equal("permission_needed", LauncherHealthPolicy.evaluate(false, true, false, false, "start-SecurityException", "none", 0, now).state);
        equal("disconnected", LauncherHealthPolicy.evaluate(false, true, true, false, "none", "none", 0, now).state);
        equal("paused", LauncherHealthPolicy.evaluate(false, true, true, true, "routing-burst", "none", 0, now).state);
        equal("recovered", LauncherHealthPolicy.evaluate(true, true, true, true, "none", "crash", now - 60_000, now).state);
        equal(true, LauncherHealthPolicy.evaluate(true, true, true, true, "none", "anr", now - 60_000, now).alert);
        equal("healthy", LauncherHealthPolicy.evaluate(true, true, true, true, "none", "crash", now - LauncherHealthPolicy.RECENT_CRASH_MS - 1, now).state);
        System.out.println("PASS: launcher health makes fallback, permission, crash and recovery states discoverable early");
    }

    private static void equal(Object expected, Object actual) {
        if (expected == null ? actual != null : !expected.equals(actual)) {
            throw new AssertionError("expected " + expected + ", got " + actual);
        }
    }
}
