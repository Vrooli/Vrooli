import { create } from "@bufbuild/protobuf";
import { fireEvent, screen } from "@testing-library/react";
import { ReadAreaEvidenceResponseSchema, ReleaseAreaSchema, ReleaseDeskSchema } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { AreaDetail } from "./AreaTab";
import { AreaNetDiff } from "./AreaNetDiff";
import * as api from "./api";

vi.mock("./api", async (load) => ({
  ...await load<typeof import("./api")>(),
  getArea: vi.fn(),
  readAreaEvidence: vi.fn(),
  readAreaPatch: vi.fn(),
}));

const ref = { repositoryId: "repo", deskId: "desk" };
const pins = { expectedMergeBase: "aaaa", expectedHead: "bbbb" };

it("reports and retries a failed detail read while the desk still has its area row", async () => {
  const row = { key: "area", label: "Area" };
  vi.mocked(api.getArea).mockRejectedValueOnce(new Error("Details unavailable")).mockResolvedValueOnce(create(ReleaseAreaSchema, { row }));
  const desk = create(ReleaseDeskSchema, { areas: [row] });
  renderWithProviders(<AreaDetail areaKey="area" controller={{
    ref, desk, busy: null, actionError: null, loading: false, loadError: null, clearError: vi.fn(), reload: vi.fn(), run: vi.fn(),
  }} />);
  expect(screen.getByRole("status")).toHaveTextContent("Loading area details");
  expect(await screen.findByRole("alert")).toHaveTextContent("Details unavailable");
  fireEvent.click(screen.getByRole("button", { name: "Retry area details" }));
  expect(await screen.findByRole("button", { name: "Write one" })).toBeInTheDocument();
});

it("keeps the previous page reachable after a paging failure and retries a selected file patch", async () => {
  const first = create(ReadAreaEvidenceResponseSchema, { files: [{ path: "one.txt" }], nextPageToken: "more", total: 2 });
  const second = create(ReadAreaEvidenceResponseSchema, { files: [{ path: "two.txt" }], total: 2 });
  vi.mocked(api.readAreaEvidence).mockResolvedValueOnce(first).mockRejectedValueOnce(new Error("Page unavailable")).mockRejectedValueOnce(new Error("Page unavailable")).mockResolvedValueOnce(second);
  vi.mocked(api.readAreaPatch).mockRejectedValueOnce(new Error("Patch unavailable")).mockResolvedValueOnce("+restored");
  renderWithProviders(<AreaNetDiff deskRef={ref} pins={pins} areaKey="area" />);
  fireEvent.click(await screen.findByRole("button", { name: "Next" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Page unavailable");
  fireEvent.click(screen.getByRole("button", { name: "Previous" }));
  fireEvent.click(await screen.findByRole("button", { name: "Next" }));
  fireEvent.click(await screen.findByRole("button", { name: "Retry changed files" }));
  fireEvent.click(await screen.findByRole("button", { name: /two.txt/ }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Patch unavailable");
  fireEvent.click(screen.getByRole("button", { name: "Retry patch" }));
  expect(await screen.findByText("+restored")).toBeInTheDocument();
});


it("focuses the exact source cited by an area claim and includes renamed files in the facts", async () => {
  const row = { key: "area", label: "Area" };
  vi.mocked(api.getArea).mockResolvedValueOnce(create(ReleaseAreaSchema, {
    row, facts: { filesRenamed: 2 }, summary: { claims: [{ text: "First claim.", sourceIds: ["S2"] }, { text: "Second claim.", sourceIds: ["S2"] }] },
    sources: [{ id: "S1", title: "Other file" }, { id: "S2", title: "Cited file", reference: "notes.md@abc1234", excerpt: "The underlying change." }],
  }));
  renderWithProviders(<AreaDetail areaKey="area" controller={{
    ref, desk: create(ReleaseDeskSchema, { areas: [row] }), busy: null, actionError: null, loading: false, loadError: null, clearError: vi.fn(), reload: vi.fn(), run: vi.fn(),
  }} />);
  const citations = await screen.findAllByRole("button", { name: "Show source 2" });
  const origin = citations[citations.length - 1];
  if (!origin) throw new Error("Expected a citation in the last claim");
  fireEvent.click(origin);
  expect(document.activeElement).toHaveTextContent("Cited file");
  fireEvent.click(screen.getByText("Cited file"));
  expect(screen.getByText("The underlying change.")).toBeVisible();
  expect(screen.getByText("notes.md@abc1234")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Return to claim" }));
  expect(origin).toHaveFocus();
  expect(screen.getByText("2 renamed")).toBeInTheDocument();
});
