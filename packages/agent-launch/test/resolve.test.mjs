import { test } from "node:test";
import assert from "node:assert/strict";
import { createLaunchSchema } from "../src/schema.js";
import { normalizePermissionCatalog, normalizeRoleCatalog, findRole } from "../src/catalog.js";
import { humanizeValue, resolveLaunch, summarizeFields, summarizeLaunch } from "../src/resolve.js";

const schema = createLaunchSchema({
  id: "s",
  groups: [
    { id: "a", fields: [
      { id: "title", kind: "text", label: "Task Title", default: "Do the thing" },
      { id: "maxTurns", kind: "number", label: "Max Turns", default: 500, unit: "turns" },
      { id: "mode", kind: "select", label: "Run Mode", options: [{ value: "sandboxed", label: "Sandboxed" }], default: "sandboxed" },
      { id: "skip", kind: "checkbox", label: "Skip Permission Prompts", default: false },
      { id: "hiddenWhenOff", kind: "text", label: "Extra", visibleWhen: (v) => v.show === true, summary: false },
    ] },
    { id: "p", kind: "permission", title: "What this agent may do", statements: [
      { id: "sb", title: "Works in an isolated sandbox", decision: "info", when: (v) => v.mode === "sandboxed" },
    ] },
  ],
});

test("humanizeValue formats by kind", () => {
  const fields = schema.groups[0].fields;
  const byId = Object.fromEntries(fields.map((f) => [f.id, f]));
  assert.equal(humanizeValue(byId.maxTurns, 500), "500 turns");
  assert.equal(humanizeValue(byId.mode, "sandboxed"), "Sandboxed");
  assert.equal(humanizeValue(byId.skip, true), "Skip Permission Prompts");
  assert.equal(humanizeValue(byId.skip, false), "");
});

test("summarizeFields respects summary:false and skips empty values", () => {
  const parts = summarizeFields(schema, { title: "Do the thing", maxTurns: 500, mode: "sandboxed", skip: false });
  assert.deepEqual(parts.map((p) => p.id), ["title", "maxTurns", "mode"]);
});

test("summarizeLaunch builds text, permission sheet and counts", () => {
  const values = { title: "Ship it", maxTurns: 120, mode: "sandboxed" };
  const summary = summarizeLaunch(schema, values);
  assert.match(summary.text, /Task Title: Ship it/);
  assert.equal(summary.permissionSheet.length, 1);
  assert.equal(summary.permissionCounts.info, 1);
});

test("a missing schema degrades to an empty summary", () => {
  assert.deepEqual(summarizeLaunch(null, {}).parts, []);
});

test("resolveLaunch reports validity, errors and the permission sheet together", () => {
  const required = createLaunchSchema({ id: "r", groups: [{ id: "g", fields: [{ id: "roleRef", kind: "select", label: "Role", required: true }] }] });
  const invalid = resolveLaunch(required, {});
  assert.equal(invalid.valid, false);
  assert.deepEqual(Object.keys(invalid.errors), ["roleRef"]);

  const permissionCatalog = normalizePermissionCatalog({
    rules: [{ id: "deny-rm", action: "deny", matcher: { kind: "bash", pattern: "rm" }, rationale: "Never remove files.", owner: "x", targetScope: "user" }],
  });
  const role = findRole(normalizeRoleCatalog({ roles: { "code.default": { description: "Impl.", managedBrowser: true, candidates: [{ runner: "codex" }] } } }), "code.default");
  const resolved = resolveLaunch(schema, { title: "x", maxTurns: 500, mode: "sandboxed", roleRef: "code.default" }, { role, permissionCatalog });
  assert.equal(resolved.valid, true);
  assert.ok(resolved.permissionSheet.some((s) => s.id.startsWith("rule:deny-rm")));
  assert.ok(resolved.permissionSheet.some((s) => s.source === "role"));
  assert.ok(resolved.permissionSheet.some((s) => s.source === "config"));
});
