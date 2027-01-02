import { QueryClient, useQueryClient } from "@tanstack/react-query";
import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { setLocale } from "../../i18n";
import { emptyReplies, makeRpc, renderWithShell, tx, type Rpc } from "../testing/rig";
import { TaskDrawer } from "./TaskDrawer";

const rpc: Rpc = vi.hoisted(() => Object.create(null) as Rpc);
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const c = strings.observatory.task;
const ESTIMATE_CHANGED = 2;
const DEEP = 1;
/** Fixture data (not copy). */
const TITLE = "Review the redesign";
const STEP_2 = "Check the chips";
const STEP_COUNT = "1/2";
const REASON = "scope grew";

beforeEach(async () => {
  await setLocale("en");
  Object.assign(rpc, makeRpc());
  emptyReplies(rpc);
  rpc.getWorkItem.mockResolvedValue({
    workItem: { id: "w1", title: TITLE, description: "Look for forms.", remainingMinutes: 90, originalEstimateMinutes: 60, kind: DEEP, revision: 7n, triageState: 2, status: 1, originRef: "" },
    steps: [{ id: "s1", title: "Walk through Today", done: true }, { id: "s2", title: STEP_2, done: false }],
  });
  rpc.listWorkHistory.mockResolvedValue({ entries: [{ kind: ESTIMATE_CHANGED, at: { seconds: BigInt(Date.UTC(2026, 11, 16, 12) / 1000), nanos: 0 }, previousMinutes: 60, newMinutes: 90, reason: REASON }] });
  rpc.getEstimatePadding.mockResolvedValue({ padding: { kinds: [{ kind: "deep", multiplierBasisPoints: 13000n, enoughEvidence: true }] } });
  for (const k of ["setWorkEstimate", "updateWorkItem", "completeWork", "replaceWorkSteps", "setWorkStepDone"]) rpc[k as keyof Rpc].mockResolvedValue({ undoToken: "" });
});
afterEach(cleanup);

describe("task drawer", () => {
  it("shows the work, its kind hint from history, steps and history", async () => {
    renderWithShell(<TaskDrawer id="w1" closing={false} />);
    expect(await screen.findByText(TITLE)).toBeTruthy();
    expect(await screen.findByText(tx(c.kindHint, { kind: "Deep work", x: "1.3", d: "1 h 55" }))).toBeTruthy();
    expect(screen.getByText(STEP_COUNT)).toBeTruthy();
    expect(await screen.findByText(tx(c.history.estimate, { from: "1 h", to: "1 h 30", date: "Dec 16" }) + tx(c.history.reason, { reason: REASON }))).toBeTruthy();
  });

  it("sends every edit with the revision the owner saw", async () => {
    renderWithShell(<TaskDrawer id="w1" closing={false} />);
    const title = await screen.findByRole("textbox", { name: tx(c.title) });
    title.textContent = "Review the observatory redesign";
    fireEvent.blur(title);
    await waitFor(() => expect(rpc.updateWorkItem).toHaveBeenCalledWith(expect.objectContaining({ id: "w1", expectedRevision: 7n, title: "Review the observatory redesign" })));

    const slider = screen.getByRole("slider", { name: tx(c.estimate) });
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    await waitFor(() => expect(rpc.setWorkEstimate).toHaveBeenCalledWith(expect.objectContaining({ id: "w1", expectedRevision: 7n, remainingMinutes: 95 })));

    fireEvent.click(screen.getByRole("radio", { name: tx(c.kinds.admin) }));
    await waitFor(() => expect(rpc.updateWorkItem).toHaveBeenCalledWith(expect.objectContaining({ expectedRevision: 7n, kind: 2 })));

    fireEvent.click(screen.getByRole("button", { name: tx(c.markDone) }));
    await waitFor(() => expect(rpc.completeWork).toHaveBeenCalledWith({ id: "w1", expectedRevision: 7n }));
  });

  it("keeps unsaved notes when a remote copy of the task arrives", async () => {
    let client: QueryClient | undefined;
    function Capture() {
      client = useQueryClient();
      return null;
    }
    renderWithShell(<><TaskDrawer id="w1" closing={false} /><Capture /></>);
    const notes = await screen.findByPlaceholderText(tx(c.notesPlaceholder));
    fireEvent.change(notes, { target: { value: "Unsaved local notes" } });
    expect(notes).toHaveValue("Unsaved local notes");
    rpc.getWorkItem.mockResolvedValueOnce({
      workItem: { id: "w1", title: TITLE, description: "Remote notes", remainingMinutes: 90, originalEstimateMinutes: 60, kind: DEEP, revision: 8n, triageState: 2, status: 1, originRef: "" },
      steps: [{ id: "s1", title: "Walk through Today", done: true }, { id: "s2", title: STEP_2, done: false }],
    });
    if (!client) throw new Error("missing query client");
    await act(async () => {
      await client?.invalidateQueries({ queryKey: ["work", "detail", "w1"] });
    });
    expect(notes).toHaveValue("Unsaved local notes");
  });

  it("checks off and adds steps", async () => {
    renderWithShell(<TaskDrawer id="w1" closing={false} />);
    await screen.findByText(STEP_2);
    fireEvent.click(screen.getAllByRole("button", { name: tx(c.stepDone) })[1]!);
    await waitFor(() => expect(rpc.setWorkStepDone).toHaveBeenCalledWith({ workItemId: "w1", stepId: "s2", done: true }));
    const add = screen.getByRole("textbox", { name: tx(c.addStep) });
    fireEvent.change(add, { target: { value: "Write the feedback" } });
    fireEvent.keyDown(add, { key: "Enter" });
    await waitFor(() => expect(rpc.replaceWorkSteps).toHaveBeenCalledWith(expect.objectContaining({
      workItemId: "w1", expectedRevision: 7n,
      steps: [{ id: "s1", title: "Walk through Today", done: true }, { id: "s2", title: STEP_2, done: false }, { id: "", title: "Write the feedback", done: false }],
    })));
  });
});
