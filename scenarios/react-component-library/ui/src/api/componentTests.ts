import {
  API_BASE,
  COMPONENT_TEST_TIMEOUT_MS,
  boundedFetch,
  createBoundedFetch,
  decodeApiError,
} from "./client";

const procedure = "/vrooli.react_component_library.v1.componenttests.ComponentTestsService";

/** A run waits its turn for the browser and then visits every story, so it outlives the interactive deadline. */
const runFetch = createBoundedFetch(COMPONENT_TEST_TIMEOUT_MS);

async function invoke<T>(
  method: string,
  body: Record<string, unknown>,
  send: typeof boundedFetch = boundedFetch,
): Promise<T> {
  const response = await send(`${API_BASE}${procedure}/${method}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json() as Promise<T>;
}

/**
 * One piece of persisted evidence. `json` is the Go `Evidence` struct
 * marshalled by the handler; a `fixture-checks` item carries the
 * `rcl-fixture-checks/v2` payload in its `fixtureChecks` field.
 */
export interface ComponentTestEvidence {
  kind: string;
  json: string;
}

export interface ComponentTestResult {
  stage: string;
  assetLibraryId: string;
  version: string;
  subject: string;
  verdict: string;
  message: string;
  remediation: string;
  ruleSource?: string;
  ruleDeclaredIn?: string;
  evidence?: ComponentTestEvidence[];
}
export interface ComponentTestArtifact {
  kind: string;
  label: string;
  storyId: string;
  assetLibraryId: string;
  version: string;
  reference: string;
}
export interface ComponentTestReport {
  id: string;
  rootLibraryId: string;
  rootVersion: string;
  includeClosure: boolean;
  verdict: string;
  results: ComponentTestResult[];
  artifacts?: ComponentTestArtifact[];
  /** Connect JSON sends an ISO string; keep this permissive instead of lying. */
  createdAt?: unknown;
  /**
   * True when running the test now would reuse this report (same source
   * revision and harness policy). Only an explicit `false` means the source
   * changed; absent means the server did not say.
   */
  current?: boolean;
  /**
   * Why `current` is false: the first input that moved since the run, as the
   * wire name of the `ReportStaleReason` enum. Absent (or unspecified) on a
   * current report; an unrecognised name is read as "did not say".
   */
  staleReason?: string;
}

/** What a run answered: the report, and whether it was served from an unchanged source. */
export interface ComponentTestRun {
  report: ComponentTestReport;
  /** True when no source changed since the report was made, so nothing re-ran. */
  reused: boolean;
}

export async function runComponentTest(input: {
  componentId: string;
  version: string;
  includeClosure: boolean;
}): Promise<ComponentTestRun> {
  const response = await invoke<{ report?: ComponentTestReport; reused?: boolean }>(
    "RunComponentTest",
    input,
    runFetch,
  );
  if (!response.report) throw new Error("The server returned no component test report.");
  return { report: response.report, reused: response.reused === true };
}
export async function getComponentTestReport(id: string): Promise<ComponentTestReport> {
  const response = await invoke<{ report?: ComponentTestReport }>("GetComponentTestReport", { id });
  if (!response.report) throw new Error("The server returned no component test report.");
  return response.report;
}
export async function listComponentTestReports(input: {
  componentId: string;
  version?: string;
  limit?: number;
}): Promise<ComponentTestReport[]> {
  const response = await invoke<{ reports?: ComponentTestReport[] }>(
    "ListComponentTestReports",
    input,
  );
  return response.reports ?? [];
}

/** One run or capture the API holds in front of the browser. */
export interface ComponentTestQueueEntry {
  label: string;
  running: boolean;
  /** 1-based place among those waiting; 0 while running. */
  position: number;
  /** True for the entry that is the run asked about. */
  yours: boolean;
}

export interface ComponentTestQueue {
  /** How many runs the API admits to the browser at once. */
  limit: number;
  /** Running entries first, then waiting ones in the order they will be served. */
  entries: ComponentTestQueueEntry[];
}

/** What the API's browser queue holds, with the caller's own run marked when both ids are given. */
export async function getComponentTestQueue(input: {
  componentId?: string;
  version?: string;
}): Promise<ComponentTestQueue> {
  const response = await invoke<{
    limit?: number;
    entries?: Array<Partial<ComponentTestQueueEntry>>;
  }>("GetComponentTestQueue", input);
  return {
    limit: response.limit ?? 0,
    entries: (response.entries ?? []).map((entry) => ({
      label: entry.label ?? "",
      running: entry.running === true,
      position: entry.position ?? 0,
      yours: entry.yours === true,
    })),
  };
}
