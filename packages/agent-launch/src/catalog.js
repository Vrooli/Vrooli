// @vrooli/agent-launch — the authorization/permission catalog reader.
//
// A launch surface must show, in plain language, what the agent is permitted
// to do. This module reads the shared authorization catalog shape (the
// desired-permission catalog and the coding-role catalog) and turns it into
// readable statements. It is the one place the "what may this do" story is
// derived, so two launch surfaces cannot describe the same grant differently.

/** Decisions a permission rule can carry. */
export const DECISIONS = Object.freeze(["allow", "ask", "deny"]);

const DECISION_TONE = { allow: "success", ask: "warning", deny: "danger" };

function humanizeText(value) {
  if (typeof value !== "string") return "";
  const trimmed = value.trim();
  if (!trimmed) return "";
  return trimmed.charAt(0).toUpperCase() + trimmed.slice(1);
}

function asArray(value) {
  if (Array.isArray(value)) return value;
  if (value && typeof value === "object") return Object.values(value);
  return [];
}

/** Turn a matcher into a short readable phrase, keeping the raw pattern. */
export function describeMatcher(matcher) {
  if (!matcher) return { label: "unmatched rule", pattern: "" };
  const pattern = typeof matcher.pattern === "string" ? matcher.pattern : "";
  const kind = typeof matcher.kind === "string" ? matcher.kind : "rule";
  const readable = pattern.replace(/[*]+$/g, "").replace(/[._-]+/g, " ").trim();
  return {
    label: readable ? `${kind}: ${readable}` : kind,
    pattern,
  };
}

/**
 * Normalize the desired-permission catalog. Accepts the portable config file
 * or a proto-shaped object; both become the same rule list.
 */
export function normalizePermissionCatalog(raw) {
  const document = raw?.catalog ?? raw ?? {};
  const rules = asArray(document.rules).map((rule) => ({
    id: String(rule.id ?? ""),
    action: DECISIONS.includes(rule.action) ? rule.action : "allow",
    matcher: rule.matcher ? { kind: rule.matcher.kind ?? "", pattern: rule.matcher.pattern ?? "" } : null,
    rationale: typeof rule.rationale === "string" ? rule.rationale : "",
    owner: typeof rule.owner === "string" ? rule.owner : "",
    targetScope: typeof rule.targetScope === "string" ? rule.targetScope : "",
    requiresHardEnforcement: rule.requiresHardEnforcement === true,
  }));
  return {
    catalogId: document.metadata?.catalogId ?? document.metadata?.catalog_id ?? null,
    scopes: asArray(document.targetScopes).map(String),
    rules,
  };
}

/**
 * Normalize the coding-role catalog. Accepts the portable config file
 * (`roles` is a map) or a proto-shaped object (`roles` is a list).
 */
export function normalizeRoleCatalog(raw) {
  const document = raw?.catalog ?? raw ?? {};
  const rawRoles = document.roles ?? [];
  const entries = Array.isArray(rawRoles)
    ? rawRoles.map((role) => [role.roleRef ?? role.role_ref ?? "", role])
    : Object.entries(rawRoles);
  const roleList = entries.map(([key, role]) => ({
    roleRef: String(role.roleRef ?? role.role_ref ?? key ?? ""),
    intent: typeof role.intent === "string" ? role.intent : "",
    description: typeof role.description === "string" ? role.description : "",
    candidates: asArray(role.candidates).map((candidate) => ({
      runner: String(candidate.runner ?? candidate.runnerType ?? candidate.runner_type ?? ""),
      resourceRole: String(candidate.resourceRole ?? candidate.resource_role ?? ""),
    })),
    browserCandidates: asArray(role.browserCandidates).map((candidate) => ({
      runner: String(candidate.runner ?? ""),
      resourceRole: String(candidate.resourceRole ?? ""),
    })),
    managedBrowser: role.managedBrowser === true,
    selectedTabBrowser: role.selectedTabBrowser === true,
  }));
  return {
    defaultRole: String(document.defaultRole ?? document.default_role ?? ""),
    roles: roleList,
  };
}

export function findRole(roleCatalog, roleRef) {
  if (!roleCatalog || !roleRef) return null;
  return roleCatalog.roles.find((role) => role.roleRef === roleRef) ?? null;
}

/** One statement: a decision, a plain title, and the reason behind it. */
export function statement({ id, decision = "info", title, detail = null, source = "catalog" }) {
  return {
    id,
    decision,
    tone: decision === "info" ? "info" : (DECISION_TONE[decision] ?? "info"),
    title,
    detail,
    source,
  };
}

/** Every declared rule, turned into a plain-language statement. */
export function rulesToStatements(permissionCatalog) {
  if (!permissionCatalog) return [];
  return permissionCatalog.rules.map((rule) => {
    const matcher = describeMatcher(rule.matcher);
    const verb = rule.action === "deny" ? "Blocked" : rule.action === "ask" ? "Needs your approval" : "Allowed";
    const detailParts = [humanizeText(rule.rationale)];
    if (rule.requiresHardEnforcement) detailParts.push("Enforced by the runner, not only by the model.");
    return statement({
      id: `rule:${rule.id}`,
      decision: rule.action,
      title: `${verb} — ${matcher.label}`,
      detail: detailParts.filter(Boolean).join(" ") || null,
      source: "catalog",
      ...(rule.owner ? {} : {}),
    });
  });
}

/** The access a selected coding role itself grants (browser, runner candidates). */
export function roleAccessStatements(role) {
  if (!role) return [];
  const statements = [];
  statements.push(statement({
    id: `role:${role.roleRef}`,
    decision: "info",
    title: `Role — ${role.roleRef}`,
    detail: role.description || role.intent || null,
    source: "role",
  }));
  if (role.managedBrowser) {
    statements.push(statement({
      id: `role:${role.roleRef}:browser-managed`,
      decision: "info",
      title: "A separate isolated browser is available",
      detail: "The agent can browse and test in a browser of its own; your personal tabs are never shared.",
      source: "role",
    }));
  }
  if (role.selectedTabBrowser) {
    statements.push(statement({
      id: `role:${role.roleRef}:browser-selected`,
      decision: "ask",
      title: "Sharing one of your browser tabs needs your approval",
      detail: "The agent may ask to use a specific tab you choose; you keep control of sign-ins.",
      source: "role",
    }));
  }
  if (role.candidates.length > 0) {
    statements.push(statement({
      id: `role:${role.roleRef}:runner`,
      decision: "info",
      title: `Runner — ${role.candidates.map((candidate) => candidate.runner).join(", ")}`,
      detail: "The role resolves the runner and model through resource-owned policy when the run is created.",
      source: "role",
    }));
  }
  return statements;
}

/** Evaluate the host-declared, value-dependent statements (sandbox, network, ...). */
export function evaluateDeclaredStatements(permissionGroup, values) {
  if (!permissionGroup) return [];
  return permissionGroup.statements
    .filter((entry) => (entry.when ? entry.when(values) === true : true))
    .map((entry) => statement({
      id: entry.id,
      decision: entry.decision,
      title: entry.title,
      detail: entry.detail,
      source: "config",
    }));
}

/**
 * The full permission sheet for a launch: host statements, then role access,
 * then the declared catalog rules. Stable order, de-duplicated by id.
 */
export function permissionSheet({ permissionGroup, role, permissionCatalog, values = {} }) {
  const entries = [
    ...evaluateDeclaredStatements(permissionGroup, values),
    ...(permissionGroup?.showRoleAccess !== false ? roleAccessStatements(role) : []),
    ...(permissionGroup?.showCatalogRules !== false ? rulesToStatements(permissionCatalog) : []),
  ];
  const seen = new Set();
  return entries.filter((entry) => {
    if (seen.has(entry.id)) return false;
    seen.add(entry.id);
    return true;
  });
}

export function permissionSummary(sheet) {
  const counts = { allow: 0, ask: 0, deny: 0, info: 0 };
  for (const entry of sheet) counts[entry.decision] = (counts[entry.decision] ?? 0) + 1;
  return counts;
}
