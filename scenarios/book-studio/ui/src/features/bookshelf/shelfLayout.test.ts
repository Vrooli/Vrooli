import { describe, expect, it } from "vitest";

import { depthForPages, layoutShelf, metricsForWidth, type ShelfGroup, type ShelfItem } from "./shelfLayout";

const GROUPS: ShelfGroup[] = [{ id: "published", label: "Published" }, { id: "ready", label: "Ready" }];

function items(count: number, group: (index: number) => string): ShelfItem[] {
  return Array.from({ length: count }, (_, index) => ({ key: `book-${String(index)}`, group: group(index), aspect: index % 3 === 0 ? 1 : 0.7, depth: 8 }));
}

function overlaps(a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
}

describe("layoutShelf", () => {
  it.each([320, 390, 768, 1280])("places every book once, inside the shelf and without overlap at %i px", (width) => {
    const metrics = metricsForWidth(width);
    const layout = layoutShelf(items(17, (index) => (index % 2 ? "ready" : "published")), GROUPS, metrics);
    expect(layout.placements).toHaveLength(17);
    expect(new Set(layout.placements.map((placement) => placement.key)).size).toBe(17);
    for (const placement of layout.placements) {
      expect(placement.x).toBeGreaterThanOrEqual(0);
      expect(placement.x + placement.w).toBeLessThanOrEqual(width);
      expect(placement.y + placement.h).toBeLessThanOrEqual(layout.height);
    }
    layout.placements.forEach((a, index) => {
      for (const b of layout.placements.slice(index + 1)) expect(overlaps(a, b)).toBe(false);
    });
  });

  it("stands every book of a row on that row's board", () => {
    const layout = layoutShelf(items(12, () => "ready"), GROUPS, metricsForWidth(390));
    expect(layout.boards.length).toBeGreaterThan(1);
    for (const placement of layout.placements) {
      const board = layout.boards.find((candidate) => candidate.row === placement.row);
      expect(board?.y).toBe(placement.y + placement.h);
    }
  });

  it("labels each non-empty group once and skips empty groups", () => {
    const layout = layoutShelf(items(4, () => "ready"), GROUPS, metricsForWidth(1280));
    expect(layout.labels.map((label) => label.id)).toEqual(["ready"]);
    expect(layout.labels[0]?.count).toBe(4);
  });

  it("moves books when the grouping changes, which is what the flight animates", () => {
    const metrics = metricsForWidth(1280);
    const byStatus = layoutShelf(items(8, (index) => (index < 4 ? "published" : "ready")), GROUPS, metrics);
    const regrouped = layoutShelf(items(8, (index) => (index % 2 ? "published" : "ready")), GROUPS, metrics);
    const moved = regrouped.placements.filter((placement) => {
      const before = byStatus.placements.find((candidate) => candidate.key === placement.key);
      return before && (before.x !== placement.x || before.y !== placement.y);
    });
    expect(moved.length).toBeGreaterThan(0);
  });

  it("returns an empty layout for an empty shelf", () => {
    expect(layoutShelf([], GROUPS, metricsForWidth(1280))).toEqual({ placements: [], boards: [], labels: [], height: 0 });
  });
});

describe("depthForPages", () => {
  it("gives thin books a visible edge and caps long ones", () => {
    expect(depthForPages(24)).toBeGreaterThanOrEqual(4);
    expect(depthForPages(900)).toBe(16);
    expect(depthForPages(null)).toBe(6);
    expect(depthForPages(320)).toBeGreaterThan(depthForPages(32));
  });
});
