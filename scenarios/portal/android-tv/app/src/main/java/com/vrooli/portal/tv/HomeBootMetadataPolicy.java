package com.vrooli.portal.tv;

import java.util.function.IntSupplier;

/** Optional Android boot metadata must never prevent Home service startup. */
final class HomeBootMetadataPolicy {
    static int read(IntSupplier source) {
        try { return source.getAsInt(); }
        catch (RuntimeException unavailable) { return -1; }
    }

    private HomeBootMetadataPolicy() {}
}
