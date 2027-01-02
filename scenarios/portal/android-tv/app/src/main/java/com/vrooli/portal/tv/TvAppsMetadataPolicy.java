package com.vrooli.portal.tv;

import java.util.function.Supplier;

/** Keeps one broken package's optional label/artwork from hiding the TV catalogue. */
final class TvAppsMetadataPolicy {
    static <T> T load(Supplier<T> read) {
        try { return read.get(); }
        catch (RuntimeException unavailable) { return null; }
    }

    static String label(String packageName, Supplier<CharSequence> read) {
        CharSequence label = load(read);
        if (label == null || label.toString().trim().isEmpty()) return packageName;
        return label.toString().trim();
    }

    static String text(String fallback, Supplier<String> read) {
        String value = load(read);
        return value == null ? fallback : value;
    }

    private TvAppsMetadataPolicy() {}
}
