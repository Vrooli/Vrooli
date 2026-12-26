import assert from "node:assert/strict";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { createElement, useState, type ComponentProps, type ReactNode } from "react";
import { test, vi } from "vitest";
import { RunDetail } from "./RunDetail.js";
import { renderWithProviders } from "../test-utils/index.js";
import { makeRun } from "../test-utils/fixtures/runs.js";

vi.mock("@vrooli/react-component-library/useMediaQuery/1", () => ({ useMediaQuery: () => false, useBreakpoint: () => true }));
// Mobile action tests exercise the RunDetail shell; the report transport is
// covered independently. Keeping it synchronous prevents jsdom's relative
// fetch rejection/retry handles from outliving this worker.
vi.mock("../hooks/useApi.js", () => ({
  useRunReport: () => ({ data: null, loading: false, error: null, refetch: vi.fn() }),
}));
vi.mock("../features/usage/RunUsagePanel.js", () => ({ RunUsagePanel: () => null }));
vi.mock("./RunTimeline.js", () => ({
  RunTimeline: () => createElement("div", null, "timeline"),
}));
vi.mock("./runs/FallbackTimeline.js", () => ({
  FallbackTimeline: () => null,
}));

function MobileHeaderHost({ children }: { children: (props: { onMobileHeaderLeft: (node: ReactNode | null) => void; onMobileHeaderRight: (node: ReactNode | null) => void }) => ReactNode }) {
  const [left, setLeft] = useState<ReactNode>(null);
  const [right, setRight] = useState<ReactNode>(null);
  return createElement("div", null,
    createElement("div", { "data-testid": "mobile-header-left" }, left),
    createElement("div", { "data-testid": "mobile-header-right" }, right),
    children({ onMobileHeaderLeft: setLeft, onMobileHeaderRight: setRight }),
  );
}

type MobileHandlers = Pick<ComponentProps<typeof RunDetail>,
  "onApprove" | "onReject" | "onRetry" | "onResumeFromFailure" | "onInvestigate" | "onApplyInvestigation" |
  "onStop" | "onDelete" | "onContinue" | "onDeleteMessage">;

function createMobileHandlers(overrides: Partial<MobileHandlers> = {}): MobileHandlers {
  return {
    onApprove: vi.fn(async () => undefined), onReject: vi.fn(async () => undefined),
    onRetry: vi.fn(async (run) => run), onResumeFromFailure: vi.fn(), onInvestigate: vi.fn(),
    onApplyInvestigation: vi.fn(), onStop: vi.fn(async () => undefined), onDelete: vi.fn(),
    onContinue: vi.fn(async () => undefined), onDeleteMessage: vi.fn(async () => undefined),
    ...overrides,
  };
}

function renderMobileRunDetail(run: ReturnType<typeof makeRun>, handlers = createMobileHandlers()) {
  const renderDetail = ({ onMobileHeaderLeft, onMobileHeaderRight }: { onMobileHeaderLeft: (node: ReactNode | null) => void; onMobileHeaderRight: (node: ReactNode | null) => void }) => createElement(RunDetail, {
    run, events: [], diff: null, eventsLoading: false, diffLoading: false,
    task: null, taskTitle: "Mobile task", profileName: "Reliability",
    ...handlers, deleteLoading: false, onMobileHeaderLeft, onMobileHeaderRight,
  });
  const view = renderWithProviders(createElement(MobileHeaderHost, { children: renderDetail }));
  return { view, handlers };
}

test("RunDetail mobile menu executes each enabled lifecycle action and closes after selection", async () => {
  const run = makeRun({
    id: "mobile-run",
    actions: { canStop: true, canInvestigate: true, canApplyInvestigation: true, canRetry: true, canResumeFromFailure: true, canReview: true, canDelete: true },
  });
  const stop = vi.fn(async () => undefined);
  const investigate = vi.fn();
  const apply = vi.fn();
  const retry = vi.fn(async (value) => value);
  const resume = vi.fn();
  const remove = vi.fn();
  renderMobileRunDetail(run, createMobileHandlers({ onRetry: retry, onResumeFromFailure: resume, onInvestigate: investigate, onApplyInvestigation: apply, onStop: stop, onDelete: remove }));

  fireEvent.click(within(screen.getByTestId("mobile-header-right")).getByTitle("Stop run"));
  await waitFor(() => assert.equal(stop.mock.calls.length, 1));
  const header = within(screen.getByTestId("mobile-header-right"));
  const choose = (name: string) => {
    fireEvent.click(header.getByLabelText("Run actions"));
    const action = header.getByText(name, { selector: "button" });
    fireEvent.click(action);
    assert.equal(action.isConnected, false);
    assert.equal(header.queryByText(name, { selector: "button" }), null);
  };
  choose("Investigate"); choose("Apply Fixes"); choose("Re-run"); choose("Resume"); choose("Delete"); choose("Review");

  assert.deepEqual(investigate.mock.calls, [["mobile-run"]]);
  assert.deepEqual(apply.mock.calls, [["mobile-run"]]);
  assert.equal(retry.mock.calls[0]?.[0], run); assert.equal(resume.mock.calls[0]?.[0], run); assert.equal(remove.mock.calls[0]?.[0], run);
  await waitFor(() => assert.ok(screen.getByRole("heading", { name: "Review Changes" })));
});

test("RunDetail mobile menu closes when an operator clicks outside it", () => {
  const run = makeRun({ actions: { canInvestigate: true } });
  renderMobileRunDetail(run);
  const header = within(screen.getByTestId("mobile-header-right"));
  fireEvent.click(header.getByRole("button", { name: "Run actions" }));
  assert.ok(header.getByRole("button", { name: "Investigate" }));
  fireEvent.mouseDown(document.body);
  assert.ok(header.queryByRole("button", { name: "Investigate" }) === null);
});

test("RunDetail supplies mobile header controls that open and dismiss its run-details dialog", async () => {
  const run = makeRun({ id: "header-run", actions: { canStop: true } });
  renderMobileRunDetail(run);

  await waitFor(() => assert.ok(screen.getByTestId("mobile-header-left").querySelector("button")));
  fireEvent.click(screen.getByTitle("Run details"));
  assert.ok(screen.getByRole("heading", { name: "Run Details" }));
  fireEvent.keyDown(document, { key: "Escape" });
  await waitFor(() => assert.ok(screen.queryByRole("heading", { name: "Run Details" }) === null));
});

test("RunDetail mobile details lets an operator copy the full identifier and dismiss via backdrop", async () => {
  const clipboard = { writeText: vi.fn(async () => undefined) };
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: clipboard });
  const run = makeRun({ id: "mobile-full-run-id" });
  renderMobileRunDetail(run);

  await waitFor(() => assert.ok(screen.getByTitle("Run details")));
  fireEvent.click(screen.getByTitle("Run details"));
  await waitFor(() => assert.ok(screen.getByRole("heading", { name: "Run Details" })));
  fireEvent.click(screen.getAllByTitle("Copy run ID: mobile-full-run-id")[1]!);
  await waitFor(() => assert.deepEqual(clipboard.writeText.mock.calls, [["mobile-full-run-id"]]));
  fireEvent.click(screen.getByTestId("mobile-run-details.backdrop"));
  await waitFor(() => assert.ok(screen.queryByRole("heading", { name: "Run Details" }) === null));
});

test("RunDetail shows copied only after clipboard success and handles a rejected write", async () => {
  const pending: Array<{ resolve: () => void; reject: (error: Error) => void }> = [];
  const clipboard = {
    writeText: vi.fn(() => new Promise<void>((resolve, reject) => pending.push({ resolve: () => resolve(), reject }))),
  };
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: clipboard });
  const run = makeRun({ id: "deferred-mobile-run-id" });
  const { view } = renderMobileRunDetail(run);
  try {
    await waitFor(() => assert.ok(screen.getByTitle("Run details")));
    fireEvent.click(screen.getByTitle("Run details"));
    await waitFor(() => assert.ok(screen.getByRole("heading", { name: "Run Details" })));
    const copyButton = screen.getAllByTitle("Copy run ID: deferred-mobile-run-id")[1]!;
    const isCopied = () => copyButton.querySelector("svg")?.classList.contains("lucide-check") ?? false;
    vi.useFakeTimers();

    fireEvent.click(copyButton);
    assert.equal(isCopied(), false, "pending clipboard writes must not claim success");
    await act(async () => {
      pending[0]!.resolve();
      await Promise.resolve();
    });
    assert.equal(isCopied(), true);
    await act(async () => { await vi.advanceTimersByTimeAsync(1499); });
    assert.equal(isCopied(), true);
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    assert.equal(isCopied(), false, "RunDetail feedback should clear after 1.5 seconds");

    fireEvent.click(copyButton);
    await act(async () => {
      pending[1]!.reject(new Error("clipboard denied"));
      await Promise.resolve();
    });
    assert.equal(isCopied(), false, "a rejected clipboard write must not claim success");
  } finally {
    view.unmount();
    vi.useRealTimers();
  }
});

test("RunDetail mobile menu omits unavailable lifecycle actions without invoking their callbacks", () => {
  const run = makeRun({
    id: "unavailable-mobile-run",
    actions: {
      canStop: false,
      canInvestigate: false,
      canApplyInvestigation: false,
      canRetry: false,
      canResumeFromFailure: false,
      canReview: false,
      canApprove: false,
      canReject: false,
      canDelete: false,
    },
  });
  const handlers = createMobileHandlers();
  renderMobileRunDetail(run, handlers);

  const header = within(screen.getByTestId("mobile-header-right"));
  assert.ok(header.queryByTitle("Stop run") === null);
  fireEvent.click(header.getByRole("button", { name: "Run actions" }));

  for (const name of ["Investigate", "Apply Fixes", "Re-run", "Resume", "Review", "Delete"]) {
    assert.ok(header.queryByRole("button", { name }) === null, `${name} must not be offered`);
  }
  assert.equal(handlers.onStop.mock.calls.length, 0);
  assert.equal(handlers.onInvestigate.mock.calls.length, 0);
  assert.equal(handlers.onApplyInvestigation.mock.calls.length, 0);
  assert.equal(handlers.onRetry.mock.calls.length, 0);
  assert.equal(handlers.onResumeFromFailure.mock.calls.length, 0);
  assert.equal(handlers.onApprove.mock.calls.length, 0);
  assert.equal(handlers.onReject.mock.calls.length, 0);
  assert.equal(handlers.onDelete.mock.calls.length, 0);
});
