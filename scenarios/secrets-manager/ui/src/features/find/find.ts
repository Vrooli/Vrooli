import type { VaultItem } from "../../lib/passwordManagerApi";

// The design's Find: "From anywhere. / or Ctrl/Cmd-K, arrows, Enter signs in."
// This module is the pure half: what the results are and how they rank. The
// star narrows as you type, so a name that starts with the words comes first.

export type FindTarget =
  | { kind: "login"; id: string; name: string; meta: string }
  | { kind: "page"; id: string; name: string; meta: string };

export type FindResult = FindTarget & { score: number };

const PAGE_TARGETS: FindTarget[] = [
  { kind: "page", id: "vault", name: "Passwords", meta: "Your logins and keys" },
  { kind: "page", id: "access", name: "Access control", meta: "Who may open what" },
  { kind: "page", id: "agents", name: "Agents", meta: "Who may open what" },
  { kind: "page", id: "checkup", name: "Checkup", meta: "What to put right" },
  { kind: "page", id: "activity", name: "Timeline", meta: "What happened" },
  { kind: "page", id: "recovery", name: "Recovery", meta: "Backups and restore" },
  { kind: "page", id: "sources", name: "Sources", meta: "Providers" },
  { kind: "page", id: "settings", name: "Settings", meta: "How things stand" }
];

export function loginTargets(items: VaultItem[]): FindTarget[] {
  return items.map((item) => ({
    kind: "login",
    id: item.id,
    name: item.name,
    meta: [item.username, item.uri].filter(Boolean).join(" · ")
  }));
}

// searchFind ranks results: a name that starts with the words first, then a
// name match, then a username or origin match. Pages are named too. An empty
// query shows the pages and the most recent logins, so Find is never blank.
export function searchFind(query: string, items: VaultItem[], limit = 12): FindResult[] {
  const targets = [...PAGE_TARGETS, ...loginTargets(items)];
  const needle = query.trim().toLowerCase();
  if (!needle) {
    return targets.slice(0, limit).map((target) => ({ ...target, score: 0 }));
  }
  const scored: FindResult[] = [];
  for (const target of targets) {
    const name = target.name.toLowerCase();
    if (name.startsWith(needle)) {
      scored.push({ ...target, score: 0 });
    } else if (name.includes(needle)) {
      scored.push({ ...target, score: 1 });
    } else if (target.meta.toLowerCase().includes(needle)) {
      scored.push({ ...target, score: 2 });
    }
  }
  return scored.sort((left, right) => left.score - right.score || left.name.localeCompare(right.name)).slice(0, limit);
}
