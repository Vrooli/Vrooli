import { validTranscriptTarget, validateSnippets } from "@vrooli/audio-capture-browser";
import { dictionaryLimit } from "../features/dictation-studio/dictionary";

function check(ok: unknown, field: string): asserts ok {
  if (!ok) throw new Error(`Invalid or unsupported writing ${field}`);
}

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function array(value: unknown): value is unknown[] {
  return Array.isArray(value);
}

function terms(value: unknown, field: string): string[] {
  if (value === undefined) return [];
  check(array(value) && value.every((item): item is string =>
    typeof item === "string" && !!item.trim() && !/\p{Cc}/u.test(item)), field);
  return value;
}

const local = ["locale", "target", "before", "route", "send", "execute", "external_egress"];
const inputs = [...local, "spoken", "mode", "style", "selection", "project", "vocabulary",
  "allowed_paths", "snippets", "languages", "nearby_text", "segment_texts"];

function checkLocal(value: Record<string, unknown>, defaults: boolean) {
  check(Object.keys(value).every(key => (defaults ? local : inputs).includes(key)), "input keys");
  const { route, target, locale, before } = value;
  check(route === undefined || route === "local", "route");
  check(target === undefined || target === "isolated editable field" || (!defaults && target === "chat"), "target");
  check(locale === undefined || typeof locale === "string", "locale");
  check(before === undefined || typeof before === "string" && !before.includes("\r"), "before");
  for (const key of ["send", "execute", "external_egress"]) {
    check(value[key] === undefined || value[key] === false, key);
  }
}

function turn(input: unknown, defaults: Record<string, unknown>) {
  check(object(input), "input");
  checkLocal(input, false);
  const { spoken, mode, style, project = "", selection, snippets = {}, nearby_text: nearby } = input;
  const before = input.before ?? defaults.before;
  const locale = input.locale ?? defaults.locale ?? "en";
  check(typeof before === "string" && typeof locale === "string", "defaults");
  check(typeof spoken === "string", "spoken text");
  const { segment_texts: segments = [] } = input;
  check(array(segments) && segments.every((s): s is string => typeof s === "string"), "segment_texts");
  check(typeof project === "string" && project.length <= 60 && project.normalize().trim() === project, "project");
  check(nearby === undefined || typeof nearby === "string", "nearby_text");
  // A multilingual transcript can still have one selected editor locale.
  terms(input.languages, "languages");
  check(style === undefined || style === "email" && (mode === undefined || mode === "email"), "style");
  check(mode === undefined || typeof mode === "string", "mode");
  check(selection === undefined || array(selection) && selection.length === 2, "selection");
  const [start, end] = selection ?? [before.length, before.length];
  check(typeof start === "number" && typeof end === "number" && validTranscriptTarget({ value: before, start, end }), "selection");
  const dictionary = [...terms(input.vocabulary, "vocabulary"), ...terms(input.allowed_paths, "allowed_paths")].join("\n");
  check(dictionary.length <= dictionaryLimit, "dictionary size");
  check(object(snippets), "snippets");
  const entries = validateSnippets(Object.entries(snippets).map(([phrase, text]) => ({ phrase, text })));
  const expand = mode === "expand";
  check(!expand || entries.length, "snippet expansion");
  // Code paths are dictionary terms. Expansion is a separate one-turn control.
  const next = expand || mode === "code" ? "plain" : mode ?? style ?? "plain";
  return { spoken, segments, before, start, end, locale, mode: next, expand, dictionary, entries, project, nearby };
}

/** Read inputs only. The independent evaluator owns expected fields and scoring. */
export function writingCases(plan: unknown) {
  check(object(plan) && object(plan.defaults) && typeof plan.defaults.before === "string" && array(plan.cases), "plan");
  const { defaults, cases } = plan;
  checkLocal(defaults, true);
  const ids = new Set<string>();
  const rows = cases.flatMap((row: unknown, index) => {
    check(object(row) && typeof row.stage === "string", "case");
    if (row.stage !== "writing") return [];
    const { id } = row;
    check(typeof id === "string" && id.trim() && !ids.has(id), "case id");
    ids.add(id);
    return [{ id, index, ...turn(row.input, defaults) }];
  });
  check(rows.length, "case count");
  return rows;
}
