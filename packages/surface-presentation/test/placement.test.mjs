import { test } from "node:test";
import assert from "node:assert/strict";
import { labelPosition } from "../dist/paint.js";

test("compact labels stay clear of the contact and never cross an edge", () => {
  const label = { width: 149, height: 31 };
  for (const [width, height] of [[246, 444], [338, 188], [330, 120], [926, 515]]) {
    for (const rtl of [true, false]) {
      for (const x of [0, 0.4, 0.6, 0.99]) for (const y of [0, 0.35, 0.51, 0.72, 0.99]) {
        const p = labelPosition({ width, height }, label, rtl, { x, y });
        assert.ok(p.x >= 4 && p.x + label.width + 4 <= width);
        assert.ok(p.y >= 4 && p.y + label.height + 4 <= height);
        const dx = Math.max(p.x - x * width, x * width - p.x - label.width);
        const dy = Math.max(p.y - y * height, y * height - p.y - label.height);
        assert.ok(Math.max(dx, dy) >= 12);
      }
    }
  }
});

test("the actor label never flips sides while the pointer reaches a verified pixel", () => {
  const box = { width: 950, height: 540 };
  const label = { width: 130, height: 26 };
  const target = { x: 0.94, y: 0.98 };
  let previous;
  for (let i = 0; i <= 100; i++) {
    const here = { x: target.x * i / 100, y: target.y * i / 100 };
    const p = labelPosition(box, label, false, here, target);
    if (previous) assert.ok(Math.hypot(p.x - previous.x, p.y - previous.y) < 13);
    previous = p;
  }
});

test("typing stays clear of the field on mobile and desktop and flips below the top edge", () => {
  const label = { width: 140, height: 28 };
  for (const width of [320, 950]) {
    const box = { width, height: 600 };
    for (const rtl of [false, true]) {
      const field = { x: 0.5, y: 0.5 };
      const above = labelPosition(box, label, rtl, field, undefined, true);
      assert.equal(above.x + label.width / 2, width / 2);
      assert.equal(above.y + label.height, 300 - 32);
      const below = labelPosition(box, label, rtl, { x: 0.5, y: 0.05 }, undefined, true);
      assert.equal(below.y, 30 + 32);
      assert.equal(labelPosition(box, label, rtl).y, 9);
    }
  }
});
