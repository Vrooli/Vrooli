import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { searchResourceInventory } from "../../api/resourceInventory";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { ResourceInventoryPanel } from "./ResourceInventoryPanel";

vi.mock("../../api/resourceInventory", () => ({ searchResourceInventory: vi.fn() }));

describe("ResourceInventoryPanel", () => {
  beforeEach(() => vi.clearAllMocks());

  it("renders bounded manifest evidence and keeps runtime condition unknown", async () => {
    vi.mocked(searchResourceInventory).mockResolvedValue({
      query: "qdrant ports", results: [{
        id: "resource-inventory:qdrant", title: "qdrant", score: 0.9, snippet: "Declared resource",
        path: "resources/qdrant/resource.json", evidenceBasis: "declared_resource_manifest_and_catalog", runtimeStatusKnown: false,
        resource: {
          resourceId: "qdrant", manifestName: "qdrant", identityConsistent: true, displayName: "Qdrant",
          description: "Vector database", driver: "docker", ports: [{ name: "http", protocol: "tcp", host: 6333, container: 6333 }],
          healthChecks: [{ type: "http", kind: "ready", targetDeclared: true, commandDeclared: false, expectedStatusCount: 1 }],
          dependencies: ["docker"], runtime: { imageDeclared: true, containerNameDeclared: true, commandDeclared: false, workingDirDeclared: false, volumeCount: 1, memoryLimitDeclared: false },
          registered: true, enabled: true, required: false, sourcePath: "resources/qdrant/resource.json", fingerprint: "sha256:manifest",
        },
      }],
      scan: { basis: "resource_catalog_and_resource_manifest", resourcesScanned: 42, resourcesFailed: 0, complete: true, runtimeStatusKnown: false },
      degradations: [],
    });
    renderWithProviders(<ResourceInventoryPanel />);
    fireEvent.change(screen.getByLabelText("Declared resource query"), { target: { value: "qdrant ports" } });
    fireEvent.click(screen.getByRole("button", { name: "Search declarations" }));
    expect(await screen.findByText(/Qdrant/)).toBeInTheDocument();
    expect(screen.getByText(/driver docker/)).toBeInTheDocument();
    expect(screen.getByText(/http tcp 6333→6333/)).toBeInTheDocument();
    expect(screen.getByText(/Current runtime condition: UNKNOWN/)).toBeInTheDocument();
    expect(screen.getByText(/Current runtime condition: UNKNOWN · not probed · health evidence does not establish dependency readiness/)).toBeInTheDocument();
    expect(screen.getByText("resources/qdrant/resource.json · sha256:manifest", { exact: false })).toBeInTheDocument();
    expect(searchResourceInventory).toHaveBeenCalledWith("qdrant ports", 10, false);
  });

  it("probes only when selected and renders owner health separately from declarations", async () => {
    vi.mocked(searchResourceInventory).mockResolvedValue({
      query: "resource driver", results: [{
        id: "resource-inventory:qdrant", title: "qdrant", score: 0.9, snippet: "Declared resource",
        path: "resources/qdrant/resource.json", evidenceBasis: "declared_resource_manifest_and_catalog", runtimeStatusKnown: true,
        runtimeStatus: { state: "UNHEALTHY", installed: true, running: true, healthKnown: true, healthy: false, evidenceBasis: "vrooli resource status qdrant --health-only", checkedAt: "2026-11-24T20:00:00Z" },
        resource: { resourceId: "qdrant", manifestName: "qdrant", identityConsistent: true, driver: "docker", ports: [], healthChecks: [], dependencies: [], runtime: { imageDeclared: true, containerNameDeclared: true, commandDeclared: false, workingDirDeclared: false, volumeCount: 0, memoryLimitDeclared: false }, registered: true, enabled: true, required: false, sourcePath: "resources/qdrant/resource.json", fingerprint: "sha256:manifest" },
      }],
      scan: { basis: "resource_catalog_and_resource_manifest+selected_resource_health_checks", resourcesScanned: 1, resourcesFailed: 0, complete: true, runtimeStatusKnown: true }, degradations: [],
    });
    renderWithProviders(<ResourceInventoryPanel />);
    fireEvent.click(screen.getByRole("checkbox", { name: /Probe health for up to 3 ranked resources/ }));
    fireEvent.click(screen.getByRole("button", { name: "Search and probe" }));
    expect(await screen.findByText(/Current runtime condition: UNHEALTHY/)).toBeInTheDocument();
    expect(screen.getByText(/vrooli resource status qdrant --health-only/)).toBeInTheDocument();
    expect(searchResourceInventory).toHaveBeenCalledWith("resource driver ports health check runtime shape", 10, true);
  });

  it("shows no-match and partial-scan degradation without implying absence or readiness", async () => {
    vi.mocked(searchResourceInventory).mockResolvedValue({
      query: "unrelated", results: [],
      scan: { basis: "resource_catalog_and_resource_manifest", resourcesScanned: 42, resourcesFailed: 1, complete: false, runtimeStatusKnown: false },
      degradations: [{ resource: "broken-resource", code: "manifest_unavailable", reason: "manifest could not be loaded" }],
    });
    renderWithProviders(<ResourceInventoryPanel />);
    fireEvent.change(screen.getByLabelText("Declared resource query"), { target: { value: "unrelated" } });
    fireEvent.click(screen.getByRole("button", { name: "Search declarations" }));
    expect(await screen.findByText(/No declaration matched this query/)).toBeInTheDocument();
    expect(screen.getByText(/not proof that a resource, runtime, or capability is absent/)).toBeInTheDocument();
    expect(screen.getByText(/manifest_unavailable: manifest could not be loaded/)).toBeInTheDocument();
    expect(screen.getByText(/catalog evidence is incomplete. Runtime status remains unknown/)).toBeInTheDocument();
  });
});
