import { setDesktopViewport } from "../test-utils/viewport";
import assert from "node:assert/strict";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement } from "react";
import { afterEach, test, vi } from "vitest";
import { WorkflowExecutionStatus } from "@vrooli/proto-types/agent-manager/v1/domain/workflow_pb";
import { WorkflowsPage } from "./WorkflowsPage.js";
import { renderWithProviders } from "../test-utils/index.js";
import { answerConfirmDialog, getErrorNotice } from "../test-utils/feedback.js";

const state = vi.hoisted(() => ({ useWorkflowExecutions: vi.fn() }));
vi.mock("../hooks/useApi.js", () => ({ useWorkflowExecutions: state.useWorkflowExecutions }));

const execution = {
  id: "workflow-12345678",
  workflowKey: "agent-manager/investigate",
  status: WorkflowExecutionStatus.WAITING,
  currentNodeId: "investigate",
  version: 4n,
  depth: 1,
  definitionDigest: "sha256:abc",
  parentExecutionId: "parent-12345678",
  parentAttemptId: "attempt-12345678",
  budgetUsage: { turns: 2, tokens: 100, costUsd: 1.25, nodeAttempts: 1, children: 0, retries: 0 },
};

function hook(overrides: Record<string, unknown> = {}) {
  return {
    data: [execution], loading: false, error: null, refetch: vi.fn(),
    getTrace: vi.fn(async () => ({ attempts: [{ id: "attempt-1", nodeId: "investigate", ordinal: 1, profileIdentity: "investigator", strategy: "run", status: "waiting", runId: "run-12345678", conversationId: "conversation-12345678", sourceAttemptId: "", childExecutionId: "", inputSnapshotSizeBytes: 32n, inputSnapshotDigest: "sha256:abcdef" }], journal: [{ id: "journal-1", sequence: 1n, kind: "wait", nodeId: "investigate", attemptId: "attempt-1", payloadSizeBytes: 24n }] })),
    control: vi.fn(async () => undefined), signal: vi.fn(async () => undefined), ...overrides,
  };
}

afterEach(() => {
  vi.resetAllMocks();
  window.history.replaceState({}, "", "/workflows");
});

test("WorkflowsPage selects the executionId requested by a deep link", async () => {
  const workflows = hook({ data: [{ ...execution, id: "newest-workflow" }, execution] });
  state.useWorkflowExecutions.mockReturnValue(workflows);
  window.history.replaceState({}, "", "/workflows?executionId=workflow-12345678");
  renderWithProviders(createElement(WorkflowsPage));

  await waitFor(() => assert.equal(workflows.getTrace.mock.calls[0]?.[0], "workflow-12345678"));
  fireEvent.click(screen.getByRole("button", { name: "All executions" }));
  assert.equal(screen.queryByText("Attempts and identity"), null);
  assert.equal(screen.getAllByRole("button", { name: /agent-manager\/investigate/ }).length, 2);
});

test("WorkflowsPage presents metadata-only trace evidence and controls the selected execution", async () => {
  setDesktopViewport();
  const user = userEvent.setup();
  const workflows = hook();
  state.useWorkflowExecutions.mockReturnValue(workflows);
  renderWithProviders(createElement(WorkflowsPage));

  await waitFor(() => assert.ok(screen.getByText("Attempts and identity")));
  assert.ok(screen.getByText(/Routine inspection is metadata-only/));
  assert.ok(screen.getByText("investigator"));
  assert.ok(screen.getByText(/wait · node investigate/));
  await user.click(screen.getByRole("button", { name: "Retry" }));
  await waitFor(() => assert.equal(workflows.control.mock.calls[0]?.[1], "retry"));
  await user.type(screen.getByLabelText("Signal name"), "continue");
  fireEvent.change(screen.getByLabelText("JSON payload"), { target: { value: '{"approved":true}' } });
  await user.click(screen.getByRole("button", { name: "Signal" }));
  await waitFor(() => assert.deepEqual(workflows.signal.mock.calls[0]?.slice(1), ["continue", { approved: true }]));
});

test("WorkflowsPage keeps empty, loading, and trace failures legible", async () => {
  state.useWorkflowExecutions.mockReturnValue({ ...hook(), data: [], loading: false });
  const empty = renderWithProviders(createElement(WorkflowsPage));
  assert.ok(screen.getByText(/No workflow executions yet/));
  empty.unmount();
  state.useWorkflowExecutions.mockReturnValue({ ...hook(), data: [], loading: true });
  const loading = renderWithProviders(createElement(WorkflowsPage));
  assert.ok(screen.getByText("Loading workflow history…"));
  assert.ok(screen.queryByText(/No workflow executions yet/) === null);
  loading.unmount();
  state.useWorkflowExecutions.mockReturnValue({ ...hook(), data: [], loading: false, error: "Request failed: 503" });
  renderWithProviders(createElement(WorkflowsPage));
  assert.match(getErrorNotice("workflow history", "Request failed: 503").textContent ?? "", /unreachable/);
  assert.ok(screen.queryByText(/No workflow executions yet/) === null, "an unreachable API is not an empty history");
});

test("WorkflowsPage selects independent executions, refreshes, and reports trace failures", async () => {
  setDesktopViewport();
  const second = { ...execution, id: "workflow-87654321", workflowKey: "agent-manager/repair", status: WorkflowExecutionStatus.SUCCEEDED, currentNodeId: "" };
  const workflows = hook({
    data: [execution, second],
    getTrace: vi.fn(async (id: string) => {
      if (id === second.id) throw new Error("trace service unavailable");
      return { attempts: [], journal: [] };
    }),
  });
  state.useWorkflowExecutions.mockReturnValue(workflows);
  renderWithProviders(createElement(WorkflowsPage));

  await waitFor(() => assert.ok(screen.getByText("No node attempts recorded.")));
  assert.ok(screen.getByText("No journal events recorded."));
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  assert.equal(workflows.refetch.mock.calls.length, 1);
  fireEvent.click(screen.getByRole("button", { name: /agent-manager\/repair/ }));
  await waitFor(() => getErrorNotice("Workflow", "trace service unavailable"));
  assert.ok(screen.getByText("succeeded"));
  assert.equal(screen.queryByText("No node attempts recorded."), null, "previous execution evidence is cleared");
  assert.ok(screen.getByText("Trace unavailable."));
  assert.equal(screen.queryByText("No journal events recorded."), null);
});

test("WorkflowsPage makes malformed signals and failed controls actionable", async () => {
  setDesktopViewport();
  const workflows = hook({ control: vi.fn(async () => { throw "control unavailable"; }) });
  state.useWorkflowExecutions.mockReturnValue(workflows);
  renderWithProviders(createElement(WorkflowsPage));
  await screen.findByText("Attempts and identity");

  fireEvent.change(screen.getByLabelText("Signal name"), { target: { value: "continue" } });
  fireEvent.change(screen.getByLabelText("JSON payload"), { target: { value: "not-json" } });
  fireEvent.click(screen.getByRole("button", { name: "Signal" }));
  await waitFor(() => getErrorNotice("Workflow", "Unexpected token"));
  assert.equal(workflows.signal.mock.calls.length, 0);

  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  await answerConfirmDialog(user, "Cancel workflow?", "Keep running");
  assert.equal(workflows.control.mock.calls.length, 0, "declining the confirmation keeps the workflow running");
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  await answerConfirmDialog(user, "Cancel workflow?", "Cancel workflow");
  await waitFor(() => getErrorNotice("Failed to cancel workflow"));
  assert.equal(workflows.control.mock.calls[0]?.[1], "cancel");
});

test("WorkflowsPage preserves safe defaults for incomplete workflow metadata and reports non-Error failures", async () => {
  setDesktopViewport();
  const incomplete = {
    ...execution,
    id: "",
    workflowKey: "unknown-workflow",
    status: 999 as WorkflowExecutionStatus,
    currentNodeId: "",
    definitionDigest: "digest",
    parentExecutionId: "",
    parentAttemptId: "",
    budgetUsage: undefined,
  };
  const workflows = hook({
    data: [incomplete],
    control: vi.fn(async () => { throw "transport down"; }),
    getTrace: vi.fn(async () => ({
      attempts: [{ id: "attempt", nodeId: "node", ordinal: 2, profileIdentity: "", strategy: "retry", status: "failed", runId: "", conversationId: "", sourceAttemptId: "", childExecutionId: "", inputSnapshotSizeBytes: 0n, inputSnapshotDigest: "sha256:" }],
      journal: [{ id: "journal", sequence: 2n, kind: "failed", nodeId: "", attemptId: "", payloadSizeBytes: 0n }],
    })),
  });
  state.useWorkflowExecutions.mockReturnValue(workflows);
  renderWithProviders(createElement(WorkflowsPage));

  await waitFor(() => assert.ok(screen.getByText("unknown")));
  assert.ok(screen.getAllByText("—").length >= 2);
  assert.ok(screen.getAllByText("0 / 0").length >= 2);
  assert.ok(screen.queryByRole("button", { name: "Signal" }) === null);
  fireEvent.click(screen.getByRole("button", { name: "Resume" }));
  await waitFor(() => getErrorNotice("Failed to resume workflow"));
});
