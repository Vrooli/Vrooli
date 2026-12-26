package com.vrooli.portal.tv;

import java.util.*;

public final class CatalogueWindowTest {
    private static void equal(Object expected, Object actual, String message) {
        if (!Objects.equals(expected, actual)) throw new AssertionError(message + ": expected " + expected + ", got " + actual);
    }
    public static void main(String[] args) {
        equal(0, CatalogueFocusPolicy.topRowFocusCount(0, 3), "An empty result has no grid focus edge");
        equal(1, CatalogueFocusPolicy.topRowFocusCount(1, 3), "A partial row has one focus edge");
        equal(3, CatalogueFocusPolicy.topRowFocusCount(137, 3), "Only the visible top row links upward");
        equal(0, CatalogueFocusPolicy.topRowFocusCount(3, 0), "A grid without columns has no focus edge");
        for (int count : new int[]{0, 1, 59, 60, 61, 90, 129, 512}) {
            CatalogueWindow window = new CatalogueWindow(count, -1);
            List<Integer> rendered = new ArrayList<>();
            while (true) {
                for (int i = rendered.size(); i < window.end(); i++) rendered.add(i);
                if (!window.hasMore()) break;
                int before = window.end();
                window.append();
                if (window.end() <= before) throw new AssertionError("Scrolling must make progress");
            }
            List<Integer> expected = new ArrayList<>(); for (int i = 0; i < count; i++) expected.add(i);
            equal(expected, rendered, "Every catalogue entry is reachable once and in order for " + count + " apps");
            equal(count, window.append(), "Further bottom events cannot overrun catalogue");
        }
        CatalogueWindow large = new CatalogueWindow(512, -1);
        equal(12, large.end(), "First tab entry creates only nearby rows");
        equal(true, large.hasMore(), "A large catalogue remains extensible");
        CatalogueWindow restored = new CatalogueWindow(129, 128);
        equal(129, restored.end(), "Returning to the final card restores a reachable focus target");
        equal(1, new CatalogueWindow(1, 128).end(), "A changed filter or smaller refresh clamps restored position");
        System.out.println("PASS: full catalogue traversal, bounded batches, empty/filter results and deep focus restoration");
    }
}
