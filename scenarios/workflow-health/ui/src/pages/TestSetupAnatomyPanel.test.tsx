import { renderWithProviders } from "../test-utils";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { searchTestSetup } from "../api/testSetup";
import { TestSetupAnatomyPanel } from "./TestSetupAnatomyPanel";

vi.mock("../api/testSetup", () => ({ searchTestSetup: vi.fn() }));

describe("TestSetupAnatomyPanel", () => {
  beforeEach(() => vi.clearAllMocks());

  it("renders setup provenance while keeping test health unknown", async () => {
    vi.mocked(searchTestSetup).mockResolvedValue({
      scenario: "web-console",
      query: "restore display mode fixture",
      scope: "one scenario browser workflow declarations",
      results: [{
        id: "web-console:bas/cases/01-foundation/01-terminal/continuity-catalog-orphan-mobile.json",
        scenario: "web-console",
        title: "Catalog orphan mobile",
        summary: "declared fixture restore-display-mode | test health UNKNOWN",
        path: "bas/cases/01-foundation/01-terminal/continuity-catalog-orphan-mobile.json",
        order: "02.01.02",
        phase: "UNKNOWN",
        executionMode: "mutating",
        reset: "none",
        fixtureRefs: ["restore-display-mode"],
        setupDependencies: ["bas/actions/restore-display-mode.json"],
        evidence: [{ path: "bas/registry.json", sha256: "deadbeef", role: "registry_declaration", relationship: "catalog.registry", basis: "source_file_sha256" }],
        score: 1,
        attestation: "DECLARED",
        testHealth: "UNKNOWN",
        runtimeObserved: "NOT_OBSERVED",
        mockFakeStatus: "UNKNOWN",
      }],
      inventory: [{ path: "bas/fixtures/dictation-reference.wav", sha256: "feedface", role: "fixture_inventory", relationship: "scenario-level inventory; not joined to a case unless a declaration references it", basis: "bounded_bas_path_scan" }],
      inventoryStatus: [{ category: "fixture", status: "OBSERVED", count: 1 }],
      degradations: [],
    } as never);

    renderWithProviders(<TestSetupAnatomyPanel />);
    fireEvent.click(screen.getByRole("button", { name: "Search setup" }));

    await waitFor(() => expect(screen.getByText(/test health UNKNOWN · runtime NOT_OBSERVED/)).toBeInTheDocument());
    expect(screen.getByTestId("setup-query-scope")).toHaveTextContent("scenario web-console; query “restore display mode fixture”");
    expect(screen.getByText(/attestation DECLARED/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Declared setup links" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Static inventory · not proof of case use" })).toBeInTheDocument();
    expect(screen.getByText(/do not show that setup ran, a fixture was consumed, or a test passed/)).toBeInTheDocument();
    expect(screen.getByText(/bas\/registry\.json · sha256:deadbeef/)).toBeInTheDocument();
    expect(screen.getByText(/fixture: OBSERVED \(1\)/)).toBeInTheDocument();
    expect(screen.getByText(/bas\/fixtures\/dictation-reference.wav · sha256:feedface/)).toBeInTheDocument();
    expect(screen.getByText(/phase UNKNOWN/)).toBeInTheDocument();
    expect(screen.getByText(/Fixture references: restore-display-mode/)).toBeInTheDocument();
    expect(screen.getByText(/mocks\/fakes UNKNOWN/)).toBeInTheDocument();
  });

  it("keeps unknown and degraded source evidence distinct from execution when inventory is partial", async () => {
    vi.mocked(searchTestSetup).mockResolvedValue({
      scenario: "sample-scenario",
      query: "seed fixture",
      scope: "scenario:sample-scenario browser workflow declarations; bounded static evidence",
      results: [{
        id: "sample-scenario:bas/cases/setup.json",
        scenario: "sample-scenario",
        title: "Setup case",
        summary: "fixture declaration UNKNOWN | test health UNKNOWN; execution NOT_OBSERVED",
        path: "bas/cases/setup.json",
        order: "UNKNOWN",
        phase: "UNKNOWN",
        executionMode: "",
        reset: "",
        fixtureRefs: [],
        setupDependencies: [],
        evidence: [{ path: "bas/cases/setup.json", sha256: "casehash", role: "test_definition", relationship: "catalog.case_path", basis: "source_file_sha256" }],
        score: 0.2,
        attestation: "PARTIAL",
        testHealth: "UNKNOWN",
        runtimeObserved: "NOT_OBSERVED",
        mockFakeStatus: "UNKNOWN",
      }],
      inventory: [],
      inventoryStatus: [{ category: "fixture", status: "UNKNOWN", count: 0 }],
      degradations: [{ code: "inventory_read_degraded", message: "One bounded setup directory was unavailable." }],
    } as never);

    renderWithProviders(<TestSetupAnatomyPanel />);
    fireEvent.click(screen.getByRole("button", { name: "Search setup" }));

    await waitFor(() => expect(screen.getByTestId("setup-degradation")).toHaveTextContent("inventory_read_degraded"));
    expect(screen.getByTestId("setup-query-scope")).toHaveTextContent("scenario sample-scenario; query “seed fixture”");
    expect(screen.getByText(/attestation PARTIAL/)).toBeInTheDocument();
    expect(screen.getByText(/phase UNKNOWN · test health UNKNOWN · runtime NOT_OBSERVED/)).toBeInTheDocument();
    expect(screen.getByText(/test_definition: bas\/cases\/setup\.json · sha256:casehash · relationship: catalog\.case_path/)).toBeInTheDocument();
    expect(screen.getByText(/fixture: UNKNOWN \(0\)/)).toBeInTheDocument();
    expect(screen.getByText(/not proof of case use/)).toBeInTheDocument();
    expect(screen.queryByText(/test health PASSED/i)).not.toBeInTheDocument();
  });
});
