package com.vrooli.portal.tv;

public final class HomeBootMetadataPolicyTest {
    public static void main(String[] args) {
        if (HomeBootMetadataPolicy.read(() -> 12) != 12) throw new AssertionError("available boot count must be preserved");
        if (HomeBootMetadataPolicy.read(() -> { throw new IllegalStateException("metadata unavailable"); }) != -1) {
            throw new AssertionError("optional metadata failures must become the unavailable sentinel");
        }
        if (HomeOverridePolicy.startForBoot(-1, 2)) throw new AssertionError("unknown boot count must not trigger boot recovery");
        int corruptSavedBoot = HomeBootMetadataPolicy.read(() -> { throw new ClassCastException("corrupt saved boot count"); });
        if (!HomeOverridePolicy.startForBoot(12, corruptSavedBoot)) throw new AssertionError("corrupt saved metadata must be treated as unknown, not disable recovery");
        System.out.println("PASS: unavailable boot metadata cannot disable Home override or look like a new boot");
    }
}
