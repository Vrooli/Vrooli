import { renderWithProviders as render } from "../test-utils";
import { describe, it, expect, vi, beforeEach, afterAll } from "vitest";
import { screen, fireEvent, within } from "@testing-library/react";
import SettingsModal from "../components/SettingsModal";
import { setDesktopViewport, setMobileViewport } from "../test-utils/viewport";

const mockStoreState = {
  settingsModalOpen: true,
  setSettingsModalOpen: vi.fn(),
  settingsInitialTab: null as string | null,
  setSettingsInitialTab: vi.fn(),
  markAudioIntent: vi.fn(),
};

const mediaQueryState = {
  isMobile: false,
};

vi.mock("../stores/useWorkspaceStore", () => ({
  useWorkspaceStore: (selector: (state: Record<string, unknown>) => unknown) => selector(mockStoreState),
}));

vi.mock("@vrooli/react-component-library/useMediaQuery/1", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@vrooli/react-component-library/useMediaQuery/1")>();
  return { ...actual, useMediaQuery: () => mediaQueryState.isMobile };
});

vi.mock("../hooks/useDraggablePosition", () => ({
  useDraggablePosition: () => ({
    elementRef: { current: null },
    floatingStyle: { transform: "translate3d(100px, 100px, 0)" },
    pointerHandlers: {
      onPointerDown: vi.fn(),
      onPointerMove: vi.fn(),
      onPointerUp: vi.fn(),
      onPointerCancel: vi.fn(),
    },
    handleClickCapture: vi.fn(),
  }),
}));

vi.mock("../components/settings/SessionManagementSection", () => ({
  default: () => <div data-testid="sessions-section">Sessions section</div>,
}));
vi.mock("../components/settings/WorkspaceSection", () => ({
  default: () => <div data-testid="workspace-section">Workspace section</div>,
}));
vi.mock("../components/settings/VoiceInputSection", () => ({
  default: () => <div data-testid="voice-input-section">Voice input section</div>,
}));
vi.mock("../components/settings/TtsSettingsSection", () => ({
  default: () => <div data-testid="voice-output-section">Voice output section</div>,
}));
vi.mock("../components/settings/ShortcutProfilesSection", () => ({
  default: () => <div data-testid="shortcuts-section">Shortcuts section</div>,
}));
vi.mock("../components/settings/NewPaneDefaultsSection", () => ({
  default: () => <div data-testid="defaults-section">Defaults section</div>,
}));
vi.mock("../components/settings/IntegrationsSection", () => ({
  default: () => <div data-testid="integrations-section">Integrations section</div>,
}));

describe("SettingsModal", () => {
  // The drawer restores page scroll during Testing Library cleanup.
  afterAll(() => { vi.unstubAllGlobals(); });

  beforeEach(() => {
    vi.stubGlobal("scrollTo", vi.fn());
    vi.clearAllMocks();
    localStorage.removeItem("wc-settings-location-v2");
    localStorage.removeItem("wc-settings-active-tab");
    mockStoreState.settingsInitialTab = null;
    mockStoreState.settingsModalOpen = true;
    mediaQueryState.isMobile = false;
    setDesktopViewport();
  });

  it("keeps the phone shortcut and opens remote access in the drawer", async () => {
    const api = await import("../api/client");
    const endpoint = vi.spyOn(api, "authenticatedRestFetch").mockResolvedValue(Response.json({ exposed: false, protected: false, canRegister: true }));
    try {
      mockStoreState.settingsInitialTab = "phone";
      render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
      expect(await screen.findByRole("button", { name: "Connect my phone" })).toBeVisible();
    } finally { endpoint.mockRestore(); }
  });

  it("does not render when closed", () => {
    mockStoreState.settingsModalOpen = false;
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.queryByTestId("settings-modal")).toBeNull();
  });

  it("renders desktop shell with sidebar by default", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("settings-modal")).toBeTruthy();
    expect(screen.getByTestId("settings-sidebar")).toBeTruthy();
    expect(screen.getByTestId("workspace-section")).toBeTruthy();
  });

  it("groups all existing desktop settings tabs without changing their selectors", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const groupIds = ["workspace", "connections", "workflows", "interaction", "account"];
    const groupedTabIds = groupIds.flatMap((groupId) => {
      const group = screen.getByTestId(`settings-group-${groupId}`);
      expect(group).toHaveAccessibleName();
      return within(group).getAllByRole("tab").map((tab) => tab.getAttribute("data-testid"));
    });
    expect(groupedTabIds).toHaveLength(14);
    expect(new Set(groupedTabIds).size).toBe(14);
    expect(groupedTabIds).not.toContain("settings-tab-deployments");
    expect(groupedTabIds).toContain("settings-tab-phone");
  });

  it("switches sections when a desktop tab is clicked", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    fireEvent.click(screen.getByTestId("settings-tab-sessions"));
    expect(screen.getByTestId("sessions-section")).toBeTruthy();
  });

  it("closes on backdrop press, not on panel press", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const panel = screen.getByTestId("settings-modal");
    fireEvent.pointerDown(panel);
    expect(mockStoreState.setSettingsModalOpen).not.toHaveBeenCalled();
    // The backdrop is a real button, so dismissal follows its click/keyboard
    // activation rather than an uncommitted pointer-down gesture.
    fireEvent.click(screen.getByTestId("settings-modal.backdrop"));
    expect(mockStoreState.setSettingsModalOpen).toHaveBeenCalledWith(false);
  });

  it("closes on Escape and renders dialog semantics", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const panel = screen.getByTestId("settings-modal");
    expect(panel.getAttribute("role")).toBe("dialog");
    expect(panel.getAttribute("aria-modal")).toBe("true");
    fireEvent.keyDown(window, { key: "Escape" });
    expect(mockStoreState.setSettingsModalOpen).toHaveBeenCalledWith(false);
  });

  it("traps focus inside the settings dialog", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const panel = screen.getByTestId("settings-modal");
    const tab = screen.getByTestId("settings-tab-sessions");
    tab.focus();
    fireEvent.keyDown(panel, { key: "Tab" });
    expect(panel.contains(document.activeElement)).toBe(true);
    fireEvent.keyDown(panel, { key: "Tab", shiftKey: true });
    expect(panel.contains(document.activeElement)).toBe(true);
  });

  it("starts on the category list, then remembers a selected page and the list", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    const { unmount } = render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("settings-categories")).toBeTruthy();
    expect(screen.queryByTestId("settings-sidebar")).toBeNull();
    fireEvent.click(screen.getByTestId("settings-tab-sessions"));
    expect(screen.getByTestId("sessions-section")).toBeTruthy();
    expect(screen.getByTestId("settings-categories-back").closest("header")?.querySelector("h2")?.textContent).toBeTruthy();
    unmount();
    const next = render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("sessions-section")).toBeTruthy();
    fireEvent.click(screen.getByTestId("settings-categories-back"));
    expect(screen.getByTestId("settings-categories")).toBeTruthy();
    next.unmount();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("settings-categories")).toBeTruthy();
  });

  it("honors a requested settings page on a first mobile visit", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    mockStoreState.settingsInitialTab = "sessions";
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("sessions-section")).toBeTruthy();
    expect(mockStoreState.setSettingsInitialTab).toHaveBeenCalledWith(null);
  });

  it("offers a drag handle on mobile and a close button on desktop", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    const { unmount } = render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("settings-modal.grabber")).toBeTruthy();
    expect(screen.queryByTestId("settings-modal.close")).toBeNull();
    unmount();

    mediaQueryState.isMobile = false;
    setDesktopViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    expect(screen.getByTestId("settings-modal.close")).toBeTruthy();
    expect(screen.queryByTestId("settings-modal.grabber")).toBeNull();
  });

  it("dismisses when the mobile handle is dragged down", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const grabber = screen.getByTestId("settings-modal.grabber");
    fireEvent.pointerDown(grabber, { pointerId: 1, clientX: 100, clientY: 100 });
    fireEvent.pointerMove(grabber, { pointerId: 1, clientX: 100, clientY: 260 });
    fireEvent.pointerUp(grabber, { pointerId: 1, clientX: 100, clientY: 260 });
    expect(mockStoreState.setSettingsModalOpen).toHaveBeenCalledWith(false);
  });

  it("moves the sheet exactly as far as the finger", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const panel = screen.getByTestId("settings-modal");
    // jsdom lays nothing out, so the surface has to be given a height for the
    // drag to have something to be a fraction of.
    panel.getBoundingClientRect = () => ({ height: 600 }) as DOMRect;
    const grabber = screen.getByTestId("settings-modal.grabber");
    fireEvent.pointerDown(grabber, { pointerId: 1, clientX: 0, clientY: 100 });
    fireEvent.pointerMove(grabber, { pointerId: 1, clientX: 0, clientY: 160 });
    // The surface moves the same 60px the finger did. Two earlier shapes got
    // this wrong: translating by a fraction of the 96px commit threshold moved
    // it 375px, and routing the offset through an inherited custom property
    // fixed the distance but invalidated style for the whole subtree each
    // frame. The offset is a plain non-inheriting transform, in pixels.
    expect(panel.style.transform).toBe("translateY(60px)");
  });

  it("keeps the mobile handle reachable without a pointer", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    fireEvent.keyDown(screen.getByTestId("settings-modal.grabber"), { key: "Enter" });
    expect(mockStoreState.setSettingsModalOpen).toHaveBeenCalledWith(false);
  });

  it("seats the mobile sheet flush with the bottom edge below a top gap", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    // Addressed by prefix: the sheet key carries the stylesheet revision, and
    // pinning the whole key here would turn every unrelated drawer release
    // into a failure in this file.
    const sheet = document.head.querySelector(
      '[data-rcl-sheet*="FullPageDrawer"]',
    )?.textContent;
    expect(sheet).toBeTruthy();
    // The bug this guards: the panel used to inset itself from the bottom by
    // env(safe-area-inset-bottom), resolved against a viewport this app had
    // already narrowed, which left the sheet floating above the edge it slid
    // in from. The surface reaches the edge; the safe area is padding inside.
    expect(sheet).toContain("inset-block-end: 0");
    expect(sheet).toContain(
      "inset-block-start: calc(var(--rcl-safe-top, 0px) + min(var(--overlay-drawer-top-gap), var(--space-sm)))",
    );
    expect(sheet).toMatch(/\.rcl-full-page-drawer__content\s*\{[^}]*padding-block-end: var\(--rcl-safe-bottom, 0px\)/);
  });

  it("keeps mobile category navigation keyboard reachable", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const sessions = screen.getByTestId("settings-tab-sessions");
    sessions.focus();
    expect(document.activeElement).toBe(sessions);
    fireEvent.click(sessions);
    expect(screen.getByTestId("sessions-section")).toBeTruthy();
  });

  it("filters the desktop settings navigation from the search field", () => {
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const search = screen.getByTestId("settings-search");
    fireEvent.change(search, { target: { value: "voice" } });
    expect(screen.getByTestId("settings-group-interaction")).toBeTruthy();
    expect(screen.queryByTestId("settings-group-workspace")).toBeNull();
    expect(screen.getByTestId("settings-tab-voice-input")).toBeTruthy();
    expect(screen.getByTestId("settings-tab-voice-output")).toBeTruthy();
    expect(screen.queryByTestId("settings-tab-sessions")).toBeNull();
    expect(screen.queryByTestId("settings-tab-phone")).toBeNull();

    fireEvent.change(search, { target: { value: "font" } });
    expect(screen.getByTestId("settings-tab-workspace")).toBeTruthy();
    expect(screen.getByTestId("settings-tab-new-pane-defaults")).toBeTruthy();
    expect(screen.queryByTestId("settings-tab-voice-input")).toBeNull();

    fireEvent.change(search, { target: { value: "no-such-setting" } });
    expect(screen.getByTestId("settings-search-empty")).toBeTruthy();
    fireEvent.click(within(screen.getByTestId("settings-search-empty")).getByText("Clear search"));
    expect(screen.getByTestId("settings-tab-sessions")).toBeTruthy();
  });

  it("filters mobile settings categories and clears back to the full list", () => {
    mediaQueryState.isMobile = true;
    setMobileViewport();
    render(<SettingsModal sessions={[]} onDeleteSession={vi.fn()} />);
    const search = screen.getByTestId("settings-search");
    fireEvent.change(search, { target: { value: "sessions" } });
    expect(screen.getByTestId("settings-group-workspace")).toBeTruthy();
    expect(screen.queryByTestId("settings-group-interaction")).toBeNull();
    expect(screen.getByTestId("settings-tab-sessions")).toBeTruthy();
    expect(screen.queryByTestId("settings-tab-voice-input")).toBeNull();

    fireEvent.change(search, { target: { value: "zzz" } });
    expect(screen.getByTestId("settings-search-empty")).toBeTruthy();
    fireEvent.click(within(screen.getByTestId("settings-search-empty")).getByText("Clear search"));
    expect(screen.getByTestId("settings-tab-sessions")).toBeTruthy();
    expect(screen.getByTestId("settings-tab-voice-input")).toBeTruthy();
  });
});
