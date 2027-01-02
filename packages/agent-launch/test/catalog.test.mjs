import { test } from "node:test";
import assert from "node:assert/strict";
import {
  describeMatcher,
  evaluateDeclaredStatements,
  findRole,
  normalizePermissionCatalog,
  normalizeRoleCatalog,
  permissionSheet,
  permissionSummary,
  roleAccessStatements,
  rulesToStatements,
} from "../src/catalog.js";
import { createLaunchSchema } from "../src/schema.js";

const permissionConfig = {
  schemaVersion: 1,
  metadata: { catalogId: "agent-manager-coding-permission-policy", updatedAt: "2026-12-20" },
  targetScopes: ["user"],
  rules: [
    { id: "deny-git-push", action: "deny", matcher: { kind: "bash", pattern: "git push*" }, rationale: "Pushing publishes to the shared remote.", owner: "agent-manager", targetScope: "user", requiresHardEnforcement: false },
    { id: "ask-git-commit", action: "ask", matcher: { kind: "bash", pattern: "git commit*" }, rationale: "Committing writes shared history.", owner: "agent-manager", targetScope: "user", requiresHardEnforcement: false },
    { id: "allow-read", action: "allow", matcher: { kind: "bash", pattern: "rg*" }, rationale: "Reading is safe.", owner: "agent-manager", targetScope: "user", requiresHardEnforcement: true },
  ],
};

const roleConfig = {
  schemaVersion: 1,
  defaultRole: "code.default",
  roles: {
    "code.default": { description: "Implementation.", intent: "balanced coding", managedBrowser: true, selectedTabBrowser: true, candidates: [{ runner: "codex", resourceRole: "code.default" }] },
  },
};

test("describeMatcher produces a readable phrase and keeps the pattern", () => {
  assert.deepEqual(describeMatcher({ kind: "bash", pattern: "git push*" }), { label: "bash: git push", pattern: "git push*" });
});

test("normalizePermissionCatalog accepts the portable config document", () => {
  const catalog = normalizePermissionCatalog(permissionConfig);
  assert.equal(catalog.catalogId, "agent-manager-coding-permission-policy");
  assert.deepEqual(catalog.scopes, ["user"]);
  assert.equal(catalog.rules.length, 3);
  assert.equal(catalog.rules[0].action, "deny");
});

test("normalizePermissionCatalog tolerates a proto-shaped wrapper", () => {
  const catalog = normalizePermissionCatalog({ catalog: { metadata: { catalog_id: "x" }, targetScopes: [], rules: [] } });
  assert.equal(catalog.catalogId, "x");
});

test("normalizeRoleCatalog accepts both a role map and a role list", () => {
  const fromMap = normalizeRoleCatalog(roleConfig);
  assert.equal(fromMap.defaultRole, "code.default");
  assert.equal(fromMap.roles[0].roleRef, "code.default");
  const fromList = normalizeRoleCatalog({ defaultRole: "r", roles: [{ roleRef: "r", candidates: [{ runnerType: "codex", resource_role: "x" }] }] });
  assert.equal(fromList.roles[0].candidates[0].resourceRole, "x");
});

test("rulesToStatements maps each decision to plain language", () => {
  const statements = rulesToStatements(normalizePermissionCatalog(permissionConfig));
  assert.equal(statements[0].decision, "deny");
  assert.equal(statements[0].tone, "danger");
  assert.match(statements[0].title, /^Blocked — bash: git push/);
  assert.equal(statements[1].decision, "ask");
  assert.match(statements[1].title, /^Needs your approval/);
  assert.match(statements[2].detail, /Enforced by the runner/);
});

test("roleAccessStatements describes browser and runner access", () => {
  const role = findRole(normalizeRoleCatalog(roleConfig), "code.default");
  const titles = roleAccessStatements(role).map((s) => s.title).join(" | ");
  assert.match(titles, /A separate isolated browser/);
  assert.match(titles, /Sharing one of your browser tabs/);
  assert.match(titles, /Runner — codex/);
});

test("permissionSheet merges declared, role and catalog statements without duplicates", () => {
  const schema = createLaunchSchema({
    id: "s",
    groups: [
      { id: "p", kind: "permission", title: "What this agent may do", statements: [
        { id: "toggles", title: "No approval prompts", decision: "warning", when: (v) => v.skip === true },
        { id: "always", title: "Sandboxed", decision: "info", when: () => true },
      ] },
    ],
  });
  const group = schema.groups[0];
  const role = findRole(normalizeRoleCatalog(roleConfig), "code.default");
  const sheet = permissionSheet({ permissionGroup: group, role, permissionCatalog: normalizePermissionCatalog(permissionConfig), values: { skip: true } });
  const ids = sheet.map((s) => s.id);
  assert.equal(new Set(ids).size, ids.length, "no duplicate statements");
  assert.deepEqual(ids.slice(0, 2), ["toggles", "always"]);
  assert.ok(ids.includes("rule:deny-git-push"));
  const counts = permissionSummary(sheet);
  assert.equal(counts.deny, 1);
  assert.equal(counts.warning ?? counts.ask, 1);
});

test("evaluateDeclaredStatements filters by when", () => {
  const schema = createLaunchSchema({ id: "s", groups: [{ id: "p", kind: "permission", statements: [{ id: "x", title: "X", when: (v) => v.on === true }] }] });
  assert.equal(evaluateDeclaredStatements(schema.groups[0], { on: false }).length, 0);
  assert.equal(evaluateDeclaredStatements(schema.groups[0], { on: true }).length, 1);
});
