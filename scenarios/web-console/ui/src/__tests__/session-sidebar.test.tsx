import { renderWithProviders as render } from "../test-utils";
import { describe, it, expect, vi, beforeEach } from "vitest";
import { createRef } from "react";
import { useLocation } from "react-router-dom";
import { screen, fireEvent, act, waitFor, within } from "@testing-library/react";
import SessionSidebar from "../components/SessionSidebar";
import { buildWorkspaceNavigationItems } from "../lib/workspaceNavigation";
import { useWorkspaceStore, type PaneMetadata } from "../stores/useWorkspaceStore";
import { strings } from "../consts/strings";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";

vi.mock("../hooks/useApprovals", () => ({
  useApprovals: () => ({ data: [], isLoading: false, error: null, failureInfo: null, refetch: vi.fn() }),
}));

vi.mock("../hooks/useWorkspaceSync", () => ({
  useWorkspaceSync: () => ({
    syncCreateGroup: vi.fn(),
    syncPaneUpdate: vi.fn(),
    syncPaneOrder: vi.fn(),
    syncUpdateGroup: vi.fn(),
    syncDeleteGroup: vi.fn(),
    syncPaneMove: vi.fn(),
  }),
}));

const listArchivedSessions = vi.fn();
const countArchivedSessions = vi.fn().mockResolvedValue(2);
vi.mock("../api/sessions", () => ({
  listArchivedSessions: (signal: AbortSignal) => listArchivedSessions(signal),
  countArchivedSessions: (signal: AbortSignal) => countArchivedSessions(signal),
}));

const pane = (sessionId: string, headerColor: string): PaneMetadata => ({
  sessionId,
  name: sessionId,
  headerColor,
  themeId: "default",
  fontSize: 14,
  groupId: null,
  supportsMessagesView: false,
  manuallyUnread: false,
});

// These tests exercise the (UI-origin) single-bucket path, where the sidebar
// renders exactly as it did before origin tabs. Wrap the flat item list in the
// one "ui" bucket the component now consumes.
const asBuckets = (items: ReturnType<typeof buildWorkspaceNavigationItems>) =>
  [{ bucket: "ui" as const, items }];

const baseProps = {
  containerRef: createRef<HTMLElement>(),
  isMobile: false,
  mobileOpen: false,
  onCloseMobile: vi.fn(),
  onActivatePane: vi.fn(),
  onPromoteScratchRun: vi.fn(),
  onClosePane: vi.fn(),
  onDeletePanePermanently: vi.fn(),
  onNewTerminal: vi.fn(),
  onOpenLauncher: vi.fn(),
  onNewSessionInGroup: vi.fn(),
  onStartRole: vi.fn(),
  onHandoffToRole: vi.fn(),
  onOpenRoleMenu: vi.fn(),
};

beforeEach(() => {
  useWorkspaceStore.setState({ groups: [], sidebarSortMode: "manual", sidebarView: "list", plusButtonBehavior: "launcher", panes: [], manageGroupsOpen: false, closeGroupTarget: null, appearanceModalPane: null });
  useSessionActivityStore.setState({ activities: {} });
  vi.clearAllMocks();
  listArchivedSessions.mockResolvedValue({
    total: 2,
    sessions: [
      { id: "arc-1", pane_name: "Release planning", archived_at: "2026-08-18T18:00:00Z", created_at: "", agent_type: "codex", message_count: 12, restore_state: "reopenable" },
      { id: "arc-2", pane_name: "Design review", archived_at: "2026-08-18T17:00:00Z", created_at: "", agent_type: "claude", message_count: 4, restore_state: "read_only" },
    ],
  });
});

describe("SessionSidebar", () => {
  it("refreshes the archive count when another surface archives a conversation", async () => {
    render(<SessionSidebar {...baseProps} buckets={asBuckets([])} />);
    const footer = screen.getByTestId("sidebar-archive-footer");
    await waitFor(() => expect(footer).toHaveTextContent("2"));
    countArchivedSessions.mockResolvedValueOnce(3);
    fireEvent(window, new Event("web-console:archive-changed"));
    await waitFor(() => expect(footer).toHaveTextContent("3"));
    expect(listArchivedSessions).not.toHaveBeenCalled();
  });

  describe("organizing open conversations", () => {
    async function renderPair() {
      const panes = [pane("a", "transparent"), { ...pane("b", "transparent"), groupId: "g1" }];
      const groups = [{ id: "g1", name: "Work", color: "#123456", isCollapsed: false }];
      const state = { panes, groups, activePane: "a" };
      useWorkspaceStore.setState(state);
      const onOpenBeside = vi.fn();
      render(<SessionSidebar {...baseProps} onOpenBeside={onOpenBeside}
        buckets={asBuckets(buildWorkspaceNavigationItems(state))} />);
      await waitFor(() => expect(screen.getByTestId("sidebar-archive-footer")).toHaveTextContent("2"));
      return onOpenBeside;
    }

    function chooseSessionAction(action: string) {
      fireEvent.contextMenu(screen.getByTestId("sidebar-session-b"));
      fireEvent.click(screen.getByTestId("tab-ctx-" + action));
    }

    it("opens the inactive conversation alongside the current one", async () => {
      const openBeside = await renderPair();
      chooseSessionAction("open-beside");
      expect(openBeside).toHaveBeenCalledWith("b");
      expect(screen.queryByTestId("tab-ctx-open-beside")).toBeNull();
    });

    it("moves a conversation up and back without changing the active session", async () => {
      await renderPair();
      chooseSessionAction("move-up");
      expect(useWorkspaceStore.getState().panes.map(p => p.sessionId)).toEqual(["b", "a"]);
      chooseSessionAction("move-down");
      expect(useWorkspaceStore.getState().panes.map(p => p.sessionId)).toEqual(["a", "b"]);
      expect(useWorkspaceStore.getState().activePane).toBe("a");
    });

    it("removes group membership without closing the conversation", async () => {
      await renderPair();
      chooseSessionAction("remove-from-group");
      expect(useWorkspaceStore.getState().panes.find(p => p.sessionId === "b")).toMatchObject({ groupId: null });
      expect(baseProps.onClosePane).not.toHaveBeenCalled();
    });

    it("opens appearance controls for a conversation", async () => {
      await renderPair();
      chooseSessionAction("customize");
      expect(useWorkspaceStore.getState().appearanceModalPane).toBe("b");
    });

    it("collapses a group from its menu while preserving its session", async () => {
      await renderPair();
      fireEvent.contextMenu(screen.getByTestId("sidebar-group-header-g1"));
      fireEvent.click(screen.getByTestId("group-ctx-toggle-collapse"));
      expect(useWorkspaceStore.getState().groups[0]?.isCollapsed).toBe(true);
      expect(useWorkspaceStore.getState().panes).toHaveLength(2);
    });

    it.each([
      ["manage-groups", { manageGroupsOpen: true }],
      ["close-group", { closeGroupTarget: "g1" }],
    ])("opens %s without immediately removing the group", async (action, target) => {
      await renderPair();
      fireEvent.contextMenu(screen.getByTestId("sidebar-group-header-g1"));
      fireEvent.click(screen.getByTestId("group-ctx-" + action));
      expect(useWorkspaceStore.getState()).toMatchObject(target);
      expect(useWorkspaceStore.getState().groups).toHaveLength(1);
    });
  });

  it.each(["settings", "attention"] as const)("returns from %s to the active conversation", async (sidebarView) => {
    function CurrentPath() {
      return <output data-testid="current-path">{useLocation().pathname}</output>;
    }
    const state = { activePane: "current", panes: [pane("current", "transparent")], groups: [] };
    useWorkspaceStore.setState({ ...state, sidebarView });
    render(<>
      <SessionSidebar {...baseProps} buckets={asBuckets(buildWorkspaceNavigationItems(state))} />
      <CurrentPath />
    </>, { route: "/" + sidebarView });
    fireEvent.click(screen.getByTestId("sidebar-" + sidebarView + "-back"));
    await waitFor(() => expect(screen.getByTestId("current-path")).toHaveTextContent("/sessions/current"));
  });

  it("shows the Keep in sidebar action for scratch panes", () => {
    const scratch = { ...pane("scratch-a", "transparent"), ephemeral: true };
    const items = buildWorkspaceNavigationItems({ panes: [scratch], groups: [], activePane: "scratch-a" });
    const onPromoteScratchRun = vi.fn();

    render(<SessionSidebar {...baseProps} onPromoteScratchRun={onPromoteScratchRun} buckets={asBuckets(items)} />);

    fireEvent.click(screen.getByTestId("sidebar-session-promote-scratch-a"));
    expect(onPromoteScratchRun).toHaveBeenCalledWith("scratch-a");
  });

  it("shows server waiting activity in the session row", () => {
    useSessionActivityStore.setState({ activities: { a: {
      state: "waiting", source: "hook", confidence: 1, since: "2026-12-08T12:00:00Z", harness: "test",
      prompt: { kind: "question", text: "Choose an option", options: [], answerable: true },
    } } });
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });

    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    expect(screen.getByTestId("session-attention-a")).toHaveAttribute("data-attention-state", "needs-you");
    expect(screen.getByTestId("session-attention-a")).toHaveAttribute("aria-label", strings.sessionAttention.needsYou);
    expect(screen.getByTestId("session-attention-a").firstElementChild).toHaveClass("rounded-full");
  });

  it("renders a 2-color accent as a gradient", () => {
    const items = buildWorkspaceNavigationItems({
      panes: [pane("a", "#aaaaaa|#bbbbbb")],
      groups: [],
      activePane: "a",
    });
    const { container } = render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    expect(container.innerHTML).toContain("linear-gradient");
  });

  it("has a sort menu that updates the store sort mode", async () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    const trigger = screen.getByRole("button", { name: `${strings.sessionSidebar.sortLabel}: ${strings.sessionSidebar.sortManual}` });
    expect(trigger).toHaveAttribute("data-rcl-icon-button");
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("menuitemradio", { name: strings.sessionSidebar.sortName }));
    expect(useWorkspaceStore.getState().sidebarSortMode).toBe("name");
  });

  it("shows drag handles only in manual sort mode", () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    const { rerender } = render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    expect(screen.getByTestId("sidebar-drag-handle-a")).toBeInTheDocument();

    act(() => useWorkspaceStore.setState({ sidebarSortMode: "name" }));
    rerender(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    expect(screen.queryByTestId("sidebar-drag-handle-a")).not.toBeInTheDocument();
  });

  it("closes the mobile drawer when the plus button starts a terminal", () => {
    useWorkspaceStore.setState({ plusButtonBehavior: "new-terminal" });
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} isMobile mobileOpen />);

    fireEvent.pointerDown(screen.getByTestId("workspace-sidebar-new"), { pointerType: "mouse", button: 0 });
    fireEvent.pointerUp(screen.getByTestId("workspace-sidebar-new"), { pointerType: "mouse", button: 0 });

    expect(baseProps.onNewTerminal).toHaveBeenCalledOnce();
    expect(baseProps.onCloseMobile).toHaveBeenCalledOnce();
  });

  it("renders grouped panes with explicit boundary rows", () => {
    const group = { id: "g1", name: "Work", color: "#123456", isCollapsed: false };
    const panes = [
      { ...pane("a", "transparent"), groupId: "g1" },
      { ...pane("b", "transparent"), groupId: "g1" },
      pane("c", "transparent"),
    ];
    const items = buildWorkspaceNavigationItems({ panes, groups: [group], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    expect(screen.getByTestId("sidebar-group-header-g1")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-group-header-g1")).toHaveStyle({ backgroundColor: "#123456", color: "#ffffff" });
    expect(screen.getByTestId("sidebar-group-g1")).toHaveClass("min-h-11");
    expect(screen.getByTestId("sidebar-group-g1")).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("sidebar-session-a").closest("[data-group-id]")).toHaveAttribute("data-group-id", "g1");
    expect(screen.getByTestId("sidebar-session-b").closest("[data-group-id]")).toHaveAttribute("data-group-id", "g1");
    expect(screen.getByTestId("sidebar-session-accent-b")).toHaveStyle({ backgroundColor: "#123456" });
    expect(screen.getByTestId("sidebar-session-a")).toHaveClass("items-start");
    expect(screen.getByTestId("sidebar-session-accent-a")).toHaveStyle({ backgroundColor: "#123456" });
    expect(screen.getByTestId("sidebar-session-c").closest("[data-group-id]")).toBeNull();
  });

  it("exposes new-session-in-group from the group context menu", () => {
    const group = { id: "g1", name: "Work", color: "#123456", isCollapsed: false };
    const items = buildWorkspaceNavigationItems({
      panes: [{ ...pane("a", "transparent"), groupId: "g1" }],
      groups: [group],
      activePane: "a",
    });
    useWorkspaceStore.setState({ groups: [group] });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-group-header-g1"), { clientX: 20, clientY: 40 });
    fireEvent.click(screen.getByTestId("group-ctx-new-session"));

    expect(baseProps.onNewSessionInGroup).toHaveBeenCalledWith("g1");
  });

  it("renders the archive footer when origin tabs are hidden", async () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    expect(screen.queryByTestId("sidebar-origin-tabs")).not.toBeInTheDocument();
    expect(screen.getByTestId("sidebar-archive-footer")).toBeInTheDocument();
    await waitFor(() => expect(screen.getByTestId("sidebar-archive-footer")).toHaveTextContent("2"));
    expect(countArchivedSessions).toHaveBeenCalledOnce();
    expect(listArchivedSessions).not.toHaveBeenCalled();
  });

  it("filters the loaded shallow archive by name without another request", async () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    fireEvent.click(screen.getByTestId("sidebar-archive-footer"));
    await screen.findByTestId("sidebar-archive-session-arc-1");
    expect(screen.getByTestId("sidebar-archive-session-arc-2")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("sidebar-archive-filter"), { target: { value: "release" } });
    expect(screen.getByTestId("sidebar-archive-session-arc-1")).toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-archive-session-arc-2")).not.toBeInTheDocument();
    expect(listArchivedSessions).toHaveBeenCalledTimes(1);
  });

  it("searches beyond interruptions and the first viewport without mounting the full archive", async () => {
    const sessions = Array.from({ length: 500 }, (_, i) => ({
      id: String(i), pane_name: "Session " + i, archived_at: "2026-08-18T17:00:00Z", created_at: "",
      agent_type: i === 499 ? "claude" : "codex", message_count: 8, cwd: i === 499 ? "/work/reporting" : "/work/project",
      awaiting_recovery: i < 100, restore_state: "reopenable",
    }));
    listArchivedSessions.mockResolvedValue({ sessions, total: sessions.length });
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    const onOpenArchiveDrawer = vi.fn();
    render(<SessionSidebar {...baseProps} onOpenArchiveDrawer={onOpenArchiveDrawer} buckets={asBuckets(items)} />);
    fireEvent.click(screen.getByTestId("sidebar-archive-footer"));
    await screen.findByTestId("sidebar-archive-session-100");
    expect(screen.getAllByTestId(/^sidebar-archive-session-/).length).toBeLessThan(40);
    fireEvent.change(screen.getByTestId("sidebar-archive-filter"), { target: { value: "reporting CLAUDE" } });
    fireEvent.click(await screen.findByTestId("sidebar-archive-session-499"));
    expect(onOpenArchiveDrawer).toHaveBeenCalledWith("499");
    expect(listArchivedSessions).toHaveBeenCalledTimes(1);
  });

  it("offers retry when the inventory is unavailable instead of claiming the archive is empty", async () => {
    listArchivedSessions.mockRejectedValueOnce(new Error("offline"));
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    fireEvent.click(screen.getByTestId("sidebar-archive-footer"));
    const failure = await screen.findByRole("alert");
    expect(failure).toHaveTextContent(strings.sessionSidebar.archiveLoadError);
    expect(screen.queryByText(strings.sessionSidebar.archiveEmpty)).toBeNull();
    fireEvent.click(within(failure).getByRole("button"));
    expect(await screen.findByTestId("sidebar-archive-session-arc-1")).toBeInTheDocument();
  });

  it("opens the full archive with the clicked sidebar session selected", async () => {
    const onOpenArchiveDrawer = vi.fn();
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} onOpenArchiveDrawer={onOpenArchiveDrawer} buckets={asBuckets(items)} />);
    fireEvent.click(screen.getByTestId("sidebar-archive-footer"));

    fireEvent.click(await screen.findByTestId("sidebar-archive-session-arc-1"));

    expect(onOpenArchiveDrawer).toHaveBeenCalledWith("arc-1");
  });

  it("finds interrupted sessions and opens their details in the archive drawer", async () => {
    listArchivedSessions.mockResolvedValue({
      total: 1,
      sessions: [{ id: "crash", pane_name: "Crash orphan", archived_at: "2026-08-18T18:00:00Z", created_at: "", agent_type: "codex", message_count: 2, restore_state: "reopenable", awaiting_recovery: true }],
    });
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    const onOpenArchiveDrawer = vi.fn();
    render(<SessionSidebar {...baseProps} onOpenArchiveDrawer={onOpenArchiveDrawer} buckets={asBuckets(items)} />);
    fireEvent.click(screen.getByTestId("sidebar-archive-footer"));
    await waitFor(() => expect(listArchivedSessions).toHaveBeenCalled());
    fireEvent.change(screen.getByTestId("sidebar-archive-filter"), { target: { value: "Crash codex" } });
    const row = await screen.findByTestId("sidebar-archive-session-crash");
    expect(row).toHaveTextContent(strings.archiveDrawer.interruptedAt);
    fireEvent.click(row);
    expect(onOpenArchiveDrawer).toHaveBeenCalledWith("crash");
    expect(screen.getByTestId("sidebar-archive-search-all")).toBeInTheDocument();
  });

  it("routes sidebar controls and returns from the archive view", async () => {
    const onOpenArchiveDrawer = vi.fn();
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} onOpenArchiveDrawer={onOpenArchiveDrawer} buckets={asBuckets(items)} />);
    fireEvent.click(screen.getByTestId("sidebar-session-a"));
    fireEvent.pointerDown(screen.getByTestId("workspace-sidebar-new"), { pointerType: "mouse", button: 0 });
    fireEvent.pointerUp(screen.getByTestId("workspace-sidebar-new"), { pointerType: "mouse", button: 0 });
    expect(baseProps.onActivatePane).toHaveBeenCalledWith("a");
    expect(baseProps.onOpenLauncher).toHaveBeenCalled();

    fireEvent.click(screen.getByTestId("sidebar-archive-footer"));
    await screen.findByTestId("sidebar-archive-view");
    fireEvent.click(screen.getByTestId("sidebar-archive-search-all"));
    expect(onOpenArchiveDrawer).toHaveBeenCalledWith();
    fireEvent.click(screen.getByTestId("sidebar-archive-back"));
    expect(screen.getByRole("button", { name: `${strings.sessionSidebar.sortLabel}: ${strings.sessionSidebar.sortManual}` })).toBeInTheDocument();
  });

  it("routes pane context actions through the sidebar", () => {
    const onDeletePanePermanently = vi.fn();
    const onClosePane = vi.fn();
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    useWorkspaceStore.setState({ panes: [pane("a", "transparent")] });
    render(<SessionSidebar {...baseProps} onDeletePanePermanently={onDeletePanePermanently} onClosePane={onClosePane} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-rename"));
    const input = screen.getByTestId("sidebar-rename-input-a");
    fireEvent.change(input, { target: { value: "renamed" } });
    fireEvent.keyDown(input, { key: "Enter" });

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-toggle-unread"));
    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-close"));
    expect(onClosePane).toHaveBeenCalledWith("a");
    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-delete-permanently"));
    expect(onDeletePanePermanently).toHaveBeenCalledWith("a");
  });

  // Regression: the overlay used to be rendered inside the archive branch of
  // the sidebar, so "Add to group" from the (default) session list did
  // nothing at all — the menu closed and no surface appeared.
  it("opens the group overlay from the session list, not only the archive view", () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes: [pane("a", "transparent")],
      groups: [{ id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false }],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    expect(useWorkspaceStore.getState().sidebarView).toBe("list");

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));

    expect(screen.getByTestId("group-assign-picker")).toBeInTheDocument();
    expect(screen.getByTestId("group-picker-option-g1")).toHaveTextContent("Ship it");
  });

  it("assigns the session to the group whose card is pressed", async () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes: [pane("a", "transparent")],
      groups: [{ id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false }],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));
    fireEvent.click(screen.getByTestId("group-picker-option-g1"));

    await waitFor(() => {
      expect(useWorkspaceStore.getState().panes.find((p) => p.sessionId === "a")?.groupId).toBe("g1");
    });
    // Choosing commits and closes; the overlay is not a place to linger.
    expect(screen.queryByTestId("group-assign-picker")).toBeNull();
  });

  // A group is a thing with a colour and a size, so its card says how big it
  // is. A name-only row made picking one feel like filling in a form field.
  // (The test i18n echoes keys, so the assertion is on which summary the card
  // chose, not on the interpolated number.)
  it("states each group's size on its card", () => {
    const panes = [pane("a", "transparent"), { ...pane("b", "transparent"), groupId: "g1" }];
    const items = buildWorkspaceNavigationItems({ panes, groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes,
      groups: [
        { id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false },
        { id: "g2", name: "Research", color: "#f59e0b", isCollapsed: false },
      ],
      roles: [{
        id: "r1", groupId: "g1", label: "Reviewer", command: "claude", workingDir: "",
        incomingPrompt: "", backend: "", targetId: "", sessionId: null, sortOrder: 0,
      }],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));

    const populated = screen.getByTestId("group-picker-option-g1");
    expect(populated).toHaveTextContent(strings.groupPicker.sessionCount);
    expect(populated).toHaveTextContent(strings.groupPicker.waitingCount);

    // An empty group says so rather than reading "0 sessions".
    const empty = screen.getByTestId("group-picker-option-g2");
    expect(empty).toHaveTextContent(strings.groupPicker.emptyGroup);
    expect(empty).not.toHaveTextContent(strings.groupPicker.sessionCount);
  });

  // Groups holding work and groups holding none are two different decisions:
  // one you pick from, the other you sweep.
  it("splits the picker into active and empty sections", () => {
    const panes = [pane("a", "transparent"), { ...pane("b", "transparent"), groupId: "g1" }];
    const items = buildWorkspaceNavigationItems({ panes, groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes,
      groups: [
        { id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false },
        { id: "g2", name: "Research", color: "#f59e0b", isCollapsed: false },
      ],
      roles: [],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));

    const active = screen.getByTestId("group-picker-section-active");
    const empty = screen.getByTestId("group-picker-section-empty");
    expect(within(active).getByTestId("group-picker-option-g1")).toBeInTheDocument();
    expect(within(empty).getByTestId("group-picker-option-g2")).toBeInTheDocument();
    expect(screen.getByTestId("group-picker-close-all-empty")).toBeInTheDocument();
  });

  // A group with only waiting roles holds no session, so it is still a
  // candidate for the sweep — its row says how many are waiting so the
  // decision is informed rather than blind.
  it("counts a group of waiting roles as empty, and says how many wait", () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes: [pane("a", "transparent")],
      groups: [{ id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false }],
      roles: [{
        id: "r1", groupId: "g1", label: "Reviewer", command: "claude", workingDir: "",
        incomingPrompt: "", backend: "", targetId: "", sessionId: null, sortOrder: 0,
      }],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));

    const empty = screen.getByTestId("group-picker-section-empty");
    expect(within(empty).getByTestId("group-picker-option-g1")).toHaveTextContent(strings.groupPicker.waitingCount);
  });

  it("renames and recolours a group from the picker's edit mode", async () => {
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes: [pane("a", "transparent")],
      groups: [{ id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false }],
      roles: [],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));
    fireEvent.click(screen.getByTestId("group-picker-edit-toggle"));

    fireEvent.change(screen.getByTestId("group-picker-rename-g1"), { target: { value: "Shipped" } });
    await waitFor(() => {
      expect(useWorkspaceStore.getState().groups[0]?.name).toBe("Shipped");
    });

    fireEvent.click(screen.getByTestId("group-picker-recolor-g1"));
    const swatch = within(screen.getByTestId("group-picker-palette-g1")).getAllByRole("button")[1];
    fireEvent.click(swatch as HTMLElement);
    expect(useWorkspaceStore.getState().groups[0]?.color).not.toBe("#22d3ee");
  });

  // The consequence that matters: closing a group releases its sessions.
  it("closing a group from the picker ungroups its sessions instead of ending them", async () => {
    const panes = [pane("a", "transparent"), { ...pane("b", "transparent"), groupId: "g1" }];
    const items = buildWorkspaceNavigationItems({ panes, groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes,
      groups: [{ id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false }],
      roles: [],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));
    fireEvent.click(screen.getByTestId("group-picker-edit-toggle"));
    fireEvent.click(screen.getByTestId("group-picker-close-g1"));

    await waitFor(() => { expect(useWorkspaceStore.getState().groups).toHaveLength(0); });
    const survivors = useWorkspaceStore.getState().panes;
    expect(survivors).toHaveLength(2);
    expect(survivors.find((p) => p.sessionId === "b")?.groupId).toBeNull();
    // And it is undoable: the snapshot is what makes closing safe to offer
    // behind a single tap with no confirm dialog.
    expect(useWorkspaceStore.getState().closedGroupUndo).not.toBeNull();
  });

  it("sweeps every empty group in one action", async () => {
    const panes = [pane("a", "transparent"), { ...pane("b", "transparent"), groupId: "g1" }];
    const items = buildWorkspaceNavigationItems({ panes, groups: [], activePane: "a" });
    useWorkspaceStore.setState({
      panes,
      groups: [
        { id: "g1", name: "Ship it", color: "#22d3ee", isCollapsed: false },
        { id: "g2", name: "Research", color: "#f59e0b", isCollapsed: false },
        { id: "g3", name: "Spike", color: "#a78bfa", isCollapsed: false },
      ],
      roles: [],
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);

    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByTestId("tab-ctx-add-to-group"));
    fireEvent.click(screen.getByTestId("group-picker-close-all-empty"));

    // The one holding a session survives; both empties go.
    await waitFor(() => { expect(useWorkspaceStore.getState().groups.map((g) => g.id)).toEqual(["g1"]); });
  });
});

describe("SessionSidebar header actions", () => {
  const items = () => buildWorkspaceNavigationItems({
    panes: [pane("a", "transparent")],
    groups: [],
    activePane: "a",
  });

  // The header carries only the new-session action now. Machines moved into
  // Settings → Devices and the account entry lives on the settings gear, so
  // neither renders a dedicated header icon anymore.
  it("keeps the header to the new-session action", () => {
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items())} />);
    expect(screen.getByTestId("workspace-sidebar-new")).toBeTruthy();
    expect(screen.queryByTestId("workspace-sidebar-machines")).toBeNull();
    expect(screen.queryByTestId("workspace-sidebar-profile")).toBeNull();
  });
});

describe("SessionSidebar swipe actions", () => {
  const mobileProps = { ...baseProps, isMobile: true };

  const renderRow = (overrides: Partial<typeof baseProps> = {}) => {
    const items = buildWorkspaceNavigationItems({
      panes: [pane("a", "transparent")],
      groups: [],
      activePane: "a",
    });
    return render(
      <SessionSidebar {...mobileProps} {...overrides} buckets={asBuckets(items)} />,
    );
  };

  /** Drives the reveal the way the browser delivers it: down on the face, the
   *  rest on the window, far enough to pass the final threshold. */
  const revealRow = () => {
    const face = screen.getByTestId("sidebar-swipe-a.face");
    fireEvent.pointerDown(face, {
      pointerId: 1, clientX: 0, clientY: 0, button: 0, pointerType: "touch", timeStamp: 1,
    });
    fireEvent.pointerMove(window, {
      pointerId: 1, clientX: 260, clientY: 0, pointerType: "touch", timeStamp: 300,
    });
    fireEvent.pointerUp(window, {
      pointerId: 1, clientX: 260, clientY: 0, pointerType: "touch", timeStamp: 400,
    });
  };

  it("wraps rows on touch", () => {
    renderRow();
    expect(screen.getByTestId("sidebar-swipe-a")).toBeInTheDocument();
  });

  // On a fine pointer the hover cluster already offers these, and a drag there
  // would compete with text selection.
  it("leaves rows unwrapped on a fine pointer", () => {
    const items = buildWorkspaceNavigationItems({
      panes: [pane("a", "transparent")],
      groups: [],
      activePane: "a",
    });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />);
    expect(screen.queryByTestId("sidebar-swipe-a")).toBeNull();
  });

  // The escape hatch SidebarShell publishes: without it every ancestor rule
  // pins the row to pan-y and the browser cancels the drag as a scroll.
  it("claims the inline axis so the drawer's own gesture does not swallow it", () => {
    renderRow();
    expect(screen.getByTestId("sidebar-swipe-a").hasAttribute("data-rcl-pan-x")).toBe(true);
  });

  it("reveals away from a start-anchored drawer", () => {
    renderRow();
    expect(screen.getByTestId("sidebar-swipe-a").getAttribute("data-reveal")).toBe("right");
  });

  it("offers exactly the three accelerated actions", () => {
    renderRow();
    for (const id of ["unread", "rename", "close"]) {
      expect(screen.getByTestId(`sidebar-swipe-a.action.${id}`)).toBeInTheDocument();
    }
    expect(screen.queryByTestId("sidebar-swipe-a.action.delete")).toBeNull();
  });

  it("rests open rather than firing on release", () => {
    const onClosePane = vi.fn();
    renderRow({ onClosePane });
    revealRow();
    expect(screen.getByTestId("sidebar-swipe-a").getAttribute("data-open")).toBe("true");
    expect(onClosePane).not.toHaveBeenCalled();
  });

  it("closes the pane when the revealed action is tapped", () => {
    const onClosePane = vi.fn();
    renderRow({ onClosePane });
    revealRow();
    fireEvent.click(screen.getByTestId("sidebar-swipe-a.action.close"));
    expect(onClosePane).toHaveBeenCalledWith("a");
  });

  it("toggles unread through the store", () => {
    // The unread flag lives on the store's pane record, not on the navigation
    // item the sidebar renders from, so the record has to exist to be flipped.
    useWorkspaceStore.setState({ panes: [pane("a", "transparent")] });
    renderRow();
    revealRow();
    fireEvent.click(screen.getByTestId("sidebar-swipe-a.action.unread"));
    expect(useWorkspaceStore.getState().panes.find((p) => p.sessionId === "a")?.manuallyUnread).toBe(true);
  });

  it("starts a rename in place", () => {
    renderRow();
    revealRow();
    fireEvent.click(screen.getByTestId("sidebar-swipe-a.action.rename"));
    expect(screen.getByTestId("sidebar-rename-input-a")).toBeInTheDocument();
  });

  // Every accelerated action must stay reachable without the gesture; the
  // long-press menu is the complete surface the swipe is only a shortcut to.
  it("keeps the long-press menu reachable alongside the gesture", () => {
    renderRow();
    fireEvent.contextMenu(screen.getByTestId("sidebar-session-a"));
    expect(useWorkspaceStore.getState().tabContextMenu?.sessionId).toBe("a");
  });
  it("uses an icon back button beside the search field in the settings sidebar", async () => {
    useWorkspaceStore.setState({ sidebarView: "settings", panes: [pane("a", "transparent")] });
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />, { route: "/settings/voice-input" });

    expect(screen.getByTestId("sidebar-settings-view")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-settings-back")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-settings-search")).toBeInTheDocument();
    expect(screen.getByTestId("settings-tab-voice-input")).toHaveAttribute("aria-selected", "true");
    fireEvent.click(screen.getByTestId("settings-tab-sessions"));
    expect(screen.getByTestId("settings-tab-sessions")).toHaveAttribute("aria-selected", "true");

    fireEvent.change(screen.getByTestId("sidebar-settings-search"), { target: { value: "voice" } });
    expect(screen.getByTestId("settings-tab-voice-input")).toBeInTheDocument();
    expect(screen.queryByTestId("settings-tab-sessions")).not.toBeInTheDocument();
  });

  it("shows the attention queue itself in the attention sidebar", async () => {
    useWorkspaceStore.setState({
      sidebarView: "attention",
      panes: [pane("a", "transparent")],
      groups: [],
      roles: [],
    });
    useSessionActivityStore.setState({ activities: { a: {
      state: "waiting", source: "hook", confidence: 1, since: "2026-12-08T12:00:00Z", harness: "test",
      prompt: { kind: "question", text: "Choose an option", options: [], answerable: true },
    } } });
    const items = buildWorkspaceNavigationItems({ panes: [pane("a", "transparent")], groups: [], activePane: "a" });
    render(<SessionSidebar {...baseProps} buckets={asBuckets(items)} />, { route: "/attention?filter=needs-you" });

    expect(screen.getByTestId("sidebar-attention-view")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-attention-back")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-attention-search")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-attention-item-session:a")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("sidebar-attention-item-session:a"));
    expect(screen.getByTestId("sidebar-attention-item-session:a")).toHaveAttribute("aria-current", "page");
    expect(screen.queryByTestId("sidebar-attention-filter-pending")).not.toBeInTheDocument();

    fireEvent.change(screen.getByTestId("sidebar-attention-search"), { target: { value: "missing" } });
    expect(screen.getByTestId("sidebar-attention-empty")).toBeInTheDocument();
  });

});
