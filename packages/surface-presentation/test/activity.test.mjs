import { test } from "node:test";
import assert from "node:assert/strict";
import { parseActivity, readActivity } from "../dist/activity.js";

const ok = { kind: "click", at: { x: 15, y: 23 }, size: { width: 16, height: 24 } };
const swipe = { ...ok, kind: "swipe", to: { x: 0, y: 0 } };
const headers = { "Content-Type": "application/x-ndjson; charset=utf-8" };
const encode = data => new TextEncoder().encode(data);

test("only recognized actions and complete, in-range geometry pass", () => {
  for (const event of [ok, swipe, { ...swipe, kind: "drag" }, { kind: "click" },
    { kind: "typing" }, { kind: "key" }, { kind: "focus", at: { x: 0, y: 1 } }]) {
    assert.deepEqual(parseActivity(event), event);
  }
  for (const bad of [null, 2, "click", {}, [], { kind: "__proto__" },
    { ...swipe, kind: "move" }, { kind: "drag", to: swipe.to },
    { ...ok, at: { x: 16, y: 1 } }, { ...ok, at: { x: -1, y: 1 } },
    { kind: "click", size: ok.size }, { ...ok, size: { width: 65537, height: 2048 } },
    { kind: "focus", at: { x: 65536, y: 0 } }, { ...ok, size: { width: 2 } }, { ...ok, size: { width: 0, height: 20 } },
    { ...ok, at: { x: 1.5, y: 1 } }, { ...ok, at: { x: NaN, y: 1 } },
    { ...ok, kind: "clear" }, { ...ok, kind: "typing" }, { ...ok, kind: "key" },
    { ...ok, at: { ...ok.at, text: "ignore" } }, { ...ok, size: { ...ok.size, url: "ignore" } }]) {
    assert.equal(parseActivity(bad), null);
  }
  const detached = parseActivity(swipe);
  assert.notEqual(detached.at, swipe.at);
  assert.notEqual(detached.to, swipe.to);
  assert.notEqual(detached.size, swipe.size);
});

test("no raw text, lengths, identity, command, timing or style fields", () => {
  for (const property of ["text", "value", "url", "keycode", "key", "actor", "name", "id", "selector",
    "style", "script", "duration_ms", "length", "count", "timestamp", "at", "progress", "html"]) {
    assert.equal(parseActivity({ kind: "typing", [property]: "private" }), null);
  }
});

async function read(chunks, init = { headers }) {
  const stream = new ReadableStream({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(encode(chunk));
      controller.close();
    },
  });
  const events = [];
  await readActivity(new Response(stream, init), new AbortController().signal, event => events.push(event));
  assert.equal(stream.locked, false);
  return events;
}

test("split records, empty heartbeats, CRLF and arbitrary chunk boundaries retain order", async () => {
  const data = "\r\n" + JSON.stringify(ok) + "\n\n" + JSON.stringify(swipe) + "\r\n";
  assert.deepEqual(await read([data]), [ok, swipe]);
  assert.deepEqual(await read(Array.from(data)), [ok, swipe]);
  assert.deepEqual(await read([data + '{"kind":"clear"}']), [ok, swipe]);
});

test("rejects unsupported responses and terminates on corrupted, oversized or sensitive data", async () => {
  const one = JSON.stringify(ok) + "\n";
  assert.deepEqual(await read([one], { headers, status: 403 }), []);
  assert.deepEqual(await read([one], { headers: { "Content-Type": "text/html" } }), []);
  for (const bad of ["{", "x".repeat(1025), '{"kind":"typing","text":"private"}']) {
    assert.deepEqual(await read([one, bad, "\n", one]), [ok]);
  }
});

test("revocation cancels a pending read and discards unread records in the same chunk", async () => {
  for (const buffered of [false, true]) {
    const abort = new AbortController();
    let calls = 0, cancelled = false;
    const stream = new ReadableStream({
      start(controller) {
        if (buffered) controller.enqueue(encode((JSON.stringify(ok) + "\n").repeat(3)));
      },
      cancel() { cancelled = true; },
    });
    const done = readActivity(new Response(stream, { headers }), abort.signal, () => {
      calls++;
      abort.abort();
    });
    if (!buffered) abort.abort();
    await done;
    assert.equal(calls, Number(buffered));
    assert.equal(cancelled, true);
    assert.equal(stream.locked, false);
  }
});
