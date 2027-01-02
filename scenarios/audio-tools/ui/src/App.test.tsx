import { describe, it, expect, vi, beforeAll, beforeEach, afterEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { Outlet } from "react-router-dom";

import { renderWithProviders } from "@vrooli/api-base/testing";

// Mock the api-base proxy info so BrowserRouter has a deterministic basename
const getProxyInfo = vi.hoisted(() => vi.fn().mockReturnValue(null));
vi.mock("@vrooli/api-base", () => ({
  getProxyInfo,
  resolveApiBase: () => "/api",
  buildApiUrl: vi.fn((path: string) => path),
}));

vi.mock("./api/health", () => ({
  fetchHealth: vi.fn(),
}));

vi.mock("./api/healthStatus", () => ({
  getProviderHealth: vi.fn(),
}));

vi.mock("./services/settings", () => ({
  getProviderConfig: vi.fn(),
}));

vi.mock("./services/usage", () => ({
  listRecent: vi.fn(),
}));

// Mock lazy-loaded page modules so tests don't need full page deps
vi.mock("./features/studio/StudioHome", () => ({
  StudioHome: () => <div data-testid="studio-home">Studio home</div>,
}));
vi.mock("./features/studio/StudioSetup", () => ({
  StudioSetup: () => <div data-testid="studio-setup">Studio setup</div>,
}));
vi.mock("./features/studio/StudioJobPage", () => ({
  StudioJobPage: () => <div data-testid="studio-job">Studio job</div>,
}));
vi.mock("./features/studio/StudioShell", () => ({
  StudioShell: () => (
    <div data-testid="audio-tools-app-shell">
      <div data-testid="audio-tools-app-shell-brand">Pan</div>
      <div data-testid="audio-tools-app-shell-sidebar" />
      <Outlet />
    </div>
  ),
}));
vi.mock("./audio-integration", () => ({
  createAudioToolsClient: () => ({}),
  AudioToolsProvider: ({ children }: { children: React.ReactNode }) => <section data-testid="audio-client">{children}</section>,
}));
vi.mock("./features/device-capture/DeviceCapturePage", () => ({
  DeviceCapturePage: () => <div data-testid="device-capture-page">Device capture</div>,
}));
vi.mock("./features/conversation/ConversationPage", () => ({
  ConversationPage: () => <div data-testid="conversation-page">Conversation</div>,
}));
vi.mock("./features/models/ModelsPage", () => ({
  ModelsPage: () => <div data-testid="models-page">Models</div>,
}));
vi.mock("./features/diagnostics/DiagnosticsPage", () => ({
  DiagnosticsPage: () => <div data-testid="diagnostics-page">Diagnostics</div>,
}));
vi.mock("./features/status/StatusPage", () => ({
  StatusPage: () => <div data-testid="status-page">Status</div>,
}));
vi.mock("./features/configuration/ConfigurationPage", () => ({
  ConfigurationPage: () => <div data-testid="configuration-page">Configuration</div>,
}));
vi.mock("./features/voices/VoicesPage", () => ({
  VoicesPage: () => <div data-testid="voices-page">Voices</div>,
}));
vi.mock("./features/usage/UsagePage", () => ({
  UsagePage: () => <div data-testid="usage-page">Usage</div>,
}));
vi.mock("./features/docs/DocsPage", () => ({
  DocsPage: () => <div data-testid="docs-page">Docs</div>,
}));
vi.mock("./features/docs/DocViewerPage", () => ({
  DocViewerPage: () => <div data-testid="doc-viewer-page">DocViewer</div>,
}));
vi.mock("./features/admin/SpeakerVerificationPage", () => ({
  SpeakerVerificationPage: () => <div data-testid="speaker-page">Speaker</div>,
}));
vi.mock("./features/admin/WakeWordPage", () => ({
  WakeWordPage: () => <div data-testid="wake-word-page">WakeWord</div>,
}));
vi.mock("./features/admin/StreamConfigPage", () => ({
  StreamConfigPage: () => <div data-testid="stream-config-page">StreamConfig</div>,
}));
vi.mock("./features/dictation-studio/DictationStudioPage", () => ({
  DictationStudioPage: () => <div data-testid="dictation-studio-page">DictationStudio</div>,
}));
vi.mock("./features/not-found/NotFoundPage", () => ({
  NotFoundPage: () => <div data-testid="not-found-page">NotFound</div>,
}));

import App from "./App";
import { fetchHealth } from "./api/health";
import { getProviderHealth } from "./api/healthStatus";

// jsdom doesn't implement window.matchMedia — PreferencesProvider needs it
beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  });
});

function renderApp() {
  return renderWithProviders(<App />, { withoutRouter: true });
}

beforeEach(() => {
  vi.mocked(fetchHealth).mockImplementation(() => new Promise(() => {}));
  vi.mocked(getProviderHealth).mockImplementation(() => new Promise(() => {}));
});

afterEach(() => {
  cleanup();
  window.history.replaceState({}, "", "/");
  getProxyInfo.mockReturnValue(null);
  vi.clearAllMocks();
});

describe("App", () => {
  it("renders the studio home at root route (/)", async () => {
    renderApp();
    await waitFor(() => {
      expect(screen.getByTestId("studio-home")).toBeInTheDocument();
    });
  });

  it("renders the app title in the top bar", async () => {
    renderApp();
    await waitFor(() => {
      expect(screen.getByTestId("audio-tools-app-shell-brand")).toHaveTextContent("Pan");
    });
  });

  it("renders the primary nav (sidebar)", async () => {
    renderApp();
    await waitFor(() => {
      expect(screen.getByTestId("audio-tools-app-shell-sidebar")).toBeInTheDocument();
    });
  });

  it("renders the shared Toast viewport", async () => {
    renderApp();
    await waitFor(() => {
      expect(screen.getByTestId("feedback.toast.viewport")).toHaveAttribute("role", "region");
    });
  });
});

describe("App basename / proxy path", () => {
  it("uses empty basename when getProxyInfo returns null", async () => {
    // Default mock already returns null — just verify it renders
    renderApp();
    await waitFor(() => {
      expect(screen.getByTestId("studio-home")).toBeInTheDocument();
    });
  });

  it("renders Toast when proxy basePath is set (covers getRouterBasename path branch)", async () => {
    getProxyInfo.mockReturnValue({
      primary: { path: "/app/" },
      basePath: "/app/",
    });
    window.history.pushState({}, "", "/app/");
    renderApp();
    await waitFor(() => {
      expect(screen.getByTestId("feedback.toast.viewport")).toBeInTheDocument();
    });
    window.history.pushState({}, "", "/");
  });
});

describe("Advanced routes", () => {
  it.each([
    ["/diagnostics", "diagnostics-page", true],
    ["/device-capture", "device-capture-page", true],
    ["/dictation-studio", "dictation-studio-page", true],
    ["/admin/stream-config", "stream-config-page", true],
    ["/conversation", "conversation-page", false],
    ["/status", "status-page", false],
    ["/configuration", "configuration-page", false],
    ["/voices", "voices-page", false],
    ["/models", "models-page", false],
    ["/usage", "usage-page", false],
    ["/docs", "docs-page", false],
    ["/docs/guides/recording", "doc-viewer-page", false],
    ["/admin/speaker-verification", "speaker-page", false],
    ["/admin/wake-word", "wake-word-page", false],
    ["/unknown-area", "not-found-page", false],
  ] as const)("opens %s directly with the expected audio client scope", async (path, page, usesAudio) => {
    window.history.replaceState({}, "", path);
    renderApp();
    const destination = await screen.findByTestId(page);
    expect(destination).toBeVisible();
    expect(screen.queryByTestId("studio-home")).toBeNull();
    if (usesAudio) expect(screen.getByTestId("audio-client")).toContainElement(destination);
    else expect(screen.queryByTestId("audio-client")).toBeNull();
    expect(window.location.pathname).toBe(path);
  });

  it("opens a fallback notice's status link inside the same proxy and leaves the recorder", async () => {
    getProxyInfo.mockReturnValue({
      primary: { path: "/proxy/audio/" }, basePath: "/outside/",
    });
    window.history.replaceState({}, "", "/proxy/audio/dictation-studio");
    renderApp();
    await screen.findByTestId("dictation-studio-page");
    const detail = {
      title: "Transcription provider changed",
      message: "The selected recognizer is unavailable.",
      action: {
        label: "Inspect recognizer",
        onSelect: () => window.dispatchEvent(new CustomEvent("audio-tools:navigate", { detail: "/status#stt" })),
      },
    };
    fireEvent(window, new CustomEvent("audio-tools:fallback-notice", { detail }));
    fireEvent.click(await screen.findByRole("button", { name: detail.action.label }));
    expect(await screen.findByTestId("status-page")).toBeVisible();
    expect(window.location.pathname).toBe("/proxy/audio/status");
    expect(window.location.hash).toBe("#stt");
    expect(screen.queryByTestId("audio-client")).toBeNull();
  });

  it("replaces an old overview bookmark with the studio home", async () => {
    window.history.replaceState({}, "", "/overview");
    const entries = window.history.length;
    renderApp();
    expect(await screen.findByTestId("studio-home")).toBeVisible();
    expect(window.location.pathname).toBe("/");
    expect(window.history.length).toBe(entries);
  });
});
