import assert from "node:assert/strict";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement } from "react";
import { createPortal } from "react-dom";
import { test, vi } from "vitest";
import { SettingsDialog } from "./index.js";
import { renderWithProviders } from "../../../test-utils/index.js";

const state = vi.hoisted(() => ({ previewPurge: vi.fn(), executePurge: vi.fn() }));

vi.mock("../../../hooks/useApi.js", () => ({
  useRolePolicyCatalog: () => ({ data: null, loading: false, error: null }),
  usePermissionPolicy: () => ({ data: null, loading: false, error: null }),
  useMaintenance: () => ({ previewPurge: state.previewPurge, executePurge: state.executePurge }),
  useInvestigationSettings: () => ({ data: null, loading: false, error: null, updateSettings: vi.fn(), resetSettings: vi.fn() }),
}));
vi.mock("../../../hooks/useOrchestrationSettings.js", () => ({ useOrchestrationSettings: () => ({ data: null, loading: false, error: null, updateSettings: vi.fn(), resetSettings: vi.fn() }) }));
vi.mock("./RolePolicyTab.js", () => ({ RolePolicyTab: () => "role policy" }));
vi.mock("./PermissionPolicyTab.js", () => ({ PermissionPolicyTab: () => "permission policy" }));
vi.mock("./StandingGrantsPanel.js", () => ({ StandingGrantsPanel: () => "time-limited run grants" }));
vi.mock("./ModelPricingTab.js", () => ({ ModelPricingTab: () => "pricing" }));
vi.mock("@vrooli/react-component-library/AppNotificationSettings/1", () => ({ AppNotificationSettings: () => "app notification settings" }));
vi.mock("./MaintenanceTab.js", () => ({ MaintenanceTab: ({ onPurgePreview }: { onPurgePreview: (targets: number[], label: string) => void }) => createElement("button", { onClick: () => onPurgePreview([1, 3], "Delete selected test data") }, "Preview purge") }));
vi.mock("../PurgeConfirmDialog.js", () => ({ PurgeConfirmDialog: ({ open, actionLabel, preview, onConfirm }: { open: boolean; actionLabel: string; preview?: { runs?: number }; onConfirm: () => void }) => open ? createPortal(createElement("div", { role: "dialog", "aria-modal": true }, actionLabel, createElement("span", null, `runs=${preview?.runs}`), createElement("button", { onClick: onConfirm }, "Confirm purge")), document.body) : null }));

test("SettingsDialog exposes every settings category with an accurate operator description and close control", async () => {
  const user = userEvent.setup();
  const onOpenChange = vi.fn();
  renderWithProviders(createElement(SettingsDialog, { open: true, onOpenChange, onPurgeComplete: vi.fn() }));
  assert.ok(screen.getByTestId("settings-dialog-tabs").hasAttribute("data-rcl-tabs"));
  assert.ok(screen.getByText("Inspect the active Git-managed role policy catalog and activation state"));
  for (const [tab, description] of [
    ["Permissions", "Review permission policy and manage time-limited service grants"],
    ["Model Pricing", "View and manage model pricing with overrides"],
    ["Investigation", "Configure investigation and apply-fix agent behavior"],
    ["Orchestration", "Configure run lifecycle, safety, health detection, and termination behavior"],
    ["Notifications", "Choose which alerts reach this phone or browser, and how urgent they must be"],
    ["Maintenance", "Purge data and manage service controls"],
  ]) {
    await user.click(screen.getByRole("tab", { name: tab }));
    assert.ok(screen.getByText(description));
    if (tab === "Permissions") assert.ok(screen.getByText(/time-limited run grants/i));
    if (tab === "Notifications") assert.ok(screen.getByText("app notification settings"));
  }
  await user.click(screen.getAllByRole("button", { name: "Close" })[1]!);
  assert.deepEqual(onOpenChange.mock.calls, [[false]]);
});

test("SettingsDialog requires purge preview before explicit execution and refreshes the owning page", async () => {
  const user = userEvent.setup();
  const onOpenChange = vi.fn(); const onPurgeComplete = vi.fn();
  state.previewPurge.mockResolvedValue({ profiles: 1, tasks: 2, runs: 3 }); state.executePurge.mockResolvedValue({ runs: 3 });
  renderWithProviders(createElement(SettingsDialog, { open: true, onOpenChange, onPurgeComplete }));
  await user.click(screen.getByRole("tab", { name: "Maintenance" }));
  await user.click(screen.getByRole("button", { name: "Preview purge" }));
  assert.ok(await screen.findByText("Delete selected test data")); assert.ok(screen.getByText("runs=3"));
  assert.deepEqual(state.previewPurge.mock.calls, [["^test-.*", [1, 3]]]);
  await user.click(screen.getByRole("button", { name: "Confirm purge" }));
  await vi.waitFor(() => assert.deepEqual(state.executePurge.mock.calls, [["^test-.*", [1, 3]]]));
  assert.deepEqual(onPurgeComplete.mock.calls, [[]]); assert.deepEqual(onOpenChange.mock.calls.at(-1), [false]);
});
