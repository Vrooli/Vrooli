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

export type PlanAuditChapter = {
  chapter: number;
  title: string;
  headingLine: number;
  status: string;
  unavailableReason?: string;
  findings: PlanAuditFinding[];
  skipped?: { reason: string }[];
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

export function readPlanTitles(raw: string): {
  titles: string[];
} | null {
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
    const titles: string[] = [];
    for (const item of plan.chapters) {
      if (!item || typeof item !== "object") return null;
      const title = (item as { title?: unknown }).title;
      if (typeof title !== "string" || !title.trim()) return null;
      titles.push(title.trim());
    }
    return { titles };
  } catch {
    return null;
  }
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
  pieces: readonly { id: string; generation: number; text: string }[],
) {
  return [
    plan,
    piece.id,
    piece.title,
    piece.text,
    pieces.map((item) => [item.id, item.generation, item.text].join(":")),
  ].join("\u0000");
}
