import { test } from "node:test";
import assert from "node:assert/strict";
import { setImmediate } from "node:timers/promises";
import { createPresentation } from "../dist/index.js";

const click = { kind: "click", at: { x: 150, y: 250 } };
const viewport = () => ({ width: 800, height: 600 });

// A controllable window lets these tests simulate tab and observer transitions
// without depending on browser wall time or the host's motion preferences.
function windowFor(options = {}, reduced = false) {
  let timestamp = 0, serial = 0, intersection;
  const frames = new Map(), alarms = new Map();
  const spoken = [], painted = [];
  const methods = [
    "save", "restore", "setTransform", "translate", "scale", "rotate", "beginPath",
    "closePath", "moveTo", "lineTo", "stroke", "fill", "arc", "roundRect",
  ];
  const ctx = {
    ...Object.fromEntries(methods.map(key => [key, () => {}])),
    measureText: text => ({ width: text.length * 7 }),
    fillText: text => painted.push(text),
    clearRect: () => { painted.length = 0; },
  };
  const win = Object.assign(new EventTarget(), {
    devicePixelRatio: 3, performance: { now: () => timestamp },
    getComputedStyle: () => ({ direction: "rtl" }),
    matchMedia: () => ({ matches: reduced }),
    requestAnimationFrame: callback => { frames.set(++serial, callback); return serial; },
    cancelAnimationFrame: key => frames.delete(key),
    setTimeout: (callback, ms) => { alarms.set(++serial, { at: timestamp + ms, callback }); return serial; },
    clearTimeout: key => alarms.delete(key),
    IntersectionObserver: class {
      constructor(callback) { intersection = callback; }
      observe() {}
      disconnect() { intersection = undefined; }
    },
  });
  const doc = Object.assign(new EventTarget(), { defaultView: win, hidden: false });
  const canvas = {
    style: {}, ownerDocument: doc,
    setAttribute(key, value) { this[key] = value; },
    getContext: () => ctx, getBoundingClientRect: viewport,
  };
  const presenter = createPresentation(canvas, {
    actor: "Agent", viewport,
    labels: { click: "Click", typing: "Typing", key: "Key press" },
    onAnnouncement: value => spoken.push(value), ...options,
  });
  return {
    presenter, canvas, spoken, painted, frames, alarms,
    intersect(...values) { intersection?.(values.map(isIntersecting => ({ isIntersecting }))); },
    hide(hidden) {
      doc.hidden = hidden;
      doc.dispatchEvent(new Event("visibilitychange"));
    },
    tick(ms = 16) {
      timestamp += ms;
      for (const [key, timer] of alarms) {
        if (timer.at > timestamp) continue;
        alarms.delete(key);
        timer.callback();
      }
      const ready = [...frames.values()];
      frames.clear();
      ready.forEach(run => run());
    },
  };
}

function stream() {
  let push, end, cancelled = false;
  const body = new ReadableStream({
    start(writer) {
      push = value => writer.enqueue(new TextEncoder().encode(JSON.stringify(value) + "\n"));
      end = () => writer.close();
    },
    cancel() { cancelled = true; },
  });
  const response = new Response(body, { headers: { "Content-Type": "application/x-ndjson" } });
  return { response, push, end, cancelled: () => cancelled };
}

test("only observe a visible turn and stop immediately on occlusion, hide or teardown", async () => {
  const h = windowFor();
  const requests = [];
  h.presenter.follow(async signal => {
    const feed = stream();
    requests.push({ signal, ...feed });
    return feed.response;
  });
  assert.equal(requests.length, 0);
  h.intersect(true, false);
  assert.equal(requests.length, 0);
  h.intersect(true);
  assert.equal(requests.length, 1);
  requests[0].push(click);
  await setImmediate();
  h.tick();
  assert.deepEqual(h.painted, ["Agent · Click"]);
  assert.deepEqual(h.spoken, ["Agent · Click"]);
  assert.equal(h.canvas.style.pointerEvents, "none");
  assert.equal(h.canvas["aria-hidden"], "true");
  assert.equal(h.canvas.width, 1600);
  h.hide(true);
  assert.equal(requests[0].signal.aborted, true);
  assert.equal(requests[0].cancelled(), true);
  assert.equal(h.spoken.at(-1), "");
  assert.equal(h.frames.size + h.alarms.size + h.painted.length, 0);
  h.hide(false);
  h.intersect(false);
  assert.equal(requests[1].signal.aborted, true);
  h.intersect(true);
  assert.equal(requests.length, 3);
  h.presenter.destroy();
  h.presenter.destroy();
  h.presenter.show(click);
  h.intersect(true);
  await setImmediate();
  assert.ok(requests.every(req => req.cancelled()));
  assert.equal(requests.length, 3);
  assert.equal(h.frames.size + h.alarms.size, 0);
});

test("a stale response cannot clear the next turn and EOF never causes polling", async () => {
  const h = windowFor();
  const old = stream(), active = stream();
  h.intersect(true);
  let resolve, count = 0;
  h.presenter.follow(() => new Promise(done => { resolve = done; }));
  h.presenter.follow(async () => { count++; return active.response; });
  active.push({ kind: "typing" });
  resolve(old.response);
  await setImmediate();
  assert.ok(old.cancelled());
  h.tick();
  assert.deepEqual(h.painted, ["Agent · Typing"]);
  active.end();
  await setImmediate();
  assert.deepEqual(h.painted, []);
  h.hide(true);
  h.hide(false);
  h.tick(60000);
  assert.equal(count, 1);
  h.presenter.destroy();
});

test("reduced motion stays static and the latest announcement survives a burst", () => {
  const h = windowFor({ mode: "demonstration" }, true);
  h.presenter.show(click);
  h.intersect(true);
  h.tick();
  assert.equal(h.frames.size, 0);
  h.presenter.show({ kind: "typing" });
  h.tick(50);
  h.presenter.show({ kind: "key" });
  h.tick(50);
  assert.deepEqual(h.spoken, ["Agent · Click"]);
  assert.deepEqual(h.painted, ["Agent · Key press"]);
  h.tick(460);
  assert.deepEqual(h.spoken, ["Agent · Click", "Agent · Key press"]);
  assert.equal(h.frames.size, 0);
  h.tick(1300);
  assert.equal(h.spoken.at(-1), "");
  assert.equal(h.painted.length + h.frames.size + h.alarms.size, 0);
  h.presenter.destroy();
});

test("off mode never opens a stream or schedules a draw", () => {
  const h = windowFor({ mode: "off" });
  let calls = 0;
  h.presenter.show(click);
  h.presenter.follow(async () => { calls++; return new Response(); });
  h.intersect(true);
  h.tick();
  assert.equal(calls + h.frames.size + h.alarms.size + h.painted.length, 0);
  h.presenter.destroy();
});

test("only a local retained diagram can reappear after a hidden interval", () => {
  for (const retain of [false, true]) {
    const h = windowFor({ retain, mode: "instant" });
    h.presenter.show(click);
    h.intersect(false);
    h.tick();
    assert.deepEqual(h.painted, []);
    h.intersect(true);
    h.tick();
    assert.deepEqual(h.painted, retain ? ["Agent · Click"] : []);
    h.presenter.show(click);
    h.tick();
    h.hide(true);
    assert.deepEqual(h.painted, []);
    h.hide(false);
    h.tick();
    assert.deepEqual(h.painted, retain ? ["Agent · Click"] : []);
    h.intersect(false);
    h.presenter.clear();
    h.intersect(true);
    h.tick();
    assert.deepEqual(h.painted, []);
    h.presenter.destroy();
  }
});
