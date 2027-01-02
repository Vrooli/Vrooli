import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { AppearanceProvider } from "../state/appearance";
import { OverlayProvider } from "../state/overlays";
import { PreferencesProvider, type PreferencesStore } from "../state/preferences";
import { ToastProvider } from "../state/toast";
import { FocusLayer } from "./FocusScope";
import { MiniBar } from "./MiniBar";

const rpc = vi.hoisted(() => ({
  getCurrentSession: vi.fn(),
  pauseFocus: vi.fn(),
  resumeFocus: vi.fn(),
  endFocus: vi.fn(),
  getWorkItem: vi.fn(),
  completeWork: vi.fn(),
  undoWorkCommand: vi.fn(),
  listTodayAllocations: vi.fn(),
}));

vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

vi.mock("../../api/focus", async (importOriginal) => ({
  ...await importOriginal<typeof import("../../api/focus")>(),
  fetchPauseReasons: vi.fn().mockResolvedValue([{ id: "p1", sessionId: "s1", localDate: "", reason: "interrupted", recordedAt: "" }]),
}));

const f = strings.observatory.focus;
/** Plain key lookup; the keys come from the typed registry. */
const lookup = i18n.t as (key: string, values: Record<string, string | number>) => string;
const tx = (key: string, values: Record<string, string | number> = {}) => lookup(key, values);
/** Two phrases as the scope joins them. */
const pair = (a: string, b: string) => [a, b].join(" · ");
const NOW = 1_800_000_000;
const session = (over: Record<string, unknown> = {}) => ({
  id: "s1", workItemId: "w1", title: "Review the observatory redesign", mode: "open", state: "paused",
  activeSeconds: BigInt(38 * 60), activeStartedAtUnixSeconds: 0n, serverNowUnixSeconds: BigInt(NOW),
  workSeconds: 0n, breakSeconds: 0n, cycleCount: 0n, cycleIndex: 0n, phase: "work", phaseElapsedSeconds: 0n, revision: 3n,
  ...over,
});

function renderFocus(planning = {}) {
  const store: PreferencesStore = { load: () => ({ planning: { focusCountsDown: true, askActualOnFinish: true, ...planning } }), save: () => undefined };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <PreferencesProvider store={store}>
        <AppearanceProvider>
          <OverlayProvider>
            <ToastProvider>
              <MiniBar page="calendar" />
              <FocusLayer />
            </ToastProvider>
          </OverlayProvider>
        </AppearanceProvider>
        </PreferencesProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await setLocale("en");
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.getCurrentSession.mockResolvedValue({ hasSession: true, session: session() });
  rpc.getWorkItem.mockResolvedValue({ workItem: { remainingMinutes: 90 }, steps: [{ id: "a", title: "Walk through Today", done: true }, { id: "b", title: "Check the capture chips", done: false }] });
  rpc.listTodayAllocations.mockResolvedValue({ allocations: [{ workItemId: "w1", dated: false, state: "accepted", startMinutes: 570, durationMinutes: 90 }] });
  rpc.undoWorkCommand.mockResolvedValue({});
});
afterEach(cleanup);

describe("focus", () => {
  it("shows the server's session in the bar, opens the scope, and finishes with Undo", async () => {
    renderFocus();
    expect(await screen.findByText(tx(f.barPaused))).toBeInTheDocument();
    await waitFor(() => expect(document.querySelector(".minibar .clock")).toHaveTextContent("52:00"));

    fireEvent.click(screen.getByRole("button", { name: tx(f.openScope) }));
    expect(await screen.findByText(pair(tx(f.paused), tx(f.countingDown, { m: 90 })))).toBeInTheDocument();
    expect(document.querySelector(".focus .big")).toHaveTextContent("52:00");
    expect(screen.getByText(pair(tx(f.soFar, { m: 38 }), tx(f.blockEnds, { time: "11:00" })))).toBeInTheDocument();
    // The side details are tucked away until asked for.
    expect(screen.queryByText(tx(f.steps, { done: 1, total: 2 }))).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: tx(f.details) }));
    expect(screen.getByText(tx(f.steps, { done: 1, total: 2 }))).toBeInTheDocument();
    expect(await screen.findByText(tx(f.interruptions, { n: 1 }))).toBeInTheDocument();
    // The scope replaces the bar while it is open.
    expect(document.querySelector(".minibar")).toBeNull();

    rpc.endFocus.mockResolvedValue({ session: session({ state: "ended" }) });
    rpc.completeWork.mockResolvedValue({ undoToken: "undo-done" });
    fireEvent.click(screen.getByRole("button", { name: tx(f.done) }));
    await waitFor(() => expect(rpc.completeWork).toHaveBeenCalledWith({ id: "w1", expectedRevision: 0n }));
    expect(rpc.endFocus.mock.calls[0]?.[0]).toMatchObject({ sessionId: "s1", expectedRevision: 3n });
    expect(await screen.findByRole("status")).toHaveTextContent(tx(f.endedDone, { m: 38, title: "Review the observatory redesign" }));

    act(() => { fireEvent.click(screen.getByRole("button", { name: tx(strings.observatory.common.undo) })); });
    await waitFor(() => expect(rpc.undoWorkCommand).toHaveBeenCalledWith({ undoToken: "undo-done" }));
  });

  it("turns the clock to overtime past the estimate", async () => {
    rpc.getCurrentSession.mockResolvedValue({ hasSession: true, session: session({ activeSeconds: BigInt(97 * 60) }) });
    renderFocus();
    await waitFor(() => expect(document.querySelector(".minibar .clock")).toHaveTextContent("+7:00"));
    expect(document.querySelector(".minibar .clock")).toHaveClass("over");
  });

  it("counts up from zero when Settings says focus does not count down", async () => {
    renderFocus({ focusCountsDown: false });
    await waitFor(() => expect(document.querySelector(".minibar .clock")).toHaveTextContent("38:00"));
    fireEvent.click(screen.getByRole("button", { name: tx(f.openScope) }));
    expect(await screen.findByText(pair(tx(f.paused), tx(f.countingUp)))).toBeInTheDocument();
  });

  it("resumes from the bar's ring with the session's revision", async () => {
    rpc.resumeFocus.mockResolvedValue({ session: session({ state: "running", activeStartedAtUnixSeconds: BigInt(NOW), revision: 4n }) });
    renderFocus();
    fireEvent.click(await screen.findByRole("button", { name: tx(f.resume) }));
    await waitFor(() => expect(rpc.resumeFocus).toHaveBeenCalledTimes(1));
    expect(rpc.resumeFocus.mock.calls[0]?.[0]).toMatchObject({ sessionId: "s1", expectedRevision: 3n });
    expect(await screen.findByText(tx(f.barRunning))).toBeInTheDocument();
  });
});
