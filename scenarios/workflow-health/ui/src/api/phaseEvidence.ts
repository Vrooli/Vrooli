import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";

export type PhaseEvidenceFinding = {
  code: string;
  severity: string;
  red: boolean;
  title: string;
  message: string;
  location: string;
  remediation: string;
  evidence: Array<{ kind: string; summary: string; locator: string }>;
};

export type ScenarioPhaseEvidence = {
  id: string;
  title: string;
  scenario: string;
  runId: string;
  runState: string;
  phase: string;
  phaseStatus: string;
  createdAt: string;
  completedAt?: string;
  specVersion: string;
  freshness: {
    state: "CURRENT" | "STALE" | "UNKNOWN";
    reason: string;
    scopes: Array<{ scope: string; state: string; capturedIdentity?: string; currentIdentity?: string; reason?: string }>;
  };
  findings: PhaseEvidenceFinding[];
  source: string;
  basis: string;
};

export type ScenarioPhaseEvidenceResponse = {
  scenario: string;
  scope: string;
  source: string;
  basis: string;
  // This endpoint never establishes live test pass/fail state from a
  // historical durable validation record.
  currentTestHealth: "UNKNOWN";
  results: ScenarioPhaseEvidence[];
  degradations: Array<{ code: string; reason: string }>;
};

export async function searchScenarioPhaseEvidence(scenario: string, query: string, limit = 5): Promise<ScenarioPhaseEvidenceResponse> {
  const response = await fetch(buildApiUrl("/api/v1/search/scenario-phase-evidence", { baseUrl: resolveApiBase({ appendSuffix: true }) }), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    cache: "no-store",
    body: JSON.stringify({ scenario, query, limit: Math.min(10, Math.max(1, limit)) }),
  });
  if (!response.ok) throw new Error(`Phase evidence request failed (${response.status}).`);
  return (await response.json()) as ScenarioPhaseEvidenceResponse;
}
