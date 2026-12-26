import assert from "node:assert/strict";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { createElement, createRef } from "react";
import { afterEach, test, vi } from "vitest";
import { OrchestrationTab, type OrchestrationTabHandle } from "./OrchestrationTab.js";
import type { OrchestrationSettings } from "../../../hooks/useOrchestrationSettings.js";
import { renderWithProviders } from "../../../test-utils/index.js";

afterEach(() => vi.unstubAllGlobals());

const settings: OrchestrationSettings = {
  runExecution: { runTimeoutMinutes: 20, maxConcurrentRuns: 2, maxTurns: 8, maxChildDepth: 3 },
  safetyIsolation: { requireSandbox: true, requireApproval: true, networkAccess: "localhost" },
  operationApprovals: { runCreation: false, runManagement: false, runDeletion: false, investigation: false, effortDelivery: false, effortMetadata: false },
  healthDetection: { heartbeatIntervalSeconds: 10, staleThresholdSeconds: 60, maxRecoveryAgeSeconds: 120, reconcilerIntervalSeconds: 30 },
  processTermination: { gracePeriodSeconds: 5, killProcessGroup: true, killOrphans: true, orphanGracePeriodSeconds: 10, terminationMaxRetries: 2 },
};

test("OrchestrationTab reports loading and unavailable states", () => {
  const { rerender } = renderWithProviders(createElement(OrchestrationTab, { settings: null, loading: true, error: null, onSave: vi.fn(), onReset: vi.fn() }));
  assert.ok(screen.getByText("Loading orchestration settings..."));
  rerender(createElement(OrchestrationTab, { settings: null, loading: false, error: null, onSave: vi.fn(), onReset: vi.fn() }));
  assert.ok(screen.getByText("No orchestration settings available."));
});

test("sandbox review setting does not imply it controls run permissions", () => {
  renderWithProviders(createElement(OrchestrationTab, { settings, loading: false, error: null, onSave: vi.fn(), onReset: vi.fn() }));
  const control = screen.getByRole("checkbox", { name: /Sandbox change review/i });
  assert.equal(control.hasAttribute("disabled"), true);
  assert.ok(screen.getByText(/does not control permission to start or manage runs/i));
});

test("operation approval controls save the selected policy", async () => {
  const ref = createRef<OrchestrationTabHandle>();
  const onSave = vi.fn(async () => undefined);
  renderWithProviders(createElement(OrchestrationTab, { ref, settings, loading: false, error: null, onSave, onReset: vi.fn() }));
  fireEvent.click(screen.getByRole("checkbox", { name: "Create runs and tasks" }));
  await act(async () => { await ref.current?.save(); });
  assert.equal(onSave.mock.calls[0]?.[0].operationApprovals.runCreation, true);
  assert.equal(onSave.mock.calls[0]?.[0].operationApprovals.runManagement, false);
});

test("operation permissions are unavailable with an older server", () => {
  const legacy = { ...settings, operationApprovals: undefined } as unknown as OrchestrationSettings;
  renderWithProviders(createElement(OrchestrationTab, { settings: legacy, loading: false, error: null, onSave: vi.fn(), onReset: vi.fn() }));
  assert.equal(screen.getByRole("checkbox", { name: "Create runs and tasks" }).hasAttribute("disabled"), true);
  assert.ok(screen.getByText(/require an updated Agent Manager server/i));
});

test("temporarily suspends one enabled approval for a chosen time and clears it", async () => {
  const approvalSettings = {
    ...settings,
    operationApprovals: { ...settings.operationApprovals, runCreation: true },
  };
  let expiry: string | undefined;
  const fetch = vi.fn(async (_url: string, init?: RequestInit) => {
    const body = JSON.parse(String(init?.body ?? "{}")) as { operation?: string; durationMinutes?: number };
    expiry = body.durationMinutes ? new Date(Date.now() + body.durationMinutes * 60_000).toISOString() : undefined;
    return new Response(JSON.stringify({
      ...approvalSettings,
      operationApprovals: {
        ...approvalSettings.operationApprovals,
        temporaryBypassUntil: expiry ? { [body.operation ?? "run.create"]: expiry } : undefined,
      },
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(createElement(OrchestrationTab, { settings: approvalSettings, loading: false, error: null, onSave: vi.fn(), onReset: vi.fn() }));

  fireEvent.change(screen.getByLabelText("Temporary approval duration in minutes"), { target: { value: "90" } });
  fireEvent.click(screen.getByRole("button", { name: "Suspend approval" }));
  await screen.findByText(/Approval suspended until/);
  assert.deepEqual(JSON.parse(String(fetch.mock.calls[0]?.[1]?.body)), { operation: "run.create", durationMinutes: 90 });

  fireEvent.click(screen.getByRole("button", { name: "Restore approval now" }));
  await waitFor(() => assert.equal(fetch.mock.calls.length, 2));
  assert.deepEqual(JSON.parse(String(fetch.mock.calls[1]?.[1]?.body)), { operation: "run.create", durationMinutes: 0 });
  await screen.findByText("No active temporary override for this operation.");
});

test("temporary approval suspension stays unavailable when that approval is disabled", () => {
  renderWithProviders(createElement(OrchestrationTab, { settings, loading: false, error: null, onSave: vi.fn(), onReset: vi.fn() }));
  assert.equal((screen.getByRole("button", { name: "Suspend approval" }) as HTMLButtonElement).disabled, true);
});

test("OrchestrationTab validates unsafe recovery windows and saves only a valid dirty draft", async () => {
  const ref = createRef<OrchestrationTabHandle>();
  const onSave = vi.fn(async () => undefined);
  const dirty = vi.fn();
  renderWithProviders(createElement(OrchestrationTab, { ref, settings, loading: false, error: null, onSave, onReset: vi.fn(), onDirtyChange: dirty }));
  await waitFor(() => assert.equal(ref.current?.hasChanges, false));
  fireEvent.change(screen.getByLabelText("Heartbeat Interval"), { target: { value: "60" } });
  await waitFor(() => assert.equal(ref.current?.hasChanges, true));
  await act(async () => { await ref.current?.save(); });
  assert.ok(screen.getByText("Heartbeat interval must be less than stale threshold."));
  assert.equal(onSave.mock.calls.length, 0);

  fireEvent.change(screen.getByLabelText("Heartbeat Interval"), { target: { value: "10" } });
  fireEvent.change(screen.getByLabelText("Max Turns"), { target: { value: "12" } });
  await act(async () => { await ref.current?.save(); });
  await waitFor(() => assert.equal(onSave.mock.calls.length, 1));
  assert.equal(onSave.mock.calls[0]?.[0].runExecution.maxTurns, 12);
  assert.ok(dirty.mock.calls.some(([value]) => value === true));
});

test("OrchestrationTab surfaces save/reset errors and delegates reset", async () => {
  const ref = createRef<OrchestrationTabHandle>();
  const onReset = vi.fn(async () => { throw new Error("reset unavailable"); });
  renderWithProviders(createElement(OrchestrationTab, { ref, settings, loading: false, error: "server warning", onSave: vi.fn(async () => { throw new Error("save unavailable"); }), onReset }));
  fireEvent.change(screen.getByLabelText("Max Turns"), { target: { value: "9" } });
  await act(async () => { await ref.current?.save(); });
  await waitFor(() => assert.ok(screen.getByText("save unavailable")));
  await act(async () => { await ref.current?.reset(); });
  await waitFor(() => assert.ok(screen.getByText("reset unavailable")));
  assert.equal(onReset.mock.calls.length, 1);
});

test("OrchestrationTab persists safety controls and reports every recovery-window violation", async () => {
  const ref = createRef<OrchestrationTabHandle>();
  const onSave = vi.fn(async () => undefined);
  renderWithProviders(createElement(OrchestrationTab, { ref, settings, loading: false, error: null, onSave, onReset: vi.fn() }));
  fireEvent.change(screen.getByLabelText("Stale Threshold"), { target: { value: "120" } });
  fireEvent.change(screen.getByLabelText("Max Recovery Age"), { target: { value: "100" } });
  fireEvent.change(screen.getByLabelText("Grace Period"), { target: { value: "60" } });
  fireEvent.change(screen.getByLabelText("Termination Max Retries"), { target: { value: "2" } });
  await act(async () => { await ref.current?.save(); });
  assert.ok(screen.getByText("Stale threshold must be less than max recovery age."));
  assert.ok(screen.getByText(/Grace period \(60s\) x max retries \(2\) = 120s/));
  assert.equal(onSave.mock.calls.length, 0);

  fireEvent.change(screen.getByLabelText("Max Recovery Age"), { target: { value: "240" } });
  fireEvent.change(screen.getByLabelText("Grace Period"), { target: { value: "5" } });
  fireEvent.change(screen.getByLabelText("Network Access"), { target: { value: "full" } });
  fireEvent.click(screen.getByText("Require Sandbox"));
  fireEvent.click(screen.getByText("Kill Orphans"));
  await act(async () => { await ref.current?.save(); });
  await waitFor(() => assert.equal(onSave.mock.calls.length, 1));
  assert.equal(onSave.mock.calls[0]?.[0].safetyIsolation.networkAccess, "full");
  assert.equal(onSave.mock.calls[0]?.[0].safetyIsolation.requireSandbox, false);
  assert.equal(onSave.mock.calls[0]?.[0].processTermination.killOrphans, false);
});

test("child depth cap saves with run execution limits", async () => {
  const ref = createRef<OrchestrationTabHandle>();
  const onSave = vi.fn(async () => undefined);
  renderWithProviders(createElement(OrchestrationTab, { ref, settings, loading: false, error: null, onSave, onReset: vi.fn() }));
  fireEvent.change(screen.getByLabelText("Max Child Depth"), { target: { value: "2" } });
  await act(async () => { await ref.current?.save(); });
  assert.equal(onSave.mock.calls[0]?.[0].runExecution.maxChildDepth, 2);
  assert.equal(onSave.mock.calls[0]?.[0].runExecution.maxTurns, 8);
});

test("managed goal compaction uses the server threshold and preserves the rest of the policy", async () => {
  const ref = createRef<OrchestrationTabHandle>();
  const onSave = vi.fn(async (_value: OrchestrationSettings) => undefined);
  const goalLoop = { enabled: true, maxTurns: 40, maxConsecutiveUnknown: 2, lowUsagePercent: 20, compactPercent: 35, modelWindows: { custom: 10000 } };
  renderWithProviders(createElement(OrchestrationTab, { ref, settings: { ...settings, goalLoop }, loading: false, error: null, onSave, onReset: vi.fn() }));
  const input = screen.getByRole("spinbutton", { name: "Managed goal compaction" }) as HTMLInputElement;
  assert.equal(input.value, "35");
  for (const value of ["", "0", "101", "35.5"]) {
    fireEvent.change(input, { target: { value } });
    await act(async () => { await ref.current?.save(); });
    assert.equal(onSave.mock.calls.length, 0);
  }
  fireEvent.change(input, { target: { value: "48" } });
  await act(async () => { await ref.current?.save(); });
  assert.deepEqual(onSave.mock.calls[0]?.[0].goalLoop, { ...goalLoop, compactPercent: 48 });
});

test("older servers do not acquire an invented threshold", () => {
  renderWithProviders(createElement(OrchestrationTab, { settings, loading: false, error: null, onSave: vi.fn(), onReset: vi.fn() }));
  assert.equal(screen.queryByLabelText("Managed goal compaction"), null);
});
