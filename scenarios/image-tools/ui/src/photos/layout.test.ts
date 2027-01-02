import { describe, it, expect } from "vitest";
import { layout, returnScroll, visible } from "./layout";
import type { Photo } from "./data";
export function photo(i: number, date = "2026-12-20"): Photo {
  return {
    id: String(i),
    library_id: "one",
    sha256: "",
    blob_ref: "",
    media_type: "image/png",
    format: "png",
    width: i % 2 ? 800 : 1200,
    height: 900,
    orientation: 1,
    size_bytes: 20,
    relative_path: "Image-" + String(i) + ".png",
    location_count: 1,
    imported_at: date + "T12:00:00Z",
  };
}
describe("The timeline", () => {
  it("shares a row for quiet days, but starts a fresh one at a month boundary", () => {
    const photos = [photo(1), photo(2, "2026-12-19"), photo(3, "2026-11-19")];
    const grid = layout(photos, 1166, "days", false);
    expect(grid.rows.map((r) => r.groups.length)).toEqual([2, 1]);
    expect([...grid.stamps.keys()]).toEqual(["2026-12", "2026-11"]);
    expect(layout(photos, 320, "days", true).rows).toHaveLength(3);
  });
  it.each(["days", "months", "years"] as const)("keeps every item exactly once at %s scale", (scale) => {
    const photos = Array.from({ length: 1003 }, (_, i) => photo(i));
    const grid = layout(photos, 390, scale, true);
    expect(grid.rows.flatMap((r) => r.groups.flatMap((g) => g.photos))).toEqual(photos);
    for (const row of grid.rows) {
      expect(
        row.groups.reduce((n, g) => n + g.aspect * row.height + (g.photos.length - 1) * row.gap, 0),
      ).toBeLessThanOrEqual(390.001);
    }
    for (const top of [0, grid.height / 2, grid.height - 800]) {
      const window = visible(grid.rows, top, 800);
      expect(window.length).toBeLessThan(grid.rows.length);
      expect(window[0]?.top).toBeLessThanOrEqual(top);
      const last = window[window.length - 1];
      expect(last && last.top + last.size).toBeGreaterThanOrEqual(top + 799);
    }
  });
});

it("keeps trash actions in the virtual row even with tall sources and enlarged text", () => {
  const { rows } = layout(
    Array.from({ length: 10 }, (_, i) => ({ ...photo(i), width: 300 })),
    352,
    "days",
    true,
    true,
    1.4,
    true,
  );
  expect(rows).toHaveLength(5);
  expect(rows[0]?.height).toBe(126.75);
  expect(rows[1]?.top).toBeGreaterThan(126.75 + 94);
});

it("keeps a visible return tile still and brings a distant filmstrip choice into the mounted rows", () => {
  const { rows } = layout(
    Array.from({ length: 500 }, (_, i) => photo(i)),
    390,
    "days",
    true,
  );
  const top = returnScroll(rows, "455", 0, 720);
  expect(top).toBeGreaterThan(10000);
  expect(
    visible(rows, top, 720).flatMap((row) => row.groups.flatMap((group) => group.photos.map((p) => p.id))),
  ).toContain("455");
  expect(returnScroll(rows, "455", top + 4, 720)).toBe(top + 4);
  expect(returnScroll(rows, "gone", top, 720)).toBe(top);
});
