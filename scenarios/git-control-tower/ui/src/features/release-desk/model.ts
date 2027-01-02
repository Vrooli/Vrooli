// Pure helpers for the Release Desk view. No transport, no React.
import type { ReleaseAreaRow, ReleaseDesk, ReleaseDraftSection, ReleaseStage } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";

export type DeskTab = "area" | "themes" | "draft" | "handoff";
export type AreaFilter = "all" | "new" | "changed" | "removed";
export type StepState = "done" | "active" | "running" | "pending" | "failed";

export function jobIsActive(state?: string): boolean {
  return state === "queued" || state === "running";
}

export function statusLetter(change: string): "A" | "M" | "D" {
  if (change === "new") return "A";
  if (change === "removed") return "D";
  return "M";
}

export function changeLabel(change: string): string {
  return change === "new" ? "New area" : change === "removed" ? "Removed area" : "Changed area";
}

export function short(sha: string | undefined, n = 7): string {
  return (sha ?? "").slice(0, n);
}

export function formatCount(value: number | bigint | undefined): string {
  return Number(value ?? 0).toLocaleString("en-US");
}

export function percent(part: number, whole: number): string {
  if (!whole) return "0%";
  return `${Math.round((part / whole) * 100)}%`;
}

export function clockTime(iso: string | undefined): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function shortDate(iso: string | undefined): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  return date.toLocaleDateString("en-US", { month: "short", day: "numeric" });
}

export function duration(ms: number | bigint | undefined): string {
  const total = Math.round(Number(ms ?? 0) / 1000);
  if (total < 60) return `${total} s`;
  const minutes = Math.round(total / 60);
  return minutes < 60 ? `${minutes} min` : `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
}

export function between(start?: string, end?: string): string {
  if (!start || !end) return "";
  const ms = new Date(end).getTime() - new Date(start).getTime();
  return Number.isFinite(ms) && ms >= 0 ? duration(ms) : "";
}

/** The area's name without its kind prefix, plus the prefix for muted display. */
export function areaName(row: Pick<ReleaseAreaRow, "key" | "label" | "kind">): { prefix: string; name: string } {
  const label = row.label || row.key;
  const slash = row.key.lastIndexOf("/");
  if (row.kind === "scenario") return { prefix: "", name: label.replace(/^scenarios\//, "") };
  if (slash > 0 && label === row.key) return { prefix: row.key.slice(0, slash + 1), name: row.key.slice(slash + 1) };
  return { prefix: row.kind === "package" ? "packages/" : "", name: label.replace(/^packages\//, "") };
}

export function filterAreas(areas: ReleaseAreaRow[], filter: AreaFilter): ReleaseAreaRow[] {
  if (filter === "all") return areas;
  return areas.filter((row) => row.change === filter);
}

export function byImpact(a: ReleaseAreaRow, b: ReleaseAreaRow): number {
  if (a.highlighted !== b.highlighted) return a.highlighted ? -1 : 1;
  const diff = Number(b.impact) - Number(a.impact);
  return diff !== 0 ? diff : a.key.localeCompare(b.key);
}

export function groupAreas(areas: ReleaseAreaRow[]): Array<{ change: "new" | "changed" | "removed"; rows: ReleaseAreaRow[] }> {
  const groups: Array<{ change: "new" | "changed" | "removed"; rows: ReleaseAreaRow[] }> = [
    { change: "new", rows: [] },
    { change: "changed", rows: [] },
    { change: "removed", rows: [] },
  ];
  for (const row of areas) {
    const change = row.change === "new" || row.change === "removed" ? row.change : "changed";
    groups.find((g) => g.change === change)?.rows.push(row);
  }
  for (const group of groups) group.rows.sort(byImpact);
  return groups.filter((g) => g.rows.length > 0);
}

export function isDeskActive(desk: ReleaseDesk | undefined): boolean {
  if (!desk) return false;
  const run = desk.run;
  if (areaRunActive(run?.areas?.state)) return true;
  if (jobIsActive(run?.themes?.state) || jobIsActive(run?.draft?.state)) return true;
  return (desk.draft?.sections ?? []).some((s) => jobIsActive(s.regenerateState));
}

export function areaRunActive(state?: string): boolean {
  return state === "running" || state === "cancelling";
}

function stageState(stage: ReleaseStage | undefined): StepState {
  switch (stage?.state) {
    case "succeeded":
      return "done";
    case "queued":
    case "running":
      return "running";
    case "failed":
    case "cancelled":
    case "interrupted":
      return "failed";
    default:
      return "pending";
  }
}

export interface RunSteps {
  areas: StepState;
  themes: StepState;
  draft: StepState;
  next: "summaries" | "themes" | "draft" | "handoff" | "wait" | "no-areas";
}

export function runSteps(desk: ReleaseDesk): RunSteps {
  const areas = desk.run?.areas;
  const included = desk.areas.filter((row) => !row.excluded);
  const needsSummaries = included.some((row) => row.summaryState !== "manual" && row.summaryState !== "summarized");
  let areaState: StepState = "done";
  if (areaRunActive(areas?.state)) areaState = "running";
  else if (areas?.state === "partial" || areas?.state === "failed") areaState = "failed";
  else if (needsSummaries) areaState = "active";
  const hasThemes = (desk.themes?.themes.length ?? 0) > 0;
  let themes = stageState(desk.run?.themes);
  if (themes === "pending" && hasThemes) themes = "done";
  const hasDraft = Boolean(desk.draft?.title);
  let draft = stageState(desk.run?.draft);
  if (draft === "pending" && hasDraft) draft = "done";
  let next: RunSteps["next"] = "handoff";
  if (areaState === "running" || themes === "running" || draft === "running") next = "wait";
  else if (hasDraft) next = "handoff";
  else if (hasThemes) next = "draft";
  else if (included.length === 0) next = "no-areas";
  else if (areaState === "active") next = "summaries";
  else next = "themes";
  if (next === "themes" && themes === "pending") themes = "active";
  if (next === "draft" && draft === "pending") draft = "active";
  return { areas: areaState, themes, draft, next };
}

/** Sources cited by a draft block, grouped by area. "area#2" cites claim 2. */
export function citedAreas(sourceIds: string[]): Array<{ areaKey: string; claims: number[] }> {
  const byArea = new Map<string, number[]>();
  for (const id of sourceIds) {
    const [areaKey, claim] = id.split("#");
    if (!areaKey) continue;
    const claims = byArea.get(areaKey) ?? [];
    const n = Number(claim);
    if (claim && Number.isInteger(n) && n > 0) claims.push(n);
    byArea.set(areaKey, claims);
  }
  return [...byArea.entries()].map(([areaKey, claims]) => ({ areaKey, claims }));
}

export function sectionLabel(section: ReleaseDraftSection): string {
  if (section.kind === "overview") return "Overview";
  if (section.kind === "getting_started") return "Getting started";
  if (section.kind === "road_ahead") return "Road ahead";
  if (section.kind === "retired") return "Retired";
  if (section.kind === "contributors") return "Contributors";
  return section.heading.split(":")[0] || section.heading;
}

/** Splits "Name: tagline" so the name can be bold, as in the published style. */
export function splitHeading(heading: string): { name: string; tagline: string } {
  const i = heading.indexOf(":");
  if (i <= 0) return { name: heading, tagline: "" };
  return { name: heading.slice(0, i), tagline: heading.slice(i + 1).trim() };
}

export const privacyCategoryLabel: Record<string, string> = {
  redaction: "Redacted text",
  internal_id: "Internal ID",
  money: "Money",
  private_plan: "Private plan",
  partner: "Partner detail",
  contact: "Email address",
  local_path: "Local path",
  person: "Private person",
  private_term: "Private term",
  unsourced: "No source",
};

export function categoryLabel(category: string): string {
  return privacyCategoryLabel[category] ?? category.replace(/_/g, " ");
}
