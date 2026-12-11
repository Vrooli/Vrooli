import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import userEvent from "@testing-library/user-event";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import { bindWorkspace } from "../api/client";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { SessionContext } from "../features/access/workspaceSession";
import { localDateForSource, parseNaturalCapture, startMinutesForTime } from "../lib/naturalCapture";
import { GlobalCapture } from "./GlobalCapture";

const { createWorkItem, previewAllocation, applyAllocationProposal, fetchPlanningProfile } = vi.hoisted(() => ({
  createWorkItem: vi.fn(),
  previewAllocation: vi.fn(),
  applyAllocationProposal: vi.fn(),
  fetchPlanningProfile: vi.fn(),
}));
vi.mock("../api/work", async (importOriginal) => ({
  ...await importOriginal<typeof import("../api/work")>(),
  createWorkItem,
}));
vi.mock("../api/calendar", () => ({ previewAllocation, applyAllocationProposal }));
vi.mock("../api/workspace", () => ({ fetchPlanningProfile }));

const proposal = {
  id: "proposal", state: "feasible", reason: "Moved to the next open slot", baseRevision: 1n,
  localDate: "2026-12-08", startMinutes: 810, durationMinutes: 60,
};
const allocation = { id: "allocation", localDate: "2026-12-08", startMinutes: 810, durationMinutes: 60 };

beforeEach(async () => {
  await setLocale("en");
  createWorkItem.mockReset().mockResolvedValue({ id: "captured", title: "lunch with Sam" });
  previewAllocation.mockReset().mockResolvedValue(proposal);
  applyAllocationProposal.mockReset().mockResolvedValue(allocation);
  fetchPlanningProfile.mockReset().mockResolvedValue({ timezone: "UTC" });
});

afterEach(() => {
  cleanup();
  bindWorkspace(null);
  sessionStorage.clear();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function renderCapture(workspace?: string) {
  if (!workspace) return renderWithProviders(<GlobalCapture />);
  bindWorkspace(workspace);
  const context = { workspace, email: "" };
  return renderWithProviders(<SessionContext.Provider value={context}><GlobalCapture /></SessionContext.Provider>);
}

async function enterCapture(user: ReturnType<typeof userEvent.setup>, value: string) {
  await user.keyboard("{Meta>}k{/Meta}");
  fireEvent.change(screen.getByPlaceholderText(en.capture.example), { target: { value } });
}

describe("natural capture", () => {
  it("recognizes explicit trailing metadata and keeps numbers in the task title", () => {
    expect(parseNaturalCapture("lunch with Sam tue 1pm 1h")).toEqual({ title: "lunch with Sam", minutes: 60, source: "tue", time: "1pm" });
    expect(parseNaturalCapture("buy 2 bulbs tomorrow at 18:30 for 30 minutes")).toEqual({ title: "buy 2 bulbs", minutes: 30, source: "tomorrow", time: "18:30" });
    expect(parseNaturalCapture("pay invoice 23")).toEqual({ title: "pay invoice 23", minutes: 0, source: "quick capture", time: "" });
    expect(parseNaturalCapture("check 24:00")).toMatchObject({ title: "check 24:00", minutes: 0, time: "" });
    expect(parseNaturalCapture("call Sam 13pm")).toMatchObject({ title: "call Sam 13pm", minutes: 0, time: "" });
    expect(parseNaturalCapture("reserve room 3 at 9")).toMatchObject({ title: "reserve room 3 at 9", minutes: 0, time: "" });
  });

  it("preserves minute estimates and handles noon, midnight and weekday rollover", () => {
    expect(parseNaturalCapture("review the brief 30 mins")).toMatchObject({ title: "review the brief", minutes: 30, time: "" });
    expect(startMinutesForTime("12:30am")).toBe(30);
    expect(startMinutesForTime("12:30pm")).toBe(750);
    expect(startMinutesForTime("09:15")).toBe(555);
    expect(startMinutesForTime("soon")).toBeNull();
    const now = new Date("2026-12-01T04:45:00Z");
    expect(localDateForSource("quick capture", now, "America/New_York")).toBe("2026-11-30");
    expect(localDateForSource("tomorrow", now, "America/New_York")).toBe("2026-12-01");
    expect(localDateForSource("Tuesday", now, "America/New_York")).toBe("2026-12-01");
    expect(localDateForSource("tomorrow", now, "Asia/Tokyo")).toBe("2026-12-02");
  });

  it("shows the returned placement and only accepts after a separate confirmation", async () => {
    const user = userEvent.setup();
    renderCapture();
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    expect(screen.getByText(/lunch with Sam · 60 min/)).toBeInTheDocument();
    await user.click(screen.getByTestId("global-capture-submit"));
    await screen.findByText(/Proposed session: Dec 8, 2026, 1:30 PM · 60 min/);
    expect(createWorkItem).toHaveBeenCalledWith(expect.objectContaining({
      title: "lunch with Sam", remainingMinutes: 60, idempotencyKey: expect.any(String), sourceLabel: "quick capture",
      description: "Requested timing: tue · 1pm",
    }));
    expect(previewAllocation).toHaveBeenCalledWith(expect.objectContaining({ workItemId: "captured", startMinutes: 780, durationMinutes: 60 }));
    expect(screen.getByText(/Task saved: lunch with Sam/)).toBeInTheDocument();
    expect(applyAllocationProposal).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: en.capture.addToPlan }));
    await screen.findByText(/Added to your plan: Dec 8, 2026, 1:30 PM · 60 min/);
    expect(applyAllocationProposal).toHaveBeenCalledTimes(1);
    expect(applyAllocationProposal).toHaveBeenCalledWith({ proposalId: "proposal", expectedRevision: 1n, idempotencyKey: "proposal:capture" });
    expect(createWorkItem).toHaveBeenCalledTimes(1);
  });

  it("recovers the same unknown save after reload and isolates other workspaces", async () => {
    const user = userEvent.setup();
    createWorkItem.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    const initial = renderCapture("workspace-a");
    await enterCapture(user, "think about the launch");
    await user.click(screen.getByTestId("global-capture-submit"));
    await screen.findByRole("alert");
    initial.unmount();

    const other = renderCapture("workspace-b");
    await user.keyboard("{Meta>}k{/Meta}");
    expect(screen.getByPlaceholderText(en.capture.example)).toHaveValue("");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    other.unmount();

    renderCapture("workspace-a");
    await user.keyboard("{Meta>}k{/Meta}");
    expect(screen.getByRole("alert")).toHaveTextContent(en.capture.saveUncertain);
    await user.click(screen.getByRole("button", { name: en.capture.retrySave }));
    await screen.findByText(en.capture.unscheduled);
    expect(createWorkItem.mock.calls).toHaveLength(2);
    expect(createWorkItem.mock.calls[0]).toEqual(createWorkItem.mock.calls[1]);
    expect(previewAllocation).not.toHaveBeenCalled();
  });

  it("opens an editable draft when the stored preview cannot be displayed safely", async () => {
    const user = userEvent.setup();
    sessionStorage.setItem("personal-planner.capture.v1:workspace-a", JSON.stringify({
      step: "review",
      task: { id: "saved", title: "Saved work" },
      request: { date: "2026-12-08", time: "13:00", minutes: 60 },
      preview: { id: "proposal", revision: "1", reason: "", session: { localDate: "malformed", startMinutes: 780, durationMinutes: 60 } },
    }));
    renderCapture("workspace-a");
    await enterCapture(user, "Capture new work");
    expect(screen.getByPlaceholderText(en.capture.example)).toHaveValue("Capture new work");
    expect(applyAllocationProposal).not.toHaveBeenCalled();
  });

  it("prevents concurrent submits while task capture is in progress", async () => {
    const user = userEvent.setup();
    let settle: (item: { id: string; title: string }) => void = () => undefined;
    createWorkItem.mockReturnValueOnce(new Promise((resolve) => { settle = resolve; }));
    renderCapture();
    await enterCapture(user, "think about the launch");
    const form = screen.getByTestId("overlays.responsive-dialog").querySelector("form");
    if (!form) throw new Error("Capture dialog is missing its form");
    fireEvent.submit(form);
    fireEvent.submit(form);
    expect(createWorkItem).toHaveBeenCalledTimes(1);
    settle({ id: "task", title: "think about the launch" });
    await screen.findByText(en.capture.unscheduled);
  });

  it("does not chain a pending preview into a newly signed-in workspace", async () => {
    const user = userEvent.setup();
    let settle: (item: { id: string; title: string }) => void = () => undefined;
    createWorkItem.mockReturnValueOnce(new Promise((resolve) => { settle = resolve; }));
    renderCapture("workspace-a");
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    bindWorkspace("workspace-b");
    settle({ id: "captured", title: "lunch with Sam" });
    await screen.findByText(/Task saved: lunch with Sam/);
    expect(previewAllocation).not.toHaveBeenCalled();
  });

  it("offers a direct time correction on the preview and leaves the original task saved", async () => {
    const user = userEvent.setup();
    renderCapture();
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    await screen.findByRole("button", { name: en.capture.addToPlan });
    const preferredStart = screen.getByLabelText(en.capture.time);
    expect(preferredStart).toHaveValue("13:00");
    const form = preferredStart.closest("form");
    if (!form) throw new Error("Capture dialog is missing its form");
    fireEvent.submit(form);
    expect(applyAllocationProposal).not.toHaveBeenCalled();

    await user.click(preferredStart);
    fireEvent.change(preferredStart, { target: { value: "14:00" } });
    expect(preferredStart).toHaveFocus();
    expect(screen.queryByRole("button", { name: en.capture.addToPlan })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: en.capture.keepUnscheduled })).toBeVisible();
    await user.click(screen.getByRole("button", { name: en.capture.previewTime }));
    await screen.findByRole("button", { name: en.capture.addToPlan });
    expect(previewAllocation).toHaveBeenLastCalledWith(expect.objectContaining({ workItemId: "captured", startMinutes: 840 }));
    expect(createWorkItem).toHaveBeenCalledTimes(1);
    expect(applyAllocationProposal).not.toHaveBeenCalled();
  });

  it("can revise the selected date and duration before obtaining a fresh proposal", async () => {
    const user = userEvent.setup();
    renderCapture();
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    await user.click(await screen.findByRole("button", { name: en.capture.changeDateOrDuration }));
    fireEvent.change(screen.getByLabelText(en.capture.date), { target: { value: "2026-12-04" } });
    fireEvent.change(screen.getByLabelText(en.capture.duration), { target: { value: "45" } });
    await user.click(screen.getByRole("button", { name: en.capture.previewTime }));
    expect(previewAllocation).toHaveBeenLastCalledWith(expect.objectContaining({
      workItemId: "captured", localDate: "2026-12-04", durationMinutes: 45,
    }));
    expect(applyAllocationProposal).not.toHaveBeenCalled();
  });

  it("keeps a saved task after preview failure and retries the edited time only", async () => {
    const user = userEvent.setup();
    previewAllocation.mockRejectedValueOnce(new Error("preview unavailable"));
    renderCapture();
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    expect(await screen.findByRole("alert")).toHaveTextContent(en.capture.unavailable);
    expect(screen.getByText(/Task saved: lunch with Sam/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(en.capture.time), { target: { value: "14:00" } });
    await user.click(screen.getByRole("button", { name: en.capture.previewTime }));
    await screen.findByRole("button", { name: en.capture.addToPlan });
    expect(previewAllocation).toHaveBeenLastCalledWith(expect.objectContaining({ workItemId: "captured", startMinutes: 840 }));
    await user.click(screen.getByRole("button", { name: en.capture.keepUnscheduled }));
    await screen.findByText(en.capture.unscheduled);
    expect(createWorkItem).toHaveBeenCalledTimes(1);
    expect(applyAllocationProposal).not.toHaveBeenCalled();
  });

  it("pins relative timing to the capture instant across a lost save and workspace midnight", async () => {
    const clock = vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-12-01T04:50:00Z"));
    fetchPlanningProfile.mockResolvedValue({ timezone: "America/New_York" });
    createWorkItem.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    const user = userEvent.setup();
    const initial = renderCapture("workspace-a");
    await enterCapture(user, "lunch with Sam tomorrow 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    await screen.findByRole("alert");
    expect(fetchPlanningProfile).not.toHaveBeenCalled();
    initial.unmount();

    clock.mockReturnValue(Date.parse("2026-12-01T05:10:00Z"));
    renderCapture("workspace-a");
    await user.keyboard("{Meta>}k{/Meta}");
    await user.click(screen.getByRole("button", { name: en.capture.retrySave }));
    await screen.findByRole("button", { name: en.capture.addToPlan });
    expect(previewAllocation).toHaveBeenCalledOnce();
    expect(previewAllocation).toHaveBeenCalledWith(expect.objectContaining({ localDate: "2026-12-01" }));
    expect(createWorkItem.mock.calls[0]).toEqual(createWorkItem.mock.calls[1]);
  });

  it("keeps a saved task and asks for an explicit date when the workspace timezone is unavailable", async () => {
    fetchPlanningProfile.mockRejectedValueOnce(new Error("profile unavailable"));
    const user = userEvent.setup();
    renderCapture();
    await enterCapture(user, "lunch with Sam tomorrow 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    expect(await screen.findByRole("alert")).toHaveTextContent(en.capture.unavailable);
    expect(screen.getByText(/Task saved: lunch with Sam/)).toBeInTheDocument();
    expect(screen.getByLabelText(en.capture.date)).toHaveValue("");
    expect(screen.getByRole("button", { name: en.capture.previewTime })).toBeDisabled();
    expect(previewAllocation).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText(en.capture.date), { target: { value: "2026-12-08" } });
    await user.click(screen.getByRole("button", { name: en.capture.previewTime }));
    await screen.findByRole("button", { name: en.capture.addToPlan });
    expect(previewAllocation).toHaveBeenCalledWith(expect.objectContaining({ localDate: "2026-12-08" }));
    expect(createWorkItem).toHaveBeenCalledOnce();
  });

  it("recovers an uncertain apply using the identical proposal after reload", async () => {
    const user = userEvent.setup();
    applyAllocationProposal.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    const initial = renderCapture("workspace-a");
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    await user.click(await screen.findByRole("button", { name: en.capture.addToPlan }));
    expect(await screen.findByRole("alert")).toHaveTextContent(en.capture.applyUncertain);
    expect(screen.queryByRole("button", { name: en.capture.keepUnscheduled })).not.toBeInTheDocument();
    initial.unmount();

    renderCapture("workspace-a");
    await user.keyboard("{Meta>}k{/Meta}");
    await user.click(screen.getByRole("button", { name: en.capture.retryPlacement }));
    await screen.findByText(/Added to your plan/);
    expect(applyAllocationProposal.mock.calls).toHaveLength(2);
    expect(applyAllocationProposal.mock.calls[0]).toEqual(applyAllocationProposal.mock.calls[1]);
    expect(createWorkItem).toHaveBeenCalledTimes(1);
    expect(previewAllocation).toHaveBeenCalledTimes(1);
  });

  it("requires fresh review after a definite revision conflict", async () => {
    const user = userEvent.setup();
    applyAllocationProposal.mockRejectedValueOnce(new ConnectError("schedule changed", Code.Aborted));
    previewAllocation.mockResolvedValueOnce(proposal).mockResolvedValueOnce({ ...proposal, id: "replacement", baseRevision: 2n, startMinutes: 870 });
    renderCapture();
    await enterCapture(user, "lunch with Sam tue 1pm 1h");
    await user.click(screen.getByTestId("global-capture-submit"));
    await user.click(await screen.findByRole("button", { name: en.capture.addToPlan }));
    expect(await screen.findByRole("alert")).toHaveTextContent(en.capture.stale);
    await user.click(screen.getByRole("button", { name: en.capture.previewTime }));
    await screen.findByText(/2:30 PM/);
    expect(applyAllocationProposal).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: en.capture.addToPlan }));
    await screen.findByText(/Added to your plan/);
    expect(createWorkItem).toHaveBeenCalledTimes(1);
    expect(applyAllocationProposal).toHaveBeenLastCalledWith({ proposalId: "replacement", expectedRevision: 2n, idempotencyKey: "replacement:capture" });
  });

  it("opens from the visible trigger and closes without saving", async () => {
    const user = userEvent.setup();
    renderCapture();
    await user.click(screen.getByRole("button", { name: `${en.capture.trigger} ⌘K` }));
    expect(screen.getByPlaceholderText(en.capture.example)).toBeInTheDocument();
    const closeButton = screen.getAllByRole("button", { name: en.capture.close }).at(-1);
    expect(closeButton).toBeDefined();
    if (!closeButton) throw new Error("close button should be present");
    await user.click(closeButton);
    await waitFor(() => expect(screen.queryByPlaceholderText(en.capture.example)).not.toBeInTheDocument());
    expect(createWorkItem).not.toHaveBeenCalled();
  });

  it("opens from the mobile action and can preserve the raw title", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    renderCapture();
    await user.click(screen.getByRole("button", { name: en.capture.trigger }));
    fireEvent.change(screen.getByPlaceholderText(en.capture.example), { target: { value: "lunch with Sam tue 1pm 1h" } });
    await user.click(screen.getByRole("button", { name: en.capture.asWritten }));
    await screen.findByText(en.capture.unscheduled);
    expect(createWorkItem).toHaveBeenCalledWith(expect.objectContaining({ title: "lunch with Sam tue 1pm 1h", remainingMinutes: 0, sourceLabel: "quick capture" }));
    expect(previewAllocation).not.toHaveBeenCalled();
  });
});
