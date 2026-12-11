import { buildApiUrl } from "@vrooli/api-base";

import type { ChatAccess } from "./chat";
import { API_BASE, decodeApiError } from "./client";

export type LearningRunRequest = {
  request_id: string;
  target: string;
  workflow_id: string;
  workflow_version: string;
  device_id: string;
  context_key: string;
  flow_id: string;
  flow_version: string;
};

export type LearningReportEnvelope = {
  report_id: string;
  status: string;
  report: Record<string, unknown>;
};

function authHeaders(access?: ChatAccess): HeadersInit {
  access?.signal.throwIfAborted();
  if (!access?.account || !access.account.token || access.account.expires <= Date.now()) {
    throw new Error("A signed-in Portal account is required to access learning reports");
  }
  return { Authorization: `Bearer ${access.account.token}`, "Content-Type": "application/json" };
}

async function readEnvelope(response: Response): Promise<LearningReportEnvelope> {
  if (!response.ok) throw await decodeApiError(response);
  const value: unknown = await response.json();
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("Learning report response is unavailable");
  const envelope = value as Partial<LearningReportEnvelope>;
  if (typeof envelope.report_id !== "string" || typeof envelope.status !== "string" || !envelope.report || typeof envelope.report !== "object" || Array.isArray(envelope.report)) {
    throw new Error("Learning report response is incomplete");
  }
  return envelope as LearningReportEnvelope;
}

export async function startLearningRun(request: LearningRunRequest, access?: ChatAccess, signal?: AbortSignal): Promise<LearningReportEnvelope> {
  const response = await fetch(buildApiUrl("/v1/learning-runs", { baseUrl: API_BASE }), {
    method: "POST",
    headers: authHeaders(access),
    body: JSON.stringify(request),
    cache: "no-store",
    signal: signal ?? access?.signal,
  });
  access?.signal.throwIfAborted();
  return readEnvelope(response);
}

export async function getLearningReport(reportId: string, access?: ChatAccess, signal?: AbortSignal): Promise<LearningReportEnvelope> {
  const response = await fetch(buildApiUrl(`/v1/learning-reports/${encodeURIComponent(reportId)}`, { baseUrl: API_BASE }), {
    method: "GET",
    headers: authHeaders(access),
    cache: "no-store",
    signal: signal ?? access?.signal,
  });
  access?.signal.throwIfAborted();
  return readEnvelope(response);
}
