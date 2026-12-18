import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import { ActualCorrectionSchema, FocusActualOverlapSchema, FocusSessionSchema } from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";
import { WorkItemSchema } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import userEvent from "@testing-library/user-event";

import { correctActual, endFocus, fetchActualCorrections, fetchFocusLedger, fetchCurrentFocus, pauseFocus, recordManualActual, resumeFocus, saveSessionNote, startBreak, startFocus, type Actual } from "../api/focus";
import { fetchWorkItems, fetchWorkItemsForLinking } from "../api/work";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { FocusPage } from "./FocusPage";

vi.mock("../api/focus", () => ({ correctActual: vi.fn(), endFocus: vi.fn(), fetchActualCorrections: vi.fn().mockResolvedValue([]), fetchFocusLedger: vi.fn().mockResolvedValue({ actuals: [], unconfirmedSessions: [] }), fetchCurrentFocus: vi.fn(), pauseFocus: vi.fn(), recordManualActual: vi.fn(), recordPauseReason: vi.fn(), resumeFocus: vi.fn(), saveSessionNote: vi.fn(), startBreak: vi.fn(), startFocus: vi.fn() }));
vi.mock("../api/work", () => ({ fetchWorkItems: vi.fn(), fetchWorkItemsForLinking: vi.fn().mockResolvedValue([]) }));

afterEach(() => { cleanup(); window.localStorage.clear(); vi.clearAllMocks(); vi.unstubAllGlobals(); });

const work = [create(WorkItemSchema, {
  id: "work-1", title: "Draft the launch story", description: "Keep it useful.", remainingMinutes: 45, sourceLabel: "Cadence",
})];
const session = create(FocusSessionSchema, {
  id: "focus-1", workItemId: "work-1", title: "Draft the launch story", mode: "open", state: "running",
  startedAtUnixSeconds: 1000n, activeStartedAtUnixSeconds: 1000n, phaseStartedAtUnixSeconds: 1000n,
  revision: 1n, phase: "work",
});

function makeActual(overrides: Partial<Actual> = {}): Actual {
  return {
    id: "actual-1",
    workItemId: "",
    title: "Review launch brief",
    localDate: "2026-09-19",
    reportedMinutes: 45n,
    certainty: "user_reported_approximate",
    note: "",
    createdAtUnixSeconds: 0n,
    revision: 1n,
    ...overrides,
  };
}

describe("FocusPage", () => {
  it("uses the thumb-zone mobile start composition", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    renderWithProviders(<FocusPage />);
    expect(await screen.findByText(strings.focusGuidance.heading)).toBeInTheDocument();
    expect(screen.getByText(strings.focusGuidance.countdownDetail)).toBeInTheDocument();
  });

  it("starts a real session for the selected work item", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(startFocus).mockResolvedValue(session);

    renderWithProviders(<FocusPage />);

    expect(await screen.findByRole("heading", { name: "Draft the launch story" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: strings.focusGuidance.start }));
    expect(startFocus).toHaveBeenCalledWith({ workItemId: "work-1", title: "Draft the launch story", mode: "timed", workSeconds: 2_700, breakSeconds: 0, cycleCount: 0, idempotencyKey: expect.any(String) });
  });

  it("can start a spontaneous session even with active work available", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(startFocus).mockResolvedValue(session);
    renderWithProviders(<FocusPage />);
    const input = (await screen.findByRole("button", { name: strings.focusGuidance.workItem })).closest("[data-rcl-form-field]")?.querySelector("select");
    if (!input) throw new Error("Missing session work selector");
    await user.selectOptions(input, "");
    expect(screen.getByRole("heading", { name: strings.focusGuidance.spontaneous })).toBeVisible();
    await user.click(screen.getByRole("button", { name: strings.focusGuidance.start }));
    expect(startFocus).toHaveBeenCalledWith(expect.objectContaining({ workItemId: undefined }));
  });

  it("shows the remaining target for a timed session returned by the API", async () => {
    const startedAt = Math.floor(Date.now() / 1000);
    vi.mocked(fetchCurrentFocus).mockResolvedValue({ ...session, mode: "timed", activeStartedAtUnixSeconds: BigInt(startedAt) });
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    window.localStorage.setItem("personal-planner.focus-target:work-1", "2700");

    renderWithProviders(<FocusPage />);

    expect(await screen.findByText(strings.focusGuidance.countdownRunning)).toBeInTheDocument();
  });

  it("retries an uncertain start with the original command", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(startFocus).mockRejectedValue(new Error("invalid focus mode"));

    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.start }));

    expect(await screen.findByRole("alert")).toHaveTextContent(strings.focusGuidance.commandUnconfirmed);
    vi.mocked(startFocus).mockResolvedValue(session);
    await user.click(screen.getByRole("button", { name: strings.focusGuidance.retry }));
    expect(startFocus).toHaveBeenCalledTimes(2);
    expect(vi.mocked(startFocus).mock.calls[1]).toEqual(vi.mocked(startFocus).mock.calls[0]);
  });

  it("clears a competing-start warning once the active session is recovered", async () => {
    const user = userEvent.setup();
    let finishRecovery: ((value: Awaited<ReturnType<typeof fetchCurrentFocus>>) => void) | undefined;
    vi.mocked(fetchCurrentFocus).mockResolvedValueOnce(null)
      .mockImplementationOnce(() => new Promise((resolve) => { finishRecovery = resolve; }));
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(startFocus).mockRejectedValueOnce(new ConnectError("A session is already current", Code.AlreadyExists));
    renderWithProviders(<FocusPage />);

    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.start }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.focusGuidance.commandRejected);
    if (!finishRecovery) throw new Error("Current session recovery did not start");
    finishRecovery(session);
    expect(await screen.findByRole("button", { name: strings.focusGuidance.pause })).toBeVisible();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(startFocus).toHaveBeenCalledTimes(1);
  });

  it("announces a pending pause while preserving the canonical running state", async () => {
    const labels = strings.focusGuidance;
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(fetchCurrentFocus).mockResolvedValue(session);
    let finishPause: (() => void) | undefined;
    vi.mocked(pauseFocus).mockImplementationOnce(() => new Promise((resolve) => {
      finishPause = () => {
        const paused = { ...session, state: "paused", revision: 2n };
        vi.mocked(fetchCurrentFocus).mockResolvedValue(paused);
        resolve(paused);
      };
    }));
    renderWithProviders(<FocusPage />);

    const user = userEvent.setup();
    const pause = await screen.findByRole("button", { name: labels.pause });
    await user.click(pause);
    expect(await screen.findByText(labels.saving)).toBeVisible();
    expect(screen.getByText(labels.inFocus)).toBeVisible();
    expect(screen.queryByRole("button", { name: labels.resume })).not.toBeInTheDocument();
    expect(pause).toBeDisabled();
    if (!finishPause) throw new Error("Pause command did not start");
    finishPause();
    expect(await screen.findByRole("button", { name: labels.resume })).toBeEnabled();
    await waitFor(() => expect(screen.queryByText(labels.saving)).not.toBeInTheDocument());
  });

  it("locks stale pause controls until the updated session has been read", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const paused = { ...session, state: "paused", revision: 2n };
    let finishRefresh: ((value: Awaited<ReturnType<typeof fetchCurrentFocus>>) => void) | undefined;
    vi.mocked(fetchCurrentFocus).mockResolvedValueOnce(session).mockImplementationOnce(() => new Promise((resolve) => {
      finishRefresh = resolve;
    }));
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(pauseFocus).mockRejectedValueOnce(new ConnectError("focus session changed", Code.Aborted));
    renderWithProviders(<FocusPage />);

    const pause = await screen.findByRole("button", { name: "Pause" });
    await user.click(pause);
    expect(await screen.findByText("The session changed while that action was being saved. Refreshing the current session before you can continue.")).toBeInTheDocument();
    expect(pause).toBeDisabled();
    if (!finishRefresh) throw new Error("Conflict recovery read did not start");
    finishRefresh(paused);

    await waitFor(() => expect(screen.getByRole("button", { name: "Resume" })).toBeEnabled());
    expect(await screen.findByRole("alert")).toHaveTextContent("Pause was not applied");
    expect(screen.getByText("Paused")).toBeInTheDocument();
  });

  it("starts a persisted pomodoro mode with an explicit cycle plan", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(startFocus).mockResolvedValue(session);
    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.pomodoro }));
    const cycles = screen.getAllByLabelText(strings.focusGuidance.cycles).at(-1);
    if (!cycles) throw new Error("pomodoro cycles select missing");
    await user.selectOptions(cycles, "2");
    await user.click(screen.getByRole("button", { name: strings.focusGuidance.start }));
    expect(startFocus).toHaveBeenCalledWith({ workItemId: "work-1", title: "Draft the launch story", mode: "pomodoro", workSeconds: 1_500, breakSeconds: 300, cycleCount: 2, idempotencyKey: expect.any(String) });
  });

  it("restores a completed cycle, then waits after break for an explicit resume", async () => {
    const user = userEvent.setup();
    const now = BigInt(Math.floor(Date.now() / 1000));
    const pomodoro = { ...session, mode: "pomodoro", phase: "work", activeStartedAtUnixSeconds: now - 120n,
      workSeconds: 30n, breakSeconds: 300n, phaseElapsedSeconds: 0n, cycleIndex: 1n, cycleCount: 2n, serverNowUnixSeconds: now };
    const ready = { ...pomodoro, activeStartedAtUnixSeconds: 0n, activeSeconds: 30n, phase: "awaiting_resume", revision: 2n };
    vi.mocked(fetchCurrentFocus).mockResolvedValueOnce(pomodoro).mockResolvedValue(ready);
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(startBreak).mockResolvedValue(ready);
    vi.mocked(resumeFocus).mockResolvedValue({ ...pomodoro, cycleIndex: 2n, revision: 3n });
    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.startBreak }));
    expect(startBreak).toHaveBeenCalledWith(pomodoro, expect.any(String));
    const resume = await screen.findByRole("button", { name: strings.focusGuidance.resumeCycle });
    expect(screen.queryByRole("timer")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: strings.focusGuidance.pause })).not.toBeInTheDocument();
    await user.click(resume);
    expect(resumeFocus).toHaveBeenCalledWith(ready, expect.any(String));
  });

  it("keeps untimed sessions free of measured timers", async () => {
    vi.mocked(fetchCurrentFocus).mockResolvedValue({ ...session, mode: "untimed", phase: "unclassified" });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    renderWithProviders(<FocusPage />);
    expect(await screen.findByText(strings.focusGuidance.untimedDetail)).toBeInTheDocument();
    expect(screen.queryByRole("timer")).not.toBeInTheDocument();
    expect(screen.queryByText(strings.focusGuidance.recordedWork)).not.toBeInTheDocument();
  });

  it("exposes pause and resume as persisted transitions", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    vi.mocked(fetchCurrentFocus).mockResolvedValueOnce(session).mockResolvedValue({ ...session, state: "paused", revision: 2n });
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(pauseFocus).mockResolvedValue({ ...session, state: "paused", revision: 2n });
    vi.mocked(resumeFocus).mockResolvedValue({ ...session, revision: 3n });

    renderWithProviders(<FocusPage />);
    expect((await screen.findByTestId(selectors.pages.focus)).closest(".focus-active")).not.toBeNull();
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.pause }));
    expect(pauseFocus).toHaveBeenCalledWith(session, { idempotencyKey: expect.any(String), pauseReason: "interrupted" });

    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.resume }));
    expect(resumeFocus).toHaveBeenCalledWith({ ...session, state: "paused", revision: 2n }, expect.any(String));
  });

  it("reports an honest transition failure", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(session);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(pauseFocus).mockRejectedValue(new Error("conflict"));

    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.pause }));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.focusGuidance.commandUnconfirmed);
    expect(endFocus).not.toHaveBeenCalled();
  });

  it("captures an end-of-session note and attaches it to the ended session", async () => {
    const user = userEvent.setup();
    const ended = { ...session, state: "ended", endedAtUnixSeconds: 1900n, revision: 2n };
    vi.mocked(fetchCurrentFocus).mockResolvedValueOnce(session).mockResolvedValue(null);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(endFocus).mockResolvedValue(ended);
    vi.mocked(saveSessionNote).mockResolvedValue({ sessionId: session.id, localDate: "2026-09-19", note: "Shipped the outline", updatedAt: "2026-09-19T10:00:00Z" });
    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.end }));
    const note = await screen.findByLabelText(strings.focusGuidance.sessionNote);
    await user.type(note, "Shipped the outline");
    await user.click(screen.getByRole("button", { name: strings.focusGuidance.saveNote }));
    expect(saveSessionNote).toHaveBeenCalledWith({ sessionId: "focus-1", note: "Shipped the outline" });
  });

  it("does not invent a session when the current read is unavailable", async () => {
    vi.mocked(fetchCurrentFocus).mockRejectedValue(new Error("offline"));
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    renderWithProviders(<FocusPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.focusGuidance.unavailable);
    expect(screen.queryByRole("button", { name: strings.focusGuidance.start })).not.toBeInTheDocument();
  });

  it("records a manual actual and preserves an explicit correction path", async () => {
    const user = userEvent.setup();
    const actual = makeActual();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [actual], unconfirmedSessions: [] });
    vi.mocked(fetchActualCorrections).mockResolvedValue([create(ActualCorrectionSchema, { id: "correction-1", actualId: actual.id, previousMinutes: 45n, newMinutes: 30n, previousCertainty: "user_reported_approximate", newCertainty: "user_reported_approximate", reason: "Removed interruption", createdAtUnixSeconds: 0n })]);
    vi.mocked(recordManualActual).mockResolvedValue(actual);
    vi.mocked(correctActual).mockResolvedValue({ ...actual, reportedMinutes: 30n, revision: 2n });
    renderWithProviders(<FocusPage />);
    expect(screen.queryByLabelText(strings.focusGuidance.titleField)).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.openLedger }));
    const dialog = screen.getByTestId("overlays.responsive-dialog");
    const actionBar = dialog.querySelector("[data-rcl-overlay-action-bar]");
    expect(actionBar).toBeInTheDocument();
    expect(dialog.querySelector("footer")?.contains(actionBar)).toBe(true);
    expect(await screen.findByText(strings.focusGuidance.corrections_one)).toBeInTheDocument();
    await user.type(await screen.findByLabelText(strings.focusGuidance.titleField), "Review launch brief");
    await user.type(screen.getByLabelText(strings.focusGuidance.minutes), "45");
    await user.click(screen.getByRole("button", { name: strings.overlay.recordActual }));
    expect(recordManualActual).toHaveBeenCalledWith(expect.objectContaining({ title: "Review launch brief", reportedMinutes: 45, workItemId: undefined }));
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.correct }));
    const correctionInput = screen.getAllByLabelText(strings.focusGuidance.minutes)[1];
    if (!correctionInput) throw new Error("correction minutes input missing");
    await user.clear(correctionInput);
    await user.type(correctionInput, "30");
    await user.type(screen.getByLabelText(strings.focusGuidance.correctionReason), "Removed interruption");
    expect(within(dialog).getByTestId("focus-cancel-correction")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: strings.overlay.saveCorrection }));
    expect(correctActual).toHaveBeenCalledWith(actual, expect.objectContaining({ reportedMinutes: 30 }));
  });
  it("keeps break time out of recorded work and offers no early resume", async () => {
    const now = BigInt(Math.floor(Date.now() / 1000));
    vi.mocked(fetchCurrentFocus).mockResolvedValue({
      ...session, mode: "pomodoro", phase: "break", cycleCount: 2n, cycleIndex: 1n,
      workSeconds: 1_500n, breakSeconds: 300n, phaseStartedAtUnixSeconds: now - 5n,
      serverNowUnixSeconds: now, activeStartedAtUnixSeconds: 0n, activeSeconds: 1_500n,
    });
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    renderWithProviders(<FocusPage />);

    expect(await screen.findByText(strings.focusGuidance.onBreak)).toBeInTheDocument();
    expect(screen.getByRole("timer")).toHaveTextContent(/^04:/);
    expect(screen.queryByRole("button", { name: strings.focusGuidance.resumeCycle })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.focusGuidance.end })).toBeEnabled();
  });

  it("reports overlapping work and records an explicit duplicate with the same interval", async () => {
    const user = userEvent.setup();
    const labels = strings.focusActualReview;
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchWorkItems).mockResolvedValue(work);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    const duplicate = makeActual({ id: "log-1", title: "Duplicate estimate", reportedMinutes: 20n, overlapResolution: "duplicate" });
    vi.mocked(recordManualActual).mockRejectedValueOnce(new ConnectError("overlap", Code.FailedPrecondition, undefined, [{
      desc: FocusActualOverlapSchema,
      value: { sessions: [{ sessionId: "s-1", revision: 2n }] },
    }])).mockResolvedValueOnce(duplicate);
    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.openLedger }));
    await user.type(await screen.findByLabelText(strings.focusGuidance.titleField), "Duplicate estimate");
    await user.type(screen.getByLabelText(strings.focusGuidance.minutes), "20");
    await user.click(screen.getByText(labels.addInterval));
    fireEvent.change(screen.getByLabelText(labels.intervalStart), { target: { value: "09:10" } });
    fireEvent.change(screen.getByLabelText(labels.intervalEnd), { target: { value: "09:20" } });
    await user.click(screen.getByRole("button", { name: strings.overlay.recordActual }));
    expect(await screen.findByText(labels.invalidInterval)).toBeVisible();
    expect(recordManualActual).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText(labels.intervalEnd), { target: { value: "09:45" } });
    await user.click(screen.getByRole("button", { name: strings.overlay.recordActual }));
    expect(await screen.findByText(labels.overlap)).toBeVisible();
    expect(screen.getByRole("button", { name: labels.replace })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: labels.duplicate }));
    expect(recordManualActual).toHaveBeenCalledTimes(2);
    const [ordinary, classified] = vi.mocked(recordManualActual).mock.calls.map(([request]) => request);
    expect(classified?.interval).toEqual(ordinary?.interval);
    expect(classified?.idempotencyKey).not.toBe(ordinary?.idempotencyKey);
    expect(classified?.overlapResolution).toBe("duplicate");
  });

  it("retries a forgotten timer correction with the original revision and recorded zero", async () => {
    const user = userEvent.setup();
    const labels = strings.focusActualReview;
    const unconfirmed = {
      ...session, state: "ended", needsActualReview: true, unconfirmedSeconds: 14_400n, revision: 3n,
    };
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchFocusLedger)
      .mockResolvedValueOnce({ actuals: [], unconfirmedSessions: [unconfirmed] })
      .mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(recordManualActual).mockRejectedValueOnce(new Error("no response")).mockResolvedValueOnce(makeActual({ workItemId: session.workItemId, title: session.title, reportedMinutes: 0n, overlapResolution: "replace_session" }));
    renderWithProviders(<FocusPage />);
    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.openLedger }));
    await user.click(await screen.findByRole("button", { name: labels.open }));
    const timeWorked = screen.getByLabelText(labels.workedMinutes);
    await waitFor(() => expect(timeWorked).toHaveFocus());
    await user.type(timeWorked, "0");
    await user.click(screen.getByRole("button", { name: labels.save }));
    expect(await screen.findByText(labels.unconfirmedChange)).toBeVisible();
    expect(timeWorked).toBeDisabled();
    await user.click(screen.getByRole("button", { name: labels.retry }));
    expect(recordManualActual).toHaveBeenCalledTimes(2);
    expect(vi.mocked(recordManualActual).mock.calls[1]).toEqual(vi.mocked(recordManualActual).mock.calls[0]);
    expect(recordManualActual).toHaveBeenCalledWith(expect.objectContaining({
      reportedMinutes: 0, session: { id: unconfirmed.id, revision: 3n }, overlapResolution: "replace_session",
    }));
    await waitFor(() => expect(screen.queryByRole("button", { name: labels.open })).not.toBeInTheDocument());
  });

  it("links a manual actual only to the work explicitly selected in its ledger", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCurrentFocus).mockResolvedValue(null);
    vi.mocked(fetchWorkItems).mockResolvedValue([]);
    vi.mocked(fetchWorkItemsForLinking).mockResolvedValue(work);
    vi.mocked(fetchFocusLedger).mockResolvedValue({ actuals: [], unconfirmedSessions: [] });
    vi.mocked(recordManualActual).mockResolvedValue(makeActual({ id: "manual", workItemId: "work-1", title: "Drafted the lead" }));
    renderWithProviders(<FocusPage />);

    await user.click(await screen.findByRole("button", { name: strings.focusGuidance.openLedger }));
    const dialog = screen.getByRole("dialog");
    await within(dialog).findByRole("button", { name: strings.focusActualReview.actualWorkLink });
    const select = dialog.querySelector("select");
    if (!select) throw new Error("Missing optional actual-work picker");
    expect(select).toHaveValue("");
    await user.selectOptions(select, "work-1");
    await user.type(within(dialog).getByLabelText(strings.focusGuidance.titleField), "Drafted the lead");
    await user.type(within(dialog).getByLabelText(strings.focusGuidance.minutes), "12");
    await user.click(within(dialog).getByRole("button", { name: strings.overlay.recordActual }));
    expect(recordManualActual).toHaveBeenCalledWith(expect.objectContaining({
      workItemId: "work-1", title: "Drafted the lead", reportedMinutes: 12,
    }));
  });

});
