import { renderWithProviders } from "../test-utils";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { searchScenarioPhaseEvidence } from "../api/phaseEvidence";
import { ScenarioPhaseEvidencePanel } from "./ScenarioPhaseEvidencePanel";

vi.mock("../api/phaseEvidence", () => ({ searchScenarioPhaseEvidence: vi.fn() }));

describe("ScenarioPhaseEvidencePanel", () => {
  beforeEach(() => vi.clearAllMocks());

  it("shows phase findings with digest-backed freshness and scope", async () => {
    vi.mocked(searchScenarioPhaseEvidence).mockResolvedValue({
      scenario: "workflow-health", scope: "scenario:workflow-health", source: "durable ledger", basis: "latest run", currentTestHealth: "UNKNOWN",
      results: [{ id: "phase-1", title: "workflow-health Workflow Health validation phase", scenario: "workflow-health", runId: "run-1", runState: "completed", phase: "assets", phaseStatus: "STATUS_FAILED", createdAt: "2026-11-24T00:00:00Z", completedAt: "2026-11-24T00:01:00Z", specVersion: "v1", freshness: { state: "CURRENT", reason: "identities match", scopes: [{ scope: "test-genie", state: "CURRENT", capturedIdentity: "sha-a", currentIdentity: "sha-a" }] }, findings: [{ code: "broken", severity: "ERROR", red: true, title: "Broken fixture", message: "fixture is missing", location: "bas/fixture.json", remediation: "restore it", evidence: [] }], source: "durable ledger", basis: "latest run" }], degradations: [],
    });

    renderWithProviders(<ScenarioPhaseEvidencePanel />);
    fireEvent.click(screen.getByRole("button", { name: "Search latest evidence" }));
    await waitFor(() => expect(screen.getByTestId("phase-freshness")).toHaveTextContent("CURRENT"));
    expect(screen.getByTestId("current-test-health")).toHaveTextContent("Current test health: UNKNOWN");
    expect(screen.getByText(/RED finding: Broken fixture/)).toBeInTheDocument();
    expect(screen.getByText(/captured sha-a · current sha-a/)).toBeInTheDocument();
    expect(searchScenarioPhaseEvidence).toHaveBeenCalledWith("workflow-health", "latest validation phase errors");
  });

  it("keeps stale evidence visibly stale and reports absent latest evidence", async () => {
    vi.mocked(searchScenarioPhaseEvidence).mockResolvedValueOnce({ scenario: "workflow-health", scope: "scenario:workflow-health", source: "ledger", basis: "latest", currentTestHealth: "UNKNOWN", results: [{ id: "phase-2", title: "phase", scenario: "workflow-health", runId: "run-2", runState: "completed", phase: "assets", phaseStatus: "STATUS_OK", createdAt: "", specVersion: "", freshness: { state: "STALE", reason: "source changed", scopes: [] }, findings: [], source: "ledger", basis: "latest" }], degradations: [{ code: "source_freshness_stale", reason: "source changed" }] });
    renderWithProviders(<ScenarioPhaseEvidencePanel />);
    fireEvent.click(screen.getByRole("button", { name: "Search latest evidence" }));
    await waitFor(() => expect(screen.getByTestId("phase-freshness")).toHaveTextContent("STALE"));
    expect(screen.getByText(/source_freshness_stale: source changed/)).toBeInTheDocument();

    vi.mocked(searchScenarioPhaseEvidence).mockResolvedValueOnce({ scenario: "workflow-health", scope: "scenario:workflow-health", source: "ledger", basis: "latest", currentTestHealth: "UNKNOWN", results: [], degradations: [{ code: "latest_run_not_terminal", reason: "no older run substituted" }] });
    fireEvent.click(screen.getByRole("button", { name: "Search latest evidence" }));
    await waitFor(() => expect(screen.getByText(/Older results are not substituted/)).toBeInTheDocument());
  });
});
