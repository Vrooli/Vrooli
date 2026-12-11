import { createClient, type CallOptions } from "@connectrpc/connect";
import { ApplicationReportService, LogEntrySchema, SelectedElementSchema } from "@vrooli/proto-types/portal/v1/appreports/appreports_pb";
import type { SelectedElement } from "@vrooli/proto-types/portal/v1/appreports/appreports_pb";
import { create } from "@bufbuild/protobuf";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { transport } from "./client";
import type { ChatAccess } from "./chat";

const client = createClient(ApplicationReportService, transport);
const REST_API_BASE = resolveApiBase({ appendSuffix: true });
function options(access?: ChatAccess): CallOptions | undefined {
  access?.signal.throwIfAborted();
  if (access?.account && (!access.account.token || access.account.expires <= Date.now())) throw new Error("Portal account authentication required");
  const result: CallOptions = {};
  if (access?.account) result.headers = { Authorization: `Bearer ${access.account.token}` };
  if (access?.signal) result.signal = access.signal;
  return result.headers || result.signal ? result : undefined;
}
export const submitApplicationReport = (input: { reportId: string; scenario: string; ownerUrl: string; variant: string; severity: string; title: string; description: string; screenshotPng: Uint8Array; logs: Array<{level:string;message:string;timestamp:string}>; selectedElement?: Omit<SelectedElement,"$typeName"> }, access?: ChatAccess) => client.submit({ reportId:input.reportId, scenario:input.scenario, ownerUrl:input.ownerUrl, instanceVariant:input.variant, severity:input.severity, title:input.title, description:input.description, screenshotPng:input.screenshotPng, logs:input.logs.map(item => create(LogEntrySchema,item)), selectedElement:input.selectedElement ? create(SelectedElementSchema,input.selectedElement) : undefined }, options(access));
export const reconcileApplicationReport = (reportId: string, access?: ChatAccess) => client.reconcile({ reportId }, options(access));

export type SwarmFixReceipt = { report_id: string; kind: string; name: string; status: "created" | "existing"; url: string };
export type SwarmFixInput = { reportId: string; scenario: string; ownerUrl: string; variant: string; severity: string; title: string; description: string; logs: Array<{level:string;message:string;timestamp:string}>; selectedElement?: Omit<SelectedElement,"$typeName"> };
async function postFix(path: string, input: SwarmFixInput & { intentDigest?: string }, access?: ChatAccess): Promise<Response> {
  const callOptions = options(access);
  if (!access?.account || !callOptions?.headers) throw new Error("Portal account authentication required");
  return fetch(buildApiUrl(path, { baseUrl: REST_API_BASE }), {
    method: "POST",
    headers: { ...callOptions.headers, "Content-Type": "application/json" },
    body: JSON.stringify({
      report_id: input.reportId,
      scenario: input.scenario,
      owner_url: input.ownerUrl,
      instance_variant: input.variant,
      severity: input.severity,
      title: input.title,
      description: input.description,
      logs: input.logs,
      selected_element: input.selectedElement,
      intent_digest: input.intentDigest,
    }),
    signal: access.signal,
    cache: "no-store",
  });
}
export async function prepareSwarmFix(input: SwarmFixInput, access?: ChatAccess): Promise<string> {
  const response = await postFix("application-fixes/prepare", input, access);
  if (!response.ok) throw new Error(`Swarm fix preparation failed (${response.status})`);
  const result = await response.json() as { intent_digest?: unknown };
  if (typeof result.intent_digest !== "string" || !result.intent_digest.startsWith("sha256:")) throw new Error("Swarm fix intent unavailable");
  return result.intent_digest;
}
export async function submitSwarmFix(input: SwarmFixInput & { intentDigest: string }, access?: ChatAccess): Promise<SwarmFixReceipt> {
  const response = await postFix("application-fixes", input, access);
  if (!response.ok) throw new Error(`Swarm fix submission failed (${response.status})`);
  return response.json() as Promise<SwarmFixReceipt>;
}
