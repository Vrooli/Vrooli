// DOC: docs/reference/configuration.md#launcher-shortcuts
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { asMockedClient, nativeSelect, renderWithProviders as render, setDesktopViewport, setMobileViewport } from "../../test-utils";
import { strings } from "../../consts/strings";
import type { ShortcutEntry } from "../../consts/shortcuts";
import type { TerminalTarget } from "../../api/targets";
import { LimitKind, RouteKind } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import TerminalLauncher from "../TerminalLauncher";
import { resetHarnessCacheForTests } from "./useHarnesses";

vi.mock("../../api/capabilities", async () => {
  const actual = await vi.importActual<typeof import("../../api/capabilities")>("../../api/capabilities");
  return { ...actual, capabilitiesClient: { agentUpdate: vi.fn(), agentUsage: vi.fn(), listHarnesses: vi.fn(), runAgentUpdateAction: vi.fn() } };
});
vi.mock("../../api/shortcuts", () => ({ shortcutsClient: { getEffective: vi.fn(), getAgentPreferences: vi.fn(), updateAgentPreferences: vi.fn() } }));
vi.mock("../../api/modelSelection", () => ({ modelSelectionClient: { getRoleModelChoices: vi.fn() } }));
vi.mock("../../api/monetization", () => ({ getBusinessAccounts: vi.fn(), getBusinessAccountUsage: vi.fn() }));
vi.mock("../../api/usageMode", async (importOriginal) => ({ ...(await importOriginal<typeof import("../../api/usageMode")>()), getUsageMode: vi.fn(), startUsageMode: vi.fn(), endUsageMode: vi.fn() }));

import { capabilitiesClient as rawCapabilities } from "../../api/capabilities";
import { modelSelectionClient as rawModels } from "../../api/modelSelection";
import { shortcutsClient as rawShortcuts } from "../../api/shortcuts";
import { getUsageMode as rawGetUsageMode } from "../../api/usageMode";
import { getBusinessAccounts as rawGetAccounts, getBusinessAccountUsage as rawGetAccountUsage } from "../../api/monetization";

const capabilities = asMockedClient(rawCapabilities);
const models = asMockedClient(rawModels);
const shortcutsApi = asMockedClient(rawShortcuts);
const getUsageMode = vi.mocked(rawGetUsageMode);
const getAccounts = vi.mocked(rawGetAccounts);
const getAccountUsage = vi.mocked(rawGetAccountUsage);

const AGENTS: ShortcutEntry[] = [
  { agentId: "claude", label: "Claude Code", command: "claude" },
  { agentId: "codex", label: "Codex", command: "codex --yolo" },
  { agentId: "opencode", label: "OpenCode", command: "opencode" },
  { label: "htop", command: "htop" },
];
const fact = (id: string, label: string) => ({ key: `capability:${id}`, label, passed: true, detail: "", state: "ready" as const });
const target = (over: Partial<TerminalTarget> = {}): TerminalTarget => ({
  id: "local", kind: "local", label: "This machine", available: true, state: "dispatchable",
  readiness: [fact("claude", "Claude Code"), fact("codex", "Codex"), fact("opencode", "OpenCode")], ...over,
});
const harness = (agentId: string, over: Record<string, unknown> = {}) => ({ agentId, resource: agentId, displayName: agentId, icon: agentId, usageWindows: [], supportsContextLimit: false, supportsUsageMode: false, supportsModelSelection: true, supportsProviderSelection: false, ...over });
const choice = (model: string, over: Record<string, unknown> = {}) => {
  const source = String(over.source ?? "sub");
  const credits = source === "vrooli-credits";
  const defaultRouteKind = source === "ollama" ? RouteKind.LOCAL
    : credits ? RouteKind.VROOLI_CREDITS
      : source === "sub" ? RouteKind.HOSTED
        : over.metered === true ? RouteKind.OWN_KEY : RouteKind.HOSTED;
  const defaultLimit = credits
    ? { kind: LimitKind.SELECTABLE_CREDITS_CAP, maxValue: 10000, unit: "credits", provenance: "fixture LPBS cap", options: [1000, 5000, 10000], defaultValue: 5000 }
    : source === "ollama"
      ? { kind: LimitKind.NO_MONETARY_SPEND, maxValue: 0, unit: "", provenance: "fixture local", options: [], defaultValue: 0 }
      : { kind: LimitKind.NOT_REPORTED, maxValue: 0, unit: "", provenance: "fixture unknown", options: [], defaultValue: 0 };
  return { displayName: model, model, source, sourceLabel: "Subscription", provider: "p", launchModel: `m/${model}`, effort: "", isDefault: false, contextWindowTokens: 0n, contextLimitTokens: [], metered: false, routeKind: defaultRouteKind, applicableLimit: defaultLimit, ...over };
};
const policy = (over: Record<string, unknown> = {}) => ({ sourceConfigurationSupported: ["opencode", "codex"].includes(String(over.runner)), operatorCommand: "", commandLiteral: false, policyStatus: "ready", availability: "unknown", runner: "", role: "", modelFlag: "-m", provenance: "", observedAt: "", detail: "", policyDigest: "", catalogStale: false, choices: [], ...over });
const update = (agentId: string, over: Record<string, unknown> = {}) => ({ targetId: "local", agentId, resource: agentId, installed: "1.0.0", pinned: "0.9.0", latest: "1.0.0", status: "up-to-date", checkedAt: new Date().toISOString(), sourceKind: "", sourceId: "", probeVerified: true, note: "", state: "up_to_date", primaryAction: "", operatorCommand: "", reason: "", checks: [], installKind: "managed", installState: "managed", signInState: "unknown", updateState: "current", rollbackVersion: "", newerThanReviewed: false, ...over });
const usage = (agentId: string, windows: { windowMinutes: number; usedPercent: number }[]) => ({ targetId: "local", agentId, match: "likely", reason: "", source: "provider", observedAt: new Date().toISOString(), windows: windows.map((window) => ({ pool: "primary", resetsAt: new Date(Date.now() + 86_400_000).toISOString(), observedAt: new Date().toISOString(), ...window, windowMinutes: BigInt(window.windowMinutes) })) });
const prefs = (over: Record<string, unknown> = {}) => ({ profileId: "ws", profileInstance: "i", revision: 1n, orderedAgentIds: [], hiddenAgentIds: [], orderMode: "custom", lastLaunchedAt: {}, ...over });

const onLaunch = vi.fn();
const drawer = (extra: Record<string, unknown> = {}, panel: boolean | "options" = true) => {
  const view = render(<TerminalLauncher open onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS} availableTargets={[target()]} {...extra} />);
  if (panel) fireEvent.click(screen.getByTestId(panel === "options" ? "launcher-options" : "launcher-open-agent"));
  return view;
};
/** Without a `shortcuts` prop the drawer reads the profile and offers preferences. */
const profileDrawer = async (extra: Record<string, unknown> = {}) => {
  shortcutsApi.getEffective.mockResolvedValue({ profileId: "ws", shortcuts: AGENTS.map((entry) => ({ description: "", agentId: "", ...entry })) } as never);
  render(<TerminalLauncher open onClose={vi.fn()} onLaunch={onLaunch} availableTargets={[target()]} {...extra} />);
  fireEvent.click(screen.getByTestId("launcher-open-agent"));
  await waitFor(() => { expect(shortcutsApi.getAgentPreferences).toHaveBeenCalled(); });
  await act(async () => { await Promise.resolve(); });
};
const launchButton = () => screen.getByTestId("launcher-submit-selection");
const openManage = () => { fireEvent.click(screen.getByTestId("launcher-manage-agents")); };
const openDetail = (key: string) => { openManage(); fireEvent.click(screen.getByTestId(`launcher-manage-open-${key}`)); };
const chooseLimit = (value: string) => { fireEvent.change(nativeSelect("launcher-context-limit-select"), { target: { value } }); };
const selected = (name: string) => screen.getByTestId(`launcher-agent-${name}`).getAttribute("aria-checked");

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  resetHarnessCacheForTests();
  setMobileViewport();
  capabilities.agentUpdate.mockImplementation(((request: { agentId: string }) => Promise.resolve(update(request.agentId))) as never);
  capabilities.agentUsage.mockImplementation(((request: { agentId: string }) => Promise.resolve(usage(request.agentId, []))) as never);
  capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: ["claude", "codex", "opencode"].map((id) => harness(id)) } as never);
  models.getRoleModelChoices.mockResolvedValue(policy({ policyStatus: "unsupported", modelFlag: "" }) as never);
  shortcutsApi.getAgentPreferences.mockResolvedValue({ preferences: prefs() } as never);
  shortcutsApi.updateAgentPreferences.mockResolvedValue({ preferences: prefs({ revision: 2n }) } as never);
  getUsageMode.mockResolvedValue({ modes: [], agents: [], canControl: true });
  getAccounts.mockRejectedValue(new Error("offline"));
});

describe("type first", () => {
  it("leads with project, agent and model, keeping advanced configuration in Options", async () => {
    setDesktopViewport();
    drawer({}, false);
    const page = screen.getByTestId("terminal-launcher");
    expect(page.tagName).toBe("MAIN");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByTestId("launcher-mode-agent")).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByTestId("launcher-settings")).toBeNull();
    expect(screen.queryByTestId("remote-ai-consent")).toBeNull();
    const sequence = ["launcher-mode-agent", "launcher-open-project", "launcher-open-agent", "launcher-options", "launcher-submit-selection"].map(id => within(page).getByTestId(id));
    sequence.slice(1).forEach((element, i) => expect(sequence[i]?.compareDocumentPosition(element)).toBe(Node.DOCUMENT_POSITION_FOLLOWING));
    fireEvent.click(screen.getByTestId("launcher-options"));
    expect(await screen.findByTestId("remote-ai-consent")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-settings")).toBeInTheDocument();
  });

  it.each([false, true])("switches from Agent to Shell on %s viewport", async (desktop) => {
    if (desktop) setDesktopViewport();
    drawer({}, false);
    expect(screen.getByTestId("launcher-mode-agent")).toHaveAttribute("aria-selected", "true");
    fireEvent.click(screen.getByTestId("launcher-mode-shell"));
    expect(await screen.findByTestId("launcher-shell-panel")).toBeInTheDocument();
    expect(screen.queryByTestId("launcher-agent-grid")).toBeNull();
    expect(screen.getByTestId("launcher-submit-selection")).toBeInTheDocument();
  });

  it.each([false, true])("keeps tab semantics and keyboard focus stable after selection on %s viewport", async (desktop) => {
    if (desktop) setDesktopViewport();
    drawer({}, false);
    const group = screen.getByRole("tablist", { name: strings.terminalLauncher.sessionType });
    const agent = screen.getByRole("tab", { name: strings.terminalLauncher.typeAgent });
    const shell = screen.getByRole("tab", { name: strings.terminalLauncher.typeShell });
    expect(within(group).getAllByRole("tab")).toHaveLength(2);
    expect(agent).toHaveAttribute("aria-selected", "true");
    expect(shell).toHaveAttribute("aria-selected", "false");
    expect(agent).toHaveAttribute("tabindex", "0");
    expect(shell).toHaveAttribute("tabindex", "-1");

    agent.focus();
    fireEvent.keyDown(agent, { key: "ArrowRight" });
    expect(shell).toHaveFocus();
    expect(shell).toHaveAttribute("aria-selected", "true");
    expect(agent).toHaveAttribute("aria-selected", "false");
    expect(shell).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("tablist", { name: strings.terminalLauncher.sessionType })).toBe(group);
    expect(screen.getByRole("tab", { name: strings.terminalLauncher.typeShell })).toBe(shell);
    expect(await screen.findByTestId("launcher-shell-panel")).toBeInTheDocument();

    await userEvent.click(agent);
    expect(agent).toHaveFocus();
    expect(agent).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tablist", { name: strings.terminalLauncher.sessionType })).toBe(group);
  });

  it.each([false, true])("Home and End move focus and selection across available types on %s viewport", (desktop) => {
    if (desktop) setDesktopViewport();
    drawer({}, false);
    const agent = screen.getByRole("tab", { name: strings.terminalLauncher.typeAgent });
    const shell = screen.getByRole("tab", { name: strings.terminalLauncher.typeShell });

    agent.focus();
    fireEvent.keyDown(agent, { key: "End" });
    expect(shell).toHaveFocus();
    expect(shell).toHaveAttribute("aria-selected", "true");
    expect(agent).toHaveAttribute("aria-selected", "false");

    fireEvent.keyDown(shell, { key: "Home" });
    expect(agent).toHaveFocus();
    expect(agent).toHaveAttribute("aria-selected", "true");
    expect(shell).toHaveAttribute("aria-selected", "false");
  });

  it.each(["{Enter}", " "])("activates the shell tab with %s on phone and desktop", async (key) => {
    for (const desktop of [false, true]) {
      window.localStorage.removeItem("wc-launcher-type");
      if (desktop) setDesktopViewport(); else setMobileViewport();
      const view = drawer({}, false);
      expect(screen.getByTestId("terminal-launcher")).toBeVisible();
      const user = userEvent.setup();
      const shell = screen.getByRole("tab", { name: strings.terminalLauncher.typeShell });
      expect(shell).toHaveAttribute("aria-selected", "false");
      shell.focus();
      await user.keyboard(key);
      expect(shell).toHaveFocus();
      expect(shell).toHaveAttribute("aria-selected", "true");
      expect(await screen.findByTestId("launcher-shell-panel")).toBeInTheDocument();
      view.unmount();
    }
  });

  it("restores the last session type when Horizon reopens", async () => {
    const props = { onClose: vi.fn(), onLaunch, shortcuts: AGENTS, availableTargets: [target()] };
    const view = render(<TerminalLauncher open={false} {...props} />);
    view.rerender(<TerminalLauncher open {...props} />);
    expect(screen.getByTestId("launcher-mode-agent")).toHaveAttribute("aria-selected", "true");
    expect(await screen.findByTestId("launcher-submit-selection")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("launcher-mode-shell"));
    await screen.findByTestId("launcher-shell-panel");
    view.rerender(<TerminalLauncher open={false} {...props} />);
    view.rerender(<TerminalLauncher open {...props} />);
    expect(screen.getByTestId("launcher-mode-shell")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("launcher-shell-panel")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-submit-selection")).toBeInTheDocument();
  });

  it("offers Agent, Shell and Group, and Group only when a caller can create one", () => {
    const { rerender } = drawer();
    expect(screen.queryByTestId("launcher-mode-group")).toBeNull();
    rerender(<TerminalLauncher open onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS} availableTargets={[target()]} onCreateGroupFromRoles={vi.fn()} />);
    expect(screen.getByTestId("launcher-mode-group")).toBeInTheDocument();
  });

  it("renders no agent control for a shell", async () => {
    getUsageMode.mockResolvedValue({ modes: [], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "a", usualModel: "b" }], canControl: true });
    drawer({}, "options");
    await screen.findByTestId("launcher-settings");
    fireEvent.click(screen.getByTestId("launcher-mode-shell"));
    for (const id of ["launcher-settings", "launcher-agent-grid", "launcher-model-selection", "launcher-context-limit", "launcher-save-usage", "launcher-manage-agents"]) {
      expect(screen.queryByTestId(id)).toBeNull();
    }
    expect(screen.getByTestId("launcher-shortcut-htop")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-summary")).toHaveTextContent(strings.terminalLauncher.summaryNoAgent);
  });

  it("holds the destination for a group in the group's own flow, with its launch in the footer", async () => {
    drawer({ onCreateGroupFromRoles: vi.fn() });
    fireEvent.click(screen.getByTestId("launcher-mode-group"));
    const create = await screen.findByTestId("launcher-create-group");
    expect(create).toHaveTextContent(strings.launcher.startGroup);
    expect(screen.queryByTestId("launcher-submit-selection")).toBeNull();
  });

  it("closes the machine menu on Escape without closing the drawer", () => {
    const onClose = vi.fn();
    drawer({ onClose }, "options");
    fireEvent.click(screen.getByTestId("launcher-machine-picker"));
    const list = screen.getByTestId("launcher-machine-list");
    fireEvent.keyDown(list, { key: "Escape" });
    expect(screen.queryByTestId("launcher-machine-list")).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("opens settings in Options on a desktop, from the same data", async () => {
    setDesktopViewport();
    drawer({}, "options");
    await screen.findByTestId("launcher-settings");
    expect(screen.getByRole("dialog")).toContainElement(screen.getByTestId("launcher-settings"));
    expect(screen.queryByTestId("launcher-phone")).toBeNull();
  });

  it("keeps Compact idle sessions out of the launch flow, in the header's overflow menu", async () => {
    drawer({}, "options");
    await screen.findByTestId("launcher-settings");
    expect(screen.queryByText(strings.launcher.compactIdleOpen)).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-overflow"));
    expect(await screen.findByRole("menuitem", { name: strings.launcher.compactIdleOpen })).toBeInTheDocument();
  });
});

describe("a harness is always selected", () => {
  it("has no way to clear the selection, and starts on the first visible harness", () => {
    drawer();
    expect(selected("claude-code")).toBe("true");
    expect(launchButton()).toHaveTextContent("launcher.startSession");
    expect(screen.queryByTestId("launcher-clear-selection")).toBeNull();
  });

  it("starts on the last launched harness once preferences arrive", async () => {
    shortcutsApi.getAgentPreferences.mockResolvedValue({ preferences: prefs({ lastLaunchedAt: { codex: "2026-10-30T00:00:00Z" } }) } as never);
    await profileDrawer();
    await waitFor(() => { expect(selected("codex")).toBe("true"); });
  });

  it("falls back when the selected harness becomes hidden", async () => {
    shortcutsApi.updateAgentPreferences.mockResolvedValue({ preferences: prefs({ hiddenAgentIds: ["codex"], revision: 2n }) } as never);
    await profileDrawer();
    fireEvent.click(screen.getByTestId("launcher-agent-codex"));
    fireEvent.click(screen.getByTestId("launcher-open-agent"));
    expect(selected("codex")).toBe("true");
    openManage();
    fireEvent.click(await screen.findByTestId("launcher-agent-visibility-codex"));
    await waitFor(() => { expect(screen.queryByTestId("launcher-agent-codex")).toBeNull(); });
    expect(selected("claude-code")).toBe("true");
  });

  it("says so and blocks launch when no harness is visible", async () => {
    shortcutsApi.getAgentPreferences.mockResolvedValue({ preferences: prefs({ hiddenAgentIds: ["claude", "codex", "opencode"] }) } as never);
    await profileDrawer();
    await screen.findByTestId("launcher-no-agents");
    expect(launchButton()).toBeDisabled();
    expect(screen.queryByTestId("launcher-settings")).toBeNull();
  });

  it("moves selection with the arrow keys, skipping nothing it can select", () => {
    drawer();
    const claude = screen.getByTestId("launcher-agent-claude-code");
    claude.focus();
    fireEvent.keyDown(claude, { key: "ArrowRight" });
    expect(selected("codex")).toBe("true");
    expect(screen.getByTestId("launcher-agent-codex")).toHaveFocus();
    fireEvent.keyDown(screen.getByTestId("launcher-agent-codex"), { key: "End" });
    expect(selected("opencode")).toBe("true");
    fireEvent.keyDown(screen.getByTestId("launcher-agent-opencode"), { key: "ArrowRight" });
    expect(selected("claude-code")).toBe("true");
  });
});

describe("cards", () => {
  const counts = () => screen.getAllByTestId("launcher-card-usage").map((block) => block.children.length);

  it("reserve the same rows on every card from the largest declared count, before any reading", async () => {
    capabilities.agentUsage.mockImplementation((() => new Promise(() => undefined)) as never);
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { usageWindows: [{ id: "5h", windowMinutes: 300n }, { id: "w", windowMinutes: 10080n }] }), harness("codex", { usageWindows: [{ id: "w", windowMinutes: 10080n }] }), harness("opencode")] } as never);
    drawer();
    await waitFor(() => { expect(counts()).toEqual([2, 2, 2]); });
    // Placeholders follow each harness's own declaration, and only it.
    const blocks = screen.getAllByTestId("launcher-card-usage");
    expect(blocks.map((block) => block.querySelectorAll('[data-usage-row="placeholder"]').length)).toEqual([2, 1, 0]);
  });

  it("stay the same shape when loaded, and when a window disappears", async () => {
    capabilities.agentUsage.mockImplementation(((request: { agentId: string }) => Promise.resolve(usage(request.agentId, request.agentId === "claude" ? [{ windowMinutes: 10080, usedPercent: 87 }] : []))) as never);
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { usageWindows: [{ id: "5h", windowMinutes: 300n }, { id: "w", windowMinutes: 10080n }] }), harness("codex"), harness("opencode")] } as never);
    drawer();
    await screen.findByRole("progressbar");
    expect(counts()).toEqual([2, 2, 2]);
    expect(screen.getAllByRole("progressbar")).toHaveLength(1);
  });

  it("hold a stable height when descriptors are unavailable, and report nothing as usage", async () => {
    capabilities.listHarnesses.mockRejectedValue(new Error("unimplemented"));
    capabilities.agentUsage.mockImplementation((() => new Promise(() => undefined)) as never);
    drawer();
    await waitFor(() => { expect(capabilities.listHarnesses).toHaveBeenCalled(); });
    expect(counts()).toEqual([2, 2, 2]);
    expect(screen.queryByRole("progressbar")).toBeNull();
  });

  it("mark a harness with an action, never a failed check, and Manage counts them", async () => {
    const byAgent: Record<string, unknown> = {
      claude: update("claude", { state: "update_ready", primaryAction: "update" }),
      codex: update("codex", { state: "check_failed", primaryAction: "retry" }),
      opencode: update("opencode", { state: "needs_setup", operatorCommand: "sudo vrooli setup --include-optional" }),
    };
    capabilities.agentUpdate.mockImplementation(((request: { agentId: string }) => Promise.resolve(byAgent[request.agentId])) as never);
    drawer();
    expect(await screen.findByTestId("launcher-agent-flag-claude")).toBeInTheDocument();
    await screen.findByTestId("launcher-agent-flag-opencode");
    expect(screen.queryByTestId("launcher-agent-flag-codex")).toBeNull();
    expect(screen.getByTestId("launcher-manage-count")).toHaveTextContent("2");
  });

  it("show no count when an old server has no state, even if it says behind", async () => {
    capabilities.agentUpdate.mockImplementation(((request: { agentId: string }) => Promise.resolve(update(request.agentId, { state: "", status: "behind", latest: "9.0.0" }))) as never);
    drawer();
    await waitFor(() => { expect(capabilities.agentUpdate).toHaveBeenCalled(); });
    await act(async () => { await Promise.resolve(); });
    expect(screen.queryByTestId("launcher-manage-count")).toBeNull();
  });
});

describe("usage space", () => {
  it.each([false, true])("keeps the opening row budget when descriptors resolve (desktop=%s)", async (desktop) => {
    if (desktop) setDesktopViewport();
    let answer!: (value: never) => void;
    capabilities.listHarnesses.mockImplementation(() => new Promise((resolve) => { answer = resolve; }));
    capabilities.agentUsage.mockImplementation(((request: { agentId: string }) => Promise.resolve(usage(request.agentId, [{ windowMinutes: 10_080, usedPercent: 42 }]))) as never);
    drawer();
    const rows = () => within(screen.getByTestId("launcher-agent-grid")).getAllByTestId("launcher-card-usage").map((block) => block.querySelectorAll("[data-usage-row]").length);
    const before = rows();
    expect(before).toEqual([2, 2, 2]);
    await act(async () => { answer({ targetId: "local", harnesses: ["claude", "codex", "opencode"].map((id) => harness(id, { usageWindows: [10_080] })) } as never); await Promise.resolve(); });
    expect(rows()).toEqual(before);
  });
});

describe("settings", () => {
  const limited = choice("big", { isDefault: true, contextWindowTokens: 500_000n, contextWindowSource: "codex-models-cache/v1", contextLimitTokens: [300_000n, 150_000n] });
  const small = choice("small", { contextWindowTokens: 200_000n, contextLimitTokens: [150_000n] });
  const unknownWindow = choice("mystery");
  const supportsLimit = () => capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { supportsContextLimit: true }), harness("codex", { supportsContextLimit: true }), harness("opencode")] } as never);

  it("offers Compact at from the selected model, states the window, and applies it to that launch", async () => {
    supportsLimit();
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited, small] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-context-limit-select");
    chooseLimit("300000");
    expect(screen.getByTestId("launcher-context-window")).toHaveTextContent(strings.launcher.contextWindow);
    expect(screen.getByTestId("launcher-context-gauge")).toHaveAttribute("data-gauge-percent", "60");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-tokens", "500000");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-source", "codex-models-cache/v1");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-compaction-tokens", "300000");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-compaction-source", "Web Console launch selection");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveTextContent("codex-models-cache/v1");
    expect(screen.getByTestId("launcher-context-limit-record")).not.toHaveTextContent("Subscription");
    expect(screen.getByTestId("launcher-summary")).toHaveTextContent(strings.launcher.summaryCompacts);
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ command: "claude", agentLaunch: { agent_id: "claude", model: "big", provider: "sub", context_limit_tokens: 300_000 } }));
    // A smaller model never offers more than its window, and drops a limit it cannot honour.
    fireEvent.change(nativeSelect("launcher-model-choice"), { target: { value: JSON.stringify(["sub", "small"]) } });
    expect([...nativeSelect("launcher-context-limit-select").options].map((option) => option.value)).toEqual(["default", "150000"]);
    expect(nativeSelect("launcher-context-limit-select")).toHaveValue("default");
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ command: "claude", agentLaunch: expect.objectContaining({ model: "small", context_limit_tokens: undefined }) }));
  });

  it.each([["harness", "click"], ["harness", "Enter"], ["command", "click"], ["command", "Enter"]] as const)("does not carry the prior request's model, provider, or context after a %s change before choices settle (%s)", async (change, launchWith) => {
    supportsLimit();
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: ["claude", "codex", "opencode"].map((id) => harness(id, { supportsContextLimit: true, supportsProviderSelection: true })) } as never);
    const oldChoice = choice("legacy-model", { source: "legacy-provider", contextWindowTokens: 500_000n, contextLimitTokens: [150_000n], isDefault: true });
    let deferred!: (value: ReturnType<typeof policy>) => void;
    models.getRoleModelChoices.mockImplementation(((request: { agentId: string; launchCommand: string }) => request.agentId === "claude" && request.launchCommand === "claude"
      ? Promise.resolve(policy({ choices: [oldChoice] }))
      : new Promise((resolve) => { deferred = resolve; })) as never);
    const view = drawer({}, "options");
    await waitFor(() => { expect(launchButton()).not.toBeDisabled(); });
    fireEvent.change(nativeSelect("launcher-model-choice"), { target: { value: JSON.stringify(["legacy-provider", "legacy-model"]) } });
    await screen.findByTestId("launcher-context-limit-select");
    chooseLimit("150000");

    if (change === "harness") {
      fireEvent.click(screen.getByTestId("launcher-open-agent"));
      fireEvent.click(screen.getByTestId("launcher-agent-codex"));
      fireEvent.click(screen.getByTestId("launcher-options"));
    }
    else view.rerender(<TerminalLauncher open onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS.map((entry) => entry.agentId === "claude" ? { ...entry, command: "claude --fast" } : entry)} availableTargets={[target()]} />);
    await waitFor(() => { expect(deferred).toBeTypeOf("function"); });
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(launchButton()).toBeDisabled();
    expect(onLaunch).not.toHaveBeenCalled();
    await act(async () => { deferred(policy({ choices: [choice("new-default", { isDefault: true })] })); await Promise.resolve(); });
    await waitFor(() => { expect(launchButton()).not.toBeDisabled(); });
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });

    expect(onLaunch).toHaveBeenCalledTimes(1);
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ command: change === "harness" ? "codex --yolo" : "claude --fast", agentLaunch: expect.objectContaining({ model: "new-default", provider: "sub" }), businessAccountId: undefined });
    expect(JSON.stringify(onLaunch.mock.lastCall?.[0])).not.toContain("legacy-model");
  });

  it.each(["click", "Enter"] as const)("does not reuse the previous open session's model, provider, or context on immediate %s", async (launchWith) => {
    supportsLimit();
    const oldChoice = choice("previous-session-model", { source: "previous-session-provider", contextWindowTokens: 500_000n, contextLimitTokens: [150_000n], isDefault: true });
    let secondResponse!: (value: ReturnType<typeof policy>) => void;
    let requestCount = 0;
    models.getRoleModelChoices.mockImplementation((() => {
      requestCount += 1;
      return requestCount === 1
        ? Promise.resolve(policy({ choices: [oldChoice] }))
        : new Promise((resolve) => { secondResponse = resolve; });
    }) as never);
    const props = { onClose: vi.fn(), onLaunch, shortcuts: AGENTS, availableTargets: [target()] };
    const view = render(<TerminalLauncher open={false} {...props} />);
    view.rerender(<TerminalLauncher open {...props} />);
    fireEvent.click(screen.getByTestId("launcher-options"));
    await screen.findByTestId("launcher-model-choice");
    fireEvent.change(nativeSelect("launcher-model-choice"), { target: { value: JSON.stringify(["previous-session-provider", "previous-session-model"]) } });
    await screen.findByTestId("launcher-context-limit-select");
    chooseLimit("150000");

    view.rerender(<TerminalLauncher open={false} {...props} />);
    view.rerender(<TerminalLauncher open {...props} />);
    fireEvent.click(screen.getByTestId("launcher-options"));
    await waitFor(() => { expect(requestCount).toBe(2); });
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });

    expect(launchButton()).toBeDisabled();
    expect(onLaunch).not.toHaveBeenCalled();
    await act(async () => {
      await Promise.resolve();
      secondResponse(policy({ choices: [choice("current-session-model", { isDefault: true })] }));
      await Promise.resolve();
    });
    await waitFor(() => { expect(launchButton()).not.toBeDisabled(); });
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).toHaveBeenCalledTimes(1);
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ command: "claude", agentLaunch: expect.objectContaining({ model: "current-session-model", provider: "sub" }), businessAccountId: undefined });
    expect(JSON.stringify(onLaunch.mock.lastCall?.[0])).not.toContain("previous-session");
  });

  it("discloses a missing saved provider even if the same model is still listed", async () => {
    const key = "wc-launcher-model-choice:local:claude";
    const saved = JSON.stringify(["original", "shared"]);
    window.localStorage.setItem(key, saved);
    const replacement = choice("shared", { source: "other", sourceLabel: "Other provider", isDefault: true });
    const alternate = choice("alternate", { source: "other", sourceLabel: "Other provider" });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [replacement, alternate] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-choice");
    expect(screen.getByTestId("launcher-model-selection")).toHaveTextContent(strings.terminalLauncher.savedRouteUnavailable);
    expect(screen.getByTestId("launcher-summary")).toHaveTextContent("Other provider");
    expect(window.localStorage.getItem(key)).toBe(saved);
    fireEvent.change(nativeSelect("launcher-model-choice"), { target: { value: JSON.stringify(["other", "alternate"]) } });
    expect(screen.getByTestId("launcher-model-selection")).not.toHaveTextContent(strings.terminalLauncher.savedRouteUnavailable);
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({
      agentLaunch: expect.objectContaining({ model: "alternate", provider: "other" }),
    }));
  });

  it.each(["click", "Enter"] as const)("waits for policy before launching a stored model and provider with %s", async (launchWith) => {
    const saved = choice("saved-model", { source: "saved-provider", sourceLabel: "Saved provider", isDefault: false });
    window.localStorage.setItem("wc-launcher-model-choice:local:claude", JSON.stringify(["saved-provider", "saved-model"]));
    let resolvePolicy!: (value: ReturnType<typeof policy>) => void;
    models.getRoleModelChoices.mockReturnValue(new Promise((resolve) => { resolvePolicy = resolve; }) as never);
    drawer({}, "options");

    expect(launchButton()).toBeDisabled();
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).not.toHaveBeenCalled();

    await act(async () => {
      resolvePolicy(policy({ choices: [choice("default-model", { isDefault: true }), saved] }));
      await Promise.resolve();
    });
    await waitFor(() => { expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["saved-provider", "saved-model"])); });
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });

    expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({
      agentLaunch: { agent_id: "claude", model: "saved-model", provider: "saved-provider", context_limit_tokens: undefined },
    }));
  });

  it("recovers the model picker after a transient browser network change", async () => {
    models.getRoleModelChoices.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [choice("recovered", { isDefault: true })] }) as never);
    drawer({}, "options");
    expect(launchButton()).toBeDisabled();
    await waitFor(() => { expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["sub", "recovered"])); });
    expect(models.getRoleModelChoices).toHaveBeenCalledTimes(2);
    expect(onLaunch).not.toHaveBeenCalled();
  });

  it("bounds transient model lookup retries and then reports the fallback", async () => {
    models.getRoleModelChoices.mockRejectedValue(new TypeError("Failed to fetch"));
    drawer({}, "options");
    await waitFor(() => { expect(within(screen.getByTestId("launcher-settings")).getByRole("status")).toHaveTextContent(strings.terminalLauncher.modelChoicesUnknown); }, { timeout: 2000 });
    expect(models.getRoleModelChoices).toHaveBeenCalledTimes(3);
    expect(onLaunch).not.toHaveBeenCalled();
  });

  it.each(["click", "Enter"] as const)("announces harness-default fallback after policy failure before %s launch", async (launchWith) => {
    let rejectPolicy!: (reason?: unknown) => void;
    models.getRoleModelChoices.mockReturnValue(new Promise((_, reject) => { rejectPolicy = reject; }) as never);
    drawer({}, "options");

    expect(launchButton()).toBeDisabled();
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).not.toHaveBeenCalled();

    await act(async () => { rejectPolicy(new Error("policy unavailable")); await Promise.resolve(); });
    const fallbackNotice = await within(screen.getByTestId("launcher-settings")).findByRole("status");
    expect(fallbackNotice).toHaveTextContent(strings.terminalLauncher.modelChoicesUnknown);
    expect(launchButton()).not.toBeDisabled();
    if (launchWith === "click") fireEvent.click(launchButton());
    else fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({ command: "claude", agentLaunch: undefined }));
  });

  it("states an unknown window rather than guessing", async () => {
    supportsLimit();
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [{ ...unknownWindow, isDefault: true }] }) as never);
    drawer({}, "options");
    expect(await screen.findByTestId("launcher-context-window")).toHaveTextContent(strings.launcher.contextWindowUnknown);
    expect(screen.queryByTestId("launcher-context-gauge")).toBeNull();
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-tokens", "unknown");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-source", "unknown");
  });

  it("keeps a positive window unknown when an older proto copy omits its source", async () => {
    supportsLimit();
    const olderChoice = choice("legacy-window", { isDefault: true, contextWindowTokens: 500_000n, contextLimitTokens: [300_000n] });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [olderChoice] }) as never);
    drawer({}, "options");
    expect(await screen.findByTestId("launcher-context-window")).toHaveTextContent(strings.launcher.contextWindowUnknown);
    expect(screen.queryByTestId("launcher-context-gauge")).toBeNull();
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-tokens", "unknown");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-source", "unknown");
  });

  it("does not accept a retired unversioned window source", async () => {
    supportsLimit();
    const retiredChoice = choice("legacy-window", { isDefault: true, contextWindowTokens: 500_000n, contextWindowSource: "codex-models-cache", contextLimitTokens: [300_000n] });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [retiredChoice] }) as never);
    drawer({}, "options");
    expect(await screen.findByTestId("launcher-context-window")).toHaveTextContent(strings.launcher.contextWindowUnknown);
    expect(screen.queryByTestId("launcher-context-gauge")).toBeNull();
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-tokens", "unknown");
    expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-source", "unknown");
  });

  it("keeps verified window provenance separate from a stale model catalog", async () => {
    supportsLimit();
    const staleChoice = choice("sonnet", { isDefault: true, sourceLabel: "Stale billing label", contextWindowTokens: 1_000_000n, contextWindowSource: "claude-statusline/v1", contextLimitTokens: [300_000n] });
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, policyStatus: "stale", choices: [staleChoice] }) as never);
    capabilities.runAgentUpdateAction.mockResolvedValue({ success: false, message: "catalog remains stale" } as never);
    drawer({}, "options");
    await waitFor(() => expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ agentId: "claude", action: "refresh_catalog" }), expect.anything()));
    const record = await screen.findByTestId("launcher-context-limit-record");
    expect(record).toHaveAttribute("data-window-tokens", "1000000");
    expect(record).toHaveAttribute("data-window-source", "claude-statusline/v1");
    expect(record).not.toHaveTextContent("Stale billing label");
  });

  it("replaces the stale catalogue's context record after owner refresh", async () => {
    supportsLimit();
    const oldChoice = choice("sonnet", { isDefault: true, contextWindowTokens: 500_000n, contextWindowSource: "claude-statusline/v1", contextLimitTokens: [300_000n] });
    const refreshedChoice = choice("sonnet", { isDefault: true, contextWindowTokens: 700_000n, contextWindowSource: "claude-statusline/v1", contextLimitTokens: [300_000n] });
    models.getRoleModelChoices
      .mockResolvedValueOnce(policy({ catalogStale: true, policyStatus: "stale", choices: [oldChoice] }) as never)
      .mockResolvedValueOnce(policy({ catalogStale: false, policyStatus: "ready", choices: [refreshedChoice] }) as never);
    capabilities.runAgentUpdateAction.mockResolvedValue({ success: true, message: "catalog refreshed" } as never);
    drawer({}, "options");
    await waitFor(() => expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ agentId: "claude", action: "refresh_catalog" }), expect.anything()));
    await waitFor(() => {
      expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-tokens", "700000");
      expect(screen.getByTestId("launcher-context-limit-record")).toHaveAttribute("data-window-source", "claude-statusline/v1");
    });
    expect(models.getRoleModelChoices).toHaveBeenCalledTimes(2);
  });

  it("hides Compact at for a harness that does not support it", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-choice");
    await waitFor(() => { expect(capabilities.listHarnesses).toHaveBeenCalled(); });
    await act(async () => { await Promise.resolve(); });
    expect(screen.queryByTestId("launcher-context-limit")).toBeNull();
  });

  it("states that settings do not apply to a command of the operator's own, and sends none", async () => {
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { supportsContextLimit: true, supportsUsageMode: true }), harness("codex"), harness("opencode")] } as never);
    getUsageMode.mockResolvedValue({ modes: [{ id: "um", label: "", runner: "claude", startedAt: "", untilKind: "off", kind: "save" }], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "small", usualModel: "big", model: "small", modeId: "um", contextLimitTokens: 100_000 }], canControl: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ commandLiteral: true, choices: [limited, small] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-value");
    await waitFor(() => { expect(screen.getByTestId("launcher-save-usage-switch")).toHaveAttribute("aria-checked", "true"); });
    expect(screen.getByTestId("launcher-model-selection")).toHaveTextContent(strings.launcher.settingsDontApply);
    expect(screen.getByTestId("launcher-model-selection")).not.toHaveTextContent(strings.launcher.usageModeLowers);
    expect(screen.getByTestId("launcher-summary")).toHaveTextContent(strings.terminalLauncher.modelSetByCommand);
    expect(screen.getByTestId("launcher-summary")).not.toHaveTextContent(strings.launcher.summarySaving);
    expect(screen.queryByTestId("launcher-model-choice")).toBeNull();
    expect(screen.queryByTestId("launcher-context-limit")).toBeNull();
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ command: "claude", agentLaunch: undefined }));
  });

  it("removes the gauge at Default, where it says nothing, and shows it for a chosen limit", async () => {
    supportsLimit();
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-context-limit-select");
    expect(screen.queryByTestId("launcher-context-gauge")).toBeNull();
    chooseLimit("150000");
    expect(screen.getByTestId("launcher-context-gauge")).toHaveAttribute("data-gauge-percent", "30");
  });

  it("automatically refreshes a stale list, shows failures, and keeps explicit retry available", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, policyStatus: "stale", choices: [limited] }) as never);
    capabilities.runAgentUpdateAction.mockResolvedValueOnce({ success: false, message: "The installed runner reported no models." } as never);
    drawer({}, "options");
    await waitFor(() => { expect(capabilities.runAgentUpdateAction).toHaveBeenCalledTimes(1); });
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action: "refresh_catalog" }), expect.anything());
    expect(await screen.findByTestId("launcher-catalog-refresh-error")).toHaveTextContent("The installed runner reported no models.");
    const reads = models.getRoleModelChoices.mock.calls.length;
    capabilities.runAgentUpdateAction.mockResolvedValueOnce({ success: true, message: "Refreshed." } as never);
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited] }) as never);
    fireEvent.click(await screen.findByTestId("launcher-catalog-refresh"));
    await waitFor(() => { expect(capabilities.runAgentUpdateAction).toHaveBeenCalledTimes(2); });
    await waitFor(() => { expect(models.getRoleModelChoices.mock.calls.length).toBeGreaterThan(reads); });
    await waitFor(() => { expect(screen.queryByTestId("launcher-catalog-stale")).toBeNull(); });
  });

  it("offers the operator's command where a list cannot refresh itself", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, operatorCommand: "$EDITOR resources/opencode/model-policy.json", provenance: "hand", choices: [limited] }) as never);
    drawer({}, "options");
    expect(await screen.findByTestId("launcher-catalog-fix")).toBeInTheDocument();
    expect(screen.queryByTestId("launcher-catalog-refresh")).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-catalog-fix"));
    expect(await screen.findByTestId("launcher-operator-command")).toHaveTextContent("$EDITOR resources/opencode/model-policy.json");
  });

  it("launches from Enter on the drawer itself, not from a focused control", async () => {
    drawer({}, "options");
    const root = await screen.findByTestId("terminal-launcher");
    fireEvent.keyDown(root, { key: "Enter" });
    expect(onLaunch).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(screen.getByTestId("launcher-options"), { key: "Enter" });
    expect(onLaunch).toHaveBeenCalledTimes(1);
  });

  it("states an active mode's own limit, and that an explicit one beats it", async () => {
    supportsLimit();
    getUsageMode.mockResolvedValue({ modes: [{ id: "um", label: "", runner: "claude", startedAt: "", untilKind: "off", kind: "save" }], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "big", usualModel: "big", model: "big", modeId: "um", contextLimitTokens: 150_000 }], canControl: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited] }) as never);
    drawer({}, "options");
    await waitFor(() => { expect(screen.getByTestId("launcher-context-hint")).toHaveTextContent(strings.launcher.contextLimitFromMode); });
    chooseLimit("300000");
    expect(screen.getByTestId("launcher-context-hint")).toHaveTextContent(strings.launcher.contextLimitBeatsMode);
  });

  it("discloses the selected provider when it is the only eligible source", async () => {
    const sources = [choice("a", { source: "one", sourceLabel: "One", isDefault: true }), choice("b", { source: "two", sourceLabel: "Two" })];
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: sources }) as never);
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { supportsProviderSelection: true }), harness("codex"), harness("opencode", { supportsProviderSelection: true })] } as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-source");
    fireEvent.click(screen.getByTestId("launcher-open-agent"));
    fireEvent.click(screen.getByTestId("launcher-agent-codex"));
    fireEvent.click(screen.getByTestId("launcher-options"));
    await screen.findByTestId("launcher-model-choice");
    expect(screen.getByTestId("launcher-model-browse")).toBeVisible();
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [sources[0]] }) as never);
    fireEvent.click(screen.getByTestId("launcher-open-agent"));
    fireEvent.click(screen.getByTestId("launcher-agent-opencode"));
    fireEvent.click(screen.getByTestId("launcher-options"));
    await screen.findByTestId("launcher-model-choice");
    expect(screen.getByTestId("launcher-model-source")).toHaveTextContent("One");
    expect(screen.queryByTestId("launcher-business-account")).toBeNull();
    expect(getAccounts).not.toHaveBeenCalled();
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ command: "opencode", businessAccountId: undefined });
  });

  it.each([
    ["local", choice("local-model", { source: "ollama", sourceLabel: "Local Ollama", isDefault: true }), strings.terminalLauncher.routeKindLocal, strings.terminalLauncher.routeLimitNoSpend, "launch"],
    ["own key", choice("key-model", { source: "openrouter", sourceLabel: "OpenRouter", routeKind: RouteKind.OWN_KEY, metered: true, isDefault: true }), strings.terminalLauncher.routeKindOwnKey, strings.terminalLauncher.routeLimitNotReported, "launch"],
    ["hosted", choice("hosted-model", { source: "sub", sourceLabel: "Provider subscription", routeKind: RouteKind.HOSTED, isDefault: true }), strings.terminalLauncher.routeKindHosted, strings.terminalLauncher.routeLimitQuotaUnknown, "launch"],
    ["unknown", choice("opaque-model", { source: "opaque", sourceLabel: "Unclassified provider", routeKind: RouteKind.UNSPECIFIED, metered: false, isDefault: true }), strings.terminalLauncher.routeKindUnknown, strings.terminalLauncher.routeLimitNotReported, "blocked"],
  ] as const)("discloses the %s route and applicable limit before launch", async (_name, routeChoice, routeLabel, limitLabel, outcome) => {
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [routeChoice] }) as never);
    drawer({}, "options");
    expect(await screen.findByTestId("launcher-route-kind")).toHaveTextContent(routeLabel);
    expect(screen.getByTestId("launcher-applicable-limit")).toHaveTextContent(limitLabel);
    if (outcome === "blocked") {
      expect(launchButton()).toBeDisabled();
      expect(screen.getByTestId("launcher-disabled-reason")).toHaveTextContent(strings.terminalLauncher.routeLimitMissingBlocksMetered);
      expect(getAccountUsage).not.toHaveBeenCalled();
      fireEvent.click(launchButton());
      expect(onLaunch).not.toHaveBeenCalled();
    } else {
      expect(launchButton()).toBeEnabled();
      fireEvent.click(launchButton());
      expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ model: routeChoice.model, provider: routeChoice.source }) }));
    }
  });

  it("shows API price, allowance, and evidence as separate model facts", async () => {
    const economics = {
      inputPricePerMillionUsd: 0.018,
      outputPricePerMillionUsd: 0.45,
      priceSource: "OpenRouter model catalog",
      priceSourceUrl: "https://openrouter.ai/deepseek/deepseek-v4.1-flash",
      subscriptionAllowanceFactor: 0,
      subscriptionAllowanceUnit: "",
      subscriptionAllowanceBasis: "",
      subscriptionAllowanceSource: "",
      subscriptionAllowanceSourceUrl: "",
      qualityStatus: "untested",
      qualitySummary: "No retained Vrooli comparison evidence yet.",
      qualitySource: "Vrooli evaluation evidence",
      qualityObservedAt: "2026-12-14",
      qualitySampleCount: 0,
      priceObservedAt: "2026-12-14",
      cacheReadPricePerMillionUsd: 0,
      cacheWritePricePerMillionUsd: 0,
    };
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [choice("flash-1214", { source: "openrouter", sourceLabel: "OpenRouter", routeKind: RouteKind.OWN_KEY, metered: true, isDefault: true, economics })] }) as never);
    drawer({}, "options");
    const disclosure = await screen.findByTestId("launcher-model-economics");
    expect(disclosure).toHaveAttribute("data-model-input-price", "0.018");
    expect(disclosure).toHaveAttribute("data-model-output-price", "0.45");
    expect(disclosure).toHaveAttribute("data-model-quality-status", "untested");
    expect(disclosure).toHaveTextContent(strings.terminalLauncher.modelPrice);
    expect(disclosure).toHaveTextContent(strings.terminalLauncher.modelQuality);
    expect(within(disclosure).getByRole("link")).toHaveAttribute("href", economics.priceSourceUrl);
  });

  it("opens a grouped model comparison drawer with search and provider filters", async () => {
    const flash = choice("deepseek-v4.1-flash-1214", {
      source: "openrouter", sourceLabel: "OpenRouter", displayName: "DeepSeek V4.1 Flash 1214", isDefault: true,
      routeKind: RouteKind.OWN_KEY, metered: true,
      economics: { inputPricePerMillionUsd: 0.018, outputPricePerMillionUsd: 0.45, qualityStatus: "untested", subscriptionAllowanceFactor: 0 },
    });
    const astra = choice("gpt-6.3-astra", {
      source: "codex-subscription", sourceLabel: "Codex subscription", displayName: "GPT-6.3 Astra", routeKind: RouteKind.HOSTED,
      economics: { inputPricePerMillionUsd: 0, outputPricePerMillionUsd: 0, subscriptionAllowanceFactor: 3, subscriptionAllowanceUnit: "included usage", qualityStatus: "inferred" },
    });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [flash, astra] }) as never);
    drawer({}, "options");

    const advanced = await screen.findByTestId("launcher-model-advanced");
    expect(advanced).not.toHaveAttribute("open");
    fireEvent.click(within(advanced).getByText(strings.terminalLauncher.modelPickerAdvanced));
    expect(screen.getByTestId("launcher-model-choice")).toBeVisible();
    expect(screen.getByTestId("launcher-model-source")).toBeVisible();

    fireEvent.click(await screen.findByTestId("launcher-model-browse"));
    const picker = await screen.findByTestId("launcher-model-picker");
    expect(picker).toHaveTextContent("DeepSeek V4.1 Flash 1214");
    expect(picker).toHaveTextContent("GPT-6.3 Astra");
    expect(picker).toHaveTextContent("$0.018");
    expect(picker).toHaveTextContent(strings.terminalLauncher.modelAllowance);

    fireEvent.click(within(picker).getByTestId("model-sources"));
    fireEvent.click(within(picker).getByText("OpenRouter"));
    expect(picker).toHaveTextContent("DeepSeek V4.1 Flash 1214");
    expect(picker).not.toHaveTextContent("GPT-6.3 Astra");
    fireEvent.click(within(picker).getByTestId("model-sources"));
    fireEvent.click(within(picker).getByText("launcher.allSources"));

    fireEvent.change(within(picker).getByTestId("launcher-model-picker-search"), { target: { value: "astra" } });
    expect(picker).toHaveTextContent("GPT-6.3 Astra");
    expect(picker).not.toHaveTextContent("DeepSeek V4.1 Flash 1214");

    fireEvent.click(within(picker).getByText("GPT-6.3 Astra"));
    await waitFor(() => { expect(screen.queryByTestId("launcher-model-picker")).toBeNull(); });
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["codex-subscription", "gpt-6.3-astra"]));
  });


  it("confirms a source and model together and opens the real account handoff", async () => {
    const onOpenAccount = vi.fn();
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [
      choice("shared", { source: "plan", sourceLabel: "Included", isDefault: true }),
      choice("shared", { source: "local", sourceLabel: "On device", displayName: "Local shared" }),
    ] }) as never);
    drawer({onOpenAccount}, false);
    fireEvent.click(await screen.findByTestId("launcher-open-sources"));
    const picker = within(await screen.findByTestId("launcher-model-picker"));
    fireEvent.click(picker.getByText("On device"));
    expect(screen.getByTestId("launcher-open-sources")).toHaveTextContent("Included");
    fireEvent.click(picker.getByTestId("model-option-local-shared"));
    expect(screen.getByTestId("launcher-open-sources")).toHaveTextContent("On device");
    fireEvent.click(screen.getByTestId("launcher-open-model"));
    fireEvent.click(screen.getByTestId("model-sources"));
    fireEvent.click(screen.getByTestId("model-account"));
    expect(onOpenAccount).toHaveBeenCalledOnce();
  });

  it.each(["model", "options"])("returns from account to the %s picker with the source and search intact", async (entry) => {
    const props = { onOpenAccount: vi.fn(), onClose: vi.fn(), onLaunch, shortcuts: AGENTS, availableTargets: [target()] };
    window.localStorage.setItem("wc-launcher-folder:local", "/work/gallery");
    const local = choice("atlas", { source: "ollama", sourceLabel: "On device", displayName: "Local Atlas", reasoningEfforts: ["high", "low"] });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [choice("atlas", { isDefault: true }), local] }) as never);
    const view = drawer({ ...props, settingsOpen: false }, entry === "options" ? "options" : false);
    await screen.findByTestId("launcher-open-sources");
    fireEvent.click(screen.getByTestId(entry === "options" ? "launcher-model-browse" : "launcher-open-model"));
    fireEvent.click(screen.getByTestId("model-sources"));
    fireEvent.click(within(screen.getByTestId("launcher-model-picker")).getByText("On device"));
    fireEvent.change(screen.getByTestId("launcher-model-picker-search"), { target: { value: "atlas" } });
    fireEvent.click(screen.getByText("launcher.plans"));
    expect(props.onOpenAccount).toHaveBeenCalledOnce();
    view.rerender(<TerminalLauncher open {...props} settingsOpen />);
    expect(screen.queryByTestId("launcher-model-picker")).toBeNull();
    const reads = models.getRoleModelChoices.mock.calls.length;
    view.rerender(<TerminalLauncher open {...props} settingsOpen={false} />);
    expect(await screen.findByTestId("launcher-model-picker-search")).toHaveValue("atlas");
    expect(models.getRoleModelChoices.mock.calls.length).toBeGreaterThan(reads);
    expect(screen.getByTestId("model-sources")).toHaveTextContent("On device");
    expect(screen.getByTestId("launcher-open-sources")).toHaveTextContent("Subscription");
    expect(onLaunch).not.toHaveBeenCalled();
    // A tap chooses the model and closes the picker on the same gesture.
    fireEvent.click(screen.getByTestId("model-option-ollama-atlas"));
    if (entry === "options") expect(screen.getByTestId("launcher-settings")).toBeVisible();
    expect(screen.getByTestId("launcher-open-sources")).toHaveTextContent("On device");
    expect(onLaunch).not.toHaveBeenCalled();
    // Tuning belongs to the chosen model's own row; confirming it commits.
    fireEvent.click(screen.getByTestId(entry === "options" ? "launcher-model-browse" : "launcher-open-model"));
    fireEvent.change(await screen.findByTestId("model-effort"), { target: { value: "high" } });
    fireEvent.click(screen.getByTestId("model-option-ollama-atlas"));
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({ workingDir: "/work/gallery", target: expect.objectContaining({id: "local"}),
      agentLaunch: expect.objectContaining({ model: "atlas", provider: "ollama", reasoning_effort: "high" }) }));
  });

  it("requires a new selection when account return replaces a local model with a metered namesake", async () => {
    const props = { onOpenAccount: vi.fn(), onClose: vi.fn(), onLaunch, shortcuts: AGENTS, availableTargets: [target()] };
    const local = choice("atlas", { source: "ollama", sourceLabel: "On device", isDefault: true });
    const paid = choice("atlas", { source: "router", sourceLabel: "Own key", displayName: "Paid Atlas", metered: true, isDefault: true,
      applicableLimit: { kind: LimitKind.OWNER_ENFORCED_VALUE, maxValue: 100, unit: "credits" } });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [local] }) as never);
    const view = drawer({ ...props, settingsOpen: false }, false);
    await screen.findByTestId("launcher-open-sources");
    fireEvent.click(screen.getByTestId("launcher-open-model"));
    fireEvent.click(screen.getByText("launcher.plans"));
    view.rerender(<TerminalLauncher open {...props} settingsOpen />);
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [paid] }) as never);
    view.rerender(<TerminalLauncher open {...props} settingsOpen={false} />);
    await screen.findByText("launcher.modelLost");
    expect(launchButton()).toBeDisabled();
    fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("model-option-router-atlas"));
    expect(onLaunch).not.toHaveBeenCalled();
    expect(launchButton()).toBeEnabled();
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ model: "atlas", provider: "router" }) }));
  });

  it("uses a slider for longer compaction lists and steps only through offered values", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [choice("long", {
      isDefault:true, contextLimitTokens:[400000n,300000n,200000n,150000n,100000n],
    })] }) as never);
    drawer({}, false);
    await screen.findByTestId("launcher-open-sources");
    fireEvent.click(screen.getByTestId("launcher-open-model"));
    const slider = await screen.findByTestId("model-context");
    fireEvent.change(slider, {target:{value:"4"}});
    expect(slider).toHaveAttribute("aria-valuetext", "300K");
  });

  it("restores Codex tuning on remount and sends only confirmed settings", async () => {
    supportsLimit();
    const selected = choice("terra", { source: "sub", isDefault: true, reasoningEfforts: ["low", "high"], contextWindowTokens: 500000n, contextLimitTokens: [300000n,150000n] });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [selected] }) as never);
    const view = drawer();
    fireEvent.click(await screen.findByTestId("launcher-agent-codex"));
    fireEvent.click(await screen.findByTestId("launcher-open-model"));
    fireEvent.change(await screen.findByTestId("model-effort"), {target:{value:"high"}});
    fireEvent.click(within(screen.getByTestId("model-context")).getAllByRole("button")[2]!);
    fireEvent.click(screen.getByTestId("model-option-sub-terra"));
    view.unmount();
    drawer({}, false);
    await waitFor(() => expect(launchButton()).toBeEnabled());
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({agentLaunch: expect.objectContaining({
      agent_id:"codex", model:"terra", provider:"sub", reasoning_effort:"high", context_limit_tokens:300000,
    })}));
  });

  it("makes model comparison primary and remembers the last choice per harness", async () => {
    const choices = [choice("a", { source: "one", sourceLabel: "One", isDefault: true }), choice("b", { source: "two", sourceLabel: "Two" })];
    models.getRoleModelChoices.mockResolvedValue(policy({ choices }) as never);
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { supportsProviderSelection: true })] } as never);
    const { rerender } = drawer({}, "options");

    await screen.findByTestId("launcher-model-browse");
    expect(screen.getByTestId("launcher-model-advanced")).not.toHaveAttribute("open");

    fireEvent.change(nativeSelect("launcher-model-source"), { target: { value: "two" } });
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["two", "b"]));

    rerender(<TerminalLauncher open={false} onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS} availableTargets={[target()]} />);
    rerender(<TerminalLauncher open onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS} availableTargets={[target()]} />);
    fireEvent.click(screen.getByTestId("launcher-options"));
    await screen.findByTestId("launcher-model-choice");
    expect(nativeSelect("launcher-model-source")).toHaveValue("two");
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["two", "b"]));
  });

  it("warns on a stale list, keeps every choice selectable, and links to the detail", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, observedAt: new Date(Date.now() - 50 * 86_400_000).toISOString(), provenance: "pinned catalog", detail: "Refresh this list.", choices: [choice("free", { isDefault: true }), choice("paid", { metered: true })] }) as never);
    drawer({}, "options");
    const notice = await screen.findByTestId("launcher-catalog-stale");
    expect(notice).toHaveTextContent(strings.terminalLauncher.modelListAge);
    expect(notice).not.toHaveTextContent(strings.terminalLauncher.modelListMeteredOff);
    const native = nativeSelect("launcher-model-choice");
    const option = (name: string) => [...native.options].find((item) => item.textContent === name);
    expect(option(strings.terminalLauncher.modelIsDefault)?.disabled).toBe(false);
    expect(option("paid")?.disabled).toBe(false);
    fireEvent.click(screen.getByTestId("launcher-open-agent"));
    openDetail("claude");
    expect(await screen.findByTestId("launcher-model-list-detail")).toHaveTextContent("Refresh this list.");
  });

  it("keeps a stale metered default selectable and launches it directly", async () => {
    const paused = choice("paid-default", { source: "router", sourceLabel: "Router", isDefault: true, metered: true });
    const flat = choice("flat", { source: "flat", sourceLabel: "Flat", launchModel: "flat/flat" });
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, policyStatus: "stale", choices: [paused, flat] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-choice");
    expect(launchButton()).not.toBeDisabled();
    expect(screen.getByTestId("launcher-open-model")).toHaveTextContent("paid-default");
    expect(screen.queryByTestId("launcher-model-fallback")).toBeNull();
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["router", "paid-default"]));
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ model: "paid-default", provider: "router" }) }));
  });

  it("offers a sole stale metered model without a blocking review", async () => {
    const paused = choice("paid", { isDefault: true, metered: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, policyStatus: "stale", choices: [paused] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-selection");
    expect(launchButton()).not.toBeDisabled();
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ model: "paid", provider: "sub" }) }));
  });

  it("keeps a saved metered choice visible and launches it directly", async () => {
    const paid = choice("paid", { source: "router", sourceLabel: "Router", metered: true });
    const flat = choice("flat", { source: "flat", sourceLabel: "Flat" });
    window.localStorage.setItem("wc-launcher-model-choice:local:claude", JSON.stringify(["router", "paid"]));
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, policyStatus: "stale", choices: [paid, flat] }) as never);
    drawer({}, "options");
    await waitFor(() => { expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["router", "paid"])); });
    expect(launchButton()).not.toBeDisabled();
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ model: "paid", provider: "router" }) }));
  });

  it.each([false, true])("keeps a stale saved metered choice visible and launches it directly (desktop=%s)", async (desktop) => {
    if (desktop) setDesktopViewport();
    const paid = choice("paid", { source: "router", sourceLabel: "router", metered: true });
    window.localStorage.setItem("wc-launcher-model-choice:local:claude", JSON.stringify(["router", "paid"]));
    models.getRoleModelChoices.mockResolvedValue(policy({ sourceConfigurationSupported: true, catalogStale: true, choices: [limited, paid] }) as never);
    drawer({}, "options");
    await waitFor(() => { expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["router", "paid"])); });
    expect(screen.getByTestId("launcher-open-model")).toHaveTextContent("paid");
    expect(launchButton()).not.toBeDisabled();
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ model: "paid", provider: "router" }) }));
    fireEvent.click(screen.getByTestId("launcher-mode-shell"));
    expect(launchButton()).not.toBeDisabled();
    fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: undefined }));
  });

  it.each([true, false])("uses the full-power model's own context data (catalogued=%s)", async (catalogued) => {
    supportsLimit();
    const usual = choice("usual", { contextWindowTokens: 500_000n, contextWindowSource: "claude-statusline/v1", contextLimitTokens: [300_000n, 150_000n] });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [{ ...small, isDefault: true }, ...(catalogued ? [choice("usual", { source: "metered", sourceLabel: "Bounded provider", routeKind: RouteKind.OWN_KEY, applicableLimit: { kind: LimitKind.OWNER_ENFORCED_VALUE, maxValue: 1000, unit: "credits", provenance: "fixture owner cap", options: [], defaultValue: 1000 }, metered: true, contextWindowTokens: 100_000n, contextLimitTokens: [100_000n] }), usual] : [])] }) as never);
    getUsageMode.mockResolvedValue({ modes: [{ id: "um", label: "", runner: "claude", startedAt: "", untilKind: "off", kind: "save" }], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "small", usualModel: "usual", model: "small", modeId: "um", contextLimitTokens: 100_000, fullPowerArgs: "--model usual" }], canControl: true });
    drawer({}, "options");
    fireEvent.click(await screen.findByTestId("launcher-full-power-claude"));
    expect(screen.getByTestId("launcher-model-value")).toHaveTextContent("usual");
    expect(screen.getByTestId("launcher-open-model")).toHaveTextContent("usual");
    expect(screen.getByTestId("launcher-context-hint")).not.toHaveTextContent(strings.launcher.contextLimitFromMode);
    if (catalogued) {
      expect([...nativeSelect("launcher-context-limit-select").options].map((option) => option.value)).toEqual(["default", "300000", "150000"]);
      chooseLimit("300000");
      expect(screen.getByTestId("launcher-context-gauge")).toHaveAttribute("data-gauge-percent", "60");
    } else {
      expect(screen.getByTestId("launcher-context-window")).toHaveTextContent(strings.launcher.contextWindowUnknown);
      expect(screen.queryByTestId("launcher-context-limit-select")).toBeNull();
    }
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ agentLaunch: { model: "usual", provider: catalogued ? "sub" : undefined, context_limit_tokens: catalogued ? 300_000 : undefined } });
  });

  it("lets the browser own the model picker", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited, small] }) as never);
    drawer({}, "options");
    const picker = await screen.findByRole("combobox", { name: strings.terminalLauncher.modelChoice });
    expect(picker).toBe(nativeSelect("launcher-model-choice"));
    expect(within(picker).getAllByRole("option")).toHaveLength(2);
  });

  it("lists each model once with the default marked, and names the default explicitly at launch", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited, small] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-model-choice");
    const native = nativeSelect("launcher-model-choice");
    expect([...native.options].map((option) => option.textContent)).toEqual([strings.terminalLauncher.modelIsDefault, "small"]);
    fireEvent.change(native, { target: { value: JSON.stringify(["sub", "small"]) } });
    fireEvent.change(native, { target: { value: JSON.stringify(["sub", "big"]) } });
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ command: "claude", agentLaunch: expect.objectContaining({ model: "big", provider: "sub" }) }));
  });

  it("keeps Save's local model, provider, summary and explicit switch to subscription together", async () => {
    supportsLimit();
    getUsageMode.mockResolvedValue({ modes: [{ id: "um", label: "", runner: "claude", startedAt: "", untilKind: "off", kind: "save" }],
      agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "small", usualModel: "big", model: "small", modeId: "um" }], canControl: true });
    const local = choice("small", { source: "ollama", displayName: "Local Small" });
    const paid = choice("small", { source: "openrouter", displayName: "Paid Small", metered: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited, paid, local] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-mode-note-claude");
    expect(nativeSelect("launcher-model-source")).toHaveValue("ollama");
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["ollama", "small"]));
    expect(screen.getByTestId("launcher-open-model")).toHaveTextContent("Local Small");
    fireEvent.change(nativeSelect("launcher-model-source"), { target: { value: "sub" } });
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["sub", "big"]));
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ agentLaunch: { provider: "sub", model: "big" } });
  });

  it("names the lowered model under Save usage, and choosing the usual one overrides the mode", async () => {
    supportsLimit();
    getUsageMode.mockResolvedValue({ modes: [{ id: "um", label: "", runner: "claude", startedAt: "", untilKind: "off", kind: "save" }], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "small", usualModel: "big", model: "small", modeId: "um", contextLimitTokens: 100_000 }], canControl: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [limited, small] }) as never);
    drawer({}, "options");
    await screen.findByTestId("launcher-mode-note-claude");
    expect(nativeSelect("launcher-model-choice")).toHaveValue(JSON.stringify(["sub", "small"]));
    expect(screen.getByTestId("launcher-open-model")).toHaveTextContent("small");
    expect(screen.getByTestId("launcher-context-hint")).toHaveTextContent(strings.launcher.contextLimitFromMode);
    fireEvent.change(nativeSelect("launcher-model-choice"), { target: { value: JSON.stringify(["sub", "big"]) } });
    expect(screen.getByTestId("launcher-context-hint")).toHaveTextContent(strings.launcher.contextLimitDefault);
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ command: "claude", agentLaunch: expect.objectContaining({ model: "big" }) }));
  });

  it("says the default stays when Save usage's lower model already is the default", async () => {
    const sonnet = choice("sonnet", { displayName: "Sonnet 5.5", isDefault: true });
    const opus = choice("opus", { displayName: "Opus 5.5" });
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { supportsUsageMode: true }), harness("codex"), harness("opencode")] } as never);
    getUsageMode.mockResolvedValue({ modes: [], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "sonnet", usualModel: "opus" }], canControl: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [sonnet, opus] }) as never);
    drawer({}, "options");
    const row = await screen.findByTestId("launcher-save-usage");
    await waitFor(() => { expect(row).toHaveTextContent(strings.launcher.usageModeOffHintDefaultStays); });
    expect(row).not.toHaveTextContent(strings.launcher.usageModeOffHint + " ");
  });

  it("states what it lowers when the default would change", async () => {
    const terra = choice("terra", { displayName: "Terra", isDefault: true });
    const luna = choice("luna", { displayName: "Luna" });
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { supportsUsageMode: true }), harness("codex"), harness("opencode")] } as never);
    getUsageMode.mockResolvedValue({ modes: [], agents: [{ agentId: "claude", label: "Claude Code", runner: "claude", lowerModel: "luna", usualModel: "terra" }], canControl: true });
    models.getRoleModelChoices.mockResolvedValue(policy({ choices: [terra, luna] }) as never);
    drawer({}, "options");
    const row = await screen.findByTestId("launcher-save-usage");
    await waitFor(() => { expect(row.textContent).toContain(strings.launcher.usageModeOffHint); });
    expect(row).not.toHaveTextContent(strings.launcher.usageModeOffHintDefaultStays);
  });

  it("states honestly when the model list is unknown, and still launches the default", async () => {
    models.getRoleModelChoices.mockRejectedValue(new Error("offline"));
    drawer({}, "options");
    await waitFor(() => { expect(screen.getByTestId("launcher-model-selection")).toHaveTextContent(strings.terminalLauncher.modelChoicesUnknown); });
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({ command: "claude" }));
  });
});

describe("credit route eligibility", () => {
  const paid = choice("coding", { source: "vrooli-credits", sourceLabel: "Vrooli credits", launchModel: "vrooli/coding", metered: true });
  const account = { id: "acct-selected", display_name: "Selected account", role: "owner", created_at: "" };
  const openCodeDrawer = () => drawer({ availableTargets: [target({ readiness: [fact("opencode", "OpenCode")] })] }, "options");
  const selectAccount = async () => {
    if (!screen.queryByTestId("launcher-business-account")) {
      await screen.findByTestId("launcher-model-source");
      fireEvent.change(nativeSelect("launcher-model-source"), { target: { value: "vrooli-credits" } });
    }
    await screen.findByTestId("launcher-business-account");
    fireEvent.change(nativeSelect("launcher-business-account"), { target: { value: account.id } });
    await screen.findByTestId("launcher-business-account-usage");
    expect(getAccountUsage).toHaveBeenCalledWith(account.id);
  };
  beforeEach(() => {
    getAccounts.mockResolvedValue({ accounts: [{ ...account, id: "acct-default", display_name: "Default account" }, account] });
    getAccountUsage.mockImplementation((id) => Promise.resolve({ business_account_id: id, billing_period: "", tier: "", limits: {}, usage: {}, reserved: { ai_credits: 0 }, remaining: { ai_credits: 100 }, display_credits: {} }));
    models.getRoleModelChoices.mockResolvedValue(policy({ runner: "opencode", choices: [choice("native", { isDefault: true }), paid] }) as never);
  });

  it("rechecks the billing account on return and never substitutes the remaining account", async () => {
    const props = { onOpenAccount: vi.fn(), onClose: vi.fn(), onLaunch, shortcuts: AGENTS,
      availableTargets: [target({ readiness: [fact("opencode", "OpenCode")] })] };
    const view = drawer({ ...props, settingsOpen: false }, "options");
    await selectAccount();
    expect(launchButton()).toBeEnabled();
    fireEvent.click(screen.getByTestId("launcher-model-browse"));
    fireEvent.click(screen.getByText("launcher.plans"));
    view.rerender(<TerminalLauncher open {...props} settingsOpen />);
    getAccounts.mockResolvedValue({ accounts: [{ ...account, id: "replacement" }] });
    view.rerender(<TerminalLauncher open {...props} settingsOpen={false} />);
    await waitFor(() => expect(getAccounts.mock.calls.length).toBeGreaterThan(1));
    await within(screen.getByTestId("launcher-model-picker")).findByText("coding");
    fireEvent.click(screen.getByTestId("model-option-vrooli-credits-coding"));
    await waitFor(() => expect(nativeSelect("launcher-business-account")).toHaveValue(""));
    expect(launchButton()).toBeDisabled();
    fireEvent.keyDown(screen.getByTestId("terminal-launcher"), { key: "Enter" });
    expect(onLaunch).not.toHaveBeenCalled();
    expect(getAccountUsage).not.toHaveBeenCalledWith("replacement");
  });

  it("shows the credit route and upgrade destination, and blocks launch when no account is eligible", async () => {
    getAccounts.mockResolvedValue({ accounts: [] });
    openCodeDrawer();
    await screen.findByTestId("launcher-model-source");
    fireEvent.change(nativeSelect("launcher-model-source"), { target: { value: "vrooli-credits" } });
    expect(await screen.findByTestId("launcher-business-account-empty")).toHaveTextContent(strings.terminalLauncher.billingEmpty);
    expect(screen.getByTestId("launcher-model-source")).toHaveTextContent("Vrooli credits");
    expect(screen.getByTestId("launcher-business-account-upgrade")).toHaveAttribute("href", expect.stringMatching(/\/pricing$/));
    expect(launchButton()).toBeDisabled();
    expect(screen.getByTestId("launcher-disabled-reason")).toHaveTextContent(strings.terminalLauncher.launchBillingBlocked);
    fireEvent.click(launchButton());
    expect(onLaunch).not.toHaveBeenCalled();
    expect(getAccountUsage).not.toHaveBeenCalled();
  });

  it.each([["claude", "claude --model own"], ["opencode", "opencode -m ollama/foo"]])("keeps generic literal %s commands outside credit billing", async (agentId, command) => {
    window.localStorage.setItem(`wc-launcher-model-choice:local:${agentId}`, JSON.stringify(["vrooli-credits", "coding"]));
    models.getRoleModelChoices.mockResolvedValue(policy({ runner: agentId, commandLiteral: true, choices: [choice("native", { isDefault: true }), paid] }) as never);
    drawer({ shortcuts: [{ agentId, label: agentId, command }], availableTargets: [target({ readiness: [fact(agentId, agentId)] })] }, "options");
    await screen.findByTestId("launcher-model-value");
    expect(screen.queryByTestId("launcher-model-choice")).toBeNull();
    expect(screen.queryByTestId("launcher-business-account")).toBeNull();
    expect(getAccounts).not.toHaveBeenCalled();
    expect(getAccountUsage).not.toHaveBeenCalled();
    expect(launchButton()).toBeEnabled();
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ command, agentLaunch: undefined, businessAccountId: undefined });
  });

  it("retains the chosen account for the nonliteral local OpenCode proxy with a pinned model", async () => {
    openCodeDrawer();
    await selectAccount();
    expect(screen.getByTestId("launcher-route-kind")).toHaveTextContent(strings.terminalLauncher.routeKindCredits);
    expect(screen.getByTestId("launcher-applicable-limit")).toHaveTextContent(strings.terminalLauncher.routeLimitCreditsCap);
    expect(models.getRoleModelChoices).toHaveBeenCalledWith({ agentId: "opencode", targetId: "local", launchCommand: "opencode", businessAccountId: account.id }, { signal: expect.any(AbortSignal) });
    expect(screen.getByTestId("launcher-model-browse")).toBeVisible();
    expect(screen.getByTestId("launcher-model-cost")).toHaveTextContent(strings.terminalLauncher.routeLimitCreditsCap);
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ command: "opencode", agentLaunch: { agent_id: "opencode", model: "coding", provider: "vrooli-credits", max_credits: 5000 }, businessAccountId: account.id });
  });

  it("keeps structured paid-model launches and their selected account", async () => {
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("opencode", { supportsProviderSelection: true })] } as never);
    models.getRoleModelChoices.mockResolvedValue(policy({ runner: "opencode", choices: [choice("native", { isDefault: true }), paid] }) as never);
    openCodeDrawer();
    await screen.findByTestId("launcher-model-source");
    fireEvent.change(nativeSelect("launcher-model-source"), { target: { value: "vrooli-credits" } });
    await selectAccount();
    expect(screen.getByTestId("launcher-model-cost")).toHaveTextContent(strings.terminalLauncher.routeLimitCreditsCap);
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ command: "opencode", businessAccountId: account.id, agentLaunch: { agent_id: "opencode", model: "coding", provider: "vrooli-credits" } });
  });

  it.each(["harness", "command"])("ignores the old account response after an Agent %s change", async (change) => {
    const literalCommand = "opencode -m ollama/foo";
    window.localStorage.setItem("wc-launcher-model-choice:local:opencode", JSON.stringify(["vrooli-credits", "coding"]));
    models.getRoleModelChoices.mockImplementation(((request: { agentId: string; launchCommand: string }) => Promise.resolve(policy({ runner: request.agentId, commandLiteral: request.launchCommand === literalCommand, choices: [request.agentId === "opencode" ? { ...paid, isDefault: true } : choice("native", { isDefault: true })] }))) as never);
    let answer!: (value: Awaited<ReturnType<typeof rawGetAccounts>>) => void;
    getAccounts.mockReturnValue(new Promise((resolve) => { answer = resolve; }));
    const view = change === "harness" ? drawer() : openCodeDrawer();
    if (change === "harness") {
      fireEvent.click(screen.getByTestId("launcher-agent-opencode"));
      fireEvent.click(screen.getByTestId("launcher-options"));
    }
    await screen.findByTestId("launcher-business-account-loading");
    if (change === "harness") {
      fireEvent.click(screen.getByTestId("launcher-open-agent"));
      fireEvent.click(screen.getByTestId("launcher-agent-claude-code"));
      fireEvent.click(screen.getByTestId("launcher-options"));
      await screen.findByTestId("launcher-model-choice");
    } else {
      view.rerender(<TerminalLauncher open onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS.map((entry) => entry.agentId === "opencode" ? { ...entry, command: literalCommand } : entry)} availableTargets={[target({ readiness: [fact("opencode", "OpenCode")] })]} />);
      await screen.findByTestId("launcher-model-value");
    }
    await act(async () => { answer({ accounts: [account] }); await Promise.resolve(); });
    expect(getAccounts).toHaveBeenCalledTimes(1);
    expect(getAccountUsage).not.toHaveBeenCalled();
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject(change === "harness"
      ? { command: "claude", agentLaunch: expect.objectContaining({ model: "native", provider: "sub" }), businessAccountId: undefined }
      : { command: literalCommand, agentLaunch: undefined, businessAccountId: undefined });
  });

  it("does not start a credit usage lookup when accounts resolve after choosing Shell", async () => {
    let answer!: (value: Awaited<ReturnType<typeof rawGetAccounts>>) => void;
    getAccounts.mockReturnValue(new Promise((resolve) => { answer = resolve; }));
    openCodeDrawer();
    await screen.findByTestId("launcher-model-source");
    fireEvent.change(nativeSelect("launcher-model-source"), { target: { value: "vrooli-credits" } });
    await screen.findByTestId("launcher-business-account-loading");
    fireEvent.click(screen.getByTestId("launcher-mode-shell"));
    await act(async () => { answer({ accounts: [account] }); await Promise.resolve(); });
    expect(getAccountUsage).not.toHaveBeenCalled();
    fireEvent.click(launchButton());
    expect(onLaunch.mock.lastCall?.[0]).toMatchObject({ agentLaunch: undefined, businessAccountId: undefined });
  });
});

describe("Manage", () => {
  const withState = (agentId: string, over: Record<string, unknown>) => {
    capabilities.agentUpdate.mockImplementation(((request: { agentId: string }) => Promise.resolve(update(request.agentId, request.agentId === agentId ? over : {}))) as never);
  };
  const loaded = async () => { await waitFor(() => { expect(capabilities.agentUpdate).toHaveBeenCalled(); }); await act(async () => { await Promise.resolve(); }); };

  it.each([
    ["missing", { state: "missing", primaryAction: "install" }, "launcher-agent-install-claude", "install", strings.launcher.statusMissing],
    ["shadowed", { state: "shadowed", primaryAction: "use_managed_copy" }, "launcher-action-primary-claude", "use_managed_copy", strings.launcher.statusAttention],
    ["unlinked", { state: "unlinked", primaryAction: "link_managed_copy" }, "launcher-action-primary-claude", "link_managed_copy", strings.launcher.statusAttention],
    ["update ready", { state: "update_ready", primaryAction: "update", latest: "2.0.0" }, "launcher-action-primary-claude", "update", strings.launcher.statusUpdateReady],
  ])("offers one primary action for %s and runs it through the control plane", async (_name, state, button, action, pill) => {
    withState("claude", state);
    capabilities.runAgentUpdateAction.mockResolvedValue({ success: true, message: "Done it.", update: update("claude") } as never);
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-agent-status-claude")).toHaveTextContent(pill);
    fireEvent.click(screen.getByTestId(button));
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action }), expect.anything());
    expect(await screen.findByTestId("launcher-action-done")).toHaveTextContent("Done it.");
  });

  it("shows a found copy without offering an action that can rename it", async () => {
    withState("claude", { state: "found", installState: "found", signInState: "unknown", updateState: "blocked(found_copy)", reason: "Found at ~/tools/claude; left unchanged." });
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-agent-status-claude")).toHaveTextContent(strings.launcher.statusFound);
    expect(screen.getByTestId("launcher-agent-detail-claude")).toHaveTextContent("Found at ~/tools/claude; left unchanged.");
    expect(screen.getByTestId("launcher-agent-three-facts")).toHaveAttribute("data-install-state", "found");
    expect(screen.getByTestId("launcher-agent-three-facts")).toHaveAttribute("data-sign-in-state", "unknown");
    expect(screen.getByTestId("launcher-agent-three-facts")).toHaveAttribute("data-update-state", "blocked(found_copy)");
    expect(screen.queryByTestId("launcher-action-primary-claude")).toBeNull();
  });

  it("shows Grok's signed-out state as a clear sign-in need", async () => {
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: ["claude", "codex", "opencode", "grok"].map((id) => harness(id)) } as never);
    withState("grok", { signInState: "signed_out" });
    drawer({
      shortcuts: [...AGENTS, { agentId: "grok", label: "Grok", command: "grok" }],
      availableTargets: [target({ readiness: [fact("claude", "Claude Code"), fact("codex", "Codex"), fact("opencode", "OpenCode"), fact("grok", "Grok")] })],
    });
    await loaded();
    openDetail("grok");
    expect(screen.getByTestId("launcher-agent-three-facts")).toHaveAttribute("data-sign-in-state", "signed_out");
    expect(screen.getByTestId("launcher-agent-three-facts")).toHaveTextContent(strings.launcher.factSignIn);
  });

  it("shows the operator's command with copy for a state only they can fix, and runs nothing", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    withState("claude", { state: "needs_setup", operatorCommand: "sudo vrooli setup --include-optional", reason: "Root owns this copy." });
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-operator-command")).toHaveTextContent("sudo vrooli setup --include-optional");
    expect(screen.queryByTestId("launcher-action-primary-claude")).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-operator-command-copy"));
    await waitFor(() => { expect(writeText).toHaveBeenCalledWith("sudo vrooli setup --include-optional"); });
    await waitFor(() => { expect(screen.getByTestId("launcher-operator-command-copy")).toHaveTextContent(strings.launcher.commandCopied); });
  });

  it("has no action when up to date", async () => {
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-agent-status-claude")).toHaveTextContent(strings.launcher.statusUpToDate);
    expect(screen.queryByTestId("launcher-action-claude")).toBeNull();
  });

  it("offers a retry for a failed check that looks again and announces nothing", async () => {
    withState("claude", { state: "check_failed", primaryAction: "retry", reason: "Could not reach the channel." });
    capabilities.runAgentUpdateAction.mockResolvedValue({ success: true, message: "", update: update("claude") } as never);
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-action-claude")).toHaveTextContent("Could not reach the channel.");
    fireEvent.click(screen.getByTestId("launcher-action-primary-claude"));
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action: "retry" }), expect.anything());
    await waitFor(() => { expect(screen.getByTestId("launcher-agent-status-claude")).toHaveTextContent(strings.launcher.statusUpToDate); });
    expect(screen.queryByTestId("launcher-action-done")).toBeNull();
  });

  it("offers a command beside a retry when a failed check names what is down", async () => {
    withState("claude", { state: "check_failed", primaryAction: "retry", operatorCommand: "vrooli scenario start scenario-dependency-analyzer" });
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-operator-command")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-action-primary-claude")).toBeInTheDocument();
  });

  it("offers no action when the server names none, as for a system package or a running action", async () => {
    withState("claude", { state: "shadowed", primaryAction: "", reason: "A system package runs first." });
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByTestId("launcher-action-claude")).toHaveTextContent("A system package runs first.");
    expect(screen.queryByTestId("launcher-action-primary-claude")).toBeNull();
  });

  it("disables a running action, then reports a failure with the server's words and a retry", async () => {
    withState("claude", { state: "update_ready", primaryAction: "update" });
    let finish!: (value: unknown) => void;
    capabilities.runAgentUpdateAction.mockImplementationOnce((() => new Promise((resolve) => { finish = resolve; })) as never);
    drawer();
    await loaded();
    openDetail("claude");
    const button = screen.getByTestId("launcher-action-primary-claude");
    fireEvent.click(button);
    expect(button).toBeDisabled();
    expect(button).toHaveTextContent(strings.launcher.actionUpdateRunning);
    fireEvent.click(button);
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledOnce();
    await act(async () => { finish({ success: false, message: "npm is unreachable" }); await Promise.resolve(); });
    expect(await screen.findByTestId("launcher-action-error")).toHaveTextContent("npm is unreachable");
    expect(button).toBeEnabled();
    expect(button).toHaveTextContent(strings.launcher.installRetry);
  });

  it("says plainly when the server cannot run actions yet", async () => {
    withState("claude", { state: "update_ready", primaryAction: "update" });
    const { Code, ConnectError } = await import("@connectrpc/connect");
    capabilities.runAgentUpdateAction.mockRejectedValue(new ConnectError("no", Code.Unimplemented));
    drawer();
    await loaded();
    openDetail("claude");
    fireEvent.click(screen.getByTestId("launcher-action-primary-claude"));
    expect(await screen.findByTestId("launcher-action-error")).toHaveTextContent(strings.launcher.actionUnsupported);
  });

  it("shows version facts, the reviewed-for name, checks, rollback and the newer-than-reviewed note", async () => {
    withState("claude", { installed: "2.0.0", pinned: "1.0.0", rollbackVersion: "1.9.0", newerThanReviewed: true, checks: [{ id: "a", passed: true, message: "Owned by you" }, { id: "b", passed: false, message: "Older copy behind it" }] });
    capabilities.runAgentUpdateAction.mockResolvedValue({ success: true, message: "", update: update("claude") } as never);
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.getByText(strings.launcher.versionReviewedFor)).toBeInTheDocument();
    expect(screen.getByTestId("launcher-newer-than-reviewed")).toBeInTheDocument();
    const checks = screen.getByTestId("launcher-update-checks");
    expect(within(checks).getByRole("img", { name: strings.launcher.checkPass })).toBeInTheDocument();
    expect(within(checks).getByRole("img", { name: strings.launcher.checkProblem })).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("launcher-rollback-claude"));
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action: "rollback" }), expect.anything());
  });

  it("offers no rollback or note when the server names none", async () => {
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.queryByTestId("launcher-rollback-claude")).toBeNull();
    expect(screen.queryByTestId("launcher-newer-than-reviewed")).toBeNull();
  });

  it("refreshes every harness check without applying an update", async () => {
    withState("codex", { state: "check_failed", status: "unknown", primaryAction: "retry" });
    capabilities.runAgentUpdateAction.mockImplementation(((request: { agentId: string }) => Promise.resolve({ success: true, message: "", update: update(request.agentId) })) as never);
    drawer();
    await loaded();
    openManage();
    expect(screen.getByTestId("launcher-agent-status-codex")).toHaveTextContent(strings.launcher.statusCheckFailed);
    capabilities.runAgentUpdateAction.mockClear();
    fireEvent.click(screen.getByTestId("launcher-update-refresh"));
    await waitFor(() => { expect(screen.getByTestId("launcher-agent-status-codex")).toHaveTextContent(strings.launcher.statusUpToDate); });
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledTimes(3);
    expect(capabilities.runAgentUpdateAction.mock.calls.map(([request]) => request.agentId).sort()).toEqual(["claude", "codex", "opencode"]);
    for (const [request] of capabilities.runAgentUpdateAction.mock.calls) expect(request).toMatchObject({ targetId: "local", agentId: request.agentId, action: "retry" });
  });

  it("runs doctor and only uninstalls the exact previewed cleanup plan", async () => {
    capabilities.runAgentUpdateAction.mockImplementation(((request: { action: string }) => Promise.resolve({
      success: true, message: "Checked", update: update("claude"),
      ...(request.action === "preview_cleanup" ? { cleanupPlan: { id: "plan-owned-42", remove: ["/managed/claude"], preserved: ["/found/claude"] } } : {}),
    })) as never);
    drawer();
    await loaded();
    openDetail("claude");
    expect(screen.queryByTestId("launcher-uninstall-claude")).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-doctor-claude"));
    await screen.findByTestId("launcher-action-done");
    expect(capabilities.runAgentUpdateAction).toHaveBeenLastCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action: "doctor" }), expect.anything());
    fireEvent.click(screen.getByTestId("launcher-cleanup-preview-claude"));
    const plan = await screen.findByTestId("launcher-cleanup-plan");
    expect(plan.querySelector("[data-cleanup-remove]")).toHaveTextContent("/managed/claude");
    expect(plan.querySelector("[data-cleanup-preserve]")).toHaveTextContent("/found/claude");
    expect(capabilities.runAgentUpdateAction).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByTestId("launcher-uninstall-claude"));
    await waitFor(() => { expect(capabilities.runAgentUpdateAction).toHaveBeenLastCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action: "uninstall", cleanupPlanId: "plan-owned-42" }), expect.anything()); });
  });

  it("refreshes a stale model catalog through the selected harness owner", async () => {
    models.getRoleModelChoices.mockResolvedValue(policy({ catalogStale: true, detail: "Catalog needs refresh" }) as never);
    capabilities.runAgentUpdateAction.mockResolvedValue({ success: true, message: "Catalog refreshed", update: update("claude") } as never);
    drawer();
    await loaded();
    openDetail("claude");
    fireEvent.click(await screen.findByTestId("launcher-catalog-refresh"));
    await waitFor(() => { expect(capabilities.runAgentUpdateAction).toHaveBeenCalledWith(expect.objectContaining({ targetId: "local", agentId: "claude", action: "refresh_catalog" }), expect.anything()); });
    expect(await screen.findByTestId("launcher-action-done")).toHaveTextContent("Catalog refreshed");
  });

  it("writes one source sentence and absolute reset times in the detail, with no estimate label on cards", async () => {
    capabilities.agentUsage.mockImplementation(((request: { agentId: string }) => Promise.resolve(usage(request.agentId, [{ windowMinutes: 10080, usedPercent: 50 }]))) as never);
    drawer();
    expect(screen.queryByText("launcher.usageEstimated")).toBeNull();
    await screen.findAllByRole("progressbar");
    openDetail("claude");
    expect(screen.getByTestId("launcher-usage-source")).toHaveTextContent(strings.launcher.usageSourceLikely);
    expect(within(screen.getByTestId("launcher-usage-claude")).getByText(strings.launcher.usageResets)).toBeInTheDocument();
  });

  it.each(["update_ready", "needs_setup"])("counts hidden agents' %s actions in Manage", async (state) => {
    shortcutsApi.getAgentPreferences.mockResolvedValue({ preferences: prefs({ hiddenAgentIds: ["claude"] }) } as never);
    withState("claude", { state, primaryAction: state === "update_ready" ? "update" : "", operatorCommand: state === "needs_setup" ? "sudo vrooli setup --include-optional" : "" });
    await profileDrawer();
    await loaded();
    expect(screen.queryByTestId("launcher-agent-claude-code")).toBeNull();
    expect(screen.getByTestId("launcher-manage-count")).toHaveTextContent("1");
    openManage();
    expect(screen.getByTestId("launcher-agent-visibility-claude")).toHaveAttribute("aria-checked", "false");
    if (state === "update_ready") expect(screen.getByTestId("launcher-update-ready")).toBeEnabled();
    else expect(screen.queryByTestId("launcher-update-ready")).toBeNull();
  });

  it("offers no bulk update or update dot while the server withholds the action", async () => {
    withState("claude", { state: "update_ready", primaryAction: "" });
    drawer();
    await loaded();
    expect(screen.queryByTestId("launcher-manage-count")).toBeNull();
    expect(screen.queryByTestId("launcher-agent-flag-claude")).toBeNull();
    openDetail("claude");
    expect(screen.queryByTestId("launcher-action-primary-claude")).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-management-back"));
    expect(screen.queryByTestId("launcher-update-ready")).toBeNull();
  });

  it("updates every ready harness in turn from one button", async () => {
    capabilities.agentUpdate.mockImplementation(((request: { agentId: string }) => Promise.resolve(update(request.agentId, request.agentId === "opencode" ? {} : { state: "update_ready", primaryAction: "update" }))) as never);
    capabilities.runAgentUpdateAction.mockImplementation(((request: { agentId: string }) => Promise.resolve({ success: true, message: "", update: update(request.agentId) })) as never);
    drawer();
    await loaded();
    openManage();
    const button = await screen.findByTestId("launcher-update-ready");
    expect(button).toHaveTextContent(strings.launcher.updateReady);
    fireEvent.click(button);
    await waitFor(() => { expect(capabilities.runAgentUpdateAction).toHaveBeenCalledTimes(2); });
    await waitFor(() => { expect(screen.queryByTestId("launcher-update-ready")).toBeNull(); });
  });

  it("persists the order mode, reorders the rail, and hides grips in Recent", async () => {
    shortcutsApi.updateAgentPreferences.mockResolvedValue({ preferences: prefs({ orderMode: "recent", lastLaunchedAt: { opencode: "2026-10-30T00:00:00Z" }, revision: 2n }) } as never);
    await profileDrawer();
    openManage();
    expect(await screen.findByTestId("launcher-agent-grip-claude")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("launcher-order-recent"));
    await waitFor(() => { expect(shortcutsApi.updateAgentPreferences).toHaveBeenCalledWith(expect.objectContaining({ orderMode: "recent" })); });
    await waitFor(() => { expect(screen.queryByTestId("launcher-agent-grip-claude")).toBeNull(); });
    fireEvent.click(screen.getByTestId("launcher-management-back"));
    expect(within(screen.getByTestId("launcher-agent-grid")).getAllByRole("radio").map((radio) => radio.getAttribute("data-capability-id"))[0]).toBe("opencode");
  });

  it("records the launched harness without waiting on it", async () => {
    await profileDrawer();
    fireEvent.click(screen.getByTestId("launcher-agent-codex"));
    await waitFor(() => { expect(launchButton()).not.toBeDisabled(); });
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenCalled();
    await waitFor(() => { expect(shortcutsApi.updateAgentPreferences).toHaveBeenCalledWith(expect.objectContaining({ launchedAgentId: "codex" })); });
  });

  it("records nothing for a shell", async () => {
    await profileDrawer();
    fireEvent.click(screen.getByTestId("launcher-mode-shell"));
    fireEvent.click(launchButton());
    await act(async () => { await Promise.resolve(); });
    expect(shortcutsApi.updateAgentPreferences).not.toHaveBeenCalled();
  });
});

describe("OpenCode step limit", () => {
  it("offers an optional positive limit and sends it on launch", async () => {
    drawer();
    fireEvent.click(await screen.findByTestId("launcher-agent-opencode"));
    fireEvent.click(screen.getByTestId("launcher-options"));
    await waitFor(() => expect(launchButton()).toBeEnabled());
    const details = screen.getByText("launcher.additionalOptions").closest("details")!;
    expect(details.open).toBe(false);
    fireEvent.click(screen.getByText("launcher.additionalOptions"));
    const input = screen.getByLabelText(/launcher.stepLimit/) as HTMLInputElement;
    expect(input.value).toBe("");
    fireEvent.change(input, { target: { value: "0" } });
    expect(launchButton()).toBeDisabled();
    fireEvent.change(input, { target: { value: "25" } });
    fireEvent.click(launchButton());
    expect(onLaunch).toHaveBeenLastCalledWith(expect.objectContaining({ agentLaunch: expect.objectContaining({ agent_id: "opencode", step_limit: 25 }) }));
  });
});

describe("Manage agents opened by address", () => {
  const signedOut = () => {
    capabilities.listHarnesses.mockResolvedValue({ targetId: "local", harnesses: [harness("claude", { signInCommand: "claude auth login" }), harness("codex")] } as never);
    capabilities.agentUpdate.mockImplementation(((request: { agentId: string }) => Promise.resolve(update(request.agentId, { signInState: "signed_out" }))) as never);
  };
  const addressed = (agentId: string, extra: Record<string, unknown> = {}) => {
    const onPage = vi.fn();
    render(<TerminalLauncher open={false} onClose={vi.fn()} onLaunch={onLaunch} shortcuts={AGENTS} availableTargets={[target()]}
      manage={{ page: { agentId }, onPage, trigger: { current: null }, ...extra }} />);
    return onPage;
  };

  it("shows the named agent without the launcher, and closing launches nothing", async () => {
    const onPage = addressed("claude");
    expect(await screen.findByTestId("launcher-agent-detail-claude")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-launcher")).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-management-back"));
    expect(onPage).toHaveBeenCalledWith("list");
    expect(onLaunch).not.toHaveBeenCalled();
  });

  it("leaves for the caller in one press when it has somewhere to go back to", async () => {
    const onPage = addressed("claude", { returnLabel: strings.launcher.backToCaller });
    await screen.findByTestId("launcher-agent-detail-claude");
    fireEvent.click(screen.getByTestId("launcher-management-back"));
    expect(onPage).toHaveBeenCalledWith(null);
  });

  it("signs in with one press, in a new terminal running the harness's own command", async () => {
    signedOut();
    const onSignedIn = vi.fn();
    addressed("claude", { onSignedIn });
    fireEvent.click(await screen.findByTestId("launcher-sign-in-action-claude"));
    expect(onLaunch).toHaveBeenCalledTimes(1);
    expect(onLaunch).toHaveBeenCalledWith(expect.objectContaining({ command: "claude auth login" }));
    expect(onSignedIn).toHaveBeenCalledOnce();
  });

  it("offers no sign-in button for a harness that declares no command", async () => {
    signedOut();
    addressed("codex");
    await screen.findByTestId("launcher-agent-three-facts");
    expect(screen.queryByTestId("launcher-sign-in-codex")).toBeNull();
  });
});
