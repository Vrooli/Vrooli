package com.vrooli.portal.tv;

public final class TvAppsMetadataPolicyTest {
    public static void main(String[] args) {
        equal("Portal", TvAppsMetadataPolicy.label("com.vrooli.portal", () -> "  Portal  "),
                "A valid app label is trimmed for stable display and sorting");
        equal("com.example.app", TvAppsMetadataPolicy.label("com.example.app", () -> null),
                "Missing labels fall back to the stable package identity");
        equal("com.example.app", TvAppsMetadataPolicy.label("com.example.app", () -> "  "),
                "Blank labels fall back to the stable package identity");
        equal("com.example.app", TvAppsMetadataPolicy.label("com.example.app", () -> {
            throw new IllegalStateException("package resources disappeared during refresh");
        }), "A package resource failure does not discard the whole TV app catalogue");
        equal(null, TvAppsMetadataPolicy.load(() -> {
            throw new IllegalStateException("optional artwork unavailable");
        }), "A broken artwork lookup is represented as missing artwork");
        equal("", TvAppsMetadataPolicy.text("", () -> {
            throw new IllegalStateException("optional activity metadata unavailable");
        }), "Optional revision metadata has a safe fallback");
        System.out.println("PASS: missing or broken per-package metadata falls back without aborting the TV catalogue");
    }

    private static void equal(Object expected, Object actual, String message) {
        if (expected == null ? actual != null : !expected.equals(actual)) {
            throw new AssertionError(message + ": expected " + expected + ", got " + actual);
        }
    }
}
