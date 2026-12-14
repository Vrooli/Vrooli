import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  fetchRepos: vi.fn(),
  prepareSourceMirror: vi.fn(),
  confirmSourceMirror: vi.fn(),
  applySourceMirror: vi.fn(),
  getSourceMirrorOperation: vi.fn(),
  listSourceMirrorOperations: vi.fn(),
}));
vi.mock("../lib/api-settings", () => ({ fetchRepos: mocks.fetchRepos }));
vi.mock("../lib/api-source-mirror", () => ({
  prepareSourceMirror: mocks.prepareSourceMirror,
  confirmSourceMirror: mocks.confirmSourceMirror,
  applySourceMirror: mocks.applySourceMirror,
  getSourceMirrorOperation: mocks.getSourceMirrorOperation,
  listSourceMirrorOperations: mocks.listSourceMirrorOperations,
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

beforeEach(() => mocks.listSourceMirrorOperations.mockResolvedValue({ operations: [], nextPageToken: "" }));
afterEach(() => vi.clearAllMocks());

describe("SourceMirrorAction", () => {
  it("previews the exact plan and writes only after the explicit confirmation", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    mocks.prepareSourceMirror.mockResolvedValue(operation({ runtimeRequirements: ["Go toolchain", "PostgreSQL"] }));
    mocks.confirmSourceMirror.mockResolvedValue({ intentId: "intent-1" });
    mocks.applySourceMirror.mockResolvedValue(operation({ state: "applied", appliedPaths: ["scenarios/demo/api/main.go"] }));
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);

    expect(screen.getByText(/Layout: Vrooli workspace slice \(canonical paths under the selected folder\)/)).toBeInTheDocument();

    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    expect(await screen.findByText("scenarios/demo/api/main.go")).toBeInTheDocument();
    expect(screen.getByText("External runtime requirements")).toBeInTheDocument();
    expect(screen.getByText("Go toolchain")).toBeInTheDocument();
    expect(screen.getByText("PostgreSQL")).toBeInTheDocument();
    expect(mocks.applySourceMirror).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Confirm and copy 1 file" }));
    await waitFor(() => expect(mocks.confirmSourceMirror).toHaveBeenCalledWith("mirror-1"));
    await waitFor(() => expect(mocks.applySourceMirror).toHaveBeenCalledWith("mirror-1", "intent-1"));
    expect(await screen.findByText("Copied and verified")).toBeInTheDocument();
  });

  it("lets an applied source distribution prepare another destination copy", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [
      { id: 7, path: "/tmp/first", name: "first", added_at: "" },
      { id: 8, path: "/tmp/second", name: "second", added_at: "" },
    ], active_id: 7 });
    mocks.prepareSourceMirror
      .mockResolvedValueOnce(operation({ state: "prepared" }))
      .mockResolvedValueOnce(operation({ operationId: "mirror-2", repositoryId: "8", planDigest: "sha256:plan-2", state: "prepared" }));
    mocks.confirmSourceMirror.mockResolvedValue({ intentId: "intent-1" });
    mocks.applySourceMirror.mockResolvedValue(operation({ state: "applied", appliedPaths: ["scenarios/demo/api/main.go"] }));
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);

    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    fireEvent.click(await screen.findByRole("button", { name: "Confirm and copy 1 file" }));
    expect(await screen.findByText("Copied and verified")).toBeInTheDocument();
    expect(window.localStorage.getItem("gct.sourceMirror.dist-1")).toBe("mirror-1");

    fireEvent.click(screen.getByRole("button", { name: "Plan another copy" }));
    expect(window.localStorage.getItem("gct.sourceMirror.dist-1")).toBeNull();
    fireEvent.change(screen.getByLabelText(/Destination repository/), { target: { value: "8" } });
    fireEvent.click(screen.getByRole("button", { name: "Preview files" }));

    await waitFor(() => expect(mocks.prepareSourceMirror).toHaveBeenLastCalledWith("dist-1", "8", ""));
    expect(await screen.findByText(/scenario: demo → second/)).toBeInTheDocument();
    expect(await screen.findByText(/sha256:plan-2/)).toBeInTheDocument();
    await waitFor(() => expect(window.localStorage.getItem("gct.sourceMirror.dist-1")).toBe("mirror-2"));
    expect(mocks.confirmSourceMirror).toHaveBeenCalledTimes(1);
    expect(mocks.applySourceMirror).toHaveBeenCalledTimes(1);
  });

  it("binds the selected destination folder into the preview before confirmation", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    mocks.prepareSourceMirror.mockResolvedValue(operation({
      destinationPrefix: "mirrors/demo",
      files: [{ path: "mirrors/demo/scenarios/demo/api/main.go", change: "add", sha256: "sha256:file", mode: 420, sizeBytes: 15, preimageSha256: "", preimageMode: 0 }],
    }));
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);

    fireEvent.change(await screen.findByLabelText(/Destination folder/), { target: { value: "mirrors/demo" } });
    fireEvent.click(screen.getByRole("button", { name: "Preview files" }));

    expect(await screen.findByText("mirrors/demo/scenarios/demo/api/main.go")).toBeInTheDocument();
    expect(mocks.prepareSourceMirror).toHaveBeenCalledWith("dist-1", "7", "mirrors/demo");
    expect(mocks.applySourceMirror).not.toHaveBeenCalled();
  });

  it("restores prior destination operations from server history without a browser pointer", async () => {
    window.localStorage.clear();
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    mocks.listSourceMirrorOperations.mockResolvedValue({
      operations: [{ operationId: "durable-mirror", state: "applied", distributionId: "dist-1", repositoryId: "7", destinationPrefix: "exports/demo", artifactDigest: "sha256:artifact", errorCategory: "", safeError: "", createdAt: undefined, updatedAt: undefined, sourceTargetKind: "scenario", sourceTargetId: "demo" }],
      nextPageToken: "",
    });
    mocks.getSourceMirrorOperation.mockResolvedValue(operation({ operationId: "durable-mirror", state: "applied", repositoryId: "7", destinationPrefix: "exports/demo" }));
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);

    fireEvent.click(await screen.findByRole("button", { name: "View copy to destination" }));
    await waitFor(() => expect(mocks.getSourceMirrorOperation).toHaveBeenCalledWith("durable-mirror"));
    await waitFor(() => expect(screen.getAllByText(/exports\/demo/)).toHaveLength(2));
    expect(screen.getByText("Copied and verified")).toBeInTheDocument();
  });

  it("does not offer a write for an unverified source or a conflicting destination plan", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    const { rerender } = renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="pending" />);
    expect(screen.queryByRole("button", { name: "Preview files" })).not.toBeInTheDocument();

    rerender(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="verified" />);
    expect(screen.queryByRole("button", { name: "Preview files" })).not.toBeInTheDocument();

    rerender(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);
    mocks.prepareSourceMirror.mockResolvedValue(operation({ conflictCount: 1, files: [{ path: "scenarios/demo/api/main.go", change: "conflict", sha256: "sha256:file", mode: 420, sizeBytes: 15, preimageSha256: "sha256:old", preimageMode: 420 }] }));
    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    expect(await screen.findByText(/1 destination conflict/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Confirm and copy 1 file" })).toBeDisabled();
    expect(mocks.confirmSourceMirror).not.toHaveBeenCalled();
  });

  it("blocks unresolved dependency closure and restores it without a destination-side bypass", async () => {
    mocks.fetchRepos.mockResolvedValue({ repos: [{ id: 7, path: "/tmp/destination", name: "destination", added_at: "" }], active_id: 7 });
    mocks.prepareSourceMirror.mockResolvedValue(operation({ unresolvedObligations: ["unresolved local dependency: packages/shared"] }));
    mocks.getSourceMirrorOperation.mockResolvedValue(operation({ state: "unknown", unresolvedObligations: ["unresolved local dependency: packages/shared"] }));
    mocks.confirmSourceMirror.mockResolvedValue({ intentId: "intent-recovery" });
    mocks.applySourceMirror.mockResolvedValue(operation({ state: "applied", appliedPaths: ["scenarios/demo/api/main.go"] }));
    const view = renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);
    fireEvent.click(await screen.findByRole("button", { name: "Preview files" }));
    const confirm = await screen.findByRole("button", { name: "Confirm and copy 1 file" });
    expect(confirm).toBeDisabled();
    expect(await screen.findByText(/create a new verified export before copying/)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
    expect(window.localStorage.getItem("gct.sourceMirror.dist-1")).toBe("mirror-1");

    view.unmount();
    renderWithProviders(<SourceMirrorAction distributionId="dist-1" targetLabel="scenario: demo" verificationStatus="passed" />);
    const resume = await screen.findByRole("button", { name: "Review recovery and resume" });
    expect(await screen.findByText(/Restored durable mirror operation: unknown/)).toBeInTheDocument();
    expect(resume).toBeDisabled();
    fireEvent.click(resume);
    expect(mocks.confirmSourceMirror).not.toHaveBeenCalled();
    expect(mocks.applySourceMirror).not.toHaveBeenCalled();
  });
});
