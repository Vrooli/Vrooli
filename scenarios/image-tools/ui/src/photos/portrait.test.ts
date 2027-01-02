import { it, expect } from "vitest";
import { portrait } from "./portrait";

it("keeps the aspect ratio and clamps a portrait at the edge of a landscape photo", () => {
  const crop = portrait({ x: 0.9, y: 0, width: 0.1, height: 0.2 }, 300, 150);
  expect(crop?.top).toBe("0%");
  expect(parseFloat(crop!.width)).toBeCloseTo(2 * parseFloat(crop!.height));
  expect(parseFloat(crop!.left) + parseFloat(crop!.width)).toBeCloseTo(100);
});
it("uses a regular thumbnail until both region and dimensions are known", () => {
  expect(portrait(undefined, 300, 400)).toBeUndefined();
  expect(portrait({ x: 0, y: 0, width: 1, height: 1 }, 0, 0)).toBeUndefined();
});
