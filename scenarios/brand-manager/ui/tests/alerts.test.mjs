import { test, expect, vi, afterEach } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

function setup() {
  vi.useFakeTimers();
  const panel = document.createElement("div");
  const queue = [{ k: "rev", id: "brand", d: "private note" }];
  const ui = createContext({
    setTimeout,
    clearTimeout,
    SV: { n_hub: true },
    ACT: { done: [] },
    A: {},
    V: {},
    $: () => panel,
    esc: String,
    say: vi.fn(),
    pendingActivity: () => queue,
    hash: (s) => s.length,
    flushWorkspace: vi.fn(),
    api: vi.fn(),
    scheduleSave: vi.fn(),
  });
  runInContext(featureSource(["library/alerts"]), ui);
  return { queue, panel, ui };
}
afterEach(() => vi.useRealTimers());

test("activity surfaces unconfirmed delivery without repeated retries, then records a confirmed receipt", async () => {
  const { ui, panel } = setup();
  ui.api
    .mockResolvedValueOnce({ accepted: false })
    .mockResolvedValueOnce({ accepted: true });
  ui.scheduleBrandAlerts();
  await vi.advanceTimersByTimeAsync(650);
  expect(panel.textContent).toContain("Retry alert");
  expect(ui.SV.lastAlertState).toBeUndefined();
  ui.scheduleBrandAlerts();
  await vi.advanceTimersByTimeAsync(650);
  expect(ui.api).toHaveBeenCalledOnce();
  await ui.A.retryAlert();
  expect(ui.api).toHaveBeenCalledTimes(2);
  expect(ui.SV.lastAlertState).toBe(ui.api.mock.lastCall[1].body.state);
  expect(JSON.stringify(ui.api.mock.lastCall)).not.toContain("private note");
  expect(panel.textContent).toBe("");
});

test("a second alert waits for the first receipt, then sends the latest count once", async () => {
  const { ui, queue, panel } = setup();
  let finish;
  ui.api
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    )
    .mockResolvedValue({ accepted: true });
  ui.scheduleBrandAlerts();
  await vi.advanceTimersByTimeAsync(650);
  expect(panel.textContent).toContain("Sending alert");
  queue.push({ id: "other", k: "rev", d: "second" });
  ui.scheduleBrandAlerts();
  ui.scheduleBrandAlerts();
  await vi.advanceTimersByTimeAsync(1000);
  expect(ui.api).toHaveBeenCalledOnce();
  finish({ accepted: true });
  await vi.advanceTimersByTimeAsync(1300);
  expect(ui.api.mock.calls.map(([, request]) => request.body.pending)).toEqual([
    1, 2,
  ]);
  expect(ui.SV.lastAlertState).toBe(ui.api.mock.lastCall[1].body.state);
});

test("disabling alerts during save prevents delivery", async () => {
  const { ui } = setup();
  ui.flushWorkspace.mockImplementation(() => {
    ui.SV.n_hub = false;
  });
  ui.scheduleBrandAlerts();
  await vi.advanceTimersByTimeAsync(650);
  expect(ui.api).not.toHaveBeenCalled();
  expect(ui.SV.lastAlertState).toBeUndefined();
});
