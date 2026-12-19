import { renderWithProviders as render } from "../test-utils";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { screen, fireEvent, waitFor, act, within } from "@testing-library/react";
import { forwardRef, useEffect, useImperativeHandle } from "react";
import Workspace from "../components/Workspace";
import { strings } from "../consts/strings";
import { BANNER_CHROME } from "../components/banners/arbitrate";

/**
 * The colour actually painted into the iOS safe-area strip. The library's
 * `ChromeTheme` service writes it to the document element, which is the one
 * place both status-bar channels are resolved together, so asserting here is
 * asserting what the reader sees rather than which class happened to be
 * threaded through props.
 */
/*
 * Note the value asserted here is the library's per-tone FALLBACK. In a real
 * browser the region measures the banner's rendered background and publishes
 * that instead — which is the whole point, since the palette is `color-mix`
 * over tokens. jsdom computes no such colour, so the fallback is what this
 * environment can see; the measured path is asserted in the library's own
 * browser story.
 */
function statusFill(): string {
  return document.documentElement.style.getPropertyValue("--rcl-status-fill");
}
import type { SessionInfo } from "../api/sessions";
import type { ConversationEvent } from "../api/conversation";
import { useConversationStore, createConversationSessionState } from "../stores/useConversationStore";
import { useMessagesViewStore } from "../stores/useMessagesViewStore";
import { useHandoffRequestStore } from "../stores/useHandoffRequestStore";
import { useFilePreviewStore, FILE_PREVIEW_DEFAULT_WIDTH } from "../stores/useFilePreviewStore";
import { useFilePreviewDeepLinkStore } from "../stores/useFilePreviewDeepLinkStore";

// [REQ:P0-001a] Responsive Pane Grid Layout — layout rendering
// [REQ:P0-001b] Independent Pane Session Lifecycle — pane lifecycle
// [REQ:P0-001c] Pane Management Controls — header controls
// [REQ:P0-006a] Terminal Launch Flow UI — launcher integration

const mockSession: SessionInfo = {
  id: "sess-test-001",
  shell: "/bin/bash",
  created_at: "2026-01-15T14:30:00Z",
  cols: 80,
  rows: 24,
  backend: "standard",
  survives_restart: false,
  policy: { mode: "never" },
  origin: "ui",
  owner: "",
  display_label: "",
};

const conversationEvent = (
  sessionId: string,
  sequence: number,
  role: "assistant" | "user" = "assistant",
): ConversationEvent => ({
  id: `${sessionId}-${sequence}`,
  sessionId,
  source: "test",
  role,
  text: "Test event",
  speechParagraphs: [],
  summarized: false,
  createdAt: "2026-05-14T12:00:00Z",
  sequence,
  deliveryState: "delivered",
  ttsState: "idle",
  consumptionState: "new",
});

// Track hook return values so tests can control pane state
let mockLaunchSession: ReturnType<typeof vi.fn>;
let mockRemovePane: ReturnType<typeof vi.fn>;
let mockClearError: ReturnType<typeof vi.fn>;
let mockSendToActiveTerminal: ReturnType<typeof vi.fn>;
let mockFocusActiveTerminal: ReturnType<typeof vi.fn>;
let mockHandleExit: ReturnType<typeof vi.fn>;
let mockRegisterTerminalRef: ReturnType<typeof vi.fn>;
const { mockSyncPaneUpdate, mockSyncPaneOrder } = vi.hoisted(() => ({
  mockSyncPaneUpdate: vi.fn(),
  mockSyncPaneOrder: vi.fn(),
}));
const { mockVoiceInputState, voiceTranscriptCapture } = vi.hoisted(() => ({
  voiceTranscriptCapture: { renders: 0, callback: null as null | ((text: string) => void) },
  mockVoiceInputState: {
    supported: true,
    backend: "whisper",
    voiceState: "idle",
    error: null,
    audioLevel: 0,
    voiceActivity: undefined,
    fallbackNotice: null as string | null,
    partialTranscript: "",
    voiceMode: "one-shot",
    segments: [],
    commandSuggestion: null,
    wakeWordConfigured: false,
    passiveListeningActive: false,
    staleLiveMicLease: false,
    rejectedAudio: null,
    speakerVerificationEnabled: false,
    speakerProfileConfigured: false,
    isRecording: false,
    isListening: false,
    isTranscribing: false,
    isPreparing: false,
    isPassive: false,
    isActive: false,
    prepareRecording: vi.fn(),
    startRecording: vi.fn(),
    stopRecording: vi.fn(),
    cancelTranscription: vi.fn(),
    dismissCommandSuggestion: vi.fn(),
    dismissFallbackNotice: vi.fn(),
    dismissRejection: vi.fn(),
    retryWithoutFilter: vi.fn(),
    enterPassiveMode: vi.fn(),
    exitPassiveMode: vi.fn(),
    releaseMicrophone: vi.fn(),
  },
}));

// Shared mutable state to let tests control the hook's return
const hookState = {
  panes: [] as Array<{ session: SessionInfo; ephemeral?: boolean; createdHere?: boolean }>,
  isHydrated: true,
  hasSessionBaseline: true,
  isCreating: false,
  createError: null as null | { message: string; recovery?: string; retry?: boolean },
};

const touchControlsState = {
  needsTouchControls: false,
};

vi.mock("../hooks/useSessionManager", () => ({
  useSessionManager: () => ({
    panes: hookState.panes,
    isHydrated: hookState.isHydrated,
    hasSessionBaseline: hookState.isHydrated && hookState.hasSessionBaseline,
    isCreating: hookState.isCreating,
    createError: hookState.createError,
    clearError: mockClearError,
    launchSession: mockLaunchSession,
    removePane: mockRemovePane,
    handleExit: mockHandleExit,
    sendToActiveTerminal: mockSendToActiveTerminal,
    submitToActiveTerminal: mockSendToActiveTerminal,
    focusActiveTerminal: mockFocusActiveTerminal,
    registerTerminalRef: mockRegisterTerminalRef,
  }),
}));

vi.mock("../hooks/useConversationHydration", () => ({ useConversationHydration: vi.fn() }));
vi.mock("../api/filePreview", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/filePreview")>();
  return { ...actual, resolveSessionPath: vi.fn().mockResolvedValue("/work/project") };
});

vi.mock("../hooks/useWorkspaceSync", () => ({
  useWorkspaceSync: () => ({
    syncActivePane: vi.fn(),
    syncPaneOrder: mockSyncPaneOrder,
    syncPaneUpdate: mockSyncPaneUpdate,
    syncCreateGroup: vi.fn(),
    syncUpdateGroup: vi.fn(),
    syncDeleteGroup: vi.fn(),
  }),
}));

vi.mock("../hooks/useTouchControls", () => ({
  useTouchControls: () => touchControlsState.needsTouchControls,
}));

vi.mock("../audio-integration", () => ({
  useScenarioVoiceInput: (onTranscript: (text: string) => void) => {
    voiceTranscriptCapture.renders++;
    voiceTranscriptCapture.callback = onTranscript;
    return mockVoiceInputState;
  },
  getTTSSummarizeConfig: vi.fn().mockResolvedValue({ level: "moderate" }),
}));

// Mock workspace store
const mockStoreState = {
  agentVoiceConfigured: true,
  panes: [] as Array<{
    sessionId: string;
    name: string;
    headerColor: string;
    themeId?: string;
    fontSize?: number;
    groupId?: string | null;
    supportsMessagesView?: boolean;
  }>,
  activePane: null as string | null,
  appearanceModalPane: null as string | null,
  settingsModalOpen: false,
  aiModalOpen: false,
  aiSuggestActive: false,
  groups: [],
  // Roles are additive, so this fixture keeps them empty: every assertion in
  // this file describes behaviour that must hold for a workspace that uses
  // no roles at all.
  roles: [] as Array<{ id: string; groupId: string; sessionId: string | null }>,
  closedGroupUndo: null,
  autoCloseEmptyGroups: true,
  manageGroupsOpen: false,
  sidebarView: "list" as const,
  sidebarSortMode: "manual" as const,
  sidebarOriginTab: "ui" as const,
  plusButtonBehavior: "launcher",
  defaultHeaderColor: "transparent",
  defaultThemeId: "default",
  defaultFontSize: 14,
  tabContextMenu: null as null | { sessionId: string; position: { x: number; y: number } },
  viewerCounts: {} as Record<string, number>,
};

const mockStoreActions = {
  addPane: vi.fn(),
  setRoles: vi.fn(),
  addRole: vi.fn(),
  updateRole: vi.fn(),
  removeRole: vi.fn(),
  setRoleSession: vi.fn(),
  setClosedGroupUndo: vi.fn(),
  setAutoCloseEmptyGroups: vi.fn(),
  setManageGroupsOpen: vi.fn(),
  addPaneToGroup: vi.fn(),
  removePane: vi.fn(),
  renamePaneById: vi.fn(),
  setPaneColor: vi.fn(),
  setPaneTheme: vi.fn(),
  setPaneFontSize: vi.fn(),
  movePaneToIndex: vi.fn(),
  setActivePane: vi.fn(),
  setAppearanceModalPane: vi.fn(),
  setSettingsModalOpen: vi.fn(),
  setAiModalOpen: vi.fn(),
  setAiSuggestActive: vi.fn(),
  setTabContextMenu: vi.fn(),
  setSidebarView: vi.fn(),
  setSidebarSortMode: vi.fn(),
  setSidebarOriginTab: vi.fn(),
};

vi.mock("../stores/useWorkspaceStore", () => {
  const useWorkspaceStoreMock = (selector?: (state: Record<string, unknown>) => unknown) => {
    const fullState = { ...mockStoreState, ...mockStoreActions };
    return selector ? selector(fullState) : fullState;
  };
  useWorkspaceStoreMock.getState = () => ({ ...mockStoreState, ...mockStoreActions });
  return { useWorkspaceStore: useWorkspaceStoreMock, useEffectiveFontSize: () => 14 };
});

// Mock child components to isolate Workspace layout logic
vi.mock("../components/TerminalPane", () => ({
  default: forwardRef<HTMLDivElement, { sessionId: string }>(function MockTerminalPane({ sessionId }, ref) {
    return (
      <div ref={ref} data-testid={`mock-terminal-${sessionId}`}>
        Terminal {sessionId}
      </div>
    );
  }),
}));

vi.mock("../components/SettingsModal", () => ({
  default: vi.fn(() => null),
}));
vi.mock("../components/SettingsPage", () => ({
  default: () => <div data-testid="mock-settings-page" />,
}));

vi.mock("../components/file-preview/WorkspaceFilePreview", () => ({
  default: ({ request, onHandoffTargetChange, paneActions }: {
    request: { sessionId: string; path: string } | null;
    onHandoffTargetChange?: (target: { sessionId: string; path: string } | null) => void;
    paneActions?: React.ReactNode;
  }) => {
    useEffect(() => {
      onHandoffTargetChange?.(request ? { sessionId: request.sessionId, path: request.path } : null);
    }, [onHandoffTargetChange, request?.path, request?.sessionId]);
    return request ? <div data-testid="workspace-file-preview">{request.path}{paneActions}</div> : null;
  },
}));

vi.mock("../components/TerminalLauncher", () => ({
  default: vi.fn(({ open, onClose, onLaunch, isCreating: creating, createError, onRetryCreateError }: {
    open: boolean; onClose: () => void; onLaunch: (opts?: Record<string, unknown>) => void; isCreating: boolean;
    createError?: { message: string } | null; onRetryCreateError?: () => void;
  }) =>
    open ? (
      <div data-testid="mock-launcher">
        <button data-testid="mock-launcher-launch" onClick={() => onLaunch({})}>Launch</button>
        <button data-testid="mock-launcher-remote-launch" onClick={() => onLaunch({
          command: "vrooli agent launch --runner codex",
          target: { id: "bridge-node:remote-1", kind: "remote", label: "Remote Mac", available: true },
        })}>Remote launch</button>
        <button data-testid="mock-launcher-close" onClick={onClose}>Close</button>
        {createError && <div><span>{createError.message}</span>{onRetryCreateError && <button data-testid="mock-retry" onClick={onRetryCreateError}>Retry</button>}</div>}
        {creating && <span>creating...</span>}
      </div>
    ) : null,
  ),
}));

const mobileToolbarHandle = vi.hoisted(() => ({ appendText: vi.fn(), sendVoiceMessage: vi.fn(), focusInput: vi.fn(), clearInput: vi.fn() }));

vi.mock("../components/MobileToolbar", () => ({
  default: forwardRef<typeof mobileToolbarHandle, { visible?: boolean; onOpenAi?: () => void; onAiSuggestExecute?: (cmd: string) => void }>(function MockMobileToolbar({ visible = true, onOpenAi, onAiSuggestExecute }, ref) {
    useImperativeHandle(ref, () => mobileToolbarHandle);
    if (!visible) return null;
    return <div data-testid="mock-mobile-toolbar">
      {onOpenAi && <button data-testid="mock-mobile-ai" onClick={onOpenAi}>AI</button>}
      {onAiSuggestExecute && <button data-testid="mock-mobile-ai-execute" onClick={() => onAiSuggestExecute("pwd")}>Execute</button>}
    </div>;
  }),
}));

vi.mock("../components/AiInput", () => ({
  default: vi.fn(({ onExecute }: { onExecute?: (command: string) => void }) => <div data-testid="mock-ai-input">
    {onExecute && <button data-testid="mock-ai-execute" onClick={() => onExecute("echo ai")}>Execute</button>}
  </div>),
}));


vi.mock("../components/ErrorBanner", () => ({
  default: vi.fn(({ error, onRetry }: { error: { message: string }; onRetry?: () => void }) => (
    <div data-testid="mock-error-banner">
      {error.message}
      {onRetry && <button data-testid="mock-retry" onClick={onRetry}>Retry</button>}
    </div>
  )),
}));

function paneSwitchButton() {
  return within(screen.getByTestId("workspace-switch-pane")).getByRole("button", { name: "Switch pane" });
}

function sidePaneSwitchButton() {
  return within(screen.getByTestId("workspace-switch-side-pane")).getByRole("button", { name: "Switch side pane" });
}

function clickMenuItem(testId: string) {
  fireEvent.click(screen.getByTestId(testId));
}

function openMainSwitchMenu() {
  fireEvent.click(paneSwitchButton());
  return screen.getByTestId("pane-switch-menu-main");
}

function openSidePaneChooser() {
  openMainSwitchMenu();
  clickMenuItem("pane-switch-option-main-open-side");
}

describe("Workspace", () => {
  it("does not remove workspace panes when startup finishes without a session list", () => {
    hookState.hasSessionBaseline = false;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    render(<Workspace />);
    expect(mockStoreActions.removePane).not.toHaveBeenCalled();
  });

  it("keeps the branded launch visible until sessions finish hydrating", () => {
    hookState.isHydrated = false;
    render(<Workspace />);
    expect(screen.getByTestId("app-launch")).toBeInTheDocument();
    expect(screen.getByText("Aquila")).toBeInTheDocument();
    expect(screen.queryByTestId("workspace-root")).not.toBeInTheDocument();
  });

  beforeEach(() => {
    vi.clearAllMocks();
    hookState.panes = [];
    hookState.isHydrated = true;
    hookState.hasSessionBaseline = true;
    hookState.isCreating = false;
    hookState.createError = null;
    mockVoiceInputState.fallbackNotice = null;
    mockVoiceInputState.dismissFallbackNotice.mockClear();
    touchControlsState.needsTouchControls = false;
    voiceTranscriptCapture.callback = null;
    mockStoreState.panes = [];
    mockStoreState.activePane = null;
    mockStoreState.settingsModalOpen = false;
    mockStoreState.aiSuggestActive = false;
    mockStoreState.groups = [];
    mockStoreState.plusButtonBehavior = "launcher";
    useHandoffRequestStore.setState({ request: null, nextId: 1 });
    useFilePreviewStore.setState({ request: null, width: FILE_PREVIEW_DEFAULT_WIDTH, recent: [] });
    useFilePreviewDeepLinkStore.getState().clear();
    mockStoreState.defaultHeaderColor = "transparent";
    mockStoreState.defaultThemeId = "default";
    mockStoreState.defaultFontSize = 14;
    mockStoreState.tabContextMenu = null;
    useConversationStore.setState({ sessions: {} });
    useMessagesViewStore.setState({ viewModes: {}, positions: {}, attentionTarget: null, exportSelectionRequest: null });
    mockLaunchSession = vi.fn().mockResolvedValue(mockSession);
    mockRemovePane = vi.fn();
    mockClearError = vi.fn();
    mockSendToActiveTerminal = vi.fn();
    mockFocusActiveTerminal = vi.fn();
    mockHandleExit = vi.fn();
    mockRegisterTerminalRef = vi.fn();
    mockStoreActions.setTabContextMenu = vi.fn((next: typeof mockStoreState.tabContextMenu) => {
      mockStoreState.tabContextMenu = next;
    });
  });

  it("docks a temporary run without adding a workspace session or taking over the source", () => {
    hookState.panes = [{ session: mockSession }, { session: { ...mockSession, id: "run" }, ephemeral: true }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    render(<Workspace />);
    expect(screen.getByLabelText("Temporary terminal")).toBeInTheDocument();
    expect(screen.getByText("Keep as session")).toBeInTheDocument();
    expect(mockStoreActions.addPane).not.toHaveBeenCalled();
    expect(mockStoreState.activePane).toBe(mockSession.id);
  });

  it("keeps an explicit file deep link open after Workspace consumes the intent", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    act(() => { useFilePreviewDeepLinkStore.getState().request("/workspace/deep-linked.html#section"); });

    render(<Workspace />);

    expect(await screen.findByTestId("workspace-file-preview")).toHaveTextContent("/workspace/deep-linked.html#section");
    await waitFor(() => expect(useFilePreviewDeepLinkStore.getState().path).toBeNull());
    expect(useFilePreviewStore.getState().request).toEqual({
      sessionId: mockSession.id,
      path: "/workspace/deep-linked.html#section",
      source: "message_link",
    });
  });

  it("does not restore a file preview when memory-only request state is empty", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;

    render(<Workspace />);

    expect(screen.queryByTestId("workspace-file-preview")).not.toBeInTheDocument();
    expect(useFilePreviewStore.getState().request).toBeNull();
  });

  it("opens the existing handoff composer for a context-controls request", async () => {
    act(() => { useHandoffRequestStore.getState().open("pin-session", "Keep this operator stance exact"); });
    render(<Workspace />);
    await waitFor(() => expect(useHandoffRequestStore.getState().request).toBeNull());
    expect(screen.getByTestId("handoff-composer")).toBeInTheDocument();
    expect((screen.getByTestId("handoff-message") as HTMLTextAreaElement).value).toContain("Keep this operator stance exact");
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("keeps background message updates inside navigation without rendering Workspace", async () => {
    const other = { ...mockSession, id: "background" };
    hookState.panes = [{ session: mockSession }, { session: other }];
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Active", headerColor: "transparent" },
      { sessionId: other.id, name: "Background", headerColor: "transparent" },
    ];
    mockStoreState.activePane = mockSession.id;
    useConversationStore.setState({ sessions: {
      [mockSession.id]: createConversationSessionState(),
      [other.id]: createConversationSessionState(),
    } });
    render(<Workspace />);
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 100)); });
    const before = voiceTranscriptCapture.renders;
    act(() => useConversationStore.getState().appendEvent({
      ...conversationEvent(other.id, 1), text: "Fresh background reply",
    }));
    expect(screen.getByText("Fresh background reply")).toBeInTheDocument();
    expect(voiceTranscriptCapture.renders).toBe(before);
    act(() => useConversationStore.getState().updateEvent(other.id, `${other.id}-1`, { speechParagraphs: ["Changed speech"] }));
    expect(voiceTranscriptCapture.renders).toBe(before);
  });

  // --- Empty state ---

  it("opens the session home immediately when there are no panes", () => {
    render(<Workspace />);
    expect(screen.getByTestId("first-run-journey")).toContainElement(screen.getByTestId("mock-launcher"));
    expect(screen.queryByTestId("new-terminal-button")).toBeNull();
  });

  it("shows 'Creating...' text when isCreating in empty state", () => {
    hookState.isCreating = true;
    render(<Workspace />);
    expect(screen.getByText("creating...")).toBeTruthy();
  });

  it("shows error banner in empty state when createError exists", () => {
    hookState.createError = { message: "Connection refused", retry: true };
    render(<Workspace />);
    expect(screen.getByTestId("mock-retry")).toBeTruthy();
    expect(screen.getByText("Connection refused")).toBeTruthy();
  });

  it("provides retry handler in empty state when error has retry flag", async () => {
    mockLaunchSession.mockResolvedValue(null);
    const view = render(<Workspace />);
    fireEvent.click(screen.getByTestId("mock-launcher-launch"));
    hookState.createError = { message: "Connection refused", retry: true };
    view.rerender(<Workspace />);
    fireEvent.click(screen.getByTestId("mock-retry"));
    expect(mockClearError).toHaveBeenCalledOnce();
    await waitFor(() => {
      expect(mockLaunchSession).toHaveBeenCalledTimes(2);
    });
  });

  it("retries a failed launch with its original target and command", async () => {
    mockLaunchSession.mockResolvedValue(null);
    const view = render(<Workspace />);
    fireEvent.click(screen.getByTestId("mock-launcher-remote-launch"));

    hookState.createError = { message: "Remote node unavailable", retry: true };
    // The real hook publishes the error asynchronously. Re-render the mocked
    // hook state so the recovery banner can exercise the same callback.
    view.rerender(<Workspace />);
    fireEvent.click(screen.getByTestId("mock-retry"));

    await waitFor(() => expect(mockLaunchSession).toHaveBeenCalledTimes(2));
    expect(mockLaunchSession.mock.calls[1]?.[0]).toMatchObject({
      command: "vrooli agent launch --runner codex",
      target: { id: "bridge-node:remote-1", kind: "remote" },
    });
  });

  it("renders the sidebar workspace with its active terminal", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    render(<Workspace />);
    expect(screen.getByTestId("workspace-sidebar")).toBeTruthy();
    expect(screen.getByTestId(`mock-terminal-${mockSession.id}`)).toBeTruthy();
  });

  it("does not save local defaults over a pane opened on another device", () => {
    hookState.panes = [{ session: mockSession }];
    render(<Workspace />);
    expect(mockSyncPaneUpdate).not.toHaveBeenCalled();
  });

  it("persists selected appearance defaults when adding a new workspace pane", async () => {
    hookState.panes = [{ session: mockSession, createdHere: true }];
    mockStoreState.defaultHeaderColor = "#ff7a7a";
    mockStoreState.defaultThemeId = "dracula";
    mockStoreState.defaultFontSize = 18;

    render(<Workspace />);

    await waitFor(() => {
      expect(mockSyncPaneUpdate).toHaveBeenCalledWith(mockSession.id, {
        header_color: "#ff7a7a",
        theme_id: "dracula",
        font_size: 18,
        // Creation must carry a position. Omitting sort_order left the pane at
        // the server's zero value, which sorted it to the top of the list on
        // the next reload and split whatever group was sitting there.
        sort_order: 0,
        supports_messages_view: undefined,
      });
    });
  });

  it("renders the composer toolbar on desktop when panes exist", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    render(<Workspace />);
    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();
    expect(screen.queryByTestId("floating-toolbar")).toBeNull();
  });

  it("sidebar new action launches an empty shell", async () => {
    mockStoreState.plusButtonBehavior = "new-terminal";
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    render(<Workspace />);
    const button = screen.getByTestId("workspace-sidebar-new");
    fireEvent.pointerDown(button, { pointerType: "mouse", button: 0 });
    fireEvent.pointerUp(button, { pointerType: "mouse", button: 0 });
    await waitFor(() => {
      expect(mockLaunchSession).toHaveBeenCalledOnce();
    });
  });

  it("opens home from the sidebar mark without replacing the active terminal or tinting the app", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "#ff0000" }];
    mockStoreState.activePane = mockSession.id;
    render(<Workspace />);
    fireEvent.click(screen.getByTestId("sidebar-home"));
    expect(screen.getByTestId("mock-launcher")).toBeVisible();
    expect(screen.getByTestId("sidebar-session-sess-test-001")).toBeInTheDocument();
    expect(document.documentElement).not.toHaveAttribute("data-wc-adaptive-chrome");
    expect(statusFill()).toBe("#102039");
  });

  it("sidebar home action opens session home", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    render(<Workspace />);
    fireEvent.click(screen.getByTestId("sidebar-home"));
    expect(screen.getByTestId("mock-launcher")).toBeTruthy();
  });

  it("routes sidebar settings and launcher lifecycle callbacks", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    render(<Workspace />);
    fireEvent.click(screen.getByTestId("nav-settings"));
    await waitFor(() => expect(screen.getByTestId("mock-settings-page")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("sidebar-home"));
    fireEvent.click(screen.getByTestId("mock-launcher-launch"));
    await waitFor(() => expect(mockLaunchSession).toHaveBeenCalled());
    const aiExecuteButtons = screen.getAllByTestId("mock-ai-execute");
    expect(aiExecuteButtons.length).toBeGreaterThan(0);
    fireEvent.click(aiExecuteButtons[0]!);
  });

  it("shows error banner in pane view when createError exists", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    hookState.createError = { message: "Server error", retry: true };
    render(<Workspace />);
    // In pane view the failure is top chrome, arbitrated with every other
    // notice. In the empty state it stays inline beside the button that
    // produced it, so the two never say the same thing twice.
    expect(screen.getByTestId("create-error-banner")).toBeTruthy();
    expect(screen.queryByTestId("mock-error-banner")).toBeNull();
    expect(screen.getByText("Server error")).toBeTruthy();
  });

  it("renders AiInput and MobileToolbar in pane view", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    touchControlsState.needsTouchControls = true;
    render(<Workspace />);
    expect(screen.getByTestId("mock-ai-input")).toBeTruthy();
    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();
  });

  it("shows the composer toolbar on non-touch desktop viewports", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    touchControlsState.needsTouchControls = false;

    render(<Workspace />);

    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();
  });

  it("does not refocus the terminal when settings closes", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.settingsModalOpen = true;
    const { rerender } = render(<Workspace />);
    mockFocusActiveTerminal.mockClear();
    mockStoreState.settingsModalOpen = false;
    rerender(<Workspace />);
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 50)); });
    expect(mockFocusActiveTerminal).not.toHaveBeenCalled();
  });

  it("shows the composer bar in Messages view on a desktop, and gives it the focus the terminal would get", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent", supportsMessagesView: true }];
    touchControlsState.needsTouchControls = false;
    useMessagesViewStore.setState({ viewModes: { [mockSession.id]: "messages" } });

    render(<Workspace />);

    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();
    await waitFor(() => { expect(mobileToolbarHandle.focusInput).toHaveBeenCalled(); });
    mobileToolbarHandle.focusInput.mockClear();
    act(() => voiceTranscriptCapture.callback?.("Focus message input."));
    await waitFor(() => expect(mobileToolbarHandle.focusInput).toHaveBeenCalled());
    act(() => voiceTranscriptCapture.callback?.("literal Send message."));
    expect(mobileToolbarHandle.appendText).toHaveBeenCalledWith("Send message.");
    expect(mobileToolbarHandle.sendVoiceMessage).not.toHaveBeenCalled();
    act(() => voiceTranscriptCapture.callback?.(" Send message."));
    expect(mobileToolbarHandle.sendVoiceMessage).toHaveBeenCalledTimes(1);
    expect(mockFocusActiveTerminal).not.toHaveBeenCalled();
  });

  it("routes a voice transcript into the composer bar whenever the bar is on screen", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    // Desktop-sized viewport that still needs touch controls (touchscreen or
    // coarse pointer): the bar is visible, so it owns the transcript.
    touchControlsState.needsTouchControls = true;
    render(<Workspace />);
    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();

    await waitFor(() => { expect(voiceTranscriptCapture.callback).toBeTruthy(); });
    const onTranscript = voiceTranscriptCapture.callback;
    act(() => { onTranscript?.("hello from voice"); });

    expect(mobileToolbarHandle.appendText).toHaveBeenCalledWith("hello from voice");
    expect(mockSendToActiveTerminal).not.toHaveBeenCalled();
  });

  it("routes a voice transcript into the always-visible composer toolbar on desktop", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    touchControlsState.needsTouchControls = false;
    render(<Workspace />);
    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();

    await waitFor(() => { expect(voiceTranscriptCapture.callback).toBeTruthy(); });
    const onTranscript = voiceTranscriptCapture.callback;
    act(() => { onTranscript?.("hello from voice"); });

    expect(mobileToolbarHandle.appendText).toHaveBeenCalledWith("hello from voice");
    expect(mockSendToActiveTerminal).not.toHaveBeenCalled();
  });

  it("keeps touch controls available on wide phone landscape viewports", () => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 844 });
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    touchControlsState.needsTouchControls = true;

    render(<Workspace />);

    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });

  it("keeps the terminal/messages toggle aligned to the pane control row", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{
      sessionId: mockSession.id,
      name: "/bin/bash",
      headerColor: "transparent",
      supportsMessagesView: true,
    }];

    render(<Workspace />);

    const actionToolbar = screen.getByTestId("workspace-pane-actions");
    expect(actionToolbar).toHaveTextContent("/bin/bash");
    expect(actionToolbar).toHaveAttribute("role", "toolbar");
    expect(actionToolbar).toHaveAttribute("aria-label", strings.workspace.terminalViewControls);
    expect(actionToolbar).toHaveClass("h-11", "shrink-0", "border-b");
    expect(actionToolbar).not.toHaveClass("absolute");
    expect(actionToolbar.nextElementSibling).toContainElement(screen.getByTestId(`tab-pane-${mockSession.id}`));
    expect(screen.getByTestId("workspace-toggle-view")).toHaveAttribute("data-rcl-tap-target", "comfortable");

    fireEvent.click(screen.getByTestId("workspace-toggle-view"));
    expect(useMessagesViewStore.getState().viewModes[mockSession.id]).toBe("messages");
  });

  it("keeps the Messages switch stable when replies are unread", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{
      sessionId: mockSession.id,
      name: "Northline — release review",
      headerColor: "transparent",
      supportsMessagesView: true,
    }];
    useConversationStore.setState({
      sessions: {
        [mockSession.id]: createConversationSessionState({
          events: [conversationEvent(mockSession.id, 1)],
          cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
          hydrated: true,
        }),
      },
    });

    render(<Workspace />);

    const messagesButton = screen.getByTestId("workspace-toggle-view");
    expect(messagesButton).toHaveAttribute("aria-label", strings.workspace.switchToMessagesTitle);
    expect(messagesButton).not.toHaveTextContent(strings.sessionAttention.unreadReplies);
    fireEvent.click(messagesButton);
    expect(useMessagesViewStore.getState().viewModes[mockSession.id]).toBe("messages");
    expect(screen.getByTestId(`tab-pane-${mockSession.id}`)).toBeInTheDocument();
  });

  it("opens the Messages view when the operator selects an unread session from the sidebar", () => {
    const unreadSession: SessionInfo = { ...mockSession, id: "sess-unread-003" };
    hookState.panes = [{ session: mockSession }, { session: unreadSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Current work", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: unreadSession.id, name: "Needs review", headerColor: "transparent", supportsMessagesView: true },
    ];
    useConversationStore.setState({
      sessions: {
        [unreadSession.id]: createConversationSessionState({
          events: [1, 2, 3].map(sequence => conversationEvent(unreadSession.id, sequence)),
          cursor: { lastSeenSequence: 1, lastListenedSequence: 0 },
          hydrated: true,
        }),
      },
    });

    render(<Workspace />);
    fireEvent.click(screen.getByTestId(`sidebar-session-${unreadSession.id}`));

    expect(useMessagesViewStore.getState().viewModes[unreadSession.id]).toBe("messages");
    expect(useMessagesViewStore.getState().attentionTarget).toEqual({
      kind: "reply",
      sessionId: unreadSession.id, eventId: conversationEvent(unreadSession.id, 2).id, sequence: 2,
    });
    expect(useConversationStore.getState().sessions[unreadSession.id]?.cursor.lastSeenSequence).toBe(1);
  });

  it("always shows the three main pane actions and opens a page switch menu instead of the side chooser", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Research", headerColor: "transparent", supportsMessagesView: true }];
    render(<Workspace />);

    const toolbar = screen.getByTestId("workspace-pane-actions");
    const browserButton = screen.getByTestId("workspace-browser-view");
    const viewToggle = screen.getByTestId("workspace-toggle-view");
    const switchMenu = screen.getByTestId("workspace-switch-pane");
    expect(toolbar).toContainElement(browserButton);
    expect(toolbar).toContainElement(viewToggle);
    expect(toolbar).toContainElement(switchMenu);

    fireEvent.click(paneSwitchButton());
    expect(screen.getByTestId("pane-switch-menu-main")).toBeInTheDocument();
    expect(screen.queryByTestId("pane-chooser")).toBeNull();
    expect(screen.getByTestId("pane-switch-option-main-new")).toBeInTheDocument();
    expect(screen.getByTestId("pane-switch-option-main-temp")).toBeInTheDocument();
    expect(screen.getByTestId("pane-switch-option-main-files")).toBeInTheDocument();
    expect(screen.getByTestId("pane-switch-option-main-browser")).toBeInTheDocument();
    expect(screen.getByTestId("pane-switch-handoff-main")).toBeInTheDocument();
  });

  it("returns focus to the main switch-pane button after Browser & devices closes", async () => {
    render(<Workspace />);
    const entry = paneSwitchButton();
    expect(entry).not.toHaveFocus();
    openMainSwitchMenu();
    clickMenuItem("pane-switch-option-main-browser");

    const viewer = await screen.findByTestId("managed-browser-workspace");
    expect(within(viewer).getByTestId("workspace-target-picker")).toBeVisible();
    await waitFor(() => expect(viewer).toContainElement(document.activeElement as HTMLElement));
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });

    await waitFor(() => expect(paneSwitchButton()).toHaveFocus());
  });

  it("opens the general side pane chooser from the main menu", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    render(<Workspace />);
    openSidePaneChooser();
    expect(screen.getByTestId("pane-chooser")).toBeInTheDocument();
    expect(within(screen.getByTestId("pane-chooser")).getAllByTestId(/^pane-option-/).map(el => el.dataset.testid))
      .toEqual(["pane-option-new", "pane-option-temp", "pane-option-files", "pane-option-browser"]);
  });

  it("launches a persistent side session without activating it or ending it on pane close", async () => {
    const second = { ...mockSession, id: "side-session-id" };
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Main", headerColor: "transparent" }];
    mockLaunchSession.mockResolvedValueOnce(second);
    const view = render(<Workspace />);
    openSidePaneChooser();
    fireEvent.click(screen.getByTestId("pane-option-new"));
    const side = screen.getByTestId("side-session");
    await act(async () => { fireEvent.click(within(side).getByTestId("mock-launcher-launch")); });
    expect(mockLaunchSession).toHaveBeenCalledWith({ idempotencyKey: expect.any(String) });
    hookState.panes = [...hookState.panes, { session: second }];
    mockStoreState.panes = [...mockStoreState.panes, { sessionId: second.id, name: "Side", headerColor: "transparent", supportsMessagesView: true }];
    view.rerender(<Workspace />);
    expect(within(side).getByTestId(`mock-terminal-${second.id}`)).toBeVisible();
    expect(screen.getByTestId(`mock-terminal-${mockSession.id}`)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Close session pane" }));
    expect(screen.queryByTestId("side-session")).toBeNull();
    expect(mockStoreActions.setActivePane).not.toHaveBeenCalledWith(second.id);
    expect(mockRemovePane).not.toHaveBeenCalled();
  });

  it("opens the file browser immediately without waiting for a path resolution", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Weekly report", headerColor: "transparent" }];
    render(<Workspace />);

    openSidePaneChooser();
    fireEvent.click(screen.getByTestId("pane-option-files"));

    expect(useFilePreviewStore.getState().request).toEqual({
      sessionId: mockSession.id,
      path: ".",
      source: "cli",
    });
    expect(await screen.findByTestId("workspace-file-preview")).toHaveTextContent(".");
    expect(screen.getByTestId("workspace-switch-pane")).toBeInTheDocument();
  });

  it("starts a temporary session from the pane chooser", async () => {
    const scratch = { ...mockSession, id: "scratch-run" };
    mockLaunchSession.mockResolvedValue(scratch);
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    const { rerender } = render(<Workspace />);

    openSidePaneChooser();
    fireEvent.click(screen.getByTestId("pane-option-temp"));
    await waitFor(() => expect(mockLaunchSession).toHaveBeenCalledWith(expect.objectContaining({ ephemeral: true })));
    hookState.panes = [{ session: mockSession }, { session: scratch, ephemeral: true }];
    rerender(<Workspace />);
    expect(await screen.findByLabelText("Temporary terminal")).toBeInTheDocument();
  });

  it("switches the main pane itself to files without touching the side pane", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    render(<Workspace />);

    openMainSwitchMenu();
    clickMenuItem("pane-switch-option-main-files");

    expect(await screen.findByTestId("main-pane-page")).toContainElement(screen.getByTestId("workspace-file-preview"));
    expect(screen.getByTestId("workspace-file-preview")).toHaveTextContent(".");
    expect(screen.queryByTestId("side-page-panel")).toBeNull();
    expect(useFilePreviewStore.getState().request).toBeNull();
  });

  it("gives the side pane its own switch menu and remembers pages it showed before", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    render(<Workspace />);

    openSidePaneChooser();
    fireEvent.click(screen.getByTestId("pane-option-files"));
    expect(await screen.findByTestId("workspace-file-preview")).toHaveTextContent(".");

    fireEvent.click(sidePaneSwitchButton());
    fireEvent.click(within(screen.getByTestId("pane-switch-menu-side")).getByTestId("pane-switch-option-side-browser"));
    const sidePanel = screen.getByTestId("side-page-panel");
    expect(await within(sidePanel).findByTestId("managed-browser-workspace")).toBeInTheDocument();

    fireEvent.click(sidePaneSwitchButton());
    const historyItem = within(screen.getByTestId("pane-switch-menu-side")).getAllByTestId(/^pane-switch-history-side-/)[0];
    expect(historyItem).toHaveTextContent("Browse files");
    fireEvent.click(historyItem!);
    expect(await screen.findByTestId("workspace-file-preview")).toHaveTextContent(".");
    expect(screen.queryByTestId("managed-browser-workspace")).toBeNull();
  });

  it("offers hand off only for chat-capable sessions and opens message selection in Messages view", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Research", headerColor: "transparent", supportsMessagesView: true }];
    useMessagesViewStore.setState({ viewModes: { [mockSession.id]: "terminal" }, exportSelectionRequest: null });
    render(<Workspace />);

    openMainSwitchMenu();
    clickMenuItem("pane-switch-handoff-main");

    expect(useMessagesViewStore.getState().viewModes[mockSession.id]).toBe("messages");
    await waitFor(() => expect(useMessagesViewStore.getState().exportSelectionRequest).toBeNull());
  });

  it("hides hand off for sessions without a conversation", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Shell", headerColor: "transparent", supportsMessagesView: false }];
    render(<Workspace />);

    openMainSwitchMenu();
    expect(screen.queryByTestId("pane-switch-handoff-main")).toBeNull();
  });

  it("hands off the currently resolved file from the pane switch menu", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Research", headerColor: "transparent" }];
    render(<Workspace />);

    openMainSwitchMenu();
    clickMenuItem("pane-switch-option-main-files");
    fireEvent.click(paneSwitchButton());
    await waitFor(() => expect(screen.getByTestId("pane-switch-handoff-main")).toBeInTheDocument());
    clickMenuItem("pane-switch-handoff-main");
    expect(await screen.findByTestId("handoff-composer")).toBeInTheDocument();
    expect((screen.getByTestId("handoff-message") as HTMLTextAreaElement).value).toContain(".");
  });

  it("restores a routed file pane from the URL on first render", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    useFilePreviewStore.setState({ request: null, width: FILE_PREVIEW_DEFAULT_WIDTH, recent: [] });
    render(<Workspace />, { route: `/?pane=files&fileSession=${mockSession.id}&filePath=%2Fwork%2Freport.md&fileSource=cli` });

    expect(await screen.findByTestId("workspace-file-preview")).toHaveTextContent("/work/report.md");
    expect(useFilePreviewStore.getState().request).toEqual({
      sessionId: mockSession.id,
      path: "/work/report.md",
      source: "cli",
    });
  });

  it("keeps the secondary pane visible when the new-session page opens", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Active", headerColor: "transparent" }];
    useFilePreviewStore.setState({
      request: { sessionId: mockSession.id, path: "/work/project/report.md", source: "cli" },
      width: FILE_PREVIEW_DEFAULT_WIDTH,
      recent: [],
    });
    render(<Workspace />);

    expect(screen.getByTestId("workspace-file-preview")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("sidebar-home"));
    expect(screen.getByTestId("mock-launcher")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-file-preview")).toBeInTheDocument();
  });

  const agentViewer = {
    sessionId: "a".repeat(48), mode: "managed", state: "viewer", controller: false,
    capabilities: { observe: true, control: false, frames: true },
    association: { source: "agent-run", verified: true },
  } as const;

  it("opens the device picker on a direct visit without resuming an unrelated active tab", async () => {
    const runBrowser = await import("../features/desktop/RunBrowserTarget");
    const discover = vi.spyOn(runBrowser, "discoverRunBrowser").mockResolvedValue({ ...agentViewer, mode: "user-attached" });
    try {
      hookState.panes = [{ session: mockSession }];
      mockStoreState.activePane = mockSession.id;
      mockStoreState.panes = [{ sessionId: mockSession.id, name: "Other work", headerColor: "transparent", supportsMessagesView: true }];
      render(<Workspace />, { route: "/devices" });
      expect(await screen.findByRole("button", { name: strings.workspaceTargetPicker.freshBrowser })).toBeInTheDocument();
      expect(screen.queryByLabelText("Live browser surface")).not.toBeInTheDocument();
    } finally {
      discover.mockRestore();
    }
  });

  it("verifies a matching Chrome wakeup before showing View browser, without waiting for the next poll", async () => {
    const { browserAccessChanged } = await import("../api/browserAccess");
    const runBrowser = await import("../features/desktop/RunBrowserTarget");
    const discover = vi.spyOn(runBrowser, "discoverRunBrowser").mockResolvedValue(undefined);
    try {
      hookState.panes = [{ session: mockSession }];
      mockStoreState.activePane = mockSession.id;
      mockStoreState.panes = [{ sessionId: mockSession.id, name: "Research", headerColor: "transparent", supportsMessagesView: true }];
      useMessagesViewStore.setState({ viewModes: { [mockSession.id]: "messages" } });
      render(<Workspace />);
      await waitFor(() => { expect(discover).toHaveBeenCalledTimes(1); });
      act(() => { browserAccessChanged("other"); });
      expect(discover).toHaveBeenCalledTimes(1);
      expect(screen.queryByTestId("agent-browser-notice")).toBeNull();
      discover.mockResolvedValue({ ...agentViewer, mode: "user-attached" });
      act(() => { browserAccessChanged(mockSession.id); });
      expect(await screen.findByTestId("agent-browser-notice", {}, { timeout: 1000 })).toBeInTheDocument();
      expect(discover).toHaveBeenCalledTimes(2);
      expect(screen.queryByLabelText("Live browser surface")).not.toBeInTheDocument();
    } finally {
      discover.mockRestore();
    }
  });

  it.each([390, 1280])("announces the agent browser and opens its viewer at %i px", async width => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: width });
    const runBrowser = await import("../features/desktop/RunBrowserTarget");
    const discover = vi.spyOn(runBrowser, "discoverRunBrowser").mockResolvedValue(agentViewer);
    try {
      hookState.panes = [{ session: mockSession }];
      mockStoreState.activePane = mockSession.id;
      mockStoreState.panes = [{ sessionId: mockSession.id, name: "Research", headerColor: "transparent", supportsMessagesView: true }];
      useMessagesViewStore.setState({ viewModes: { [mockSession.id]: "messages" } });
      render(<Workspace />);
      const notice = await screen.findByTestId("agent-browser-notice");
      expect(await screen.findByTestId("conversation-target-dot")).toBeInTheDocument();
      expect(discover).toHaveBeenCalledWith(mockSession.id, expect.any(AbortSignal));
      expect(screen.getByTestId("workspace-switch-pane")).toBeInTheDocument();
      const direct = screen.getByTestId("workspace-browser-view");
      expect(direct).toHaveAccessibleName(strings.workspaceTargetPicker.viewBrowser);
      if (width === 390) {
        fireEvent.click(within(notice).getByRole("button", {name: strings.workspaceTargetPicker.dismissBrowserNotice}));
        expect(screen.queryByTestId("agent-browser-notice")).not.toBeInTheDocument();
        fireEvent.click(direct);
      } else {
        fireEvent.click(within(notice).getByRole("button", {name: strings.workspaceTargetPicker.viewBrowser}));
      }
      expect(await screen.findByLabelText("Live browser surface")).toBeInTheDocument();
      expect(screen.queryByTestId("agent-browser-notice")).not.toBeInTheDocument();
    } finally {
      Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
      discover.mockRestore();
    }
  });

  it("reopens the chosen conversation after a phone reload and never switches to a different run", async () => {
    const runBrowser = await import("../features/desktop/RunBrowserTarget");
    const discover = vi.spyOn(runBrowser, "discoverRunBrowser").mockImplementation(id => Promise.resolve(
      id === mockSession.id ? agentViewer : undefined));
    const pane = { sessionId: mockSession.id, name: "Setup", headerColor: "transparent", supportsMessagesView: true };
    const other = { ...mockSession, id: "another-run" };
    const otherPane = { ...pane, sessionId: other.id, name: "Other work" };
    try {
      hookState.panes = [{ session: mockSession }];
      mockStoreState.activePane = mockSession.id;
      mockStoreState.panes = [pane];
      const { rerender } = render(<Workspace />);
      await screen.findByTestId("agent-browser-notice");
      fireEvent.click(screen.getByTestId("workspace-browser-view"));
      expect(await screen.findByLabelText("Live browser surface")).toBeInTheDocument();

      hookState.isHydrated = false;
      hookState.panes = [];
      mockStoreState.activePane = null;
      mockStoreState.panes = [];
      rerender(<Workspace key="reload" />);
      expect(screen.getByTestId("app-launch")).toBeInTheDocument();
      discover.mockClear();
      hookState.isHydrated = true;
      hookState.panes = [{ session: mockSession }, { session: other }];
      mockStoreState.activePane = other.id;
      mockStoreState.panes = [otherPane, pane];
      rerender(<Workspace key="reload" />);
      expect(await screen.findByLabelText("Live browser surface")).toBeInTheDocument();
      expect(discover).toHaveBeenCalledWith(mockSession.id, expect.any(AbortSignal));

      hookState.panes = [{ session: other }];
      mockStoreState.panes = [otherPane];
      rerender(<Workspace key="removed" />);
      expect(await screen.findByRole("button", { name: strings.workspaceTargetPicker.freshBrowser })).toBeInTheDocument();
      expect(screen.queryByLabelText("Live browser surface")).not.toBeInTheDocument();
    } finally {
      discover.mockRestore();
    }
  });

  it("opens Browser & devices from the active Messages conversation", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "Research", headerColor: "transparent", supportsMessagesView: true }];
    useMessagesViewStore.setState({ viewModes: { [mockSession.id]: "messages" } });
    render(<Workspace />);

    const toolbar = await screen.findByTestId("workspace-pane-actions");
    const switchWrap = screen.getByTestId("workspace-switch-pane");
    const switchButton = paneSwitchButton();
    const toggle = screen.getByTestId("workspace-toggle-view");
    expect(toolbar).toContainElement(switchWrap);
    expect(switchButton).toHaveAccessibleName("Switch pane");
    expect(toggle.compareDocumentPosition(switchWrap) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(switchButton);
    clickMenuItem("pane-switch-option-main-browser");
    const devices = await screen.findByTestId("managed-browser-workspace");
    fireEvent.click(within(devices).getByRole("button", { name: strings.workspaceTargetHeader.back }));
    await waitFor(() => expect(devices).not.toBeInTheDocument());
  });

  it("returns focus to the pane switch button when main Browser & devices closes", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [{
      sessionId: mockSession.id,
      name: "/bin/bash",
      headerColor: "transparent",
      supportsMessagesView: true,
    }];

    useMessagesViewStore.setState({ viewModes: { [mockSession.id]: "terminal" } });
    render(<Workspace />);

    const switchButton = paneSwitchButton();
    switchButton.focus();
    fireEvent.click(switchButton);
    clickMenuItem("pane-switch-option-main-browser");
    const viewer = await screen.findByTestId("managed-browser-workspace");
    expect(within(viewer).getByTestId("workspace-switch-pane")).toBeInTheDocument();
    await waitFor(() => expect(viewer).toContainElement(document.activeElement as HTMLElement));
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    await waitFor(() => expect(screen.queryByTestId("managed-browser-workspace")).not.toBeInTheDocument());
    expect(useMessagesViewStore.getState().viewModes[mockSession.id]).toBe("terminal");
    await waitFor(() => expect(paneSwitchButton()).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("workspace-toggle-view"));
    expect(useMessagesViewStore.getState().viewModes[mockSession.id]).toBe("messages");
  });

  it("responds to a viewport resize while panes are mounted", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.panes = [{ sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" }];
    mockStoreState.activePane = mockSession.id;
    const originalWidth = window.innerWidth;
    render(<Workspace />);

    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    fireEvent(window, new Event("resize"));
    expect(screen.getByTestId(`tab-pane-${mockSession.id}`)).toBeTruthy();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });

  it("keeps multiple sessions in sidebar navigation while mounting the active pane", () => {
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "/bin/bash", headerColor: "transparent" },
      { sessionId: session2.id, name: "/bin/bash", headerColor: "transparent" },
    ];
    render(<Workspace />);
    expect(screen.getByTestId("mock-terminal-sess-test-001")).toBeTruthy();
    expect(screen.getByTestId("sidebar-session-sess-test-001")).toBeTruthy();
    expect(screen.getByTestId("sidebar-session-sess-test-002")).toBeTruthy();
  });

  it("reserves the top safe area once for the sidebar workspace", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
    ];

    render(<Workspace />);

    expect(screen.getByTestId("workspace-top-edge-fill")).toHaveAttribute(
      "data-rcl-status-fill-strip",
    );
  });

  // Workspace ships the real damping policy, so a warning notice paints only
  // after it has outlasted the enter delay. That wait is the feature.
  it("renders the voice status notice as a dismissible top-edge banner", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
    ];
    mockVoiceInputState.fallbackNotice = "Waiting for the speech backend to acknowledge the stream.";

    render(<Workspace />);

    const notice = await screen.findByTestId("voice-status-banner");
    expect(notice.textContent).toContain("Waiting for the speech backend");
    // The safe-area strip is tinted by whatever banner is on top, so the notch
    // matches the notice instead of the surface beneath it. On iOS this strip
    // *is* the status bar, so it is the notch, not a decoration near it. The
    // tint is applied by the banner's passive effect, which can land a beat
    // after the notice is in the DOM when the machine is busy.
    await waitFor(() => {
      expect(statusFill()).toBe(BANNER_CHROME.warning.statusColor);
    });

    fireEvent.click(screen.getByTestId("voice-status-banner-dismiss"));
    expect(mockVoiceInputState.dismissFallbackNotice).toHaveBeenCalledTimes(1);

    // Regression: dismissing must clear the notch even though the *condition*
    // still holds — the mocked notice is still set, exactly as a real one would
    // be until its source clears. Deriving the tint from the raw conditions
    // instead of the presented set left the status bar tinted for a banner the
    // reader had already closed.
    await waitFor(() => {
      expect(screen.queryByTestId("voice-status-banner")).toBeNull();
    });
    // Back to the resting chrome, not stuck on the notice's tone. The strip is
    // still painted — the base contribution always holds it — which is why the
    // assertion is "not the warning colour" rather than "unset".
    expect(statusFill()).not.toBe(BANNER_CHROME.warning.statusColor);
    expect(document.documentElement.dataset.rclStatusFill).toBe("base");
  });

  it("arbitrates App's notices into its own region rather than stacking a second one", async () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
    ];
    mockVoiceInputState.fallbackNotice = "Waiting for the speech backend to acknowledge the stream.";

    render(
      <Workspace
        appBanners={[
          {
            id: "connection-lost",
            testId: "connection-banner",
            tone: "danger",
            priority: 90,
            title: "Unable to reach the API",
          },
        ]}
      />,
    );

    // App no longer owns a second TopSafeArea; Workspace always owns the edge.
    expect(screen.getByTestId("workspace-top-edge-fill")).toBeTruthy();
    // A danger notice paints at once — something is broken and waiting would
    // be the wrong trade. The voice warning arrives after its enter delay and
    // collapses behind the summary rather than stacking below.
    expect(screen.getByTestId("connection-banner")).toBeTruthy();
    expect(screen.queryByTestId("voice-status-banner")).toBeNull();
    expect(await screen.findByTestId("banner-region-overflow-toggle")).toBeTruthy();
    expect(statusFill()).toBe(BANNER_CHROME.danger.statusColor);
  });

  it("renders sidebar navigation and the active pane", () => {
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);

    expect(screen.getByTestId("workspace-sidebar")).toBeTruthy();
    expect(screen.getByTestId(`tab-pane-${mockSession.id}`)).toBeTruthy();
    // Offscreen panes are now UNMOUNTED (warm-set scaling fix), not just hidden,
    // so the inactive, non-warm pane is absent from the DOM.
    expect(screen.queryByTestId(`tab-pane-${session2.id}`)).toBeNull();
  });

  it("keeps the composer toolbar visible on desktop without floating controls", () => {
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: false },
    ];
    touchControlsState.needsTouchControls = false;

    render(<Workspace />);

    expect(screen.queryByTestId("floating-toolbar")).toBeNull();
    expect(screen.getByTestId("mock-mobile-toolbar")).toBeTruthy();
    expect(screen.getByTestId("workspace-sidebar-new")).toBeTruthy();
  });

  it("opens and closes the mobile sidebar drawer", () => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    hookState.panes = [{ session: mockSession }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
    ];

    render(<Workspace />);
    expect(screen.getByTestId("workspace-top-edge-fill")).toHaveAttribute(
      "data-rcl-status-fill-strip",
    );
    expect(screen.getByTestId("workspace-sidebar-topbar").className).toContain("h-11");
    expect(screen.getByTestId("workspace-sidebar-topbar").className).not.toContain("--wc-safe-top");
    fireEvent.click(screen.getByTestId("workspace-sidebar-toggle"));
    expect(screen.getByTestId("workspace-sidebar-backdrop")).toBeTruthy();
    expect(screen.getByTestId("workspace-sidebar").className).toContain("--wc-safe-top");
    expect(screen.getByTestId("workspace-sidebar-new").parentElement?.className).toContain("border-b");

    fireEvent.click(screen.getByTestId("workspace-sidebar-backdrop"));
    expect(screen.queryByTestId("workspace-sidebar-backdrop")).toBeNull();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });

  it("activates a mobile sidebar session with one tap", () => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);
    fireEvent.click(screen.getByTestId("workspace-sidebar-toggle"));
    fireEvent.click(screen.getByTestId(`sidebar-session-${session2.id}`));

    expect(mockStoreActions.setActivePane).toHaveBeenCalledTimes(1);
    expect(mockStoreActions.setActivePane).toHaveBeenCalledWith(session2.id);
    expect(screen.queryByTestId("workspace-sidebar-backdrop")).toBeNull();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });

  it("activates a mobile sidebar session on the first touch release", () => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);
    fireEvent.click(screen.getByTestId("workspace-sidebar-toggle"));
    const row = screen.getByTestId(`sidebar-session-${session2.id}`);
    fireEvent.pointerDown(row, { pointerType: "touch", pointerId: 1, button: 0, clientX: 24, clientY: 120 });
    fireEvent.pointerUp(window, { pointerType: "touch", pointerId: 1, clientX: 24, clientY: 120 });

    expect(mockStoreActions.setActivePane).toHaveBeenCalledTimes(1);
    expect(mockStoreActions.setActivePane).toHaveBeenCalledWith(session2.id);
    expect(screen.queryByTestId("workspace-sidebar-backdrop")).toBeNull();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });

  it("does not activate or close the mobile sidebar when a touch moves like a swipe", () => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);
    fireEvent.click(screen.getByTestId("workspace-sidebar-toggle"));
    const row = screen.getByTestId(`sidebar-session-${session2.id}`);
    fireEvent.pointerDown(row, { pointerType: "touch", pointerId: 1, button: 0, clientX: 24, clientY: 120 });
    fireEvent.pointerMove(window, { pointerType: "touch", pointerId: 1, clientX: 24, clientY: 180 });
    fireEvent.pointerUp(window, { pointerType: "touch", pointerId: 1, clientX: 24, clientY: 180 });
    fireEvent.click(row);

    expect(mockStoreActions.setActivePane).not.toHaveBeenCalled();
    expect(screen.getByTestId("workspace-sidebar-backdrop")).toBeTruthy();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });

  it("opens the tab context menu on mobile sidebar long press without activating", () => {
    vi.useFakeTimers();
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);
    fireEvent.click(screen.getByTestId("workspace-sidebar-toggle"));
    const row = screen.getByTestId(`sidebar-session-${session2.id}`);
    fireEvent.pointerDown(row, { pointerType: "touch", pointerId: 1, button: 0, clientX: 24, clientY: 120 });
    vi.advanceTimersByTime(500);
    fireEvent.pointerUp(window, { pointerType: "touch", pointerId: 1, clientX: 24, clientY: 120 });

    expect(mockStoreActions.setActivePane).not.toHaveBeenCalled();
    expect(mockStoreActions.setTabContextMenu).toHaveBeenCalledWith({
      sessionId: session2.id,
      position: { x: 24, y: 120 },
    });
    expect(screen.getByTestId("workspace-sidebar-backdrop")).toBeTruthy();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
    vi.useRealTimers();
  });

  it("opens the tab context menu on mobile sidebar header title long press", () => {
    vi.useFakeTimers();
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = session2.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);
    const title = screen.getByTestId("workspace-sidebar-active-title");
    expect(title.className).toContain("select-none");
    fireEvent.pointerDown(title, { pointerType: "touch", pointerId: 1, button: 0, clientX: 120, clientY: 24 });
    vi.advanceTimersByTime(500);
    fireEvent.pointerUp(window, { pointerType: "touch", pointerId: 1, clientX: 120, clientY: 24 });

    expect(mockStoreActions.setTabContextMenu).toHaveBeenCalledWith({
      sessionId: session2.id,
      position: { x: 120, y: 24 },
    });
    expect(mockStoreActions.setActivePane).not.toHaveBeenCalled();
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
    vi.useRealTimers();
  });

  it("opens the tab context menu on sidebar right click", () => {
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: false },
    ];

    render(<Workspace />);
    fireEvent.contextMenu(screen.getByTestId(`sidebar-session-${session2.id}`), { clientX: 80, clientY: 40 });

    expect(mockStoreActions.setTabContextMenu).toHaveBeenCalledWith({
      sessionId: session2.id,
      position: { x: 80, y: 40 },
    });
    expect(mockStoreActions.setActivePane).not.toHaveBeenCalled();
  });

  it("counts only other sessions in mobile navigation", () => {
    const originalWidth = window.innerWidth;
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 500 });
    const session2: SessionInfo = { ...mockSession, id: "sess-test-002" };
    hookState.panes = [{ session: mockSession }, { session: session2 }];
    mockStoreState.activePane = mockSession.id;
    mockStoreState.panes = [
      { sessionId: mockSession.id, name: "Primary", headerColor: "transparent", supportsMessagesView: true },
      { sessionId: session2.id, name: "Secondary", headerColor: "transparent", supportsMessagesView: true },
    ];
    useConversationStore.setState({
      sessions: {
        [mockSession.id]: createConversationSessionState({
          events: Array.from({ length: 103 }, (_, index) => conversationEvent(mockSession.id, index + 1)),
          cursor: { lastSeenSequence: 0, lastListenedSequence: 0 },
          hydrated: true,
        }),
        [session2.id]: createConversationSessionState({
          events: [conversationEvent(session2.id, 4)],
          cursor: { lastSeenSequence: 3, lastListenedSequence: 0 },
          hydrated: true,
        }),
      },
    });

    render(<Workspace />);

    expect(screen.getByTestId("workspace-sidebar-topbar")).toHaveClass("h-11");
    expect(screen.getByTestId("workspace-sidebar-toggle")).toHaveClass("h-11", "w-11");
    const toggleControl = screen.getByTestId("workspace-sidebar-toggle-control");
    const toggle = screen.getByTestId("workspace-sidebar-toggle");
    const unreadBadge = screen.getByTestId("workspace-sidebar-toggle-unread");
    expect(toggleControl).toContainElement(toggle);
    expect(toggle).toContainElement(unreadBadge);
    expect(unreadBadge.querySelector("svg")).toBe(toggle.querySelector("svg"));
    expect(unreadBadge).toHaveTextContent(/^2·1$/);
    const segments = unreadBadge.querySelectorAll("[data-rcl-notification-badge-segment]");
    expect(segments).toHaveLength(2);
    expect(segments[0]).toHaveTextContent("2");
    expect(segments[1]).toHaveTextContent("1");
    expect(screen.getByTestId("workspace-sidebar-topbar")).not.toHaveTextContent("103");
    Object.defineProperty(window, "innerWidth", { configurable: true, value: originalWidth });
  });
});
