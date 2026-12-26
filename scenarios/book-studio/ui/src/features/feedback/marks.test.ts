import { expect, it } from "vitest";

import { shapeFromDrag, thumbWindow } from "./marks";

it("turns a drag into a box whichever way it was drawn", () => {
  const forward = shapeFromDrag({ x: 0.2, y: 0.3 }, { x: 0.5, y: 0.6 });
  const backward = shapeFromDrag({ x: 0.5, y: 0.6 }, { x: 0.2, y: 0.3 });
  expect(forward).toEqual({ region: { x: 0.2, y: 0.3, width: 0.3, height: 0.3 } });
  expect(backward).toEqual(forward);
});

it("treats a press that barely moved as a pin where it ended", () => {
  expect(shapeFromDrag({ x: 0.4, y: 0.4 }, { x: 0.405, y: 0.398 })).toEqual({ point: { x: 0.405, y: 0.398 } });
});

it("keeps a box that runs off the page inside the page", () => {
  expect(shapeFromDrag({ x: 0.8, y: 0.9 }, { x: 1.4, y: 1.2 })).toEqual({ region: { x: 0.8, y: 0.9, width: 0.2, height: 0.1 } });
});

it("shows a small mark with the page around it, never outside the image", () => {
  const view = thumbWindow({ type: "spread", spread: 1, region: { x: 0.9, y: 0.05, width: 0.05, height: 0.05 } });
  expect(view.width).toBeGreaterThanOrEqual(0.3);
  expect(view.x + view.width).toBeLessThanOrEqual(1);
  expect(view.y).toBeGreaterThanOrEqual(0);
  expect(thumbWindow({ type: "cover", cover: "first" })).toEqual({ x: 0, y: 0, width: 1, height: 1 });
});
