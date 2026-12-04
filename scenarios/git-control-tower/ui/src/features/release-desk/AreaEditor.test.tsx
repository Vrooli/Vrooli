import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { ReleaseAreaSchema, ReleaseDeskSchema } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { AreaDetail } from "./AreaTab";
import * as api from "./api";
import type { DeskController } from "./useReleaseDesk";

vi.mock("./api", async (load) => ({ ...await load<typeof import("./api")>(), getArea: vi.fn(), markArea: vi.fn() }));
const row = { key: "alpha" };
const ref = { repositoryId: "repo", deskId: "desk" };
function panel(revision: bigint) {
  const controller: DeskController = {
    ref, desk: create(ReleaseDeskSchema, { revision, areas: [row] }), busy: null,
    loading: false, loadError: null, actionError: null, clearError: vi.fn(), reload: vi.fn(),
    run: async (_, action) => action(revision).catch(() => undefined),
  };
  return <AreaDetail controller={controller} areaKey={row.key} />;
}
const button = (name: string) => screen.getByRole("button", { name });
beforeEach(() => { sessionStorage.clear(); vi.resetAllMocks(); });

it("restores a local edit after remount and requires review before replacing a concurrent edit", async () => {
  vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, { row, manualSummary: "Original" }));
  const view = renderWithProviders(panel(1n));
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "Mine" } });
  view.unmount();
  vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, { row, manualSummary: "Another editor" }));
  renderWithProviders(panel(2n));
  expect(await screen.findByText("Another editor")).toBeVisible();
  expect(screen.getByRole("textbox")).toHaveValue("Mine");
  expect(button("Save summary")).toBeDisabled();
  fireEvent.click(button("Keep my edit"));
  vi.mocked(api.markArea).mockRejectedValueOnce(new Error("Offline")).mockResolvedValueOnce(create(ReleaseDeskSchema));
  fireEvent.click(button("Save summary"));
  await waitFor(() => expect(api.markArea).toHaveBeenCalledWith(ref, row.key, { manualSummary: "Mine" }, 2n));
  expect(screen.getByRole("textbox")).toHaveValue("Mine");
  fireEvent.click(button("Save summary"));
  await waitFor(() => expect(screen.queryByRole("textbox")).toBeNull());
  expect(sessionStorage.length).toBe(0);
});

it("validates multibyte text at the server limit and removes a manual summary without cached AI text", async () => {
  vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, { row, manualSummary: "Original" }));
  vi.mocked(api.markArea).mockResolvedValue(create(ReleaseDeskSchema));
  renderWithProviders(panel(1n));
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "é".repeat(2000) } });
  expect(button("Save summary")).toBeEnabled();
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "é".repeat(2001) } });
  expect(button("Save summary")).toBeDisabled();
  expect(screen.getByRole("alert")).toHaveTextContent("4,000 UTF-8 bytes");
  fireEvent.click(button("Remove manual summary"));
  await waitFor(() => expect(api.markArea).toHaveBeenCalledWith(ref, row.key, { clearManualSummary: true }, 1n));
});

it("keeps the reopened area's newer draft when an earlier save finishes", async () => {
  vi.mocked(api.getArea).mockResolvedValue(create(ReleaseAreaSchema, { row }));
  let finish!: () => void;
  vi.mocked(api.markArea).mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve(create(ReleaseDeskSchema));
  }));
  const first = renderWithProviders(panel(1n));
  fireEvent.click(await screen.findByRole("button", { name: "Write one" }));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "First edit" } });
  fireEvent.click(button("Save summary"));
  first.unmount();
  const reopened = renderWithProviders(panel(1n));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "Second edit" } });
  await act(async () => finish());
  reopened.unmount();
  renderWithProviders(panel(2n));
  expect(await screen.findByRole("textbox")).toHaveValue("Second edit");
});
