package com.vrooli.portal.tv;

import java.util.function.Supplier;

/** Makes optional status reads return a conservative default when stored data is malformed. */
final class StatusValuePolicy {
    static <T> T read(Supplier<T> source, T fallback) {
        try { return source.get(); }
        catch (RuntimeException unavailable) { return fallback; }
    }

    private StatusValuePolicy() {}
}
