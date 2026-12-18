package com.vrooli.portal.tv;

/** Defines the grid edge that must remain reachable from the remote. */
final class CatalogueFocusPolicy {
    private CatalogueFocusPolicy() {}

    static int topRowFocusCount(int itemCount, int columns) {
        if (itemCount <= 0 || columns <= 0) return 0;
        return Math.min(itemCount, columns);
    }
}
