import type { ConceptSummary } from "../../api/studio";
import { humanizeId } from "../../lib/bookFormat";

export function matches(concept: ConceptSummary, needle: string): boolean {
  if (!needle) return true;
  return [concept.title, concept.subtitle, concept.book_type, humanizeId(concept.book_type), concept.template_id, concept.featured_version, concept.key]
    .some((value) => (value ?? "").toLowerCase().includes(needle));
}

export function exampleGroups(all: ConceptSummary[], fallback: string) {
  const groups = new Map<string, ConceptSummary[]>();
  for (const item of all.filter((c) => c.stage === "showcase")) {
    const label = humanizeId(item.book_type || item.template_id) || fallback;
    const rows = groups.get(label) ?? [];
    rows.push(item);
    groups.set(label, rows);
  }
  return [...groups].sort(([a], [b]) => a.localeCompare(b)).map(([label, rows]) => ({
    id: label, label, collapsed: false, rows: rows.sort((a, b) => a.title.localeCompare(b.title)),
  }));
}
