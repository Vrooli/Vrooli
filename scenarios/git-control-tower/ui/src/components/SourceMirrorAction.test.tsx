import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  fetchRepos: vi.fn(),
  prepareSourceMirror: vi.fn(),
  confirmSourceMirror: vi.fn(),
  applySourceMirror: vi.fn(),
  getSourceMirrorOperation: vi.fn(),
}));
vi.mock("../lib/api-settings", () => ({ fetchRepos: mocks.fetchRepos }));
vi.mock("../lib/api-source-mirror", () => ({
  prepareSourceMirror: mocks.prepareSourceMirror,
  confirmSourceMirror: mocks.confirmSourceMirror,
  applySourceMirror: mocks.applySourceMirror,
  getSourceMirrorOperation: mocks.getSourceMirrorOperation,
}));

import { renderWithProviders } from "../test-utils";
import { SourceMirrorAction } from "./SourceMirrorAction";

const operation = (overrides: Record<string, unknown> = {}) => ({
  operationId: "mirror-1", state: "prepared", distributionId: "dist-1", repositoryId: "7",
  targetIdentity: "repo-identity", destinationPrefix: "", planDigest: "sha256:plan",
  files: [{ path: "scenarios/demo/api/main.go", change: "add", sha256: "sha256:file", mode: 420, sizeBytes: 15, preimageSha256: "", preimageMode: 0 }],
  addCount: 1, identicalCount: 0, conflictCount: 0, unresolvedObligations: [], runtimeRequirements: [],
  artifactDigest: "sha256:artifact", manifestDigest: "", appliedPaths: [], errorCategory: "", safeError: "",
  createdAt: undefined, updatedAt: undefined, sourceScenario: "demo", sourceDigest: "sha256:source",
  closureDigest: "sha256:closure", recipeDigest: "sha256:recipe", policyDigest: "sha256:policy", artifactId: "artifact-1", approvalDigest: "sha256:approval",
  ...overrides,
});

afterEach(() => vi.clearAllMocks());

describe("SourceMirrorAction", () => {
  it("previews the exact plan and writes only after the explicit confirmation", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    mocks.prepareSourceMirror.mockResolvedValue(operation());
    mocks.confirmSourceMirror.mockResolvedValue({ intentId: "intent-1" });
    mocks.applySourceMirror.mockResolvedValue(operation({ state: "applied", appliedPaths: ["scenarios/demo/api/main.go"] }));
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" scenario="demo" verificationStatus="passed" />);

    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    expect(await screen.findByText("scenarios/demo/api/main.go")).toBeInTheDocument();
    expect(mocks.applySourceMirror).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Confirm and copy 1 file" }));
    await waitFor(() => expect(mocks.applySourceMirror).toHaveBeenCalledWith("mirror-1", "intent-1"));
    expect(await screen.findByText("Copied and verified")).toBeInTheDocument();
  });

  it("does not offer a write for an unverified source or a conflicting destination plan", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    const { rerender } = renderWithProviders(<SourceMirrorAction distributionId="dist-1" scenario="demo" verificationStatus="pending" />);
    expect(screen.queryByRole("button", { name: "Preview files" })).not.toBeInTheDocument();

    rerender(<SourceMirrorAction distributionId="dist-1" scenario="demo" verificationStatus="verified" />);
    expect(screen.queryByRole("button", { name: "Preview files" })).not.toBeInTheDocument();

    rerender(<SourceMirrorAction distributionId="dist-1" scenario="demo" verificationStatus="passed" />);
    mocks.prepareSourceMirror.mockResolvedValue(operation({ conflictCount: 1, files: [{ path: "scenarios/demo/api/main.go", change: "conflict", sha256: "sha256:file", mode: 420, sizeBytes: 15, preimageSha256: "sha256:old", preimageMode: 420 }] }));
    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    expect(await screen.findByText(/1 destination conflict/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Confirm and copy 1 file" })).toBeDisabled();
    expect(mocks.confirmSourceMirror).not.toHaveBeenCalled();
  });

  it("requires explicit review of unresolved obligations and restores ambiguous operations", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    mocks.prepareSourceMirror.mockResolvedValue(operation({ unresolvedObligations: ["Review runtime setup"] }));
    mocks.getSourceMirrorOperation.mockResolvedValue(operation({ state: "unknown", unresolvedObligations: ["Review runtime setup"] }));
    mocks.confirmSourceMirror.mockResolvedValue({ intentId: "intent-recovery" });
    mocks.applySourceMirror.mockResolvedValue(operation({ state: "applied", appliedPaths: ["scenarios/demo/api/main.go"] }));
    const view = renderWithProviders(<SourceMirrorAction distributionId="dist-1" scenario="demo" verificationStatus="passed" />);
    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    const confirm = await screen.findByRole("button", { name: "Confirm and copy 1 file" });
    expect(confirm).toBeDisabled();
    fireEvent.click(screen.getByRole("checkbox", { name: /reviewed the unresolved obligations/ }));
    expect(confirm).toBeEnabled();
    expect(window.localStorage.getItem("gct.sourceMirror.dist-1")).toBe("mirror-1");

    view.unmount();
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" scenario="demo" verificationStatus="passed" />);
    const resume = await screen.findByRole("button", { name: "Review recovery and resume" });
    expect(await screen.findByText(/Restored durable mirror operation: unknown/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("checkbox", { name: /reviewed the unresolved obligations/ }));
    fireEvent.click(resume);
    await waitFor(() => expect(mocks.confirmSourceMirror).toHaveBeenCalledWith("mirror-1", true));
    expect(mocks.applySourceMirror).toHaveBeenCalledWith("mirror-1", "intent-recovery");
    expect(await screen.findByText("Copied and verified")).toBeInTheDocument();
  });
});
