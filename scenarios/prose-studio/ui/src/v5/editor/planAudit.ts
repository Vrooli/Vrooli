import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE, decodeApiError } from "../../api/client";

export type PlanAuditFinding = {
  kind: string;
  severity: string;
  summary: string;
  explanation: string;
  actualQuote: string;
  planQuote: string;
  chapter: number;
  chapterTitle: string;
  line: number;
  endLine: number;
  chapterLine: number;
  planField: string;
  planLine?: number;
};

export type PlanAuditSkipEvidence = {
  actualQuote: string;
  planQuote: string;
  line: number;
  planField: string;
  planLine?: number;
};

export type PlanAuditSkip = {
  reason: string;
  evidence?: PlanAuditSkipEvidence;
};

export type PlanAuditChapter = {
  chapter: number;
  title: string;
  headingLine: number;
  status: string;
  unavailableReason?: string;
  findings: PlanAuditFinding[];
  skipped?: PlanAuditSkip[];
};

export type PlanAuditResponse = {
  status: string;
  notice: string;
  planTitle?: string;
  localOnly: boolean;
  uploaded: boolean;
  stored: boolean;
  automaticApproval: boolean;
  humanReview: string;
  guarantee: string;
  unavailableReason?: string;
  summary: {
    chaptersRequested: number;
    chaptersAudited: number;
    assertions: number;
    skipped: number;
  };
  chapters: PlanAuditChapter[];
};

export type PlanAuditInput = {
  plan: string;
  manuscript: string;
  chapter: number;
};

export type PlanChapterSpec = {
  title: string;
  brief: string;
  carry: string;
  ending: string;
  minWords?: number;
  maxWords?: number;
  anchors: string[];
};

export type ParsedPlan = {
  title: string;
  continuity: string;
  chapters: PlanChapterSpec[];
};

export type PlanChapterMatch =
  | { status: "matched"; chapter: number }
  | { status: "not-found" }
  | { status: "ambiguous"; chapters: number[] };

export async function auditPlan(
  input: PlanAuditInput,
  signal?: AbortSignal,
): Promise<PlanAuditResponse> {
  const response = await fetch(
    buildApiUrl("/api/v1/studio/manuscript/audit", { baseUrl: API_BASE }),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      cache: "no-store",
      body: JSON.stringify(input),
      signal,
    },
  );
  if (!response.ok) throw await decodeApiError(response);
  return (await response.json()) as PlanAuditResponse;
}

function optionalLimit(value: unknown): number | undefined | null {
  if (value === undefined) return undefined;
  if (typeof value !== "number" || !Number.isFinite(value) || value < 0)
    return null;
  return value;
}

export function parsePlan(raw: string): ParsedPlan | null {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return null;
    const plan = parsed as {
      title?: unknown;
      continuity?: unknown;
      chapters?: unknown;
    };
    if (
      typeof plan.title !== "string" ||
      !plan.title.trim() ||
      typeof plan.continuity !== "string" ||
      !plan.continuity.trim() ||
      !Array.isArray(plan.chapters) ||
      plan.chapters.length === 0
    )
      return null;
    const chapters: PlanChapterSpec[] = [];
    for (const item of plan.chapters) {
      if (!item || typeof item !== "object") return null;
      const chapter = item as Record<string, unknown>;
      if (typeof chapter.title !== "string" || !chapter.title.trim())
        return null;
      const brief = chapter.brief ?? "";
      const carry = chapter.carry ?? "";
      const ending = chapter.ending ?? "";
      if (
        typeof brief !== "string" ||
        typeof carry !== "string" ||
        typeof ending !== "string"
      )
        return null;
      const minWords = optionalLimit(chapter.minWords);
      const maxWords = optionalLimit(chapter.maxWords);
      if (minWords === null || maxWords === null) return null;
      const rawAnchors = chapter.anchors ?? [];
      if (
        !Array.isArray(rawAnchors) ||
        !rawAnchors.every((anchor) => typeof anchor === "string")
      )
        return null;
      const anchors: string[] = [];
      for (const anchor of rawAnchors) {
        if (typeof anchor !== "string") return null;
        anchors.push(anchor);
      }
      chapters.push({
        title: chapter.title.trim(),
        brief,
        carry,
        ending,
        minWords,
        maxWords,
        anchors,
      });
    }
    return {
      title: plan.title,
      continuity: plan.continuity,
      chapters,
    };
  } catch {
    return null;
  }
}

export function readPlanTitles(raw: string): {
  titles: string[];
} | null {
  const plan = parsePlan(raw);
  return plan ? { titles: plan.chapters.map((chapter) => chapter.title) } : null;
}

function stripChapterNumber(text: string, chapter: number): string | null {
  const dot = text.indexOf(". ");
  if (dot <= 0 || text[0] === "0") return null;
  const digits = text.slice(0, dot);
  if (!/^[1-9][0-9]*$/.test(digits)) return null;
  if (digits !== String(chapter)) return null;
  const base = text.slice(dot + 2).trim();
  return base || null;
}

export function headingMatchesPlanTitle(
  heading: string,
  planTitle: string,
  chapter: number,
): boolean {
  const title = heading.trim();
  const target = planTitle.trim();
  if (title === target) return true;
  const titleBase = stripChapterNumber(title, chapter);
  if (titleBase !== null && titleBase === target) return true;
  const targetBase = stripChapterNumber(target, chapter);
  if (targetBase !== null && targetBase === title) return true;
  return false;
}

export function matchPlanChapter(
  titles: readonly string[],
  heading: string,
): PlanChapterMatch {
  const matches: number[] = [];
  titles.forEach((title, index) => {
    if (headingMatchesPlanTitle(heading, title, index + 1))
      matches.push(index + 1);
  });
  if (matches.length === 0) return { status: "not-found" };
  if (matches.length > 1) return { status: "ambiguous", chapters: matches };
  const chapter = matches[0];
  if (chapter === undefined) return { status: "not-found" };
  return { status: "matched", chapter };
}

export function auditManuscriptText(
  pieces: readonly { title: string; text: string }[],
) {
  return pieces
    .map((item) => "## " + item.title + "\n\n" + item.text)
    .join("\n\n");
}

export function auditKey(
  plan: string,
  piece: { id: string; title: string; text: string },
  pieces: readonly {
    id: string;
    generation: number;
    title?: string;
    text: string;
  }[],
) {
  return [
    plan,
    piece.id,
    piece.title,
    piece.text,
    pieces.map((item) =>
      [item.id, item.generation, item.title ?? "", item.text].join(":"),
    ),
  ].join("\u0000");
}
