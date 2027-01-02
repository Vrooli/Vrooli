import { expect, it } from "vitest";
import { buildings, layout, closeup, panorama } from "./illustration";

it("adds a shop from its declared shape without reusing a sign or accepting SVG markup", () => {
  const extra = { id: "new", building: "gable", name: "Books & <svg/>" };
  const street = layout([
    ...buildings.map((b) => ({ ...b, building: b.roof })),
    extra,
  ]);
  expect(street[street.length - 1]?.building.roof).toBe("gable");
  expect(new Set(street.map((s) => s.building.id)).size).toBe(street.length);
  const markup = closeup(extra, { pose: "none", apps: [] });
  expect(markup).toContain("BOOKS &amp; &lt;SVG/&gt;");
  expect(markup).not.toContain("<SVG/>");
});
it("keeps custom signs readable and distinguishes an inspection from a pause", () => {
  const shops = [
    { id: "books", name: "Books", building: "round" },
    { id: "games", name: "Games", building: "awning" },
    { id: "extra", name: " ", building: "unknown" },
  ];
  expect(layout(shops).map(({ building }) => building.sign)).toEqual([
    "BOOKS",
    "GAMES",
    "SHOP",
  ]);
  const place = shops[0];
  if (!place) throw new Error("Missing shop");
  expect(closeup(place, { pose: "test", apps: [] })).toContain('class="insp"');
  expect(closeup(place, { pose: "held", apps: [] })).toContain(
    'stroke-dasharray="13 13"',
  );
  expect(closeup(place, { pose: "work", apps: [] })).not.toContain(
    'class="insp"',
  );
});
it("limits crowds and shows an overflow count for a busy shop", () => {
  const places = layout([{ id: "website", name: "Site", building: "awning" }]);
  const apps = Array.from({ length: 40 }, (_, index) => "app-" + String(index));
  const open = panorama(places, [{ pose: "open", apps }], 500);
  expect(open.match(/class="visit"/g)).toHaveLength(3);
  expect(open).toMatch(/>\+\d+<\/text>/);
  expect(panorama(places, [{ pose: "held", apps }], 500)).not.toContain(
    'class="visit"',
  );
});

it("marks a verified listing without claiming an open or closed shop", () => {
  const shop = { id: "dir", name: "AI directories", building: "stall" };
  const front = { pose: "listed" as const, apps: ["app"] };
  for (const svg of [
    closeup(shop, front),
    panorama(layout([shop]), [front], 500),
  ]) {
    expect(svg).toContain(">LISTED</text>");
    expect(svg).not.toMatch(/>(OPEN|CLOSED)<\/text>|class="visit"/);
  }
});

it("labels a manual dashboard report without claiming availability or withdrawal", () => {
  const place = { id: "win", name: "Windows", building: "step" };
  const svg = closeup(place, { pose: "reported", apps: ["clock"] });
  expect(svg).toContain(">CHECK</text>");
  expect(svg).not.toMatch(/>(OPEN|CLOSED|LISTED)<\/text>|class="visit"/);
});
