import assert from "node:assert/strict";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement } from "react";
import { afterEach, test, vi } from "vitest";
import App from "./App.js";
import { RunStatus } from "./types.js";
import { renderWithProviders } from "./test-utils/index.js";

const state = vi.hoisted(() => ({
  api: {
    refetch: vi.fn(), createTask: vi.fn(), createRun: vi.fn(), getRun: vi.fn(), getRunEvents: vi.fn(),
    health: null as unknown, profiles: [] as unknown[], tasks: [] as unknown[], runs: [] as unknown[], snapshots: {} as Record<string, unknown>, mobile: false,
  },
  websocket: vi.fn(), events: vi.fn(),
  reconciliationIntents: [] as Array<{ runId: string; afterSequence?: bigint; reason: string }>,
}));
/** The options App hands the websocket hook. */
interface SocketOptions { onStatusChange: (status: string) => void; onMessage: (message: { type: string; payload: unknown }) => void }
const emptyActions = { runsSnapshotLoaded: vi.fn(), runSnapshotLoaded: vi.fn(), runStatusReceived: vi.fn(), runEventReceived: vi.fn(), taskStatusReceived: vi.fn(), connected: vi.fn(), disconnected: vi.fn(), eventsGapFilled: vi.fn(), clearReconciliationIntent: vi.fn() };

vi.mock("./hooks/useApi.js", () => ({
  useHealth: () => ({ data: state.api.health, error: null, refetch: state.api.refetch }),
  useProfiles: () => ({ data: state.api.profiles, refetch: state.api.refetch }),
  useTasks: () => ({ data: state.api.tasks, refetch: state.api.refetch, createTask: state.api.createTask, getTask: vi.fn() }),
  useRuns: () => ({ data: state.api.runs, refetch: state.api.refetch, createRun: state.api.createRun, getRun: state.api.getRun, getRunEvents: state.api.getRunEvents }),
  useDashboardRunCounts: () => ({ refetch: state.api.refetch }),
  useRolePolicyCatalog: () => ({ data: null }),
  usePermissionPolicy: () => ({ data: undefined, loading: false, error: null }),
}));
vi.mock("./hooks/useWebSocket.js", () => ({ useWebSocket: (options: unknown) => { state.websocket(options); return { status: "connected", subscribe: vi.fn(), unsubscribe: vi.fn() }; } }));
vi.mock("./hooks/useRunEventStore.js", () => ({ useRunEventStore: () => { state.events(); return { state: { runsById: state.api.snapshots }, actions: emptyActions, reconciliationIntents: state.reconciliationIntents }; } }));
vi.mock("./pages/DashboardPage.js", () => ({ DashboardPage: ({ onRefresh, onNavigateToRun, runs }: { onRefresh: () => void; onNavigateToRun: (id: string, tab?: string) => void; runs: unknown[] }) => createElement("div", null, "Dashboard page", createElement("span", { "data-testid": "dashboard-runs" }, String(runs.length)), createElement("button", { onClick: onRefresh }, "Dashboard refresh"), createElement("button", { onClick: () => onNavigateToRun("run-9", "diff") }, "Dashboard run")) }));
vi.mock("./pages/ProfilesPage.js", () => ({ ProfilesPage: () => createElement("div", null, "Profiles page") }));
vi.mock("./pages/TasksPage.js", () => ({ TasksPage: () => createElement("div", null, "Tasks page") }));
vi.mock("./pages/RunsPage.js", () => ({ RunsPage: () => createElement("div", null, "Runs page") }));
vi.mock("./pages/WorkflowsPage.js", () => ({ WorkflowsPage: () => createElement("div", null, "Workflows page") }));
vi.mock("./pages/WatchesPage.js", () => ({ WatchesPage: () => createElement("div", null, "Watches page") }));
vi.mock("./pages/EffortsPage.js", () => ({ EffortsPage: () => createElement("div", null, "Efforts page") }));
vi.mock("./features/usage/index.js", () => ({ UsagePage: () => createElement("div", null, "Usage page") }));
vi.mock("./features/health/index.js", () => ({ HealthPage: () => createElement("div", null, "Health page") }));
vi.mock("./components/dialogs/StatusDialog.js", () => ({ StatusDialog: ({ onOpenChange }: { onOpenChange: (open: boolean) => void }) => createElement("div", null, "Status dialog", createElement("button", { onClick: () => onOpenChange(false) }, "Close status")) }));
vi.mock("./components/dialogs/SettingsDialog/index.js", () => ({ SettingsDialog: ({ onOpenChange, onPurgeComplete }: { onOpenChange: (open: boolean) => void; onPurgeComplete: () => void }) => createElement("div", null, "Settings dialog", createElement("button", { onClick: onPurgeComplete }, "Purge complete"), createElement("button", { onClick: () => onOpenChange(false) }, "Close settings")) }));
vi.mock("./components/QuickRunDialog.js", () => ({ QuickRunDialog: ({ onOpenChange, onRunCreated, defaultProjectRoot, profiles }: { onOpenChange: (open: boolean) => void; onRunCreated: (run: { id: string }) => void; defaultProjectRoot?: string; profiles: unknown[] }) => createElement("div", null, "Quick run dialog", createElement("span", { "data-testid": "quick-root" }, `${defaultProjectRoot ?? "none"}:${profiles.length}`), createElement("button", { onClick: () => onRunCreated({ id: "created-run" }) }, "Created run"), createElement("button", { onClick: () => onOpenChange(false) }, "Close quick run")) }));

afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
  state.api.health = null;
  state.api.profiles = [];
  state.api.tasks = [];
  state.api.runs = [];
  state.api.snapshots = {};
  state.api.mobile = false;
  state.reconciliationIntents = [];
});

test("App retries a transient reconciliation failure while the socket stays connected", async () => {
  vi.useFakeTimers();
  const terminal = { id: "retry-terminal", status: RunStatus.COMPLETE, result: { finalMessage: "42" } };
  state.reconciliationIntents = [{ runId: terminal.id, reason: "reconnect" }];
  state.api.getRun.mockRejectedValueOnce(new Error("temporarily unavailable")).mockResolvedValue(terminal);
  state.api.getRunEvents.mockResolvedValue([]);
  const view = renderWithProviders(createElement(App), { initialEntries: ["/runs"] });
  await act(async () => {});
  assert.equal(state.api.getRun.mock.calls.length, 1);
  await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
  assert.equal(state.api.getRun.mock.calls.length, 2);
  assert.deepEqual(emptyActions.runSnapshotLoaded.mock.calls.at(-1), [terminal]);
  assert.equal(emptyActions.clearReconciliationIntent.mock.calls.length, 0);
  view.unmount();
});

test("App reconciles missed terminal status together with events after reconnect", async () => {
  const terminal = { id: "run-missed-terminal", status: RunStatus.COMPLETE, result: { finalMessage: "42" } };
  const events = [{ id: "missed-message", runId: terminal.id }];
  state.reconciliationIntents = [{ runId: terminal.id, afterSequence: 17n, reason: "reconnect" }];
  state.api.getRun.mockResolvedValue(terminal);
  state.api.getRunEvents.mockResolvedValue(events);
  renderWithProviders(createElement(App), { initialEntries: ["/runs"] });
  await waitFor(() => assert.deepEqual(emptyActions.runSnapshotLoaded.mock.calls.at(-1), [terminal]));
  const signal = state.api.getRun.mock.calls.at(-1)?.[1].signal;
  assert.ok(signal instanceof AbortSignal);
  assert.deepEqual(state.api.getRunEvents.mock.calls.at(-1), [terminal.id, { afterSequence: 17n, signal }]);
  assert.deepEqual(emptyActions.eventsGapFilled.mock.calls.at(-1), [terminal.id, events, state.reconciliationIntents[0]]);
});

test("App routes each primary page and maps the health section to observability", async () => {
  const user = userEvent.setup();
  renderWithProviders(createElement(App), { initialEntries: ["/"] });
  assert.ok(await screen.findByText("Dashboard page"));
  assert.equal(screen.getByTestId("agent-manager-nav-dashboard").getAttribute("aria-current"), "page");
  await user.click(screen.getByTestId("agent-manager-nav-health"));
  assert.ok(await screen.findByText("Health page"));
  assert.equal(screen.getByTestId("agent-manager-nav-health").getAttribute("aria-current"), "page");
});

test("App maps shell navigation sections, including efforts, to their lazy pages", async () => {
  const user = userEvent.setup();
  renderWithProviders(createElement(App), { initialEntries: ["/"] });
  for (const [section, page] of [["profiles", "Profiles page"], ["tasks", "Tasks page"], ["runs", "Runs page"], ["workflows", "Workflows page"], ["watches", "Watches page"], ["efforts", "Efforts page"], ["usage", "Usage page"], ["dashboard", "Dashboard page"]] as const) {
    await user.click(screen.getByTestId(`agent-manager-nav-${section}`));
    assert.ok(await screen.findByText(page));
    assert.equal(screen.getByTestId(`agent-manager-nav-${section}`).getAttribute("aria-current"), "page");
  }
});

test("phone bottom navigation holds at most five destinations", async () => {
  renderWithProviders(createElement(App), { initialEntries: ["/workflows"] });
  assert.ok(await screen.findByText("Workflows page"));
  const tabBar = screen.getByTestId("agent-manager-shell-tabs");
  const tabs = [...tabBar.querySelectorAll("[data-testid$='-tab']")].map((tab) => tab.getAttribute("data-testid"));
  assert.ok(tabs.length > 0 && tabs.length <= 5, `phone tabs: ${tabs.join(", ")}`);
  // Destinations off the tab bar stay reachable: the desktop list (and the phone header menu built from it) keeps all of them.
  for (const id of ["workflows", "watches", "efforts", "health", "profiles"]) {
    assert.ok(screen.getByTestId(`agent-manager-nav-${id}`));
    assert.equal(tabs.includes(`agent-manager-nav-${id}-tab`), false);
  }
});

test("App opens the status surface from the header without requiring route data", async () => {
  const user = userEvent.setup();
  renderWithProviders(createElement(App), { initialEntries: ["/runs"] });
  assert.ok(await screen.findByText("Runs page"));
  await user.click(screen.getByRole("button", { name: "Open status details" }));
  assert.ok(await screen.findByText("Status dialog"));
});

test("App controls settings and quick-run lifecycle callbacks and navigates to the created run", async () => {
  const user = userEvent.setup();
  renderWithProviders(createElement(App), { initialEntries: ["/"] });
  await user.click(screen.getByRole("button", { name: "Settings" }));
  assert.ok(await screen.findByText("Settings dialog"));
  await user.click(screen.getByRole("button", { name: "Purge complete" }));
  assert.ok(state.api.refetch.mock.calls.length >= 3);
  await user.click(screen.getByRole("button", { name: "Close settings" }));
  await user.click(screen.getByRole("button", { name: "Quick Run" }));
  assert.ok(await screen.findByText("Quick run dialog"));
  await user.click(screen.getByRole("button", { name: "Created run" }));
  assert.ok(await screen.findByText("Runs page"));
  assert.equal(screen.getByTestId("agent-manager-nav-runs").getAttribute("aria-current"), "page");
});

test("App folds WebSocket status, run, event, task, and workflow lifecycle messages into durable UI state", async () => {
  const workflowListener = vi.fn();
  window.addEventListener("agent-manager:workflow-lifecycle", workflowListener);
  state.api.getRun.mockResolvedValue({ id: "run-1" });
  renderWithProviders(createElement(App), { initialEntries: ["/runs"] });
  const options = state.websocket.mock.calls.at(-1)![0] as SocketOptions;
  options.onStatusChange("connected");
  options.onStatusChange("error");
  options.onMessage({ type: "run_status", payload: { id: "run-1", taskId: "task-1" } });
  options.onMessage({ type: "run_event", payload: { runId: "run-1" } });
  options.onMessage({ type: "task_status", payload: { id: "task-1" } });
  options.onMessage({ type: "workflow_lifecycle", payload: { workflow: "investigate" } });
  await Promise.resolve();
  assert.equal(emptyActions.connected.mock.calls.length, 1);
  assert.equal(emptyActions.disconnected.mock.calls.length, 1);
  assert.ok(emptyActions.runStatusReceived.mock.calls.length >= 1);
  assert.ok(emptyActions.runEventReceived.mock.calls.length >= 1);
  assert.ok(emptyActions.taskStatusReceived.mock.calls.length >= 1);
  assert.deepEqual(workflowListener.mock.calls[0]![0].detail, { workflow: "investigate" });
  window.removeEventListener("agent-manager:workflow-lifecycle", workflowListener);
});

test("App refreshes dashboard state, merges run snapshots, and handles dashboard WebSocket updates", async () => {
  const user = userEvent.setup();
  state.api.runs = [{ id: "run-1", title: "before" }];
  state.api.snapshots = { "run-1": { title: "after" } };
  state.api.getRun.mockResolvedValue({ id: "run-1" });
  renderWithProviders(createElement(App), { initialEntries: ["/"] });
  await screen.findByText("Dashboard page");
  assert.equal(screen.getByTestId("dashboard-runs").textContent, "1");
  await user.click(screen.getByRole("button", { name: "Dashboard refresh" }));
  assert.ok(state.api.refetch.mock.calls.length >= 3);
  const options = state.websocket.mock.calls.at(-1)![0] as SocketOptions;
  options.onMessage({ type: "run_status", payload: { id: "run-1" } });
  options.onMessage({ type: "run_status", payload: {} });
  options.onMessage({ type: "task_status", payload: { id: "task-1" } });
  options.onStatusChange("disconnected");
  options.onStatusChange("idle");
  await Promise.resolve();
  assert.ok(emptyActions.runSnapshotLoaded.mock.calls.length >= 1);
  assert.ok(emptyActions.disconnected.mock.calls.length >= 1);
  await user.click(screen.getByRole("button", { name: "Dashboard run" }));
  assert.ok(await screen.findByText("Runs page"));
});

test("App supplies quick-run route data and preserves shell navigation after creation", async () => {
  const user = userEvent.setup();
  state.api.mobile = true;
  state.api.profiles = [{ id: "profile-1" }];
  state.api.health = { metrics: { default_project_root: { kind: { case: "stringValue", value: "/workspace/project" } } } };
  renderWithProviders(createElement(App), { initialEntries: ["/tasks"] });
  assert.ok(await screen.findByText("Tasks page"));
  assert.equal(screen.getByTestId("agent-manager-nav-tasks").getAttribute("aria-current"), "page");
  await user.click(screen.getByRole("button", { name: "Quick Run" }));
  assert.equal((await screen.findByTestId("quick-root")).textContent, "/workspace/project:1");
  await user.click(screen.getByRole("button", { name: "Created run" }));
  assert.ok(await screen.findByText("Runs page"));
  await user.click(screen.getByTestId("agent-manager-nav-runs"));
  assert.ok(await screen.findByText("Runs page"));
});

test("App redirects unrecognized locations to the dashboard", async () => {
  renderWithProviders(createElement(App), { initialEntries: ["/not-a-route"] });
  assert.ok(await screen.findByText("Dashboard page"));
});
