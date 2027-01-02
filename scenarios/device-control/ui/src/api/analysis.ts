import { studioResponse } from "./client";
import { postAnalysis, type Permission, type RemoteSource } from "./studioAccount";

export const issues = [
  "unavailable",
  "navigation",
  "missing_element",
  "hidden",
  "disabled",
  "obstructed",
  "ambiguous",
  "expectation",
  "wait",
  "timeout",
  "unknown",
] as const;
export type Issue = (typeof issues)[number];
export type Source = "local" | RemoteSource;
export interface Evidence {
  execution_id: string;
  issue: Issue;
  locale: string;
}
export interface Offer {
  source: Source;
  max_cost_micros: number;
}
interface Preview {
  facts: Omit<Evidence, "execution_id"> & { action: string; step: number; steps: number; elapsed_ms: number };
  fingerprint: string;
  sources: Offer[];
  output_tokens: number;
}
export interface Finding {
  hypothesis: string;
  checks: string[];
  source: Source;
  model?: string;
  operation_id: string;
  cost_micros?: number;
  credits_charged?: number;
}

export class AnalysisError extends Error {
  constructor(
    readonly reason: "stale" | "unavailable" | "denied" | "uncertain" | "invalid",
    readonly operation?: string,
  ) {
    super(reason);
  }
}

function validCost(option: { source: string; max_cost_micros: number }) {
  const cost = option.max_cost_micros;
  if (option.source === "local") return cost === 0;
  return (
    (option.source === "own-key" || option.source === "vrooli-credits") &&
    Number.isSafeInteger(cost) &&
    cost > 0 &&
    cost <= 50_000
  );
}

export async function previewAnalysis(evidence: Evidence, signal: AbortSignal): Promise<Preview> {
  const { execution_id, issue, locale } = evidence;
  if (!issues.includes(issue)) throw new AnalysisError("invalid");
  const response = await studioResponse("/api/v1/studio/analysis/preview", {
    method: "POST",
    signal,
    body: JSON.stringify({ execution_id, issue, locale }),
  });
  if (response.status === 409) throw new AnalysisError("stale");
  if (response.status === 400) throw new AnalysisError("invalid");
  if (response.status === 401 || response.status === 403) throw new AnalysisError("denied");
  if (!response.ok) throw new AnalysisError("unavailable");
  const { facts, fingerprint, sources, output_tokens } = (await response.json()) as Preview;
  if (
    !fingerprint ||
    typeof fingerprint !== "string" ||
    facts.locale !== locale ||
    facts.issue !== issue ||
    typeof facts.action !== "string" ||
    ![facts.step, facts.steps, facts.elapsed_ms].every(
      (value) => Number.isSafeInteger(value) && value >= 0,
    ) ||
    facts.step > facts.steps ||
    !Number.isSafeInteger(output_tokens) ||
    output_tokens <= 0 ||
    !Array.isArray(sources) ||
    !sources.every(validCost) ||
    new Set(sources.map((o) => o.source)).size !== sources.length
  )
    throw new AnalysisError("invalid");
  const { action, step, steps, elapsed_ms } = facts;
  return {
    facts: { action, step, steps, elapsed_ms, issue, locale },
    fingerprint,
    sources: sources.map(({ source, max_cost_micros }) => ({ source, max_cost_micros })),
    output_tokens,
  };
}

export interface Selection {
  evidence: Evidence;
  preview: Preview;
  option: Offer;
  grant?: Permission;
  scope: string;
}

export async function analyze(selection: Selection): Promise<Finding> {
  const { evidence, preview, option, grant, scope } = selection;
  const { execution_id, issue, locale } = evidence;
  if (
    !preview.sources.includes(option) ||
    !validCost(option) ||
    preview.facts.issue !== issue ||
    preview.facts.locale !== locale
  )
    throw new AnalysisError("stale");
  const request = crypto.randomUUID();
  const { source, max_cost_micros } = option;
  const response = await postAnalysis(
    { execution_id, issue, locale, fingerprint: preview.fingerprint, source, max_cost_micros },
    request,
    scope,
    grant,
  ).catch(() => {
    throw new AnalysisError("uncertain", request);
  });
  if (!response) throw new AnalysisError("denied");
  const body = (await response.json().catch(() => null)) as (Partial<Finding> & { reason?: string }) | null;
  const operation = (typeof body?.operation_id === "string" && body.operation_id) || request;
  if (!response.ok) {
    if (response.status === 409) throw new AnalysisError("stale");
    if (response.status === 403 || response.status === 401) throw new AnalysisError("denied");
    if (response.status === 400) throw new AnalysisError("invalid");
    if (response.status === 503) throw new AnalysisError("unavailable");
    throw new AnalysisError("uncertain", operation);
  }
  if (
    !body?.operation_id ||
    body.source !== source ||
    !body.hypothesis ||
    typeof body.hypothesis !== "string" ||
    !Array.isArray(body.checks) ||
    !body.checks.every((check) => typeof check === "string")
  )
    throw new AnalysisError("uncertain", operation);
  return {
    source,
    hypothesis: body.hypothesis,
    checks: body.checks,
    operation_id: operation,
    model: typeof body.model === "string" ? body.model : undefined,
    cost_micros: Number.isFinite(body.cost_micros) ? body.cost_micros : undefined,
    credits_charged: Number.isFinite(body.credits_charged) ? body.credits_charged : undefined,
  };
}
