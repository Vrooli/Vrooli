import { test } from "node:test";
import assert from "node:assert/strict";
import { Motion, pointOn, travel } from "../dist/motion.js";

const wide = { width: 1280, height: 720 };
const origin = { x: 0.05, y: 0.25 };
const target = { x: 0.9, y: 0.75 };
const contact = { kind: "click", at: { x: 700, y: 100 } };

test("natural reaches vary in both curvature and timing, never in their contact point", () => {
  const left = travel(origin, target, wide, 10, "natural", () => 0.02);
  const right = travel(origin, target, wide, 10, "natural", () => 0.98);
  assert.notDeepEqual(left.bend, right.bend);
  assert.ok(left.duration < right.duration && right.duration <= 300);
  assert.deepEqual(pointOn(left, 0), origin);
  for (const path of [left, right]) {
    assert.deepEqual(pointOn(path, 10 + path.duration), target);
    assert.ok(pointOn(path, 11).x - origin.x < 0.001);
    for (let ms = 10; ms < 310; ms++) {
      const { x, y } = pointOn(path, ms);
      assert.ok(0 <= x && x <= 1 && 0 <= y && y <= 1);
    }
  }
  const demo = travel(origin, target, wide, 10, "demonstration", () => 0.98);
  assert.ok(demo.duration > right.duration);
  assert.deepEqual(pointOn(travel(origin, target, wide, 10, "instant"), 10), target);
});

test("rapid confirmed contacts retarget immediately, preserve short impressions and never backlog", () => {
  const motion = new Motion("natural");
  for (let i = 1; i <= 60; ++i) {
    motion.present({ kind: "click", at: { x: 15 * i, y: 120 } }, wide, 20 * i);
    const phase = motion.frame(20 * i);
    assert.ok(phase.contacts.length <= 3);
    assert.ok(Math.abs(phase.contacts.at(-1).at.x * wide.width - i * 15) <= 0.5);
  }
  assert.ok(Math.abs(motion.frame(1510).at.x * wide.width - 900) <= 0.5);
  assert.equal(motion.frame(1710).contacts.length, 0);
  assert.equal(motion.frame(3000), undefined);
});

test("high-cadence pointer events stay within two samples of the observed position", () => {
  const motion = new Motion("natural");
  for (let i = 0; i < 80; i++) {
    motion.present({ kind: "move", at: { x: i * 10, y: 300 } }, wide, 8 * i);
    const frame = motion.frame(8 * i + 7);
    assert.ok(Math.abs(frame.at.x * wide.width - i * 10) <= 20);
    assert.equal(frame.contacts.length, 0);
  }
});

test("orientation changes and stale geometry cannot produce false contacts", () => {
  const motion = new Motion("natural");
  motion.present(contact, wide, 0);
  const portrait = { width: wide.height, height: wide.width };
  motion.present({ ...contact, size: wide }, portrait, 4);
  assert.equal(motion.frame(4).at, undefined);
  assert.equal(motion.frame(4).contacts.length, 0);
  motion.present({ ...contact, size: wide }, { width: 640, height: 360 }, 5);
  assert.ok(Math.abs(motion.frame(5).at.x * 640 - 350) <= 0.5);
  motion.present({ kind: "move", at: { x: wide.width, y: 12 } }, wide, 10);
  assert.equal(motion.frame(10).at, undefined);
});

test("nonpositional typing uses one clock even through repeated signals, and clear loses all state", () => {
  const motion = new Motion("natural");
  motion.present(contact, wide, 0);
  motion.present({ kind: "typing" }, wide, 300);
  motion.present({ kind: "typing" }, wide, 600);
  const frame = motion.frame(695);
  assert.equal(frame.age, 395);
  assert.equal(frame.at, undefined);
  motion.present({ kind: "clear" }, wide, 700);
  assert.equal(motion.frame(700, true), undefined);
});

test("a swipe travels between measured contacts and becomes a stationary inspection diagram", () => {
  const event = { kind: "swipe", at: { x: 40, y: 12 }, to: { x: 40, y: 600 } };
  const motion = new Motion("natural");
  motion.present(event, wide, 0);
  const frame = motion.frame(98);
  assert.equal(frame.pressed, true);
  assert.ok(frame.at.y > 12 / wide.height && frame.at.y < 600 / wide.height);
  assert.deepEqual(motion.frame(500, true).at, frame.gesture.finish);
  assert.equal(motion.frame(9012, true).nextIn, Infinity);
  const still = new Motion("instant");
  still.present(event, wide, 30);
  assert.equal(still.frame(30).pressed, false);
  assert.equal(still.frame(30).nextIn, 1200);
  assert.deepEqual(still.frame(30).at, frame.gesture.finish);
});

test("click pulse starts with the press, even on a long demonstration reach", () => {
  const motion = new Motion("demonstration");
  motion.present({ kind: "move", at: { x: 5, y: 5 } }, wide, 0);
  motion.present(contact, wide, 100);
  const arrival = motion.frame(100).contacts[0].when;
  assert.ok(arrival > 100);
  assert.equal(motion.frame(arrival - 1).pressed, false);
  assert.equal(motion.frame(arrival).pressed, true);
  assert.equal(motion.frame(arrival + 434).contacts.length, 1);
  assert.equal(motion.frame(arrival + 435).contacts.length, 0);
});

test("an interrupted reach cannot pulse later over a different action", () => {
  const motion = new Motion("natural");
  motion.present({ kind: "move", at: { x: 0, y: 0 } }, wide, 0);
  motion.present(contact, wide, 100);
  motion.present({ kind: "typing" }, wide, 120);
  assert.equal(motion.frame(120).contacts[0].when, 120);
});

test("typing stays beside the latest confirmed field without drawing a pointer", () => {
  for (const kind of ["click", "focus", "tap"]) {
    const motion = new Motion("natural");
    motion.present(contact, wide, 0);
    motion.present({ kind, at: { x: 320, y: 360 } }, wide, 500);
    for (const now of [550, 1500, 2300]) {
      motion.present({ kind: "typing" }, wide, now);
      assert.deepEqual(motion.frame(now).typingAnchor, { x: 0.25, y: 0.5 });
      assert.equal(motion.frame(now).at, undefined);
    }
  }
});

test("unknown, stale and interrupted typing targets fall back to the corner", () => {
  for (const kind of ["clear", "scroll", "move", "key", "navigate", "focus", "click"]) {
    const motion = new Motion("instant");
    motion.present(contact, wide, 0);
    motion.present({ kind }, wide, 100);
    motion.present({ kind: "typing" }, wide, 200);
    assert.equal(motion.frame(200).typingAnchor, undefined);
  }
  const motion = new Motion("instant");
  motion.present(contact, wide, 0);
  motion.present({ kind: "typing" }, wide, 2000);
  assert.equal(motion.frame(2000).typingAnchor, undefined);
  motion.present(contact, wide, 2100);
  motion.present({ kind: "typing" }, { width: 720, height: 1280 }, 2200);
  assert.equal(motion.frame(2200).typingAnchor, undefined);
});
