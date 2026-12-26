import { test } from "node:test";
import assert from "node:assert/strict";
import { TOOLBAR_ORDER, toolbarState } from "./toolbar.js";

// The design fixes the order; a later state may never outrank an earlier one.
// [REQ:SEC-EXT-001]
test("the order is the design's: not the real site, can't reach, locked, agent in this tab, waiting, login here, nothing", () => {
  assert.deepEqual(TOOLBAR_ORDER, [
    "lookalike", "unreachable", "locked", "agent_driving", "waiting", "login_here", "nothing"
  ]);
});

// [REQ:SEC-EXT-001]
test("with nothing true the button says Nothing here", () => {
  const state = toolbarState({});
  assert.equal(state.key, "nothing");
  assert.equal(state.label, "Nothing here");
  assert.equal(state.badge, "");
});

// [REQ:SEC-EXT-001]
test("each fact on its own lights its own state", () => {
  assert.equal(toolbarState({ looksLikeKnownSite: true }).key, "lookalike");
  assert.equal(toolbarState({ unreachable: true }).key, "unreachable");
  assert.equal(toolbarState({ locked: true }).key, "locked");
  assert.equal(toolbarState({ agentDriving: true }).key, "agent_driving");
  assert.equal(toolbarState({ waitingCount: 1 }).key, "waiting");
  assert.equal(toolbarState({ loginFits: true }).key, "login_here");
});

// [REQ:SEC-EXT-001]
test("the first true fact wins, highest first", () => {
  const all = { looksLikeKnownSite: true, unreachable: true, locked: true, agentDriving: true, waitingCount: 2, loginFits: true };
  assert.equal(toolbarState(all).key, "lookalike");
  assert.equal(toolbarState({ ...all, looksLikeKnownSite: false }).key, "unreachable");
  assert.equal(toolbarState({ ...all, looksLikeKnownSite: false, unreachable: false }).key, "locked");
  assert.equal(toolbarState({ ...all, looksLikeKnownSite: false, unreachable: false, locked: false }).key, "agent_driving");
  assert.equal(toolbarState({ ...all, looksLikeKnownSite: false, unreachable: false, locked: false, agentDriving: false }).key, "waiting");
  assert.equal(toolbarState({ ...all, looksLikeKnownSite: false, unreachable: false, locked: false, agentDriving: false, waitingCount: 0 }).key, "login_here");
  assert.equal(toolbarState({ ...all, looksLikeKnownSite: false, unreachable: false, locked: false, agentDriving: false, waitingCount: 0, loginFits: false }).key, "nothing");
});

// [REQ:SEC-EXT-001]
test("waiting carries the number; a zero never counts as waiting", () => {
  assert.equal(toolbarState({ waitingCount: 4 }).badge, "4");
  assert.equal(toolbarState({ waitingCount: 4 }).urgent, true);
  assert.equal(toolbarState({ waitingCount: 0 }).key, "nothing");
  assert.equal(toolbarState({ waitingCount: "7" }).badge, "7");
});

// [REQ:SEC-EXT-001]
test("not the real site is urgent; can't reach is dashed and calm", () => {
  assert.equal(toolbarState({ looksLikeKnownSite: true }).urgent, true);
  const unreachable = toolbarState({ unreachable: true });
  assert.equal(unreachable.dashed, true);
  assert.equal(unreachable.urgent, false);
});

// [REQ:SEC-EXT-001]
test("every state has a label and a colour", () => {
  for (const key of TOOLBAR_ORDER) {
    const label = { lookalike: { looksLikeKnownSite: true }, unreachable: { unreachable: true }, locked: { locked: true }, agent_driving: { agentDriving: true }, waiting: { waitingCount: 1 }, login_here: { loginFits: true }, nothing: {} }[key];
    const state = toolbarState(label);
    assert.equal(state.key, key);
    assert.ok(state.label.length > 0, `${key} has a label`);
    assert.match(state.color, /^#[0-9a-f]{6}$/i, `${key} has a colour`);
  }
});
