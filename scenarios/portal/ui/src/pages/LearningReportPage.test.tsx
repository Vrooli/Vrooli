import { act, fireEvent, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { getLearningReport } from "../api/learningReports";
import { ChatAccountProvider } from "../features/chat/ChatAccount";
import { renderWithProviders } from "../test-utils";
import { LearningReportPage } from "./LearningReportPage";

vi.mock("../api/learningReports", async importOriginal => {
  const actual = await importOriginal<typeof import("../api/learningReports")>();
  return { ...actual, getLearningReport: vi.fn() };
});

const account = { id: "operator", realm: "local", token: "portal-token", expires: Date.now() + 60_000 };
const report = { run: { outcome: "unknown", owner_receipts: { browser: null, desktop: null }, assertions: null, errors: [] }, measurements: {}, comparison: {}, unknown: ["waiting for owner receipt"] };

beforeEach(() => {
  vi.useRealTimers();
  vi.mocked(getLearningReport).mockReset();
});

it("refreshes a pending report until reconciliation reaches a terminal state", async () => {
  vi.useFakeTimers();
  vi.mocked(getLearningReport)
    .mockResolvedValueOnce({ report_id: "report-1", status: "processing", report })
    .mockResolvedValueOnce({ report_id: "report-1", status: "complete", report });
  let view!: ReturnType<typeof renderWithProviders>;
  await act(async () => {
    view = renderWithProviders(
    <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={["/reports/report-1"]}>
      <ChatAccountProvider account={account}><Routes><Route path="/reports/:id" element={<LearningReportPage />} /></Routes></ChatAccountProvider>
    </MemoryRouter>,
    { withoutRouter: true },
    );
    await Promise.resolve();
  });

  expect(screen.getByRole("button", { name: "learningReport.refreshReport" })).toBeInTheDocument();
  await act(async () => { await vi.advanceTimersByTimeAsync(1500); });
  expect(screen.queryByRole("button", { name: "learningReport.refreshReport" })).not.toBeInTheDocument();
  expect(getLearningReport).toHaveBeenCalledTimes(2);
  const firstSignal = vi.mocked(getLearningReport).mock.calls[0]?.[2];
  expect(firstSignal).toBeDefined();
  view.unmount();
  expect(firstSignal?.aborted).toBe(true);
});

it("lets the operator manually refresh and renders partial receipts and unknowns", async () => {
  vi.useFakeTimers();
  const partialReport = {
    run: { outcome: "failed", owner_receipts: { browser: { execution_id: "browser-run-retained" }, desktop: null }, assertions: null, errors: [{ class: "desktop_failed" }] },
    measurements: { tool_round_trips: null },
    comparison: { baseline: {}, current: {}, reliability: { status: "unknown" }, assertion_integrity: { status: "unmeasured" }, truncated: null },
    unknown: ["Device Control receipt unavailable"],
  };
  vi.mocked(getLearningReport)
    .mockResolvedValueOnce({ report_id: "report-1", status: "unknown", report })
    .mockResolvedValueOnce({ report_id: "report-1", status: "partial", report: partialReport });
  const view = renderWithProviders(
    <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={["/reports/report-1"]}>
      <ChatAccountProvider account={account}><Routes><Route path="/reports/:id" element={<LearningReportPage />} /></Routes></ChatAccountProvider>
    </MemoryRouter>,
    { withoutRouter: true },
  );
  await act(async () => { await Promise.resolve(); });
  fireEvent.click(screen.getByRole("button", { name: "learningReport.refreshReport" }));
  await act(async () => { await Promise.resolve(); });
  expect(screen.getByText("browser-run-retained")).toBeInTheDocument();
  expect(screen.getByText(/Device Control receipt unavailable/)).toBeInTheDocument();
  expect(screen.getAllByText("learningReport.unknownValue").length).toBeGreaterThan(0);
  expect(getLearningReport).toHaveBeenCalledTimes(2);
  view.unmount();
});
