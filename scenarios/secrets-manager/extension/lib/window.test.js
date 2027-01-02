import { test } from "node:test";
import assert from "node:assert/strict";
import { TABS, COPY_FIELD, rowFromItem, windowModel } from "./window.js";

const ITEMS = [
  { item_id: "i1", name: "GitHub", username: "alice", uri: "https://github.com", grant_id: "g1", revision: 3, hasCode: true },
  { item_id: "i2", name: "Figma", username: "alice", uri: "https://figma.com", grant_id: "g2", revision: 1 }
];

// [REQ:SEC-EXT-003]
test("the four tabs are the design's, in order", () => {
  assert.deepEqual(TABS.map((tab) => tab.label), ["This site", "Vault", "Create", "Agents"]);
});

// [REQ:SEC-EXT-003]
test("with no ask, find and the tabs show and This site is active by default", () => {
  const model = windowModel({ origin: "https://github.com", items: ITEMS });
  assert.equal(model.ask, null);
  assert.equal(model.find.visible, true);
  assert.equal(model.tabs.visible, true);
  assert.equal(model.tabs.active, "this-site");
  assert.equal(model.tabs.items.filter((tab) => tab.active).length, 1);
});

// [REQ:SEC-EXT-003]
test("This site shows only the logins for this address; Vault shows them all", () => {
  const site = windowModel({ origin: "https://github.com", items: ITEMS, activeTab: "this-site" });
  assert.deepEqual(site.rows.map((row) => row.name), ["GitHub"]);
  const everything = windowModel({ origin: "https://github.com", items: ITEMS, activeTab: "everything" });
  assert.deepEqual(everything.rows.map((row) => row.name).sort(), ["Figma", "GitHub"]);
});

// [REQ:SEC-EXT-003]
test("a row copies what the window can honestly copy, and rests on signing in for the rest", () => {
  const github = rowFromItem(ITEMS[0]);
  assert.deepEqual(github.copies, ["username"]);
  const withReveal = rowFromItem(ITEMS[0], true);
  assert.deepEqual(withReveal.copies, ["username", "password", "code"]);
  assert.deepEqual(rowFromItem(ITEMS[1], true).copies, ["username", "password"]);
  assert.equal(github.signIn.itemId, "i1");
  assert.equal(github.signIn.grantId, "g1");
  assert.equal(github.signIn.revision, 3);
});

// [REQ:SEC-EXT-003]
test("every copy action maps to the field the local program is asked for", () => {
  assert.deepEqual(COPY_FIELD, { username: "username", password: "password", code: "totp" });
  const model = windowModel({ origin: "https://github.com", items: ITEMS, canCopySecrets: true });
  const github = model.rows.find((row) => row.name === "GitHub");
  for (const copy of github.copies) {
    assert.ok(COPY_FIELD[copy], `${copy} has a field to ask for`);
  }
});

// [REQ:SEC-EXT-003]
test("an ask takes over: find and the tabs step aside, only the ask remains", () => {
  const model = windowModel({
    origin: "https://github.com",
    items: ITEMS,
    ask: { agent: "Echo", places: [{ item_id: "i1", operation: "use" }] }
  });
  assert.equal(model.find.visible, false);
  assert.equal(model.tabs.visible, false);
  assert.deepEqual(model.rows, []);
  assert.equal(model.ask.agent, "Echo");
  assert.equal(model.ask.places.length, 1);
});

// [REQ:SEC-EXT-003]
test("a short note rides along and is not invented", () => {
  assert.equal(windowModel({ items: ITEMS }).note, null);
  assert.equal(windowModel({ items: ITEMS, note: "Saved" }).note, "Saved");
});

// [REQ:SEC-EXT-003]
test("a locked window shows no names, only that it is locked", () => {
  const model = windowModel({ origin: "https://github.com", items: ITEMS, locked: true });
  assert.deepEqual(model.rows, []);
  assert.equal(model.panel.kind, "locked");
  assert.equal(model.header.locked, true);
  assert.equal(model.header.lockLabel, "Locked");
});

// [REQ:SEC-EXT-003]
test("the Create tab offers a password only when the window is unlocked", () => {
  const open = windowModel({ items: ITEMS, activeTab: "make" });
  assert.equal(open.panel.kind, "make");
  assert.equal(open.panel.canGenerate, true);
  const locked = windowModel({ items: ITEMS, activeTab: "make", locked: true });
  assert.equal(locked.panel.canGenerate, false);
  assert.ok(locked.panel.reason.length > 0);
});

// [REQ:SEC-EXT-003]
test("the Agents tab carries the agents it is given, and is empty when none are", () => {
  assert.deepEqual(windowModel({ items: ITEMS, activeTab: "agents" }).panel.agents, []);
  const withAgents = windowModel({ items: ITEMS, activeTab: "agents", agents: [{ id: "echo", name: "Echo" }] });
  assert.deepEqual(withAgents.panel.agents.map((agent) => agent.name), ["Echo"]);
});

// [REQ:SEC-EXT-003]
test("typing narrows the rows by name or username", () => {
  const everything = (query) => windowModel({ origin: "https://github.com", items: ITEMS, activeTab: "everything", query }).rows.map((row) => row.name);
  assert.deepEqual(everything("fig"), ["Figma"]);
  assert.deepEqual(everything("alice").sort(), ["Figma", "GitHub"]);
  assert.deepEqual(everything("zzz"), []);
});

// [REQ:SEC-EXT-003]
test("the site name comes from the address, and keep-open is carried", () => {
  const model = windowModel({ origin: "https://gist.github.com/x", keepOpen: true });
  assert.equal(model.header.siteName, "gist.github.com");
  assert.equal(model.header.keepOpen, true);
  assert.equal(windowModel({}).header.siteName, "This site");
});

// [REQ:SEC-EXT-003]
test('matching never folds the scheme or a nondefault port', () => {
 for(const origin of ['http://github.com','https://github.com:9443']) {
   assert.deepEqual(windowModel({origin,items:ITEMS}).rows,[]);
 }
});
